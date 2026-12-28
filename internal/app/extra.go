package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/morganzwest/hoursettle/internal/billing"
	"github.com/morganzwest/hoursettle/internal/store"
)

// What can become of a request for extra hours.
const (
	ExtraWaiting   = "waiting"
	ExtraAgreed    = "agreed"
	ExtraDeclined  = "declined"
	ExtraWithdrawn = "withdrawn"
	ExtraClosed    = "closed" // the period was closed before anyone answered
)

const (
	mostExtra      = 1000 * 60 // minutes, to catch a slip
	recentAnswers  = 7 * 24 * time.Hour
	mailExtra      = "extra-hours"
	mailExtraReply = "extra-hours-answer"
)

// ExtraRequest asks a client to agree to hours beyond those a period includes.
// An agreed one fixes their price: see billing.Extra. It never changes an
// invoice, and nobody can edit or delete it.
type ExtraRequest struct {
	ID         int64           `json:"id"`
	First      billing.Month   `json:"first"` // of the period
	Last       billing.Month   `json:"last"`
	Minutes    billing.Minutes `json:"minutes"`
	Included   billing.Minutes `json:"includedMinutes"` // in the period, when they were asked
	Rate       billing.Pence   `json:"ratePence"`
	Cost       billing.Pence   `json:"costPence"` // for all of them, before tax
	Message    string          `json:"message"`
	Status     string          `json:"status"`
	AskedBy    string          `json:"askedBy"`
	AskedAt    time.Time       `json:"askedAt"`
	AnsweredBy string          `json:"answeredBy,omitempty"`
	Email      string          `json:"answeredByEmail,omitempty"`
	Blocked    string          `json:"blocked,omitempty"`   // why nobody can answer it now
	Unreached  []string        `json:"unreached,omitempty"` // who should have had it by email, and did not
	Note       string          `json:"note,omitempty"`
	EndedAt    *time.Time      `json:"endedAt"` // answered, withdrawn or closed
}

func toExtraRequest(r store.ExtraRequest) ExtraRequest {
	minutes, rate := billing.Minutes(r.Minutes), billing.Pence(r.RatePence)
	return ExtraRequest{
		ID: r.ID, First: monthOf(r.FirstMonth), Last: monthOf(r.LastMonth), Minutes: minutes, Included: billing.Minutes(r.IncludedMinutes),
		Rate: rate, Cost: billing.Charge(minutes, rate), Message: r.Message, Status: r.Status, AskedBy: r.AskedByName, AskedAt: r.AskedAt,
		AnsweredBy: r.AnsweredByName, Email: r.AnsweredByEmail, Note: r.Note, EndedAt: r.EndedAt,
	}
}

// extras puts the agreed requests into the form the calculation uses.
func (l *ledger) extras() []billing.Extra {
	var out []billing.Extra
	for _, r := range l.requests {
		if r.Status == ExtraAgreed {
			out = append(out, billing.Extra{
				Month: monthOf(r.FirstMonth), Included: billing.Minutes(r.IncludedMinutes), Minutes: billing.Minutes(r.Minutes), Rate: billing.Pence(r.RatePence),
			})
		}
	}
	return out
}

func (l *ledger) extrasIn(w billing.Window) []billing.Extra {
	return slices.DeleteFunc(l.extras(), func(e billing.Extra) bool { return e.Month.Before(w.First) || e.Month.After(w.Last) })
}

// agreedExtra adds up the extra hours agreed for a window.
func (l *ledger) agreedExtra(w billing.Window) billing.Minutes {
	var total billing.Minutes
	for _, e := range l.extrasIn(w) {
		total += e.Minutes
	}
	return total
}

// waiting returns the request that nobody has answered yet, if there is one.
func (l *ledger) waiting() *store.ExtraRequest {
	i := slices.IndexFunc(l.requests, func(r store.ExtraRequest) bool { return r.Status == ExtraWaiting })
	if i < 0 {
		return nil
	}
	return &l.requests[i]
}

// wholeWindow works out the window that begins in a month, up to its end, so
// that months still to come add their hours.
func (l *ledger) wholeWindow(first billing.Month) (billing.Window, bool, error) {
	windows, err := l.settle(first.Add(int(l.row.WindowMonths) - 1))
	if err != nil || len(windows) == 0 || windows[len(windows)-1].First != first {
		return billing.Window{}, false, err
	}
	return windows[len(windows)-1], true, nil
}

// takesExtra reports whether there can be hours over that are charged for.
func (l *ledger) takesExtra() bool {
	return l.row.BillOverage && slices.Contains([]string{Monthly, Rollover, Averaged}, l.row.Kind)
}

// canAsk reports whether a client can be asked for extra hours in a window.
func (l *ledger) canAsk(w billing.Window) bool {
	return l.takesExtra() && !l.closed(w.Last) && !w.Elsewhere && l.waiting() == nil && l.finalRate(w) > 0
}

// finalRate is the overage rate on a window's last day.
func (l *ledger) finalRate(w billing.Window) billing.Pence {
	day := w.Last.Last()
	if end := datePtr(l.row.EndDate); end != nil && end.Before(day) {
		day = *end
	}
	return l.agreement().OverageRate(day)
}

func used(w billing.Window) billing.Minutes {
	var total billing.Minutes
	for _, m := range w.Months {
		total += m.Used
	}
	return total
}

// Why a client cannot be asked.
const (
	portalOffCompany = "company" // the portal is off for everybody
	portalOffClient  = "client"  // it is off for them
	portalNobody     = "nobody"  // no one is invited
	portalInvited    = "invited" // but no one has joined
)

// answerers returns the contacts who could answer, or why there are none.
func (a *App) answerers(ctx context.Context, q *store.Queries, client store.Client) (portal, []store.Contact, string, error) {
	p, err := a.portal(ctx, q, client)
	if err != nil {
		return p, nil, "", err
	}
	rows, err := q.ListContacts(ctx, client.ID)
	if err != nil {
		return p, nil, "", err
	}
	var joined []store.Contact
	for _, r := range rows {
		if r.Contact.PasswordHash != nil {
			joined = append(joined, r.Contact)
		}
	}
	switch {
	case !p.settings.Enabled:
		return p, nil, portalOffCompany, nil
	case !p.open:
		return p, nil, portalOffClient, nil
	case len(rows) == 0:
		return p, nil, portalNobody, nil
	case len(joined) == 0:
		return p, nil, portalInvited, nil
	}
	return p, joined, "", nil
}

// toExtraRequests turns requests into what staff see, and says so if one is
// waiting for an answer that nobody can give.
func (a *App) toExtraRequests(ctx context.Context, clientID int64, rows []store.ExtraRequest) ([]ExtraRequest, error) {
	out := []ExtraRequest{}
	for _, r := range rows {
		x := toExtraRequest(r)
		if r.Status == ExtraWaiting {
			client, err := a.q.GetClient(ctx, clientID)
			if err != nil {
				return nil, err
			}
			if _, _, x.Blocked, err = a.answerers(ctx, a.q, client); err != nil {
				return nil, err
			}
			if x.Unreached, err = a.q.ListUnreached(ctx, &r.ID); err != nil {
				return nil, err
			}
		}
		out = append(out, x)
	}
	return out, nil
}

// ExtraQuote is what asking for extra hours in a period would mean.
type ExtraQuote struct {
	First     billing.Month   `json:"first"`
	Last      billing.Month   `json:"last"`
	Included  billing.Minutes `json:"includedMinutes"`
	Used      billing.Minutes `json:"usedMinutes"`
	Agreed    billing.Minutes `json:"agreedMinutes"` // already, beyond what is included
	Rate      billing.Pence   `json:"ratePence"`
	To        []string        `json:"to"`                // who can answer
	Blocked   string          `json:"blocked,omitempty"` // why nobody can
	ShowsUsed bool            `json:"showsUsed"`         // the client sees how many are used
	Email     bool            `json:"email"`             // it can be emailed to them
	TaxLabel  string          `json:"taxLabel,omitempty"`
}

// QuoteExtra works out what asking would mean, for the dialog that does.
func (a *App) QuoteExtra(ctx context.Context, agreementID int64, first billing.Month) (ExtraQuote, error) {
	l, err := loadLedger(ctx, a.q, agreementID)
	if err != nil {
		return ExtraQuote{}, err
	}
	w, err := a.askable(l, first)
	if err != nil {
		return ExtraQuote{}, err
	}
	out := ExtraQuote{
		First: w.First, Last: w.Last, Included: w.Included(), Used: used(w), Agreed: l.agreedExtra(w), Rate: l.finalRate(w), To: []string{},
	}
	client, err := a.q.GetClient(ctx, l.row.ClientID)
	if err != nil {
		return out, err
	}
	p, people, blocked, err := a.answerers(ctx, a.q, client)
	if err != nil {
		return out, err
	}
	for _, c := range people {
		out.To = append(out.To, c.Name)
	}
	out.Blocked, out.ShowsUsed = blocked, showsUsed(p.view)
	if out.Email, _, err = a.EmailOn(ctx); err != nil {
		return out, err
	}
	out.TaxLabel, err = a.taxLabel(ctx)
	return out, err
}

// showsUsed reports whether a client can see the hours used in a period that
// is still open.
func showsUsed(v PortalView) bool { return v.HoursLeft && v.OpenMonths }

// taxLabel is what tax is called on new invoices, or empty if there is none.
func (a *App) taxLabel(ctx context.Context) (string, error) {
	s, err := a.q.GetSettings(ctx)
	if err != nil || s.TaxRateBp == 0 {
		return "", err
	}
	return s.TaxLabel, nil
}

// askable finds a window that a client can be asked about.
func (a *App) askable(l *ledger, first billing.Month) (billing.Window, error) {
	if !l.takesExtra() {
		return billing.Window{}, conflict("Only an agreement that charges for hours over can have extra hours agreed.")
	}
	w, ok, err := l.wholeWindow(first)
	switch {
	case err != nil:
		return w, err
	case !ok || w.First.After(a.today().In()):
		return w, invalid("Choose a period that has begun.")
	case w.Elsewhere:
		return w, conflict("%s was invoiced elsewhere, so there is nothing left to agree.", formatPeriod(w.First, w.Last))
	case l.closed(w.Last):
		return w, conflict("%s is closed, so there is nothing left to agree.", formatPeriod(w.First, w.Last))
	case l.waiting() != nil:
		return w, conflict("%s has not answered the last request yet. Withdraw it before asking again.", l.clientName)
	case l.finalRate(w) == 0:
		return w, conflict("The agreement has no price for hours over, so there is nothing to agree to.")
	}
	return w, nil
}

// ExtraInput asks a client for extra hours.
type ExtraInput struct {
	Month   billing.Month   `json:"month"` // the first of the period
	Minutes billing.Minutes `json:"minutes"`
	Message string          `json:"message"`
	Email   bool            `json:"email"`

	// Rate is the price the manager was shown. Asking fails if it has changed.
	Rate billing.Pence `json:"ratePence"`
}

// AskExtra asks a client to agree to extra hours.
func (a *App) AskExtra(ctx context.Context, u User, agreementID int64, in ExtraInput) (int64, error) {
	if in.Minutes <= 0 {
		return 0, invalid("Enter how many extra hours to ask for.")
	} else if in.Minutes > mostExtra {
		return 0, invalid("Ask for %s or less.", formatMinutes(mostExtra))
	}
	if err := text(&in.Message, "what the hours are for", 1000); err != nil {
		return 0, err
	} else if !printable(in.Message) {
		return 0, errUnprintable
	}
	var id int64
	err := a.changeAgreement(ctx, agreementID, func(q *store.Queries, l *ledger) error {
		w, err := a.askable(l, in.Month)
		if err != nil {
			return err
		}
		rate := l.finalRate(w)
		if in.Rate != rate {
			return conflict("The rate has changed to %s an hour since you opened this. Check it, then ask again.", formatPence(rate))
		}
		client, err := q.GetClient(ctx, l.row.ClientID)
		if err != nil {
			return err
		}
		_, people, blocked, err := a.answerers(ctx, q, client)
		if err != nil {
			return err
		} else if blocked != "" {
			return conflict("Nobody at %s can sign in to the portal, so there is nobody to answer.", l.clientName)
		}
		id, err = q.AddExtraRequest(ctx, store.AddExtraRequestParams{
			AgreementID: agreementID, FirstMonth: w.First.First().Time(), LastMonth: w.Last.First().Time(), Minutes: int64(in.Minutes),
			IncludedMinutes: int64(w.Included()), RatePence: int64(rate), Message: in.Message, AskedBy: u.ID, AskedByName: u.Name, AskedAt: a.now(),
		})
		if err != nil {
			return err
		}
		if in.Email {
			if _, err := a.mustSend(ctx, q); err != nil {
				return err
			}
			for _, c := range people {
				if err := q.AddEmail(ctx, store.AddEmailParams{Kind: mailExtra, Recipient: c.Email, RequestID: &id, NextAt: a.now()}); err != nil {
					return err
				}
			}
		}
		return a.record(ctx, q, AreaBilling, "Asked %s for %s on %s, %s, at %s an hour",
			l.clientName, formatExtra(in.Minutes), l.row.Name, formatPeriod(w.First, w.Last), formatPence(rate))
	})
	if err == nil && in.Email {
		a.wake()
	}
	return id, err
}

var errNoRequest = &Error{NotFound, "That request does not exist."}

// changeRequest locks a request's agreement, then runs fn.
func (a *App) changeRequest(ctx context.Context, id int64, fn func(*store.Queries, *ledger, store.ExtraRequest) error) error {
	r, err := a.q.GetExtraRequest(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return errNoRequest
	} else if err != nil {
		return err
	}
	return a.changeAgreement(ctx, r.AgreementID, func(q *store.Queries, l *ledger) error {
		if r, err = q.GetExtraRequest(ctx, id); err != nil {
			return err
		}
		return fn(q, l, r)
	})
}

// alreadyEnded says what became of a request.
func alreadyEnded(r store.ExtraRequest) error {
	when := ""
	if r.EndedAt != nil {
		when = " on " + formatDate(billing.DateOf(*r.EndedAt)) + " at " + r.EndedAt.Format("15:04")
	}
	switch r.Status {
	case ExtraAgreed:
		return conflict("%s already agreed to this%s.", r.AnsweredByName, when)
	case ExtraDeclined:
		return conflict("%s already declined this%s.", r.AnsweredByName, when)
	case ExtraWithdrawn:
		return conflict("This request was withdrawn%s.", when)
	}
	return conflict("The period was settled before anyone answered.")
}

func (a *App) endRequest(ctx context.Context, q *store.Queries, r store.ExtraRequest, p store.EndExtraRequestParams) error {
	p.ID, p.EndedAt = r.ID, new(a.now())
	if n, err := q.EndExtraRequest(ctx, p); err != nil {
		return err
	} else if n == 0 {
		return alreadyEnded(r)
	}
	return q.CancelRequestEmails(ctx, &r.ID)
}

// WithdrawExtra takes back a request that nobody has answered.
func (a *App) WithdrawExtra(ctx context.Context, id int64) error {
	return a.changeRequest(ctx, id, func(q *store.Queries, l *ledger, r store.ExtraRequest) error {
		return a.withdraw(ctx, q, l, r)
	})
}

func (a *App) withdraw(ctx context.Context, q *store.Queries, l *ledger, r store.ExtraRequest) error {
	if err := a.endRequest(ctx, q, r, store.EndExtraRequestParams{Status: ExtraWithdrawn}); err != nil {
		return err
	}
	return a.record(ctx, q, AreaBilling, "Withdrew the request to %s for %s on %s", l.clientName, formatExtra(billing.Minutes(r.Minutes)), l.row.Name)
}

// AnswerExtra records a client's answer.
func (a *App) AnswerExtra(ctx context.Context, c Contact, id int64, agree bool, note string) error {
	if err := optional(&note, "the note", 1000); err != nil {
		return err
	} else if !printable(note) {
		return errUnprintable
	}
	// Before anything is locked, so that they cannot hold up another client's.
	if mine, err := a.q.IsClientsRequest(ctx, store.IsClientsRequestParams{ID: id, ClientID: c.ClientID}); err != nil {
		return err
	} else if !mine {
		return errNoRequest
	}
	err := a.changeRequest(ctx, id, func(q *store.Queries, l *ledger, r store.ExtraRequest) error {
		if r.Status != ExtraWaiting {
			return alreadyEnded(r)
		}
		p, verb := store.EndExtraRequestParams{Status: ExtraDeclined, AnsweredByName: c.Name, AnsweredByEmail: c.Email, Note: note}, "Declined"
		if agree {
			p.Status, verb = ExtraAgreed, "Agreed to"
		}
		// Settings are locked before emails, as when email is turned off.
		_, off := a.mustSend(ctx, q)
		if off != nil && !errors.Is(off, errEmailOff) {
			return off
		}
		// Hours agreed to move how full it is, which is not news about time.
		if err := a.quietly(ctx, q, l, func() error { return a.endRequest(ctx, q, r, p) }); err != nil {
			return err
		}
		if off == nil {
			if err := a.mailAnswer(ctx, q, r); err != nil {
				return err
			}
		}
		return a.record(ctx, q, AreaBilling, "%s %s on %s, %s, at %s an hour", verb, formatExtra(billing.Minutes(r.Minutes)),
			l.row.Name, formatPeriod(monthOf(r.FirstMonth), monthOf(r.LastMonth)), formatPence(billing.Pence(r.RatePence)))
	})
	if err == nil {
		a.wake()
	}
	return err
}

// mailAnswer tells whoever asked, if they still run billing.
func (a *App) mailAnswer(ctx context.Context, q *store.Queries, r store.ExtraRequest) error {
	row, err := q.GetUser(ctx, r.AskedBy)
	if err != nil {
		return err
	}
	asker, err := a.user(ctx, q, row)
	if err != nil || !asker.Active || !asker.Can(ScopeBilling) {
		return err
	}
	return q.AddEmail(ctx, store.AddEmailParams{Kind: mailExtraReply, Recipient: asker.Email, RequestID: &r.ID, NextAt: a.now()})
}

// closeRequest ends a waiting request, now that its period is settled.
func (a *App) closeRequest(ctx context.Context, q *store.Queries, l *ledger, w billing.Window) error {
	r := l.waiting()
	if r == nil || !w.Settled || monthOf(r.FirstMonth).After(w.Last) {
		return nil
	}
	return a.endRequest(ctx, q, *r, store.EndExtraRequestParams{Status: ExtraClosed})
}

// overLines describes the hours over on an invoice.
func (l *ledger) overLines(w billing.Window, waived billing.Minutes) []InvoiceLine {
	var lines []InvoiceLine
	parts := w.Split(waived)
	agreed := slices.ContainsFunc(parts, func(p billing.Part) bool { return p.Agreed && p.Amount > 0 })
	for _, p := range parts {
		if p.Amount == 0 {
			continue
		}
		what := formatMinutes(p.Minutes) + " over the agreed hours"
		switch {
		case l.row.Kind == PayAsYouGo:
			what = formatMinutes(p.Minutes) + " in " + formatMonth(w.Last)
		case p.Agreed:
			what = formatExtra(p.Minutes) + ", as you agreed"
		case agreed:
			what = formatMinutes(p.Minutes) + " over, besides those you agreed to"
		}
		lines = append(lines, InvoiceLine{Description: what + ", at " + formatPence(p.Rate) + " an hour", Amount: p.Amount})
	}
	return lines
}

func charge(parts []billing.Part) billing.Pence {
	var total billing.Pence
	for _, p := range parts {
		total += p.Amount
	}
	return total
}

// ClientRequest is a request, with whose it is.
type ClientRequest struct {
	ExtraRequest
	AgreementID   int64  `json:"agreementId"`
	AgreementName string `json:"agreementName"`
	ClientID      int64  `json:"clientId"`
	ClientName    string `json:"clientName"`
}

// RecentRequests lists every request that is waiting, and those answered in
// the last week.
func (a *App) RecentRequests(ctx context.Context) ([]ClientRequest, error) {
	rows, err := a.q.ListRecentRequests(ctx, a.now().Add(-recentAnswers))
	if err != nil {
		return nil, err
	}
	out := []ClientRequest{}
	for _, r := range rows {
		list, err := a.toExtraRequests(ctx, r.ClientID, []store.ExtraRequest{{
			ID: r.ID, FirstMonth: r.FirstMonth, LastMonth: r.LastMonth, Minutes: r.Minutes, IncludedMinutes: r.IncludedMinutes,
			RatePence: r.RatePence, Message: r.Message, Status: r.Status, AskedByName: r.AskedByName, AskedAt: r.AskedAt,
			AnsweredByName: r.AnsweredByName, AnsweredByEmail: r.AnsweredByEmail, Note: r.Note, EndedAt: r.EndedAt,
		}})
		if err != nil {
			return nil, err
		}
		out = append(out, ClientRequest{
			ExtraRequest: list[0],
			AgreementID:  r.AgreementID, AgreementName: r.AgreementName, ClientID: r.ClientID, ClientName: r.ClientName,
		})
	}
	return out, nil
}

// PortalRequest is a request as the client sees it.
type PortalRequest struct {
	ExtraRequest
	AgreementName string `json:"agreementName"`
	// Before is how many extra hours were agreed for the same period earlier.
	Before billing.Minutes `json:"beforeMinutes"`
	// Used is the time used in the period so far. Only while it is waiting,
	// and only if the client can see that.
	Used *billing.Minutes `json:"usedMinutes,omitempty"`
}

// agreedBefore adds up what was agreed for the same period before a request.
func agreedBefore(all []store.ExtraRequest, r store.ExtraRequest) billing.Minutes {
	var total billing.Minutes
	for _, x := range all {
		if x.ID < r.ID && x.Status == ExtraAgreed && x.FirstMonth.Equal(r.FirstMonth) {
			total += billing.Minutes(x.Minutes)
		}
	}
	return total
}

// portalRequests lists what a client has been asked, newest first.
func (a *App) portalRequests(ctx context.Context, clientID int64, view PortalView) ([]PortalRequest, error) {
	ledgers, err := a.ledgers(ctx, []int64{clientID})
	if err != nil {
		return nil, err
	}
	var out []PortalRequest
	for _, l := range ledgers {
		for _, r := range l.requests {
			p := PortalRequest{ExtraRequest: toExtraRequest(r), AgreementName: l.row.Name}
			p.Email = "" // of somebody who may have left
			p.Before = agreedBefore(l.requests, r)
			if r.Status == ExtraWaiting && showsUsed(view) {
				w, ok, err := l.wholeWindow(p.First)
				if err != nil {
					return nil, err
				} else if ok {
					p.Used = new(used(w))
				}
			}
			out = append(out, p)
		}
	}
	slices.SortFunc(out, func(a, b PortalRequest) int { return b.AskedAt.Compare(a.AskedAt) })
	return out, nil
}

// composeExtra writes an email about a request.
func (a *App) composeExtra(ctx context.Context, e store.Email, company string) (letter, error) {
	r, err := a.q.GetExtraRequest(ctx, *e.RequestID)
	if err != nil {
		return letter{}, err
	}
	agreement, err := a.q.GetAgreement(ctx, r.AgreementID)
	if err != nil {
		return letter{}, err
	}
	hours := formatExtra(billing.Minutes(r.Minutes))
	facts := []fact{{"For", agreement.Agreement.Name + ", " + formatPeriod(monthOf(r.FirstMonth), monthOf(r.LastMonth))}}
	if e.Kind == mailExtraReply {
		verb := "declined"
		if r.Status == ExtraAgreed {
			verb = "agreed to"
		}
		l := letter{
			Subject: fmt.Sprintf("%s %s %s", agreement.ClientName, verb, hours), Heading: fmt.Sprintf("%s %s %s", r.AnsweredByName, verb, hours),
			Facts: append([]fact{{"Client", agreement.ClientName}}, facts...), Button: "Open the agreement", Link: a.url + "/agreements/" + formatID(r.AgreementID),
		}
		if r.Note != "" {
			l.Paragraphs = append([]string{"They said:"}, paragraphs(r.Note)...)
		}
		return l, nil
	}
	tax, err := a.taxLabel(ctx)
	if err != nil {
		return letter{}, err
	}
	total := formatPence(toExtraRequest(r).Cost)
	if tax != "" {
		total += ", plus " + tax
	}
	all, err := a.q.ListExtraRequests(ctx, []int64{r.AgreementID})
	if err != nil {
		return letter{}, err
	}
	after := formatMinutes(billing.Minutes(r.IncludedMinutes)) + " included"
	if n := agreedBefore(all, r); n > 0 {
		after += " and the " + formatExtra(n) + " agreed already"
	}
	return letter{
		Subject: company + " asks for " + hours, Heading: company + " asks for " + hours, Paragraphs: paragraphs(r.Message),
		Facts: append(facts, fact{"Price", formatPence(billing.Pence(r.RatePence)) + " an hour"}, fact{"At most", total}),
		After: []string{
			"These come after the " + after + ". You pay only for hours that are still over when the period ends. Any beyond these are charged as your agreement says.",
			"You can agree or decline in your client portal.",
		},
		Button: "See the request", Link: a.url + "/portal", Foot: "Asked by " + r.AskedByName + ".",
	}, nil
}

// requestFits reports whether an email about a request should still go.
func (a *App) requestFits(ctx context.Context, e store.Email) (bool, error) {
	if e.Kind == mailExtraReply {
		u, err := a.q.GetUserByEmail(ctx, e.Recipient)
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		asker, err := a.user(ctx, a.q, u)
		return asker.Active && asker.Can(ScopeBilling), err
	}
	r, err := a.q.GetExtraRequest(ctx, *e.RequestID)
	if err != nil || r.Status != ExtraWaiting {
		return false, err
	}
	agreement, err := a.q.GetAgreement(ctx, r.AgreementID)
	if err != nil {
		return false, err
	}
	c, err := a.q.GetContactByEmail(ctx, e.Recipient)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	} else if err != nil || c.ClientID != agreement.Agreement.ClientID || c.PasswordHash == nil {
		return false, err
	}
	if _, err = a.Contact(ctx, c.ID); isProblem(err) {
		return false, nil // the portal is off for them
	}
	return err == nil, err
}

// formatExtra writes a length of time as 8 extra hours.
func formatExtra(m billing.Minutes) string {
	switch {
	case m == 60:
		return "1 extra hour"
	case m%60 == 0:
		return fmt.Sprintf("%d extra hours", m/60)
	}
	return formatMinutes(m) + " extra"
}

// formatPeriod writes some months as January to March 2026.
func formatPeriod(first, last billing.Month) string {
	switch {
	case first == last:
		return formatMonth(first)
	case first.Year == last.Year:
		return first.Month.String() + " to " + formatMonth(last)
	}
	return formatMonth(first) + " to " + formatMonth(last)
}
