// Package demo fills an empty database with a made-up consultancy.
package demo

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/morganzwest/hoursettle/internal/app"
	"github.com/morganzwest/hoursettle/internal/billing"
)

// Password signs in to every sample account.
const Password = "hoursettle-demo"

// Load creates the sample data, or does nothing if Hoursettle is already set
// up. Everything goes through the app, so it follows the same rules as real use.
//
// The story ends in the present: Harbour's quarter finished last month and is
// waiting to be closed.
func Load(ctx context.Context, pool *pgxpool.Pool, now time.Time) error {
	a := app.New(pool, func() time.Time { return now })
	if empty, err := a.NeedsSetup(ctx); err != nil || !empty {
		return err
	}
	l := &loader{ctx: ctx, app: a, today: billing.DateOf(now)}
	l.load()
	return l.err
}

// loader remembers the first error, so the story below reads without checks.
type loader struct {
	ctx   context.Context
	app   *app.App
	today billing.Date
	err   error
}

func (l *loader) keep(err error) {
	if l.err == nil && err != nil {
		l.err = err
	}
}

func (l *loader) load() {
	ctx, a := l.ctx, l.app
	priya, err := a.Setup(ctx, app.SetupInput{Company: "Marlow Consulting", Name: "Priya Shah", Email: "priya@example.com", Password: Password})
	l.keep(err)
	if l.err != nil {
		return
	}
	l.keep(a.UpdateSettings(ctx, app.Settings{
		CompanyName: "Marlow Consulting", Address: "14 Quay Street\nBristol", PaymentDays: 30,
		PaymentDetails: "Pay by bank transfer, quoting the invoice number.", TaxLabel: "VAT", TaxRateBasisPts: 20_00,
	}))
	sam, tom := l.member("Sam Okoro", "sam@example.com"), l.member("Tom Reyes", "tom@example.com")

	thisMonth := l.today.In()
	m1, m2, m3 := thisMonth.Add(-3), thisMonth.Add(-2), thisMonth.Add(-1)

	harbour := l.client("Harbour", "Accounts team", "Unit 6, Dock Road\nCardiff")
	northfold := l.client("Northfold", "Ana Lind", "2 Mill Lane\nLeeds")
	tidewell := l.client("Tidewell", "Joe Marsh", "")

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

	// Everything before last month has been closed and invoiced.
	for _, id := range []int64{support, support, delivery, advice} {
		l.closeOldest(priya, id, m3)
	}
}

func (l *loader) member(name, email string) app.User {
	if l.err != nil {
		return app.User{}
	}
	secret, err := l.app.Invite(l.ctx, email, app.Member)
	l.keep(err)
	user, err := l.app.UseLink(l.ctx, secret, name, Password)
	l.keep(err)
	return user
}

func (l *loader) client(name, contact, address string) int64 {
	if l.err != nil {
		return 0
	}
	id, err := l.app.CreateClient(l.ctx, app.Client{Name: name, ContactName: contact, Address: address})
	l.keep(err)
	return id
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
	p := app.Project{Name: name, ClientID: client, AgreementID: agreement}
	for _, m := range members {
		p.MemberIDs = append(p.MemberIDs, m.ID)
	}
	id, err := l.app.SaveProject(l.ctx, p)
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

// closeOldest closes an agreement's oldest finished month, if it is before the
// given one, and issues its invoice.
func (l *loader) closeOldest(u app.User, agreement int64, before billing.Month) {
	if l.err != nil {
		return
	}
	list, err := l.app.MonthEnd(l.ctx)
	l.keep(err)
	for _, item := range list.Items {
		if item.Agreement.ID != agreement || item.Closed || !item.Month.Before(before) {
			continue
		}
		ref, err := l.app.CloseMonth(l.ctx, u, agreement, app.CloseInput{
			Month: item.Month, Used: item.Line.Used, Balance: item.Window.Balance,
		})
		if err == nil && ref != nil {
			err = errors.Join(l.app.IssueInvoice(l.ctx, ref.ID), l.app.MarkInvoice(l.ctx, ref.ID, app.Paid))
		}
		l.keep(err)
		return
	}
}
