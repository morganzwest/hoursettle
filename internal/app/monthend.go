package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/morganzwest/hoursettle/internal/billing"
	"github.com/morganzwest/hoursettle/internal/store"
)

// MonthEnd is the list of months to close, and those just closed.
type MonthEnd struct {
	Month billing.Month  `json:"month"` // the latest month to have finished
	Items []MonthEndItem `json:"items"`
	// Uninvoiced is whatever else was on an invoice that was voided in the
	// last year or so, and is on no other.
	Uninvoiced []Uninvoiced `json:"uninvoiced"`
}

// Uninvoiced is a closed month or a fixed price whose invoice was voided.
type Uninvoiced struct {
	AgreementID int64      `json:"agreementId"`
	ClientName  string     `json:"clientName"`
	Name        string     `json:"name"`
	Invoice     InvoiceRef `json:"invoice"`
}

// MonthEndItem is one agreement's month: ready to close, or already closed.
type MonthEndItem struct {
	Agreement AgreementSummary `json:"agreement"`
	Month     billing.Month    `json:"month"`
	Closed    bool             `json:"closed"`
	Line      MonthView        `json:"line"`
	Window    WindowView       `json:"window"`
	Invoice   *InvoiceRef      `json:"invoice"`
	// Voided is the invoice it was on, if that is void and it is on no other.
	Voided *InvoiceRef `json:"voided,omitempty"`
	Time   []MonthTime `json:"time"`

	// Unapproved is the weeks with time in this month that nobody has approved,
	// and Unsubmitted the people whose time may be missing from it.
	Unapproved  []PersonWeek `json:"unapproved"`
	Unsubmitted []PersonWeek `json:"unsubmitted"`
	Blocked     bool         `json:"blocked"` // until they are approved

	Requests []ExtraRequest `json:"requests"` // for extra hours in this window, oldest first

	// Empty is the months that were invoiced elsewhere and have no time, though
	// what they come to is part of this.
	Empty *EmptyMonths `json:"empty,omitempty"`

	// WaivedBefore is what was waived when it was last closed.
	WaivedBefore *Waiver `json:"waivedBefore,omitempty"`

	settlesFrom billing.Month
}

// EmptyMonths are months whose time may never have been brought in.
type EmptyMonths struct {
	Months  []billing.Month `json:"months"`
	Allowed billing.Minutes `json:"allowedMinutes"` // all of which counts as unused
	// Now and Later say which charges that can lower.
	Now   bool `json:"now"`
	Later bool `json:"later"`
}

// empty finds the months without time that make a difference to what is
// charged, among those invoiced elsewhere.
func (l *ledger) empty(windows []billing.Window) *EmptyMonths {
	if !l.row.BillOverage {
		return nil // whatever they used
	}
	var out *EmptyMonths
	last := windows[len(windows)-1]
	from := l.settlesFrom(last)
	carries := l.row.CarryUnused && (l.row.EndDate == nil || monthOf(*l.row.EndDate).After(last.Last))
	for _, w := range windows {
		for _, m := range w.Months {
			if m.Month.Before(from) || !l.agreement().Elsewhere(m.Month) || m.Used > 0 || m.Allowed == 0 {
				continue
			}
			if out == nil {
				out = &EmptyMonths{Now: last.Settled, Later: !last.Settled || carries}
			}
			out.Months = append(out.Months, m.Month)
			out.Allowed += m.Allowed
		}
	}
	return out
}

// Waiver is time over that is not charged for.
type Waiver struct {
	Minutes billing.Minutes `json:"minutes"`
	Reason  string          `json:"reason"`
}

// MonthTime is an entry that counts in a month being reviewed.
type MonthTime struct {
	ID          int64           `json:"id"`
	UserName    string          `json:"userName"`
	ProjectName string          `json:"projectName"`
	WorkedOn    billing.Date    `json:"workedOn"`
	Minutes     billing.Minutes `json:"minutes"`
	Description string          `json:"description"`
	Late        bool            `json:"late"` // worked in an earlier month, since closed
}

// closable returns the next month to close, if it has finished.
func (l *ledger) closable(today billing.Date) (billing.Month, bool) {
	next := l.nextToClose()
	if !hasMonths(l.row.Kind) || !l.agreement().Covers(next) {
		return next, false
	}
	end := datePtr(l.row.EndDate)
	finished := next.Before(today.In()) || (end != nil && end.In() == next && end.Before(today))
	return next, finished
}

// monthOfWindow works out one month and the window it falls in.
func (l *ledger) month(m billing.Month) (billing.Window, billing.MonthLine, error) {
	windows, err := l.settle(m)
	if err != nil {
		return billing.Window{}, billing.MonthLine{}, err
	}
	w := windows[len(windows)-1]
	return w, w.Months[len(w.Months)-1], nil
}

// MonthEnd lists every agreement with a finished month to close, then those
// whose latest month is closed.
func (a *App) MonthEnd(ctx context.Context) (MonthEnd, error) {
	out := MonthEnd{Month: a.today().In().Add(-1), Items: []MonthEndItem{}, Uninvoiced: []Uninvoiced{}}
	ledgers, err := a.ledgers(ctx, nil)
	if err != nil {
		return out, err
	}
	var closed []MonthEndItem
	for _, l := range ledgers {
		m, ready := l.closable(a.today())
		if !ready {
			if l.lastClosed == nil || l.lastClosed.Before(out.Month) {
				continue
			}
			m = *l.lastClosed
		}
		item, err := a.monthEndItem(ctx, l, m)
		if err != nil {
			return out, err
		}
		if ready {
			out.Items = append(out.Items, item)
		} else {
			closed = append(closed, item)
		}
	}
	if err := a.checkMonths(ctx, out.Items); err != nil {
		return out, err
	}
	out.Items = append(out.Items, closed...)
	rows, err := a.q.ListUninvoiced(ctx, a.today().AddDays(-400).Time())
	for _, r := range rows {
		month := monthPtr(r.Month)
		shown := slices.ContainsFunc(out.Items, func(i MonthEndItem) bool {
			return i.Agreement.ID == r.AgreementID && month != nil && i.Month == *month
		})
		if !shown {
			out.Uninvoiced = append(out.Uninvoiced, Uninvoiced{r.AgreementID, r.ClientName, partLabel(r.Name, month), InvoiceRef{r.ID, r.Status, r.Number}})
		}
	}
	return out, err
}

func (a *App) monthEndItem(ctx context.Context, l *ledger, m billing.Month) (MonthEndItem, error) {
	item := MonthEndItem{Agreement: l.summary(), Month: m, Closed: l.closed(m), Time: []MonthTime{}, Unapproved: []PersonWeek{}, Unsubmitted: []PersonWeek{}}
	windows, err := l.settle(m)
	if err != nil {
		return item, err
	}
	w := windows[len(windows)-1]
	item.Window = l.view(w)
	item.Line = item.Window.Months[len(item.Window.Months)-1]
	here := slices.DeleteFunc(slices.Clone(l.requests), func(r store.ExtraRequest) bool {
		first := monthOf(r.FirstMonth)
		return first.Before(w.First) || first.After(w.Last)
	})
	if item.Requests, err = a.toExtraRequests(ctx, l.row.ClientID, here); err != nil {
		return item, err
	}
	if item.Closed {
		settlements, err := a.q.ListSettlements(ctx, l.row.ID)
		if err != nil {
			return item, err
		}
		for _, s := range settlements {
			if monthOf(s.Month) == m {
				item.Window.waive(w, s)
			}
		}
	}
	if item.Invoice, err = a.liveInvoice(ctx, a.q, l.row.ID, &m); err != nil {
		return item, err
	}
	if item.Closed && item.Invoice == nil {
		void, err := a.q.GetVoidInvoice(ctx, store.GetVoidInvoiceParams{AgreementID: l.row.ID, Month: m.First().Time()})
		if err == nil {
			item.Voided = &InvoiceRef{void.ID, void.Status, void.Number}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return item, err
		}
	}
	first := m
	if !item.Closed {
		item.Empty, item.settlesFrom = l.empty(windows), l.settlesFrom(w)
		// Months that were invoiced elsewhere are settled with it.
		if first = l.firstOpen(); first.Before(w.First) {
			first = w.First
		}
	}
	rows, err := a.q.ListTimeForMonths(ctx, store.ListTimeForMonthsParams{AgreementID: &l.row.ID, FirstMonth: first.First().Time(), LastMonth: m.First().Time()})
	for _, r := range rows {
		worked := billing.DateOf(r.WorkedOn)
		item.Time = append(item.Time, MonthTime{
			r.ID, r.UserName, r.ProjectName, worked, billing.Minutes(r.Minutes), r.Description, worked.In() != monthOf(r.CountsIn),
		})
	}
	if err != nil || item.Closed {
		return item, err
	}
	past, err := a.q.GetPastWaiver(ctx, store.GetPastWaiverParams{AgreementID: l.row.ID, Month: m.First().Time()})
	if err == nil {
		if n := min(billing.Minutes(past.Minutes), w.Billed); n > 0 {
			item.WaivedBefore = &Waiver{n, past.Reason}
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return item, err
	}
	return item, nil
}

// CloseInput closes one month of an agreement.
type CloseInput struct {
	Month billing.Month `json:"month"`

	// Used and Balance are the figures the manager reviewed. Closing fails if
	// they have changed since.
	Used    billing.Minutes `json:"usedMinutes"`
	Balance billing.Minutes `json:"balanceMinutes"`
	// Amount is the charge for hours over, before any waiver. A client's
	// answer can change it when nothing else has.
	Amount *billing.Pence `json:"amountPence"`

	Waive  billing.Minutes `json:"waiveMinutes"`
	Reason string          `json:"reason"`
}

// CloseMonth locks a finished month's time, settles the window if it ends
// there, and drafts an invoice. It returns nil if there was nothing to charge.
func (a *App) CloseMonth(ctx context.Context, u User, agreementID int64, in CloseInput) (*Drafted, error) {
	if err := optional(&in.Reason, "the reason", 500); err != nil {
		return nil, err
	}
	var ref *Drafted
	err := a.changeAgreement(ctx, agreementID, func(q *store.Queries, l *ledger) error {
		if l.closed(in.Month) {
			return conflict("%s is already closed.", formatMonth(in.Month))
		}
		next, ready := l.closable(a.today())
		if in.Month != next {
			return conflict("Close %s first.", formatMonth(next))
		}
		if !ready {
			return conflict("%s has not finished yet.", formatMonth(next))
		}
		w, line, err := l.month(in.Month)
		if err != nil {
			return err
		}
		if line.Used != in.Used || w.Balance != in.Balance {
			return conflict("The hours have changed since you opened this. Check the new figures, then close it.")
		}
		if in.Amount != nil && w.Amount != *in.Amount {
			return conflict("The charge has changed since you opened this. Check the new figures, then close it.")
		}
		if in.Waive < 0 || in.Waive > w.Billed {
			return invalid("You can waive up to %s.", formatMinutes(w.Billed))
		}
		if in.Waive > 0 && in.Reason == "" {
			return invalid("Say why you are waiving this time.")
		}
		weeks, blocked, err := a.unapproved(ctx, q, agreementID, l.settlesFrom(w), in.Month)
		if err != nil {
			return err
		}
		if blocked {
			return conflict("%s cannot be closed yet: %s not approved.", formatMonth(in.Month), weeksAre(len(weeks)))
		}

		windows, err := l.settle(in.Month)
		if err != nil {
			return err
		}
		for _, w := range windows {
			for _, line := range w.Months {
				if l.closed(line.Month) {
					continue
				}
				waive, reason := billing.Minutes(0), ""
				if line.Month == in.Month && in.Waive > 0 {
					waive, reason = in.Waive, in.Reason
				}
				if err := l.close(ctx, q, u, w, line, waive, reason); err != nil {
					return err
				}
				if l.agreement().Elsewhere(line.Month) {
					continue // that is not news to anybody
				}
				if err := a.announce(ctx, q, MonthClosed, about{Agreement: &agreementID, Month: &line.Month}); err != nil {
					return err
				}
			}
		}
		if err := q.ForgetWaiver(ctx, store.ForgetWaiverParams{AgreementID: agreementID, Month: in.Month.First().Time()}); err != nil {
			return err
		}

		var lines []InvoiceLine
		if line.Fee > 0 {
			lines = append(lines, InvoiceLine{Description: "Monthly fee, " + formatMonth(in.Month), Amount: line.Fee})
		}
		lines = append(lines, l.overLines(w, in.Waive)...)
		summary := fmt.Sprintf("Closed %s for %s", formatMonth(in.Month), l)
		if first := l.firstOpen(); first != in.Month {
			summary += ", and the months before it that were invoiced elsewhere"
		}
		if in.Waive > 0 {
			summary += fmt.Sprintf(", waiving %s: %s", formatMinutes(in.Waive), in.Reason)
		}
		if len(weeks) > 0 {
			summary += ", while " + weeksAre(len(weeks)) + " not approved"
		}
		if err := a.record(ctx, q, AreaBilling, "%s", summary); err != nil {
			return err
		}
		if ref, err = a.draftCharges(ctx, q, l, &in.Month, lines, l.statement(w, in.Waive)); err != nil {
			return err
		}
		return a.closeRequest(ctx, q, l, w) // last, as it changes emails
	})
	return ref, err
}

// close records one month as it stands, and its window if that ends there.
func (l *ledger) close(ctx context.Context, q *store.Queries, u User, w billing.Window, line billing.MonthLine, waive billing.Minutes, reason string) error {
	month := line.Month.First().Time()
	if err := q.CreatePeriod(ctx, store.CreatePeriodParams{
		AgreementID: l.row.ID, Month: month, FeePence: int64(line.Fee), AllowedMinutes: int64(line.Allowed),
		UsedMinutes: int64(line.Used), BalanceMinutes: int64(line.Balance), ClosedBy: u.ID,
	}); err != nil || !w.Settled || line.Month != w.Last {
		return err
	}
	return q.CreateSettlement(ctx, store.CreateSettlementParams{
		AgreementID: l.row.ID, Month: month, FirstMonth: w.First.First().Time(),
		BalanceMinutes: int64(w.Balance), BilledMinutes: int64(w.Billed), WaivedMinutes: int64(waive),
		WaivedReason: reason, RatePence: int64(w.Rate), AmountPence: int64(charge(w.Split(waive))),
		AbsorbedMinutes: int64(w.Absorbed), ExpiredMinutes: int64(w.Expired), CarriedOutMinutes: int64(w.CarriedOut),
	})
}

// Statement is the working shown on an invoice for an hours-based agreement.
type Statement struct {
	Months     []StatementMonth `json:"months"`
	Settled    bool             `json:"settled"`
	Last       billing.Month    `json:"last"`
	CarriedIn  billing.Minutes  `json:"carriedInMinutes"`
	Balance    billing.Minutes  `json:"balanceMinutes"`
	Waived     billing.Minutes  `json:"waivedMinutes"`
	Billed     billing.Minutes  `json:"billedMinutes"` // after any waiver
	CarriedOut billing.Minutes  `json:"carriedOutMinutes"`
}

// StatementMonth is one row of a Statement.
type StatementMonth struct {
	Month   billing.Month   `json:"month"`
	Allowed billing.Minutes `json:"allowedMinutes"`
	Used    billing.Minutes `json:"usedMinutes"`
}

func (l *ledger) statement(w billing.Window, waived billing.Minutes) *Statement {
	if l.row.Kind == PayAsYouGo || l.row.Kind == Retainer {
		return nil
	}
	s := &Statement{
		Settled: w.Settled, Last: w.Last, CarriedIn: w.CarriedIn, Balance: w.Balance,
		Waived: waived, Billed: w.Billed - waived, CarriedOut: w.CarriedOut,
	}
	for _, m := range w.Months {
		s.Months = append(s.Months, StatementMonth{m.Month, m.Allowed, m.Used})
	}
	return s
}

// ReopenMonth undoes the latest close. Its draft invoice is deleted, or if
// there is more to it than that month, keeps a place for it. The months that
// were invoiced elsewhere were closed with the first that was not, and open with
// it too.
func (a *App) ReopenMonth(ctx context.Context, agreementID int64) error {
	return a.changeHours(ctx, agreementID, func(q *store.Queries, l *ledger) error {
		if l.lastClosed == nil {
			return conflict("No months are closed.")
		}
		month := l.lastClosed.First().Time()
		if err := a.takeCharges(ctx, q, l, *l.lastClosed); err != nil {
			return err
		}
		if err := q.KeepWaiver(ctx, store.KeepWaiverParams{AgreementID: agreementID, Month: month}); err != nil {
			return err
		}
		from, also := month, ""
		if first := l.row.InvoicedFrom; first != nil && first.Equal(month) {
			from, also = monthOf(l.row.StartDate).First().Time(), ", and the months before it that were invoiced elsewhere"
		}
		if err := q.DeletePeriodsFrom(ctx, store.DeletePeriodsFromParams{AgreementID: agreementID, Month: from}); err != nil {
			return err
		}
		if also != "" {
			then := *l
			then.lastClosed = nil
			moved, err := then.placeBilled(ctx, q) // it may have been imported since
			if err != nil {
				return err
			}
			also += moved
		}
		if err := a.announce(ctx, q, MonthReopened, about{Agreement: &agreementID, Month: l.lastClosed}); err != nil {
			return err
		}
		return a.record(ctx, q, AreaBilling, "Reopened %s for %s%s", formatMonth(*l.lastClosed), l, also)
	})
}

func (s *Statement) encode() ([]byte, error) {
	if s == nil {
		return nil, nil
	}
	return json.Marshal(s)
}
