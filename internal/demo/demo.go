// Package demo fills an empty database with a made-up consultancy.
package demo

import (
	"context"
	_ "embed"
	"fmt"
	"net"
	"slices"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/morganzwest/hoursettle/internal/app"
	"github.com/morganzwest/hoursettle/internal/billing"
	"github.com/morganzwest/hoursettle/internal/fakestripe"
	"github.com/morganzwest/hoursettle/internal/mailer"
)

// Password signs in to every sample account.
const Password = "hoursettle-demo"

// Load creates the sample data, or does nothing if Hoursettle is already set
// up. Everything goes through the app, so it follows the same rules as real use.
// With a mail server, such as "mail:1025", email is on and sent to it.
//
// The story ends in the present: Harbour's quarter finished last month and is
// waiting to be closed.
func Load(ctx context.Context, pool *pgxpool.Pool, now time.Time, options app.Options, mail string) error {
	l := &loader{ctx: ctx, now: now, present: now, today: billing.DateOf(now), mail: mail, secrets: options.SecretKey != ""}
	l.pretend = options.Stripe != nil && !options.ConnectionsOff && l.secrets
	options.Now = func() time.Time { return l.now }
	var err error
	if l.app, err = app.New(pool, options); err != nil {
		return err
	}
	if empty, err := l.app.NeedsSetup(ctx); err != nil || !empty {
		return err
	}
	l.load()
	l.stripe() // in the present, as the pretend Stripe is
	return l.err
}

// loader remembers the first error, so the story below reads without checks.
type loader struct {
	ctx     context.Context
	app     *app.App
	now     time.Time // moves back to close past months on time
	present time.Time
	today   billing.Date
	mail    string // where to send email, if anywhere
	secrets bool   // there is a key to encrypt them with
	pretend bool   // there is a pretend Stripe to pay through
	err     error
	rhea    app.Contact // at Harbour
}

func (l *loader) keep(err error) {
	if l.err == nil && err != nil {
		l.err = err
	}
}

func (l *loader) load() {
	ctx, a := l.ctx, l.app
	// The story starts five months ago, so the activity log does too.
	m0 := l.today.In().Add(-5)
	defer func(now time.Time) { l.now = now }(l.now)
	l.now = m0.First().Time().Add(9 * time.Hour)
	priya, err := a.Setup(ctx, app.SetupInput{Company: "Marlow Consulting", Name: "Priya Shah", Email: "priya@example.com", Password: Password})
	l.keep(err)
	if l.err != nil {
		return
	}
	l.keep(a.UpdateSettings(ctx, app.Settings{
		CompanyName: "Marlow Consulting", Address: "14 Quay Street\nBristol", CompanyNumber: "99999999", PaymentDays: 30,
		PaymentDetails: "Pay by bank transfer, quoting the invoice number.", TaxLabel: "VAT", TaxNumber: "GB 123 4567 89", TaxRateBasisPts: 20_00, NextInvoice: 101,
	}))
	ctx = app.As(ctx, priya)
	l.ctx = ctx
	l.email()
	l.person("Grace Holt", "grace@example.com", app.Manager)
	sam, tom := l.person("Sam Okoro", "sam@example.com", app.Member), l.person("Tom Reyes", "tom@example.com", app.Member)
	nadia, leo := l.person("Nadia Rahman", "nadia@example.com", app.Member), l.person("Leo Carter", "leo@example.com", app.Member)
	maya, owen := l.person("Maya Lind", "maya@example.com", app.Member), l.person("Owen Price", "owen@example.com", app.Member)

	thisMonth := l.today.In()
	m1, m2, m3 := thisMonth.Add(-3), thisMonth.Add(-2), thisMonth.Add(-1)

	harbour := l.client("Harbour", "Accounts team", "accounts@harbour.example", "Unit 6, Dock Road\nCardiff")
	northfold := l.client("Northfold", "Ana Voss", "ana@example.com", "2 Mill Lane\nLeeds")
	tidewell := l.client("Tidewell", "Joe Marsh", "joe@tidewell.example", "")
	alder := l.client("Alder and Finch", "Rosa Finch", "rosa@alder.example", "9 Court Street\nYork")
	brightwater := l.client("Brightwater", "Dev Anand", "dev@brightwater.example", "31 Lock Way\nBath")
	if l.err == nil {
		quick := int32(14)
		l.keep(a.UpdateClient(ctx, app.Client{
			ID: harbour, Name: "Harbour", ContactName: "Accounts team", ContactEmail: "accounts@harbour.example",
			Address: "Unit 6, Dock Road\nCardiff", Active: true, Reference: "PO 4471", PaymentDays: &quick,
		}))
	}
	kestrel := l.client("Kestrel Foods", "Ines Duarte", "ines@kestrel.example", "")
	larkhill := l.client("Larkhill Studio", "Noor Haddad", "noor@larkhill.example", "Studio 3, Tanner's Yard\nExeter")

	// Sales see the money. Customer success see the hours.
	sales := l.team("Sales", app.Sales, true, nadia, leo)
	success := l.team("Customer Success", app.Success, false, maya, owen)
	for _, c := range []struct {
		client int64
		team   int64
		owner  *app.User
	}{
		{harbour, success, &maya}, {northfold, success, &owen}, {tidewell, success, &owen},
		{alder, success, &maya}, {brightwater, success, nil},
		{harbour, sales, &nadia}, {tidewell, sales, &leo}, {brightwater, sales, &leo}, {kestrel, sales, &nadia},
		{larkhill, success, &maya}, {larkhill, sales, &leo},
	} {
		l.assign(priya, c.client, c.team, c.owner)
	}

	support := l.agreement(app.AgreementInput{
		ClientID: harbour, Name: "Support", Kind: app.Averaged, Start: m1.First(), WindowMonths: 3, BillOverage: true,
		Terms: app.Terms{MonthlyFee: 1000_00, Allowance: billing.Hours(10), OverageRate: 100_00},
	})
	limit := billing.Hours(5)
	delivery := l.agreement(app.AgreementInput{
		ClientID: northfold, Name: "Delivery", Kind: app.Rollover, Start: m2.First(), BillOverage: true, CarryCap: &limit,
		Terms: app.Terms{MonthlyFee: 1800_00, Allowance: billing.Hours(20), OverageRate: 95_00},
	})
	advice := l.agreement(app.AgreementInput{
		ClientID: tidewell, Name: "Advice", Kind: app.PayAsYouGo, Start: m2.First(),
		Terms: app.Terms{OverageRate: 90_00},
	})
	estimate := billing.Hours(40)
	launch := l.agreement(app.AgreementInput{
		ClientID: tidewell, Name: "Site launch", Kind: app.Fixed, Start: m3.First(), FixedFee: 3500_00, Estimate: &estimate,
	})

	// Two older clients, for a longer history.
	care := l.agreement(app.AgreementInput{
		ClientID: alder, Name: "Care plan", Kind: app.Monthly, Start: m0.First(), BillOverage: true,
		Terms: app.Terms{MonthlyFee: 760_00, Allowance: billing.Hours(8), OverageRate: 95_00},
	})
	ending := l.today.AddDays(40)
	hosting := l.agreement(app.AgreementInput{
		ClientID: brightwater, Name: "Hosting support", Kind: app.Monthly, Start: m0.First(), End: &ending, BillOverage: true,
		Terms: app.Terms{MonthlyFee: 420_00, Allowance: billing.Hours(4), OverageRate: 105_00},
	})

	// One that buys its hours up front.
	hours := l.agreement(app.AgreementInput{
		ClientID: larkhill, Name: "Design hours", Kind: app.Prepaid, Start: m0.First(),
		Block: &app.TopUpInput{Minutes: billing.Hours(30), Price: 2550_00},
	})
	l.payTopUp(priya, hours)

	website := l.project("Website", &harbour, &support, sam, tom)
	stock := l.project("Stock system", &northfold, &delivery, sam)
	pricing := l.project("Pricing review", &tidewell, &advice, tom)
	site := l.project("Site launch", &tidewell, &launch, sam, tom)
	internal := l.project("Internal", nil, nil, sam, tom)

	// Harbour uses 9, 15 and 8 hours of its 10 a month: 2 over by the end.
	l.time(sam, website, m1, 5, 5*60, "Checkout audit")
	l.time(tom, website, m1, 18, 4*60, "Accessibility fixes")
	l.time(sam, website, m2, 4, 6*60, "Checkout rebuild")
	l.time(sam, website, m2, 12, 5*60, "Checkout rebuild")
	l.time(tom, website, m2, 20, 4*60, "Payment testing")
	l.time(sam, website, m3, 6, 5*60, "Search improvements")
	l.time(tom, website, m3, 17, 3*60, "Release support")

	l.time(sam, stock, m2, 9, 8*60, "Import planning")
	l.time(sam, stock, m2, 16, 9*60+30, "Import build")
	l.time(sam, stock, m3, 10, 7*60, "Import fixes")
	l.time(sam, stock, m3, 24, 6*60+30, "Delivery report")

	l.time(tom, pricing, m2, 10, 6*60, "Market research")
	l.time(tom, pricing, m3, 11, 7*60, "Price list draft")
	l.time(tom, pricing, m3, 19, 4*60+30, "Workshop")
	l.time(tom, site, m3, 23, 6*60, "Page designs")

	tenants := l.project("Tenant portal", &alder, &care, tom)
	hosted := l.project("Hosting", &brightwater, &hosting, tom)
	for i, hours := range []billing.Minutes{6, 7, 9, 6, 7} {
		l.time(tom, tenants, m0.Add(i), 8, hours*60, "Portal updates")
	}
	l.log(tom, tenants, thisMonth.First(), 7*60, "Rent reminders", true)
	l.log(sam, stock, thisMonth.First(), 4*60, "Supplier import", true)
	l.log(tom, site, thisMonth.First(), 5*60, "Page templates", true)
	for i, hours := range []billing.Minutes{3, 5, 2, 1} {
		l.time(tom, hosted, m0.Add(i), 13, hours*60, "Server upkeep")
	}

	// This week so far. Early in a month it can reach back into the last one,
	// which would change the story above, so those days are left out.
	monday := l.today.AddDays(-(int(l.today.Time().Weekday()) + 6) % 7)
	for i, day := range []struct {
		project     int64
		minutes     billing.Minutes
		description string
	}{
		{website, 3 * 60, "Quarter planning"},
		{stock, 6 * 60, "Reorder alerts"},
		{site, 4*60 + 15, "Homepage build"},
		{website, 90, "Basket test plan"},
		{stock, 5 * 60, "Reorder alerts"},
	} {
		if d := monday.AddDays(i); d.In() == thisMonth && !d.After(l.today) {
			l.log(sam, day.project, d, day.minutes, day.description, true)
			l.log(sam, internal, d, 45, "Team catch-up", false)
		}
	}

	// Last week was spent on work that is not billed, so that no balance moves.
	// Sam has submitted it, and Tom has not.
	for i, minutes := range []billing.Minutes{7*60 + 30, 7 * 60, 8 * 60, 7*60 + 30, 4 * 60} {
		l.log(sam, internal, monday.AddDays(i-7), minutes, []string{"Security training", "Proposal for a new client"}[i%2], false)
		l.log(tom, internal, monday.AddDays(i-7), minutes-60, []string{"Hiring", "Updating the handbook"}[i%2], false)
	}
	l.checking(monday, sam)

	l.portal(harbour, northfold)
	l.costs(priya.ID, 60_00)
	l.costs(sam.ID, 38_00, 41_50)
	l.costs(tom.ID, 34_00)

	// Everything before last month has been closed and invoiced, and the two
	// older clients are up to date.
	for m := m0; m.Before(thisMonth); m = m.Add(1) {
		if m != m3 {
			l.close(priya, m, support, delivery, advice)
		}
		l.close(priya, m, care, hosting)
		if m.Add(1) == m2 {
			l.topUp(priya, hours, m2.First())
		}
	}

	// Larkhill has used its first block, and most of the second.
	design := l.project("Design system", &larkhill, &hours, tom)
	for i, m := range []billing.Month{m0, m1, m2, m3} {
		l.time(tom, design, m, 9, []billing.Minutes{8, 9, 8, 7}[i]*60, "Components")
		l.time(tom, design, m, 21, []billing.Minutes{7, 6, 5, 6}[i]*60, "Review and handover")
	}
	l.log(tom, design, thisMonth.First(), 3*60, "Icon set", true)

	// Tidewell gets one invoice for everything. Its project is waiting on a
	// draft, for last month's advice to join.
	if l.err == nil {
		l.keep(a.UpdateClient(ctx, app.Client{
			ID: tidewell, Name: "Tidewell", ContactName: "Joe Marsh", ContactEmail: "joe@tidewell.example", Active: true, CombineInvoices: true,
		}))
		draft, err := a.InvoiceFixedFee(ctx, launch)
		l.keep(err)
		if err == nil {
			percent := int32(1000)
			l.keep(a.ChangeDraft(ctx, draft.ID, app.DraftInput{
				Revision: new(int32), Lines: []app.DraftLine{{Kind: app.LineDiscount, Description: "Welcome discount", Percent: &percent}},
				Note: "This is for the design and build. Hosting is not included.",
			}))
		}
	}

	// Harbour agreed to extra hours last month. Northfold has yet to answer.
	asked := l.ask(priya, support, m1, billing.Hours(5), "The checkout rebuild needs a few more days. It is the last piece before launch.", m3.First().AddDays(9))
	l.answer(asked, "Fine. Tell us before you go past it.", m3.First().AddDays(10))
	l.ask(priya, delivery, thisMonth, billing.Hours(6), "The stock count at the end of the month will use up the hours you have left, and about six more.", l.today)
}

// topUp adds a second block of hours, as if on that day.
func (l *loader) topUp(by app.User, agreement int64, on billing.Date) {
	if l.err != nil {
		return
	}
	defer func(now time.Time) { l.now = now }(l.now)
	l.now = on.Time().Add(9 * time.Hour)
	d, err := l.app.Agreement(l.ctx, by, agreement)
	l.keep(err)
	if l.err != nil {
		return
	}
	year := 12
	l.keep(l.app.TopUp(l.ctx, agreement, app.TopUpInput{Minutes: billing.Hours(40), Price: 3200_00, From: on, Months: &year, Latest: d.Prepaid.Latest}))
	l.payTopUp(by, agreement)
}

// payTopUp issues the invoice for the latest block, and marks it as paid.
func (l *loader) payTopUp(by app.User, agreement int64) {
	if l.err != nil {
		return
	}
	d, err := l.app.Agreement(l.ctx, by, agreement)
	l.keep(err)
	if l.err != nil {
		return
	}
	invoice := d.Prepaid.Blocks[0].Invoice.ID
	l.keep(l.app.IssueInvoice(l.ctx, invoice, new(int32), nil))
	l.keep(l.app.MarkInvoice(l.ctx, invoice, app.Paid))
}

// email turns email and reminders on. The server is only for trying it out, so
// it has no encryption or password.
func (l *loader) email() {
	if l.mail == "" {
		return
	}
	host, port, err := net.SplitHostPort(l.mail)
	l.keep(err)
	number, err := strconv.ParseInt(port, 10, 32)
	l.keep(err)
	if l.err != nil {
		return
	}
	l.keep(l.app.UpdateEmail(l.ctx, app.EmailSettings{
		Enabled: true, Host: host, Port: int32(number), Security: mailer.None,
		FromName: "Marlow Consulting", FromAddress: "accounts@marlow.example", Reminders: true, Days: []int32{3, 10, 21},
		StaffAlerts: true, ClientAlerts: true,
	}))
}

// checking has people submit their weeks, from last week on, and turns on the
// timer and calendars.
func (l *loader) checking(monday billing.Date, submitted app.User) {
	if l.err != nil {
		return
	}
	defer func(now time.Time) { l.now = now }(l.now)
	l.now = monday.Time().Add(-55 * time.Hour) // Friday at 5 pm
	week := billing.Hours(37) + 30
	l.keep(l.app.UpdateTimeSettings(l.ctx, app.TimeSettings{
		Approval: "warn", ApprovalFrom: monday.AddDays(-7), WeekMinutes: &week, Nudges: l.mail != "", Timers: true, Calendars: l.secrets,
	}))
	var parts []billing.Date
	for _, part := range billing.Stretches(monday.AddDays(-7)) {
		parts = append(parts, part.First)
	}
	l.keep(l.app.SubmitWeek(l.ctx, submitted, app.WeekInput{Weeks: parts, Note: "Away on Friday afternoon"}))
}

//go:embed logo.png
var logo []byte

// portal turns the client portal on for two clients, and signs up someone at
// each. Northfold sees less than Harbour does.
func (l *loader) portal(harbour, northfold int64) {
	if l.err != nil {
		return
	}
	a, ctx := l.app, l.ctx
	l.keep(a.SetLogo(ctx, logo))
	l.keep(a.UpdatePortalSettings(ctx, app.PortalSettings{
		Enabled: true, Colour: "#0f766e", Welcome: "Questions about your hours or an invoice? Write to accounts@marlow.example.",
		View: app.PortalView{Time: app.TimeEntries, Descriptions: true, People: true, HoursLeft: true, Invoices: true, Downloads: true},
	}))
	l.keep(a.UpdateClientPortal(ctx, harbour, true, nil))
	l.keep(a.UpdateClientPortal(ctx, northfold, true, &app.PortalView{Time: app.TimeTotals, HoursLeft: true, OpenMonths: true}))
	for _, c := range []struct {
		client      int64
		name, email string
	}{{harbour, "Rhea Cole", "rhea@example.com"}, {northfold, "Ana Voss", "ana@example.com"}} {
		secret, err := a.InviteContact(ctx, c.client, c.name, c.email, false)
		l.keep(err)
		contact, err := a.UsePortalLink(ctx, secret, c.name, Password)
		l.keep(err)
		if c.client == harbour {
			l.rhea = contact
		}
	}
}

// stripe turns online payment on, with a pretend Stripe. It needs somewhere to
// keep the keys.
func (l *loader) stripe() {
	if l.err != nil || !l.pretend {
		return
	}
	l.keep(l.app.UpdateStripe(l.ctx, app.StripeSettings{Enabled: true, Key: fakestripe.LiveKey, Secret: fakestripe.Secret}))
}

// costs sets what somebody costs: from the start, then from last month.
func (l *loader) costs(user int64, first billing.Pence, later ...billing.Pence) {
	if l.err != nil {
		return
	}
	l.keep(l.app.SetCost(l.ctx, user, app.Cost{Pence: first}))
	for _, p := range later {
		from := l.today.In().Add(-1).First()
		l.keep(l.app.SetCost(l.ctx, user, app.Cost{From: &from, Pence: p}))
	}
}

// ask asks a client for extra hours, at ten in the morning.
func (l *loader) ask(by app.User, agreement int64, first billing.Month, minutes billing.Minutes, message string, on billing.Date) int64 {
	if l.err != nil {
		return 0
	}
	defer func(now time.Time) { l.now = now }(l.now)
	if l.now = on.Time().Add(10 * time.Hour); l.now.After(l.present) {
		l.now = l.present
	}
	quote, err := l.app.QuoteExtra(l.ctx, agreement, first)
	l.keep(err)
	if l.err != nil {
		return 0
	}
	id, err := l.app.AskExtra(l.ctx, by, agreement, app.ExtraInput{Month: first, Minutes: minutes, Message: message, Rate: quote.Rate})
	l.keep(err)
	return id
}

// answer has Rhea agree to a request.
func (l *loader) answer(request int64, note string, on billing.Date) {
	if l.err != nil {
		return
	}
	defer func(now time.Time) { l.now = now }(l.now)
	l.now = on.Time().Add(10*time.Hour + 42*time.Minute)
	l.keep(l.app.AnswerExtra(app.AsContact(l.ctx, l.rhea), l.rhea, request, true, note))
}

func (l *loader) person(name, email, role string) app.User {
	if l.err != nil {
		return app.User{}
	}
	secret, err := l.app.Invite(l.ctx, email, role, nil, false)
	l.keep(err)
	user, err := l.app.UseLink(l.ctx, secret, name, Password)
	l.keep(err)
	return user
}

func (l *loader) client(name, contact, email, address string) int64 {
	if l.err != nil {
		return 0
	}
	id, err := l.app.CreateClient(l.ctx, app.Client{Name: name, ContactName: contact, ContactEmail: email, Address: address})
	l.keep(err)
	return id
}

// team creates a team led by the first person given.
func (l *loader) team(name, kind string, money bool, people ...app.User) int64 {
	if l.err != nil {
		return 0
	}
	in := app.TeamInput{Name: name, Kind: kind, SeesMoney: money}
	for i, p := range people {
		in.Members = append(in.Members, app.TeamPlace{UserID: p.ID, Lead: i == 0})
	}
	id, err := l.app.SaveTeam(l.ctx, 0, in)
	l.keep(err)
	return id
}

func (l *loader) assign(by app.User, client, team int64, owner *app.User) {
	if l.err != nil {
		return
	}
	var id *int64
	if owner != nil {
		id = &owner.ID
	}
	l.keep(l.app.AssignClient(l.ctx, by, client, team, id))
}

func (l *loader) agreement(in app.AgreementInput) int64 {
	if l.err != nil {
		return 0
	}
	id, err := l.app.CreateAgreement(l.ctx, in)
	l.keep(err)
	return id
}

func (l *loader) project(name string, client, agreement *int64, members ...app.User) int64 {
	if l.err != nil {
		return 0
	}
	p := app.ProjectInput{Name: name, ClientID: client, AgreementID: agreement}
	for _, m := range members {
		p.MemberIDs = append(p.MemberIDs, m.ID)
	}
	id, err := l.app.SaveProject(l.ctx, 0, p)
	l.keep(err)
	return id
}

func (l *loader) time(u app.User, project int64, m billing.Month, day int, minutes billing.Minutes, description string) {
	l.log(u, project, billing.Date{Year: m.Year, Month: m.Month, Day: day}, minutes, description, true)
}

func (l *loader) log(u app.User, project int64, d billing.Date, minutes billing.Minutes, description string, billable bool) {
	if l.err != nil {
		return
	}
	_, err := l.app.LogTime(l.ctx, u, app.TimeInput{ProjectID: project, WorkedOn: d, Minutes: minutes, Description: description, Billable: billable})
	if err != nil {
		l.keep(fmt.Errorf("log %q on %s: %w", description, d, err))
	}
}

// close closes a month of the agreements that have it open, on the day after it
// finished, and issues the invoices. All are paid within a fortnight but the
// latest two for Brightwater and the latest for Harbour.
func (l *loader) close(by app.User, m billing.Month, agreements ...int64) {
	if l.err != nil {
		return
	}
	defer func(now time.Time) { l.now = now }(l.now)
	l.now = m.Add(1).First().Time().Add(9 * time.Hour)
	list, err := l.app.MonthEnd(l.ctx)
	l.keep(err)
	for _, item := range list.Items {
		if !slices.Contains(agreements, item.Agreement.ID) || item.Closed || item.Month != m {
			continue
		}
		ref, err := l.app.CloseMonth(l.ctx, by, item.Agreement.ID, app.CloseInput{
			Month: m, Used: item.Line.Used, Balance: item.Window.Balance,
		})
		if err == nil && ref != nil {
			unpaid := item.Agreement.ClientName == "Brightwater" || item.Agreement.ClientName == "Harbour"
			if err = l.app.IssueInvoice(l.ctx, ref.ID, new(int32), nil); err == nil && (!unpaid || m.Before(l.today.In().Add(-2))) {
				closed := l.now
				l.now = closed.AddDate(0, 0, 3+int(ref.ID*5%11))
				if today := l.today.Time(); today.Before(l.now) {
					l.now = today
				}
				err = l.app.MarkInvoice(l.ctx, ref.ID, app.Paid)
				l.now = closed
			}
		}
		l.keep(err)
	}
}
