package app

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/morganzwest/hoursettle/internal/billing"
	"github.com/morganzwest/hoursettle/internal/books"
	"github.com/morganzwest/hoursettle/internal/store"
)

const (
	accountingCallback = "/api/accounting/callback"
	booksChecked       = time.Hour      // between looks at what is paid
	booksFresh         = 24 * time.Hour // for reminders to rely on
	accessPurpose      = "accounting access token"
	refreshPurpose     = "accounting refresh token"
	signInLasts        = 15 * time.Minute
	paidLately         = 60 // days in which a payment may still be taken back
)

var (
	errNotConnected = conflict("Hoursettle is not connected to Xero or QuickBooks.")
	errOffHere      = conflict(connectionsWait)
)

// AccountingApp is the company's own app at Xero or QuickBooks. The secret is
// only ever written.
type AccountingApp struct {
	Provider string `json:"provider"` // empty for none yet
	ClientID string `json:"clientId"`
	Secret   string `json:"clientSecret,omitempty"`
	Sandbox  bool   `json:"sandbox"`
}

// BookTax is the rate there that stands for one of ours.
type BookTax struct {
	Rate int64  `json:"rateBasisPoints"`
	Code string `json:"code"`
	Name string `json:"name"`
}

// Accounting is everything about the connection, for an admin.
type Accounting struct {
	AccountingApp
	HasSecret bool   `json:"hasSecret"`
	Redirect  string `json:"redirect"` // to paste into the app there
	NoKey     bool   `json:"noKey"`    // HOURSETTLE_SECRET_KEY is not set
	Off       bool   `json:"off"`      // HOURSETTLE_CONNECTIONS is

	Connected   bool       `json:"connected"`
	Books       string     `json:"books"` // whose they are
	SignedOut   bool       `json:"signedOut"`
	Problem     string     `json:"problem"`
	CheckedAt   *time.Time `json:"checkedAt"`
	Account     string     `json:"account"`
	AccountName string     `json:"accountName"`
	Taxes       []BookTax  `json:"taxes"` // one for each rate in use, the usual one first
	Send        bool       `json:"send"`
	Notice      string     `json:"notice,omitempty"` // from signing in there, once
}

// Accounting returns how the connection is set up.
func (a *App) Accounting(ctx context.Context) (Accounting, error) {
	r, err := a.q.GetAccounting(ctx)
	if err != nil {
		return Accounting{}, err
	}
	out := Accounting{
		AccountingApp: AccountingApp{Provider: r.Provider, ClientID: r.ClientID, Sandbox: r.Sandbox},
		HasSecret:     r.ClientSecret != nil, Redirect: a.url + accountingCallback, NoKey: a.vault == nil, Off: a.connectionsOff,
		Connected: r.BookID != nil, SignedOut: r.SignedOut, Problem: r.Problem, CheckedAt: r.CheckedAt, Taxes: []BookTax{},
	}
	if r.BookID == nil {
		return out, nil
	}
	book, err := a.q.GetBook(ctx, *r.BookID)
	if err != nil {
		return out, err
	}
	out.Books, out.Account, out.AccountName, out.Send = book.Name, book.Account, book.AccountName, book.Send
	out.Taxes, err = a.bookTaxes(ctx, book)
	return out, err
}

// bookTaxes lists the rates that need one there, chosen or not.
func (a *App) bookTaxes(ctx context.Context, book store.Book) ([]BookTax, error) {
	settings, err := a.q.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	rates, err := a.q.ListInvoiceTaxRates(ctx, book.ID)
	if err != nil {
		return nil, err
	}
	chosen, err := taxesOf(book)
	out := []BookTax{}
	add := func(rate int64) {
		if !slices.ContainsFunc(out, func(t BookTax) bool { return t.Rate == rate }) {
			t := chosen[rate]
			t.Rate = rate
			out = append(out, t)
		}
	}
	add(int64(settings.TaxRateBp))
	for _, r := range rates {
		add(int64(r))
	}
	for r := range chosen {
		add(r)
	}
	slices.SortStableFunc(out[1:], func(a, b BookTax) int { return int(b.Rate - a.Rate) })
	return out, err
}

func taxesOf(book store.Book) (map[int64]BookTax, error) {
	out := map[int64]BookTax{}
	return out, json.Unmarshal(book.Taxes, &out)
}

func accountingSecretFor(provider, id string, sandbox bool) string {
	return fmt.Sprintf("accounting secret for %q at %s, sandbox %t", id, provider, sandbox)
}

// UpdateAccountingApp saves the details of the company's app.
func (a *App) UpdateAccountingApp(ctx context.Context, in AccountingApp) error {
	if in.Provider != books.Xero && in.Provider != books.QuickBooks {
		return invalid("Choose Xero or QuickBooks.")
	}
	if a.vault == nil {
		return errNoKey
	}
	if in.Provider == books.Xero {
		in.Sandbox = false
	}
	if err := text(&in.ClientID, "the client ID", 200); err != nil {
		return err
	}
	if err := optional(&in.Secret, "the client secret", 500); err != nil {
		return err
	}
	return a.tx(ctx, func(q *store.Queries) error {
		old, err := q.LockAccounting(ctx)
		if err != nil {
			return err
		}
		same := old.Provider == in.Provider && old.ClientID == in.ClientID && old.Sandbox == in.Sandbox
		if old.BookID != nil && !same {
			return conflict("Disconnect from %s before changing this.", books.Name(old.Provider))
		}
		sealed := old.ClientSecret
		if in.Secret != "" {
			sealed = a.vault.seal(in.Secret, accountingSecretFor(in.Provider, in.ClientID, in.Sandbox))
		} else if sealed == nil {
			return invalid("Enter the client secret.")
		} else if !same {
			return invalid("Enter the client secret again. The saved one is only for the app it was entered for.")
		}
		if err := q.SetAccountingApp(ctx, store.SetAccountingAppParams{
			Provider: in.Provider, ClientID: in.ClientID, ClientSecret: sealed, Sandbox: in.Sandbox,
		}); err != nil {
			return err
		}
		if same && in.Secret == "" {
			return nil
		}
		return a.record(ctx, q, AreaCompany, "Changed the details of the %s app", books.Name(in.Provider))
	})
}

func (a *App) bookService(provider string) books.Service {
	return books.New(provider, a.booksAt, a.http)
}

func (a *App) bookCredentials(r store.Accounting) (books.Credentials, error) {
	c := books.Credentials{ID: r.ClientID, Redirect: a.url + accountingCallback, Sandbox: r.Sandbox}
	if r.Provider == "" || r.ClientSecret == nil {
		return c, conflict("Enter the details of the app first.")
	}
	var err error
	if a.vault == nil {
		return c, errNoKey
	}
	if c.Secret, err = a.vault.open(r.ClientSecret, accountingSecretFor(r.Provider, r.ClientID, r.Sandbox)); err != nil {
		return c, conflict("The saved secret cannot be read, because HOURSETTLE_SECRET_KEY has changed. Enter it again.")
	}
	return c, nil
}

// bookFault turns a problem at the service into something to show.
func bookFault(err error) error {
	if p, ok := errors.AsType[*books.Problem](err); ok {
		return &Error{Conflict, p.Message}
	}
	return err
}

// AccountingFlow is what must be remembered while somebody signs in there.
type AccountingFlow struct {
	State      string    `json:"state"`
	Provider   string    `json:"provider"`
	ClientID   string    `json:"clientId"`
	Connection int64     `json:"connection"` // the one it replaces
	Began      time.Time `json:"began"`
}

// StartAccounting returns where to send the browser to connect.
func (a *App) StartAccounting(ctx context.Context) (string, AccountingFlow, error) {
	if a.connectionsOff {
		return "", AccountingFlow{}, errOffHere
	}
	r, err := a.q.GetAccounting(ctx)
	if err != nil {
		return "", AccountingFlow{}, err
	}
	if r.BookID != nil && !r.SignedOut {
		return "", AccountingFlow{}, conflict("Hoursettle is already connected to %s.", books.Name(r.Provider))
	}
	c, err := a.bookCredentials(r)
	if err != nil {
		return "", AccountingFlow{}, err
	}
	if u, _ := url.Parse(a.url); u.Scheme != "https" && (u.Hostname() != "localhost" || r.Provider == books.QuickBooks && !r.Sandbox) {
		return "", AccountingFlow{}, conflict("%s only sends people back to an address that starts with https://. Set HOURSETTLE_URL to one.", books.Name(r.Provider))
	}
	flow := AccountingFlow{rand.Text(), r.Provider, r.ClientID, r.Connection, a.now()}
	return a.bookService(r.Provider).SignIn(c, flow.State), flow, nil
}

// FinishAccounting connects to the accounts that somebody chose. The answer is
// what the service added to the address they came back to.
func (a *App) FinishAccounting(ctx context.Context, flow AccountingFlow, answer url.Values) error {
	if a.connectionsOff {
		return errOffHere
	}
	if flow.State == "" || subtle.ConstantTimeCompare([]byte(flow.State), []byte(answer.Get("state"))) != 1 {
		return conflict("Connecting did not finish. Start again from this page.")
	}
	name := books.Name(flow.Provider)
	if answer.Get("error") == "access_denied" {
		return conflict("Signing in to %s was cancelled, so nothing is connected.", name)
	} else if answer.Get("code") == "" {
		return conflict("%s did not let Hoursettle in. Check the app's details and the address in it, then try again.", name)
	}
	if a.now().Sub(flow.Began) > signInLasts {
		return conflict("Signing in to %s took too long, so nothing is connected. Start again.", name)
	}
	r, err := a.q.GetAccounting(ctx)
	if err != nil {
		return err
	}
	if r.Provider != flow.Provider || r.ClientID != flow.ClientID || r.Connection != flow.Connection {
		return conflict("Somebody else changed the connection meanwhile, so yours was not finished. Look at how it stands now.")
	}
	c, err := a.bookCredentials(r)
	if err != nil {
		return err
	}
	service := a.bookService(r.Provider)
	tokens, err := service.Exchange(ctx, c, answer.Get("code"))
	if err != nil {
		return bookFault(err)
	}
	forget := func(connection string) {
		if err := service.Forget(context.WithoutCancel(ctx), c, tokens, connection); err != nil {
			a.log.Warn("accounting connection not ended there", "error", err)
		}
	}
	org, err := service.Org(ctx, c, tokens, answer.Get("realmId"))
	if err != nil {
		forget(org.Connection)
		return bookFault(err)
	}
	changed := false
	err = a.tx(ctx, func(q *store.Queries) error {
		now, err := q.LockAccounting(ctx)
		if err != nil {
			return err
		}
		if now.Connection != r.Connection || now.Provider != r.Provider || now.ClientID != r.ClientID {
			// Ending this one there would end theirs, if it is to the same accounts.
			changed = true
			if now.BookID != nil {
				book, err := q.GetBook(ctx, *now.BookID)
				if err != nil {
					return err
				}
				changed = book.Provider != r.Provider || book.OrgID != org.ID
			}
			return conflict("Somebody else changed this meanwhile. Look again.")
		}
		book, err := q.PutBook(ctx, store.PutBookParams{Provider: r.Provider, OrgID: org.ID, Name: org.Name})
		if err != nil {
			return err
		}
		if err := q.ConnectBook(ctx, store.ConnectBookParams{
			BookID: &book.ID, RemoteID: org.Connection, NextCheckAt: new(a.now()), AccessUntil: a.lasts(tokens),
			AccessToken: a.vault.seal(tokens.Access, accessPurpose), RefreshToken: a.vault.seal(tokens.Refresh, refreshPurpose),
		}); err != nil {
			return err
		}
		return a.record(ctx, q, AreaCompany, "Connected %s, for %s", name, org.Name)
	})
	if changed {
		forget(org.Connection)
	}
	a.connecting.wake()
	return err
}

// lasts is when tokens stop working, by Hoursettle's own clock.
func (a *App) lasts(t books.Tokens) *time.Time { return new(a.now().Add(time.Until(t.Until))) }

// DisconnectAccounting ends the connection, here and there. What was sent
// stays in both.
func (a *App) DisconnectAccounting(ctx context.Context) error {
	var r store.Accounting
	err := a.tx(ctx, func(q *store.Queries) error {
		var err error
		if r, err = q.LockAccounting(ctx); err != nil {
			return err
		}
		if r.BookID == nil {
			return errNotConnected
		}
		book, err := q.GetBook(ctx, *r.BookID)
		if err != nil {
			return err
		}
		if err := q.DisconnectBook(ctx); err != nil {
			return err
		}
		return a.record(ctx, q, AreaCompany, "Disconnected %s, for %s", books.Name(r.Provider), book.Name)
	})
	if err != nil || a.connectionsOff {
		return err
	}
	c, err := a.bookCredentials(r)
	if err == nil {
		var t books.Tokens
		if t, err = a.openTokens(r); err == nil {
			err = a.bookService(r.Provider).Forget(context.WithoutCancel(ctx), c, t, r.RemoteID)
		}
	}
	if err != nil {
		a.log.Warn("accounting connection not ended there", "error", err)
	}
	return nil
}

func (a *App) openTokens(r store.Accounting) (t books.Tokens, err error) {
	if t.Access, err = a.vault.open(r.AccessToken, accessPurpose); err == nil {
		t.Refresh, err = a.vault.open(r.RefreshToken, refreshPurpose)
	}
	if err != nil {
		err = conflict("The connection cannot be used, because HOURSETTLE_SECRET_KEY has changed. Disconnect, then connect again.")
	}
	return t, err
}

// link is a connection in use.
type link struct {
	app     *App
	row     store.Accounting
	book    store.Book
	service books.Service
	session books.Session
}

func (l *link) name() string { return books.Name(l.book.Provider) }

// link opens the connection, renewing it first if it is about to run out.
func (a *App) link(ctx context.Context) (*link, error) {
	if a.connectionsOff {
		return nil, errOffHere
	}
	r, err := a.q.GetAccounting(ctx)
	if err != nil {
		return nil, err
	}
	if r.BookID == nil {
		return nil, errNotConnected
	}
	l := &link{app: a, row: r, service: a.bookService(r.Provider)}
	if l.book, err = a.q.GetBook(ctx, *r.BookID); err != nil {
		return nil, err
	}
	if r.SignedOut {
		return nil, &books.Problem{Reason: books.SignedOut, Message: r.Problem}
	}
	t, err := a.openTokens(r)
	if err != nil {
		return nil, err
	}
	l.session = books.Session{Access: t.Access, Org: l.book.OrgID, Sandbox: r.Sandbox}
	if r.AccessUntil.Before(a.now().Add(2 * time.Minute)) {
		return l, l.renew(ctx)
	}
	return l, nil
}

// renewal is new tokens on their way, for all who wait for them.
type renewal struct {
	done       chan struct{}
	connection int64
	access     string
	err        error
}

// renew gets new tokens. The first to ask does it, and the rest wait for what
// it gets. None of them holds a connection to the database meanwhile, as the
// service may be slow.
func (l *link) renew(ctx context.Context) error {
	a, old := l.app, l.session.Access
	for {
		a.renewing.Lock()
		r := a.renewal
		first := r == nil
		if first {
			r = &renewal{done: make(chan struct{})}
			a.renewal = r
		}
		a.renewing.Unlock()
		if first {
			// It finishes even if whoever asked has gone, as the old refresh token
			// may no longer work by then.
			always, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*books.Patience)
			r.connection, r.access, r.err = l.newTokens(always)
			cancel()
			a.renewing.Lock()
			a.renewal = nil
			a.renewing.Unlock()
			close(r.done)
		}
		select {
		case <-r.done:
		case <-ctx.Done():
			return ctx.Err()
		}
		switch {
		case r.err != nil:
			return r.err
		case r.connection != l.row.Connection:
			return errNotConnected
		case first || r.access != old:
			l.session.Access = r.access
			return nil
		}
		// That was the one before, which has just stopped working.
	}
}

// newTokens returns an access token that is newer than the one in use, and
// which connection it is for.
func (l *link) newTokens(ctx context.Context) (int64, string, error) {
	a := l.app
	r, err := a.q.GetAccounting(ctx)
	if err != nil {
		return 0, "", err
	}
	if r.Connection != l.row.Connection {
		return 0, "", errNotConnected
	}
	t, err := a.openTokens(r)
	if err != nil {
		return 0, "", err
	}
	if t.Access != l.session.Access {
		return r.Connection, t.Access, nil // somebody else has just done it
	}
	if r.SignedOut {
		return 0, "", &books.Problem{Reason: books.SignedOut, Message: r.Problem}
	}
	c, err := a.bookCredentials(r)
	if err != nil {
		return 0, "", err
	}
	t, err = l.service.Renew(ctx, c, t.Refresh)
	if books.IsReason(err, books.SignedOut) {
		if e := l.signedOut(ctx, a.q, err.Error()); e != nil {
			return 0, "", e
		}
	}
	if err != nil {
		return 0, "", err
	}
	n, err := a.q.SetTokens(ctx, store.SetTokensParams{
		Connection: r.Connection, AccessUntil: a.lasts(t),
		AccessToken: a.vault.seal(t.Access, accessPurpose), RefreshToken: a.vault.seal(t.Refresh, refreshPurpose),
	})
	if err == nil && n == 0 {
		err = errNotConnected // it was disconnected meanwhile
	}
	return r.Connection, t.Access, err
}

func (l *link) signedOut(ctx context.Context, q *store.Queries, message string) error {
	return q.SetAccountingProblem(ctx, store.SetAccountingProblemParams{Connection: l.row.Connection, Problem: message, SignedOut: true})
}

// ask makes one request. If the service no longer accepts the access token,
// it was not done, so it is asked once more with a new one.
func ask[T any](ctx context.Context, l *link, f func(books.Session) (T, error)) (T, error) {
	out, err := f(l.session)
	if !books.IsReason(err, books.SignedOut) {
		return out, err
	}
	if err := l.renew(ctx); err != nil {
		return out, err
	}
	if out, err = f(l.session); books.IsReason(err, books.SignedOut) {
		if err := l.signedOut(context.WithoutCancel(ctx), l.app.q, err.Error()); err != nil {
			return out, err
		}
	}
	return out, err
}

// AccountingChoices is what an admin chooses from.
type AccountingChoices struct {
	Accounts []books.Choice `json:"accounts"`
	Taxes    []books.Tax    `json:"taxes"`
	// Used are those of Hoursettle's next few invoice numbers that are taken
	// there.
	Used []string `json:"used"`
}

// AccountingChoices asks the service what there is.
func (a *App) AccountingChoices(ctx context.Context) (AccountingChoices, error) {
	l, err := a.link(ctx)
	if err != nil {
		return AccountingChoices{}, bookFault(err)
	}
	return l.choices(ctx)
}

func (l *link) choices(ctx context.Context) (AccountingChoices, error) {
	a, out := l.app, AccountingChoices{Used: []string{}}
	var err error
	if out.Accounts, err = ask(ctx, l, func(s books.Session) ([]books.Choice, error) { return l.service.Accounts(ctx, s) }); err != nil {
		return out, bookFault(err)
	}
	if out.Taxes, err = ask(ctx, l, func(s books.Session) ([]books.Tax, error) { return l.service.Taxes(ctx, s) }); err != nil {
		return out, bookFault(err)
	}
	settings, err := a.q.GetSettings(ctx)
	if err != nil {
		return out, err
	}
	next := []string{}
	for i := range int32(10) {
		next = append(next, invoiceNumber(settings.NextInvoice+i))
	}
	there, err := ask(ctx, l, func(s books.Session) ([]books.Remote, error) { return l.service.Numbered(ctx, s, next...) })
	for _, r := range there {
		if !slices.Contains(out.Used, r.Number) {
			out.Used = append(out.Used, r.Number)
		}
	}
	slices.Sort(out.Used)
	return out, bookFault(err)
}

func invoiceNumber(n int32) string { return fmt.Sprintf("%04d", n) }

// AccountingSettings say how invoices are sent.
type AccountingSettings struct {
	Account string            `json:"account"`
	Taxes   map[string]string `json:"taxes"` // a code there for each rate, in basis points
	Send    bool              `json:"send"`
}

// UpdateAccountingSettings saves where invoices go. What was waiting for them
// is sent.
func (a *App) UpdateAccountingSettings(ctx context.Context, in AccountingSettings) error {
	l, err := a.link(ctx)
	if err != nil {
		return bookFault(err)
	}
	choices, err := l.choices(ctx)
	if err != nil {
		return err
	}
	settings, err := a.q.GetSettings(ctx)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(choices.Accounts, func(c books.Choice) bool { return c.Code == in.Account })
	if i < 0 {
		return invalid("Choose where sales go.")
	}
	chosen, err := taxesOf(l.book)
	if err != nil {
		return err
	}
	taxes := map[int64]BookTax{}
	for rate, code := range in.Taxes {
		n, err := strconv.ParseInt(rate, 10, 64)
		if err != nil {
			return invalid("%q is not a tax rate.", rate)
		}
		if code == "" {
			continue
		}
		j := slices.IndexFunc(choices.Taxes, func(t books.Tax) bool { return t.Code == code && t.Rate == n })
		if j < 0 {
			if chosen[n].Code == code && n != int64(settings.TaxRateBp) {
				continue // an earlier rate, which is no longer offered there
			}
			return invalid("Choose a tax rate of %s for %s.", percent(n), percent(n))
		}
		taxes[n] = BookTax{n, code, choices.Taxes[j].Name}
	}
	if _, ok := taxes[int64(settings.TaxRateBp)]; !ok {
		return invalid("Choose the tax rate for %s.", percent(int64(settings.TaxRateBp)))
	}
	encoded, err := json.Marshal(taxes)
	if err != nil {
		return err
	}
	defer a.connecting.wake()
	return a.tx(ctx, func(q *store.Queries) error {
		r, err := q.ShareAccounting(ctx)
		if err != nil {
			return err
		}
		if r.Connection != l.row.Connection {
			return errOtherBooks // these are choices from the ones before
		}
		if err := q.UpdateBook(ctx, store.UpdateBookParams{
			ID: *r.BookID, Account: in.Account, AccountName: choices.Accounts[i].Name, Taxes: encoded, Send: in.Send,
		}); err != nil {
			return err
		}
		if err := q.RequeueBookInvoices(ctx, store.RequeueBookInvoicesParams{BookID: *r.BookID, NextAt: a.now()}); err != nil {
			return err
		}
		return a.record(ctx, q, AreaCompany, "Changed how invoices go to %s. Sending them when they are issued is %s", books.Name(r.Provider), onOff(in.Send))
	})
}

func percent(basisPoints int64) string {
	return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%d.%02d", basisPoints/100, basisPoints%100), "0"), ".") + "%"
}

// Books is how the invoices in the accounts stand, for whoever runs billing.
type Books struct {
	ID        int64      `json:"id"`      // to choose a contact from
	Service   string     `json:"service"` // Xero or QuickBooks
	Name      string     `json:"name"`    // whose they are
	Off       bool       `json:"off"`     // HOURSETTLE_CONNECTIONS is
	Ready     bool       `json:"ready"`   // an admin has chosen where sales go
	SignedOut bool       `json:"signedOut"`
	Problem   string     `json:"problem"`
	CheckedAt *time.Time `json:"checkedAt"`
	Waiting   int        `json:"waiting"` // to be sent
	// Items are the invoices that need a person.
	Items []BookItem `json:"items"`
	// Unsent are owed, and were issued before this was connected or while
	// sending was off.
	Unsent []BookItem `json:"unsent"`
}

// BookItem is an invoice that needs something done about it.
type BookItem struct {
	InvoiceID  int64  `json:"invoiceId"`
	Number     int32  `json:"number"`
	ClientName string `json:"clientName"`
	Problem    string `json:"problem"`
	Remedy     string `json:"remedy"`
	Sent       bool   `json:"sent"`
	// Only for those that were never sent.
	IssuedOn *billing.Date `json:"issuedOn,omitempty"`
	Total    billing.Pence `json:"totalPence,omitempty"`
}

// Books returns nil if nothing is connected.
func (a *App) Books(ctx context.Context) (*Books, error) {
	r, err := a.q.GetAccounting(ctx)
	if err != nil || r.BookID == nil {
		return nil, err
	}
	book, err := a.q.GetBook(ctx, *r.BookID)
	if err != nil {
		return nil, err
	}
	out := &Books{
		ID: book.ID, Service: books.Name(r.Provider), Name: book.Name, Off: a.connectionsOff, Ready: book.Account != "", SignedOut: r.SignedOut, Problem: r.Problem,
		CheckedAt: r.CheckedAt, Items: []BookItem{}, Unsent: []BookItem{},
	}
	rows, err := a.q.ListBookInvoices(ctx, book.ID)
	if err != nil {
		return nil, err
	}
	for _, i := range rows {
		again := "choose Draft again after that."
		if i.TopUp {
			again = "top up again from the same date, as voiding it takes the hours back."
		}
		item := BookItem{InvoiceID: i.BookInvoice.InvoiceID, Number: *i.Number, ClientName: i.BuyerName, Problem: i.BookInvoice.Problem, Remedy: i.BookInvoice.Remedy}
		switch seen := i.BookInvoice.Seen; {
		case i.BookInvoice.State == bookStopped:
			out.Items = append(out.Items, item)
		case i.BookInvoice.State != bookSent:
			out.Waiting++
		case i.Status == Void:
			item.Sent, item.Problem = true, "It is void here, but still in "+out.Service+". Void it there too."
			if seen == books.Paid || i.BookInvoice.PaidPence > 0 {
				item.Problem = "It is void here, but has been paid in " + out.Service + ". Remove the payment there and void it, or issue it again here."
			}
			out.Items = append(out.Items, item)
		case seen == books.Voided && i.Status == Paid:
			item.Sent, item.Problem = true, "It is paid here, but has been voided or deleted in "+out.Service+". If it was paid, put it back there. If not, mark it as not paid here, then void it."
			out.Items = append(out.Items, item)
		case seen == books.Voided:
			item.Sent, item.Problem = true, "It has been voided or deleted in "+out.Service+", but not here. Void it here too. If it is still owed, "+again
			out.Items = append(out.Items, item)
		default:
			item.Sent, item.Problem = true, fmt.Sprintf("Its total in %s is %s, and here it is %s. Correct it there, or void it here and issue it again.",
				out.Service, formatPence(billing.Pence(*i.BookInvoice.TotalPence)), formatPence(billing.Pence(*i.BookInvoice.OurPence)))
			out.Items = append(out.Items, item)
		}
	}
	unsent, err := a.q.ListNotInBook(ctx, book.ID)
	if err != nil || len(unsent) == 0 {
		return out, err
	}
	list, err := a.Invoices(ctx)
	for _, i := range list {
		if slices.Contains(unsent, i.ID) {
			out.Unsent = append(out.Unsent, BookItem{InvoiceID: i.ID, Number: *i.Number, ClientName: i.ClientName, IssuedOn: i.IssuedOn, Total: i.Total})
		}
	}
	return out, err
}

// InvoiceBook is one invoice in the accounts.
type InvoiceBook struct {
	BookID  int64  `json:"bookId"`
	Service string `json:"service"` // empty if nothing is connected
	Name    string `json:"name"`
	// State is empty if it was never sent, or waiting, sending, stopped or sent.
	State     string        `json:"state"`
	Problem   string        `json:"problem"`
	Remedy    string        `json:"remedy"`
	Contact   string        `json:"contact"` // who it goes to there
	ContactID string        `json:"contactId"`
	CanSend   bool          `json:"canSend"`
	SignedOut bool          `json:"signedOut"`
	Off       bool          `json:"off"`  // HOURSETTLE_CONNECTIONS is
	Seen      string        `json:"seen"` // unpaid, paid or void
	SeenAt    *time.Time    `json:"seenAt"`
	Total     billing.Pence `json:"totalPence"`
	Paid      billing.Pence `json:"paidPence"`
	Differs   bool          `json:"differs"` // its total there is not the one here
	// Waits says that no reminder goes until payments have been checked.
	Waits bool `json:"waits"`
	// Old are accounts it is in that are no longer connected.
	Old []OldBook `json:"old"`
}

// OldBook is a set of accounts that is no longer connected.
type OldBook struct {
	Service string `json:"service"`
	Name    string `json:"name"`
}

// InvoiceBook returns how an invoice stands in the accounts.
func (a *App) InvoiceBook(ctx context.Context, id int64) (InvoiceBook, error) {
	out := InvoiceBook{Old: []OldBook{}}
	inv, err := a.q.GetInvoice(ctx, id)
	if err != nil {
		return out, missing(err, "invoice")
	}
	old, err := a.q.ListOldBooks(ctx, id)
	if err != nil {
		return out, err
	}
	for _, o := range old {
		out.Old = append(out.Old, OldBook{books.Name(o.Provider), o.Name})
	}
	r, err := a.q.GetAccounting(ctx)
	if err != nil || r.BookID == nil {
		return out, err
	}
	book, err := a.q.GetBook(ctx, *r.BookID)
	if err != nil {
		return out, err
	}
	out.BookID, out.Service, out.Name, out.SignedOut, out.Off = book.ID, books.Name(r.Provider), book.Name, r.SignedOut, a.connectionsOff
	if c, err := a.q.GetBookContact(ctx, store.GetBookContactParams{BookID: book.ID, ClientID: inv.ClientID}); err == nil {
		out.Contact, out.ContactID = c.Name, c.RemoteID
	} else if !noRows(err) {
		return out, err
	}
	full, err := a.invoice(ctx, inv)
	if err != nil {
		return out, err
	}
	out.CanSend = (inv.Status == Issued || inv.Status == Paid) && full.Total > 0 && book.Account != "" && !a.connectionsOff
	b, err := a.q.GetBookInvoice(ctx, store.GetBookInvoiceParams{BookID: book.ID, InvoiceID: id})
	if noRows(err) {
		return out, nil
	} else if err != nil {
		return out, err
	}
	out.State, out.Problem, out.Remedy = b.State, b.Problem, b.Remedy
	out.Seen, out.SeenAt, out.Paid = b.Seen, b.SeenAt, billing.Pence(b.PaidPence)
	if out.Problem == "" && b.State != "sent" {
		out.Problem = r.Problem
	}
	if a.connectionsOff && b.State != "sent" {
		out.Problem = connectionsWait
	}
	if b.TotalPence != nil {
		out.Total = billing.Pence(*b.TotalPence)
		out.Differs = out.Total != full.Total && b.Seen != books.Voided
	}
	if b.State == "sent" {
		out.CanSend = false
		if inv.Status == Issued {
			out.Waits, err = a.reminderWaits(ctx, a.q, id)
		}
	}
	return out, err
}

func (a *App) reminderWaits(ctx context.Context, q *store.Queries, invoice int64) (bool, error) {
	return q.ReminderMustWait(ctx, store.ReminderMustWaitParams{InvoiceID: invoice, Before: a.now().Add(-booksFresh)})
}
