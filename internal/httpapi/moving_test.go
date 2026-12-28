package httpapi

import (
	"strings"
	"testing"
)

// A firm takes on an agreement that has run for months. Somebody else invoiced
// those, and its quarter is not over yet.
func TestAnAgreementThatWasRunningAlready(t *testing.T) {
	w := newWorld(t, "2026-12-20")
	priya := w.admin()
	agreement, _ := harbour(priya, obj{"start": "2026-07-01"})
	file := "Date,Email,Client,Project,Hours,Notes\n"
	for _, m := range []string{"07", "08", "09", "10", "11", "12"} {
		file += "2026-" + m + "-02,a@example.com,Harbour,Website,12,Work\n"
	}
	file = strings.ReplaceAll(file, "a@example.com", str(at(priya.get("/api/session"), "user", "email")))
	file = strings.ReplaceAll(file, `"`, "")

	// Without being told, it would invoice those months again, and the preview
	// says so.
	preview := priya.upload("time", file, "billedTo=2026-11-30", 200)
	w.expect("asks", at(preview, "willAsk"), []obj{{"id": at(preview, "willAsk", 0, "id"), "agreement": "Harbour, Support", "minutes": 5 * 720, "from": "2026-07", "to": "2026-11", "prepaid": false}})
	path := "/api/agreements/" + agreement
	priya.call("PUT", path+"/invoiced-from", obj{"month": "2026-12"}, 204)
	saved := priya.saveFile("time", file, "billedTo=2026-11-30")
	w.expect("asks no more", at(saved, "willAsk"), []obj{})
	w.expect("bills nothing old", at(saved, "willBill"), []obj{})

	// All three months count, and none of the old ones has to be closed.
	a := priya.get(path)
	w.expect("this quarter", at(a, "balance", "usedMinutes"), 36*60)
	w.expect("elsewhere", at(a, "windows", 1, "months", 0, "elsewhere"), true)
	w.expect("nothing to agree for the last quarter", at(a, "windows", 1, "canAsk"), false)
	w.expect("this one can still be asked about", at(a, "windows", 0, "canAsk"), true)
	w.expect("nothing to close", at(priya.get("/api/month-end"), "items"), []obj{})
	w.travel("2027-01-04")
	items := at(priya.get("/api/month-end"), "items").([]any)
	w.expect("one month to close", len(items), 1)
	w.expect("which is", at(items[0], "month"), "2026-12")
	w.expect("over", at(items[0], "window", "billedMinutes"), 360)
	invoice := str(at(priya.call("POST", path+"/close", closing("2026-12", 720, 360), 200), "invoice", "id"))
	w.expect("December and the quarter's six hours", at(priya.get("/api/invoices/"+invoice), "subtotalPence"), 1600_00)
	w.expect("the only invoice", len(priya.get("/api/invoices").([]any)), 1)
	w.expect("nothing left", at(priya.get("/api/month-end"), "items", 0, "closed"), true)
	report := priya.get("/api/reports/agreements?from=2026-07-01&to=2026-12-31")
	w.expect("fees", at(report, "feesPence"), 1000_00)
	w.expect("hours they paid for", at(report, "usedMinutes"), 720)
	w.expect("it says so", at(report, "elsewhere"), true)

	// It stays, once anything is closed.
	priya.call("PUT", path+"/invoiced-from", obj{"month": nil}, 409)
	for range 6 {
		priya.call("POST", path+"/reopen", nil, 204)
	}
	priya.call("POST", path+"/reopen", nil, 409)
	w.expect("still December", at(priya.get("/api/month-end"), "items", 0, "month"), "2026-12")
	priya.call("PUT", path+"/invoiced-from", obj{"month": nil}, 204)
	w.expect("from the start", at(priya.get("/api/month-end"), "items", 0, "month"), "2026-07")
}

// What was waived is offered again when a month is opened and closed again.
func TestAWaiverIsNotForgotten(t *testing.T) {
	w := newWorld(t, "2026-01-20")
	priya := w.admin()
	agreement, project := harbour(priya, obj{"kind": "monthly"})
	priya.add("/api/time", entry(project, "2026-01-05", 720))
	w.travel("2026-02-02")
	path := "/api/agreements/" + agreement
	in := closing("2026-01", 720, 120)
	in["waiveMinutes"], in["reason"] = 60, "Our delay"
	priya.call("POST", path+"/close", in, 200)
	priya.call("POST", path+"/reopen", nil, 204)
	item := at(priya.get("/api/month-end"), "items", 0)
	w.expect("offered", at(item, "waivedBefore"), obj{"minutes": 60, "reason": "Our delay"})
	priya.call("POST", path+"/close", closing("2026-01", 720, 120), 200)
	priya.call("POST", path+"/reopen", nil, 204)
	w.expect("they let it go", at(priya.get("/api/month-end"), "items", 0, "waivedBefore"), nil)
}

// The months of an agreement are in order, whichever draft is added to which.
func TestCombinedMonthsAreInOrder(t *testing.T) {
	w := newWorld(t, "2026-05-02")
	d := w.admin().desk(nil)
	support, care := d.retainer("Support", 1000_00), d.retainer("Care", 200_00)
	var ids []string
	for _, m := range []string{"2026-01", "2026-02", "2026-03"} {
		ids = append(ids, d.close(support, m))
	}
	other := d.close(care, "2026-01")
	d.combine(ids[2], 204, other, ids[0], ids[1])
	got := []string{}
	for _, p := range at(d.invoice(ids[2]), "parts").([]any) {
		got = append(got, at(p, "name").(string)+" "+at(p, "month").(string))
	}
	w.expect("months", got, []string{"Support 2026-01", "Support 2026-02", "Support 2026-03", "Care 2026-01"})
}
