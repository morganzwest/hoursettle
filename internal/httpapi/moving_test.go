package httpapi

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"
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
	priya.call("POST", path+"/reopen", nil, 204) // which opens the months that were closed with it
	priya.call("POST", path+"/reopen", nil, 409)
	w.expect("still December", at(priya.get("/api/month-end"), "items", 0, "month"), "2026-12")
	priya.call("PUT", path+"/invoiced-from", obj{"month": nil}, 204)
	w.expect("from the start", at(priya.get("/api/month-end"), "items", 0, "month"), "2026-07")
}

// oldTime is a file with some hours on the second day of each month.
func oldTime(p *person, hours map[string]int) string {
	file := "Date,Email,Client,Project,Hours,Notes\n"
	for _, m := range slices.Sorted(maps.Keys(hours)) {
		file += fmt.Sprintf("%s-02,%s,Harbour,Website,%d,Work\n", m, at(p.get("/api/session"), "user", "email"), hours[m])
	}
	return file
}

// Old time counts whichever comes first, importing it or saying which month is
// the first to invoice, and however late somebody thinks of either.
func TestImportingBeforeSayingWhatWasInvoiced(t *testing.T) {
	w := newWorld(t, "2027-01-04")
	priya := w.admin()
	agreement, project := harbour(priya, obj{"start": "2026-10-01"})
	path := "/api/agreements/" + agreement
	file := oldTime(priya, map[string]int{"2026-10": 12, "2026-11": 12, "2026-12": 12})
	priya.saveFile("time", file, "billedTo=2026-11-30")
	used := func() any { return at(priya.get(path), "usedMinutes") }
	w.expect("not twice", used(), 720)
	priya.call("PUT", path+"/invoiced-from", obj{"month": "2026-12"}, 204)
	w.expect("it counts", used(), 3*720)
	priya.call("PUT", path+"/invoiced-from", obj{"month": "2026-11"}, 204)
	w.expect("November would be billed again", used(), 2*720)
	priya.call("PUT", path+"/invoiced-from", obj{"month": "2026-12"}, 204)

	// What somebody has decided by hand since stays.
	entries := priya.get("/api/time?from=2026-10-01&to=2026-10-31").([]any)
	id := str(at(entries[0], "id"))
	mine := entry(project, "2026-10-02", 720)
	mine["billable"] = false
	priya.call("PUT", "/api/time/"+id, mine, 204)
	priya.call("PUT", path+"/invoiced-from", obj{"month": nil}, 204)
	priya.call("PUT", path+"/invoiced-from", obj{"month": "2026-12"}, 204)
	w.expect("without October", used(), 2*720)
	mine["billable"] = true
	priya.call("PUT", "/api/time/"+id, mine, 204)

	item := at(priya.get("/api/month-end"), "items", 0)
	w.expect("over", at(item, "window", "billedMinutes"), 360)
	w.expect("all the time that is settled", len(at(item, "time").([]any)), 3)
	priya.call("POST", path+"/close", closing("2026-12", 720, 360), 200)

	// After closing, time for those months cannot count, and is never charged.
	more := oldTime(priya, map[string]int{"2026-10": 3})
	preview := priya.upload("time", more, "billedTo=2026-11-30", 200)
	w.expect("it says so", at(preview, "tooLate"), []obj{{"id": at(preview, "tooLate", 0, "id"), "agreement": "Harbour, Support", "minutes": 180, "from": "2026-10", "to": "2026-10", "prepaid": false}})
	priya.saveFile("time", more, "billedTo=2026-11-30")
	w.expect("not counted", used(), 3*720)
	refused := priya.call("POST", "/api/time", entry(project, "2026-11-05", 60), 409)
	w.expect("why", at(refused, "error"), "November 2026 was invoiced elsewhere, and is closed. Log this as not billable, or ask a manager to reopen December 2026 first.")
	w.now = time.Date(2027, 2, 2, 9, 0, 0, 0, time.UTC)
	priya.call("POST", path+"/close", closing("2027-01", 0, -600), 200)
	refused = priya.call("POST", "/api/time", entry(project, "2026-11-05", 60), 409)
	w.expect("all in turn", at(refused, "error"), "November 2026 was invoiced elsewhere, and is closed. Log this as not billable, or ask a manager to reopen every month from January 2027 back to December 2026 first.")
	priya.call("POST", path+"/reopen", nil, 204)
	w.expect("later time is as ever", at(priya.get(path), "firstOpen"), "2027-01")
	priya.call("POST", path+"/reopen", nil, 204)
	w.expect("now it counts", used(), 3*720+180)
	priya.add("/api/time", entry(project, "2026-11-05", 60))
	w.expect("and so does this", used(), 3*720+240)
}

// Months without time would count as unused, so month end says that there are
// some.
func TestOldTimeThatWasNeverBroughtIn(t *testing.T) {
	w := newWorld(t, "2026-12-02")
	priya := w.admin()
	agreement, project := harbour(priya, obj{"start": "2026-06-01", "kind": "rollover", "invoicedFrom": "2026-11"})
	priya.add("/api/time", entry(project, "2026-11-05", 960))
	empty := func() any { return at(priya.get("/api/month-end"), "items", 0, "empty") }
	w.expect("five months", empty(), obj{"months": []string{"2026-06", "2026-07", "2026-08", "2026-09", "2026-10"}, "allowedMinutes": 3000, "now": true, "later": true})
	priya.add("/api/time", entry(project, "2026-08-05", 600))
	w.expect("four, not in a row", empty(), obj{"months": []string{"2026-06", "2026-07", "2026-09", "2026-10"}, "allowedMinutes": 2400, "now": true, "later": true})
	priya.call("POST", "/api/agreements/"+agreement+"/close", closing("2026-11", 960, 960-600-2400), 200)
	w.expect("closed", empty(), nil)
}

// Weeks of months that are settled together all need approval.
func TestApprovalOfMonthsInvoicedElsewhere(t *testing.T) {
	w := newWorld(t, "2026-12-20")
	priya := w.admin()
	sam := w.join(priya, "sam@example.com", "member")
	agreement, project := harbour(priya, obj{"start": "2026-10-01", "invoicedFrom": "2026-12"}, sam)
	priya.setTime(obj{"approval": "block", "approvalFrom": "2026-09-28"})
	for _, day := range []string{"2026-10-05", "2026-11-05"} {
		sam.add("/api/time", entry(project, day, 1200))
	}
	w.travel("2027-01-04")
	item := at(priya.get("/api/month-end"), "items", 0)
	w.expect("held up", at(item, "blocked"), true)
	w.expect("by both", len(at(item, "unapproved").([]any)), 2)
	priya.call("POST", "/api/agreements/"+agreement+"/close", closing("2026-12", 0, 600), 409)
}

// A client sees the period that will be invoiced here, not one long gone.
func TestThePortalOfAnAgreementThatWasRunning(t *testing.T) {
	w := newWorld(t, "2026-12-20")
	priya := w.admin()
	_, project := harbour(priya, obj{"start": "2026-01-01", "invoicedFrom": "2026-12"})
	priya.add("/api/time", entry(project, "2026-02-02", 1400))
	priya.add("/api/time", entry(project, "2026-11-02", 300))
	priya.add("/api/time", entry(project, "2026-12-02", 60))
	client := str(at(priya.get("/api/clients"), 0, "id"))
	priya.call("PUT", "/api/clients/"+client+"/portal", obj{"enabled": true, "view": view(obj{"openMonths": false})}, 204)
	hours := at(priya.get("/api/clients/"+client+"/portal/preview/home"), "hours", 0)
	w.expect("October to December", at(hours, "last"), "2026-12")
	w.expect("up to November", []any{at(hours, "through"), at(hours, "usedMinutes")}, []any{"2026-11", 300})
	preview := "/api/clients/" + client + "/portal/preview"
	w.expect("the same in the chart", at(priya.get(preview+"/home"), "months"), []obj{{"month": "2026-02", "minutes": 1400}, {"month": "2026-11", "minutes": 300}})
	w.expect("and in the list", at(priya.get(preview+"/time?month=2026-11"), "totalMinutes"), 300)
	w.expect("not what is open", at(priya.get(preview+"/time?month=2026-12"), "totalMinutes"), 0)
}

// An agreement that takes over does not invoice what was invoiced elsewhere, and
// nobody is left with a question about it.
func TestReplacingOneThatWasInvoicedElsewhere(t *testing.T) {
	w := newWorld(t, "2026-12-20")
	priya := w.admin()
	agreement, _ := harbour(priya, obj{"start": "2026-07-01", "invoicedFrom": "2026-12", "kind": "monthly"})
	old := priya.get("/api/agreements/" + agreement)
	next := priya.add("/api/agreements", obj{
		"clientId": at(old, "clientId"), "name": "Care", "kind": "monthly", "start": "2026-10-01", "replaces": at(old, "id"),
		"billOverage": true, "terms": obj{"monthlyFeePence": 1200_00, "allowanceMinutes": 600, "overageRatePence": 100_00},
	})
	w.expect("still December", at(priya.get("/api/agreements/"+next), "invoicedFrom"), "2026-12")
	w.expect("nothing to close", at(priya.get("/api/month-end"), "items"), []obj{})
}

// The other terms are compared with what was charged here, and with the terms
// as agreed for the months that were invoiced elsewhere.
func TestOtherTermsForMonthsInvoicedElsewhere(t *testing.T) {
	w := newWorld(t, "2027-01-04")
	priya := w.admin()
	agreement, project := harbour(priya, obj{"start": "2026-10-01", "invoicedFrom": "2026-12", "kind": "monthly"})
	for _, day := range []string{"2026-10-05", "2026-11-05", "2026-12-04"} {
		priya.add("/api/time", entry(project, day, 720))
	}
	path := "/api/agreements/" + agreement
	in := closing("2026-12", 720, 120)
	in["waiveMinutes"], in["reason"] = 60, "Our delay"
	priya.call("POST", path+"/close", in, 200)
	out := priya.call("POST", path+"/replay", obj{}, 200)
	w.expect("up to", at(out, "elsewhere"), "2026-11")
	w.expect("less the waiver", at(out, "charged"), obj{"to": "2026-12", "billedPence": 3500_00, "agreedPence": 3600_00})
	f := priya.excel("/api/reports/export.xlsx?from=2026-10-01&to=2026-12-31")
	rows := table(t, f, "Agreements")
	w.expect("the file says so", []string{rows[0][12], rows[1][12]}, []string{"Months left out, invoiced elsewhere", "2"})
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

// Nothing is left to ask, or to warn of, about hours that were settled
// elsewhere.
func TestNothingMoreAboutPeriodsInvoicedElsewhere(t *testing.T) {
	w := newWorld(t, "2026-01-20")
	priya := w.admin()
	agreement, project, _, rhea := withPortal(priya, obj{"kind": "monthly"})
	path := "/api/agreements/" + agreement
	priya.add(path+"/extra", asking(8))
	w.expect("asked", at(rhea.get("/api/portal/home"), "requests", 0, "status"), "waiting")
	priya.call("PUT", path+"/invoiced-from", obj{"month": "2026-02"}, 204)
	w.expect("withdrawn", at(priya.get(path), "requests", 0, "status"), "withdrawn")

	smtp := priya.mail(obj{"staffAlerts": true})
	w.wait(6*time.Minute, smtp)
	priya.add("/api/time", entry(project, "2026-01-05", 720))
	w.wait(6*time.Minute, smtp)
	w.expect("no alert", len(w.wait(16*time.Minute, smtp)), 0)
}

// Old time finds its agreement even if the project was not on it, or on any,
// when the time was imported.
func TestOldTimeFollowsItsProject(t *testing.T) {
	w := newWorld(t, "2026-12-02")
	priya := w.admin()
	client := priya.add("/api/clients", obj{"name": "Harbour"})
	project := priya.add("/api/projects", obj{"name": "Website", "clientId": json.RawMessage(client)})
	file := oldTime(priya, map[string]int{"2026-09": 14, "2026-10": 14})
	preview := priya.upload("time", file, "billedTo=2026-10-31", 200)
	w.expect("it says so", at(preview, "without"), []obj{{"id": json.RawMessage(project), "agreement": "Harbour, Website", "minutes": 1680, "from": "2026-09", "to": "2026-10", "prepaid": false}})
	priya.saveFile("time", file, "billedTo=2026-10-31")

	terms := obj{"from": "2026-09-01", "monthlyFeePence": 1000_00, "allowanceMinutes": 600, "overageRatePence": 100_00}
	add := func(name string, more obj) string {
		in := obj{"clientId": json.RawMessage(client), "name": name, "kind": "averaged", "windowMonths": 3, "billOverage": true, "start": "2026-09-01", "invoicedFrom": "2026-11", "terms": terms}
		maps.Copy(in, more)
		return priya.add("/api/agreements", in)
	}
	move := func(to string) {
		priya.call("PUT", "/api/projects/"+project, obj{"name": "Website", "clientId": json.RawMessage(client), "agreementId": json.RawMessage(to), "active": true, "memberIds": []int{}}, 204)
	}
	used := func(id string) any { return at(priya.get("/api/agreements/"+id), "usedMinutes") }

	// First under one that invoices every month here, where it cannot count.
	plain := add("Plain", obj{"invoicedFrom": nil})
	move(plain)
	w.expect("nothing yet", used(plain), 0)
	support := add("Support", nil)
	w.expect("not on it", used(support), 0)
	move(support)
	w.expect("it counts", used(support), 1680)
	priya.add("/api/time", entry(project, "2026-11-05", 840))
	var item any
	for _, i := range at(priya.get("/api/month-end"), "items").([]any) {
		if at(i, "agreement", "name") == "Support" {
			item = i
		}
	}
	w.expect("over", at(item, "window", "billedMinutes"), 720)
	w.expect("no month is empty", at(item, "empty"), nil)

	// Moving it back does not take what counts already.
	move(plain)
	w.expect("still there", used(support), 1680+840)
}

// Replacing an agreement from a date in the past brings its old time along, and
// deleting the new one gives it back.
func TestOldTimeWhenAnAgreementIsReplaced(t *testing.T) {
	w := newWorld(t, "2026-12-02")
	priya := w.admin()
	old, _ := harbour(priya, obj{"start": "2026-07-01"})
	file := oldTime(priya, map[string]int{"2026-08": 14, "2026-09": 14, "2026-10": 14})
	priya.saveFile("time", file, "billedTo=2026-10-31")
	client := at(priya.get("/api/agreements/"+old), "clientId")
	used := func(id string) any { return at(priya.get("/api/agreements/"+id), "usedMinutes") }
	id := priya.add("/api/agreements", obj{
		"clientId": client, "name": "New", "kind": "averaged", "windowMonths": 3, "billOverage": true, "start": "2026-09-01", "invoicedFrom": "2026-11", "replaces": json.RawMessage(old),
		"terms": obj{"from": "2026-09-01", "monthlyFeePence": 1000_00, "allowanceMinutes": 600, "overageRatePence": 100_00},
	})
	w.expect("its own months", used(id), 1680)
	priya.call("PUT", "/api/agreements/"+old+"/invoiced-from", obj{"month": "2026-12"}, 204)
	w.expect("the old one's", used(old), 840)
	priya.call("DELETE", "/api/agreements/"+id, nil, 204)
	priya.call("PUT", "/api/agreements/"+old+"/invoiced-from", obj{"month": "2026-11"}, 204)
	w.expect("all of it", used(old), 3*840)
}

// Time logged late, while its month was closed by mistake, is not charged in the
// first month invoiced here if its own was invoiced elsewhere.
func TestLateTimeFromAMonthInvoicedElsewhere(t *testing.T) {
	w := newWorld(t, "2026-09-02")
	priya := w.admin()
	agreement, project := harbour(priya, obj{"start": "2026-07-01", "kind": "monthly"})
	path := "/api/agreements/" + agreement
	priya.call("POST", path+"/close", closing("2026-07", 0, -600), 200)
	priya.add("/api/time", entry(project, "2026-07-10", 1200))
	priya.call("POST", path+"/reopen", nil, 204)
	priya.call("PUT", path+"/invoiced-from", obj{"month": "2026-08"}, 204)
	item := at(priya.get("/api/month-end"), "items", 0)
	w.expect("not in August", []any{at(item, "month"), at(item, "window", "billedMinutes"), at(item, "time")}, []any{"2026-08", 0, []obj{}})
}

// All of an agreement can have been invoiced elsewhere, such as one that has
// been replaced since.
func TestAnAgreementInvoicedElsewhereToItsEnd(t *testing.T) {
	w := newWorld(t, "2026-12-20")
	priya := w.admin()
	agreement, _ := harbour(priya, obj{"start": "2026-07-01", "end": "2026-09-30", "kind": "monthly"})
	w.expect("July", at(priya.get("/api/month-end"), "items", 0, "month"), "2026-07")
	priya.call("PUT", "/api/agreements/"+agreement+"/invoiced-from", obj{"month": "2026-12"}, 204)
	w.expect("nothing to close", at(priya.get("/api/month-end"), "items"), []obj{})
	w.expect("it opens", at(priya.get("/api/agreements/"+agreement), "invoicedFrom"), "2026-12")
}
