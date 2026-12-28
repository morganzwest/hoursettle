package app

import (
	"context"
	"slices"

	"github.com/morganzwest/hoursettle/internal/billing"
	"github.com/morganzwest/hoursettle/internal/store"
)

const (
	replayMost  = 36 // months back
	replayUsual = 12 // months, to begin with
)

// OtherTerms are terms to try. Settings that do not apply to the kind are
// ignored, as they are for a new agreement.
type OtherTerms struct {
	Kind         string           `json:"kind"`
	WindowMonths int32            `json:"windowMonths"`
	BillOverage  bool             `json:"billOverage"`
	CarryUnused  bool             `json:"carryUnused"`
	CarryCap     *billing.Minutes `json:"carryCapMinutes"`
	MonthlyFee   billing.Pence    `json:"monthlyFeePence"`
	Allowance    billing.Minutes  `json:"allowanceMinutes"`
	OverageRate  billing.Pence    `json:"overageRatePence"`
}

// ReplayInput asks what other terms would have come to.
type ReplayInput struct {
	From  *billing.Month `json:"from"`  // one of Replay.Starts, or null for about a year ago
	Other *OtherTerms    `json:"other"` // null shows only the terms as agreed
}

// Replay compares an agreement's finished months with the same months under
// other terms.
type Replay struct {
	Agreement AgreementSummary `json:"agreement"`
	Starts    []billing.Month  `json:"starts"` // where it can begin; none if no month has finished
	From      *billing.Month   `json:"from"`
	To        *billing.Month   `json:"to"`
	Agreed    *ReplaySide      `json:"agreed"`
	Other     *ReplaySide      `json:"other"`
	// Charged is null if they were charged what the terms come to.
	Charged *ReplayCharged `json:"charged"`
	// Elsewhere is the last month that was invoiced elsewhere, if any was. What
	// they were charged for those is not known.
	Elsewhere *billing.Month `json:"elsewhere,omitempty"`
	// Closed is the last month of the last period that is closed, if any is.
	Closed *billing.Month `json:"closed"`
	// Discounts were taken off the invoices for these months, and are in none
	// of the figures: they may be for something else on the same invoice.
	Discounts   billing.Pence `json:"discountsPence"`
	Suggestions []Suggestion  `json:"suggestions"`
	Replaced    *Replacement  `json:"replacedBy,omitempty"` // so nothing else can take over
	Asked       bool          `json:"asked"`                // the client has yet to answer a request for extra hours
}

// ReplayCharged is what was charged at the time, up to the last period that is
// closed, and what the terms as agreed come to for the same months.
type ReplayCharged struct {
	To     billing.Month `json:"to"`
	Billed billing.Pence `json:"billedPence"`
	Agreed billing.Pence `json:"agreedPence"`
}

// ReplaySide is what one set of terms comes to, before tax.
type ReplaySide struct {
	Fees     billing.Pence   `json:"feesPence"`
	Extra    billing.Pence   `json:"extraPence"`
	Total    billing.Pence   `json:"totalPence"`
	PerHour  *billing.Pence  `json:"perHourPence"`
	Used     billing.Minutes `json:"usedMinutes"`
	Billed   billing.Minutes `json:"billedMinutes"`
	Absorbed billing.Minutes `json:"absorbedMinutes"`
	Expired  billing.Minutes `json:"expiredMinutes"`
	Carried  billing.Minutes `json:"carriedMinutes"`
	Cut      bool            `json:"cut"` // settled partway through a period
	Months   []ReplayMonth   `json:"months"`
}

// ReplayMonth is one month of a side.
type ReplayMonth struct {
	Month billing.Month   `json:"month"`
	Used  billing.Minutes `json:"usedMinutes"`
	Fee   billing.Pence   `json:"feePence"`
	Extra billing.Pence   `json:"extraPence"`
}

// Suggestion is a set of terms worth trying.
type Suggestion struct {
	Name  string     `json:"name"`
	Terms OtherTerms `json:"terms"`
}

func toSide(o billing.Outcome) *ReplaySide {
	s := &ReplaySide{
		Fees: o.Fees, Extra: o.Extra, Total: o.Total(), PerHour: perHour(o.Total(), o.Used), Used: o.Used,
		Billed: o.Billed, Absorbed: o.Absorbed, Expired: o.Expired, Carried: o.Carried, Cut: o.Cut, Months: []ReplayMonth{},
	}
	for _, m := range o.Months {
		s.Months = append(s.Months, ReplayMonth(m))
	}
	return s
}

// Replay works out an agreement's finished months under its own terms and
// under others, for anyone who may see its client's money. It changes nothing.
func (a *App) Replay(ctx context.Context, u User, id int64, in ReplayInput) (Replay, error) {
	out := Replay{Starts: []billing.Month{}, Suggestions: []Suggestion{}}
	l, err := a.moneyLedger(ctx, u, id)
	if err != nil {
		return out, err
	}
	if !hasMonths(l.row.Kind) {
		return out, invalid("Only an agreement with monthly terms can be tried under others.")
	}
	out.Agreement, out.Asked = l.summary(), l.waiting() != nil
	if out.Replaced, err = a.replacement(ctx, id); err != nil {
		return out, err
	}
	today, agreement := a.today(), l.agreement()
	last := today.In().Add(-1)
	if agreement.End != nil && agreement.End.Before(today) {
		last = agreement.End.In()
	}
	for m := agreement.Start.In(); !m.After(last); m = m.Add(agreement.WindowMonths) {
		if last.Sub(m) < replayMost {
			out.Starts = append(out.Starts, m)
		}
	}
	if len(out.Starts) == 0 {
		return out, nil
	}
	from := out.Starts[0]
	for _, m := range out.Starts {
		if last.Sub(m)+1 >= replayUsual {
			from = m
		}
	}
	if in.From != nil {
		if from = *in.From; !slices.Contains(out.Starts, from) {
			return out, invalid("Start with the first month of one of the agreement's periods.")
		}
	}
	out.From, out.To = &from, &last
	for m := from; !m.After(last) && agreement.Elsewhere(m); m = m.Add(1) {
		out.Elsewhere = new(m)
	}

	agreed, err := billing.Replay(agreement, l.used, from, last)
	if err != nil {
		return out, err
	}
	out.Agreed = toSide(agreed)
	out.Suggestions = l.suggest(agreed, today)
	if out.Closed = l.lastPeriod(from, last); out.Closed != nil {
		if out.Charged, err = a.charged(ctx, l, from, *out.Closed); err != nil {
			return out, err
		}
	}
	less, err := a.q.DiscountsOn(ctx, store.DiscountsOnParams{AgreementID: id, First: from.First().Time(), Last: last.First().Time()})
	if err != nil {
		return out, err
	}
	out.Discounts = billing.Pence(less)
	if in.Other == nil {
		return out, nil
	}
	start := from.First()
	if agreement.Start.After(start) {
		start = agreement.Start
	}
	other, err := in.Other.agreement(start, agreement.End)
	if err != nil {
		return out, err
	}
	result, err := billing.Replay(other, l.used, from, last)
	if err != nil {
		return out, err
	}
	out.Other = toSide(result)
	return out, nil
}

// lastPeriod is the last month of the last period that is closed, of those
// between two months.
func (l *ledger) lastPeriod(from, last billing.Month) *billing.Month {
	agreement := l.agreement()
	var to *billing.Month
	for m := from; !m.After(last); m = m.Add(agreement.WindowMonths) {
		end := m.Add(agreement.WindowMonths - 1)
		if agreement.End != nil && end.After(agreement.End.In()) {
			end = agreement.End.In()
		}
		if end.After(last) || !l.closed(end) {
			break
		}
		to = &end
	}
	return to
}

// charged compares what closed periods were charged with what the terms come
// to. It is nil if that is the same. What was invoiced elsewhere counts as the
// terms have it.
func (a *App) charged(ctx context.Context, l *ledger, from, to billing.Month) (*ReplayCharged, error) {
	agreed, err := billing.Replay(l.agreement(), l.used, from, to)
	if err != nil {
		return nil, err
	}
	settlements, err := a.q.ListSettlements(ctx, l.row.ID)
	if err != nil {
		return nil, err
	}
	out := &ReplayCharged{To: to, Billed: agreed.Fees, Agreed: agreed.Total()}
	for _, s := range settlements {
		if m := monthOf(s.Month); !m.Before(from) && !m.After(to) && !l.agreement().Elsewhere(m) {
			out.Billed += billing.Pence(s.AmountPence)
		}
	}
	for _, m := range agreed.Months {
		if l.agreement().Elsewhere(m.Month) {
			out.Billed += m.Extra
		}
	}
	if out.Billed == out.Agreed {
		return nil, nil
	}
	return out, nil
}

func (t OtherTerms) agreement(start billing.Date, end *billing.Date) (billing.Agreement, error) {
	in := AgreementInput{
		Name: "Other terms", Kind: t.Kind, Start: start, WindowMonths: t.WindowMonths,
		BillOverage: t.BillOverage, CarryUnused: t.CarryUnused, CarryCap: t.CarryCap,
		Terms: Terms{MonthlyFee: t.MonthlyFee, Allowance: t.Allowance, OverageRate: t.OverageRate},
	}
	if !hasMonths(t.Kind) {
		return billing.Agreement{}, invalid("Choose a type of agreement with monthly terms.")
	}
	if err := in.normalise(); err != nil {
		return billing.Agreement{}, err
	}
	l := ledger{row: store.Agreement{
		Kind: in.Kind, StartDate: start.Time(), EndDate: timePtr(end), WindowMonths: in.WindowMonths,
		BillOverage: in.BillOverage, CarryUnused: in.CarryUnused, CarryCapMinutes: (*int64)(in.CarryCap),
	}, terms: []Terms{in.Terms}}
	b := l.agreement()
	if err := b.Validate(); err != nil {
		return b, invalid("Check the terms: %s.", err)
	}
	return b, nil
}

// suggest offers terms that often suit better than hours settled each month.
func (l *ledger) suggest(o billing.Outcome, today billing.Date) []Suggestion {
	out := []Suggestion{}
	now := l.termsOn(today)
	terms := OtherTerms{
		Kind: l.row.Kind, WindowMonths: l.row.WindowMonths, BillOverage: l.row.BillOverage, CarryUnused: l.row.CarryUnused,
		CarryCap: (*billing.Minutes)(l.row.CarryCapMinutes), MonthlyFee: now.MonthlyFee, Allowance: now.Allowance, OverageRate: now.OverageRate,
	}
	if now.Allowance == 0 || l.row.Kind == Retainer || l.row.Kind == PayAsYouGo {
		return out
	}
	if l.row.Kind != Averaged {
		quarter := terms
		quarter.Kind, quarter.WindowMonths, quarter.CarryUnused, quarter.CarryCap = Averaged, 3, false, nil
		out = append(out, Suggestion{"Average over 3 months", quarter})
	}
	// Extra hours that cost more than agreed ones may as well be agreed.
	used := []billing.Minutes{}
	for _, m := range o.Months {
		used = append(used, m.Used)
	}
	slices.Sort(used)
	typical := (used[len(used)/2] + 30) / 60 * 60
	if dearer := int64(now.OverageRate)*int64(now.Allowance) > int64(now.MonthlyFee)*60; dearer && now.MonthlyFee > 0 && l.row.BillOverage && typical > now.Allowance {
		more := terms
		more.Allowance = typical
		more.MonthlyFee = billing.Pence((int64(now.MonthlyFee)*int64(typical)/int64(now.Allowance) + 50) / 100 * 100)
		out = append(out, Suggestion{formatMinutes(typical) + " a month", more})
	}
	return out
}
