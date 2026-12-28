package app

import (
	"context"
	"slices"

	"github.com/morganzwest/hoursettle/internal/billing"
	"github.com/morganzwest/hoursettle/internal/store"
)

// Reasons a client may need attention.
const (
	FlagOver    = "over"    // more hours used than agreed
	FlagNear    = "near"    // most of the agreed hours used
	FlagHeading = "heading" // on the way to more hours than agreed
	FlagEnding  = "ending"  // an agreement ends soon, or hours expire
	FlagQuiet   = "quiet"   // nobody has worked for them lately
	FlagNothing = "nothing" // no agreement in force
)

const (
	nearShare  = 85 // percent of the hours
	endingDays = 60
	quietDays  = 30
	chartMonth = 6
)

// ClientTeam is a team looking after a client, and who on it does.
type ClientTeam struct {
	TeamID    int64  `json:"teamId"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	OwnerID   *int64 `json:"ownerId"`
	OwnerName string `json:"ownerName"`
}

// ClientCard is a client at a glance. Money is left out, not just zero, for
// anyone who may not see it.
type ClientCard struct {
	Client
	Teams      []ClientTeam `json:"teams"`
	Projects   int          `json:"projects"`
	Agreements int          `json:"agreements"` // in force today
	// Allowed and Used are those of the agreement that is closest to running
	// out, or furthest over: hours on one cannot make up for another.
	Allowed      billing.Minutes `json:"allowedMinutes"`
	Used         billing.Minutes `json:"usedMinutes"`
	Limits       int             `json:"limits"`                 // agreements with hours to run out of
	Limited      bool            `json:"limited"`                // there are any
	Extra        billing.Minutes `json:"extraMinutes,omitempty"` // agreed on top
	Flags        []string        `json:"flags"`
	LastWorkedOn *billing.Date   `json:"lastWorkedOn"`
	EndsOn       *billing.Date   `json:"endsOn"`
	MonthlyValue *billing.Pence  `json:"monthlyValuePence,omitempty"`
}

// MonthTotal is one month of work, and of invoices if they can be seen.
type MonthTotal struct {
	Month  billing.Month   `json:"month"`
	Used   billing.Minutes `json:"usedMinutes"`
	Billed *billing.Pence  `json:"billedPence,omitempty"`
}

// figures is what the dashboard and client pages are worked out from.
type figures struct {
	cards   []ClientCard
	ledgers map[int64][]*ledger // by client
	months  map[int64][]MonthTotal
}

func (l *ledger) inForce(today billing.Date) bool {
	return !today.Before(billing.DateOf(l.row.StartDate)) && (l.row.EndDate == nil || !today.After(billing.DateOf(*l.row.EndDate)))
}

// termsOn returns the figures in force on a date.
func (l *ledger) termsOn(d billing.Date) Terms {
	current := l.terms[0]
	for _, t := range l.terms {
		if !t.From.After(d) {
			current = t
		}
	}
	return current
}

// figures gathers everything about the given clients, all of which must be
// within r.
func (a *App) figures(ctx context.Context, r reach, clients []store.Client) (*figures, error) {
	today := a.today()
	f := &figures{ledgers: map[int64][]*ledger{}, months: map[int64][]MonthTotal{}}
	ids := []int64{}
	for _, c := range clients {
		ids = append(ids, c.ID)
	}
	ledgers, err := a.ledgers(ctx, ids)
	if err != nil {
		return nil, err
	}
	if err := a.withDays(ctx, a.q, ledgers); err != nil {
		return nil, err
	}
	for _, l := range ledgers {
		f.ledgers[l.row.ClientID] = append(f.ledgers[l.row.ClientID], l)
	}
	links, err := a.q.ListClientTeams(ctx)
	if err != nil {
		return nil, err
	}
	projects, err := a.q.ListProjects(ctx, store.ListProjectsParams{})
	if err != nil {
		return nil, err
	}
	first := today.In().Add(1 - chartMonth)
	hours, err := a.q.HoursByClientMonth(ctx, store.HoursByClientMonthParams{ClientIds: ids, Since: first.First().Time()})
	if err != nil {
		return nil, err
	}
	billed, err := a.q.BilledByClientMonth(ctx, store.BilledByClientMonthParams{ClientIds: ids, Since: first.First().Time()})
	if err != nil {
		return nil, err
	}
	last, err := a.q.LastWorkByClient(ctx, ids)
	if err != nil {
		return nil, err
	}

	for _, c := range clients {
		card := ClientCard{Client: toClient(c), Teams: []ClientTeam{}, Flags: []string{}}
		for _, l := range links {
			if l.ClientID == c.ID {
				card.Teams = append(card.Teams, ClientTeam{l.TeamID, l.TeamName, l.Kind, l.OwnerID, l.OwnerName})
			}
		}
		for _, p := range projects {
			if p.ClientID != nil && *p.ClientID == c.ID && p.Active {
				card.Projects++
			}
		}
		for _, w := range last {
			if w.ClientID == c.ID {
				d := billing.DateOf(w.WorkedOn)
				card.LastWorkedOn = &d
			}
		}
		for i := range chartMonth {
			m := MonthTotal{Month: first.Add(i)}
			for _, h := range hours {
				if h.ClientID == c.ID && monthOf(h.Month) == m.Month {
					m.Used += billing.Minutes(h.Minutes)
				}
			}
			if r.seesMoney(c.ID) {
				m.Billed = new(billing.Pence)
				for _, b := range billed {
					if b.ClientID == c.ID && monthOf(b.Month) == m.Month {
						*m.Billed += billing.Pence(b.Pence)
					}
				}
			}
			f.months[c.ID] = append(f.months[c.ID], m)
		}
		if r.seesMoney(c.ID) {
			card.MonthlyValue = new(billing.Pence)
		} else {
			card.InvoiceEmail, card.RemindersPaused, card.CombineInvoices = "", false, false
		}
		if err := a.assess(&card, f.ledgers[c.ID], today); err != nil {
			return nil, err
		}
		f.cards = append(f.cards, card)
	}
	return f, nil
}

// assess adds up a client's agreements and flags what needs attention.
func (a *App) assess(card *ClientCard, ledgers []*ledger, today billing.Date) error {
	if !card.Active {
		return nil
	}
	flag := func(f string) {
		if !slices.Contains(card.Flags, f) {
			card.Flags = append(card.Flags, f)
		}
	}
	for _, l := range ledgers {
		if !l.inForce(today) {
			continue
		}
		card.Agreements++
		if card.MonthlyValue != nil {
			*card.MonthlyValue += l.termsOn(today).MonthlyFee
		}
		if end := datePtr(l.row.EndDate); end != nil {
			if card.EndsOn == nil || end.Before(*card.EndsOn) {
				card.EndsOn = end
			}
			replaced := slices.ContainsFunc(ledgers, func(o *ledger) bool { return o.row.ReplacesID != nil && *o.row.ReplacesID == l.row.ID })
			if !replaced && !end.After(today.AddDays(endingDays)) {
				flag(FlagEnding)
			}
		}
		b, err := l.standing(today, false)
		if err != nil {
			return err
		}
		if b == nil {
			continue
		}
		if b.Expires != nil && !b.Expires.After(today.AddDays(endingDays)) {
			flag(FlagEnding)
		}
		if !card.Limited || tighter(b.Balance, Balance{Allowed: card.Allowed, Used: card.Used, Extra: card.Extra}) {
			card.Allowed, card.Used, card.Extra = b.Allowed, b.Used, b.Extra
		}
		card.Limited = true
		card.Limits++
		if limit := b.Allowed + b.Extra; b.Used > limit {
			flag(FlagOver)
		} else if b.Forecast != nil && b.Forecast.State == ForecastOver {
			flag(FlagHeading)
		} else if b.Used*100 >= limit*nearShare && b.Used+b.Expired > 0 {
			flag(FlagNear)
		}
	}
	if card.Agreements == 0 {
		flag(FlagNothing)
	} else if card.LastWorkedOn == nil || card.LastWorkedOn.Before(today.AddDays(-quietDays)) {
		flag(FlagQuiet)
	}
	return nil
}

// tighter reports whether more of one agreement's hours are used than of
// another's.
func tighter(a, b Balance) bool {
	x, y := a.Allowed+a.Extra, b.Allowed+b.Extra
	if x <= 0 || y <= 0 {
		return a.Used-x > b.Used-y
	}
	return a.Used*y > b.Used*x
}

// ClientList lists the clients a user can see, current ones first.
func (a *App) ClientList(ctx context.Context, u User) ([]ClientCard, error) {
	r, err := a.reach(ctx, u)
	if err != nil {
		return nil, err
	}
	clients, err := a.q.ListClients(ctx, r.ids())
	if err != nil {
		return nil, err
	}
	f, err := a.figures(ctx, r, clients)
	if err != nil {
		return nil, err
	}
	return append([]ClientCard{}, f.cards...), nil
}

// Dashboard is how a team's clients are doing, or every client's.
type Dashboard struct {
	Team    *Team        `json:"team"` // null for every client
	Clients []ClientCard `json:"clients"`
	Months  []MonthTotal `json:"months"`
	// Value is the monthly fees agreed, if every one of them can be seen.
	Value *billing.Pence `json:"monthlyValuePence,omitempty"`
	// ToClose is how many agreements have a finished month to close. It is
	// only counted across every client.
	ToClose int `json:"toClose"`
	// Alerts are about to go to these clients.
	Alerts []ClientAlert `json:"alerts"`
}

// Dashboard sums up a team's clients. A nil team means every client, which
// only someone who runs billing can ask for.
func (a *App) Dashboard(ctx context.Context, u User, team *int64) (Dashboard, error) {
	d := Dashboard{Clients: []ClientCard{}, Months: []MonthTotal{}, Alerts: []ClientAlert{}}
	r, err := a.reach(ctx, u)
	if err != nil {
		return d, err
	}
	if team != nil {
		teams, err := a.Teams(ctx, u)
		if err != nil {
			return d, err
		}
		i := slices.IndexFunc(teams, func(t Team) bool { return t.ID == *team })
		if i < 0 {
			return d, &Error{NotFound, "That team does not exist."}
		}
		d.Team = &teams[i]
	} else if !u.Can(ScopeBilling) {
		return d, &Error{Forbidden, "Choose one of your teams."}
	}

	clients, err := a.q.ListClients(ctx, r.ids())
	if err != nil {
		return d, err
	}
	f, err := a.figures(ctx, r, clients)
	if err != nil {
		return d, err
	}
	if team == nil {
		for _, list := range f.ledgers {
			for _, l := range list {
				if _, ready := l.closable(a.today()); ready {
					d.ToClose++
				}
			}
		}
	}
	money := true
	var value billing.Pence
	for i := range chartMonth {
		d.Months = append(d.Months, MonthTotal{Month: a.today().In().Add(1 - chartMonth + i), Billed: new(billing.Pence)})
	}
	for _, c := range f.cards {
		if !c.Active || (team != nil && !slices.ContainsFunc(c.Teams, func(t ClientTeam) bool { return t.TeamID == *team })) {
			continue
		}
		d.Clients = append(d.Clients, c)
		if c.MonthlyValue == nil {
			money = false
		} else {
			value += *c.MonthlyValue
		}
		for i, m := range f.months[c.ID] {
			d.Months[i].Used += m.Used
			if m.Billed != nil {
				*d.Months[i].Billed += *m.Billed
			}
		}
	}
	if !u.Can(ScopeBilling) && d.Team != nil && !d.Team.SeesMoney {
		money = false
	}
	if money {
		d.Value = &value
	} else {
		for i := range d.Months {
			d.Months[i].Billed = nil
		}
	}
	d.Alerts, _, err = a.clientAlerts(ctx, u, d.Clients, f.ledgers)
	return d, err
}

// ClientAgreement is an agreement as shown on its client's page.
type ClientAgreement struct {
	ID           int64           `json:"id"`
	Name         string          `json:"name"`
	Kind         string          `json:"kind"`
	Start        billing.Date    `json:"start"`
	End          *billing.Date   `json:"end"`
	InForce      bool            `json:"inForce"`
	WindowMonths int32           `json:"windowMonths"`
	Allowance    billing.Minutes `json:"allowanceMinutes"` // a month
	Balance      *Standing       `json:"balance"`          // null if there is nothing to run out of
	MonthlyFee   *billing.Pence  `json:"monthlyFeePence,omitempty"`
	OverageRate  *billing.Pence  `json:"overageRatePence,omitempty"`
	FixedFee     *billing.Pence  `json:"fixedFeePence,omitempty"`
}

// Work is time someone logged for a client.
type Work struct {
	ID          int64           `json:"id"`
	WorkedOn    billing.Date    `json:"workedOn"`
	UserName    string          `json:"userName"`
	ProjectName string          `json:"projectName"`
	Minutes     billing.Minutes `json:"minutes"`
	Description string          `json:"description"`
}

// ClientDetail is everything about one client that a user may see.
type ClientDetail struct {
	ClientCard
	AgreementList []ClientAgreement `json:"agreementList"`
	ProjectList   []Project         `json:"projectList"`
	Months        []MonthTotal      `json:"months"`
	Work          []Work            `json:"work"`
	Invoices      []InvoiceSummary  `json:"invoices,omitempty"`
	// Alerts are those about to go to the client, and AlertState says whether
	// they are sent any.
	Alerts     []ClientAlert `json:"alerts"`
	AlertState string        `json:"alertState"`
}

// Client returns one client in full.
func (a *App) Client(ctx context.Context, u User, id int64) (ClientDetail, error) {
	var d ClientDetail
	r, err := a.within(ctx, u, id)
	if err != nil {
		return d, err
	}
	row, err := a.q.GetClient(ctx, id)
	if err != nil {
		return d, missing(err, "client")
	}
	f, err := a.figures(ctx, r, []store.Client{row})
	if err != nil {
		return d, err
	}
	d = ClientDetail{ClientCard: f.cards[0], AgreementList: []ClientAgreement{}, ProjectList: []Project{}, Months: f.months[id], Work: []Work{}}
	today := a.today()
	for _, l := range f.ledgers[id] {
		terms := l.termsOn(today)
		v := ClientAgreement{
			ID: l.row.ID, Name: l.row.Name, Kind: l.row.Kind, Start: billing.DateOf(l.row.StartDate), End: datePtr(l.row.EndDate),
			InForce: l.inForce(today), WindowMonths: l.row.WindowMonths, Allowance: terms.Allowance,
		}
		if v.Balance, err = l.standing(today, r.seesMoney(id)); err != nil {
			return d, err
		}
		if r.seesMoney(id) {
			v.MonthlyFee, v.OverageRate, v.FixedFee = &terms.MonthlyFee, &terms.OverageRate, (*billing.Pence)(l.row.FixedFeePence)
		}
		d.AgreementList = append(d.AgreementList, v)
	}
	alerts, states, err := a.clientAlerts(ctx, u, f.cards, f.ledgers)
	if err != nil {
		return d, err
	}
	d.Alerts, d.AlertState = alerts, states[id]
	projects, err := a.q.ListProjects(ctx, store.ListProjectsParams{ClientID: &id})
	if err != nil {
		return d, err
	}
	for _, p := range projects {
		d.ProjectList = append(d.ProjectList, toProject(p))
	}
	work, err := a.q.RecentWork(ctx, &id)
	if err != nil {
		return d, err
	}
	for _, w := range work {
		d.Work = append(d.Work, Work{w.ID, billing.DateOf(w.WorkedOn), w.UserName, w.ProjectName, billing.Minutes(w.Minutes), w.Description})
	}
	if r.seesMoney(id) {
		rows, err := a.q.ListInvoices(ctx, &id)
		if err != nil {
			return d, err
		}
		if d.Invoices, err = a.invoiceSummaries(ctx, rows); err != nil {
			return d, err
		}
	}
	return d, nil
}
