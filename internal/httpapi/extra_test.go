package httpapi

import (
	"encoding/json"
	"strings"
	"testing"
)

// asking is a request for extra hours in the quarter that begins in January.
func asking(hours int) obj {
	return obj{"month": "2026-01", "minutes": hours * 60, "message": "The checkout rebuild", "ratePence": 100_00}
}

// withPortal is harbour with somebody at the client.
func withPortal(manager *person, changes obj) (agreement, project, client string, rhea *person) {
	manager.w.t.Helper()
	agreement, project = harbour(manager, changes)
	client = str(at(manager.get("/api/agreements/"+agreement), "clientId"))
	return agreement, project, client, manager.contact(client, "rhea@example.com")
}

func TestAgreeingToExtraHours(t *testing.T) {
	w := newWorld(t, "2026-02-10")
	priya := w.admin()
	agreement, project := harbour(priya, nil)
	path := "/api/agreements/" + agreement
	client := str(at(priya.get(path), "clientId"))
	priya.add("/api/time", entry(project, "2026-01-05", 20*60))
	priya.add("/api/time", entry(project, "2026-01-06", 5*60))

	// Nobody can answer until somebody has joined the portal.
	w.expect("nobody to ask", at(priya.get(path+"/extra?month=2026-01"), "blocked"), "company")
	priya.call("POST", path+"/extra", asking(8), 409)
	rhea := priya.contact(client, "rhea@example.com")
	jo := priya.contact(client, "jo@example.com")
	ana := priya.contact(priya.add("/api/clients", obj{"name": "Northfold"}), "ana@example.com")

	quote := priya.get(path + "/extra?month=2026-01")
	w.expect("who can answer", len(at(quote, "to").([]any)), 2)
	w.expect("included in the whole quarter", at(quote, "includedMinutes"), 1800)
	w.expect("used", at(quote, "usedMinutes"), 1500)
	w.expect("rate", at(quote, "ratePence"), 100_00)

	for _, wrong := range []obj{{"minutes": 0}, {"minutes": 1000*60 + 1}, {"message": " "}, {"month": "2026-02"}, {"month": "2026-04"}} {
		in := asking(8)
		for k, v := range wrong {
			in[k] = v
		}
		priya.call("POST", path+"/extra", in, 422)
	}
	stale := asking(8)
	stale["ratePence"] = 90_00
	priya.call("POST", path+"/extra", stale, 409)

	id := priya.add(path+"/extra", asking(8))
	priya.call("POST", path+"/extra", asking(5), 409) // one at a time
	home := rhea.get("/api/portal/home")
	w.expect("request", at(home, "requests", 0, "status"), "waiting")
	w.expect("cost", at(home, "requests", 0, "costPence"), 800_00)
	w.expect("asked by", at(home, "requests", 0, "askedBy"), "Priya")

	// Only that client, and never staff who are looking at the portal.
	answer := "/api/portal/extra/" + id
	ana.call("POST", answer, obj{"agree": true}, 404)
	priya.call("POST", answer, obj{"agree": true}, 401)
	if strings.Contains(str(ana.get("/api/portal/home")), "checkout") {
		t.Error("another client can see the request")
	}
	rhea.call("POST", answer, obj{"note": "?"}, 400)
	rhea.call("POST", answer, obj{"agree": true, "note": "Fine."}, 204)
	said := jo.call("POST", answer, obj{"agree": false}, 409)
	w.expect("who was first", strings.HasPrefix(at(said, "error").(string), "Ana Voss already agreed to this on 10 February 2026 at 09:00"), true)
	priya.call("DELETE", "/api/extra/"+id, nil, 409)

	// The record outlives the person.
	contact := str(at(priya.get("/api/clients/"+client+"/portal"), "contacts", 0, "id"))
	priya.call("DELETE", "/api/contacts/"+contact, nil, 204)
	record := at(priya.get(path), "requests", 0)
	w.expect("status", at(record, "status"), "agreed")
	w.expect("who", at(record, "answeredBy"), "Ana Voss")
	w.expect("when", at(record, "endedAt"), "2026-02-10T09:00:00Z")
	w.expect("note", at(record, "note"), "Fine.")

	// Everyone with hours left sees what was agreed too, but not its price.
	balance := at(priya.get("/api/balances"), 0)
	w.expect("extra hours", at(balance, "extraMinutes"), 480)
	noMoney(t, "/api/balances", balance)

	// A second one adds to the first.
	priya.call("POST", "/api/clients/"+client+"/contacts", obj{"name": "Kit", "email": "kit@example.com"}, 200)
	w.expect("agreed already", at(priya.get(path+"/extra?month=2026-01"), "agreedMinutes"), 480)
	second := priya.add(path+"/extra", asking(5))
	priya.call("DELETE", "/api/extra/"+second, nil, 204)
	w.expect("withdrawn", at(priya.get(path), "requests", 0, "status"), "withdrawn")
	w.expect("both kept", len(at(priya.get(path), "requests").([]any)), 2)
	w.expect("log", strings.Contains(str(priya.get("/api/activity")), `"actor":"Ana Voss (Harbour)","area":"billing"`), true)
}

func TestAgreedHoursOnTheInvoice(t *testing.T) {
	w := newWorld(t, "2026-03-20")
	priya := w.admin()
	agreement, project, _, rhea := withPortal(priya, nil)
	path := "/api/agreements/" + agreement
	priya.add("/api/time", entry(project, "2026-01-05", 20*60))
	priya.add("/api/time", entry(project, "2026-01-06", 20*60)) // 10 over the quarter
	priya.call("POST", path+"/close", closing("2026-01", 2400, 1800), 200)
	priya.call("POST", path+"/close", closing("2026-02", 0, 1200), 200)
	id := priya.add(path+"/extra", asking(8))

	// The rate goes up for everything but what was agreed.
	priya.call("POST", path+"/terms", obj{"from": "2026-03-01", "monthlyFeePence": 1000_00, "allowanceMinutes": 600, "overageRatePence": 120_00}, 204)
	w.travel("2026-04-02")
	item := at(priya.get("/api/month-end"), "items", 0)
	w.expect("nobody has agreed yet", at(item, "window", "amountPence"), 1200_00)
	w.expect("the review shows it", at(item, "requests", 0, "status"), "waiting")

	// The answer comes while the manager looks at the old charge.
	in := closing("2026-03", 0, 600)
	in["amountPence"] = 1200_00
	rhea.call("POST", "/api/portal/extra/"+id, obj{"agree": true}, 204)
	priya.call("POST", path+"/close", in, 409)
	item = at(priya.get("/api/month-end"), "items", 0)
	w.expect("8 at the old rate", at(item, "window", "amountPence"), 1040_00)
	in["amountPence"] = 1040_00
	in["waiveMinutes"], in["reason"] = 60, "Goodwill"
	invoice := str(at(priya.call("POST", path+"/close", in, 200), "invoice", "id"))
	w.expect("lines", at(priya.get("/api/invoices/"+invoice), "lines"), []obj{
		{"amountPence": 1000_00, "description": "Monthly fee, March 2026"},
		{"amountPence": 800_00, "description": "8 extra hours, as you agreed, at £100.00 an hour"},
		{"amountPence": 120_00, "description": "1 hour over, besides those you agreed to, at £120.00 an hour"},
	})
	window := at(priya.get(path), "windows", 1)
	w.expect("amount in the history", at(window, "amountPence"), 920_00)
	w.expect("prices in the history", len(at(window, "parts").([]any)), 2)
	report := priya.get("/api/reports/agreements?from=2026-01-01&to=2026-03-31")
	w.expect("amount in the report", at(report, "extraPence"), 920_00)
	priya.call("POST", path+"/extra", asking(5), 409) // it is closed

	// Reopened, the agreement still counts.
	priya.call("POST", path+"/reopen", nil, 204)
	w.expect("after reopening", at(priya.get("/api/month-end"), "items", 0, "window", "amountPence"), 1040_00)
}

func TestRequestsNobodyAnswers(t *testing.T) {
	w := newWorld(t, "2026-04-02")
	priya := w.admin()
	agreement, project, client, rhea := withPortal(priya, obj{"kind": "monthly"})
	path := "/api/agreements/" + agreement
	for _, m := range []string{"2026-01", "2026-02"} {
		priya.call("POST", path+"/close", closing(m, 0, -600), 200)
	}
	priya.add("/api/time", entry(project, "2026-03-05", 12*60))
	in := asking(2)
	in["month"] = "2026-03"
	id := priya.add(path+"/extra", in)
	invoice := str(at(priya.call("POST", path+"/close", closing("2026-03", 720, 120), 200), "invoice", "id"))
	before := str(priya.get("/api/invoices/" + invoice))
	w.expect("closed first", at(rhea.get("/api/portal/home"), "requests", 0, "status"), "closed")
	rhea.call("POST", "/api/portal/extra/"+id, obj{"agree": true}, 409)
	w.expect("the invoice is as it was", str(priya.get("/api/invoices/"+invoice)), before)

	// Ending the agreement early changes what the request was for.
	in["month"] = "2026-04"
	id = priya.add(path+"/extra", in)
	priya.call("PUT", path+"/end", obj{"end": "2026-04-15"}, 204)
	rhea.call("POST", "/api/portal/extra/"+id, obj{"agree": true}, 409)
	w.expect("withdrawn", at(priya.get(path), "requests", 0, "status"), "withdrawn")
	priya.call("DELETE", path, nil, 409)

	// Not if it ends later than it did.
	priya.add(path+"/extra", in)
	priya.call("PUT", path+"/end", obj{"end": "2026-04-20"}, 204)
	w.expect("still waiting", at(priya.get(path), "requests", 0, "status"), "waiting")
	w.expect("somebody can answer", at(priya.get(path), "requests", 0, "blocked"), nil)
	priya.call("PUT", "/api/clients/"+client+"/portal", obj{"enabled": false, "view": nil}, 204)
	w.expect("not any more", at(priya.get(path), "requests", 0, "blocked"), "client")
	w.expect("on the dashboard too", at(priya.get("/api/extra"), 0, "blocked"), "client")

	// A period that grows, as the end is taken away.
	priya.call("PUT", "/api/clients/"+client+"/portal", obj{"enabled": true, "view": nil}, 204)
	path = "/api/agreements/" + priya.add("/api/agreements", obj{
		"clientId": json.RawMessage(client), "name": "Quarterly", "kind": "averaged", "windowMonths": 3, "start": "2026-04-01", "billOverage": true,
		"terms": obj{"monthlyFeePence": 1000_00, "allowanceMinutes": 600, "overageRatePence": 100_00},
	})
	priya.call("PUT", path+"/end", obj{"end": "2026-05-31"}, 204)
	priya.add(path+"/extra", in)
	w.expect("two months", at(priya.get(path), "requests", 0, "includedMinutes"), 20*60)
	priya.call("PUT", path+"/end", obj{"end": nil}, 204)
	w.expect("three now", at(priya.get(path), "requests", 0, "status"), "withdrawn")

	// There is nothing to agree to in the other kinds.
	for _, kind := range []string{"payg", "retainer"} {
		other := priya.add("/api/agreements", obj{
			"clientId": at(priya.get(path), "clientId"), "name": kind, "kind": kind, "start": "2026-04-01", "terms": obj{"overageRatePence": 90_00},
		})
		in["month"] = "2026-04"
		priya.call("POST", "/api/agreements/"+other+"/extra", in, 409)
	}
}

// A request shows its price to every client, but hours used only to those who
// see that anyway.
func TestRequestsFollowThePortalsSettings(t *testing.T) {
	w := newWorld(t, "2026-02-10")
	priya := w.admin()
	agreement, project, client, rhea := withPortal(priya, nil)
	priya.add("/api/time", entry(project, "2026-01-05", 300))
	priya.add("/api/agreements/"+agreement+"/extra", asking(8))
	set := func(changes obj) {
		priya.call("PUT", "/api/clients/"+client+"/portal", obj{"enabled": true, "view": view(changes)}, 204)
	}
	set(obj{"hoursLeft": true, "openMonths": true})
	w.expect("used", at(rhea.get("/api/portal/home"), "requests", 0, "usedMinutes"), 300)
	for _, hidden := range []obj{{"hoursLeft": true, "openMonths": false}, {"hoursLeft": false, "openMonths": true, "invoices": true}} {
		set(hidden)
		request := at(rhea.get("/api/portal/home"), "requests", 0)
		w.expect("used is hidden", at(request, "usedMinutes"), nil)
		w.expect("the price is not", at(request, "costPence"), 800_00)
	}
}

func TestExtraHoursByEmail(t *testing.T) {
	w := newWorld(t, "2026-02-10")
	priya := w.admin()
	agreement, _, client, rhea := withPortal(priya, nil)
	path := "/api/agreements/" + agreement + "/extra"
	in := asking(8)
	in["email"] = true
	priya.call("POST", path, in, 409) // email is not set up
	w.expect("nothing was asked", at(rhea.get("/api/portal/home"), "requests"), nil)

	smtp := priya.mail(nil)
	id := priya.add(path, in)
	sent := w.deliver(smtp)
	w.expect("asked", recipients(sent), []string{"rhea@example.com"})
	w.expect("subject", sent[0].Subject, "Marlow asks for 8 extra hours")
	for _, want := range []string{"The checkout rebuild", "£100.00 an hour", "£800.00", "January to March 2026", address + "/portal"} {
		if !strings.Contains(sent[0].Text, want) {
			t.Errorf("the email does not say %q: %s", want, sent[0].Text)
		}
	}
	rhea.call("POST", "/api/portal/extra/"+id, obj{"agree": false, "note": "Not this month"}, 204)
	sent = w.deliver(smtp)
	w.expect("told", recipients(sent), []string{"priya@example.com"})
	w.expect("subject", sent[0].Subject, "Harbour declined 8 extra hours")
	if !strings.Contains(sent[0].Text, "Not this month") || strings.Contains(sent[0].Text, "£") {
		t.Errorf("the answer reads %s", sent[0].Text)
	}

	// One that is withdrawn before it goes is not sent.
	id = priya.add(path, in)
	priya.call("DELETE", "/api/extra/"+id, nil, 204)
	w.expect("withdrawn", recipients(w.deliver(smtp)), []string{})
	// Whoever asked can see that it did not get there.
	smtp.Answer("RCPT", "550 No such person")
	id = priya.add(path, in)
	w.deliver(smtp)
	smtp.Answer("RCPT", "")
	w.expect("not reached", at(priya.get("/api/extra"), 0, "unreached"), []string{"rhea@example.com"})
	priya.call("DELETE", "/api/extra/"+id, nil, 204)
	// Nor to somebody the portal is off for.
	priya.add(path, in)
	priya.call("PUT", "/api/clients/"+client+"/portal", obj{"enabled": false, "view": nil}, 204)
	w.expect("portal off", recipients(w.deliver(smtp)), []string{})
}

// Two people answering at once: one is first, and the other is told.
func TestAnsweringAtTheSameTime(t *testing.T) {
	w := newWorld(t, "2026-02-10")
	priya := w.admin()
	agreement, _, client, rhea := withPortal(priya, nil)
	jo := priya.contact(client, "jo@example.com")
	id := json.RawMessage(priya.add("/api/agreements/"+agreement+"/extra", asking(8)))
	statuses := make(chan int, 2)
	for _, p := range []*person{rhea, jo} {
		go func() { statuses <- p.status("POST", "/api/portal/extra/"+string(id), `{"agree":true}`) }()
	}
	if a, b := <-statuses, <-statuses; a+b != 204+409 {
		t.Errorf("got %d and %d, want one 204 and one 409", a, b)
	}
}

// Lowering the hours a period includes leaves some that nobody agreed to
// before the extra ones begin, and using them is going over.
func TestHoursLeftOnceFewerAreIncluded(t *testing.T) {
	w := newWorld(t, "2026-02-10")
	priya := w.admin()
	agreement, _, client, rhea := withPortal(priya, obj{"kind": "monthly"})
	path := "/api/agreements/" + agreement
	priya.call("POST", path+"/close", closing("2026-01", 0, -600), 200)
	in := asking(5)
	in["month"] = "2026-02"
	rhea.call("POST", "/api/portal/extra/"+priya.add(path+"/extra", in), obj{"agree": true}, 204)
	extra := func() any {
		for _, c := range priya.get("/api/clients").([]any) {
			if str(at(c, "id")) == client {
				return at(c, "extraMinutes")
			}
		}
		return "no such client"
	}
	w.expect("agreed", extra(), 300)
	priya.call("PUT", path+"/allowance", obj{"month": "2026-02", "minutes": 480}, 204)
	w.expect("not what comes next", extra(), nil)
}
