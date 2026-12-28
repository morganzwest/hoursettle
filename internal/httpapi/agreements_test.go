package httpapi

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/morganzwest/hoursettle/internal/app"
	"github.com/morganzwest/hoursettle/internal/smtptest"
)

// wait moves the clock on, and returns what was sent by then.
func (w *world) wait(d time.Duration, smtp *smtptest.Server) []smtptest.Message {
	w.t.Helper()
	w.now = w.now.Add(d)
	return w.deliver(smtp)
}

func subjects(messages []smtptest.Message) []string {
	out := []string{}
	for _, m := range messages {
		out = append(out, m.Subject)
	}
	return out
}

func clientOf(p *person, agreement string) string {
	return str(at(p.get("/api/agreements/"+agreement), "clientId"))
}

// change saves a client with some of its details changed.
func (p *person) change(client string, changes obj) {
	p.w.t.Helper()
	in := obj{"name": "Harbour", "contactName": "Rhea", "contactEmail": "rhea@harbour.example", "active": true}
	for k, v := range changes {
		in[k] = v
	}
	p.call("PUT", "/api/clients/"+client, in, 204)
}

func flags(p *person, client string) []string {
	out := []string{}
	for _, f := range at(p.get("/api/clients/"+client), "flags").([]any) {
		out = append(out, f.(string))
	}
	return out
}

func TestHoursForecast(t *testing.T) {
	w := newWorld(t, "2026-04-10")
	priya := w.admin()
	sam, maya := w.join(priya, "sam@example.com", "member"), w.join(priya, "maya@example.com", "member")
	agreement, project := harbour(priya, obj{"start": "2026-04-01"}, sam)
	client := clientOf(priya, agreement)
	team := priya.team("Success", false, maya)
	priya.call("PUT", "/api/clients/"+client+"/teams/"+team, obj{"ownerId": maya.id}, 204)

	early := at(sam.get("/api/balances"), 0, "forecast")
	w.expect("early", []any{at(early, "state"), at(early, "from")}, []any{"early", "2026-04-22"})
	w.travel("2026-06-01")
	w.expect("little", at(sam.get("/api/balances"), 0, "forecast", "state"), "little")

	for day, minutes := range map[string]int{"2026-04-07": 240, "2026-04-20": 270, "2026-05-05": 480, "2026-05-19": 450} {
		sam.call("POST", "/api/time", entry(project, day, minutes), 200)
	}
	balances := sam.get("/api/balances")
	noMoney(t, "balances", balances)
	f := at(balances, 0, "forecast")
	w.expect("about 6 over", []any{at(f, "state"), at(f, "minutes"), at(f, "until"), at(f, "already"), at(f, "workedMinutes"), at(f, "days")},
		[]any{"over", 360, "2026-06-30", false, 1440, 43})
	w.expect("the cost, for a manager", at(priya.get("/api/agreements/"+agreement), "balance", "forecast", "costPence"), 600_00)
	page := maya.get("/api/clients/" + client)
	noMoney(t, "client", page)
	w.expect("its state for the team", at(page, "agreementList", 0, "balance", "forecast", "state"), "over")
	w.expect("heading over, and not also nearly used", flags(maya, client), []string{"heading"})

	// The client sees the hours, and not where they are heading.
	rhea := priya.contact(client, "rhea@harbour.example")
	home := rhea.get("/api/portal/home")
	w.expect("hours in the portal", at(home, "hours", 0, "usedMinutes"), 1440)
	if strings.Contains(str(home), "forecast") {
		t.Error("the portal shows a forecast")
	}
}

func TestAlerts(t *testing.T) {
	w := newWorld(t, "2026-02-03") // a Tuesday
	priya := w.admin()
	maya, sam := w.join(priya, "maya@example.com", "member"), w.join(priya, "sam@example.com", "member")
	agreement, project := harbour(priya, nil, sam)
	client := clientOf(priya, agreement)
	priya.change(client, nil)
	team := priya.team("Success", false, maya, sam)
	priya.call("PUT", "/api/clients/"+client+"/teams/"+team, obj{"ownerId": maya.id}, 204)
	smtp := priya.mail(obj{"staffAlerts": true, "clientAlerts": true, "alertNote": "We can plan ahead."})
	w.deliver(smtp)

	// 23 of 30 hours. Nothing goes until there was time to put a slip right.
	slip := sam.add("/api/time", entry(project, "2026-02-02", 1440))
	w.expect("not at once", len(w.wait(6*time.Minute, smtp)), 0)
	sam.call("DELETE", "/api/time/"+slip, nil, 204)
	w.expect("a slip", len(w.wait(20*time.Minute, smtp)), 0)
	time76 := sam.add("/api/time", entry(project, "2026-02-02", 1380))
	w.expect("not at once", len(w.wait(6*time.Minute, smtp)), 0)
	got := w.wait(16*time.Minute, smtp)
	w.expect("to whoever looks after them", recipients(got), []string{"maya@example.com"})
	w.expect("what it is about", got[0].Subject, "Harbour, Support: 76% of hours used")
	for _, want := range []string{"Left: 7 hours", "31 March 2026, 41 working days to go", "Rhea at Harbour (rhea@harbour.example) will be emailed about these hours on Thursday 5 February", "charged as extra", "/clients/" + client} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("no %q in %q", want, got[0].Text)
		}
	}

	// Out and in again.
	sam.call("DELETE", "/api/time/"+time76, nil, 204)
	w.wait(6*time.Minute, smtp)
	sam.call("POST", "/api/time", entry(project, "2026-02-02", 1380), 200)
	w.wait(6*time.Minute, smtp)
	w.expect("not again", len(w.wait(16*time.Minute, smtp)), 0)

	// The client hears after a whole working day.
	pending := at(maya.get("/api/dashboard?team="+team), "alerts")
	w.expect("about to go", []any{at(pending, 0, "on"), at(pending, 0, "to"), at(pending, 0, "canStop")}, []any{"2026-02-05", "rhea@harbour.example", true})
	w.expect("the same on the client's page", at(maya.get("/api/clients/"+client), "alerts"), pending)
	w.expect("sam cannot stop it", at(sam.get("/api/clients/"+client), "alerts", 0, "canStop"), false)
	sam.call("DELETE", "/api/alerts/"+str(at(pending, 0, "id")), nil, 403)
	w.travel("2026-02-04")
	w.expect("the day between", len(w.deliver(smtp)), 0)
	w.travel("2026-02-05")
	got = w.deliver(smtp)
	w.expect("to the client", recipients(got), []string{"rhea@harbour.example"})
	w.expect("about", got[0].Subject, "Support: 76% of your hours used")
	for _, not := range []string{"£", "Hoursettle", "pace", "http"} {
		if strings.Contains(got[0].Text, not) {
			t.Errorf("%q in %q", not, got[0].Text)
		}
	}
	if !strings.Contains(got[0].Text, "Hello Rhea,") || !strings.Contains(got[0].Text, "We can plan ahead.") {
		t.Errorf("the client's letter: %q", got[0].Text)
	}

	// Past two thresholds at once, only the highest is sent, and to one of them
	// only if nobody stops it.
	sam.call("POST", "/api/time", entry(project, "2026-02-05", 480), 200)
	w.wait(6*time.Minute, smtp)
	got = w.wait(16*time.Minute, smtp)
	w.expect("all at once", subjects(got), []string{"Harbour, Support: 1 hour over"})
	pending = at(maya.get("/api/clients/"+client), "alerts")
	w.expect("one is waiting", len(pending.([]any)), 1)
	maya.call("DELETE", "/api/alerts/"+str(at(pending, 0, "id")), nil, 204)
	maya.call("DELETE", "/api/alerts/"+str(at(pending, 0, "id")), nil, 409)
	w.expect("none is waiting", at(maya.get("/api/clients/"+client), "alerts"), []any{})
	w.travel("2026-02-11")
	w.expect("stopped", len(w.deliver(smtp)), 0)

	// It is in the list of what was sent, for admins.
	sent := at(priya.get("/api/email/sent"), "emails")
	w.expect("sent", []any{at(sent, 0, "kind"), at(sent, 0, "clientName"), at(sent, 0, "agreementName")}, []any{"hours", "Harbour", "Support"})

	// A new period starts again.
	w.travel("2026-04-07")
	w.deliver(smtp)
	sam.call("POST", "/api/time", entry(project, "2026-04-06", 1440), 200)
	w.wait(6*time.Minute, smtp)
	w.expect("a new period", subjects(w.wait(16*time.Minute, smtp)), []string{"Harbour, Support: 80% of hours used"})
}

func TestAlertsThatNeverGo(t *testing.T) {
	w := newWorld(t, "2026-02-03")
	priya := w.admin()
	agreement, project := harbour(priya, nil)
	client := clientOf(priya, agreement)
	priya.change(client, nil)
	log := func(minutes int) {
		t.Helper()
		priya.call("POST", "/api/time", entry(project, "2026-02-02", minutes), 200)
	}
	settle := func(smtp *smtptest.Server) []smtptest.Message {
		t.Helper()
		out := w.wait(6*time.Minute, smtp)
		return append(out, w.wait(16*time.Minute, smtp)...)
	}

	recent := func() { priya.call("POST", "/api/login", obj{"email": "priya@example.com", "password": password}, 200) }

	// Before they were on.
	log(1360) // 75%
	smtp := priya.mail(obj{"staffAlerts": true})
	w.expect("from before", len(settle(smtp)), 0)
	log(270) // 90%
	recent()
	priya.call("PUT", "/api/email", emailSettings(smtp, obj{"staffAlerts": true, "clientAlerts": true}), 204)
	w.expect("staff only, as clients' were off", recipients(settle(smtp)), []string{"priya@example.com"})
	w.expect("nothing waits for the client", at(priya.get("/api/clients/"+client), "alerts"), []any{})

	// Changed terms, and an end date.
	priya.call("PUT", "/api/agreements/"+agreement+"/allowance", obj{"month": "2026-03", "minutes": 0}, 204)
	w.expect("more used than there is now", at(priya.get("/api/balances"), 0, "allowedMinutes"), 1200)
	w.expect("terms", len(settle(smtp)), 0)
	w.expect("nor to the client", at(priya.get("/api/clients/"+client), "alerts"), []any{})

	// Paused for the client, and then not.
	w.travel("2026-04-07")
	priya.change(client, obj{"alertsPaused": true})
	w.expect("paused", at(priya.get("/api/clients/"+client), "alertState"), "paused")
	priya.call("POST", "/api/time", entry(project, "2026-04-06", 1400), 200)
	w.expect("staff still hear", len(settle(smtp)), 1)
	priya.change(client, nil)
	w.expect("old news", at(priya.get("/api/clients/"+client), "alerts"), []any{})

	// The portal does not show these hours, so an email must not either.
	priya.contact(client, "rhea@harbour.example")
	priya.call("PUT", "/api/clients/"+client+"/portal", obj{"enabled": true, "view": view(obj{"openMonths": false})}, 204)
	w.expect("hidden", at(priya.get("/api/clients/"+client), "alertState"), "hidden")
	priya.call("PUT", "/api/clients/"+client+"/portal", obj{"enabled": true, "view": nil}, 204)
	w.expect("shown", at(priya.get("/api/clients/"+client), "alertState"), "on")

	// The time goes before the email does.
	extra := priya.add("/api/time", entry(project, "2026-04-06", 400))
	w.expect("staff", subjects(settle(smtp)), []string{"Harbour, Support: all 30 hours used"})
	w.expect("the client is next", len(at(priya.get("/api/clients/"+client), "alerts").([]any)), 1)
	priya.call("DELETE", "/api/time/"+extra, nil, 204)
	w.travel("2026-04-09")
	w.expect("not true any more", len(w.deliver(smtp)), 0)

	// Once turned off, what was waiting is over.
	priya.call("POST", "/api/time", entry(project, "2026-04-06", 400), 200)
	w.wait(6*time.Minute, smtp)
	w.expect("waiting", len(at(priya.get("/api/clients/"+client), "alerts").([]any)), 1)
	recent()
	priya.call("PUT", "/api/email", emailSettings(smtp, obj{"staffAlerts": true}), 204)
	w.travel("2026-04-14")
	w.deliver(smtp)
	recent()
	priya.call("PUT", "/api/email", emailSettings(smtp, obj{"staffAlerts": true, "clientAlerts": true}), 204)
	w.travel("2026-04-20")
	w.expect("turned off", len(w.deliver(smtp)), 0)
}

func TestAlertsWhenThisVersionArrives(t *testing.T) {
	w := newWorld(t, "2026-02-03")
	priya := w.admin()
	agreement, project := harbour(priya, nil)
	smtp := priya.mail(obj{"staffAlerts": true})
	priya.call("POST", "/api/time", entry(project, "2026-02-02", 1400), 200)
	// As the migration leaves an agreement that was already there.
	if _, err := w.pool.Exec(t.Context(), "UPDATE agreements SET alerts_ready = false; DELETE FROM hour_alerts"); err != nil {
		t.Fatal(err)
	}
	w.wait(6*time.Minute, smtp)
	w.expect("old news", len(w.wait(20*time.Minute, smtp)), 0)
	priya.call("POST", "/api/time", entry(project, "2026-02-03", 300), 200)
	w.wait(6*time.Minute, smtp)
	w.expect("the next one", subjects(w.wait(16*time.Minute, smtp)), []string{"Harbour, Support: 94% of hours used"})
	_ = agreement
}

// While the server runs without email, nothing is saved up for later.
func TestAlertsHeldBack(t *testing.T) {
	w := newWorld(t, "2026-02-03")
	priya := w.admin()
	_, project := harbour(priya, nil)
	smtp := priya.mail(obj{"staffAlerts": true})
	priya.call("POST", "/api/time", entry(project, "2026-02-02", 1400), 200)
	w.wait(6*time.Minute, smtp) // the first alert is waiting
	options := app.Options{URL: address, SecretKey: strings.Repeat("test key ", 4), Now: func() time.Time { return w.now }}
	work := func(off bool) int {
		t.Helper()
		options.EmailOff = off
		w.now = w.now.Add(20 * time.Minute)
		a, err := app.New(w.pool, options)
		if err != nil {
			t.Fatal(err)
		}
		if err := a.Work(t.Context()); err != nil {
			t.Fatal(err)
		}
		return len(smtp.Take())
	}
	w.expect("held back", work(true), 0)
	priya.call("POST", "/api/time", entry(project, "2026-02-03", 300), 200)
	w.expect("let go", work(false), 0)
	w.expect("what was passed meanwhile is left out", work(false), 0)
	priya.call("POST", "/api/time", entry(project, "2026-02-03", 200), 200)
	work(false)
	w.expect("the next one goes", work(false), 1)
}

// prepaid sets up a client with 50 prepaid hours, and returns as harbour does.
func prepaid(manager *person, block obj, people ...*person) (agreement, project string) {
	manager.w.t.Helper()
	b := obj{"minutes": 3000, "pricePence": 4000_00}
	for k, v := range block {
		b[k] = v
	}
	return harbour(manager, obj{"kind": "prepaid", "block": b}, people...)
}

func TestPrepaidHours(t *testing.T) {
	w := newWorld(t, "2026-02-03")
	priya := w.admin()
	sam := w.join(priya, "sam@example.com", "member")
	priya.call("POST", "/api/agreements", obj{"clientId": 1, "name": "Support", "kind": "prepaid", "start": "2026-01-01"}, 422)
	agreement, project := prepaid(priya, obj{"months": 12}, sam)
	page := "/api/agreements/" + agreement
	block := func(i int, key string) any { t.Helper(); return at(priya.get(page), "prepaid", "blocks", i, key) }

	// The first block has an invoice, and no month end.
	invoice := str(at(priya.get(page), "prepaid", "blocks", 0, "invoice", "id"))
	inv := priya.get("/api/invoices/" + invoice)
	w.expect("its line", at(inv, "lines", 0), obj{"description": "50 hours of Support, to use by 31 December 2026", "amountPence": 4000_00})
	w.expect("what it is for", at(inv, "topUpMinutes"), 3000)
	w.expect("nothing to close", at(priya.get("/api/month-end"), "items"), []any{})
	w.expect("nothing to close", at(priya.get("/api/dashboard"), "toClose"), 0)
	priya.call("POST", page+"/terms", obj{"from": "2026-02-01", "monthlyFeePence": 100, "allowanceMinutes": 60, "overageRatePence": 1}, 422)

	// Time uses it up, whether or not it has been paid, and never stops.
	sam.call("POST", "/api/time", entry(project, "2026-01-20", 1200), 200)
	balances := sam.get("/api/balances")
	noMoney(t, "balances", balances)
	w.expect("left", []any{at(balances, 0, "allowedMinutes"), at(balances, 0, "usedMinutes"), at(balances, 0, "expires"), at(balances, 0, "expiringMinutes")},
		[]any{3000, 1200, "2026-12-31", 1800})
	sam.call("POST", "/api/time", entry(project, "2026-02-02", 1200), 200)
	sam.call("POST", "/api/time", entry(project, "2026-02-03", 780), 200)
	w.expect("over", at(priya.get("/api/clients/"+clientOf(priya, agreement)), "flags"), []string{"over"})

	// The next block makes up for it. Two people cannot add it at once.
	latest := at(priya.get(page), "prepaid", "latest")
	top := obj{"minutes": 1200, "pricePence": 1700_00, "from": "2026-02-03", "months": nil, "latest": latest}
	priya.call("POST", page+"/top-ups", top, 204)
	priya.call("POST", page+"/top-ups", top, 409)
	w.expect("what is left of each", []any{block(0, "leftMinutes"), block(1, "leftMinutes")}, []any{1020, 0})
	// 10 hours were left when that day began, and the day's own time comes after.
	balances = sam.get("/api/balances")
	w.expect("from the latest top-up", []any{at(balances, 0, "allowedMinutes"), at(balances, 0, "usedMinutes")}, []any{1800, 780})
	for name, bad := range map[string]obj{
		"no hours": {"minutes": 0}, "a negative price": {"pricePence": -1}, "a strange limit": {"months": 5},
		"too early": {"from": "2025-12-31"}, "far too many": {"minutes": 1 << 50},
	} {
		in := obj{"minutes": 60, "pricePence": 0, "from": "2026-02-03", "latest": at(priya.get(page), "prepaid", "latest")}
		for k, v := range bad {
			in[k] = v
		}
		if at(priya.call("POST", page+"/top-ups", in, 422), "error") == nil {
			t.Error(name)
		}
	}

	// Voiding takes the hours back, and leaves the time.
	second := str(block(0, "invoice").(obj)["id"])
	w.expect("two invoices for one agreement", second != invoice, true)
	priya.call("DELETE", page+"/top-ups/999", nil, 404)
	priya.call("POST", "/api/invoices/"+second+"/issue", obj{"revision": 0}, 204)
	priya.call("DELETE", page+"/top-ups/"+str(block(0, "id")), nil, 409)
	priya.call("PUT", "/api/invoices/"+second+"/status", obj{"status": "void"}, 204)
	w.expect("over again", []any{at(sam.get("/api/balances"), 0, "usedMinutes"), at(sam.get("/api/balances"), 0, "allowedMinutes")}, []any{3180, 3000})
	w.expect("it is still listed", block(0, "invoice").(obj)["status"], "void")

	// One that was never issued can be removed, and its draft goes too.
	top["latest"] = at(priya.get(page), "prepaid", "latest")
	priya.call("POST", page+"/top-ups", top, 204)
	draft := str(block(0, "invoice").(obj)["id"])
	priya.call("DELETE", page+"/top-ups/"+str(block(0, "id")), nil, 204)
	priya.call("GET", "/api/invoices/"+draft, nil, 404)

	// Nothing to pay means no invoice.
	priya.call("POST", page+"/top-ups", obj{"minutes": 600, "pricePence": 0, "from": "2026-02-10", "latest": at(priya.get(page), "prepaid", "latest")}, 204)
	w.expect("free", []any{block(0, "invoice"), block(0, "later")}, []any{nil, true})
	priya.call("PUT", page+"/end", obj{"end": "2026-02-09"}, 409)
	w.travel("2026-02-11")
	w.expect("it has begun", block(0, "leftMinutes"), 420)
	priya.call("PUT", page+"/end", obj{"end": "2026-02-28"}, 204)
	w.travel("2026-03-02")
	w.expect("the end", block(0, "expiredMinutes"), 420)

	// The report has it apart from monthly agreements.
	report := priya.get("/api/reports/agreements?from=2026-02-01&to=2026-02-28")
	w.expect("no months", at(report, "rows"), []any{})
	row := at(report, "prepaid", 0)
	w.expect("prepaid", []any{at(row, "addedMinutes"), at(row, "usedMinutes"), at(row, "expiredMinutes"), at(row, "leftMinutes"), at(row, "pricePence")},
		[]any{600, 1980, 420, 0, 0})
	january := at(priya.get("/api/reports/agreements?from=2026-01-01&to=2026-01-31"), "prepaid", 0)
	w.expect("as it was then", []any{at(january, "usedMinutes"), at(january, "leftMinutes"), at(january, "pricePence")}, []any{1200, 1800, 4000_00})
}

func TestPrepaidInThePortal(t *testing.T) {
	w := newWorld(t, "2026-02-03")
	priya := w.admin()
	agreement, project := prepaid(priya, nil)
	client := clientOf(priya, agreement)
	priya.call("POST", "/api/time", entry(project, "2026-01-20", 600), 200)
	priya.call("POST", "/api/time", entry(project, "2026-02-02", 300), 200)
	rhea := priya.contact(client, "rhea@harbour.example")
	hours := at(rhea.get("/api/portal/home"), "hours", 0)
	w.expect("everything", []any{at(hours, "kind"), at(hours, "usedMinutes"), at(hours, "through")}, []any{"prepaid", 900, nil})
	priya.call("PUT", "/api/clients/"+client+"/portal", obj{"enabled": true, "view": view(obj{"openMonths": false})}, 204)
	hours = at(rhea.get("/api/portal/home"), "hours", 0)
	w.expect("finished months", []any{at(hours, "usedMinutes"), at(hours, "through")}, []any{600, "2026-01"})
	w.expect("so are their months", at(rhea.get("/api/portal/home"), "months"), []any{obj{"month": "2026-01", "minutes": 600}})
}

func TestPrepaidAlerts(t *testing.T) {
	w := newWorld(t, "2026-02-03")
	priya := w.admin()
	agreement, project := prepaid(priya, obj{"months": 3})
	page := "/api/agreements/" + agreement
	smtp := priya.mail(obj{"staffAlerts": true})
	send := func() []string {
		t.Helper()
		out := subjects(w.wait(6*time.Minute, smtp))
		return append(out, subjects(w.wait(16*time.Minute, smtp))...)
	}
	w.expect("nothing yet", send(), []string{})
	priya.call("POST", "/api/time", entry(project, "2026-02-02", 1440), 200)
	priya.call("POST", "/api/time", entry(project, "2026-02-01", 1380), 200)
	w.expect("94%", send(), []string{"Harbour, Support: 94% of hours used"})

	// A top-up is a new start, and what is left goes with it.
	add := obj{"minutes": 600, "pricePence": 800_00, "from": "2026-02-03", "latest": at(priya.get(page), "prepaid", "latest")}
	priya.call("POST", page+"/top-ups", add, 204)
	w.expect("topped up", send(), []string{})
	priya.call("POST", "/api/time", entry(project, "2026-02-03", 600), 200)
	w.expect("76% of 13 hours", send(), []string{"Harbour, Support: 76% of hours used"})

	// Voiding it is not time, so it says nothing. Nor does putting it right.
	invoice := str(at(priya.get(page), "prepaid", "blocks", 0, "invoice", "id"))
	priya.call("POST", "/api/invoices/"+invoice+"/issue", obj{"revision": 0}, 204)
	priya.call("PUT", "/api/invoices/"+invoice+"/status", obj{"status": "void"}, 204)
	w.expect("over now", at(priya.get("/api/balances"), 0, "usedMinutes"), 3420)
	w.expect("voided", send(), []string{})
	add["latest"] = at(priya.get(page), "prepaid", "latest")
	priya.call("POST", page+"/top-ups", add, 204)
	w.expect("put right", send(), []string{})

	// The first block has three hours that have to be used by 31 March.
	w.expect("not used: they went first", at(priya.get("/api/balances"), 0, "expires"), nil)
}

func TestExpiringHours(t *testing.T) {
	w := newWorld(t, "2026-01-05")
	priya := w.admin()
	agreement, _ := prepaid(priya, obj{"months": 3})
	priya.change(clientOf(priya, agreement), nil)
	smtp := priya.mail(obj{"staffAlerts": true, "clientAlerts": true})
	w.travel("2026-02-27")
	w.wait(0, smtp)
	w.expect("not yet", len(w.wait(16*time.Minute, smtp)), 0)
	w.travel("2026-03-02")
	w.deliver(smtp)
	got := w.wait(16*time.Minute, smtp)
	w.expect("staff only", recipients(got), []string{"priya@example.com"})
	w.expect("about", got[0].Subject, "Harbour, Support: 50 hours to use by 31 March 2026")
	if !slices.Contains(flags(priya, clientOf(priya, agreement)), "ending") {
		t.Error("the client is not flagged")
	}
	w.travel("2026-03-16")
	w.deliver(smtp)
	w.expect("once", len(w.wait(16*time.Minute, smtp)), 0)
}

func TestTryingOtherTerms(t *testing.T) {
	w := newWorld(t, "2026-07-10")
	priya := w.admin()
	maya, leo := w.join(priya, "maya@example.com", "member"), w.join(priya, "leo@example.com", "member")
	agreement, project := harbour(priya, obj{"kind": "monthly"})
	client := clientOf(priya, agreement)
	money, blind := priya.team("Success", true, maya), priya.team("Sales", false, leo)
	priya.call("PUT", "/api/clients/"+client+"/teams/"+money, obj{"ownerId": nil}, 204)
	priya.call("PUT", "/api/clients/"+client+"/teams/"+blind, obj{"ownerId": nil}, 204)
	for month, hours := range map[string]int{"01": 9, "02": 15, "03": 8, "04": 12, "05": 6, "06": 10, "07": 20} {
		priya.call("POST", "/api/time", entry(project, "2026-"+month+"-06", hours*60), 200)
	}
	page := "/api/agreements/" + agreement + "/replay"
	leo.call("POST", page, obj{}, 404)
	quarter := obj{"kind": "averaged", "windowMonths": 3, "billOverage": true, "monthlyFeePence": 1000_00, "allowanceMinutes": 600, "overageRatePence": 100_00}
	out := maya.call("POST", page, obj{"other": quarter}, 200)
	w.expect("finished months", []any{at(out, "from"), at(out, "to"), len(at(out, "starts").([]any))}, []any{"2026-01", "2026-06", 6})
	w.expect("as agreed", []any{at(out, "agreed", "totalPence"), at(out, "agreed", "billedMinutes"), at(out, "agreed", "usedMinutes")}, []any{6700_00, 420, 3600})
	w.expect("averaged", []any{at(out, "other", "totalPence"), at(out, "other", "billedMinutes"), at(out, "other", "cut")}, []any{6200_00, 120, false})
	w.expect("a shortcut", at(out, "suggestions", 0, "terms", "kind"), "averaged")
	w.expect("not closed", at(out, "charged"), nil)
	w.expect("from February", at(maya.call("POST", page, obj{"from": "2026-02", "other": quarter}, 200), "other", "cut"), true)
	maya.call("POST", page, obj{"from": "2026-07"}, 422)
	for _, bad := range []obj{{"kind": "fixed"}, {"kind": "prepaid"}, {"kind": "averaged", "windowMonths": 13}, {"kind": "monthly", "allowanceMinutes": -1}, {"kind": "monthly", "monthlyFeePence": 1 << 60}} {
		maya.call("POST", page, obj{"other": bad}, 422)
	}

	// What was waived at the time is shown beside it.
	for _, m := range []struct {
		month                string
		used, balance, waive int
	}{{"2026-01", 540, -60, 0}, {"2026-02", 900, 300, 300}, {"2026-03", 480, -120, 0}, {"2026-04", 720, 120, 0}, {"2026-05", 360, -240, 0}, {"2026-06", 600, 0, 0}} {
		in := closing(m.month, m.used, m.balance)
		in["waiveMinutes"], in["reason"] = m.waive, "Goodwill"
		priya.call("POST", "/api/agreements/"+agreement+"/close", in, 200)
		if m.month == "2026-02" {
			w.expect("so far", at(maya.call("POST", page, obj{}, 200), "charged"), obj{"to": "2026-02", "billedPence": 2000_00, "agreedPence": 2500_00})
		}
	}
	w.expect("in all", at(maya.call("POST", page, obj{}, 200), "charged"), obj{"to": "2026-06", "billedPence": 6200_00, "agreedPence": 6700_00})
	priya.call("POST", "/api/agreements/"+agreement+"/terms", obj{"from": "2026-07-01", "monthlyFeePence": 1 << 60, "allowanceMinutes": 600, "overageRatePence": 1}, 422)

	// Taking them up ends the old agreement and moves its projects, or neither.
	next := obj{
		"clientId": json.RawMessage(client), "name": "Support 2", "kind": "averaged", "start": "2026-07-01", "windowMonths": 3, "billOverage": true,
		"terms": obj{"monthlyFeePence": 1000_00, "allowanceMinutes": 600, "overageRatePence": 100_00}, "replaces": json.RawMessage(agreement),
	}
	priya.call("POST", "/api/agreements", next, 409) // time was logged in July
	w.expect("nothing was added", len(priya.get("/api/agreements").([]any)), 1)
	next["start"] = "2026-08-01"
	added := priya.add("/api/agreements", next)
	w.expect("the old one ends", at(priya.get("/api/agreements/"+agreement), "end"), "2026-07-31")
	w.expect("its project moves", str(at(priya.get("/api/projects"), 0, "agreementId")), added)

	// Until it starts, work is still for the old one.
	early := priya.add("/api/time", entry(project, "2026-07-09", 60))
	w.expect("still the old one", at(priya.get("/api/agreements/"+agreement), "usedMinutes"), 4860)
	w.expect("and its hours", []any{len(priya.get("/api/balances").([]any)), str(at(priya.get("/api/balances"), 0, "agreementId")), str(at(priya.get("/api/balances"), 0, "projectIds", 0))}, []any{1, agreement, project})
	w.travel("2026-08-03")
	w.expect("the new one", []any{len(priya.get("/api/balances").([]any)), str(at(priya.get("/api/balances"), 0, "agreementId"))}, []any{1, added})
	priya.call("PUT", "/api/time/"+early, entry(project, "2026-08-03", 60), 204)
	w.expect("it moves with its date", []any{at(priya.get("/api/agreements/"+agreement), "usedMinutes"), at(priya.get("/api/agreements/"+added), "usedMinutes")}, []any{4800, 60})
	priya.call("PUT", "/api/time/"+early, entry(project, "2026-07-31", 60), 204)
	w.expect("and back", []any{at(priya.get("/api/agreements/"+agreement), "usedMinutes"), at(priya.get("/api/agreements/"+added), "usedMinutes")}, []any{4860, 0})
	priya.call("POST", "/api/time", entry(project, "2025-12-31", 60), 422)
	if log := str(priya.get("/api/activity")); !strings.Contains(log, "Moved 1 project from Harbour, Support to Support 2") {
		t.Errorf("the log does not say so: %s", log)
	}
	other := priya.add("/api/clients", obj{"name": "Alder"})
	next["clientId"], next["replaces"], next["start"] = json.RawMessage(other), json.RawMessage(added), "2026-09-01"
	priya.call("POST", "/api/agreements", next, 422)

	fixed, _ := prepaidOf(priya, other)
	priya.call("POST", "/api/agreements/"+fixed+"/replay", obj{}, 422)
}

func prepaidOf(p *person, client string) (string, error) {
	p.w.t.Helper()
	return p.add("/api/agreements", obj{
		"clientId": json.RawMessage(client), "name": "Hours", "kind": "prepaid", "start": "2026-01-01", "block": obj{"minutes": 60, "pricePence": 0},
	}), nil
}

// A top-up's invoice can be added to, but nothing else ever joins it.
func TestTopUpsStayApart(t *testing.T) {
	w := newWorld(t, "2026-02-03")
	priya := w.admin()
	agreement, _ := prepaid(priya, nil)
	page, client := "/api/agreements/"+agreement, clientOf(priya, agreement)
	priya.change(client, obj{"combineInvoices": true})
	first := "/api/invoices/" + str(at(priya.get(page), "prepaid", "blocks", 0, "invoice", "id"))
	fixed := func(name string) string {
		id := str(at(priya.call("POST", "/api/agreements", obj{"clientId": json.RawMessage(client), "name": name, "kind": "fixed", "start": "2026-02-01", "fixedFeePence": 500_00}, 200), "id"))
		return "/api/invoices/" + str(at(priya.call("POST", "/api/agreements/"+id+"/invoice", nil, 200), "invoice", "id"))
	}
	site, app := fixed("Site"), fixed("App")
	w.expect("the others share one", site, app)
	w.expect("without the top-up", []any{len(at(priya.get(site), "parts").([]any)), at(priya.get(site), "others")}, []any{2, nil})
	w.expect("and it stands alone", []any{len(at(priya.get(first), "parts").([]any)), at(priya.get(first), "others"), at(priya.get(first), "joins")}, []any{1, nil, nil})
	ref := func(path string) obj {
		return obj{"id": json.RawMessage(path[len("/api/invoices/"):]), "revision": at(priya.get(path), "revision")}
	}
	for into, from := range map[string]string{first: site, site: first} {
		priya.call("POST", into+"/combine", obj{"revision": at(priya.get(into), "revision"), "drafts": []obj{ref(from)}}, 422)
	}
	priya.call("PUT", first+"/options", obj{"joins": true}, 422)

	// A discount on it changes what is paid, not the hours.
	priya.call("PUT", first+"/draft", obj{"revision": 0, "lines": []obj{{"kind": "discount", "description": "Thank you", "amountPence": 100_00}}}, 204)
	w.expect("less to pay", at(priya.get(first), "subtotalPence"), 3900_00)
	priya.call("POST", first+"/issue", obj{"revision": 1}, 204)
	priya.call("PUT", first+"/status", obj{"status": "void"}, 204)
	w.expect("it is topped up again, not drafted again", at(priya.get(first), "canRedraft"), nil)
	priya.call("POST", first+"/redraft", nil, 409)
	w.expect("nor is it waiting at month end", at(priya.get("/api/month-end"), "uninvoiced"), []any{})
}

// Hours that expired were not used, and are gone.
func TestAlertsAfterHoursExpire(t *testing.T) {
	w := newWorld(t, "2026-01-05")
	priya := w.admin()
	agreement, project := prepaid(priya, obj{"minutes": 600, "months": 3})
	page, client := "/api/agreements/"+agreement, clientOf(priya, agreement)
	priya.change(client, nil)
	smtp := priya.mail(obj{"staffAlerts": true, "clientAlerts": true})
	send := func() []smtptest.Message {
		t.Helper()
		return append(w.wait(6*time.Minute, smtp), w.wait(16*time.Minute, smtp)...)
	}
	w.travel("2026-03-02")
	priya.call("POST", page+"/top-ups", obj{"minutes": 600, "pricePence": 0, "from": "2026-03-02", "latest": at(priya.get(page), "prepaid", "latest")}, 204)
	send() // that the first will expire
	w.travel("2026-04-01")
	w.expect("expiring says nothing", len(send()), 0)
	priya.call("POST", "/api/time", entry(project, "2026-04-01", 570), 200)
	got := send()
	w.expect("95% of what is left", subjects(got), []string{"Harbour, Support: 95% of hours used"})
	if !strings.Contains(got[0].Text, "9 hours 30 minutes of 10 hours") || !strings.Contains(got[0].Text, "Expired unused: 10 hours") {
		t.Errorf("the letter: %s", got[0].Text)
	}
	w.expect("staff tell the client", at(priya.get("/api/clients/"+client), "alerts"), []any{})
	priya.call("POST", "/api/time", entry(project, "2026-04-01", 150), 200)
	w.expect("over", subjects(send()), []string{"Harbour, Support: 2 hours over"})

	// Another from the same day is a new period too.
	for _, minutes := range []int{60, 1200} {
		priya.call("POST", page+"/top-ups", obj{"minutes": minutes, "pricePence": 0, "from": "2026-04-01", "latest": at(priya.get(page), "prepaid", "latest")}, 204)
	}
	w.expect("neither is time", len(send()), 0)
	priya.call("POST", "/api/time", entry(project, "2026-04-01", 900), 200)
	w.expect("27 hours of 31", subjects(send()), []string{"Harbour, Support: 87% of hours used"})

	// It is over on the day it ends.
	priya.call("PUT", page+"/end", obj{"end": "2026-04-10"}, 204)
	w.expect("no later than the end", at(priya.get(page), "prepaid", "blocks", 0, "until"), "2026-04-10")
	w.travel("2026-04-11")
	w.expect("not among current hours", priya.get("/api/balances"), []any{})
	w.expect("but on its own page", at(priya.get(page), "balance", "usedMinutes") != nil, true)
}

// An alert whose email is held up has not gone, so it can still be stopped.
func TestStoppingAnAlertHeldUp(t *testing.T) {
	w := newWorld(t, "2026-02-03")
	priya := w.admin()
	agreement, project := harbour(priya, nil)
	client := clientOf(priya, agreement)
	priya.change(client, nil)
	smtp := priya.mail(obj{"staffAlerts": true, "clientAlerts": true})
	priya.call("POST", "/api/time", entry(project, "2026-02-02", 1380), 200)
	w.wait(6*time.Minute, smtp)
	w.wait(16*time.Minute, smtp)
	smtp.Answer("AUTH", "451 4.3.0 Later")
	smtp.Answer("MAIL", "451 4.3.0 Later")
	w.travel("2026-02-05")
	w.expect("held up", len(w.deliver(smtp)), 0)
	pending := at(priya.get("/api/clients/"+client), "alerts")
	w.expect("still listed", []any{len(pending.([]any)), at(pending, 0, "usedMinutes"), at(pending, 0, "allowedMinutes")}, []any{1, 1380, 1800})
	priya.call("DELETE", "/api/alerts/"+str(at(pending, 0, "id")), nil, 204)
	w.expect("no longer", at(priya.get("/api/clients/"+client), "alerts"), []any{})
	smtp.Answer("AUTH", "")
	smtp.Answer("MAIL", "")
	w.expect("stopped", len(w.wait(3*time.Hour, smtp)), 0)
}

// Neither a change of terms nor reopening a month is time.
func TestAlertsAreAboutTime(t *testing.T) {
	w := newWorld(t, "2026-02-03")
	priya := w.admin()
	agreement, project := harbour(priya, obj{"kind": "monthly"})
	client, page := clientOf(priya, agreement), "/api/agreements/"+agreement
	priya.change(client, nil)
	smtp := priya.mail(obj{"staffAlerts": true, "clientAlerts": true})
	send := func() []string {
		t.Helper()
		out := subjects(w.wait(6*time.Minute, smtp))
		return append(out, subjects(w.wait(16*time.Minute, smtp))...)
	}
	priya.call("POST", "/api/time", entry(project, "2026-02-02", 480), 200)
	w.expect("staff", send(), []string{"Harbour, Support: 80% of hours used"})
	w.expect("the client is next", len(at(priya.get("/api/clients/"+client), "alerts").([]any)), 1)
	priya.call("PUT", page+"/allowance", obj{"month": "2026-02", "minutes": 300}, 204)
	w.expect("not with the new figures", at(priya.get("/api/clients/"+client), "alerts"), []any{})
	w.travel("2026-02-05")
	w.expect("terms", send(), []string{})

	// A month that was closed over its hours before this version came.
	priya.call("POST", "/api/time", entry(project, "2026-01-20", 900), 200)
	send()
	priya.call("POST", page+"/close", closing("2026-01", 900, 300), 200)
	if _, err := w.pool.Exec(t.Context(), "DELETE FROM emails; DELETE FROM hour_alerts"); err != nil {
		t.Fatal(err)
	}
	send()
	priya.call("POST", page+"/reopen", nil, 204)
	w.expect("reopened", send(), []string{})

	// What the portal hides stays hidden when the portal goes off.
	priya.call("PUT", "/api/clients/"+client+"/portal", obj{"enabled": true, "view": view(obj{"hoursLeft": false})}, 204)
	priya.call("PUT", "/api/clients/"+client+"/portal", obj{"enabled": false, "view": view(obj{"hoursLeft": false})}, 204)
	w.expect("hidden", at(priya.get("/api/clients/"+client), "alertState"), "hidden")
	w.expect("counted", at(priya.get("/api/email"), "hidden"), 1)
	preview := priya.call("POST", "/api/email/alerts", obj{"note": "Call us."}, 200)
	w.expect("what they say", at(preview, 0, "subject"), "Support: 90% of your hours used")
	if !strings.Contains(at(preview, 1, "text").(string), "Call us.") {
		t.Error("the preview leaves out the note")
	}
}

func TestPrepaidExpiryInThePortal(t *testing.T) {
	w := newWorld(t, "2026-03-11")
	priya := w.admin()
	agreement, project := prepaid(priya, obj{"minutes": 600, "months": 3}) // from 1 January to 31 March
	client := clientOf(priya, agreement)
	priya.call("POST", "/api/time", entry(project, "2026-03-03", 600), 200)
	rhea := priya.contact(client, "rhea@harbour.example")
	priya.call("PUT", "/api/clients/"+client+"/portal", obj{"enabled": true, "view": view(obj{"openMonths": false})}, 204)
	w.travel("2026-04-15")
	w.expect("used in time", at(rhea.get("/api/portal/home"), "hours", 0, "usedMinutes"), 600)
	w.travel("2026-03-20")
	hours := at(rhea.get("/api/portal/home"), "hours", 0)
	w.expect("as at the end of February", []any{at(hours, "allowedMinutes"), at(hours, "usedMinutes")}, []any{600, 0})
}

// Time dated ahead has not been used yet.
func TestAlertsWaitForTheDay(t *testing.T) {
	w := newWorld(t, "2026-02-03")
	priya := w.admin()
	_, project := harbour(priya, nil) // 30 hours, January to March
	smtp := priya.mail(obj{"staffAlerts": true})
	send := func() []string {
		t.Helper()
		out := subjects(w.wait(6*time.Minute, smtp))
		return append(out, subjects(w.wait(16*time.Minute, smtp))...)
	}
	send()
	priya.call("POST", "/api/time", entry(project, "2026-03-20", 1440), 200)
	w.expect("not yet", send(), []string{})
	w.travel("2026-03-20")
	w.expect("on the day", send(), []string{"Harbour, Support: 80% of hours used"})
}

// Prepaid hours show it at once, but tell nobody until then either.
func TestPrepaidAlertsWaitForTheDay(t *testing.T) {
	w := newWorld(t, "2026-02-03")
	priya := w.admin()
	agreement, project := prepaid(priya, nil) // 50 hours
	smtp := priya.mail(obj{"staffAlerts": true})
	send := func() []string {
		t.Helper()
		out := subjects(w.wait(6*time.Minute, smtp))
		return append(out, subjects(w.wait(16*time.Minute, smtp))...)
	}
	send()
	priya.call("POST", "/api/time", entry(project, "2026-02-10", 1200), 200)
	priya.call("POST", "/api/time", entry(project, "2026-02-10", 1200), 200)
	w.expect("counted", at(priya.get("/api/agreements/"+agreement), "balance", "usedMinutes"), 2400)
	w.expect("not yet", send(), []string{})
	w.travel("2026-02-10")
	w.expect("on the day", send(), []string{"Harbour, Support: 80% of hours used"})
}

// What a later top-up has to pay off is not news on the day it begins.
func TestATopUpThatBeginsLater(t *testing.T) {
	w := newWorld(t, "2026-02-03")
	priya := w.admin()
	agreement, project := prepaid(priya, nil)
	page := "/api/agreements/" + agreement
	smtp := priya.mail(obj{"staffAlerts": true})
	for _, day := range []string{"2026-01-20", "2026-01-21", "2026-01-22", "2026-01-23"} {
		priya.call("POST", "/api/time", entry(project, day, 1350), 200) // 90 hours in all
	}
	w.wait(6*time.Minute, smtp)
	w.expect("over", len(w.wait(16*time.Minute, smtp)), 1)
	next := obj{"minutes": 3000, "pricePence": 0, "from": "2026-02-09", "latest": at(priya.get(page), "prepaid", "latest")}
	priya.call("POST", page+"/top-ups", next, 204)
	w.travel("2026-02-09")
	w.wait(6*time.Minute, smtp)
	w.expect("80% of it went at once", len(w.wait(16*time.Minute, smtp)), 0)
	priya.call("POST", "/api/time", entry(project, "2026-02-09", 360), 200)
	w.wait(6*time.Minute, smtp)
	w.expect("but more time counts", subjects(w.wait(16*time.Minute, smtp)), []string{"Harbour, Support: 92% of hours used"})

	// One dated before it is a new start all the same.
	next["from"], next["latest"] = "2026-02-05", at(priya.get(page), "prepaid", "latest")
	priya.call("POST", page+"/top-ups", next, 204)
	priya.call("POST", "/api/time", entry(project, "2026-02-09", 1380), 200)
	priya.call("POST", "/api/time", entry(project, "2026-02-09", 1020), 200)
	w.wait(6*time.Minute, smtp)
	w.expect("again", subjects(w.wait(16*time.Minute, smtp)), []string{"Harbour, Support: 76% of hours used"})

	next["from"], next["latest"] = "9999-12-01", at(priya.get(page), "prepaid", "latest")
	priya.call("POST", page+"/top-ups", next, 422)
	next["from"], next["months"] = "2026-08-31", 3
	priya.call("POST", page+"/top-ups", next, 204)
	w.expect("three months", at(priya.get(page), "prepaid", "blocks", 0, "until"), "2026-11-30")
	w.expect("as chosen", at(priya.get(page), "prepaid", "blocks", 0, "months"), 3)
}

// An alert that a higher one overtakes while the mail server is down is not
// sent beside it.
func TestAnAlertOvertakenInTheQueue(t *testing.T) {
	w := newWorld(t, "2026-02-03")
	priya := w.admin()
	_, project := harbour(priya, nil)
	smtp := priya.mail(obj{"staffAlerts": true})
	smtp.Answer("MAIL", "451 4.3.0 Later")
	priya.call("POST", "/api/time", entry(project, "2026-02-02", 1380), 200)
	w.wait(6*time.Minute, smtp)
	w.wait(16*time.Minute, smtp)
	priya.call("POST", "/api/time", entry(project, "2026-02-03", 300), 200)
	w.wait(6*time.Minute, smtp)
	w.wait(16*time.Minute, smtp)
	// If that was a slip, the first is still due.
	extra := priya.add("/api/time", entry(project, "2026-02-03", 300))
	w.wait(6*time.Minute, smtp)
	priya.call("DELETE", "/api/time/"+extra, nil, 204)
	w.wait(6*time.Minute, smtp)
	w.wait(16*time.Minute, smtp)
	smtp.Answer("MAIL", "")
	w.expect("one", subjects(w.wait(3*time.Hour, smtp)), []string{"Harbour, Support: 93% of hours used"})
}

// An agreement that took over from another can be undone while it is unused,
// and until then the two never run at once.
func TestReplacingAnAgreement(t *testing.T) {
	w := newWorld(t, "2026-02-03")
	priya := w.admin()
	agreement, project := harbour(priya, obj{"kind": "monthly"})
	client, page := clientOf(priya, agreement), "/api/agreements/"+agreement
	next := obj{
		"clientId": json.RawMessage(client), "name": "Support 2", "kind": "retainer", "start": "2026-03-01",
		"terms": obj{"monthlyFeePence": 1000_00}, "replaces": json.RawMessage(agreement),
	}
	owner := func() string { return str(at(priya.get("/api/projects"), 0, "agreementId")) }
	priya.call("PUT", page+"/end", obj{"end": "2026-06-30"}, 204)
	added := priya.add("/api/agreements", next)
	priya.call("POST", "/api/agreements", next, 409) // twice
	w.expect("one new one", len(priya.get("/api/agreements").([]any)), 2)
	w.expect("not a worry", at(priya.get("/api/clients/"+client), "flags"), []string{"quiet"})
	w.expect("what it took over from", at(priya.get("/api/agreements/"+added), "replaces"), "Support")
	priya.call("PUT", page+"/end", obj{"end": nil}, 409)
	priya.call("PUT", page+"/end", obj{"end": "2026-03-01"}, 409)
	priya.call("PUT", page+"/end", obj{"end": "2026-02-20"}, 204)
	w.expect("moved", owner(), added)
	priya.call("DELETE", "/api/agreements/"+added, nil, 204)
	w.expect("as before", []any{at(priya.get(page), "end"), owner()}, []any{"2026-06-30", agreement})

	if log := str(priya.get("/api/activity")); !strings.Contains(log, "Moved 1 project back from Harbour, Support 2 to Support") {
		t.Errorf("the log does not say so: %s", log)
	}

	// One that is between two others cannot go, or both of those would run.
	priya.call("POST", "/api/time", entry(project, "2026-02-02", 660), 200)
	w.expect("what ending it settles", priya.get(page+"/ending?on=2026-02-28"), obj{"billedMinutes": 60, "amountPence": 100_00, "absorbedMinutes": 0, "expiredMinutes": 0})
	w.expect("sooner", at(priya.get(page+"/ending?on=2026-02-14"), "billedMinutes"), 360)
	priya.call("GET", page+"/ending?on=2025-02-14", nil, 422)
	middle := priya.add("/api/agreements", next)
	last := priya.add("/api/agreements", obj{
		"clientId": json.RawMessage(client), "name": "Support 3", "kind": "retainer", "start": "2026-04-01",
		"terms": obj{"monthlyFeePence": 1000_00}, "replaces": json.RawMessage(middle),
	})
	priya.call("DELETE", "/api/agreements/"+middle, nil, 409)
	w.expect("which it says", at(priya.get("/api/agreements/"+middle), "replacedBy", "name"), "Support 3")
	priya.call("DELETE", "/api/agreements/"+last, nil, 204)
	priya.call("DELETE", "/api/agreements/"+middle, nil, 204)
	w.expect("back to the first", []any{at(priya.get(page), "end"), owner()}, []any{"2026-06-30", agreement})

	// An end date of its own is left alone.
	priya.call("PUT", page+"/end", obj{"end": "2026-02-10"}, 204)
	added = priya.add("/api/agreements", next)
	priya.call("PUT", page+"/end", obj{"end": "2026-02-20"}, 204)
	priya.call("DELETE", "/api/agreements/"+added, nil, 204)
	w.expect("its own end", at(priya.get(page), "end"), "2026-02-20")
	priya.call("PUT", page+"/end", obj{"end": nil}, 204)

	// Once it has been used, it stays.
	added = priya.add("/api/agreements", next)
	priya.call("POST", "/api/time", entry(project, "2026-03-02", 60), 200)
	priya.call("DELETE", "/api/agreements/"+added, nil, 409)
	w.expect("still there", []any{at(priya.get(page), "end"), owner()}, []any{"2026-02-28", added})
}

// Late time that counts in a later month comes back when the months are open
// again and the agreement ends sooner.
func TestEndingBeforeLateTimeCounts(t *testing.T) {
	w := newWorld(t, "2026-03-03")
	priya := w.admin()
	agreement, project := harbour(priya, obj{"kind": "monthly"})
	page := "/api/agreements/" + agreement
	priya.call("POST", page+"/close", closing("2026-01", 0, -600), 200)
	priya.call("POST", page+"/close", closing("2026-02", 0, -600), 200)
	priya.call("POST", "/api/time", entry(project, "2026-01-10", 60), 200) // in March
	priya.call("POST", page+"/reopen", nil, 204)
	priya.call("POST", page+"/reopen", nil, 204)
	priya.call("PUT", page+"/end", obj{"end": "2026-01-31"}, 204)
	w.expect("in January", at(priya.get(page), "windows", 0, "months", 0, "usedMinutes"), 60)
}

// The draft of a top-up says when its hours really end.
func TestATopUpWhenTheAgreementEnds(t *testing.T) {
	w := newWorld(t, "2026-02-03")
	priya := w.admin()
	agreement, project := prepaid(priya, obj{"months": 12})
	page := "/api/agreements/" + agreement
	invoice := "/api/invoices/" + str(at(priya.get(page), "prepaid", "blocks", 0, "invoice", "id"))
	line := func() any { return at(priya.get(invoice), "lines", 0, "description") }
	priya.call("PUT", page+"/end", obj{"end": "2026-02-20"}, 204)
	w.expect("sooner", line(), "50 hours of Support, to use by 20 February 2026")
	priya.call("POST", invoice+"/issue", obj{"revision": 0}, 409) // whoever looked at it before
	priya.call("PUT", page+"/end", obj{"end": nil}, 204)
	w.expect("as before", line(), "50 hours of Support, to use by 31 December 2026")
	priya.call("POST", invoice+"/issue", obj{"revision": at(priya.get(invoice), "revision")}, 204)
	priya.call("PUT", page+"/end", obj{"end": "2026-02-20"}, 204)
	w.expect("not once it is issued", line(), "50 hours of Support, to use by 31 December 2026")

	// Hours to be paid for after the end were never there to use.
	priya.call("POST", "/api/time", entry(project, "2026-02-02", 1440), 200)
	priya.call("POST", "/api/time", entry(project, "2026-02-03", 1440), 200)
	priya.call("POST", "/api/time", entry(project, "2026-02-04", 1440), 200)
	w.travel("2026-02-25")
	priya.call("POST", page+"/top-ups", obj{"minutes": 1320, "pricePence": 100_00, "from": "2026-02-20", "latest": at(priya.get(page), "prepaid", "latest")}, 204)
	invoice = "/api/invoices/" + str(at(priya.get(page), "prepaid", "blocks", 0, "invoice", "id"))
	w.expect("no date", line(), "22 hours of Support")
}

// Hours that have expired are gone from the portal too, even if it shows only
// finished months.
func TestExpiredHoursLeaveThePortal(t *testing.T) {
	w := newWorld(t, "2026-03-11")
	priya := w.admin()
	agreement, project := prepaid(priya, obj{"minutes": 600, "months": 3})
	client := clientOf(priya, agreement)
	priya.call("POST", "/api/time", entry(project, "2026-03-03", 240), 200)
	rhea := priya.contact(client, "rhea@harbour.example")
	priya.call("PUT", "/api/clients/"+client+"/portal", obj{"enabled": true, "view": view(obj{"openMonths": false})}, 204)
	w.travel("2026-04-15")
	hours := at(rhea.get("/api/portal/home"), "hours", 0)
	w.expect("none left", []any{at(hours, "allowedMinutes"), at(hours, "usedMinutes"), at(hours, "expires")}, []any{240, 240, nil})
	w.expect("staff see a client with none", []any{at(priya.get("/api/clients/"+client), "limited"), flags(priya, client)}, []any{true, []string{"near", "quiet"}})
}

// A replay says what it leaves out.
func TestOtherTermsAndDiscounts(t *testing.T) {
	w := newWorld(t, "2026-04-02")
	d := w.admin().desk(nil)
	support := d.retainer("Support", 1000_00)
	out := d.call("POST", "/api/agreements/"+support+"/replay", obj{}, 200)
	w.expect("nothing closed", []any{at(out, "closed"), at(out, "discountsPence")}, []any{nil, 0})
	invoice := d.close(support, "2026-01")
	d.edit(invoice, 204, "", off("Thank you", 200_00))
	out = d.call("POST", "/api/agreements/"+support+"/replay", obj{}, 200)
	w.expect("closed", []any{at(out, "closed"), at(out, "discountsPence"), at(out, "charged")}, []any{"2026-01", 200_00, nil})
}
