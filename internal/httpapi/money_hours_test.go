package httpapi

import (
	"encoding/json"
	"testing"
	"time"
)

// Hours that a client agreed to on top are not over, wherever staff look, and
// start another count for alerts.
func TestExtraHoursInForecastsAndAlerts(t *testing.T) {
	w := newWorld(t, "2026-02-24")
	priya := w.admin()
	agreement, project, _, rhea := withPortal(priya, nil) // 30 hours a quarter
	path := "/api/agreements/" + agreement
	for _, day := range []string{"2026-01-12", "2026-01-26", "2026-02-09"} {
		priya.add("/api/time", entry(project, day, 8*60))
	}
	forecast := func() any { return at(priya.get("/api/balances"), 0, "forecast") }
	flags := func() any { return at(priya.get("/api/dashboard"), "clients", 0, "flags") }
	// 24 hours in 38 of 64 working days is about 40.
	w.expect("heading over", []any{at(forecast(), "state"), at(forecast(), "minutes")}, []any{"over", 600})
	w.expect("flag", flags(), []any{"heading"})
	cost := func() any { return at(priya.get(path), "balance", "forecast", "costPence") }
	w.expect("cost", cost(), 1000_00)

	smtp := priya.mail(obj{"staffAlerts": true})
	settle := func() []string {
		t.Helper()
		out := w.wait(6*time.Minute, smtp)
		return subjects(append(out, w.wait(16*time.Minute, smtp)...))
	}
	settle()
	priya.add("/api/time", entry(project, "2026-02-23", 3*60))
	w.expect("27 of 30", settle(), []string{"Harbour, Support: 90% of hours used"})

	agree := func(hours int) {
		t.Helper()
		id := priya.add(path+"/extra", asking(hours))
		rhea.call("POST", "/api/portal/extra/"+id, obj{"agree": true}, 204)
	}
	agree(20)
	w.expect("within what they agreed to", at(forecast(), "state"), "agreed")
	w.expect("of", at(forecast(), "extraMinutes"), 1200)
	w.expect("no flag", flags(), []any{})
	noMoney(t, "/api/balances", priya.get("/api/balances"))
	w.expect("only the answer, as agreeing is not news", settle(), []string{"Harbour agreed to 20 extra hours"})
	priya.add("/api/time", entry(project, "2026-02-20", 11*60))
	w.expect("38 of 50", settle(), []string{"Harbour, Support: 76% of hours used"})
	priya.add("/api/time", entry(project, "2026-02-19", 13*60))
	w.expect("past both", settle(), []string{"Harbour, Support: 1 hour over"})
	w.expect("already", at(forecast(), "already"), true)
	w.expect("flag", flags(), []any{"over"})

	// Other terms are compared without it, as with anything else that was
	// settled for one period.
	w.travel("2026-04-02")
	terms := obj{"kind": "averaged", "windowMonths": 3, "billOverage": true, "monthlyFeePence": 1000_00, "allowanceMinutes": 600, "overageRatePence": 100_00}
	same := priya.call("POST", path+"/replay", obj{"other": terms}, 200)
	w.expect("the same on both sides", at(same, "agreed", "extraPence"), at(same, "other", "extraPence"))
}

// A request is about a period, so ending the agreement for another withdraws it.
func TestReplacingWhileAClientIsAsked(t *testing.T) {
	w := newWorld(t, "2026-02-10")
	priya := w.admin()
	agreement, _, client, _ := withPortal(priya, nil)
	path := "/api/agreements/" + agreement
	priya.add(path+"/extra", asking(8))
	w.expect("the page knows", at(priya.call("POST", path+"/replay", obj{}, 200), "asked"), true)
	next := obj{
		"clientId": json.RawMessage(client), "name": "Support 2", "kind": "monthly", "start": "2026-03-01", "billOverage": true,
		"terms": obj{"monthlyFeePence": 1000_00, "allowanceMinutes": 600, "overageRatePence": 100_00}, "replaces": json.RawMessage(agreement),
	}
	priya.add("/api/agreements", next)
	w.expect("withdrawn", at(priya.get(path), "requests", 0, "status"), "withdrawn")
}

// The usual time to change terms is just after a month was closed.
func TestReplacingAfterAMonthIsClosed(t *testing.T) {
	w := newWorld(t, "2026-02-02")
	priya := w.admin()
	agreement, project := harbour(priya, obj{"kind": "monthly"})
	path := "/api/agreements/" + agreement
	priya.add("/api/time", entry(project, "2026-01-05", 660))
	priya.call("POST", path+"/close", closing("2026-01", 660, 60), 200)
	next := obj{
		"clientId": at(priya.get(path), "clientId"), "name": "Support 2", "kind": "monthly", "start": "2026-02-01", "billOverage": true,
		"terms": obj{"monthlyFeePence": 1000_00, "allowanceMinutes": 600, "overageRatePence": 100_00}, "replaces": json.RawMessage(agreement),
	}
	added := priya.add("/api/agreements", next)
	w.expect("ends with the closed month", at(priya.get(path), "end"), "2026-01-31")
	w.expect("which stays as it was", []any{at(priya.get(path), "windows", 0, "amountPence"), at(priya.get(path), "windows", 0, "months", 0, "closed")}, []any{100_00, true})
	priya.call("DELETE", "/api/agreements/"+added, nil, 204)
	w.expect("and back", at(priya.get(path), "end"), nil)

	// Not if there is work for that month that it was settled without, which
	// would then never be billed.
	priya.add("/api/time", entry(project, "2026-01-10", 300))
	used := func() any { return at(priya.get(path), "windows", 0, "months", 0, "usedMinutes") }
	w.expect("logged late, so in February", used(), 300)
	priya.call("GET", path+"/ending?on=2026-01-31", nil, 409)
	priya.call("PUT", path+"/end", obj{"end": "2026-01-31"}, 409)
	priya.call("POST", "/api/agreements", next, 409)
	w.expect("still in February", used(), 300)
	w.expect("which it can end with", at(priya.get(path+"/ending?on=2026-02-28"), "expiredMinutes"), 300)

	// Not if the closed month would have settled differently.
	client := priya.add("/api/clients", obj{"name": "Northfold"})
	averaged, _ := harbour2(priya, client)
	priya.call("POST", "/api/agreements/"+averaged+"/close", closing("2026-01", 0, -600), 200)
	next["clientId"], next["replaces"] = json.RawMessage(client), json.RawMessage(averaged)
	priya.call("POST", "/api/agreements", next, 409)
}

// Prepaid hours are bought, not agreed to, and it does not matter how the
// invoice for them is paid.
func TestPrepaidHoursAndPayments(t *testing.T) {
	w := newWorld(t, "2026-02-03")
	priya := w.admin()
	agreement, project := prepaid(priya, nil) // 50 hours for £4,000, from January
	page := "/api/agreements/" + agreement
	client := str(at(priya.get(page), "clientId"))
	rhea := priya.contact(client, "rhea@example.com")
	left := func() any { return at(priya.get(page), "prepaid", "blocks", 0, "leftMinutes") }
	priya.call("GET", page+"/extra?month=2026-02", nil, 409)
	priya.call("POST", page+"/extra", asking(8), 409)
	priya.payOnline()

	priya.costs(priya, 50_00)
	priya.add("/api/time", entry(project, "2026-01-20", 600))
	january, february := "/api/profit?from=2026-01&to=2026-01", "/api/profit?from=2026-02&to=2026-02"
	row := func(path string) any { return at(priya.get(path), "clients", 0) }
	w.expect("a draft", []any{at(row(january), "prepaidPence"), at(row(january), "openMonths"), at(row(january), "invoicedPence")}, []any{4000_00, 0, 0})
	later := priya.add("/api/time", entry(project, "2026-02-02", 60))
	w.expect("a draft from before", at(row(february), "prepaidPence"), 4000_00)
	priya.call("DELETE", "/api/time/"+later, nil, 204)
	invoice := str(at(priya.get(page), "prepaid", "blocks", 0, "invoice", "id"))
	priya.call("POST", "/api/invoices/"+invoice+"/issue", obj{"revision": 0}, 204)
	w.expect("used here, invoiced later", []any{at(row(january), "prepaidPence"), at(row(january), "prepaidElsewhere"), at(row(january), "profitPence")}, []any{0, 1, -500_00})
	w.expect("invoiced here, for more", []any{at(row(february), "invoicedPence"), at(row(february), "prepaidOverlap"), at(row(february), "prepaidElsewhere")}, []any{4000_00, 1, 0})
	both := priya.get("/api/profit?from=2026-01&to=2026-02")
	w.expect("in all", []any{at(both, "total", "profitPence"), at(both, "total", "openMonths")}, []any{3500_00, 0})

	// The hours are there from the start, whether or not it is paid.
	w.expect("before", left(), 2400)
	rhea.pay(invoice)
	session := w.stripe.Last()
	w.stripe.Pay(session, "accounts@harbour.example", true)
	w.event(session, "completed")
	w.expect("on its way", []any{left(), priya.invoiceStatus(invoice)}, []any{2400, "issued"})
	w.stripe.Set(session, map[string]any{"payment_status": "paid"})
	w.event(session, "async_payment_succeeded")
	w.expect("paid", []any{left(), priya.invoiceStatus(invoice)}, []any{2400, "paid"})
	priya.call("PUT", "/api/invoices/"+invoice+"/status", obj{"status": "issued"}, 204)
	w.expect("after a refund", left(), 2400)
	priya.call("PUT", "/api/invoices/"+invoice+"/status", obj{"status": "void"}, 204)
	w.expect("void", at(priya.get("/api/balances"), 0, "usedMinutes"), 600)
	w.expect("its hours are gone", at(priya.get("/api/balances"), 0, "allowedMinutes"), 0)
}
