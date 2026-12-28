package app

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/morganzwest/hoursettle/internal/billing"
	"github.com/morganzwest/hoursettle/internal/store"
	"github.com/morganzwest/hoursettle/internal/stripe"
)

// A payment goes from creating to open once Stripe has a page for it. From
// there it is closed if nobody used the page, or paid, by way of processing if
// that takes days, which can also end in failed. It never goes back. Only
// Stripe says that a page is closed, and money that arrives is believed at any
// time, so none is lost sight of.
const (
	payCreating   = "creating"
	payOpen       = "open"
	payProcessing = "processing"
	payClosed     = "closed"
	payFailed     = "failed"
	payPaid       = "paid"
)

// Why a manager should look at a payment. The first four are money to send
// back, or at least to look at. The next three have not arrived, and two will
// not.
const (
	payVoid     = "void"     // the invoice was voided first
	payTwice    = "twice"    // it had been paid already
	payMismatch = "mismatch" // not what was asked for
	payUnknown  = "unknown"  // there is no record of asking for it
	paySlow     = "slow"     // it set off long ago
	payLost     = "lost"     // Stripe does not know of it
	payUnsure   = "unsure"   // its page closed long ago, and Stripe cannot be asked
	payNever    = "failed"   // it took days, and then failed
	payMarked   = "marked"   // so did this, after the invoice was marked as paid
	payPart     = "part"     // money too, for one that is partly paid or void in the accounts
	payRemoved  = "removed"  // and for one that was paid twice, until the accounts took theirs back
	payUnpaid   = "unpaid"   // or that they made unpaid, after somebody said that this did not count
)

const (
	payPageLasts   = time.Hour
	payOpening     = time.Minute     // at most, for Stripe to make a page
	payOpenCheck   = 2 * time.Minute // between asking about an open page
	paySlowCheck   = 6 * time.Hour   // and about a slow payment
	payTooSlow     = 14 * 24 * time.Hour
	payTooOld      = 24 * time.Hour  // after a page has closed
	payMessage     = 5 * time.Minute // at most, for a message to come
	payLeast       = 30              // pence. Stripe takes no less, or more
	payMost        = 999_999_99
	stripeKeyUse   = "stripe key"
	stripeSignUse  = "stripe webhook secret"
	stripeCheckRef = "check" // instead of a payment, when trying a key
)

// StripeEvents are the messages Hoursettle needs from Stripe.
var StripeEvents = []string{
	"checkout.session.completed", "checkout.session.async_payment_succeeded", "checkout.session.async_payment_failed", "checkout.session.expired",
}

// StripeSettings turn online payment on or off. The secrets are only ever sent
// in, and an empty one keeps the one stored.
type StripeSettings struct {
	Enabled bool   `json:"enabled"`
	Key     string `json:"key"`
	Secret  string `json:"webhookSecret"`
	Remove  bool   `json:"remove"` // both, which needs it to be off
}

// StripePanel is the online payment page.
type StripePanel struct {
	Enabled    bool       `json:"enabled"`
	HasKey     bool       `json:"hasKey"`
	KeyHint    string     `json:"keyHint"` // its last characters
	Live       bool       `json:"live"`
	HasSecret  bool       `json:"hasSecret"`
	Webhook    string     `json:"webhook"` // the address to give Stripe
	Events     []string   `json:"events"`
	HeardAt    *time.Time `json:"heardAt"` // when Stripe last sent a message
	Missed     bool       `json:"missed"`  // something was paid since, and it did not say so
	Problem    string     `json:"problem,omitempty"`
	Blocked    string     `json:"blocked,omitempty"` // why it cannot be turned on
	Unfinished int        `json:"unfinished"`        // payments on their way, or with a page open
	// Why clients would not see "Pay" even so.
	PortalOff      bool `json:"portalOff"`
	InvoicesHidden bool `json:"invoicesHidden"` // for every client, unless one has its own settings
}

// StripePanel returns everything on the online payment page.
func (a *App) StripePanel(ctx context.Context) (StripePanel, error) {
	s, err := a.q.GetStripeSettings(ctx)
	if err != nil {
		return StripePanel{}, err
	}
	out := StripePanel{
		Enabled: s.Enabled, HasKey: s.ApiKey != nil, KeyHint: s.KeyHint, Live: s.Live, HasSecret: s.WebhookSecret != nil,
		Webhook: a.url + "/api/stripe/webhook", Events: StripeEvents, HeardAt: s.HeardAt, Problem: s.Problem,
	}
	if err := a.canPay(); err != nil {
		out.Blocked = err.Error()
	}
	row, err := a.q.GetPortalSettings(ctx)
	if err != nil {
		return out, err
	}
	portal, err := toPortalSettings(row)
	if err != nil {
		return out, err
	}
	out.PortalOff, out.InvoicesHidden = !portal.Enabled, !portal.View.Invoices
	if out.Missed, err = a.q.MissedMessage(ctx, a.now().Add(-payMessage)); err != nil {
		return out, err
	}
	rows, err := a.q.ListUnfinishedPayments(ctx)
	out.Unfinished = len(rows)
	return out, err
}

// canPay says why online payment cannot be used at all, if it cannot.
func (a *App) canPay() error {
	switch {
	case a.connectionsOff:
		return conflict("HOURSETTLE_CONNECTIONS is off on the server, so nothing is sent to Stripe.")
	case a.vault == nil:
		return errNoKey
	}
	return nil
}

func (a *App) stripe(key string) stripe.Client { return stripe.Client{HTTP: a.stripeHTTP, Key: key} }

// storedStripe is Stripe with the stored key.
func (a *App) storedStripe(s store.StripeSetting) (stripe.Client, error) {
	key, err := a.vault.open(s.ApiKey, stripeKeyUse)
	return a.stripe(key), err
}

var (
	stripeKey    = regexp.MustCompile(`^(sk|rk)_(live|test)_[A-Za-z0-9]{8,250}$`)
	stripeSecret = regexp.MustCompile(`^whsec_[A-Za-z0-9+/=_-]{4,250}$`)
)

// What asking Stripe about a payment page can show, and show to be mended.
var (
	errNoStripe = conflict("Stripe could not be reached. Try again in a few minutes.")
	errBadKey   = conflict("Stripe does not accept the key. Copy it again, or make a new one.")
	errKeyLost  = conflict("The saved key cannot be read, because HOURSETTLE_SECRET_KEY has changed. Enter the key and the signing secret again.")
)

// stripeFault turns a problem with Stripe into one that an admin can act on.
func stripeFault(err error) error {
	p, ok := errors.AsType[*stripe.Problem](err)
	if !ok {
		return err
	}
	switch p.Reason {
	case stripe.BadKey:
		return errBadKey
	case stripe.NotAllowed:
		return conflict("The key is not allowed to open payment pages. Give it Write for Checkout Sessions in Stripe.")
	case stripe.Unavailable:
		return errNoStripe
	}
	return conflict("Stripe did not accept that. It said: %s", p.Message)
}

func isStripe(err error, reason stripe.Reason) bool {
	p, ok := errors.AsType[*stripe.Problem](err)
	return ok && p.Reason == reason
}

// UpdateStripe changes the keys, and turns online payment on or off. Turning
// it on opens a payment page and closes it again, to see that the key works.
// Stripe sends a message about that, which shows whether the webhook does.
func (a *App) UpdateStripe(ctx context.Context, in StripeSettings) error {
	in.Key, in.Secret = strings.TrimSpace(in.Key), strings.TrimSpace(in.Secret)
	switch {
	case in.Remove && (in.Enabled || in.Key != "" || in.Secret != ""):
		return invalid("Turn online payment off to remove the keys.")
	case strings.HasPrefix(in.Key, "pk_"):
		return invalid("That is the publishable key. Use a restricted key, which starts with rk_, or the secret key.")
	case in.Key != "" && !stripeKey.MatchString(in.Key):
		return invalid("Enter a Stripe key, which starts with rk_live_ or sk_live_.")
	case in.Secret != "" && !stripeSecret.MatchString(in.Secret):
		return invalid("Enter the webhook's signing secret, which starts with whsec_.")
	}
	if in.Enabled || in.Key != "" || in.Secret != "" {
		if err := a.canPay(); err != nil {
			return err
		}
	}
	old, err := a.q.GetStripeSettings(ctx)
	if err != nil {
		return err
	}
	next := store.UpdateStripeSettingsParams{
		Enabled: in.Enabled, ApiKey: old.ApiKey, WebhookSecret: old.WebhookSecret, KeyHint: old.KeyHint, Live: old.Live, HeardAt: old.HeardAt,
	}
	if !in.Enabled && in.Key == "" && shownByAnswer(old.Problem) {
		next.Problem = old.Problem // nothing is tried now that would show it is over
	}
	if in.Secret != "" {
		next.WebhookSecret, next.HeardAt = a.vault.seal(in.Secret, stripeSignUse), nil
	}
	client, followed := a.stripe(in.Key), map[pgtype.UUID]bool{}
	if in.Key != "" {
		next.ApiKey, next.HeardAt = a.vault.seal(in.Key, stripeKeyUse), nil
		next.KeyHint, next.Live = in.Key[len(in.Key)-4:], strings.Contains(in.Key, "_live_")
		if followed, err = a.sameAccount(ctx, client); err != nil {
			return err
		}
	}
	if in.Remove {
		next = store.UpdateStripeSettingsParams{}
	}
	var trial stripe.Session
	if in.Enabled {
		switch {
		case next.ApiKey == nil:
			return invalid("Enter the Stripe key.")
		case next.WebhookSecret == nil:
			return invalid("Enter the webhook's signing secret.")
		case next.Live && !strings.HasPrefix(a.url, "https://") && !a.pretend:
			return conflict("A live key needs Hoursettle to have an HTTPS address. Set HOURSETTLE_URL first.")
		}
		if in.Key == "" {
			if client, err = a.storedStripe(old); err != nil {
				return errKeyLost
			}
		}
		if in.Secret == "" {
			if _, err := a.vault.open(old.WebhookSecret, stripeSignUse); err != nil {
				return conflict("The saved signing secret cannot be read, because HOURSETTLE_SECRET_KEY has changed. Enter it again.")
			}
		}
		if in.Key != "" || in.Secret != "" || !old.Enabled || old.Problem != "" {
			trial, err = client.Open(ctx, stripe.Page{
				ID: rand.Text(), Name: "Checking the connection", Description: "Checking the connection from Hoursettle", Pence: 1_00,
				Success: a.url, Cancel: a.url, Expires: a.now().Add(payPageLasts),
				Metadata: map[string]string{"hoursettle": uuidText(old.Installation), "payment": stripeCheckRef},
			})
			if err != nil {
				return stripeFault(err)
			}
		}
	}
	err = a.tx(ctx, func(q *store.Queries) error {
		now, err := q.LockStripeSettings(ctx)
		if err != nil {
			return err
		}
		if now.Enabled != old.Enabled || !bytes.Equal(now.ApiKey, old.ApiKey) || !bytes.Equal(now.WebhookSecret, old.WebhookSecret) {
			return conflict("Somebody else has just changed this. Open the page again.")
		}
		if in.Key != "" || in.Remove {
			rows, err := q.ListUnfinishedPayments(ctx)
			if err != nil {
				return err
			}
			if in.Remove && len(rows) > 0 {
				return conflict("Some payments have not finished yet. Remove the keys once they are.")
			}
			// A page that was opened since, with the old key.
			for _, p := range rows {
				if !followed[p.ID] {
					return conflict("A client is opening a payment page now. Try again in a minute.")
				}
			}
		}
		if err := q.UpdateStripeSettings(ctx, next); err != nil {
			return err
		}
		if old.Enabled != in.Enabled {
			if err := a.record(ctx, q, AreaCompany, "Turned online payment %s", onOff(in.Enabled)); err != nil {
				return err
			}
		}
		if in.Remove {
			return a.record(ctx, q, AreaCompany, "Removed the Stripe keys")
		}
		var what changes
		what.add(in.Key != "", "Stripe key")
		what.add(in.Secret != "", "webhook's signing secret")
		if len(what) == 0 {
			return nil
		}
		return a.record(ctx, q, AreaCompany, "Changed the %s", what)
	})
	if err == nil && !in.Enabled {
		// Outside the transaction, as whoever opens a page locks the payment
		// first and then the settings.
		_, err = a.q.CheckPaymentsNow(ctx, store.CheckPaymentsNowParams{Now: a.now()})
	}
	// Whatever became of it, the page is not for anybody to use. This comes
	// last so that the new secret is there to check the message with.
	if trial.ID != "" {
		if _, err := client.Expire(ctx, trial.ID); err != nil {
			a.log.Warn("payment page not closed after checking the key", "error", err)
		}
	}
	wake(a.paying)
	return err
}

// sameAccount refuses a key that could not follow the payments already made. It
// returns those that it can.
func (a *App) sameAccount(ctx context.Context, client stripe.Client) (map[pgtype.UUID]bool, error) {
	rows, err := a.q.ListUnfinishedPayments(ctx)
	if err != nil {
		return nil, err
	}
	followed, tried := map[pgtype.UUID]bool{}, false
	for _, p := range rows {
		if p.SessionID == nil {
			continue // it is being opened now
		}
		followed[p.ID] = true
		// They are all from one account, so one is enough.
		if tried || p.Problem == payLost {
			continue
		}
		tried = true
		if _, err := client.Get(ctx, *p.SessionID); isStripe(err, stripe.Missing) {
			return nil, conflict("That key is for another Stripe account, or the other mode, and %s not finished yet. Turn online payment off, and change the key once they are.",
				map[bool]string{true: "a payment has", false: "some payments have"}[len(rows) == 1])
		} else if err != nil {
			return nil, stripeFault(err)
		}
	}
	return followed, nil
}

func uuidText(id pgtype.UUID) string { return id.String() }

// takesPayments reports whether clients can pay online.
func (a *App) takesPayments(s store.StripeSetting) bool {
	return s.Enabled && s.Live && a.canPay() == nil
}

// payable reports whether an invoice can be paid online, by a client who can
// see it.
func (a *App) payable(ctx context.Context, s store.StripeSetting, inv Invoice) (bool, error) {
	if !a.takesPayments(s) || inv.Status != Issued || inv.Total < payLeast || inv.Total > payMost {
		return false, nil
	}
	part, err := a.q.MuchPaidInBooks(ctx, inv.ID)
	return !part, err
}

// mayBePaid reports whether an invoice may have a payment page. One that is
// partly paid in the accounts, or void there, may not: the page would ask for
// all of it.
func (a *App) mayBePaid(ctx context.Context, q *store.Queries, s store.StripeSetting, inv store.Invoice) (bool, error) {
	if !a.takesPayments(s) || inv.Status != Issued || !shownInPortal(inv) {
		return false, nil
	}
	part, err := q.MuchPaidInBooks(ctx, inv.ID)
	return !part, err
}

// PortalInvoiceView is an invoice as its client sees it.
type PortalInvoiceView struct {
	Invoice
	// Payment is left out for a company that takes none online.
	Payment *PortalPayment `json:"payment,omitempty"`
}

// PortalPayment is where paying online stands.
type PortalPayment struct {
	CanPay bool `json:"canPay"`
	// Failed means that the last one did not go through.
	Failed bool `json:"failed,omitempty"`
}

// PortalInvoicePage returns an invoice, and whether it can be paid online.
func (a *App) PortalInvoicePage(ctx context.Context, clientID, id int64) (PortalInvoiceView, error) {
	inv, err := a.PortalInvoice(ctx, clientID, id)
	out := PortalInvoiceView{Invoice: inv}
	if err != nil {
		return out, err
	}
	s, err := a.q.GetStripeSettings(ctx)
	if err != nil {
		return out, err
	}
	attempts, err := a.attempts(ctx, a.q, id)
	if err != nil || inv.Status != Issued {
		return out, err
	}
	can, err := a.payable(ctx, s, inv)
	if err != nil {
		return out, err
	}
	p := PortalPayment{CanPay: can && attempts[id] != payProcessing, Failed: attempts[id] == payFailed}
	if p != (PortalPayment{}) {
		out.Payment = &p
	}
	return out, nil
}

var (
	errNoPay    = conflict("This invoice cannot be paid online.")
	errPayLater = conflict("Online payment is not working at the moment. Try again later, or pay as the invoice says.")
	errArriving = conflict("A payment for this invoice is already on its way.")
)

// Pay returns the address of a page in Stripe where an invoice can be paid.
// There is one at a time for each invoice, however many people ask.
func (a *App) Pay(ctx context.Context, c Contact, id int64) (string, error) {
	// They may close the browser, but what has begun should be noted.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 40*time.Second)
	defer cancel()
	for range 3 {
		address, err := a.payPage(ctx, c, id)
		if err != nil || address != "" {
			return address, err
		}
	}
	return "", errPayLater
}

// payPage returns nothing if the page that was open has just closed, so that
// it is worth asking again.
func (a *App) payPage(ctx context.Context, c Contact, id int64) (string, error) {
	inv, err := a.PortalInvoice(ctx, c.ClientID, id)
	if err != nil {
		return "", err
	}
	s, err := a.q.GetStripeSettings(ctx)
	if err != nil {
		return "", err
	}
	if inv.Status == Paid {
		return "", conflict("This invoice has been paid.")
	}
	if can, err := a.payable(ctx, s, inv); err != nil {
		return "", err
	} else if !can {
		return "", errNoPay
	}
	client, err := a.storedStripe(s)
	if err != nil {
		return "", a.stripeTrouble(ctx, s, err)
	}

	p := store.AddPaymentParams{
		ID: newUUID(), InvoiceID: &id, AmountPence: int64(inv.Total), OpenedByName: c.Name, OpenedByEmail: c.Email,
		CreatedAt: a.now(), ExpiresAt: a.now().Add(payPageLasts), NextCheckAt: a.now().Add(payOpening),
	}
	var open *store.Payment
	err = a.tx(ctx, func(q *store.Queries) error {
		row, err := q.LockInvoice(ctx, id)
		if err != nil {
			return missing(err, "invoice")
		} else if can, err := a.mayBePaid(ctx, q, s, row); err != nil {
			return err
		} else if !can {
			return errNoPay
		}
		active, err := q.LockActivePayment(ctx, &id)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
		case err != nil:
			return err
		case active.Status == payProcessing:
			return errArriving
		case active.Status == payOpen:
			open = &active
			return nil
		case active.CreatedAt.After(a.now().Add(-payOpening)):
			return conflict("Somebody is opening the payment page now. Try again in a moment.")
		default:
			// It was left behind, and nobody was ever given its address.
			active.Status, active.FinishedAt = payClosed, new(a.now())
			if err := savePayment(ctx, q, active); err != nil {
				return err
			}
		}
		// While this is held the key cannot change, and once it is not, whoever
		// changes it can see this payment.
		if now, err := q.ShareStripeSettings(ctx); err != nil {
			return err
		} else if !bytes.Equal(now.ApiKey, s.ApiKey) {
			return errPayLater
		}
		return q.AddPayment(ctx, p)
	})
	if err != nil {
		return "", err
	}

	// Nothing is locked while waiting for Stripe.
	if open != nil {
		page, err := client.Get(ctx, *open.SessionID)
		if isStripe(err, stripe.Missing) {
			return "", cmp.Or(a.checkFailed(ctx, *open, true), errPayLater)
		} else if err != nil {
			return "", a.stripeTrouble(ctx, s, err)
		} else if page.Status == "open" && page.URL != "" {
			return page.URL, nil
		}
		return "", a.settlePayment(ctx, page, false)
	}
	page, err := client.Open(ctx, stripe.Page{
		ID: uuidText(p.ID), Name: inv.title(), Description: inv.title() + " to " + inv.BuyerName, Pence: p.AmountPence,
		Success: a.url + "/portal/invoices/" + formatID(id) + "?paid=1", Cancel: a.url + "/portal/invoices/" + formatID(id), Expires: p.ExpiresAt,
		Metadata: map[string]string{"hoursettle": uuidText(s.Installation), "payment": uuidText(p.ID), "invoice": formatInvoice(*inv.Number)},
	})
	if err != nil {
		if err := a.changePayment(ctx, p.ID, func(_ *store.Queries, _ *store.Invoice, p *store.Payment) error {
			p.Status, p.FinishedAt = payClosed, new(a.now())
			return nil
		}); err != nil {
			return "", err
		}
		return "", a.stripeTrouble(ctx, s, err)
	}
	wanted := true
	err = a.changePayment(ctx, p.ID, func(q *store.Queries, row *store.Invoice, p *store.Payment) error {
		now, err := q.ShareStripeSettings(ctx)
		if err != nil {
			return err
		}
		p.SessionID, p.Status, p.NextCheckAt = &page.ID, payOpen, a.now().Add(payOpenCheck)
		if wanted, err = a.mayBePaid(ctx, q, now, *row); err == nil && !wanted {
			p.NextCheckAt = a.now() // to close it
		}
		return err
	})
	if err != nil {
		return "", err
	}
	if !wanted {
		wake(a.paying)
		return "", errNoPay
	}
	return page.URL, a.stripeWorks(ctx, s)
}

func newUUID() pgtype.UUID {
	id := pgtype.UUID{Valid: true}
	_, _ = rand.Read(id.Bytes[:])
	id.Bytes[6], id.Bytes[8] = id.Bytes[6]&0x0f|0x40, id.Bytes[8]&0x3f|0x80
	return id
}

// stripeTrouble notes a problem for whoever can fix it, and tells the client
// only that it does not work.
func (a *App) stripeTrouble(ctx context.Context, s store.StripeSetting, err error) error {
	a.log.Warn("stripe did not work", "error", err)
	what := stripeFault(err)
	if !isProblem(what) {
		what = errKeyLost
	}
	if what == error(errNoStripe) && s.Problem != "" && !shownByAnswer(s.Problem) {
		return errPayLater // that would be forgotten once Stripe is back
	}
	if err := a.q.SetStripeProblem(ctx, store.SetStripeProblemParams{Problem: what.Error(), ApiKey: s.ApiKey}); err != nil {
		return err
	}
	return errPayLater
}

// stripeAnswers clears a problem that is over because Stripe answered about a
// page. That it lets new ones be opened is only known once one is.
func (a *App) stripeAnswers(ctx context.Context, s store.StripeSetting) error {
	if s.Enabled && !shownByAnswer(s.Problem) {
		return nil
	}
	return a.stripeWorks(ctx, s)
}

// shownByAnswer reports whether any answer from Stripe shows that a problem is
// over.
func shownByAnswer(problem string) bool {
	return slices.Contains([]string{errNoStripe.Error(), errBadKey.Error(), errKeyLost.Error()}, problem)
}

func (a *App) stripeWorks(ctx context.Context, s store.StripeSetting) error {
	if s.Problem == "" {
		return nil
	}
	return a.q.SetStripeProblem(ctx, store.SetStripeProblemParams{ApiKey: s.ApiKey})
}

// changePayment locks a payment, after its invoice if it has one, and saves
// what fn makes of it.
func (a *App) changePayment(ctx context.Context, id pgtype.UUID, fn func(*store.Queries, *store.Invoice, *store.Payment) error) error {
	p, err := a.q.GetPayment(ctx, id)
	if err != nil {
		return missing(err, "payment")
	}
	return a.tx(ctx, func(q *store.Queries) error {
		var inv *store.Invoice
		if p.InvoiceID != nil {
			row, err := q.LockInvoice(ctx, *p.InvoiceID)
			if err != nil {
				return err
			}
			inv = &row
		}
		p, err := q.LockPayment(ctx, id)
		if err != nil {
			return err
		}
		if err := fn(q, inv, &p); err != nil {
			return err
		}
		return savePayment(ctx, q, p)
	})
}

func savePayment(ctx context.Context, q *store.Queries, p store.Payment) error {
	return q.UpdatePayment(ctx, store.UpdatePaymentParams{
		ID: p.ID, SessionID: p.SessionID, Status: p.Status, ProcessingAt: p.ProcessingAt, FinishedAt: p.FinishedAt, NextCheckAt: p.NextCheckAt,
		ChecksFailed: p.ChecksFailed, Received: p.Received, Currency: p.Currency, Reference: p.Reference, PayerEmail: p.PayerEmail,
		Problem: p.Problem, DealtWithAt: p.DealtWithAt, DealtWithBy: p.DealtWithBy,
	})
}

// asStripe returns a context in which changes are recorded as made by Stripe.
func asStripe(ctx context.Context) context.Context {
	return context.WithValue(ctx, actorKey{}, actor{name: "Stripe"})
}

var (
	// ErrStripeSignature means that a message was not from Stripe.
	ErrStripeSignature = invalid("The signature is not right.")
	// ErrStripeUnready means that nobody can tell, because of how the server
	// is set up.
	ErrStripeUnready = errors.New("messages from Stripe cannot be read")
)

// StripeEvent takes a message from Stripe. It can come twice, late or in any
// order. Any error but ErrStripeSignature has Stripe send it again.
func (a *App) StripeEvent(ctx context.Context, body []byte, signature string) error {
	s, err := a.q.GetStripeSettings(ctx)
	if err != nil {
		return err
	}
	if s.WebhookSecret == nil {
		return ErrStripeSignature
	}
	if a.connectionsOff {
		return fmt.Errorf("%w: HOURSETTLE_CONNECTIONS is off", ErrStripeUnready)
	}
	secret, err := a.vault.open(s.WebhookSecret, stripeSignUse)
	if err != nil {
		return fmt.Errorf("%w: %s", ErrStripeUnready, err)
	}
	event, err := stripe.Read(body, signature, secret, a.now())
	if errors.Is(err, stripe.ErrSignature) {
		return ErrStripeSignature
	} else if err != nil {
		return err
	}
	if err := a.q.StripeHeard(ctx, new(a.now())); err != nil {
		return err
	}
	// The account may be used for other things, or by another copy of this.
	if event.Session.Object != "checkout.session" || event.Session.Metadata["hoursettle"] != uuidText(s.Installation) {
		return nil
	}
	return a.settlePayment(ctx, event.Session, event.Type == "checkout.session.async_payment_failed")
}

// settlePayment takes in what Stripe says about a payment page, whether it
// sent a message or was asked.
func (a *App) settlePayment(ctx context.Context, s stripe.Session, failed bool) error {
	ctx = asStripe(ctx)
	var id pgtype.UUID
	if err := id.Scan(s.Metadata["payment"]); err != nil {
		return nil // from trying the key
	}
	if _, err := a.q.GetPayment(ctx, id); errors.Is(err, pgx.ErrNoRows) {
		return a.unknownPayment(ctx, id, s)
	} else if err != nil {
		return err
	}
	return a.changePayment(ctx, id, func(q *store.Queries, inv *store.Invoice, p *store.Payment) error {
		p.ChecksFailed = 0
		if p.Problem == payLost || p.Problem == payUnsure {
			p.Problem = "" // so it does know of it
		}
		waiting := p.Status == payCreating || p.Status == payOpen
		if p.Status == payClosed && s.Status == "complete" && !s.Paid() && !failed {
			// Somebody said that nothing came of it, but it is on its way. If
			// another has begun since, there is only this one's end to wait for.
			_, err := q.LockActivePayment(ctx, p.InvoiceID)
			if waiting = errors.Is(err, pgx.ErrNoRows); !waiting {
				return err
			}
			p.FinishedAt, p.DealtWithAt, p.DealtWithBy = nil, nil, ""
		}
		switch {
		case p.Status == payPaid:
			return nil
		case s.Paid():
			return a.paymentArrived(ctx, q, inv, p, s)
		case failed && (waiting || p.Status == payProcessing):
			if err := a.paymentFailed(ctx, q, inv, p); err != nil {
				return err
			}
			if p.Problem = payNever; inv != nil && inv.Status == Paid {
				p.Problem = payMarked
			}
		case s.Status == "expired" && waiting:
			p.Status, p.FinishedAt = payClosed, new(a.now())
		case s.Status == "complete" && waiting:
			p.SessionID, p.Status, p.ProcessingAt, p.NextCheckAt = &s.ID, payProcessing, new(a.now()), a.now().Add(paySlowCheck)
			p.PayerEmail, p.Reference = clip(s.Customer.Email), clip(s.PaymentIntent)
			// Nobody is chased for money that is on its way.
			return q.CancelEmails(ctx, store.CancelEmailsParams{Invoice: p.InvoiceID, Kind: new(mailReminder)})
		}
		return nil
	})
}

// clip keeps what somebody else wrote to a sensible length.
func clip(s string) string {
	if r := []rune(s); len(r) > 254 {
		return string(r[:254])
	}
	return s
}

func (a *App) paymentArrived(ctx context.Context, q *store.Queries, inv *store.Invoice, p *store.Payment, s stripe.Session) error {
	// A page belongs to one payment. If this is another one, neither is right.
	same := p.SessionID == nil || *p.SessionID == s.ID
	if same {
		p.SessionID = &s.ID
	}
	p.Status, p.FinishedAt, p.Received, p.Currency = payPaid, new(a.now()), s.Amount, clip(s.Currency)
	p.PayerEmail, p.Reference, p.Problem = clip(s.Customer.Email), clip(s.PaymentIntent), ""
	p.DealtWithAt, p.DealtWithBy = nil, "" // as one that would not come
	switch {
	case !same || inv == nil || !s.Live || s.Amount == nil || *s.Amount != p.AmountPence || s.Currency != "gbp":
		p.Problem = payMismatch
	case inv.Status == Void:
		p.Problem = payVoid
	case inv.Status != Issued:
		p.Problem = payTwice
	}
	if p.Problem != "" {
		number := "that is not on record"
		if inv != nil && inv.Number != nil {
			number = fmt.Sprintf("%04d to %s", *inv.Number, inv.BuyerName)
		}
		return a.record(ctx, q, AreaBilling, "Took a payment for invoice %s that needs looking at", number)
	}
	if part, err := q.MuchPaidInBooks(ctx, inv.ID); err != nil {
		return err
	} else if part {
		p.Problem = payPart
	}
	if err := a.record(ctx, q, AreaBilling, "Took %s for invoice %04d to %s. %s opened the payment page",
		formatPence(billing.Pence(p.AmountPence)), *inv.Number, inv.BuyerName, p.OpenedByName); err != nil {
		return err
	}
	return a.markInvoice(ctx, q, *inv, Paid, new(a.today()))
}

func (a *App) paymentFailed(ctx context.Context, q *store.Queries, inv *store.Invoice, p *store.Payment) error {
	p.Status, p.FinishedAt, p.Problem = payFailed, new(a.now()), ""
	if inv == nil || inv.Status == Void {
		return nil
	}
	if inv.Status == Paid {
		return a.record(ctx, q, AreaBilling, "The online payment for invoice %04d to %s did not arrive, but it is marked as paid", *inv.Number, inv.BuyerName)
	}
	// Give them a day to see that it is owed after all.
	if err := q.SetInvoiceReminders(ctx, store.SetInvoiceRemindersParams{
		ID: inv.ID, RemindersStopped: inv.RemindersStopped, RemindersFrom: a.tomorrow(),
	}); err != nil {
		return err
	}
	return a.record(ctx, q, AreaBilling, "The online payment for invoice %04d to %s did not arrive", *inv.Number, inv.BuyerName)
}

// unknownPayment notes money for a payment that this copy has no record of,
// which happens after going back to a backup.
func (a *App) unknownPayment(ctx context.Context, id pgtype.UUID, s stripe.Session) error {
	if !s.Paid() || !s.Live || s.Amount == nil {
		return nil
	}
	return a.tx(ctx, func(q *store.Queries) error {
		n, err := q.AddUnknownPayment(ctx, store.AddUnknownPaymentParams{
			ID: id, SessionID: &s.ID, AmountPence: *s.Amount, CreatedAt: a.now(), Currency: clip(s.Currency), Reference: clip(s.PaymentIntent), PayerEmail: clip(s.Customer.Email),
		})
		if err != nil || n == 0 {
			return err
		}
		return a.record(ctx, q, AreaBilling, "Took a payment that is not on record")
	})
}

// checkPayments asks Stripe about payments that it has not said enough about,
// and closes pages that should no longer be used.
func (a *App) checkPayments(ctx context.Context) error {
	if err := a.q.FlagOldPayments(ctx, store.FlagOldPaymentsParams{Slow: a.now().Add(-payTooSlow), Closed: a.now().Add(-payTooOld)}); err != nil {
		return err
	}
	if err := a.q.ClosePaymentsNotOpened(ctx, store.ClosePaymentsNotOpenedParams{Now: a.now(), Before: a.now().Add(-payTooOld)}); err != nil {
		return err
	}
	rows, err := a.q.ListPaymentsToCheck(ctx, a.now())
	if err != nil || a.canPay() != nil {
		return err
	}
	s, err := a.q.GetStripeSettings(ctx)
	if err != nil || s.ApiKey == nil {
		return err
	}
	client, keyErr := a.storedStripe(s)
	if len(rows) == 0 && keyErr == nil {
		return a.reachStripe(ctx, client, s)
	} else if len(rows) == 0 {
		if s.Problem == errKeyLost.Error() || !s.Enabled {
			return nil
		}
		if err := a.stripeTrouble(ctx, s, keyErr); !isProblem(err) {
			return err
		}
		return nil
	}
	for _, p := range rows {
		if ctx.Err() != nil {
			return nil
		}
		if p.Status == payCreating {
			// Whoever began it never got as far as an address.
			if err := a.changePayment(ctx, p.ID, func(_ *store.Queries, _ *store.Invoice, p *store.Payment) error {
				if p.Status == payCreating {
					p.Status, p.FinishedAt = payClosed, new(a.now())
				}
				return nil
			}); err != nil {
				return err
			}
			continue
		}
		page, err := stripe.Session{}, keyErr
		if err == nil {
			page, err = a.askStripe(ctx, client, s, p)
		}
		if err != nil {
			if err := a.checkFailed(ctx, p, isStripe(err, stripe.Missing)); err != nil {
				return err
			}
			if isStripe(err, stripe.Missing) {
				continue
			}
			if err := a.stripeTrouble(ctx, s, err); !isProblem(err) {
				return err
			}
			return nil // the rest would fare no better
		}
		if err := a.stripeAnswers(ctx, s); err != nil {
			return err
		}
		if err := a.settlePayment(ctx, page, false); err != nil {
			return err
		}
		if err := a.changePayment(ctx, p.ID, func(_ *store.Queries, _ *store.Invoice, p *store.Payment) error {
			switch p.Status {
			case payOpen:
				p.NextCheckAt = a.now().Add(payOpenCheck)
			case payProcessing:
				p.NextCheckAt = a.now().Add(paySlowCheck)
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return nil
}

// reachStripe finds out whether Stripe can be reached again, when there is no
// payment to ask about that would show it. An admin has to see to anything else.
func (a *App) reachStripe(ctx context.Context, client stripe.Client, s store.StripeSetting) error {
	if s.Problem != errNoStripe.Error() && s.Problem != errKeyLost.Error() {
		return nil
	}
	a.mu.Lock()
	early := a.now().Before(a.stripeRetry)
	if !early {
		a.stripeRetry = a.now().Add(15 * time.Minute)
	}
	a.mu.Unlock()
	if early {
		return nil
	}
	_, err := client.Get(ctx, "cs_none")
	switch {
	case isStripe(err, stripe.Unavailable) || ctx.Err() != nil:
		return nil
	case isStripe(err, stripe.BadKey), isStripe(err, stripe.NotAllowed):
		if err := a.stripeTrouble(ctx, s, err); !isProblem(err) {
			return err
		}
		return nil
	}
	return a.stripeAnswers(ctx, s)
}

// askStripe looks a page up, and closes it first if it should not be used.
func (a *App) askStripe(ctx context.Context, client stripe.Client, s store.StripeSetting, p store.Payment) (stripe.Session, error) {
	if p.Status == payOpen && p.InvoiceID != nil {
		inv, err := a.q.GetInvoice(ctx, *p.InvoiceID)
		if err != nil {
			return stripe.Session{}, err
		}
		if can, err := a.mayBePaid(ctx, a.q, s, inv); err != nil {
			return stripe.Session{}, err
		} else if !can {
			page, err := client.Expire(ctx, *p.SessionID)
			if !isStripe(err, stripe.Refused) {
				return page, err
			}
			// Somebody has just paid, or it has closed by itself.
		}
	}
	return client.Get(ctx, *p.SessionID)
}

func (a *App) checkFailed(ctx context.Context, p store.Payment, missing bool) error {
	return a.changePayment(ctx, p.ID, func(_ *store.Queries, _ *store.Invoice, p *store.Payment) error {
		p.NextCheckAt = a.now().Add(min(time.Minute<<min(p.ChecksFailed, 8), paySlowCheck))
		p.ChecksFailed++
		if missing && (p.Status == payOpen || p.Status == payProcessing) {
			p.Problem, p.NextCheckAt = payLost, a.now().Add(paySlowCheck)
		}
		return nil
	})
}

// attempts returns how the last online payment of each invoice stands.
func (a *App) attempts(ctx context.Context, q *store.Queries, invoices ...int64) (map[int64]string, error) {
	rows, err := q.ListLatestPayments(ctx, invoices)
	out := map[int64]string{}
	for _, r := range rows {
		out[r.InvoiceID] = r.Status
	}
	return out, err
}

// Payment is an online payment as shown to whoever runs billing.
type Payment struct {
	ID         string        `json:"id"`
	Status     string        `json:"status"`
	Amount     billing.Pence `json:"amountPence"` // asked for, or received if that is known
	Currency   string        `json:"currency"`
	OpenedBy   string        `json:"openedBy"`
	PayerEmail string        `json:"payerEmail"` // as given to Stripe
	Reference  string        `json:"reference"`
	At         time.Time     `json:"at"`
	Problem    string        `json:"problem,omitempty"`
	InvoiceID  *int64        `json:"invoiceId"`
	Number     *int32        `json:"number"`
	ClientName string        `json:"clientName"`
	DealtWith  string        `json:"dealtWithBy,omitempty"`
	Undone     bool          `json:"undone"` // the invoice was marked as unpaid since
	CanPay     bool          `json:"canPay"` // the client could pay online after this one
	Invoice    string        `json:"invoiceStatus"`
}

// canStillPay reports whether a client sees a way to pay an invoice online, or
// would if no payment for it were on its way.
func (a *App) canStillPay(ctx context.Context, s store.StripeSetting, id *int64) (bool, error) {
	if id == nil {
		return false, nil
	}
	inv, err := a.q.GetInvoice(ctx, *id)
	if err != nil {
		return false, err
	}
	if can, err := a.mayBePaid(ctx, a.q, s, inv); err != nil || !can {
		return false, err
	}
	client, err := a.q.GetClient(ctx, inv.ClientID)
	if err != nil {
		return false, err
	}
	p, err := a.portal(ctx, a.q, client)
	return p.open && p.view.Invoices, err
}

func toPayment(p store.Payment) Payment {
	out := Payment{
		ID: uuidText(p.ID), Status: p.Status, Amount: billing.Pence(p.AmountPence), Currency: "gbp", OpenedBy: p.OpenedByName, PayerEmail: p.PayerEmail,
		Reference: p.Reference, At: p.CreatedAt, Problem: p.Problem, InvoiceID: p.InvoiceID, DealtWith: p.DealtWithBy, Undone: p.Undone,
	}
	if p.ProcessingAt != nil {
		out.At = *p.ProcessingAt
	}
	if p.FinishedAt != nil {
		out.At = *p.FinishedAt
	}
	if p.Received != nil {
		out.Amount, out.Currency = billing.Pence(*p.Received), p.Currency
	}
	return out
}

// InvoicePayments lists the online payments for an invoice, newest first.
func (a *App) InvoicePayments(ctx context.Context, id int64) ([]Payment, error) {
	inv, err := a.q.GetInvoice(ctx, id)
	if err != nil {
		return nil, missing(err, "invoice")
	}
	s, err := a.q.GetStripeSettings(ctx)
	if err != nil {
		return nil, err
	}
	can, err := a.canStillPay(ctx, s, &id)
	if err != nil {
		return nil, err
	}
	rows, err := a.q.ListInvoicePayments(ctx, &id)
	out := []Payment{}
	for _, r := range rows {
		p := toPayment(r)
		p.CanPay, p.Invoice = can, inv.Status
		out = append(out, p)
	}
	return out, err
}

// PaymentStatus is what needs a manager's attention.
type PaymentStatus struct {
	// Problem is why clients cannot pay online now, if they should be able to.
	Problem string `json:"problem,omitempty"`
	// Unfollowed is why nobody can tell what becomes of payments made before
	// online payment was turned off.
	Unfollowed string    `json:"unfollowed,omitempty"`
	Payments   []Payment `json:"payments"`
}

// PaymentStatus returns the payments that need looking at.
func (a *App) PaymentStatus(ctx context.Context) (PaymentStatus, error) {
	out := PaymentStatus{Payments: []Payment{}}
	s, err := a.q.GetStripeSettings(ctx)
	if err != nil {
		return out, err
	}
	off := a.canPay()
	if s.Enabled {
		if out.Problem = s.Problem; off != nil {
			out.Problem = off.Error()
		}
	} else if rows, err := a.q.ListUnfinishedPayments(ctx); err != nil {
		return out, err
	} else if len(rows) > 0 {
		if out.Unfollowed = s.Problem; off != nil {
			out.Unfollowed = off.Error()
		}
	}
	rows, err := a.q.ListPaymentProblems(ctx)
	if err != nil {
		return out, err
	}
	for _, r := range rows {
		p := toPayment(store.Payment{
			ID: r.ID, InvoiceID: r.InvoiceID, Status: r.Status, AmountPence: r.AmountPence, OpenedByName: r.OpenedByName, CreatedAt: r.CreatedAt,
			ProcessingAt: r.ProcessingAt, FinishedAt: r.FinishedAt, Received: r.Received, Currency: r.Currency, Reference: r.Reference,
			PayerEmail: r.PayerEmail, Problem: r.Problem,
		})
		p.Number, p.ClientName, p.Invoice = r.Number, r.BuyerName, r.InvoiceStatus
		if p.CanPay, err = a.canStillPay(ctx, s, r.InvoiceID); err != nil {
			return out, err
		}
		out.Payments = append(out.Payments, p)
	}
	return out, nil
}

// DealWithPayment notes that somebody has looked into a payment: that the
// money was sent back, or for one that never came, that it did not arrive. The
// problem is the one they saw, as another can take its place.
func (a *App) DealWithPayment(ctx context.Context, u User, id, problem string) error {
	var key pgtype.UUID
	if err := key.Scan(id); err != nil {
		return &Error{NotFound, "That payment does not exist."}
	}
	return a.changePayment(ctx, key, func(q *store.Queries, inv *store.Invoice, p *store.Payment) error {
		if p.Problem == "" || p.DealtWithAt != nil {
			return conflict("Somebody has already dealt with this.")
		}
		if p.Problem != problem {
			return conflict("This payment has changed since you opened the page. Open it again.")
		}
		p.DealtWithBy = u.Name
		if p.Problem == payUnsure {
			// They looked, and whatever they found is on the invoice.
			p.Status, p.FinishedAt = payClosed, new(a.now())
		} else if p.Status == payOpen || p.Status == payProcessing {
			return a.paymentFailed(ctx, q, inv, p)
		}
		p.DealtWithAt = new(a.now())
		if inv == nil || inv.Number == nil {
			return a.record(ctx, q, AreaBilling, "Dealt with a payment that was not on record")
		}
		return a.record(ctx, q, AreaBilling, "Dealt with a payment for invoice %04d to %s", *inv.Number, inv.BuyerName)
	})
}
