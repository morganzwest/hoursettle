package app

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"github.com/morganzwest/hoursettle/internal/billing"
	"github.com/morganzwest/hoursettle/internal/store"
)

// Ways to group time in a report.
const (
	ByClient    = "client"
	ByProject   = "project"
	ByPerson    = "person"
	ByAgreement = "agreement"
	ByMonth     = "month"
	ByWeek      = "week"
	ByDay       = "day"
)

// Layout is how a time report is arranged.
type Layout struct {
	Group  string // the rows
	Then   string // rows within each row, or empty
	Across string // a column for each ByMonth or ByWeek, or empty
}

func (l Layout) check() error {
	groups := []string{ByClient, ByProject, ByPerson, ByAgreement, ByMonth, ByWeek, ByDay}
	switch {
	case !slices.Contains(groups, l.Group), l.Then != "" && !slices.Contains(groups, l.Then):
		return invalid("Group by client, project, person, agreement, month, week or day.")
	case l.Group == l.Then:
		return invalid("Choose two different things to group by.")
	case l.Across != "" && l.Across != ByMonth && l.Across != ByWeek:
		return invalid("Put months or weeks across the top.")
	}
	return nil
}

// TimeReport adds up the time that matches a filter.
type TimeReport struct {
	Count    int             `json:"count"`
	Total    billing.Minutes `json:"totalMinutes"`
	Billable billing.Minutes `json:"billableMinutes"`

	// Before is the same length of time just before, to compare with.
	Before Before `json:"before"`
	// Trend is the hours through the period, with no gaps.
	Trend Trend `json:"trend"`

	Columns []string    `json:"columns"` // the months or weeks across the top
	Rows    []ReportRow `json:"rows"`

	// Entries are the latest ones. A download has them all.
	Entries []TimeEntry `json:"entries"`
}

// Before is an earlier period's totals.
type Before struct {
	From     billing.Date    `json:"from"`
	To       billing.Date    `json:"to"`
	Total    billing.Minutes `json:"totalMinutes"`
	Billable billing.Minutes `json:"billableMinutes"`
}

// Trend is a run of days, weeks or months.
type Trend struct {
	Unit   string       `json:"unit"`
	Points []TrendPoint `json:"points"`
}

// TrendPoint is one of them, known by its first day or its month.
type TrendPoint struct {
	Key      string          `json:"key"`
	Total    billing.Minutes `json:"totalMinutes"`
	Billable billing.Minutes `json:"billableMinutes"`
}

// ReportRow is the time for one client, project, person and so on.
type ReportRow struct {
	Key      string            `json:"key"`
	Name     string            `json:"name"`   // empty for internal work, or for a date
	Detail   string            `json:"detail"` // the client, for a project or agreement
	Count    int               `json:"count"`
	Total    billing.Minutes   `json:"totalMinutes"`
	Billable billing.Minutes   `json:"billableMinutes"`
	Cells    []billing.Minutes `json:"cells,omitempty"` // one for each column
	Rows     []ReportRow       `json:"rows,omitempty"`
}

const (
	reportEntries = 200
	reportColumns = 60
)

// ReportTime works out a time report.
func (a *App) ReportTime(ctx context.Context, u User, f TimeFilter, l Layout) (TimeReport, error) {
	if err := l.check(); err != nil {
		return TimeReport{}, err
	}
	entries, err := a.Time(ctx, u, f)
	if err != nil {
		return TimeReport{}, err
	}
	out := TimeReport{Count: len(entries), Entries: entries[:min(len(entries), reportEntries)], Trend: trend(f, entries)}
	for _, e := range entries {
		out.Total += e.Minutes
		if e.Billable {
			out.Billable += e.Minutes
		}
	}
	if out.Columns, out.Rows, err = Pivot(entries, l); err != nil {
		return out, err
	}
	out.Before.From, out.Before.To = periodBefore(f.From, f.To)
	totals, err := a.q.TimeTotals(ctx, store.TimeTotalsParams{
		FromDate: out.Before.From.Time(), ToDate: out.Before.To.Time(), UserID: f.UserID, ProjectID: f.ProjectID,
		ClientID: f.ClientID, AgreementID: f.AgreementID, TeamID: f.TeamID, Billable: f.Billable,
	})
	out.Before.Total, out.Before.Billable = billing.Minutes(totals.Total), billing.Minutes(totals.Billable)
	return out, err
}

// periodBefore returns the same number of months just before, for whole
// months, and otherwise the same number of days.
func periodBefore(from, to billing.Date) (billing.Date, billing.Date) {
	if from == from.In().First() && to == to.In().Last() {
		months := to.In().Sub(from.In()) + 1
		return from.In().Add(-months).First(), from.AddDays(-1)
	}
	days := int(to.Time().Sub(from.Time()).Hours()/24) + 1
	return from.AddDays(-days), from.AddDays(-1)
}

// monday returns the first day of the week that d is in.
func monday(d billing.Date) billing.Date { return d.AddDays(-(int(d.Time().Weekday()) + 6) % 7) }

// bucket names the day, week or month that d is in.
func bucket(unit string, d billing.Date) string {
	switch unit {
	case ByMonth:
		return d.In().String()
	case ByWeek:
		return monday(d).String()
	default:
		return d.String()
	}
}

// buckets names every day, week or month from one date to another.
func buckets(unit string, from, to billing.Date) []string {
	out := []string{}
	for d := from; !d.After(to); d = d.AddDays(1) {
		if key := bucket(unit, d); len(out) == 0 || out[len(out)-1] != key {
			out = append(out, key)
		}
	}
	return out
}

func trend(f TimeFilter, entries []TimeEntry) Trend {
	out := Trend{Unit: ByDay, Points: []TrendPoint{}}
	if len(entries) == 0 {
		return out
	}
	// Up to the end of the period, or the latest entry if that is sooner.
	from, to := f.From, entries[0].WorkedOn
	switch days := to.Time().Sub(from.Time()).Hours() / 24; {
	case days > 7*26:
		out.Unit = ByMonth
	case days > 31:
		out.Unit = ByWeek
	}
	place := map[string]int{}
	for i, key := range buckets(out.Unit, from, to) {
		place[key] = i
		out.Points = append(out.Points, TrendPoint{Key: key})
	}
	for _, e := range entries {
		p := &out.Points[place[bucket(out.Unit, e.WorkedOn)]]
		p.Total += e.Minutes
		if e.Billable {
			p.Billable += e.Minutes
		}
	}
	return out
}

// tally adds up entries under a key.
type tally struct {
	row   ReportRow
	cells map[string]billing.Minutes
	rows  map[string]*tally
}

// Pivot groups entries into rows, and returns the columns as well.
func Pivot(entries []TimeEntry, l Layout) ([]string, []ReportRow, error) {
	columns := []string{}
	if l.Across != "" && len(entries) > 0 {
		from, to := entries[0].WorkedOn, entries[0].WorkedOn
		for _, e := range entries {
			if e.WorkedOn.Before(from) {
				from = e.WorkedOn
			}
			if e.WorkedOn.After(to) {
				to = e.WorkedOn
			}
		}
		if columns = buckets(l.Across, from, to); len(columns) > reportColumns {
			return nil, nil, invalid("That is more than %d columns. Choose a shorter range, or months across the top.", reportColumns)
		}
	}
	top := tally{}
	for _, e := range entries {
		row := top.add(e, l.Group, l.Across)
		if l.Then != "" {
			row.add(e, l.Then, l.Across)
		}
	}
	return columns, top.sorted(l.Group, l.Then, columns), nil
}

func (t *tally) add(e TimeEntry, group, across string) *tally {
	key, name, detail := describeEntry(e, group)
	row := t.rows[key]
	if row == nil {
		if t.rows == nil {
			t.rows = map[string]*tally{}
		}
		row = &tally{row: ReportRow{Key: key, Name: name, Detail: detail}, cells: map[string]billing.Minutes{}}
		t.rows[key] = row
	}
	row.row.Count++
	row.row.Total += e.Minutes
	if e.Billable {
		row.row.Billable += e.Minutes
	}
	if across != "" {
		row.cells[bucket(across, e.WorkedOn)] += e.Minutes
	}
	return row
}

// describeEntry says which row an entry belongs to.
func describeEntry(e TimeEntry, group string) (key, name, detail string) {
	switch group {
	case ByClient:
		if e.ClientID == nil {
			return "", "", ""
		}
		return formatID(*e.ClientID), e.ClientName, ""
	case ByProject:
		return formatID(e.ProjectID), e.ProjectName, e.ClientName
	case ByPerson:
		return formatID(e.UserID), e.UserName, ""
	case ByAgreement:
		if !e.Billable {
			return "", "", ""
		}
		return e.ClientName + "\x00" + e.Agreement, e.Agreement, e.ClientName
	default:
		return bucket(group, e.WorkedOn), "", ""
	}
}

// sorted puts dates in order, and anything else with the most time first.
func (t *tally) sorted(group, then string, columns []string) []ReportRow {
	out := []ReportRow{}
	for _, r := range t.rows {
		for _, c := range columns {
			r.row.Cells = append(r.row.Cells, r.cells[c])
		}
		if then != "" {
			r.row.Rows = r.sorted(then, "", columns)
		}
		out = append(out, r.row)
	}
	byDate := group == ByMonth || group == ByWeek || group == ByDay
	slices.SortFunc(out, func(a, b ReportRow) int {
		if byDate {
			return strings.Compare(a.Key, b.Key)
		}
		return cmp.Or(cmp.Compare(b.Total, a.Total), strings.Compare(a.Name, b.Name), strings.Compare(a.Detail, b.Detail))
	})
	return out
}

// AgreementReport is how each agreement did between two months.
type AgreementReport struct {
	From  billing.Month     `json:"from"`
	To    billing.Month     `json:"to"`
	Rows  []AgreementResult `json:"rows"`
	Fixed []FixedResult     `json:"fixed"`
	// Prepaid hours are paid for when they are bought, so they are apart from
	// the totals here.
	Prepaid []PrepaidResult `json:"prepaid"`
	Fees    billing.Pence   `json:"feesPence"`
	Extra   billing.Pence   `json:"extraPence"`
	Used    billing.Minutes `json:"usedMinutes"`
	Waived  billing.Minutes `json:"waivedMinutes"`
	// Elsewhere means that months invoiced somewhere else are left out.
	Elsewhere bool `json:"elsewhere"`
}

// AgreementResult is one agreement that runs by the month.
type AgreementResult struct {
	ID         int64            `json:"id"`
	ClientID   int64            `json:"clientId"`
	ClientName string           `json:"clientName"`
	Name       string           `json:"name"`
	Kind       string           `json:"kind"`
	Unlimited  bool             `json:"unlimited"` // no hours to run out of
	Allowed    billing.Minutes  `json:"allowedMinutes"`
	Used       billing.Minutes  `json:"usedMinutes"`
	Billed     billing.Minutes  `json:"billedMinutes"` // over, and charged
	Waived     billing.Minutes  `json:"waivedMinutes"`
	Fees       billing.Pence    `json:"feesPence"`
	Extra      billing.Pence    `json:"extraPence"`      // charges for hours over
	PerHour    *billing.Pence   `json:"perHourPence"`    // everything charged, for each hour worked
	Open       int              `json:"openMonths"`      // not closed yet, so not final
	Elsewhere  int              `json:"elsewhereMonths"` // invoiced somewhere else, so left out
	Months     []AgreementMonth `json:"months"`
}

// AgreementMonth is one month of an agreement.
type AgreementMonth struct {
	Month      billing.Month   `json:"month"`
	Closed     bool            `json:"closed"`
	Allowed    billing.Minutes `json:"allowedMinutes"`
	Used       billing.Minutes `json:"usedMinutes"`
	Balance    billing.Minutes `json:"balanceMinutes"` // over since the window began, less anything carried in
	Settles    bool            `json:"settles"`        // the window ends here
	Billed     billing.Minutes `json:"billedMinutes"`
	Waived     billing.Minutes `json:"waivedMinutes"`
	CarriedOut billing.Minutes `json:"carriedOutMinutes"`
	Fee        billing.Pence   `json:"feePence"`
	Extra      billing.Pence   `json:"extraPence"`
}

// FixedResult is a fixed-price project over its whole life.
type FixedResult struct {
	ID         int64            `json:"id"`
	ClientID   int64            `json:"clientId"`
	ClientName string           `json:"clientName"`
	Name       string           `json:"name"`
	Fee        billing.Pence    `json:"feePence"`
	Estimate   *billing.Minutes `json:"estimateMinutes"`
	Used       billing.Minutes  `json:"usedMinutes"`
	PerHour    *billing.Pence   `json:"perHourPence"`
}

// perHour shares an amount over some time, or is nil if there was none.
func perHour(p billing.Pence, m billing.Minutes) *billing.Pence {
	if m == 0 {
		return nil
	}
	v := billing.Pence((int64(p)*60 + int64(m)/2) / int64(m))
	return &v
}

// clientsIn returns the clients a filter leaves in, or nil for all of them.
func (a *App) clientsIn(ctx context.Context, f TimeFilter) ([]int64, error) {
	var ids []int64
	if f.TeamID != nil {
		var err error
		if ids, err = a.q.ClientsOfTeam(ctx, *f.TeamID); err != nil {
			return nil, err
		}
	}
	if f.ClientID != nil {
		if f.TeamID != nil && !slices.Contains(ids, *f.ClientID) {
			return []int64{}, nil
		}
		ids = []int64{*f.ClientID}
	}
	return ids, nil
}

// ReportAgreements works out how agreements did in the months a filter covers.
// Only its dates, client, team and agreement count here.
func (a *App) ReportAgreements(ctx context.Context, f TimeFilter) (AgreementReport, error) {
	out := AgreementReport{From: f.From.In(), To: f.To.In(), Rows: []AgreementResult{}, Fixed: []FixedResult{}, Prepaid: []PrepaidResult{}}
	if err := f.check(); err != nil {
		return out, err
	}
	if now := a.today().In(); out.To.After(now) {
		out.To = now // nothing has happened yet after this month
	}
	clients, err := a.clientsIn(ctx, f)
	if err != nil {
		return out, err
	}
	ledgers, err := a.ledgers(ctx, clients)
	if err != nil {
		return out, err
	}
	ids := []int64{}
	for _, l := range ledgers {
		ids = append(ids, l.row.ID)
	}
	rows, err := a.q.ListSettlementsOf(ctx, ids)
	if err != nil {
		return out, err
	}
	type place struct {
		agreement int64
		month     billing.Month
	}
	settlements := map[place]store.Settlement{}
	for _, s := range rows {
		settlements[place{s.AgreementID, monthOf(s.Month)}] = s
	}
	for _, l := range ledgers {
		if f.AgreementID != nil && l.row.ID != *f.AgreementID {
			continue
		}
		if l.row.Kind == Fixed {
			if r, ok := l.fixedResult(out.From, out.To); ok {
				out.Fixed = append(out.Fixed, r)
			}
			continue
		}
		if l.row.Kind == Prepaid {
			if r, ok := l.prepaidResult(out.From, out.To, a.today()); ok {
				out.Prepaid = append(out.Prepaid, r)
			}
			continue
		}
		windows, err := l.settle(out.To)
		if err != nil {
			return out, err
		}
		r := AgreementResult{
			ID: l.row.ID, ClientID: l.row.ClientID, ClientName: l.clientName, Name: l.row.Name, Kind: l.row.Kind,
			Unlimited: l.row.Kind == Retainer || l.row.Kind == PayAsYouGo, Months: []AgreementMonth{},
		}
		for _, w := range windows {
			for _, m := range w.Months {
				if m.Month.Before(out.From) {
					continue
				}
				if l.agreement().Elsewhere(m.Month) {
					out.Elsewhere = true // there is nothing to compare its hours with
					r.Elsewhere++
					continue
				}
				line := AgreementMonth{
					Month: m.Month, Closed: l.closed(m.Month), Allowed: m.Allowed, Used: m.Used, Balance: m.Balance, Fee: m.Fee,
				}
				if w.Settled && m.Month == w.Last {
					line.Settles, line.Billed, line.Extra, line.CarriedOut = true, w.Billed, w.Amount, w.CarriedOut
					if s, ok := settlements[place{l.row.ID, m.Month}]; ok && line.Closed {
						line.Waived = billing.Minutes(s.WaivedMinutes)
						line.Billed, line.Extra = w.Billed-line.Waived, billing.Pence(s.AmountPence)
					}
				}
				if !line.Closed {
					r.Open++
				}
				r.Allowed += line.Allowed
				r.Used += line.Used
				r.Billed += line.Billed
				r.Waived += line.Waived
				r.Fees += line.Fee
				r.Extra += line.Extra
				r.Months = append(r.Months, line)
			}
		}
		if len(r.Months) == 0 {
			continue
		}
		r.PerHour = perHour(r.Fees+r.Extra, r.Used)
		out.Fees += r.Fees
		out.Extra += r.Extra
		out.Used += r.Used
		out.Waived += r.Waived
		out.Rows = append(out.Rows, r)
	}
	return out, nil
}

// fixedResult reports false if nothing was done on it between two months.
func (l *ledger) fixedResult(from, to billing.Month) (FixedResult, bool) {
	r := FixedResult{
		ID: l.row.ID, ClientID: l.row.ClientID, ClientName: l.clientName, Name: l.row.Name,
		Fee: billing.Pence(*l.row.FixedFeePence), Estimate: (*billing.Minutes)(l.row.EstimateMinutes),
	}
	active := false
	for m, n := range l.used {
		r.Used += n
		active = active || (!m.Before(from) && !m.After(to))
	}
	r.PerHour = perHour(r.Fee, r.Used)
	return r, active
}

// PrepaidResult is what happened to prepaid hours between two months.
type PrepaidResult struct {
	ID         int64           `json:"id"`
	ClientID   int64           `json:"clientId"`
	ClientName string          `json:"clientName"`
	Name       string          `json:"name"`
	Added      billing.Minutes `json:"addedMinutes"`
	Used       billing.Minutes `json:"usedMinutes"`
	Expired    billing.Minutes `json:"expiredMinutes"`
	Left       billing.Minutes `json:"leftMinutes"` // at the end, and negative if over
	Price      billing.Pence   `json:"pricePence"`  // of the hours added
}

// prepaidResult reports false if there was nothing to use between two months,
// and nothing was.
func (l *ledger) prepaidResult(from, to billing.Month, today billing.Date) (PrepaidResult, bool) {
	r := PrepaidResult{ID: l.row.ID, ClientID: l.row.ClientID, ClientName: l.clientName, Name: l.row.Name}
	then, last := *l, to.Last()
	if last.Before(today) {
		// What was worked later is not counted against what was left by then.
		// Hours to use by the last day have expired the day after.
		today = last.AddDays(1)
		then.days = slices.DeleteFunc(slices.Clone(l.days), func(d billing.Day) bool { return d.Worked.After(last) })
	}
	var before billing.Minutes
	for _, m := range then.prepaid(today).Months {
		if m.Month.After(to) {
			break
		}
		if r.Left = m.Left; m.Month.Before(from) {
			before = m.Left
			continue
		}
		r.Added += m.Added
		r.Used += m.Used
		r.Expired += m.Expired
	}
	for _, b := range l.blocks {
		if b.counts() && !b.From.Before(from.First()) && !b.From.After(last) && !b.From.After(today) {
			r.Price += b.price
		}
	}
	return r, before != 0 || r.Added+r.Used+r.Expired > 0
}

// InvoiceReport adds up the invoices issued between two dates, and everything
// still unpaid today. Amounts are before tax unless they say otherwise.
type InvoiceReport struct {
	Count    int              `json:"count"`
	Subtotal billing.Pence    `json:"subtotalPence"`
	Tax      billing.Pence    `json:"taxPence"`
	Total    billing.Pence    `json:"totalPence"`
	Paid     billing.Pence    `json:"paidPence"` // with tax
	DaysPaid *int             `json:"daysToPay"` // on average, for those that are paid
	Months   []InvoicedMonth  `json:"months"`
	Clients  []InvoicedClient `json:"clients"`
	Owed     []OwedClient     `json:"owed"`
	OwedAll  OwedClient       `json:"owedTotal"`
	Invoices []InvoiceSummary `json:"-"`
}

// InvoicedMonth is what was invoiced in a month.
type InvoicedMonth struct {
	Month    billing.Month `json:"month"`
	Subtotal billing.Pence `json:"subtotalPence"`
}

// InvoicedClient is what one client was invoiced.
type InvoicedClient struct {
	ClientID int64         `json:"clientId"`
	Name     string        `json:"name"`
	Count    int           `json:"count"`
	Subtotal billing.Pence `json:"subtotalPence"`
	Tax      billing.Pence `json:"taxPence"`
	Total    billing.Pence `json:"totalPence"`
	Paid     billing.Pence `json:"paidPence"`
}

// OwedClient is what one client still has to pay, with tax, by how late it is.
type OwedClient struct {
	ClientID int64           `json:"clientId"`
	Name     string          `json:"name"`
	Total    billing.Pence   `json:"totalPence"`
	Late     []billing.Pence `json:"latePence"` // see LateBy
}

// LateBy names the columns of OwedClient.Late.
var LateBy = []string{"Not due yet", "1 to 30 days", "31 to 60 days", "61 to 90 days", "Over 90 days"}

func lateness(days int) int {
	switch {
	case days <= 0:
		return 0
	case days <= 90:
		return 1 + (days-1)/30
	default:
		return 4
	}
}

// ReportInvoices adds up invoices. Only the filter's dates, client and team
// count here.
func (a *App) ReportInvoices(ctx context.Context, f TimeFilter) (InvoiceReport, error) {
	out := InvoiceReport{
		Months: []InvoicedMonth{}, Clients: []InvoicedClient{}, Owed: []OwedClient{}, Invoices: []InvoiceSummary{},
		OwedAll: OwedClient{Late: make([]billing.Pence, len(LateBy))},
	}
	if err := f.check(); err != nil {
		return out, err
	}
	clients, err := a.clientsIn(ctx, f)
	if err != nil {
		return out, err
	}
	all, err := a.Invoices(ctx)
	if err != nil {
		return out, err
	}
	months, byClient, owed := map[billing.Month]billing.Pence{}, map[int64]*InvoicedClient{}, map[int64]*OwedClient{}
	days, paid := 0, 0
	for _, i := range all { // newest first, so names are the latest ones
		if (i.Status != Issued && i.Status != Paid) || (clients != nil && !slices.Contains(clients, i.ClientID)) {
			continue
		}
		if i.Status == Issued {
			o := owed[i.ClientID]
			if o == nil {
				o = &OwedClient{ClientID: i.ClientID, Name: i.ClientName, Late: make([]billing.Pence, len(LateBy))}
				owed[i.ClientID] = o
			}
			late := 0
			if !i.Arriving { // nobody is late once they have paid
				late = lateness(int(a.today().Time().Sub(i.DueOn.Time()).Hours() / 24))
			}
			o.Total += i.Total
			o.Late[late] += i.Total
			out.OwedAll.Total += i.Total
			out.OwedAll.Late[late] += i.Total
		}
		if i.IssuedOn.Before(f.From) || i.IssuedOn.After(f.To) {
			continue
		}
		c := byClient[i.ClientID]
		if c == nil {
			c = &InvoicedClient{ClientID: i.ClientID, Name: i.ClientName}
			byClient[i.ClientID] = c
		}
		c.Count++
		c.Subtotal += i.Subtotal
		c.Tax += i.Tax
		c.Total += i.Total
		out.Count++
		out.Subtotal += i.Subtotal
		out.Tax += i.Tax
		out.Total += i.Total
		months[i.IssuedOn.In()] += i.Subtotal
		if i.Status == Paid {
			c.Paid += i.Total
			out.Paid += i.Total
			if i.PaidOn != nil {
				// A deposit can come before the invoice, which is as quick as it gets.
				days += max(0, int(i.PaidOn.Time().Sub(i.IssuedOn.Time()).Hours()/24))
				paid++
			}
		}
		out.Invoices = append(out.Invoices, i)
	}
	if paid > 0 {
		mean := (days + paid/2) / paid
		out.DaysPaid = &mean
	}
	if out.Count > 0 {
		// Every month between the first and last, so a quiet one is not hidden.
		last, first := out.Invoices[0].IssuedOn.In(), out.Invoices[len(out.Invoices)-1].IssuedOn.In()
		for m := range months {
			if m.Before(first) {
				first = m
			}
			if m.After(last) {
				last = m
			}
		}
		for m := first; !m.After(last); m = m.Add(1) {
			out.Months = append(out.Months, InvoicedMonth{m, months[m]})
		}
	}
	for _, c := range byClient {
		out.Clients = append(out.Clients, *c)
	}
	for _, o := range owed {
		out.Owed = append(out.Owed, *o)
	}
	slices.SortFunc(out.Clients, func(a, b InvoicedClient) int {
		return cmp.Or(cmp.Compare(b.Subtotal, a.Subtotal), strings.Compare(a.Name, b.Name))
	})
	slices.SortFunc(out.Owed, func(a, b OwedClient) int {
		return cmp.Or(cmp.Compare(b.Total, a.Total), strings.Compare(a.Name, b.Name))
	})
	slices.Reverse(out.Invoices)
	return out, nil
}

// InvoicesBetween lists the invoices issued between two dates, oldest first.
func (a *App) InvoicesBetween(ctx context.Context, from, to billing.Date) ([]InvoiceSummary, error) {
	all, err := a.Invoices(ctx)
	if err != nil {
		return nil, err
	}
	all = slices.DeleteFunc(all, func(i InvoiceSummary) bool {
		return i.IssuedOn == nil || i.IssuedOn.Before(from) || i.IssuedOn.After(to)
	})
	slices.Reverse(all)
	return all, nil
}

// SavedReport is a report someone has named, to open again.
type SavedReport struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Query  string `json:"query"` // the part of its address after the ?
	Shared bool   `json:"shared"`
	Mine   bool   `json:"mine"`
	Owner  string `json:"owner"`
}

// SavedReports lists a user's own reports and the shared ones.
func (a *App) SavedReports(ctx context.Context, u User) ([]SavedReport, error) {
	rows, err := a.q.ListSavedReports(ctx, u.ID)
	out := []SavedReport{}
	for _, r := range rows {
		out = append(out, SavedReport{r.ID, r.Name, r.Query, r.Shared, r.UserID == u.ID, r.Owner})
	}
	return out, err
}

// SaveReport keeps a report, replacing the user's own of the same name.
func (a *App) SaveReport(ctx context.Context, u User, r SavedReport) (int64, error) {
	if err := text(&r.Name, "a name for the report", 80); err != nil {
		return 0, err
	}
	if err := optional(&r.Query, "the report", 2000); err != nil {
		return 0, err
	}
	return a.q.SaveReport(ctx, store.SaveReportParams{UserID: u.ID, Name: r.Name, Query: r.Query, Shared: r.Shared})
}

// DeleteSavedReport removes a user's own report, or for an admin, anyone's.
func (a *App) DeleteSavedReport(ctx context.Context, u User, id int64) error {
	n, err := a.q.DeleteSavedReport(ctx, store.DeleteSavedReportParams{ID: id, UserID: u.ID, AnyOwner: u.Can(ScopeAdmin)})
	if err == nil && n == 0 {
		return &Error{NotFound, "That report does not exist."}
	}
	return err
}

// DescribeFilter names what a filter leaves in, such as "Client: Harbour".
func (a *App) DescribeFilter(ctx context.Context, f TimeFilter) ([]string, error) {
	out := []string{}
	add := func(what string, id *int64, name func(int64) (string, error)) error {
		if id == nil {
			return nil
		}
		text, err := name(*id)
		if err != nil {
			return missing(err, strings.ToLower(what))
		}
		out = append(out, what+": "+text)
		return nil
	}
	for _, err := range []error{
		add("Team", f.TeamID, func(id int64) (string, error) { t, err := a.q.GetTeam(ctx, id); return t.Name, err }),
		add("Client", f.ClientID, func(id int64) (string, error) { c, err := a.q.GetClient(ctx, id); return c.Name, err }),
		add("Agreement", f.AgreementID, func(id int64) (string, error) {
			l, err := a.q.GetAgreement(ctx, id)
			return l.ClientName + ", " + l.Agreement.Name, err
		}),
		add("Project", f.ProjectID, func(id int64) (string, error) { p, err := a.q.GetProject(ctx, id); return p.Name, err }),
		add("Person", f.UserID, func(id int64) (string, error) { u, err := a.q.GetUser(ctx, id); return u.Name, err }),
	} {
		if err != nil {
			return nil, err
		}
	}
	if f.Billable != nil && *f.Billable {
		out = append(out, "Billable time only")
	} else if f.Billable != nil {
		out = append(out, "Time that is not billable only")
	}
	return out, nil
}
