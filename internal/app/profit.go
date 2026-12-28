package app

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/morganzwest/hoursettle/internal/billing"
	"github.com/morganzwest/hoursettle/internal/store"
)

// What people cost is pay information. Nothing outside this file reads it, and
// only admins can reach what is here.

// Cost is what an hour of somebody's time costs, from a date onwards.
type Cost struct {
	From  *billing.Date `json:"from"` // null for the first, which covers all their time
	Pence billing.Pence `json:"hourPence"`
}

// PersonCost is what one person costs.
type PersonCost struct {
	UserID int64  `json:"userId"`
	Name   string `json:"name"`
	Active bool   `json:"active"`
	Costs  []Cost `json:"costs"` // oldest first
}

// costs holds what everybody costs, oldest first.
type costs map[int64][]store.PersonCost

// on returns what an hour cost on a date. The first figure covers everything
// before it as well.
func (c costs) on(user int64, d billing.Date) (billing.Pence, bool) {
	list := c[user]
	if len(list) == 0 {
		return 0, false
	}
	hour := list[0].HourPence
	for _, x := range list {
		if !billing.DateOf(x.FromDate).After(d) {
			hour = x.HourPence
		}
	}
	return billing.Pence(hour), true
}

func (a *App) costs(ctx context.Context, q *store.Queries) (costs, error) {
	rows, err := q.ListCosts(ctx)
	out := costs{}
	for _, r := range rows {
		out[r.UserID] = append(out[r.UserID], r)
	}
	return out, err
}

// Costs lists everyone, with what an hour of their time costs.
func (a *App) Costs(ctx context.Context) ([]PersonCost, error) {
	people, err := a.q.ListPeopleWithTime(ctx)
	if err != nil {
		return nil, err
	}
	all, err := a.costs(ctx, a.q)
	out := []PersonCost{}
	for _, p := range people {
		c := PersonCost{UserID: p.ID, Name: p.Name, Active: p.Active, Costs: []Cost{}}
		for i, x := range all[p.ID] {
			cost := Cost{Pence: billing.Pence(x.HourPence)}
			if i > 0 {
				cost.From = new(billing.DateOf(x.FromDate))
			}
			c.Costs = append(c.Costs, cost)
		}
		out = append(out, c)
	}
	return out, err
}

const mostCost = 10_000_00 // an hour, to catch a slip

// firstCost is stored as the date of a first figure, so that any later one
// comes after it.
var firstCost = time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC)

// SetCost changes what a person costs. Without a date it is their first
// figure. The activity log says who it was for, but not how much.
func (a *App) SetCost(ctx context.Context, user int64, c Cost) error {
	if c.Pence < 0 || c.Pence > mostCost {
		return invalid("Enter a cost from £0 to %s an hour.", formatPence(mostCost))
	}
	return a.tx(ctx, func(q *store.Queries) error {
		u, err := q.GetUser(ctx, user)
		if err != nil {
			return missing(err, "person")
		}
		all, err := a.costs(ctx, q)
		if err != nil {
			return err
		}
		list := all[user]
		from := firstCost
		switch {
		case c.From != nil && len(list) == 0:
			return invalid("Set what they cost from the start first.")
		case c.From != nil && !c.From.Time().After(list[0].FromDate):
			return invalid("Choose a later date.")
		case c.From != nil:
			from = c.From.Time()
		case len(list) > 0:
			from = list[0].FromDate
		}
		if err := q.PutCost(ctx, store.PutCostParams{UserID: user, FromDate: from, HourPence: int64(c.Pence)}); err != nil {
			return err
		}
		return a.record(ctx, q, AreaPeople, "Changed what %s's time costs", u.Name)
	})
}

// DeleteCost removes a figure, so that the one before it carries on. A nil
// date is the first, which can go only when it is the last one left.
func (a *App) DeleteCost(ctx context.Context, user int64, from *billing.Date) error {
	return a.tx(ctx, func(q *store.Queries) error {
		u, err := q.GetUser(ctx, user)
		if err != nil {
			return missing(err, "person")
		}
		all, err := a.costs(ctx, q)
		if err != nil {
			return err
		}
		list := all[user]
		p := store.DeleteCostParams{UserID: user}
		switch {
		case len(list) == 0:
			return missingCost
		case from != nil && from.Time().After(list[0].FromDate):
			p.FromDate = from.Time()
		case from != nil:
			return missingCost
		case len(list) > 1:
			return conflict("Remove the later figures first.")
		default:
			p.FromDate = list[0].FromDate
		}
		if n, err := q.DeleteCost(ctx, p); err != nil {
			return err
		} else if n == 0 {
			return missingCost
		}
		return a.record(ctx, q, AreaPeople, "Changed what %s's time costs", u.Name)
	})
}

var missingCost = &Error{NotFound, "That figure does not exist."}

// Profit is what each client brought in and cost, over whole months.
type Profit struct {
	From    billing.Month `json:"from"`
	To      billing.Month `json:"to"`
	Clients []ProfitRow   `json:"clients"` // most profitable first, incomplete ones last
	Total   ProfitRow     `json:"total"`
	NoCost  []MissingCost `json:"noCost"`   // people with time but no cost
	AnyCost bool          `json:"anyCosts"` // somebody has one
	Today   billing.Month `json:"thisMonth"`
}

// ProfitRow is one client, internal work or the total.
type ProfitRow struct {
	ClientID *int64          `json:"clientId"` // null for internal work
	Name     string          `json:"name"`
	Minutes  billing.Minutes `json:"minutes"`
	Invoiced billing.Pence   `json:"invoicedPence"`
	Cost     billing.Pence   `json:"costPence"`
	Profit   billing.Pence   `json:"profitPence"`
	Uncosted billing.Minutes `json:"uncostedMinutes"` // time that costs nothing here because nobody has said
	Months   int             `json:"openMonths"`      // not invoiced yet
	Fixed    billing.Pence   `json:"fixedPence"`      // fixed prices worked on but not invoiced yet
	// Fixed prices whose work and invoice are not in the same months: worked on
	// here and invoiced in others, or invoiced here with work in others as well.
	Elsewhere billing.Pence `json:"fixedElsewherePence"`
	Overlap   billing.Pence `json:"fixedOverlapPence"`
	// Prepaid hours whose top-up is still a draft, and agreements where some were
	// invoiced in other months than they were used in: used here and invoiced in
	// others, or invoiced here for others as well.
	Prepaid        billing.Pence `json:"prepaidPence"`
	PrepaidBefore  int           `json:"prepaidElsewhere"`
	PrepaidOverlap int           `json:"prepaidOverlap"`
	// Agreements that charge for hours over only once a longer period ends:
	// after these months, or here for hours from before them as well.
	Unsettled int `json:"unsettled"`
	Earlier   int `json:"earlier"`
	// Moved is the months that were invoiced before Hoursettle was used.
	Moved int `json:"movedMonths"`
}

// MissingCost is time by a person with no cost.
type MissingCost struct {
	UserID  int64           `json:"userId"`
	Name    string          `json:"name"`
	Minutes billing.Minutes `json:"minutes"`
}

// Profit works out what each client brought in, less what the time cost.
func (a *App) Profit(ctx context.Context, from, to billing.Month) (Profit, error) {
	out := Profit{From: from, To: to, Clients: []ProfitRow{}, NoCost: []MissingCost{}, Today: a.today().In()}
	if to.Before(from) {
		return out, invalid("The first month must come before the last.")
	} else if to.Sub(from) >= 60 {
		return out, invalid("Choose five years or less.")
	}
	all, err := a.costs(ctx, a.q)
	if err != nil {
		return out, err
	}
	out.AnyCost = len(all) > 0
	people, err := a.q.ListPeopleWithTime(ctx)
	if err != nil {
		return out, err
	}
	clients, err := a.q.ListClients(ctx, nil)
	if err != nil {
		return out, err
	}
	time, err := a.q.TimeForProfit(ctx, store.TimeForProfitParams{FromMonth: from.First().Time(), ToMonth: to.First().Time()})
	if err != nil {
		return out, err
	}
	rows := map[int64]*ProfitRow{} // 0 is internal work
	row := func(id int64) *ProfitRow {
		if rows[id] == nil {
			rows[id] = &ProfitRow{}
			if id != 0 {
				rows[id].ClientID = &id
			}
		}
		return rows[id]
	}
	// Time at one cost is added up before it is priced, so that short entries
	// do not each round to a penny.
	type price struct {
		client int64
		hour   billing.Pence
	}
	priced, missing, worked := map[price]billing.Minutes{}, map[int64]billing.Minutes{}, map[int64]bool{}
	for _, t := range time {
		var client int64
		if t.ClientID != nil {
			client = *t.ClientID
		}
		if t.AgreementID != nil {
			worked[*t.AgreementID] = true
		}
		minutes := billing.Minutes(t.Minutes)
		r := row(client)
		r.Minutes += minutes
		if hour, ok := all.on(t.UserID, billing.DateOf(t.WorkedOn)); ok {
			priced[price{client, hour}] += minutes
		} else {
			r.Uncosted += minutes
			missing[t.UserID] += minutes
		}
	}
	for p, minutes := range priced {
		row(p.client).Cost += billing.Charge(minutes, p.hour)
	}
	parts, err := a.q.ListCharged(ctx)
	if err != nil {
		return out, err
	}
	for i, p := range parts {
		if p.Status == Draft || i > 0 && parts[i-1].ID == p.ID {
			continue
		}
		// Lines and discounts for the whole invoice are shared among its parts,
		// in proportion to what each charged.
		n := 1
		for i+n < len(parts) && parts[i+n].ID == p.ID {
			n++
		}
		charged := []billing.Pence{}
		for _, x := range parts[i : i+n] {
			charged = append(charged, billing.Pence(x.Charged))
		}
		for j, share := range billing.Share(billing.Pence(p.Besides), charged) {
			month := billing.DateOf(*p.IssuedOn).In()
			if m := parts[i+j].Month; m != nil {
				month = monthOf(*m)
			}
			if !month.Before(from) && !month.After(to) {
				row(p.ClientID).Invoiced += charged[j] + share
			}
		}
	}
	if err := a.notInvoiced(ctx, out, worked, parts, row); err != nil {
		return out, err
	}

	for _, p := range people {
		if missing[p.ID] > 0 {
			out.NoCost = append(out.NoCost, MissingCost{p.ID, p.Name, missing[p.ID]})
		}
	}
	for _, c := range clients {
		if r := rows[c.ID]; r != nil {
			r.Name = c.Name
		}
	}
	for _, r := range rows {
		r.Profit = r.Invoiced - r.Cost
		out.Total.Minutes += r.Minutes
		out.Total.Invoiced += r.Invoiced
		out.Total.Cost += r.Cost
		out.Total.Profit += r.Profit
		out.Total.Uncosted += r.Uncosted
		out.Total.Months += r.Months
		out.Total.Fixed += r.Fixed
		out.Total.Elsewhere += r.Elsewhere
		out.Total.Overlap += r.Overlap
		out.Total.Prepaid += r.Prepaid
		out.Total.PrepaidBefore += r.PrepaidBefore
		out.Total.PrepaidOverlap += r.PrepaidOverlap
		out.Total.Unsettled += r.Unsettled
		out.Total.Earlier += r.Earlier
		out.Total.Moved += r.Moved
		out.Clients = append(out.Clients, *r)
	}
	slices.SortFunc(out.Clients, func(a, b ProfitRow) int {
		last := func(r ProfitRow) int { // internal work, then those with something missing
			switch {
			case r.ClientID == nil:
				return 2
			case r.Uncosted > 0:
				return 1
			}
			return 0
		}
		return cmp.Or(cmp.Compare(last(a), last(b)), cmp.Compare(b.Profit, a.Profit), strings.Compare(a.Name, b.Name))
	})
	return out, nil
}

// notInvoiced notes what is still to come: months without an issued invoice,
// fixed prices for work that has begun, and those that are in other months than
// the work.
func (a *App) notInvoiced(ctx context.Context, p Profit, worked map[int64]bool, parts []store.ListChargedRow, row func(int64) *ProfitRow) error {
	ledgers, err := a.ledgers(ctx, nil)
	if err != nil {
		return err
	}
	type key struct {
		agreement int64
		month     billing.Month
	}
	loose, issued := map[key]bool{}, map[int64]billing.Month{} // closed but not invoiced, and fixed prices that are
	bought := map[int64][]billing.Month{}                      // when top-ups were invoiced
	for _, x := range parts {
		switch {
		case x.TopUp && x.Status != Draft:
			bought[x.AgreementID] = append(bought[x.AgreementID], billing.DateOf(*x.IssuedOn).In())
		case x.TopUp:
		case x.Month == nil && x.Status != Draft:
			issued[x.AgreementID] = billing.DateOf(*x.IssuedOn).In()
		case x.Month != nil && x.Status == Draft && !x.Waiting:
			loose[key{x.AgreementID, monthOf(*x.Month)}] = true
		}
	}
	released, err := a.q.ListReleased(ctx, store.ListReleasedParams{FromMonth: p.From.First().Time(), ToMonth: p.To.First().Time()})
	if err != nil {
		return err
	}
	for _, x := range released {
		loose[key{x.AgreementID, monthOf(x.Month)}] = true
	}
	outside, err := a.q.ListWorkedOutside(ctx, store.ListWorkedOutsideParams{FromMonth: p.From.First().Time(), ToMonth: p.To.First().Time()})
	if err != nil {
		return err
	}
	averaged := []int64{}
	for _, l := range ledgers {
		if l.row.Kind != Fixed && l.row.WindowMonths > 1 && l.row.BillOverage {
			averaged = append(averaged, l.row.ID)
		}
	}
	settlements, err := a.q.ListSettlementsOf(ctx, averaged)
	if err != nil {
		return err
	}
	settled := map[key]billing.Pence{} // for hours over, less what was waived
	for _, s := range settlements {
		settled[key{s.AgreementID, monthOf(s.Month)}] = billing.Pence(s.AmountPence)
	}
	for _, l := range ledgers {
		if l.row.Kind == Fixed {
			month, sent := issued[l.row.ID]
			here, price := sent && !month.Before(p.From) && !month.After(p.To), billing.Pence(*l.row.FixedFeePence)
			switch {
			case worked[l.row.ID] && !sent:
				row(l.row.ClientID).Fixed += price
			case worked[l.row.ID] && !here:
				row(l.row.ClientID).Elsewhere += price
			case here && slices.Contains(outside, l.row.ID):
				row(l.row.ClientID).Overlap += price
			}
			continue
		}
		if l.row.Kind == Prepaid {
			// It has no months to invoice.
			in := func(m billing.Month) bool { return !m.Before(p.From) && !m.After(p.To) }
			here := slices.ContainsFunc(bought[l.row.ID], in)
			for _, b := range l.blocks {
				if b.invoice != nil && b.invoice.Status == Draft && (in(b.From.In()) || worked[l.row.ID] && b.From.In().Before(p.From)) {
					row(l.row.ClientID).Prepaid += b.price
				}
			}
			switch {
			case worked[l.row.ID] && !here && len(bought[l.row.ID]) > 0:
				row(l.row.ClientID).PrepaidBefore++
			case here && (slices.Contains(outside, l.row.ID) || l.prepaid(a.today()).Left > 0):
				row(l.row.ClientID).PrepaidOverlap++
			}
			continue
		}
		for m := p.From; !m.After(p.To) && !m.After(p.Today); m = m.Add(1) {
			if l.agreement().Covers(m) && l.agreement().Elsewhere(m) {
				if l.used[m] > 0 {
					row(l.row.ClientID).Moved++
				}
			} else if l.agreement().Covers(m) && !l.closed(m) || loose[key{l.row.ID, m}] {
				row(l.row.ClientID).Months++
			}
		}
		if !slices.Contains(averaged, l.row.ID) {
			continue
		}
		over := func(w billing.Window) bool {
			if l.closed(w.Last) {
				return settled[key{l.row.ID, w.Last}] > 0
			}
			return w.Balance > 0 && !l.agreement().Elsewhere(w.Last)
		}
		if w, ok, err := l.windowNow(p.To, p.Today); err != nil {
			return err
		} else if ok && w.Last.After(p.To) && over(w) {
			row(l.row.ClientID).Unsettled++
		}
		if w, ok, err := l.windowNow(p.From, p.Today); err != nil {
			return err
		} else if ok && w.First.Before(p.From) && !w.Last.After(p.To) && l.closed(w.Last) && over(w) {
			row(l.row.ClientID).Earlier++
		}
	}
	return nil
}

// windowNow works out the window that a month is in, as it stands today.
func (l *ledger) windowNow(m, today billing.Month) (billing.Window, bool, error) {
	if m.After(today) || !l.agreement().Covers(m) {
		return billing.Window{}, false, nil
	}
	windows, err := l.settle(m)
	if err != nil {
		return billing.Window{}, false, err
	}
	if last := windows[len(windows)-1].Last; last.After(today) {
		windows, err = l.settle(today)
	} else {
		windows, err = l.settle(last)
	}
	if err != nil {
		return billing.Window{}, false, err
	}
	return windows[len(windows)-1], true, nil
}
