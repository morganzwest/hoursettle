package app

import (
	"context"
	"crypto/rand"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/morganzwest/hoursettle/internal/billing"
	"github.com/morganzwest/hoursettle/internal/books"
	"github.com/morganzwest/hoursettle/internal/store"
)

// Where an invoice is on its way to the accounts.
const (
	bookWaiting = "waiting" // to be sent
	bookSending = "sending" // asked for, and not known to have worked
	bookStopped = "stopped" // needs a person
	bookSent    = "sent"

	remedyContact = "contact" // choose who it is for there
)

const (
	bookLease = 5 * time.Minute
	// Until an invoice that was asked for has had this long to appear, it is
	// not asked for again. A request takes 30 seconds at most, and the
	// services remember one for a few minutes.
	bookSettles = 7 * time.Minute
)

func noRows(err error) bool { return errors.Is(err, pgx.ErrNoRows) }

// queueBook has an invoice that was just issued sent to the accounts, if that
// is turned on. Call it in the same transaction.
func (a *App) queueBook(ctx context.Context, q *store.Queries, id int64) error {
	if a.connectionsOff {
		return nil
	}
	r, err := q.GetAccounting(ctx)
	if err != nil || r.BookID == nil {
		return err
	}
	book, err := q.GetBook(ctx, *r.BookID)
	if err != nil || !book.Send {
		return err
	}
	return q.QueueBookInvoice(ctx, store.QueueBookInvoiceParams{BookID: book.ID, InvoiceID: id, NextAt: a.now()})
}

// SendToBooks has an issued invoice sent to the accounts, or tried again. If
// addClient is set, its client is added there if there is no contact with that
// name.
func (a *App) SendToBooks(ctx context.Context, id int64, addClient bool) error {
	return a.sendToBooks(ctx, id, func(_ *store.Queries, p *store.QueueBookInvoiceParams, _ store.Invoice) error {
		p.AddClient = addClient
		return nil
	})
}

// ChooseBookContact says who an invoice's client is in the accounts, now and
// from now on. If the invoice is not there yet, it is sent.
func (a *App) ChooseBookContact(ctx context.Context, id int64, contact books.Contact) error {
	if err := text(&contact.ID, "a contact", 100); err != nil {
		return err
	}
	if err := text(&contact.Name, "the contact's name", 500); err != nil {
		return err
	}
	return a.sendToBooks(ctx, id, func(q *store.Queries, p *store.QueueBookInvoiceParams, inv store.Invoice) error {
		if err := q.PutBookContact(ctx, store.PutBookContactParams{BookID: p.BookID, ClientID: inv.ClientID, RemoteID: contact.ID, Name: contact.Name}); err != nil {
			return err
		}
		return a.record(ctx, q, AreaBilling, "Matched the client %s to %s in the accounts", inv.BuyerName, contact.Name)
	})
}

func (a *App) sendToBooks(ctx context.Context, id int64, before func(*store.Queries, *store.QueueBookInvoiceParams, store.Invoice) error) error {
	if a.connectionsOff {
		return errOffHere
	}
	defer a.connecting.wake()
	return a.tx(ctx, func(q *store.Queries) error {
		inv, err := q.LockInvoice(ctx, id)
		if err != nil {
			return missing(err, "invoice")
		}
		if inv.Status != Issued && inv.Status != Paid {
			return conflict("Only an invoice that has been issued can go to the accounts.")
		}
		r, err := q.ShareAccounting(ctx)
		if err != nil {
			return err
		}
		if r.BookID == nil {
			return errNotConnected
		}
		if book, err := q.GetBook(ctx, *r.BookID); err != nil {
			return err
		} else if book.Account == "" {
			return conflict("An admin has to choose where sales go in %s first.", books.Name(r.Provider))
		}
		if full, err := a.invoice(ctx, inv); err != nil {
			return err
		} else if full.Total <= 0 {
			return conflict("This invoice is for nothing, so it does not need to go to the accounts.")
		}
		p := store.QueueBookInvoiceParams{BookID: *r.BookID, InvoiceID: id, NextAt: a.now()}
		if err := before(q, &p, inv); err != nil {
			return err
		}
		return q.QueueBookInvoice(ctx, p)
	})
}

// BookContacts searches the contacts there.
func (a *App) BookContacts(ctx context.Context, search string) ([]books.Contact, error) {
	if err := text(&search, "a name to look for", 100); err != nil {
		return nil, err
	}
	l, err := a.link(ctx)
	if err != nil {
		return nil, bookFault(err)
	}
	out, err := ask(ctx, l, func(s books.Session) ([]books.Contact, error) { return l.service.Contacts(ctx, s, search) })
	if out == nil {
		out = []books.Contact{}
	}
	return out, bookFault(err)
}

// CheckBooks looks now for what has been paid.
func (a *App) CheckBooks(ctx context.Context) error {
	l, err := a.link(ctx)
	if err != nil {
		return bookFault(err)
	}
	if err := a.q.CheckSoon(ctx, new(a.now())); err != nil {
		return err
	}
	defer a.connecting.wake() // for anything that was waiting for the service
	err = l.check(ctx)
	if err != nil && !isProblem(err) {
		err = bookFault(l.trouble(ctx, err))
	}
	return err
}

// keepBooks sends what is waiting and looks for payments, if it is time.
func (a *App) keepBooks(ctx context.Context) error {
	r, err := a.q.GetAccounting(ctx)
	if err != nil || r.BookID == nil || r.SignedOut || r.RetryAt != nil && a.now().Before(*r.RetryAt) {
		return err
	}
	l, err := a.link(ctx)
	if isProblem(err) {
		// Only a person can put it right.
		return a.q.SetAccountingProblem(ctx, store.SetAccountingProblemParams{
			Connection: r.Connection, Problem: err.Error(), RetryAt: new(a.now().Add(15 * time.Minute)),
		})
	}
	if l == nil {
		return err
	}
	if err == nil {
		err = l.check(ctx)
	}
	for err == nil && ctx.Err() == nil {
		var item store.BookInvoice
		item, err = a.q.ClaimBookInvoice(ctx, store.ClaimBookInvoiceParams{BookID: l.book.ID, Now: a.now(), Until: a.now().Add(bookLease)})
		if noRows(err) {
			return l.fine(ctx)
		} else if err != nil {
			return err
		}
		// One that has begun is finished, even if the server is told to stop.
		one, cancel := context.WithTimeout(context.WithoutCancel(ctx), bookLease)
		err = l.send(one, item)
		cancel()
	}
	if err != nil {
		if err = l.trouble(ctx, err); books.IsReason(err, books.Unavailable) || books.IsReason(err, books.Unclear) || books.IsReason(err, books.SignedOut) {
			return nil // noted, and it will be tried again
		}
	}
	return err
}

// fine clears a problem with the service, now that it has gone.
func (l *link) fine(ctx context.Context) error {
	if l.row.Problem == "" && l.row.RetryAt == nil {
		return nil
	}
	return l.app.q.SetAccountingProblem(ctx, store.SetAccountingProblemParams{Connection: l.row.Connection})
}

// trouble has everything wait if the service cannot be used. It returns the
// error it was given.
func (l *link) trouble(ctx context.Context, err error) error {
	p, ok := errors.AsType[*books.Problem](err)
	if !ok || p.Reason == books.SignedOut { // that has been noted already
		return err
	}
	a := l.app
	a.log.Warn("accounting service", "problem", p.Message, "error", p.Cause)
	wait := max(p.Wait, time.Minute)
	if l.row.Problem != "" {
		wait = max(p.Wait, 5*time.Minute)
	}
	if e := a.q.SetAccountingProblem(context.WithoutCancel(ctx), store.SetAccountingProblemParams{
		Connection: l.row.Connection, Problem: p.Message, RetryAt: new(a.now().Add(wait)),
	}); e != nil {
		return e
	}
	return err
}

// check reads what has been paid, if it is time and nobody else is doing it.
func (l *link) check(ctx context.Context) error {
	a, began := l.app, l.app.now()
	n, err := a.q.ClaimCheck(ctx, store.ClaimCheckParams{Connection: l.row.Connection, Now: began, Until: began.Add(bookLease)})
	if err != nil || n == 0 {
		return err
	}
	rows, err := a.q.ListToCheck(ctx, store.ListToCheckParams{BookID: l.book.ID, Since: a.today().AddDays(-paidLately).Time()})
	if err != nil {
		return err
	}
	for some := range slices.Chunk(rows, 50) {
		ids := []string{}
		for _, r := range some {
			ids = append(ids, r.RemoteID)
		}
		read := a.now()
		found, err := ask(ctx, l, func(s books.Session) ([]books.Remote, error) { return l.service.Invoices(ctx, s, ids...) })
		if err != nil {
			return err
		}
		for _, r := range some {
			there := books.Remote{ID: r.RemoteID, Status: books.Voided} // unless it is found
			if i := slices.IndexFunc(found, func(f books.Remote) bool { return f.ID == r.RemoteID }); i >= 0 {
				there = found[i]
			}
			if err := l.see(ctx, r.InvoiceID, there, read); err != nil {
				return err
			}
		}
	}
	if err := a.q.SetChecked(ctx, store.SetCheckedParams{Connection: l.row.Connection, CheckedAt: &began, NextCheckAt: new(began.Add(booksChecked))}); err != nil {
		return err
	}
	return l.fine(ctx)
}

// see notes how an invoice stands there, as it was read at a moment. Only a
// change since the last time changes anything here, so that what a manager
// decided in between stays.
func (l *link) see(ctx context.Context, id int64, there books.Remote, read time.Time) error {
	a := l.app
	ctx = context.WithValue(ctx, actorKey{}, actor{name: l.name()})
	return a.tx(ctx, func(q *store.Queries) error {
		// The invoice first, as everywhere, so that two never wait for each other.
		inv, err := q.LockInvoice(ctx, id)
		if err != nil {
			return err
		}
		b, err := q.LockBookInvoice(ctx, store.LockBookInvoiceParams{BookID: l.book.ID, InvoiceID: id})
		if noRows(err) || err == nil && (b.State != bookSent || *b.RemoteID != there.ID || b.SeenAt != nil && b.SeenAt.After(read)) {
			return nil
		} else if err != nil {
			return err
		}
		p := store.SeeBookInvoiceParams{BookID: b.BookID, InvoiceID: id, Seen: there.Status, TotalPence: new(int64(there.Total)), PaidPence: int64(there.Paid), SeenAt: &read}
		switch there.Status {
		case books.Voided:
			p.TotalPence, p.PaidPence = b.TotalPence, 0
		case books.Paid:
		default:
			p.Seen = books.Unpaid
		}
		if err := q.SeeBookInvoice(ctx, p); err != nil || inv.Status != Issued && inv.Status != Paid {
			return err
		}
		switch {
		case p.Seen == books.Paid && b.Seen != books.Paid && inv.Status == Issued:
			on := a.today()
			if there.PaidOn != nil && there.PaidOn.Before(on) {
				on = *there.PaidOn
			}
			return a.markInvoice(ctx, q, inv, Paid, &on)
		case p.Seen == books.Unpaid && b.Seen == books.Paid && inv.Status == Paid:
			if err := a.markInvoice(ctx, q, inv, Issued, nil); err != nil {
				return err
			}
			inv.Status = Issued
		}
		reason := ""
		switch {
		case p.Seen == books.Voided && b.Seen != books.Voided:
			reason = "Invoice %04d to %s was voided or deleted there. It is not voided here"
		case p.Seen == books.Unpaid && p.PaidPence > b.PaidPence:
			reason = "Invoice %04d to %s has been paid in part there. Nothing changes here"
		}
		if reason == "" {
			return nil
		}
		if inv.Status == Issued && !inv.RemindersStopped {
			// They would ask for all of it.
			if err := q.SetInvoiceReminders(ctx, store.SetInvoiceRemindersParams{ID: id, RemindersStopped: true, RemindersFrom: inv.RemindersFrom}); err != nil {
				return err
			}
			if err := q.CancelEmails(ctx, store.CancelEmailsParams{Invoice: &id, Kind: new(mailReminder)}); err != nil {
				return err
			}
			reason += ", but its reminders have stopped"
		}
		return a.record(ctx, q, AreaBilling, reason, *inv.Number, inv.BuyerName)
	})
}

// send puts one invoice in the accounts, or finds that it is there. An error
// means that the service cannot be used, or that something is broken here.
func (l *link) send(ctx context.Context, item store.BookInvoice) error {
	a := l.app
	// move notes where it is now, unless somebody else has taken it over.
	move := func(state, problem, remedy string, wait time.Duration) error {
		_, err := a.q.MoveBookInvoice(ctx, store.MoveBookInvoiceParams{
			BookID: item.BookID, InvoiceID: item.InvoiceID, Attempts: item.Attempts, State: state, Problem: problem, Remedy: remedy,
			NextAt: a.now().Add(wait), AskedAt: item.AskedAt,
		})
		return err
	}
	// later puts it back as it was, for when the service works again.
	later := func(err error) error {
		problem := ""
		if p, ok := errors.AsType[*books.Problem](err); ok {
			if problem = p.Message; p.Reason == books.Refused || p.Reason == books.Taken {
				return move(bookStopped, problem, "", 0)
			}
		}
		if e := move(item.State, problem, "", 0); e != nil {
			return e
		}
		return err
	}

	inv, err := a.q.GetInvoice(ctx, item.InvoiceID)
	if err != nil {
		return err
	}
	full, err := a.invoice(ctx, inv)
	if err != nil {
		return err
	}
	if inv.Status != Issued && inv.Status != Paid || full.Total <= 0 {
		if item.State == bookWaiting {
			return a.q.DropBookInvoice(ctx, item.InvoiceID)
		}
		return move(bookStopped, "It was voided here while it was being sent. Look for it in "+l.name()+".", "", 0)
	}
	if l.book.Account == "" {
		return move(bookStopped, "An admin has to choose where sales go in "+l.name()+".", "", 0)
	}
	taxes, err := taxesOf(l.book)
	if err != nil {
		return err
	}
	tax, ok := taxes[int64(full.TaxRate)]
	if !ok {
		return move(bookStopped, "An admin has to choose the tax rate in "+l.name()+" for "+percent(int64(full.TaxRate))+".", "", 0)
	}

	contact, problem, err := l.contact(ctx, item, inv)
	if err != nil {
		return later(err)
	} else if problem != "" {
		return move(bookStopped, problem, remedyContact, 0)
	}

	want := books.Invoice{
		Number: invoiceNumber(*inv.Number), Reference: full.Reference, Contact: contact, Issued: *full.IssuedOn, Due: *full.DueOn,
		Account: l.book.Account, TaxCode: tax.Code,
	}
	amounts := []billing.Pence{}
	for _, line := range full.Lines {
		amounts = append(amounts, line.Amount)
	}
	shares := books.ShareTax(amounts, full.Tax)
	for i, line := range full.Lines {
		want.Lines = append(want.Lines, books.Line{Description: line.Description, Amount: line.Amount, Tax: shares[i]})
	}

	if done, err := l.find(ctx, item, want, full.Total, move); err != nil {
		return later(err)
	} else if done {
		return nil
	}
	if item.State == bookSending {
		if since := a.now().Sub(*item.AskedAt); since < bookSettles {
			// Look again after twice as long, until it has had its chance.
			return move(bookSending, l.name()+" has not said whether it has this. Hoursettle is looking for it.", "", min(max(since, time.Minute), bookSettles-since))
		}
	}

	// Say that it is about to be asked for, so that if nothing more is heard,
	// it is looked for and not sent again. From here it cannot be voided.
	went := false
	err = a.tx(ctx, func(q *store.Queries) error {
		inv, err := q.LockInvoice(ctx, item.InvoiceID)
		if err != nil || inv.Status != Issued && inv.Status != Paid {
			return err // it is dropped by whoever voided it
		}
		if r, err := q.ShareAccounting(ctx); err != nil || r.Connection != l.row.Connection {
			return err
		}
		item.AskedAt = new(a.now())
		n, err := q.MoveBookInvoice(ctx, store.MoveBookInvoiceParams{
			BookID: item.BookID, InvoiceID: item.InvoiceID, Attempts: item.Attempts, State: bookSending, NextAt: a.now().Add(time.Minute), AskedAt: item.AskedAt,
		})
		went = n == 1
		return err
	})
	if err != nil || !went {
		return err
	}
	item.State = bookSending
	there, err := ask(ctx, l, func(s books.Session) (books.Remote, error) { return l.service.Create(ctx, s, want, rand.Text()) })
	switch {
	case err == nil:
		return l.arrived(ctx, item, there)
	case books.IsReason(err, books.Refused):
		return move(bookStopped, err.Error(), "", 0)
	case books.IsReason(err, books.Taken):
		// Perhaps by an earlier request of ours.
		if done, e := l.find(ctx, item, want, full.Total, move); e != nil {
			return later(e)
		} else if done {
			return nil
		}
		return move(bookStopped, l.name()+" says that the number "+want.Number+" is used already, perhaps by an invoice that was deleted there. "+numberAdvice, "", 0)
	case books.IsReason(err, books.Unclear):
		if e := move(bookSending, err.Error()+" Hoursettle is finding out whether the invoice is there.", "", time.Minute); e != nil {
			return e
		}
		return err
	}
	// It never got there.
	item.State = bookWaiting
	return later(err)
}

const numberAdvice = "Void this one and issue it again with a higher number, or change the number there."

// contact finds who an invoice is for there. If a person has to choose, it
// says why.
func (l *link) contact(ctx context.Context, item store.BookInvoice, inv store.Invoice) (id, problem string, err error) {
	a := l.app
	known, err := a.q.GetBookContact(ctx, store.GetBookContactParams{BookID: item.BookID, ClientID: inv.ClientID})
	if err == nil || !noRows(err) {
		return known.RemoteID, "", err
	}
	found, err := ask(ctx, l, func(s books.Session) ([]books.Contact, error) { return l.service.Contacts(ctx, s, inv.BuyerName) })
	if err != nil {
		return "", "", err
	}
	found = slices.DeleteFunc(found, func(c books.Contact) bool { return !same(c.Name, inv.BuyerName) })
	switch {
	case len(found) > 1:
		return "", "There are several contacts called " + inv.BuyerName + " in " + l.name() + ". Choose one.", nil
	case len(found) == 0 && !item.AddClient:
		return "", "There is no contact called " + inv.BuyerName + " in " + l.name() + ".", nil
	case len(found) == 0:
		client, err := a.q.GetClient(ctx, inv.ClientID)
		if err != nil {
			return "", "", err
		}
		email := client.InvoiceEmail
		if email == "" {
			email = client.ContactEmail
		}
		added, err := ask(ctx, l, func(s books.Session) (books.Contact, error) {
			return l.service.AddContact(ctx, s, inv.BuyerName, email, rand.Text())
		})
		if books.IsReason(err, books.Taken) {
			return "", l.name() + " already has somebody called " + inv.BuyerName + " that cannot be used, perhaps because they are archived. Choose another, or put that right there.", nil
		} else if err != nil {
			return "", "", err
		}
		found = []books.Contact{added}
	}
	return found[0].ID, "", a.q.PutBookContact(ctx, store.PutBookContactParams{BookID: item.BookID, ClientID: inv.ClientID, RemoteID: found[0].ID, Name: found[0].Name})
}

// find looks for an invoice by its number. It reports whether that settles it:
// the invoice is there, or a different one is in its place.
func (l *link) find(ctx context.Context, item store.BookInvoice, want books.Invoice, total billing.Pence, move func(state, problem, remedy string, wait time.Duration) error) (bool, error) {
	found, err := ask(ctx, l, func(s books.Session) ([]books.Remote, error) { return l.service.Numbered(ctx, s, want.Number) })
	if err != nil {
		return false, err
	}
	found = slices.DeleteFunc(found, func(r books.Remote) bool {
		return r.Status == books.Voided || !strings.EqualFold(r.Number, want.Number)
	})
	if len(found) == 0 {
		return false, nil
	}
	for _, r := range found {
		same := r.Status != books.Draft && r.Contact.ID == want.Contact && r.Issued == want.Issued && r.Due == want.Due && r.Currency == "GBP"
		// One that was asked for from here is this one, even if the service
		// worked out another total. The page says so.
		if same && (r.Total == total || item.AskedAt != nil) {
			return true, l.arrived(ctx, item, r)
		}
	}
	r := found[0]
	what := "is there already, for " + r.Contact.Name + " and " + formatPence(r.Total)
	if r.Status == books.Draft {
		what = "is there already, as a draft"
	}
	return true, move(bookStopped, "A different invoice "+want.Number+" "+what+". "+numberAdvice, "", 0)
}

// arrived notes that an invoice is there.
func (l *link) arrived(ctx context.Context, item store.BookInvoice, there books.Remote) error {
	a := l.app
	n := int64(0)
	err := a.tx(ctx, func(q *store.Queries) error {
		inv, err := q.LockInvoice(ctx, item.InvoiceID)
		if err != nil {
			return err
		}
		n, err = q.BookInvoiceSent(ctx, store.BookInvoiceSentParams{
			BookID: item.BookID, InvoiceID: item.InvoiceID, Attempts: item.Attempts, RemoteID: &there.ID, TotalPence: new(int64(there.Total)),
		})
		if err != nil || n == 0 {
			return err // somebody else has taken it over, and will find it
		}
		return a.record(ctx, q, AreaBilling, "Sent invoice %04d for %s to %s", *inv.Number, inv.BuyerName, l.name())
	})
	if err != nil || n == 0 {
		return err
	}
	return l.see(ctx, item.InvoiceID, there, a.now())
}

// voidInBooks voids an invoice in the accounts, if it is there. Call it with
// the invoice locked, so that nothing else can happen to it meanwhile, and
// void it here straight afterwards.
func (a *App) voidInBooks(ctx context.Context, q *store.Queries, inv store.Invoice) error {
	r, err := q.GetAccounting(ctx)
	if err != nil {
		return err
	}
	if r.BookID != nil && !a.connectionsOff {
		b, err := q.LockBookInvoice(ctx, store.LockBookInvoiceParams{BookID: *r.BookID, InvoiceID: inv.ID})
		if err != nil && !noRows(err) {
			return err
		}
		name := books.Name(r.Provider)
		switch b.State {
		case bookSending:
			return conflict("This invoice is on its way to %s. Try again in a few minutes.", name)
		case bookSent:
			if err := a.voidThere(ctx, *b.RemoteID); isProblem(err) {
				return err
			} else if p, ok := errors.AsType[*books.Problem](err); ok {
				a.log.Warn("invoice not voided in the accounts", "invoice", inv.ID, "error", p.Cause)
				return conflict("%s Nothing has been voided, here or in %s.", p.Message, name)
			} else if err != nil {
				return err
			}
			now := a.now()
			if err := q.SeeBookInvoice(ctx, store.SeeBookInvoiceParams{BookID: b.BookID, InvoiceID: inv.ID, Seen: books.Voided, TotalPence: b.TotalPence, SeenAt: &now}); err != nil {
				return err
			}
		}
	}
	return q.DropBookInvoice(ctx, inv.ID)
}

// voidThere returns nil only once the invoice is void there, or gone.
func (a *App) voidThere(ctx context.Context, id string) error {
	l, err := a.link(ctx)
	if err != nil {
		return err
	}
	for range 2 {
		found, err := ask(ctx, l, func(s books.Session) ([]books.Remote, error) { return l.service.Invoices(ctx, s, id) })
		if err != nil {
			return err
		}
		if len(found) == 0 || found[0].Status == books.Voided {
			return nil
		}
		if there := found[0]; there.Paid > 0 {
			return conflict("%s of this invoice has been paid in %s. Remove the payment there before voiding it.", formatPence(there.Paid), l.name())
		}
		_, err = ask(ctx, l, func(s books.Session) (struct{}, error) { return struct{}{}, l.service.Void(ctx, s, found[0]) })
		if err == nil {
			return nil
		} else if !books.IsReason(err, books.Unclear) {
			return err
		}
		// Look again to find out whether it was done.
	}
	return &books.Problem{Reason: books.Unclear, Message: l.name() + " did not say whether it voided the invoice. Try again."}
}
