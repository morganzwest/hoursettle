package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// desk is a client with a few agreements to invoice.
type desk struct {
	*person
	client string
}

func (p *person) desk(changes obj) desk {
	p.w.t.Helper()
	in := obj{"name": "Harbour"}
	for k, v := range changes {
		in[k] = v
	}
	return desk{p, p.add("/api/clients", in)}
}

// retainer adds an agreement that is a monthly fee and nothing else.
func (d desk) retainer(name string, fee int) string {
	d.w.t.Helper()
	return d.add("/api/agreements", obj{
		"clientId": json.RawMessage(d.client), "name": name, "kind": "retainer", "start": "2026-01-01", "terms": obj{"monthlyFeePence": fee},
	})
}

func (d desk) fixed(name string, price int) string {
	d.w.t.Helper()
	return d.add("/api/agreements", obj{"clientId": json.RawMessage(d.client), "name": name, "kind": "fixed", "start": "2026-01-01", "fixedFeePence": price})
}

// close closes a month and returns the draft its fee is on.
func (d desk) close(agreement, month string) string {
	d.w.t.Helper()
	return str(at(d.call("POST", "/api/agreements/"+agreement+"/close", closing(month, 0, 0), 200), "invoice", "id"))
}

func (d desk) bill(agreement string) string {
	d.w.t.Helper()
	return str(at(d.call("POST", "/api/agreements/"+agreement+"/invoice", nil, 200), "invoice", "id"))
}

func (d desk) invoice(id string) any { d.w.t.Helper(); return d.get("/api/invoices/" + id) }

// revised adds an invoice's revision to a request.
func (d desk) revised(id string, in obj) obj {
	d.w.t.Helper()
	out := obj{"revision": at(d.invoice(id), "revision")}
	for k, v := range in {
		out[k] = v
	}
	return out
}

func (d desk) edit(id string, want int, note string, lines ...obj) any {
	d.w.t.Helper()
	return d.call("PUT", "/api/invoices/"+id+"/draft", d.revised(id, obj{"lines": lines, "note": note}), want)
}

func (d desk) combine(id string, want int, others ...string) any {
	d.w.t.Helper()
	list := []obj{}
	for _, o := range others {
		list = append(list, obj{"id": json.RawMessage(o), "revision": at(d.invoice(o), "revision")})
	}
	return d.call("POST", "/api/invoices/"+id+"/combine", d.revised(id, obj{"drafts": list}), want)
}

func (d desk) moveOut(id string, part, want int) any {
	d.w.t.Helper()
	return d.call("POST", "/api/invoices/"+id+"/move-out", d.revised(id, obj{"part": at(d.invoice(id), "parts", part, "id")}), want)
}

func (d desk) issue(id string, want int) {
	d.w.t.Helper()
	d.call("POST", "/api/invoices/"+id+"/issue", d.revised(id, nil), want)
}

func (d desk) mark(id, status string, want int) {
	d.w.t.Helper()
	d.call("PUT", "/api/invoices/"+id+"/status", obj{"status": status}, want)
}

func added(what string, pence int) obj {
	return obj{"kind": "added", "description": what, "amountPence": pence}
}
func off(what string, pence int) obj {
	return obj{"kind": "discount", "description": what, "amountPence": pence}
}
func percentOff(what string, basisPoints int) obj {
	return obj{"kind": "discount", "description": what, "percentBasisPoints": basisPoints}
}

// amounts writes an invoice's lines as "Fee 1000, Less -100".
func amounts(inv any) string {
	out := []string{}
	for _, l := range at(inv, "lines").([]any) {
		out = append(out, fmt.Sprintf("%s %v", at(l, "description"), at(l, "amountPence")))
	}
	return strings.Join(out, ", ")
}

func partNames(inv any) string {
	out := []string{}
	for _, p := range at(inv, "parts").([]any) {
		out = append(out, at(p, "name").(string))
	}
	return strings.Join(out, ", ")
}

func (w *world) contains(what string, got any, want string) {
	w.t.Helper()
	if !strings.Contains(str(got), want) {
		w.t.Errorf("%s = %s, want %q in it", what, str(got), want)
	}
}

func TestChangingADraft(t *testing.T) {
	w := newWorld(t, "2026-02-02")
	priya := w.admin()
	priya.call("PUT", "/api/settings", company(obj{"taxRateBasisPoints": 2000}), 204)
	d := priya.desk(nil)
	id := d.close(d.retainer("Support", 1000_05), "2026-01")

	// Discounts come off before tax. A percentage is of all the charges.
	d.edit(id, 204, " Thank you.\r\nSee you in March. ", off("Goodwill", 50_00), added("Materials", 85_00), percentOff("Loyalty", 1000))
	inv := d.invoice(id)
	w.expect("lines", amounts(inv), "Monthly fee, January 2026 100005, Materials 8500, Goodwill -5000, Loyalty -10851")
	w.expect("subtotal", at(inv, "subtotalPence"), 92654)
	w.expect("tax", at(inv, "taxPence"), 18531)
	w.expect("total", at(inv, "totalPence"), 111185)
	w.expect("note", at(inv, "note"), "Thank you.\nSee you in March.")
	w.expect("the list agrees", at(d.get("/api/invoices"), 0, "totalPence"), 111185)

	// Saving it unchanged changes nothing.
	revision := at(inv, "revision")
	d.edit(id, 204, "Thank you.\nSee you in March.", off("Goodwill", 50_00), added("Materials", 85_00), percentOff("Loyalty", 1000))
	w.expect("revision", at(d.invoice(id), "revision"), revision)

	// Never below zero, and nothing that is not a charge or a discount.
	d.edit(id, 422, "", off("Too much", 1000_06))
	d.edit(id, 422, "", off("Half", 500_03), percentOff("And the rest", 5000))
	d.edit(id, 204, "", percentOff("Half", 5000), percentOff("Half", 5000))
	w.expect("nothing left", at(d.invoice(id), "totalPence"), 0)
	for _, bad := range []obj{
		added("Less", -1), off("More", -1), added("", 100), added("Two\nlines", 100), added(strings.Repeat("x", 201), 100),
		added("Too much", 10_000_000_01), {"kind": "charge", "description": "Fee", "amountPence": 1}, {"kind": "added", "description": "Nothing"},
		percentOff("None", 0), percentOff("Over", 10001), {"kind": "added", "description": "x", "percentBasisPoints": 100},
		{"kind": "discount", "description": "Both", "amountPence": 1, "percentBasisPoints": 1},
	} {
		d.edit(id, 422, "", bad)
	}
	d.edit(id, 422, strings.Repeat("x", 1001))
	d.edit(id, 422, "bell \a")
	many := make([]obj, 51)
	for i := range many {
		many[i] = added("Line", 1)
	}
	d.edit(id, 422, "", many...)
	d.call("PUT", "/api/invoices/"+id+"/draft", obj{"lines": []obj{}, "note": ""}, 422) // no revision
	d.call("PUT", "/api/invoices/"+id+"/draft", obj{"revision": 0, "lines": []obj{}, "note": ""}, 409)

	// Nobody issues what they have not seen, and nothing changes after.
	d.call("POST", "/api/invoices/"+id+"/issue", nil, 422)
	d.call("POST", "/api/invoices/"+id+"/issue", obj{"revision": 0}, 409)
	d.edit(id, 204, "", added("Materials", 85_00))
	d.issue(id, 204)
	d.edit(id, 409, "", added("Late", 1))
	w.expect("issued", at(d.invoice(id), "subtotalPence"), 1085_05)
	log := strings.Join(priya.activity(""), "\n")
	w.contains("log", log, "Changed the draft invoice for Harbour, Support from £1,000.05 to £926.54 before tax")
}

func TestTextThePDFCannotShow(t *testing.T) {
	w := newWorld(t, "2026-02-02")
	priya := w.admin()
	priya.call("PUT", "/api/settings", company(obj{"paymentDetails": "支払い"}), 204)
	d := priya.desk(obj{"name": "Αθήνα Design", "address": "1 Quay Street\n東京"})
	id := d.close(d.retainer("Support", 1000_00), "2026-01")
	d.edit(id, 204, "Thank you, שלום", added("Łódź", 100), added("مرحبا", 100), added("مرحبا", 100))

	// Greek is fine. The rest is pointed out, and does not stop it.
	w.expect("on the draft", at(d.invoice(id), "unprinted"), []obj{
		{"where": "the client's address", "words": []string{"東京"}},
		{"where": "the lines", "words": []string{"مرحبا"}},
		{"where": "the note", "words": []string{"שלום"}},
		{"where": "the payment details", "words": []string{"支払い"}},
	})
	d.issue(id, 204)
	w.expect("once issued", at(d.invoice(id), "unprinted"), nil)
}

func TestAnInvoiceForNothing(t *testing.T) {
	w := newWorld(t, "2026-02-02")
	priya := w.admin()
	smtp := priya.mail(obj{"reminders": true})
	d := priya.desk(obj{"contactEmail": "ruth@harbour.example"})
	id := d.close(d.retainer("Support", 500_00), "2026-01")
	d.edit(id, 204, "", percentOff("On us", 10000))
	d.issue(id, 204)
	w.expect("status", at(d.invoice(id), "status"), "paid")
	d.mark(id, "issued", 409)

	w.travel("2026-05-05")
	w.expect("overdue", at(d.invoice(id), "overdue"), false)
	w.expect("reminders", len(w.deliver(smtp)), 0)
	w.expect("late", at(d.get("/api/email"), "late"), 0)
	d.mark(id, "void", 204)
	d.mark(id, "paid", 409)
}

func TestCombiningDrafts(t *testing.T) {
	w := newWorld(t, "2026-02-02")
	priya := w.admin()
	d := priya.desk(nil)
	support, advice, site := d.retainer("Support", 1000_00), d.retainer("Advice", 2000_00), d.fixed("Site", 300_00)
	first, second, third := d.close(support, "2026-01"), d.close(advice, "2026-01"), d.bill(site)
	other := priya.desk(obj{"name": "Northfold"})
	theirs := other.close(other.retainer("Delivery", 70_00), "2026-01")

	d.edit(first, 204, "Thank you.", percentOff("Loyalty", 1000), added("Books", 10_00))
	d.edit(second, 204, "Second note", added("Travel", 40_00), off("Goodwill", 15_00))
	w.expect("others", len(at(d.invoice(first), "others").([]any)), 2)

	// It must be this client's other drafts, as they were seen.
	d.combine(first, 422, theirs)
	d.combine(first, 422, first)
	d.combine(first, 422, second, second)
	d.combine(first, 422)
	d.call("POST", "/api/invoices/"+first+"/combine", d.revised(first, obj{"drafts": []obj{{"id": json.RawMessage(second), "revision": 0}}}), 409)
	d.call("POST", "/api/invoices/"+first+"/combine", d.revised(first, obj{"drafts": []obj{{"id": 9999, "revision": 0}}}), 404)
	w.expect("untouched", at(d.invoice(second), "subtotalPence"), 2025_00)

	// The total is what they came to: 909, 2025 and 300.
	d.combine(first, 204, third, second)
	inv := d.invoice(first)
	w.expect("subtotal", at(inv, "subtotalPence"), 3234_00)
	w.expect("lines", amounts(inv), "Monthly fee, January 2026 100000, Site, fixed price 30000, Monthly fee, January 2026 200000, "+
		"Books 1000, Travel 4000, Loyalty, 10% of £1,010.00 -10100, Goodwill -1500")
	w.expect("parts", partNames(inv), "Support, Site, Advice")
	w.expect("part of a line", at(inv, "lines", 2, "part"), 2)
	w.expect("came to", at(inv, "parts", 2, "amountPence"), 2000_00)
	w.expect("note", at(inv, "note"), "Thank you.\n\nSecond note")
	d.call("GET", "/api/invoices/"+second, nil, 404)
	row := at(d.get("/api/clients/"+d.client), "invoices", 0)
	w.expect("name", at(row, "agreementName"), "Support, Site and Advice")
	w.expect("month", at(row, "month"), "2026-01")
	w.expect("one row", len(at(d.get("/api/clients/"+d.client), "invoices").([]any)), 1)

	// Out again. What was added stays.
	d.moveOut(first, 2, 200)
	w.expect("without it", at(d.invoice(first), "subtotalPence"), 1234_00)
	list := d.get("/api/invoices").([]any)
	w.expect("moved", at(list, 0, "subtotalPence"), 2000_00)
	moved := str(at(list, 0, "id"))
	d.moveOut(moved, 0, 422) // the only thing on it
	d.call("POST", "/api/invoices/"+moved+"/move-out", d.revised(moved, obj{"part": at(d.invoice(first), "parts", 0, "id")}), 404)
	d.combine(first, 204, moved)

	// Issued as one, with one number.
	d.issue(first, 204)
	w.expect("number", at(d.invoice(first), "number"), 1)
	d.moveOut(first, 0, 409)
	report := d.get("/api/reports/invoices?from=2026-02-01&to=2026-02-28")
	w.expect("report", at(report, "subtotalPence"), 3234_00)
	w.expect("count", at(report, "count"), 1)
	csv := priya.download("/api/invoices.csv?from=2026-02-01&to=2026-02-28")
	w.expect("rows", len(csv), 2)
	w.contains("csv", csv[1], "Support, Site and Advice")
	for _, agreement := range []string{support, advice} {
		d.call("POST", "/api/agreements/"+agreement+"/reopen", nil, 409)
	}
	w.expect("project's invoice", at(d.get("/api/agreements/"+site), "invoice", "number"), 1)
	w.contains("log", strings.Join(priya.activity(""), "\n"), "Combined 3 draft invoices for Harbour: Support, Site and Advice")
}

func TestVoidingACombinedInvoice(t *testing.T) {
	w := newWorld(t, "2026-02-02")
	priya := w.admin()
	d := priya.desk(nil)
	support, advice, site := d.retainer("Support", 1000_00), d.retainer("Advice", 2000_00), d.fixed("Site", 300_00)
	id := d.close(support, "2026-01")
	d.combine(id, 204, d.close(advice, "2026-01"), d.bill(site))
	d.edit(id, 204, "Note", percentOff("Loyalty", 1000), added("Books", 10_00))
	d.issue(id, 204)
	d.call("POST", "/api/invoices/"+id+"/redraft", nil, 409)
	d.mark(id, "void", 204)

	// Month end says which months are left without one.
	items := at(d.get("/api/month-end"), "items")
	w.expect("no invoice", at(items, 0, "invoice"), nil)
	w.expect("was on", str(at(items, 0, "voided", "id")), id)
	d.mark(id, "issued", 409)

	// Every one is released: one is opened again and one is invoiced alone.
	d.call("POST", "/api/agreements/"+advice+"/reopen", nil, 204)
	alone := d.bill(site)
	w.expect("can redraft", at(d.invoice(id), "canRedraft"), true)
	out := d.call("POST", "/api/invoices/"+id+"/redraft", nil, 200)
	w.expect("left out", at(out, "leftOut"), []string{"Advice, January 2026", "Site"})
	again := str(at(out, "id"))
	inv := d.invoice(again)
	w.expect("lines", amounts(inv), "Monthly fee, January 2026 100000, Books 1000, Loyalty -10100")
	w.expect("note", at(inv, "note"), "Note")
	d.call("POST", "/api/invoices/"+id+"/redraft", nil, 409) // nothing is left
	w.expect("cannot redraft", at(d.invoice(id), "canRedraft"), nil)
	d.call("POST", "/api/agreements/"+site+"/invoice", nil, 409)

	// It works twice: the month is still the one that was closed.
	d.issue(again, 204)
	d.mark(again, "void", 204)
	out = d.call("POST", "/api/invoices/"+again+"/redraft", nil, 200)
	w.expect("nothing left out", at(out, "leftOut"), []string{})
	d.issue(alone, 204)

	// Closed again since, it is not the same month.
	d.close(advice, "2026-01")
	d.call("POST", "/api/invoices/"+id+"/redraft", nil, 409)
	w.contains("log", strings.Join(priya.activity(""), "\n"), "Drafted invoice 0001 to Harbour again")
}

func TestReopeningAMonthOnABusyDraft(t *testing.T) {
	w := newWorld(t, "2026-02-02")
	priya := w.admin()
	d := priya.desk(nil)
	support, advice := d.retainer("Support", 1000_00), d.retainer("Advice", 200_00)

	// Nothing but the month: the draft goes, as it always has.
	id := d.close(support, "2026-01")
	d.call("POST", "/api/agreements/"+support+"/reopen", nil, 204)
	d.call("GET", "/api/invoices/"+id, nil, 404)

	// With more on it, it keeps a place.
	id = d.close(support, "2026-01")
	d.combine(id, 204, d.close(advice, "2026-01"))
	d.edit(id, 204, "Note", off("Goodwill", 500_00), percentOff("Loyalty", 1000))
	d.call("POST", "/api/agreements/"+support+"/reopen", nil, 204)
	inv := d.invoice(id)
	w.expect("waiting", at(inv, "parts", 0, "waiting"), true)
	w.expect("never below zero", at(inv, "subtotalPence"), 0)
	w.expect("what it wants", at(inv, "lines", 1, "wantedPence"), 500_00)
	w.contains("problem", at(inv, "problem"), "Support, January 2026 is open again")
	d.issue(id, 409)
	d.edit(id, 204, "Changed while waiting", off("Goodwill", 500_00), percentOff("Loyalty", 1000))

	// Closed again, it goes back where it was and the discounts with it.
	w.expect("same draft", d.close(support, "2026-01"), id)
	inv = d.invoice(id)
	w.expect("back", at(inv, "subtotalPence"), 580_00)
	w.expect("order", partNames(inv), "Support, Advice")
	w.expect("problem", at(inv, "problem"), nil)

	// Moving most of it out leaves less than the discount.
	d.moveOut(id, 0, 200)
	inv = d.invoice(id)
	w.expect("none left", at(inv, "subtotalPence"), 0)
	w.contains("problem", at(inv, "problem"), "more than the £200.00 charged")
	d.issue(id, 409)
	d.edit(id, 204, "Note", off("Goodwill", 50_00))
	w.expect("fixed", at(d.invoice(id), "subtotalPence"), 150_00)

	// A place can be given up, and the draft goes if that was all.
	d.call("POST", "/api/agreements/"+advice+"/reopen", nil, 204)
	w.expect("deleted", at(d.moveOut(id, 0, 200), "invoice"), nil)
	d.call("GET", "/api/invoices/"+id, nil, 404)
	if again := d.close(advice, "2026-01"); again == id || again == "null" {
		t.Errorf("Advice went on draft %s", again)
	}
}

func TestOneInvoiceForEverything(t *testing.T) {
	w := newWorld(t, "2026-02-02")
	priya := w.admin()
	maya := w.join(priya, "maya@example.com", "member")
	d := priya.desk(obj{"combineInvoices": true})
	support, advice, site := d.retainer("Support", 1000_00), d.retainer("Advice", 200_00), d.fixed("Site", 300_00)
	id := d.close(support, "2026-01")
	w.expect("still to close", at(d.invoice(id), "unclosed"), []string{"Advice, January 2026"})
	d.edit(id, 204, "", percentOff("Loyalty", 1000))
	out := d.call("POST", "/api/agreements/"+advice+"/close", closing("2026-01", 0, 0), 200)
	w.expect("joined", at(out, "invoice"), obj{"id": json.RawMessage(id), "status": "draft", "number": nil, "joined": true, "fixed": true})
	d.call("POST", "/api/invoices/"+id+"/issue", obj{"revision": 1}, 409) // seen without Advice
	inv := d.invoice(id)
	w.expect("lines", amounts(inv), "Monthly fee, January 2026 100000, Monthly fee, January 2026 20000, Loyalty, 10% of £1,000.00 -10000")
	w.expect("closed", at(inv, "unclosed"), nil)

	// Hidden, or told not to, it takes no more.
	d.call("PUT", "/api/invoices/"+id+"/options", obj{"inPortal": false}, 204)
	other := d.bill(site)
	w.expect("a new draft", other != id, true)
	d.call("PUT", "/api/invoices/"+other+"/options", obj{"joins": false}, 204)
	w.travel("2026-03-02")
	third := d.close(support, "2026-02")
	w.expect("another new draft", third != id && third != other, true)
	w.expect("and then that one", d.close(advice, "2026-02"), third)

	// Names have their months when they differ.
	d.combine(third, 204, id)
	row := at(d.get("/api/invoices"), 0)
	w.expect("name", at(row, "agreementName"), "Support January 2026, Support February 2026, Advice January 2026 and Advice February 2026")
	w.expect("month", at(row, "month"), nil)
	w.expect("hidden", at(row, "hidden"), true)

	// People without money do not hear of it.
	success := priya.team("Success", false, maya)
	priya.call("PUT", "/api/clients/"+d.client+"/teams/"+success, obj{"ownerId": nil}, 204)
	noMoney(t, "/api/clients", maya.get("/api/clients"))
	maya.call("GET", "/api/invoices/"+third, nil, 404)
	for _, r := range []struct{ method, path string }{{"PUT", "/draft"}, {"POST", "/combine"}, {"POST", "/move-out"}, {"POST", "/redraft"}, {"PUT", "/options"}} {
		maya.call(r.method, "/api/invoices/"+third+r.path, obj{}, 403)
	}
}

func TestHidingAnInvoice(t *testing.T) {
	w := newWorld(t, "2026-02-02")
	priya := w.admin()
	smtp := priya.mail(obj{"reminders": true})
	d := priya.desk(nil)
	support, advice := d.retainer("Support", 1000_00), d.retainer("Advice", 200_00)
	ana := priya.contact(d.client, "ana@example.com")
	id, shown := d.close(support, "2026-01"), d.close(advice, "2026-01")
	d.edit(id, 204, "Thank you", percentOff("Loyalty", 1000))
	d.issue(id, 204)
	d.issue(shown, 204)
	path, preview := "/api/portal/invoices/", "/api/clients/"+d.client+"/portal/preview/invoices/"

	// The client sees the discount and the note, and nothing of our own.
	page := ana.get(path + id)
	w.expect("note", at(page, "note"), "Thank you")
	w.expect("total", at(page, "totalPence"), 900_00)
	for _, key := range []string{"revision", "inPortal", "portalOpen", "clientId", "agreementId", "joins", "others"} {
		if strings.Contains(str(page), `"`+key+`"`) || strings.Contains(str(ana.get("/api/portal/home")), `"hidden"`) {
			t.Errorf("the portal says %s: %s", key, str(page))
		}
	}
	w.expect("owed", at(ana.get("/api/portal/home"), "unpaidPence"), 1100_00)
	send := func() string {
		t.Helper()
		d.call("POST", "/api/invoices/"+id+"/email", obj{"to": []string{"ana@example.com"}, "message": "Here it is."}, 204)
		sent := w.deliver(smtp)
		w.expect("sent", len(sent), 1)
		return sent[0].Text
	}
	w.contains("email", send(), "/portal/invoices/"+id)

	// Hidden, it is nowhere, and says so the same way as one never made.
	d.call("PUT", "/api/invoices/"+id+"/options", obj{"inPortal": false}, 204)
	never := str(ana.call("GET", path+"9999", nil, 404))
	for _, p := range []string{path + id, path + id + "/pdf"} {
		w.expect(p, str(ana.call("GET", p, nil, 404)), never)
	}
	d.call("GET", preview+id, nil, 404)
	d.call("GET", preview+id+"/pdf", nil, 404)
	home := ana.get("/api/portal/home")
	w.expect("listed", len(at(home, "invoices").([]any)), 1)
	w.expect("owed", at(home, "unpaidPence"), 200_00)
	if text := send(); strings.Contains(text, "/portal/") {
		t.Errorf("the email leads to a hidden invoice: %s", text)
	}
	w.expect("staff see it is hidden", at(d.get("/api/invoices"), 1, "hidden"), true)

	// Reminders still go, without the button.
	w.travel("2026-03-12") // ten days late, in the morning
	reminded := 0
	for _, m := range w.deliver(smtp) {
		if strings.Contains(m.Subject, "0001") {
			reminded++
			if strings.Contains(m.Text, "/portal/") {
				t.Errorf("the reminder leads to a hidden invoice: %s", m.Text)
			}
		}
	}
	w.expect("reminded", reminded, 1)

	// What is made from it is hidden too.
	d.mark(id, "void", 204)
	d.call("PUT", "/api/invoices/"+id+"/options", obj{"inPortal": true}, 409)
	again := str(at(d.call("POST", "/api/invoices/"+id+"/redraft", nil, 200), "id"))
	w.expect("drafted again", at(d.invoice(again), "inPortal"), false)
	d.call("POST", "/api/agreements/"+support+"/reopen", nil, 204)
	w.expect("closed again", d.close(support, "2026-01"), again)
	d.combine(d.close(support, "2026-02"), 204, again)
	d.combine(d.close(advice, "2026-02"), 204, str(at(d.get("/api/invoices"), 1, "id")))
	joined := str(at(d.get("/api/invoices"), 0, "id"))
	w.expect("combined", at(d.invoice(joined), "inPortal"), false)
	d.moveOut(joined, 1, 200)
	w.expect("moved out", at(d.invoice(str(at(d.get("/api/invoices"), 0, "id"))), "inPortal"), false)
	w.contains("log", strings.Join(priya.activity(""), "\n"), "Hid invoice 0001 to Harbour from the portal")
}

func TestACombinedPDF(t *testing.T) {
	w := newWorld(t, "2026-04-02")
	priya := w.admin()
	agreement, project := harbour(priya, nil)
	client := str(at(priya.get("/api/agreements/"+agreement), "clientId"))
	d := desk{priya, client}
	site := d.fixed("Site", 300_00)
	id := d.bill(site)
	drafts := []string{}
	for i, month := range []string{"2026-01", "2026-02", "2026-03"} {
		used := (i + 1) * 300
		priya.add("/api/time", entry(project, month+"-05", used))
		balance := []int{-300, -300, 0}[i]
		drafts = append(drafts, str(at(priya.call("POST", "/api/agreements/"+agreement+"/close", closing(month, used, balance), 200), "invoice", "id")))
	}
	d.combine(id, 204, drafts...)
	d.edit(id, 204, "A note", added("Books", 5_00), percentOff("Loyalty", 1250))
	d.issue(id, 204)
	inv := d.invoice(id)
	w.expect("statements", at(inv, "parts", 0, "statement"), nil)
	w.expect("settled", at(inv, "parts", 3, "statement", "settled"), true)
	priya.call("GET", "/api/invoices/"+id+"/pdf", nil, 200)
}

// People working on the same drafts at once never lose or repeat a charge.
func TestDraftsUnderPressure(t *testing.T) {
	w := newWorld(t, "2026-02-02")
	priya := w.admin()
	d := priya.desk(obj{"combineInvoices": true})
	agreements := []string{}
	for i := range 6 {
		agreements = append(agreements, d.retainer(fmt.Sprintf("Agreement %d", i), 100_00))
	}
	try := func(method, path string, body any) {
		// Whether it works depends on who was first. It must never fail badly.
		data, err := json.Marshal(body)
		if err != nil {
			t.Error(err)
			return
		}
		req, err := http.NewRequest(method, address+path, bytes.NewReader(data))
		if err != nil {
			t.Error(err)
			return
		}
		res, err := priya.http.Do(req)
		if err != nil {
			t.Error(err)
			return
		}
		defer res.Body.Close()
		if res.StatusCode >= 500 {
			t.Errorf("%s %s: %d", method, path, res.StatusCode)
		}
	}
	var wg sync.WaitGroup
	for i, a := range agreements {
		wg.Go(func() {
			for round := range 6 {
				try("POST", "/api/agreements/"+a+"/close", closing("2026-01", 0, 0))
				id := int64(i + round + 1)
				path := fmt.Sprintf("/api/invoices/%d", id)
				try("PUT", path+"/draft", obj{"revision": round, "lines": []obj{percentOff("Less", 1000)}})
				try("POST", path+"/combine", obj{"revision": round, "drafts": []obj{{"id": id + 1, "revision": 0}}})
				try("POST", path+"/move-out", obj{"revision": round + 1, "part": i + 1})
				try("POST", path+"/issue", obj{"revision": round + 1})
				try("PUT", path+"/status", obj{"status": "void"})
				try("POST", path+"/redraft", nil)
				if round < 5 {
					try("POST", "/api/agreements/"+a+"/reopen", nil)
				}
			}
		})
	}
	wg.Wait()
	var wrong int
	if err := w.pool.QueryRow(t.Context(), `
		SELECT (SELECT count(*) FROM invoices i WHERE NOT EXISTS (SELECT 1 FROM invoice_parts p WHERE p.invoice_id = i.id))
			+ (SELECT count(*) FROM (SELECT sum(amount_pence) AS n FROM invoice_lines GROUP BY invoice_id) x WHERE n < 0)
			+ (SELECT count(*) FROM invoice_parts p JOIN invoices i ON i.id = p.invoice_id WHERE p.live <> (i.status <> 'void'))
			+ (SELECT count(*) FROM invoice_parts p WHERE p.live AND p.drafted_at IS NOT NULL
				AND NOT EXISTS (SELECT 1 FROM periods x WHERE x.agreement_id = p.agreement_id AND x.month = p.month AND x.closed_at = p.drafted_at))`).Scan(&wrong); err != nil {
		t.Fatal(err)
	}
	w.expect("wrong", wrong, 0)
}

// Whatever a discount could not take off its own draft, it never takes off
// what is combined with it.
func TestCombiningNeverChangesTheTotal(t *testing.T) {
	w := newWorld(t, "2026-02-02")
	d := w.admin().desk(nil)
	support, advice := d.retainer("Support", 1000_00), d.retainer("Advice", 200_00)
	id := d.close(support, "2026-01")
	d.combine(id, 204, d.close(advice, "2026-01"))
	d.edit(id, 204, "", off("Goodwill", 500_00))
	d.moveOut(id, 0, 200) // Support, so £200 is left to take £500 from
	site := d.bill(d.fixed("Site", 3000_00))
	w.expect("left", at(d.invoice(id), "subtotalPence"), 0)
	d.combine(site, 409, id)
	d.combine(id, 409, site)

	// Nor does it join by itself.
	d.call("PUT", "/api/clients/"+d.client, obj{"name": "Harbour", "combineInvoices": true}, 204)
	extra := d.bill(d.fixed("Extra", 40_00))
	w.expect("joined another", extra, site)
	w.expect("untouched", amounts(d.invoice(id)), "Monthly fee, January 2026 20000, Goodwill -20000")

	// Rounding leaves the last of these a penny short, and it stays so.
	d.call("PUT", "/api/clients/"+d.client, obj{"name": "Harbour", "combineInvoices": false}, 204)
	pennies := d.bill(d.fixed("Pennies", 1_50))
	long := strings.Repeat("é", 200)
	d.edit(pennies, 204, "", percentOff(long, 3300), percentOff("B", 3300), off("C", 51))
	ten := d.bill(d.fixed("Ten", 10_00))
	d.combine(ten, 204, pennies)
	inv := d.invoice(ten)
	w.expect("total", at(inv, "subtotalPence"), 10_00)
	w.contains("first", at(inv, "lines", 2, "description"), "é…, 33% of £1.50")
	// Its wording was made to fit, so the draft can still be saved.
	list := []obj{}
	for _, l := range at(inv, "lines").([]any)[2:] {
		list = append(list, obj{"kind": "discount", "description": at(l, "description"), "amountPence": json.RawMessage(strings.TrimPrefix(str(at(l, "amountPence")), "-"))})
	}
	d.edit(ten, 204, "Thank you", list...)

	// No price is large enough to wrap round. One like this can only be from
	// before there was a limit.
	huge, vast := d.fixed("Huge", 1), d.fixed("Vast", 1)
	if _, err := w.pool.Exec(t.Context(), `UPDATE agreements SET fixed_fee_pence = 9000000000000000000 WHERE id IN ($1, $2)`, huge, vast); err != nil {
		t.Fatal(err)
	}
	d.combine(d.bill(huge), 422, d.bill(vast))
}

// A percentage that is saved while other charges are on their way to the draft
// is not fixed before what it is of is known.
func TestADiscountWhileAMonthIsClosing(t *testing.T) {
	w := newWorld(t, "2026-02-02")
	d := w.admin().desk(obj{"combineInvoices": true})
	support, advice, care := d.retainer("Support", 1000_00), d.retainer("Advice", 200_00), d.retainer("Care", 50_00)
	id := d.close(support, "2026-01")
	d.close(advice, "2026-01")
	d.call("POST", "/api/agreements/"+support+"/reopen", nil, 204)
	tx, err := w.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(t.Context())
	if _, err := tx.Exec(t.Context(), `SELECT 1 FROM invoices WHERE id = $1 FOR UPDATE`, id); err != nil {
		t.Fatal(err)
	}
	closed := make(chan string)
	go func() { closed <- d.close(care, "2026-01") }()
	for range 200 {
		var waiting bool
		if err := w.pool.QueryRow(t.Context(), `SELECT EXISTS (SELECT 1 FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock')`).Scan(&waiting); err != nil {
			t.Fatal(err)
		} else if waiting {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := tx.Exec(t.Context(), `INSERT INTO invoice_lines (invoice_id, position, kind, description, amount_pence, percent_bp)
		VALUES ($1, 0, 'discount', 'Loyalty', -2000, 1000)`, id); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	w.expect("on another draft", <-closed != id, true)
	d.close(support, "2026-01")
	w.expect("a tenth of both", at(d.invoice(id), "subtotalPence"), 1080_00)
}

// An invoice that was voided is on Month end until it is billed again, however
// many months were closed since.
func TestVoidedAndForgotten(t *testing.T) {
	w := newWorld(t, "2026-02-02")
	d := w.admin().desk(nil)
	support := d.retainer("Support", 1000_00)
	id, site := d.close(support, "2026-01"), d.bill(d.fixed("Site", 300_00))
	d.combine(id, 204, site)

	// Whoever issues it has to know that it is hidden, or no longer is.
	seen := d.revised(id, nil)
	d.call("PUT", "/api/invoices/"+id+"/options", obj{"inPortal": false}, 204)
	d.call("POST", "/api/invoices/"+id+"/issue", seen, 409)

	// Two people at once issue it once.
	body, err := json.Marshal(d.revised(id, nil))
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var worked atomic.Int32
	for range 4 {
		wg.Go(func() {
			res, err := d.http.Post(address+"/api/invoices/"+id+"/issue", "application/json", bytes.NewReader(body))
			if err != nil {
				t.Error(err)
				return
			}
			defer res.Body.Close()
			if res.StatusCode == http.StatusNoContent {
				worked.Add(1)
			}
		})
	}
	wg.Wait()
	w.expect("issued", int(worked.Load()), 1)
	d.mark(id, "void", 204)

	names := func() string {
		out := []string{}
		for _, u := range at(d.get("/api/month-end"), "uninvoiced").([]any) {
			out = append(out, at(u, "name").(string))
		}
		return strings.Join(out, "; ")
	}
	w.expect("January is in the list itself", names(), "Site")
	w.travel("2026-03-02")
	w.expect("once February is ready", names(), "Support, January 2026; Site")
	d.close(support, "2026-02")
	w.expect("once February is closed", names(), "Support, January 2026; Site")

	// What was kept from the client stays so on the next invoice for it.
	w.expect("hidden", at(d.invoice(d.bill(str(at(d.invoice(id), "parts", 1, "agreementId")))), "inPortal"), false)
	w.expect("without what is on a draft", names(), "Support, January 2026")
	d.call("POST", "/api/invoices/"+id+"/redraft", nil, 200)
	w.expect("all of it", names(), "")
}

// Combining can move a charge to an invoice that was made before the one it
// was on. What counts is the one it was on last.
func TestTheLastInvoiceIsNotTheNewest(t *testing.T) {
	w := newWorld(t, "2026-02-02")
	d := w.admin().desk(nil)
	audit, brand := d.fixed("Audit", 100_00), d.fixed("Brand", 200_00)
	old := d.bill(audit)
	first := d.bill(brand)
	d.edit(first, 204, "", off("Goodwill", 50_00))
	d.issue(first, 204)
	d.mark(first, "void", 204)
	again := str(at(d.call("POST", "/api/invoices/"+first+"/redraft", nil, 200), "id"))
	d.call("PUT", "/api/invoices/"+old+"/options", obj{"inPortal": false}, 204)
	d.combine(old, 204, again)
	d.issue(old, 204)
	d.mark(old, "void", 204)
	for _, u := range at(d.get("/api/month-end"), "uninvoiced").([]any) {
		w.expect("leads to", str(at(u, "invoice", "id")), old)
	}
	// The first would give the discount a second time.
	w.expect("first", at(d.invoice(first), "canRedraft"), nil)
	d.call("POST", "/api/invoices/"+first+"/redraft", nil, 409)
	w.expect("still hidden", at(d.invoice(d.bill(brand)), "inPortal"), false)
}

// Reopening a month forgets nothing about its draft that was decided there.
func TestReopenedDraftKeepsWhatWasDecided(t *testing.T) {
	w := newWorld(t, "2026-02-02")
	d := w.admin().desk(nil)
	support := d.retainer("Support", 1000_00)
	first := d.close(support, "2026-01")
	d.call("PUT", "/api/invoices/"+first+"/options", obj{"inPortal": false}, 204)
	d.issue(first, 204)
	d.mark(first, "void", 204)
	d.call("POST", "/api/agreements/"+support+"/reopen", nil, 204)

	// The next one starts hidden, until somebody shows it.
	id := d.close(support, "2026-01")
	w.expect("hidden", at(d.invoice(id), "inPortal"), false)
	d.call("PUT", "/api/invoices/"+id+"/options", obj{"inPortal": true}, 204)
	d.call("POST", "/api/agreements/"+support+"/reopen", nil, 204)
	w.expect("the same draft", d.close(support, "2026-01"), id)
	w.expect("still shown", at(d.invoice(id), "inPortal"), true)

	// A discount of a fixed amount stays, and whoever closes it is told.
	d.edit(id, 204, "", off("Goodwill", 50_00))
	d.call("POST", "/api/agreements/"+support+"/reopen", nil, 204)
	item := at(d.get("/api/month-end"), "items", 0)
	out := d.call("POST", "/api/agreements/"+support+"/close", obj{"month": "2026-01", "usedMinutes": at(item, "line", "usedMinutes"), "balanceMinutes": at(item, "window", "balanceMinutes")}, 200)
	w.expect("kept", at(out, "invoice", "kept"), true)
	w.expect("subtotal", at(d.invoice(id), "subtotalPence"), 950_00)
}
