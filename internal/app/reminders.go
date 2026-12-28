package app

import (
	"context"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/morganzwest/hoursettle/internal/billing"
	"github.com/morganzwest/hoursettle/internal/store"
)

// How an invoice stands with reminders.
const (
	reminderOff     = "off" // the company does not send them
	reminderNext    = "next"
	reminderDone    = "done"    // it has had them all
	reminderStopped = "stopped" // for this invoice
	reminderPaused  = "paused"  // for this client
	reminderNowhere = "nowhere" // there is no address to send to
)

// Reminder is the next reminder for an unpaid invoice.
type Reminder struct {
	State string        `json:"state"`
	On    *billing.Date `json:"on,omitempty"`
	To    []string      `json:"to,omitempty"`

	day  int32
	due  billing.Date
	last []string // whoever the invoice was last emailed to
	row  store.ListRemindableRow
}

// Reminders go out in office hours, so that nobody is chased on a Sunday night.
const (
	remindersOpen  = 9
	remindersClose = 18
)

func isWeekend(d billing.Date) bool {
	day := d.Time().Weekday()
	return day == time.Saturday || day == time.Sunday
}

func workday(d billing.Date) billing.Date {
	for isWeekend(d) {
		d = d.AddDays(1)
	}
	return d
}

// reminderHours reports whether reminders can go out now.
func (a *App) reminderHours() bool {
	return !isWeekend(a.today()) && a.now().Hour() >= remindersOpen && a.now().Hour() < remindersClose
}

// nextReminderDay is the first day reminders can still go out.
func (a *App) nextReminderDay() billing.Date {
	today := a.today()
	if a.now().Hour() >= remindersClose {
		today = today.AddDays(1)
	}
	return workday(today)
}

// planReminder works out what an invoice gets next. If several reminders are
// due it is the latest one, and those that fell due before they were switched
// on, or while they were paused, are left out.
func planReminder(r store.ListRemindableRow, last []string, days []int32, start *time.Time, next billing.Date) Reminder {
	out := Reminder{State: reminderDone, due: billing.DateOf(*r.DueOn), last: last, row: r}
	from := billing.DateOf(r.Starts)
	if start != nil && billing.DateOf(*start).After(from) {
		from = billing.DateOf(*start)
	}
	if day := billing.DateOf(r.LastSent); !day.Before(next) {
		next = workday(day.AddDays(1))
	}
	for _, d := range days {
		due := out.due.AddDays(int(d))
		if d <= r.LastDay || due.Before(from) {
			continue
		}
		on := workday(due)
		if on.After(next) {
			if out.On == nil {
				out.On, out.day = &on, d
			}
			break
		}
		out.On, out.day = &next, d
	}
	switch {
	case r.RemindersStopped:
		out.State, out.On = reminderStopped, nil
	case r.RemindersPaused:
		out.State, out.On = reminderPaused, nil
	case out.On == nil:
	default:
		out.State = reminderNext
		if out.To = invoiceAddresses(last, r.InvoiceEmail, r.ContactEmail); len(out.To) == 0 {
			out.State = reminderNowhere
		}
	}
	return out
}

// invoiceAddresses says where a client's invoices go: where the last one went,
// or their address for invoices, or their contact's.
func invoiceAddresses(last []string, invoices, contact string) []string {
	switch {
	case len(last) > 0:
		return last
	case invoices != "":
		return []string{invoices}
	case contact != "":
		return []string{contact}
	}
	return []string{}
}

// lastReached returns the clients' addresses that an invoice was last emailed
// to. If that was to make up for a sending that missed somebody, whoever that
// one did reach still counts. The emails are of one invoice, newest first.
func lastReached(emails []store.ListSendingsRow) []string {
	out := []string{}
	reminded, missed := false, false // since then, and whether the latest did not reach everybody
	failed := map[string]bool{}
	for i := 0; i < len(emails); {
		// All of one sending have the same time.
		at, kind := emails[i].CreatedAt, emails[i].Kind
		incomplete, arrived := missed, false
		var reached, failures []string
		for ; i < len(emails) && emails[i].CreatedAt.Equal(at) && emails[i].Kind == kind; i++ {
			address := strings.ToLower(emails[i].Recipient)
			if emails[i].Status == "failed" {
				failures = append(failures, address)
			} else if emails[i].Status == "sent" && !emails[i].Ours {
				if arrived = true; len(out) == 0 || !failed[address] {
					reached = append(reached, emails[i].Recipient)
				}
			}
		}
		for _, address := range failures {
			failed[address] = true
		}
		if kind == mailReminder {
			if !reminded {
				reminded, missed = true, len(failures) > 0
			}
			continue
		}
		reminded, missed = false, false
		// Somebody it was still waiting to go to was sent it again.
		moved := slices.ContainsFunc(emails, func(e store.ListSendingsRow) bool {
			return e.Kind == mailInvoice && e.CreatedAt.After(at) && !e.FirstAt.After(at)
		})
		if len(out) > 0 && arrived && !incomplete && !moved && len(failures) == 0 {
			break
		}
		for _, r := range slices.Backward(reached) {
			if !slices.ContainsFunc(out, func(o string) bool { return strings.EqualFold(o, r) }) {
				out = slices.Insert(out, 0, r)
			}
		}
	}
	return out
}

// reminders plans the next reminder for one unpaid invoice, or all of them.
func (a *App) reminders(ctx context.Context, s store.EmailSetting, invoice *int64) ([]Reminder, error) {
	sent, err := a.q.ListSendings(ctx, invoice)
	if err != nil {
		return nil, err
	}
	of := map[int64][]store.ListSendingsRow{}
	for _, e := range sent {
		of[*e.InvoiceID] = append(of[*e.InvoiceID], e)
	}
	rows, err := a.q.ListRemindable(ctx, invoice)
	out := []Reminder{}
	for _, r := range rows {
		last := lastReached(of[r.ID])
		if !s.Enabled || !s.Reminders || a.canSend() != nil {
			out = append(out, Reminder{State: reminderOff, due: billing.DateOf(*r.DueOn), last: last, row: r})
			continue
		}
		out = append(out, planReminder(r, last, s.ReminderDays, s.RemindersFrom, a.nextReminderDay()))
	}
	return out, err
}

// queueReminders queues every reminder that goes today.
func (a *App) queueReminders(ctx context.Context, s store.EmailSetting) error {
	if !s.Reminders || !a.reminderHours() {
		return nil
	}
	plans, err := a.reminders(ctx, s, nil)
	if err != nil {
		return err
	}
	today := a.today()
	for _, p := range plans {
		if p.State != reminderNext || *p.On != today {
			continue
		}
		err := a.tx(ctx, func(q *store.Queries) error {
			// Locked, so that it cannot be paid or stopped in between.
			inv, err := q.LockInvoice(ctx, p.row.ID)
			if err != nil || inv.Status != Issued || inv.RemindersStopped {
				return err
			}
			if attempts, err := a.attempts(ctx, q, inv.ID); err != nil || attempts[inv.ID] == payProcessing {
				return err
			}
			if wait, err := a.reminderWaits(ctx, q, inv.ID); err != nil || wait {
				return err // it may have been paid in the accounts
			}
			s, err := q.ShareEmailSettings(ctx)
			if err != nil || !s.Enabled || !s.Reminders {
				return err
			}
			client, err := q.GetClient(ctx, inv.ClientID)
			if err != nil || client.RemindersPaused {
				return err
			}
			for _, from := range []*time.Time{inv.RemindersFrom, client.RemindersFrom, s.RemindersFrom} {
				if from != nil && billing.DateOf(*from).After(today) {
					return nil
				}
			}
			n, err := q.AddReminder(ctx, store.AddReminderParams{InvoiceID: inv.ID, Day: p.day, SentOn: today.Time()})
			if err != nil || n == 0 {
				return err
			}
			return a.queueInvoice(ctx, q, s, store.AddEmailParams{Kind: mailReminder, InvoiceID: &inv.ID, ReminderDay: &p.day}, p.To)
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// queueInvoice adds an email about an invoice for each address, and one for
// the company's own records.
func (a *App) queueInvoice(ctx context.Context, q *store.Queries, s store.EmailSetting, e store.AddEmailParams, to []string) error {
	e.NextAt = a.now()
	for _, e.Recipient = range to {
		if err := q.AddEmail(ctx, e); err != nil {
			return err
		}
	}
	if s.CopyTo == "" || slices.ContainsFunc(to, func(t string) bool { return strings.EqualFold(t, s.CopyTo) }) {
		return nil
	}
	e.Recipient, e.IsCopy = s.CopyTo, true
	return q.AddEmail(ctx, e)
}

// InvoiceMail is an invoice to email.
type InvoiceMail struct {
	To      []string `json:"to"`
	Message string   `json:"message"`
}

func (m *InvoiceMail) check() error {
	seen := map[string]bool{}
	list := []string{}
	for _, t := range m.To {
		if strings.TrimSpace(t) == "" {
			continue
		}
		address, err := checkEmail(t)
		if err != nil {
			return invalid("%q is not an email address.", strings.TrimSpace(t))
		}
		if key := strings.ToLower(address); !seen[key] {
			seen[key], list = true, append(list, address)
		}
	}
	if m.To = list; len(list) == 0 {
		return invalid("Enter who it goes to.")
	} else if len(list) > mostTo {
		return invalid("Send it to %d addresses or fewer.", mostTo)
	}
	if !printable(m.Message) {
		return errUnprintable
	}
	return text(&m.Message, "a message", 2000)
}

// emailInvoice queues an issued invoice.
func (a *App) emailInvoice(ctx context.Context, q *store.Queries, inv store.Invoice, m InvoiceMail) error {
	s, err := a.mustSend(ctx, q)
	if err != nil {
		return err
	}
	if err := a.queueInvoice(ctx, q, s, store.AddEmailParams{Kind: mailInvoice, InvoiceID: &inv.ID, Note: m.Message}, m.To); err != nil {
		return err
	}
	// A reminder on the same day would be one too many, even one on its way.
	if err := q.CancelEmails(ctx, store.CancelEmailsParams{Invoice: &inv.ID, Kind: new(mailReminder)}); err != nil {
		return err
	}
	if err := q.SetInvoiceReminders(ctx, store.SetInvoiceRemindersParams{
		ID: inv.ID, RemindersStopped: inv.RemindersStopped, RemindersFrom: a.tomorrow(),
	}); err != nil {
		return err
	}
	return a.record(ctx, q, AreaBilling, "Emailed invoice %04d for %s to %s", *inv.Number, inv.BuyerName, joinWords(m.To))
}

// EmailInvoice sends an issued invoice to a client, with a PDF.
func (a *App) EmailInvoice(ctx context.Context, id int64, m InvoiceMail) error {
	if err := m.check(); err != nil {
		return err
	}
	err := a.tx(ctx, func(q *store.Queries) error {
		inv, err := q.LockInvoice(ctx, id)
		if err != nil {
			return missing(err, "invoice")
		}
		if inv.Status != Issued && inv.Status != Paid {
			return conflict("Only an invoice that has been issued can be emailed.")
		}
		return a.emailInvoice(ctx, q, inv, m)
	})
	if err == nil {
		a.wake()
	}
	return err
}

// InvoiceEmails is everything about an invoice and email, for whoever runs
// billing.
type InvoiceEmails struct {
	On bool `json:"on"`
	InvoiceMail
	History  []SentEmail `json:"history"`
	Reminder *Reminder   `json:"reminder,omitempty"` // only while it is unpaid
}

// InvoiceEmails returns what an invoice was sent, what comes next, and what to
// fill in to email it now.
func (a *App) InvoiceEmails(ctx context.Context, id int64) (InvoiceEmails, error) {
	out := InvoiceEmails{History: []SentEmail{}}
	row, err := a.q.GetInvoice(ctx, id)
	if err != nil {
		return out, missing(err, "invoice")
	}
	s, on, err := a.mailSettings(ctx, a.q)
	if err != nil {
		return out, err
	}
	out.On = on
	client, err := a.q.GetClient(ctx, row.ClientID)
	if err != nil {
		return out, err
	}
	rows, err := a.q.ListInvoiceEmails(ctx, &id)
	if err != nil {
		return out, err
	}
	for _, r := range rows {
		e := SentEmail{ID: r.ID, Kind: r.Kind, To: r.Recipient, Copy: r.IsCopy, Status: r.Status, Problem: r.Problem, At: r.CreatedAt, SentAt: r.SentAt}
		if r.Status == "waiting" && r.Problem != "" {
			e.NextAt = &r.NextAt
		}
		out.History = append(out.History, e)
	}
	var last []string
	if row.Status == Issued {
		plans, err := a.reminders(ctx, s, &id)
		if err != nil {
			return out, err
		}
		if len(plans) > 0 {
			last = plans[0].last
			if plans[0].State != reminderOff {
				out.Reminder = &plans[0]
			}
		}
	}
	out.To = invoiceAddresses(last, client.InvoiceEmail, client.ContactEmail)
	if failed := lastFailed(rows); len(failed) > 0 {
		out.To = failed // whoever got it does not need it twice
	}
	inv, err := a.invoice(ctx, row)
	if err != nil {
		return out, err
	}
	hello := "Hello,"
	if len(out.To) == 1 {
		hello = greeting(client, out.To[0])
	}
	out.Message = hello + "\n\nOur invoice for " + inv.subject() + " is attached.\n\nThank you,\n" + inv.SellerName
	return out, nil
}

// lastFailed returns the addresses that were missed the last time the invoice
// was sent, and by a reminder since, if that was the latest. The emails are
// newest first, and all of one sending have the same time.
func lastFailed(emails []store.Email) []string {
	var out []string
	var latest, last *store.Email
	for _, e := range emails {
		if e.IsCopy {
			continue
		}
		if latest == nil {
			latest = &e
		} else if last.Kind == mailInvoice && !e.CreatedAt.Equal(last.CreatedAt) {
			break
		}
		last = &e
		if e.Status == "failed" && (e.Kind == mailInvoice || e.CreatedAt.Equal(latest.CreatedAt)) && !slices.Contains(out, e.Recipient) {
			out = append(out, e.Recipient)
		}
	}
	slices.Reverse(out)
	return out
}

// subject says what an invoice is for, in a few words: its months, and any
// fixed prices.
func (inv Invoice) subject() string {
	months, names := []string{}, []string{}
	for _, p := range inv.Parts {
		list, what := &names, p.Name
		if p.Month != nil {
			list, what = &months, formatMonth(*p.Month)
		}
		if !slices.Contains(*list, what) {
			*list = append(*list, what)
		}
	}
	return joinWords(append(months, names...))
}

// SetInvoiceReminders stops reminders for one invoice, or starts them again.
func (a *App) SetInvoiceReminders(ctx context.Context, id int64, on bool) error {
	return a.tx(ctx, func(q *store.Queries) error {
		inv, err := q.LockInvoice(ctx, id)
		if err != nil {
			return missing(err, "invoice")
		}
		if inv.Status != Issued {
			return conflict("Only an unpaid invoice has reminders.")
		}
		if inv.RemindersStopped == !on {
			return nil
		}
		p := store.SetInvoiceRemindersParams{ID: id, RemindersStopped: !on, RemindersFrom: inv.RemindersFrom}
		verb := "Stopped"
		if on {
			p.RemindersFrom, verb = a.tomorrow(), "Started"
		} else if err := q.CancelEmails(ctx, store.CancelEmailsParams{Invoice: &id, Kind: new(mailReminder)}); err != nil {
			return err
		}
		if err := q.SetInvoiceReminders(ctx, p); err != nil {
			return err
		}
		return a.record(ctx, q, AreaBilling, "%s reminders about invoice %04d to %s", verb, *inv.Number, inv.BuyerName)
	})
}

// EmailStatus tells whoever runs billing what needs their attention.
type EmailStatus struct {
	On      bool            `json:"on"`
	Problem string          `json:"problem,omitempty"`
	Failed  []FailedInvoice `json:"failed"`
	// NextOn is the next day that reminders go out, if it is soon.
	NextOn *billing.Date      `json:"nextOn"`
	Next   []UpcomingReminder `json:"next"`
}

// FailedInvoice is an unpaid invoice whose latest email did not reach everybody.
type FailedInvoice struct {
	ID     int64 `json:"id"`
	Number int32 `json:"number"`
}

// UpcomingReminder is a reminder that goes out on the next day any do.
type UpcomingReminder struct {
	InvoiceID int64         `json:"invoiceId"`
	Number    int32         `json:"number"`
	Client    string        `json:"clientName"`
	DueOn     billing.Date  `json:"dueOn"`
	To        []string      `json:"to"`
	Total     billing.Pence `json:"totalPence"`
}

// EmailStatus returns problems with email, and the reminders that go next, so
// that a payment nobody has recorded can be caught first.
func (a *App) EmailStatus(ctx context.Context) (EmailStatus, error) {
	out := EmailStatus{Failed: []FailedInvoice{}, Next: []UpcomingReminder{}}
	failed, err := a.q.ListEmailFailures(ctx)
	if err != nil {
		return out, err
	}
	for _, f := range failed {
		out.Failed = append(out.Failed, FailedInvoice{f.ID, *f.Number})
	}
	s, on, err := a.mailSettings(ctx, a.q)
	if err == nil && s.Enabled && !on {
		out.Problem = a.canSend().Error()
	}
	if err != nil || !on {
		return out, err
	}
	out.On, out.Problem = true, s.Problem
	plans, err := a.reminders(ctx, s, nil)
	if err != nil {
		return out, err
	}
	soon := a.today().AddDays(7)
	for _, p := range plans {
		if p.State != reminderNext || p.On.After(soon) || out.NextOn != nil && p.On.After(*out.NextOn) {
			continue
		}
		if out.NextOn == nil || p.On.Before(*out.NextOn) {
			out.NextOn, out.Next = p.On, nil
		}
		out.Next = append(out.Next, UpcomingReminder{p.row.ID, *p.row.Number, p.row.BuyerName, p.due, p.To, 0})
	}
	for i := range out.Next {
		row, err := a.q.GetInvoice(ctx, out.Next[i].InvoiceID)
		if err != nil {
			return out, err
		}
		inv, err := a.invoice(ctx, row)
		if err != nil {
			return out, err
		}
		out.Next[i].Total = inv.Total
	}
	return out, nil
}

// plural writes a count as "1 day" or "3 days".
func plural(n int, unit string) string {
	if n == 1 {
		return "1 " + unit
	}
	return formatID(int64(n)) + " " + unit + "s"
}

// printable reports whether text has nothing in it but words and line breaks.
func printable(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' })
}
