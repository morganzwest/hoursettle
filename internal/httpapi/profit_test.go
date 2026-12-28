package httpapi

import (
	"strings"
	"testing"
)

func (p *person) costs(user *person, pence int) {
	p.w.t.Helper()
	p.call("PUT", "/api/costs/"+str(user.id), obj{"from": nil, "hourPence": pence}, 204)
}

func TestProfit(t *testing.T) {
	w := newWorld(t, "2026-03-10")
	priya := w.admin()
	sam, tom := w.join(priya, "sam@example.com", "member"), w.join(priya, "tom@example.com", "member")
	agreement, project := harbour(priya, obj{"kind": "monthly"}, sam, tom)
	internal := priya.add("/api/projects", obj{"name": "Internal", "memberIds": []int64{sam.id}})
	sam.add("/api/time", entry(project, "2026-01-20", 600))
	path := "/api/agreements/" + agreement
	id := str(at(priya.call("POST", path+"/close", closing("2026-01", 600, 0), 200), "invoice", "id"))
	quarter := "/api/profit?from=2026-01&to=2026-03"
	w.expect("nobody costs anything yet", at(priya.get(quarter), "anyCosts"), false)
	w.expect("a draft does not count", at(priya.get(quarter), "clients", 0, "invoicedPence"), 0)
	w.expect("not invoiced yet", at(priya.get(quarter), "clients", 0, "openMonths"), 3)
	priya.call("POST", "/api/invoices/"+id+"/issue", obj{"revision": 0}, 204)

	// A raise on 1 February. Time from January that comes late counts in
	// February, as on the invoice, at what it cost in January.
	user := "/api/costs/" + str(sam.id)
	priya.call("PUT", user, obj{"from": "2026-02-01", "hourPence": 50_00}, 422) // nothing to change yet
	priya.costs(sam, 40_00)
	priya.call("PUT", user, obj{"from": "2026-02-01", "hourPence": 50_00}, 204)
	priya.call("PUT", user, obj{"from": nil, "hourPence": -1}, 422)
	priya.call("PUT", user, obj{"from": nil}, 400)
	sam.add("/api/time", entry(project, "2026-01-21", 60))
	sam.add("/api/time", entry(project, "2026-02-02", 120))
	sam.add("/api/time", obj{"projectId": 0 + at(sam.get("/api/projects"), 0, "id").(float64), "workedOn": "2026-02-03", "minutes": 60, "description": "x", "billable": false})
	_ = internal

	february := priya.get("/api/profit?from=2026-02&to=2026-02")
	total := at(february, "total")
	w.expect("minutes", at(total, "minutes"), 240)
	w.expect("cost", at(total, "costPence"), 40_00+100_00+50_00)
	w.expect("internal work comes last", at(february, "clients", 1, "clientId"), nil)
	w.expect("it earns nothing", at(february, "clients", 1, "profitPence"), -50_00)
	all := priya.get(quarter)
	w.expect("invoiced", at(all, "total", "invoicedPence"), 1000_00)
	w.expect("profit", at(all, "total", "profitPence"), 1000_00-400_00-190_00)

	// Somebody with no cost is named. £0 is a cost.
	tom.add("/api/time", entry(project, "2026-02-04", 90))
	all = priya.get(quarter)
	w.expect("who", at(all, "noCost", 0, "minutes"), 90)
	w.expect("which client", at(all, "clients", 0, "uncostedMinutes"), 90)
	priya.costs(tom, 0)
	w.expect("nobody now", at(priya.get(quarter), "noCost"), []obj{})

	// Taking the raise back.
	priya.call("DELETE", user, nil, 409)
	priya.call("DELETE", user+"?from=2026-02-02", nil, 404)
	priya.call("DELETE", user+"?from=2026-02-01", nil, 204)
	w.expect("cost at the first figure", at(priya.get("/api/profit?from=2026-02&to=2026-02"), "total", "costPence"), 160_00)
	priya.call("DELETE", user, nil, 204)
	priya.call("GET", "/api/profit?from=2026-03&to=2026-01", nil, 422)
	priya.call("GET", "/api/profit?from=x&to=2026-01", nil, 400)
}

func TestFixedPricesInProfit(t *testing.T) {
	w := newWorld(t, "2026-03-10")
	priya := w.admin()
	agreement, project := harbour(priya, obj{"kind": "fixed", "fixedFeePence": 3500_00})
	priya.costs(priya, 60_00)
	priya.add("/api/time", entry(project, "2026-01-05", 60))
	january := "/api/profit?from=2026-01&to=2026-01"
	w.expect("still to come", at(priya.get(january), "clients", 0, "fixedPence"), 3500_00)
	id := str(at(priya.call("POST", "/api/agreements/"+agreement+"/invoice", nil, 200), "invoice", "id"))
	priya.call("POST", "/api/invoices/"+id+"/issue", obj{"revision": 0}, 204)
	w.expect("not any more", at(priya.get(january), "clients", 0, "fixedPence"), 0)
	w.expect("not in January", at(priya.get(january), "clients", 0, "invoicedPence"), 0)
	w.expect("but it says so", at(priya.get(january), "clients", 0, "fixedElsewherePence"), 3500_00)
	march := priya.get("/api/profit?from=2026-03&to=2026-03")
	w.expect("in March", at(march, "clients", 0, "invoicedPence"), 3500_00)
	w.expect("for work before", at(march, "clients", 0, "fixedOverlapPence"), 3500_00)
	quarter := priya.get("/api/profit?from=2026-01&to=2026-03")
	w.expect("all of it", at(quarter, "total", "fixedElsewherePence"), 0)
	w.expect("all of it", at(quarter, "total", "fixedOverlapPence"), 0)
}

// What people cost is pay information.
func TestCostsStayWithAdmins(t *testing.T) {
	w := newWorld(t, "2026-02-10")
	priya := w.admin()
	grace, sam := w.join(priya, "grace@example.com", "manager"), w.join(priya, "sam@example.com", "member")
	nadia := w.join(priya, "nadia@example.com", "member")
	agreement, project := harbour(priya, nil, sam)
	client := str(at(priya.get("/api/agreements/"+agreement), "clientId"))
	team := priya.team("Sales", true, nadia)
	priya.call("PUT", "/api/clients/"+client+"/teams/"+team, obj{"ownerId": nil}, 204)
	sam.add("/api/time", entry(project, "2026-01-05", 600))
	priya.costs(sam, 43_21)

	for _, p := range []*person{grace, nadia, sam} {
		for _, path := range []string{"/api/costs", "/api/profit?from=2026-01&to=2026-02"} {
			p.call("GET", path, nil, 403)
		}
		p.call("PUT", "/api/costs/"+str(sam.id), obj{"from": nil, "hourPence": 1}, 403)
		p.call("DELETE", "/api/costs/"+str(sam.id), nil, 403)
	}
	// 4321 an hour, and 43210 for the ten hours.
	secret := func(who, path string, body any) {
		t.Helper()
		text := str(body)
		for _, word := range []string{"4321", "43.21", "432.10", "hourPence", "costPence", "profitPence", "uncosted"} {
			if strings.Contains(text, word) {
				t.Errorf("%s sees %q at %s", who, word, path)
			}
		}
	}
	year := "?from=2026-01-01&to=2026-12-31"
	for _, path := range []string{
		"/api/session", "/api/people", "/api/dashboard", "/api/clients", "/api/clients/" + client, "/api/teams", "/api/agreements/" + agreement,
		"/api/projects", "/api/time" + year, "/api/month-end", "/api/reports/time" + year, "/api/reports/agreements" + year,
		"/api/reports/invoices" + year, "/api/reports/saved", "/api/invoices",
	} {
		secret("a manager", path, grace.get(path))
	}
	secret("an admin", "the activity log", priya.get("/api/activity"))
	secret("an admin", "the people page", priya.get("/api/people"))
	if !strings.Contains(str(priya.get("/api/activity")), "Changed what Sam's time costs") {
		t.Error("the change is not in the activity log")
	}
}

// Lines and discounts for a whole invoice are shared among the months on it.
func TestProfitOfACombinedInvoice(t *testing.T) {
	w := newWorld(t, "2026-03-10")
	priya := w.admin()
	d := priya.desk(nil)
	january, february := d.retainer("Support", 300_00), d.retainer("Advice", 100_00)
	first := d.close(january, "2026-01")
	d.close(february, "2026-01")
	second := d.close(february, "2026-02")
	d.combine(first, 204, second)
	d.edit(first, 204, "", added("Materials", 80_00), off("Goodwill", 40_00))
	month := func(m, key string) any {
		t.Helper()
		return at(priya.get("/api/profit?from="+m+"&to="+m), "total", key)
	}
	w.expect("nothing sent", month("2026-01", "invoicedPence"), 0)
	w.expect("two drafts for January", month("2026-01", "openMonths"), 2)
	w.expect("one for February, and one open", month("2026-02", "openMonths"), 2)
	d.issue(first, 204)
	w.expect("three quarters of the £40 more", month("2026-01", "invoicedPence"), 330_00)
	w.expect("and the rest", month("2026-02", "invoicedPence"), 110_00)
	w.expect("the other draft", month("2026-01", "openMonths"), 1)

	// Closed, but no longer invoiced.
	d.mark(first, "void", 204)
	w.expect("void", month("2026-01", "invoicedPence"), 0)
	w.expect("not invoiced again", month("2026-01", "openMonths"), 2)
}

// Hours over in an averaged period are charged when it ends, so a month before
// that does not show all it will bring in.
func TestProfitPartwayThroughAPeriod(t *testing.T) {
	w := newWorld(t, "2026-04-10")
	priya := w.admin()
	agreement, project := harbour(priya, obj{}, priya)
	priya.costs(priya, 40_00)
	priya.add("/api/time", entry(project, "2026-01-20", 16*60))
	unsettled := func(from, to string) any {
		return at(priya.get("/api/profit?from="+from+"&to="+to), "total", "unsettled")
	}
	w.expect("even by the end of March", unsettled("2026-01", "2026-01"), 0)
	id := priya.add("/api/time", entry(project, "2026-02-20", 16*60))
	w.expect("over", unsettled("2026-01", "2026-02"), 1)
	w.expect("charged in the last of these", unsettled("2026-01", "2026-03"), 0)
	march := func() any { return at(priya.get("/api/profit?from=2026-03&to=2026-03"), "total", "earlier") }
	w.expect("not charged yet", march(), 0)
	path := "/api/agreements/" + agreement + "/close"
	priya.call("POST", path, closing("2026-01", 960, 360), 200)
	priya.call("POST", path, closing("2026-02", 960, 720), 200)
	priya.call("POST", path, closing("2026-03", 0, 120), 200)
	w.expect("for hours before March", march(), 1)
	w.expect("and after February", unsettled("2026-02", "2026-02"), 1)
	d := desk{person: priya}
	for _, i := range priya.get("/api/invoices").([]any) {
		d.issue(str(at(i, "id")), 204)
		d.mark(str(at(i, "id")), "void", 204)
	}
	w.expect("with its invoices voided", []any{march(), unsettled("2026-02", "2026-02")}, []any{1, 1})
	priya.call("POST", "/api/agreements/"+agreement+"/reopen", nil, 204)
	waived := closing("2026-03", 0, 120)
	waived["waiveMinutes"], waived["reason"], waived["amountPence"] = 120, "Our mistake", 200_00
	priya.call("POST", path, waived, 200)
	w.expect("all of it waived", []any{march(), unsettled("2026-02", "2026-02")}, []any{0, 0})
	_ = id
}
