package app

import (
	"context"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/morganzwest/hoursettle/internal/billing"
	"github.com/morganzwest/hoursettle/internal/store"
)

// Kinds of agreement. All but Fixed are settings of the same calculation.
const (
	PayAsYouGo = "payg"
	Retainer   = "retainer"
	Monthly    = "monthly"
	Rollover   = "rollover"
	Averaged   = "averaged"
	Fixed      = "fixed"
)

// Terms are an agreement's figures from a date onwards.
type Terms struct {
	From        billing.Date    `json:"from"`
	MonthlyFee  billing.Pence   `json:"monthlyFeePence"`
	Allowance   billing.Minutes `json:"allowanceMinutes"`
	OverageRate billing.Pence   `json:"overageRatePence"`
}

// AgreementInput describes a new agreement. Settings that do not apply to its
// kind are ignored.
type AgreementInput struct {
	ClientID     int64            `json:"clientId"`
	Name         string           `json:"name"`
	Kind         string           `json:"kind"`
	Start        billing.Date     `json:"start"`
	End          *billing.Date    `json:"end"`
	WindowMonths int32            `json:"windowMonths"`
	BillOverage  bool             `json:"billOverage"`
	CarryUnused  bool             `json:"carryUnused"`
	CarryCap     *billing.Minutes `json:"carryCapMinutes"`
	Terms        Terms            `json:"terms"`
	FixedFee     billing.Pence    `json:"fixedFeePence"`
	Estimate     *billing.Minutes `json:"estimateMinutes"`
}

// normalise applies what each kind of agreement implies.
func (in *AgreementInput) normalise() error {
	if err := text(&in.Name, "a name for the agreement", 100); err != nil {
		return err
	}
	if in.Start == (billing.Date{}) {
		return invalid("Choose a start date.")
	}
	if in.Kind != Averaged {
		in.WindowMonths = 1
	}
	if in.Kind != Rollover && in.Kind != Averaged {
		in.CarryUnused = false
	}
	if in.Kind == Rollover {
		in.CarryUnused = true
	}
	if !in.CarryUnused {
		in.CarryCap = nil
	}
	in.Terms.From = in.Start
	normaliseTerms(in.Kind, &in.Terms)

	switch in.Kind {
	case PayAsYouGo:
		in.BillOverage = true
	case Retainer, Fixed:
		in.BillOverage = false
	case Averaged:
		if in.WindowMonths < 2 || in.WindowMonths > 12 {
			return invalid("Average over 2 to 12 months.")
		}
	case Monthly, Rollover:
	default:
		return invalid("Choose a type of agreement.")
	}
	if in.Kind == Fixed {
		if in.FixedFee <= 0 {
			return invalid("Enter the fixed price.")
		}
		if in.Estimate != nil && *in.Estimate < 0 {
			return invalid("The estimate cannot be negative.")
		}
	}
	return nil
}

func normaliseTerms(kind string, t *Terms) {
	switch kind {
	case PayAsYouGo:
		t.MonthlyFee, t.Allowance = 0, 0
	case Retainer:
		t.Allowance, t.OverageRate = 0, 0
	case Fixed:
		*t = Terms{From: t.From}
	}
}

// CreateAgreement adds an agreement to a client.
func (a *App) CreateAgreement(ctx context.Context, in AgreementInput) (int64, error) {
	var id int64
	err := a.tx(ctx, func(q *store.Queries) error {
		var err error
		id, err = a.createAgreement(ctx, q, in)
		return err
	})
	return id, err
}

func (a *App) createAgreement(ctx context.Context, q *store.Queries, in AgreementInput) (int64, error) {
	if err := in.normalise(); err != nil {
		return 0, err
	}
	p := store.CreateAgreementParams{
		ClientID: in.ClientID, Name: in.Name, Kind: in.Kind,
		StartDate: in.Start.Time(), EndDate: timePtr(in.End), WindowMonths: in.WindowMonths,
		BillOverage: in.BillOverage, CarryUnused: in.CarryUnused, CarryCapMinutes: (*int64)(in.CarryCap),
	}
	if in.Kind == Fixed {
		p.FixedFeePence, p.EstimateMinutes = (*int64)(&in.FixedFee), (*int64)(in.Estimate)
	}
	check := ledger{row: store.Agreement{
		Kind: p.Kind, StartDate: p.StartDate, EndDate: p.EndDate, WindowMonths: p.WindowMonths,
		BillOverage: p.BillOverage, CarryUnused: p.CarryUnused, CarryCapMinutes: p.CarryCapMinutes,
	}, terms: []Terms{in.Terms}}
	if err := check.agreement().Validate(); err != nil {
		return 0, invalid("Check the agreement: %s.", err)
	}

	client, err := q.GetClient(ctx, in.ClientID)
	if err != nil {
		return 0, missing(err, "client")
	}
	id, err := q.CreateAgreement(ctx, p)
	if err != nil {
		return 0, err
	}
	if err := q.PutTerms(ctx, termsParams(id, in.Terms)); err != nil {
		return 0, err
	}
	return id, a.record(ctx, q, AreaBilling, "Added the agreement %s, %s, from %s", client.Name, in.Name, formatDate(in.Start))
}

func termsParams(id int64, t Terms) store.PutTermsParams {
	return store.PutTermsParams{
		AgreementID: id, FromDate: t.From.Time(), MonthlyFeePence: int64(t.MonthlyFee),
		AllowanceMinutes: int64(t.Allowance), OverageRatePence: int64(t.OverageRate),
	}
}

// DeleteAgreement removes an agreement that has never been used.
func (a *App) DeleteAgreement(ctx context.Context, id int64) error {
	return a.changeAgreement(ctx, id, func(q *store.Queries, l *ledger) error {
		err := q.DeleteAgreement(ctx, id)
		var pg *pgconn.PgError
		if errors.As(err, &pg) && (pg.Code == "23503" || pg.Code == "23001") {
			return conflict("This agreement has projects, time, invoices or requests for extra hours, so it cannot be deleted. Set an end date instead.")
		} else if err != nil {
			return err
		}
		return a.record(ctx, q, AreaBilling, "Deleted the agreement %s", l)
	})
}

// ledger is everything needed to work out one agreement.
type ledger struct {
	row        store.Agreement
	clientName string
	terms      []Terms
	overrides  map[billing.Month]billing.Minutes
	used       map[billing.Month]billing.Minutes
	lastClosed *billing.Month
	requests   []store.ExtraRequest // for extra hours, oldest first
}

func (l *ledger) String() string { return l.clientName + ", " + l.row.Name }

func loadLedger(ctx context.Context, q *store.Queries, id int64) (*ledger, error) {
	row, err := q.GetAgreement(ctx, id)
	if err != nil {
		return nil, missing(err, "agreement")
	}
	list, err := loadLedgers(ctx, q, []store.ListAgreementsRow{store.ListAgreementsRow(row)})
	if err != nil {
		return nil, err
	}
	return list[0], nil
}

// loadLedgers fills in several agreements at once.
func loadLedgers(ctx context.Context, q *store.Queries, rows []store.ListAgreementsRow) ([]*ledger, error) {
	out, byID, ids := []*ledger{}, map[int64]*ledger{}, []int64{}
	for _, r := range rows {
		l := &ledger{
			row: r.Agreement, clientName: r.ClientName,
			overrides: map[billing.Month]billing.Minutes{},
			used:      map[billing.Month]billing.Minutes{},
		}
		out, ids = append(out, l), append(ids, r.Agreement.ID)
		byID[r.Agreement.ID] = l
	}
	terms, err := q.ListTerms(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, t := range terms {
		l := byID[t.AgreementID]
		l.terms = append(l.terms, Terms{
			billing.DateOf(t.FromDate), billing.Pence(t.MonthlyFeePence),
			billing.Minutes(t.AllowanceMinutes), billing.Pence(t.OverageRatePence),
		})
	}
	overrides, err := q.ListOverrides(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, o := range overrides {
		byID[o.AgreementID].overrides[monthOf(o.Month)] = billing.Minutes(o.Minutes)
	}
	used, err := q.UsedByMonth(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, u := range used {
		byID[u.AgreementID].used[monthOf(u.CountsIn)] = billing.Minutes(u.Minutes)
	}
	closed, err := q.LastClosedMonths(ctx, ids)
	for _, c := range closed {
		m := monthOf(c.Month)
		byID[c.AgreementID].lastClosed = &m
	}
	if err != nil {
		return nil, err
	}
	requests, err := q.ListExtraRequests(ctx, ids)
	for _, r := range requests {
		byID[r.AgreementID].requests = append(byID[r.AgreementID].requests, r)
	}
	return out, err
}

// agreement puts the stored settings into the form the calculation uses.
func (l *ledger) agreement() billing.Agreement {
	b := billing.Agreement{
		Start: billing.DateOf(l.row.StartDate), End: datePtr(l.row.EndDate),
		Unlimited:    l.row.Kind == Retainer || l.row.Kind == Fixed,
		WindowMonths: int(l.row.WindowMonths), Overage: billing.AbsorbOverage,
		CarryCap: (*billing.Minutes)(l.row.CarryCapMinutes), AllowanceOverrides: l.overrides,
		Extras: l.extras(),
	}
	if l.row.BillOverage {
		b.Overage = billing.BillOverage
	}
	if l.row.CarryUnused {
		b.Unused = billing.CarryUnused
	}
	for _, t := range l.terms {
		b.Terms = append(b.Terms, billing.Terms(t))
	}
	return b
}

func (l *ledger) settle(through billing.Month) ([]billing.Window, error) {
	return billing.Settle(l.agreement(), l.used, through)
}

func (l *ledger) closed(m billing.Month) bool {
	return l.lastClosed != nil && !m.After(*l.lastClosed)
}

// firstOpen is the earliest month that has not been closed.
func (l *ledger) firstOpen() billing.Month {
	if l.lastClosed != nil {
		return l.lastClosed.Add(1)
	}
	return monthOf(l.row.StartDate)
}

// changeAgreement locks an agreement so its time and months stay still, then
// runs fn.
func (a *App) changeAgreement(ctx context.Context, id int64, fn func(*store.Queries, *ledger) error) error {
	return a.tx(ctx, func(q *store.Queries) error {
		if _, err := q.LockAgreement(ctx, id); err != nil {
			return missing(err, "agreement")
		}
		l, err := loadLedger(ctx, q, id)
		if err != nil {
			return err
		}
		return fn(q, l)
	})
}

// ChangeTerms sets new figures from a date onwards.
func (a *App) ChangeTerms(ctx context.Context, id int64, t Terms) error {
	if t.MonthlyFee < 0 || t.Allowance < 0 || t.OverageRate < 0 {
		return invalid("Fees, hours and rates cannot be negative.")
	}
	return a.changeAgreement(ctx, id, func(q *store.Queries, l *ledger) error {
		switch {
		case l.row.Kind == Fixed:
			return invalid("A fixed-price project has no monthly terms.")
		case t.From.Before(billing.DateOf(l.row.StartDate)):
			return invalid("New terms cannot begin before the agreement does.")
		case l.row.EndDate != nil && t.From.After(billing.DateOf(*l.row.EndDate)):
			return invalid("New terms cannot begin after the agreement ends.")
		case l.closed(t.From.In()):
			return conflict("%s is closed. New terms can begin from 1 %s.", formatMonth(t.From.In()), formatMonth(l.firstOpen()))
		}
		normaliseTerms(l.row.Kind, &t)
		if err := q.PutTerms(ctx, termsParams(id, t)); err != nil {
			return err
		}
		var parts []string
		if l.row.Kind != PayAsYouGo {
			parts = append(parts, formatPence(t.MonthlyFee)+" a month")
		}
		if l.row.Kind != PayAsYouGo && l.row.Kind != Retainer {
			parts = append(parts, formatMinutes(t.Allowance))
		}
		if l.row.Kind != Retainer {
			parts = append(parts, formatPence(t.OverageRate)+" an hour")
		}
		return a.record(ctx, q, AreaBilling, "Set new terms for %s from %s: %s", l, formatDate(t.From), joinWords(parts))
	})
}

// OverrideAllowance replaces one month's allowance, or restores the calculated
// one if minutes is nil.
func (a *App) OverrideAllowance(ctx context.Context, id int64, m billing.Month, minutes *billing.Minutes) error {
	if minutes != nil && *minutes < 0 {
		return invalid("The allowance cannot be negative.")
	}
	return a.changeAgreement(ctx, id, func(q *store.Queries, l *ledger) error {
		switch {
		case l.agreement().Unlimited || l.row.Kind == PayAsYouGo:
			return invalid("This type of agreement has no allowance.")
		case !l.agreement().Covers(m):
			return invalid("The agreement does not cover %s.", formatMonth(m))
		case l.closed(m):
			return conflict("%s is closed.", formatMonth(m))
		}
		month := m.First().Time()
		if minutes == nil {
			if err := q.DeleteOverride(ctx, store.DeleteOverrideParams{AgreementID: id, Month: month}); err != nil {
				return err
			}
			return a.record(ctx, q, AreaBilling, "Restored the usual hours for %s in %s", l, formatMonth(m))
		}
		if err := q.PutOverride(ctx, store.PutOverrideParams{AgreementID: id, Month: month, Minutes: int64(*minutes)}); err != nil {
			return err
		}
		return a.record(ctx, q, AreaBilling, "Set the hours for %s in %s to %s", l, formatMonth(m), formatMinutes(*minutes))
	})
}

// EndAgreement sets the last day covered, or makes it open-ended if end is nil.
func (a *App) EndAgreement(ctx context.Context, id int64, end *billing.Date) error {
	return a.changeAgreement(ctx, id, func(q *store.Queries, l *ledger) error {
		if l.row.EndDate != nil && l.closed(monthOf(*l.row.EndDate)) {
			return conflict("The final month is closed. Reopen it before changing the end date.")
		}
		if end != nil {
			if end.Before(billing.DateOf(l.row.StartDate)) {
				return invalid("The agreement cannot end before it starts.")
			}
			if l.closed(end.In()) {
				return conflict("%s is closed. Reopen it, or choose a later date.", formatMonth(end.In()))
			}
			last, err := q.LastWorkedOn(ctx, &id)
			if err == nil && billing.DateOf(last).After(*end) {
				return conflict("Time has been logged up to %s. Move it, or choose a later date.", formatDate(billing.DateOf(last)))
			} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		request := l.waiting()
		var asked billing.Window
		if request != nil {
			var err error
			if asked, _, err = l.wholeWindow(monthOf(request.FirstMonth)); err != nil {
				return err
			}
		}
		cut := l.row.EndDate == nil || end != nil && end.Before(billing.DateOf(*l.row.EndDate))
		if err := q.SetAgreementEnd(ctx, store.SetAgreementEndParams{ID: id, EndDate: timePtr(end)}); err != nil {
			return err
		}
		l.row.EndDate = timePtr(end)
		if request != nil {
			// If its period is now another one, a request asks for the wrong thing.
			now, ok, err := l.wholeWindow(monthOf(request.FirstMonth))
			if err != nil {
				return err
			}
			short := cut && end != nil && end.Before(now.Last.Last())
			if !ok || short || now.Last != asked.Last {
				if err := a.withdraw(ctx, q, l, *request); err != nil {
					return err
				}
			}
		}
		if end == nil {
			return a.record(ctx, q, AreaBilling, "Removed the end date of %s", l)
		}
		return a.record(ctx, q, AreaBilling, "Set %s to end on %s", l, formatDate(*end))
	})
}

// MonthView is one month's figures.
type MonthView struct {
	Month    billing.Month   `json:"month"`
	Closed   bool            `json:"closed"`
	Fee      billing.Pence   `json:"feePence"`
	Allowed  billing.Minutes `json:"allowedMinutes"`
	Used     billing.Minutes `json:"usedMinutes"`
	Variance billing.Minutes `json:"varianceMinutes"`
	Balance  billing.Minutes `json:"balanceMinutes"`
}

// WindowView is a run of months settled together.
type WindowView struct {
	First        billing.Month   `json:"first"`
	Last         billing.Month   `json:"last"`
	Months       []MonthView     `json:"months"`
	Settled      bool            `json:"settled"`
	CarriedIn    billing.Minutes `json:"carriedInMinutes"`
	Balance      billing.Minutes `json:"balanceMinutes"`
	Billed       billing.Minutes `json:"billedMinutes"` // before any waiver
	Waived       billing.Minutes `json:"waivedMinutes"`
	WaivedReason string          `json:"waivedReason"`
	Rate         billing.Pence   `json:"ratePence"`
	Amount       billing.Pence   `json:"amountPence"` // after any waiver
	Absorbed     billing.Minutes `json:"absorbedMinutes"`
	Expired      billing.Minutes `json:"expiredMinutes"`
	CarriedOut   billing.Minutes `json:"carriedOutMinutes"`
	// Parts are the prices behind Amount: agreed extra hours, then the rest.
	Parts    []PartView      `json:"parts"`
	Included billing.Minutes `json:"includedMinutes"` // so far, with anything carried in
	Extra    billing.Minutes `json:"extraMinutes"`    // agreed for this window
	CanAsk   bool            `json:"canAsk"`          // for extra hours
}

// PartView is some of the hours billed, at one price.
type PartView struct {
	Minutes billing.Minutes `json:"minutes"`
	Rate    billing.Pence   `json:"ratePence"`
	Amount  billing.Pence   `json:"amountPence"`
	Agreed  bool            `json:"agreed"`
}

func viewParts(parts []billing.Part) []PartView {
	out := []PartView{}
	for _, p := range parts {
		out = append(out, PartView(p))
	}
	return out
}

// waive shows a window as it was closed.
func (v *WindowView) waive(w billing.Window, s store.Settlement) {
	v.Waived, v.WaivedReason, v.Amount = billing.Minutes(s.WaivedMinutes), s.WaivedReason, billing.Pence(s.AmountPence)
	v.Parts = viewParts(w.Split(v.Waived))
}

func (l *ledger) view(w billing.Window) WindowView {
	v := WindowView{
		First: w.First, Last: w.Last, Settled: w.Settled, CarriedIn: w.CarriedIn, Balance: w.Balance,
		Billed: w.Billed, Rate: w.Rate, Amount: w.Amount, Absorbed: w.Absorbed,
		Expired: w.Expired, CarriedOut: w.CarriedOut, Months: []MonthView{},
		Parts: viewParts(w.Split(0)), Included: w.Included(), Extra: l.agreedExtra(w), CanAsk: l.canAsk(w),
	}
	for _, m := range w.Months {
		v.Months = append(v.Months, MonthView{m.Month, l.closed(m.Month), m.Fee, m.Allowed, m.Used, m.Variance, m.Balance})
	}
	return v
}

// AgreementSummary is an agreement's settings.
type AgreementSummary struct {
	ID           int64            `json:"id"`
	ClientID     int64            `json:"clientId"`
	ClientName   string           `json:"clientName"`
	Name         string           `json:"name"`
	Kind         string           `json:"kind"`
	Start        billing.Date     `json:"start"`
	End          *billing.Date    `json:"end"`
	WindowMonths int32            `json:"windowMonths"`
	BillOverage  bool             `json:"billOverage"`
	CarryUnused  bool             `json:"carryUnused"`
	CarryCap     *billing.Minutes `json:"carryCapMinutes"`
	FixedFee     *billing.Pence   `json:"fixedFeePence"`
	Estimate     *billing.Minutes `json:"estimateMinutes"`
	Terms        []Terms          `json:"terms"`
}

func (l *ledger) summary() AgreementSummary {
	r := l.row
	return AgreementSummary{
		ID: r.ID, ClientID: r.ClientID, ClientName: l.clientName, Name: r.Name, Kind: r.Kind,
		Start: billing.DateOf(r.StartDate), End: datePtr(r.EndDate), WindowMonths: r.WindowMonths,
		BillOverage: r.BillOverage, CarryUnused: r.CarryUnused, CarryCap: (*billing.Minutes)(r.CarryCapMinutes),
		FixedFee: (*billing.Pence)(r.FixedFeePence), Estimate: (*billing.Minutes)(r.EstimateMinutes), Terms: l.terms,
	}
}

// AgreementDetail is an agreement with its full history.
type AgreementDetail struct {
	AgreementSummary
	FirstOpen billing.Month                     `json:"firstOpen"`
	CanReopen bool                              `json:"canReopen"`
	Used      billing.Minutes                   `json:"usedMinutes"`
	Overrides map[billing.Month]billing.Minutes `json:"overrides"`
	Windows   []WindowView                      `json:"windows"`  // newest first
	Invoice   *InvoiceRef                       `json:"invoice"`  // for a fixed price
	Requests  []ExtraRequest                    `json:"requests"` // for extra hours, newest first
}

// Agreements lists every agreement's settings.
func (a *App) Agreements(ctx context.Context) ([]AgreementSummary, error) {
	ledgers, err := a.ledgers(ctx, nil)
	out := []AgreementSummary{}
	for _, l := range ledgers {
		out = append(out, l.summary())
	}
	return out, err
}

// ledgers loads every agreement with the given clients, or with any client if
// clients is nil.
func (a *App) ledgers(ctx context.Context, clients []int64) ([]*ledger, error) {
	rows, err := a.q.ListAgreements(ctx, store.ListAgreementsParams{ClientIds: clients})
	if err != nil {
		return nil, err
	}
	return loadLedgers(ctx, a.q, rows)
}

// Agreement returns one agreement and its history up to this month, to anyone
// who may see its client's money.
func (a *App) Agreement(ctx context.Context, u User, id int64) (AgreementDetail, error) {
	l, err := loadLedger(ctx, a.q, id)
	if err != nil {
		return AgreementDetail{}, err
	}
	if r, err := a.reach(ctx, u); err != nil {
		return AgreementDetail{}, err
	} else if !r.seesMoney(l.row.ClientID) {
		return AgreementDetail{}, &Error{NotFound, "That agreement does not exist."}
	}
	d := AgreementDetail{
		AgreementSummary: l.summary(), FirstOpen: l.firstOpen(), CanReopen: l.lastClosed != nil,
		Overrides: l.overrides, Windows: []WindowView{}, Requests: []ExtraRequest{},
	}
	if d.Requests, err = a.toExtraRequests(ctx, l.row.ClientID, l.requests); err != nil {
		return d, err
	}
	slices.Reverse(d.Requests)
	for _, m := range l.used {
		d.Used += m
	}
	if l.row.Kind == Fixed {
		d.Invoice, err = a.liveInvoice(ctx, a.q, id, nil)
		return d, err
	}
	windows, err := l.settle(a.today().In())
	if err != nil {
		return d, err
	}
	settlements, err := a.q.ListSettlements(ctx, id)
	if err != nil {
		return d, err
	}
	for _, w := range windows {
		v := l.view(w)
		for _, s := range settlements {
			if monthOf(s.Month) == w.Last {
				v.waive(w, s)
			}
		}
		d.Windows = append([]WindowView{v}, d.Windows...)
	}
	return d, nil
}

// Balance is how much time an agreement has left. It holds no money, because
// members can see it.
type Balance struct {
	AgreementID   int64           `json:"agreementId"`
	ClientName    string          `json:"clientName"`
	AgreementName string          `json:"agreementName"`
	Last          *billing.Month  `json:"last"` // when it settles; null for an estimate
	Allowed       billing.Minutes `json:"allowedMinutes"`
	Used          billing.Minutes `json:"usedMinutes"`
	// Extra is what the client agreed to on top.
	Extra billing.Minutes `json:"extraMinutes,omitempty"`
}

// Balances returns the time left on the agreements behind a user's projects.
func (a *App) Balances(ctx context.Context, u User) ([]Balance, error) {
	projects, err := a.Projects(ctx, u)
	if err != nil {
		return nil, err
	}
	ids := []int64{}
	for _, p := range projects {
		if p.AgreementID != nil && p.Active {
			ids = append(ids, *p.AgreementID)
		}
	}
	rows, err := a.q.ListAgreements(ctx, store.ListAgreementsParams{Ids: ids})
	if err != nil {
		return nil, err
	}
	ledgers, err := loadLedgers(ctx, a.q, rows)
	if err != nil {
		return nil, err
	}
	out := []Balance{}
	for _, l := range ledgers {
		b, ok, err := l.balance(a.today())
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, b)
		}
	}
	return out, nil
}

// balance reports false for agreements with nothing to run out of.
func (l *ledger) balance(today billing.Date) (Balance, bool, error) {
	b := Balance{AgreementID: l.row.ID, ClientName: l.clientName, AgreementName: l.row.Name}
	if l.row.Kind == Fixed {
		if l.row.EstimateMinutes == nil {
			return b, false, nil
		}
		b.Allowed = billing.Minutes(*l.row.EstimateMinutes)
		for _, m := range l.used {
			b.Used += m
		}
		return b, true, nil
	}
	if l.row.Kind == PayAsYouGo || l.row.Kind == Retainer || !l.agreement().Covers(today.In()) {
		return b, false, nil
	}
	windows, err := l.settle(today.In())
	if err != nil {
		return b, false, err
	}
	// Work to the end of the window, so months still to come add their hours.
	last := windows[len(windows)-1].Last
	if windows, err = l.settle(last); err != nil {
		return b, false, err
	}
	w := windows[len(windows)-1]
	b.Last, b.Allowed, b.Used, b.Extra = &last, w.Included(), used(w), billing.Follows(w.Included(), l.extrasIn(w))
	return b, true, nil
}
