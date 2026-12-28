package httpapi

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/morganzwest/hoursettle/internal/smtptest"
)

// Time that arrives many lines at once, from a file or by a key.

func timeFile(lines ...string) string {
	return "Date,Person,Client,Project,Hours,Description\n" + strings.Join(lines, "\n") + "\n"
}

// alerts returns the subjects of everything sent in the next half an hour.
func (w *world) alerts(smtp *smtptest.Server) []string {
	w.t.Helper()
	out := subjects(w.wait(6*time.Minute, smtp))
	return append(out, subjects(w.wait(16*time.Minute, smtp))...)
}

func TestOldTimeSendsNoPileOfAlerts(t *testing.T) {
	t.Parallel()
	for _, how := range []string{"file", "key"} {
		t.Run(how, func(t *testing.T) {
			w := newWorld(t, "2026-04-15")
			priya := w.admin()
			timer := priya.key("Timer", "time:change")
			_, project := harbour(priya, obj{"kind": "monthly", "windowMonths": 1}) // 10 hours a month
			smtp := priya.mail(obj{"staffAlerts": true, "clientAlerts": true})
			w.alerts(smtp)
			add := func(days map[string]int) {
				t.Helper()
				if how == "file" {
					lines := []string{}
					for day, minutes := range days {
						lines = append(lines, fmt.Sprintf("%s,Priya,Harbour,Website,%d:%02d,Work", day, minutes/60, minutes%60))
					}
					priya.saveFile("time", timeFile(lines...), "")
					return
				}
				for day, minutes := range days {
					timer.call("POST", "/v1/time", obj{"personId": priya.id, "projectId": json.RawMessage(project), "date": day, "minutes": minutes, "description": "Work"}, 200)
				}
			}
			add(map[string]int{"2026-01-06": 480, "2026-02-04": 560, "2026-03-04": 900, "2026-04-02": 60})
			w.expect("periods that are over", w.alerts(smtp), []string{})
			add(map[string]int{"2026-01-07": 300, "2026-04-03": 490})
			w.expect("the one that is not", w.alerts(smtp), []string{"Harbour, Support: 91% of hours used"})

			// By hand, late time is still worth hearing about.
			priya.call("POST", "/api/time", entry(project, "2026-02-05", 60), 200)
			w.expect("by hand", w.alerts(smtp), []string{"Harbour, Support: 20 minutes over"})
		})
	}
}

func TestOldTimeUsesPrepaidHours(t *testing.T) {
	w := newWorld(t, "2026-04-15")
	priya := w.admin()
	reader, timer, hours := priya.key("Reader", "invoices"), priya.key("Timer", "time:change"), priya.key("Hours", "time")
	payments := priya.key("Payments", "invoices", "invoices:change")
	agreement, project := prepaid(priya, obj{"months": 12}) // 50 hours
	page := "/api/agreements/" + agreement
	smtp := priya.mail(obj{"staffAlerts": true})
	w.alerts(smtp)
	left := func() any { return at(reader.get("/v1/agreements"), "agreements", 0, "prepaid", "leftMinutes") }
	w.expect("left", left(), 3000)

	file := timeFile("06/01/2026,Priya,Harbour,Website,20,One", "04/02/2026,Priya,Harbour,Website,20,Two", "04/03/2026,Priya,Harbour,Website,4,Three", "05/03/2026,Priya,Harbour,Website,4,Four")
	w.expect("will use", at(priya.upload("time", file, "", 200), "willBill"), []obj{{"id": json.RawMessage(agreement), "agreement": "Harbour, Support", "from": "2026-01", "to": "2026-03", "minutes": 2880, "prepaid": true}})
	priya.saveFile("time", file, "")
	w.expect("used", left(), 120)
	w.expect("by month", at(priya.get(page), "prepaid", "months", 2, "usedMinutes"), 1200)
	w.expect("how long they last", at(priya.get(page), "balance", "forecast", "state"), "lasts")
	w.expect("one alert", w.alerts(smtp), []string{"Harbour, Support: 96% of hours used"})

	timer.call("POST", "/v1/time", obj{"personId": priya.id, "projectId": json.RawMessage(project), "date": "2026-03-05", "minutes": 180, "description": "Work"}, 200)
	w.expect("over", left(), -60)
	w.expect("another", w.alerts(smtp), []string{"Harbour, Support: 1 hour over"})

	latest := at(priya.get("/api/imports"), 0, "id")
	priya.call("DELETE", "/api/imports/"+str(latest), nil, 204)
	w.expect("undone", left(), 2820)

	// What the API says about it.
	invoice := at(reader.get("/v1/agreements"), "agreements", 0, "prepaid", "topUps", 0, "invoiceId")
	w.expect("agreement", at(reader.get("/v1/agreements"), "agreements", 0), obj{
		"id": json.RawMessage(agreement), "clientId": at(reader.get("/v1/agreements"), "agreements", 0, "clientId"), "name": "Support", "kind": "prepaid",
		"start": "2026-01-01", "end": nil, "lastClosedMonth": nil, "invoicedFromMonth": nil, "fixedFeePence": nil, "terms": []any{},
		"prepaid": obj{"leftMinutes": 2820, "topUps": []obj{{"from": "2026-01-01", "until": "2026-12-31", "minutes": 3000, "leftMinutes": 2820, "pricePence": 4000_00, "invoiceId": invoice}}},
	})
	w.expect("invoice", at(reader.get("/v1/invoices/"+str(invoice)), "for"), []obj{{"agreementId": json.RawMessage(agreement), "month": nil, "topUpMinutes": 3000}})
	noMoney(t, "time by key", hours.get("/v1/time?from=2026-01-01&to=2026-12-31"))

	// A key that voids the invoice takes the hours back, and nobody is emailed.
	priya.call("POST", "/api/invoices/"+str(invoice)+"/issue", obj{"revision": 0}, 204)
	payments.call("PUT", "/v1/invoices/"+str(invoice)+"/status", obj{"status": "void"}, 204)
	w.expect("taken back", at(reader.get("/v1/agreements"), "agreements", 0, "prepaid"), obj{"leftMinutes": -180, "topUps": []any{}})
	w.expect("nobody is told", w.alerts(smtp), []string{})
}

// Old time is for the agreement there was then.
func TestOldTimeAndReplacedAgreements(t *testing.T) {
	w, r := hooked(t, "2026-04-15")
	priya := w.admin()
	old, project := harbour(priya, obj{"kind": "monthly", "windowMonths": 1})
	priya.call("POST", "/api/webhooks", obj{"url": r.URL, "events": []string{"project.changed"}}, 200)
	added := priya.add("/api/agreements", obj{
		"clientId": json.RawMessage(clientOf(priya, old)), "name": "Support", "kind": "prepaid", "start": "2026-04-01",
		"terms": obj{}, "block": obj{"minutes": 3000, "pricePence": 0}, "replaces": json.RawMessage(old),
	})
	w.work()
	if _, sent := r.take(); len(sent) != 1 || !strings.Contains(sent[0], `"projectId":`+project) {
		t.Errorf("the project has moved, but this was sent: %s", sent)
	}
	priya.saveFile("time", timeFile("31/03/2026,Priya,Harbour,Website,2,Before", "01/04/2026,Priya,Harbour,Website,3,After"), "")
	w.expect("old", at(priya.get("/api/agreements/"+old), "windows", 0, "months", 0, "usedMinutes"), 120)
	w.expect("new", at(priya.get("/api/agreements/"+added), "balance", "usedMinutes"), 180)

	// A file of projects means the one that took over.
	priya.saveFile("projects", "Client,Project,Agreement\nHarbour,App,Support\n", "")
	for _, p := range priya.get("/api/projects").([]any) {
		w.expect(str(at(p, "name")), str(at(p, "agreementId")), added)
	}
}

// A top-up goes to the accounts like any invoice. Its hours are only taken back
// once it is void there.
func TestTopUpsInTheAccounts(t *testing.T) {
	eachService(t, "2026-04-02", func(o *office) {
		o.there.AddContact("Harbour", "")
		o.ready()
		agreement, _ := prepaid(o.priya, nil)
		page := "/api/agreements/" + agreement
		left := func() any { return at(o.priya.get(page), "balance", "allowedMinutes") }
		invoice := str(at(o.priya.get(page), "prepaid", "blocks", 0, "invoice", "id"))
		o.priya.call("POST", "/api/invoices/"+invoice+"/issue", obj{"revision": 0}, 204)
		o.work()
		o.state("sent", invoice, "issued sent unpaid")
		there := o.there.Invoices()[0]
		o.expect("total", there.Total, 4800_00)
		if !strings.Contains(fmt.Sprint(there.Lines), "50 hours of Support") {
			t.Errorf("it does not say what it is for: %v", there.Lines)
		}

		o.there.Shut(true)
		o.mark(invoice, "void", 409)
		o.there.Shut(false)
		o.expect("not void there, so not here", left(), 3000)
		o.mark(invoice, "void", 204)
		o.state("void in both", invoice, "void sent void")
		if after := o.priya.get(page); at(after, "prepaid", "blocks", 0, "leftMinutes") != float64(0) {
			t.Errorf("the hours are still there: %s", str(after))
		}
	})
}

// A key could otherwise have a client's hours sent to an address of its own.
func TestAKeyCannotRedirectAlerts(t *testing.T) {
	w := newWorld(t, "2026-02-03")
	priya := w.admin()
	k := priya.key("Contacts", "clients:change")
	agreement, project := harbour(priya, obj{"kind": "monthly"})
	client := clientOf(priya, agreement)
	page := "/api/clients/" + client
	priya.change(client, obj{"contactEmail": "rosa@harbour.example"})
	smtp := priya.mail(obj{"staffAlerts": false, "clientAlerts": true})
	w.alerts(smtp)
	priya.call("POST", "/api/time", entry(project, "2026-02-03", 560), 200)
	w.alerts(smtp)
	w.expect("on its way", len(at(priya.get(page), "alerts").([]any)), 1)
	k.call("PATCH", "/v1/clients/"+client, obj{"contactName": "Rosa"}, 204)
	w.expect("still", len(at(priya.get(page), "alerts").([]any)), 1)
	k.call("PATCH", "/v1/clients/"+client, obj{"contactEmail": "somebody@else.example"}, 204)
	w.expect("paused", at(priya.get(page), "alertsPaused"), true)
	w.travel("2026-02-05")
	w.expect("nothing went", w.alerts(smtp), []string{})

	// Nor by giving an address to a client who has only one for invoices.
	priya.change(client, obj{"contactEmail": "", "invoiceEmail": "accounts@harbour.example", "alertsPaused": false})
	k.call("PATCH", "/v1/clients/"+client, obj{"contactEmail": "somebody@else.example"}, 204)
	w.expect("paused again", at(priya.get(page), "alertsPaused"), true)
}

// What was billed already is the hours that a client bought, so they are used
// up by old time whichever day is chosen.
func TestBilledAlreadyAndPrepaidHours(t *testing.T) {
	w := newWorld(t, "2026-04-15")
	priya := w.admin()
	agreement, _ := prepaid(priya, nil)
	other := priya.add("/api/clients", obj{"name": "Northfold"})
	harbour2(priya, other)
	file := timeFile("04/02/2026,Priya,Harbour,Website,20,One", "04/02/2026,Priya,Northfold,Website,5,Two")
	out := priya.saveFile("time", file, "billedTo=2026-03-31")
	w.expect("uses them up", at(out, "willBill"), []obj{{"id": json.RawMessage(agreement), "agreement": "Harbour, Support", "from": "2026-02", "to": "2026-02", "minutes": 1200, "prepaid": true}})
	w.expect("used", at(priya.get("/api/agreements/"+agreement), "balance", "usedMinutes"), 1200)
	billable := map[string]any{}
	for _, e := range priya.times("2026-02-01", "2026-02-28") {
		billable[at(e, "clientName").(string)] = at(e, "billable")
	}
	w.expect("billable", billable, obj{"Harbour": true, "Northfold": false})
}

// Projects go on whichever agreement took over.
func TestProjectsFollowAReplacement(t *testing.T) {
	w := newWorld(t, "2026-02-16")
	priya := w.admin()
	old, project := harbour(priya, obj{"kind": "monthly"})
	client := json.RawMessage(clientOf(priya, old))
	next := obj{
		"clientId": client, "name": "Support 2027", "kind": "prepaid", "start": "2026-03-01", "terms": obj{},
		"block": obj{"minutes": 3000, "pricePence": 1000_00}, "replaces": json.RawMessage(old),
	}
	added := priya.add("/api/agreements", next)
	on := func(project string) string {
		for _, p := range priya.get("/api/projects").([]any) {
			if str(at(p, "id")) == project || at(p, "name") == project {
				return str(at(p, "agreementId"))
			}
		}
		return ""
	}
	app := priya.add("/api/projects", obj{"name": "App", "clientId": client, "agreementId": json.RawMessage(old)})
	w.expect("typed in", on(app), added)
	priya.saveFile("projects", "Client,Project,Agreement\nHarbour,Imported,Support\n", "")
	w.expect("imported by the old name", on("Imported"), added)
	priya.call("POST", "/api/time", entry(app, "2026-02-16", 60), 200)
	w.expect("time before it is for the old one", at(priya.get("/api/agreements/"+old), "usedMinutes"), 60)

	// Its draft invoice does not keep it from being undone.
	w.expect("drafted", len(priya.get("/api/invoices").([]any)), 1)
	priya.call("DELETE", "/api/agreements/"+added, nil, 204)
	w.expect("no draft", len(priya.get("/api/invoices").([]any)), 0)
	w.expect("back", on(project), old)

	// Once it is invoiced, it stays, and says what to do.
	added = priya.add("/api/agreements", next)
	invoice := "/api/invoices/" + str(at(priya.get("/api/agreements/"+added), "prepaid", "blocks", 0, "invoice", "id"))
	priya.call("POST", invoice+"/issue", obj{"revision": 0}, 204)
	priya.call("PUT", invoice+"/status", obj{"status": "void"}, 204)
	if text := str(priya.call("DELETE", "/api/agreements/"+added, nil, 409)); !strings.Contains(text, "add an agreement like the one before") {
		t.Errorf("got %s", text)
	}
}

// Time logged after a later top-up was added is not news when that begins.
func TestTimeBeforeALaterTopUpBegins(t *testing.T) {
	w := newWorld(t, "2026-02-03")
	priya := w.admin()
	agreement, project := prepaid(priya, obj{"minutes": 600, "pricePence": 0})
	page := "/api/agreements/" + agreement
	smtp := priya.mail(obj{"staffAlerts": true})
	w.alerts(smtp)
	priya.call("POST", page+"/top-ups", obj{"minutes": 600, "pricePence": 0, "from": "2026-02-09", "latest": at(priya.get(page), "prepaid", "latest")}, 204)
	priya.call("POST", "/api/time", entry(project, "2026-02-03", 1100), 200)
	w.expect("over", w.alerts(smtp), []string{"Harbour, Support: 8 hours 20 minutes over"})
	w.travel("2026-02-09")
	w.expect("not when it begins", w.alerts(smtp), []string{})
}

// The hours of the agreement that is closest to its end are what matters.
func TestAClientWithSeveralAgreements(t *testing.T) {
	w := newWorld(t, "2026-02-03")
	priya := w.admin()
	agreement, project := prepaid(priya, obj{"minutes": 600})
	harbour2(priya, clientOf(priya, agreement)) // 30 hours
	priya.call("POST", "/api/time", entry(project, "2026-02-03", 720), 200)
	c := priya.get("/api/clients").([]any)[0]
	w.expect("over on one", []any{at(c, "usedMinutes"), at(c, "allowedMinutes"), at(c, "limits")}, []any{720, 600, 2})
}
