package httpapi

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
	"testing"
)

func company(changes obj) obj {
	out := obj{
		"companyName": "Marlow", "address": "14 Quay Street", "companyNumber": "99999999", "paymentDetails": "By transfer", "paymentDays": 30,
		"taxLabel": "VAT", "taxNumber": "GB 1", "taxRateBasisPoints": 2000, "nextInvoice": 101,
	}
	for k, v := range changes {
		out[k] = v
	}
	return out
}

// file returns a CSV as it is sent.
func (p *person) file(path string) string {
	p.w.t.Helper()
	res, err := p.http.Get(address + path)
	if err != nil {
		p.w.t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 || !strings.HasPrefix(res.Header.Get("Content-Type"), "text/csv") ||
		!strings.Contains(res.Header.Get("Content-Disposition"), "attachment") {
		p.w.t.Fatalf("%s: %d %v %s", path, res.StatusCode, res.Header, body)
	}
	return string(body)
}

// download returns a CSV as rows.
func (p *person) download(path string) [][]string {
	p.w.t.Helper()
	rows, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(p.file(path), "\ufeff"))).ReadAll()
	if err != nil {
		p.w.t.Fatal(err)
	}
	return rows
}

// What the activity log says, newest first.
func (p *person) activity(query string) []string {
	p.w.t.Helper()
	out := []string{}
	for _, e := range at(p.get("/api/activity"+query), "events").([]any) {
		out = append(out, at(e, "actor").(string)+": "+at(e, "summary").(string))
	}
	return out
}

func TestInvoiceDetails(t *testing.T) {
	w := newWorld(t, "2026-02-02")
	priya := w.admin()
	priya.call("PUT", "/api/settings", company(obj{"nextInvoice": 0}), 422)
	priya.call("PUT", "/api/settings", company(nil), 204)
	agreement, _ := harbour(priya, obj{"kind": "monthly"})
	client := str(at(priya.get("/api/agreements/"+agreement), "clientId"))
	details := obj{"name": "Harbour", "contactName": "Ana", "contactEmail": "", "address": "", "active": true, "reference": "PO 4471", "paymentDays": 366}
	priya.call("PUT", "/api/clients/"+client, details, 422)
	details["paymentDays"] = 14
	priya.call("PUT", "/api/clients/"+client, details, 204)

	id := str(at(priya.call("POST", "/api/agreements/"+agreement+"/close", closing("2026-01", 0, -600), 200), "invoice", "id"))
	check := func(when string) {
		t.Helper()
		inv := priya.get("/api/invoices/" + id)
		for key, want := range map[string]any{
			"reference": "PO 4471", "companyNumber": "99999999", "taxNumber": "GB 1",
			"subtotalPence": 1000_00, "taxPence": 200_00, "totalPence": 1200_00,
		} {
			w.expect(key+" "+when, at(inv, key), want)
		}
	}
	check("on a draft")
	priya.call("POST", "/api/invoices/"+id+"/issue", obj{"revision": 0}, 204)
	details["reference"] = "PO 5000"
	priya.call("PUT", "/api/clients/"+client, details, 204)
	priya.call("PUT", "/api/settings", company(obj{"taxNumber": "GB 2", "companyNumber": "", "nextInvoice": 500}), 204)
	check("once issued")
	w.expect("numbers carry on from the last system", at(priya.get("/api/invoices/"+id), "number"), 101)
	w.expect("the client's own payment days", at(priya.get("/api/invoices/"+id), "dueOn"), "2026-02-16")

	// The number cannot go back over one that has been used.
	priya.call("PUT", "/api/settings", company(obj{"nextInvoice": 101}), 409)
	priya.call("PUT", "/api/settings", company(obj{"nextInvoice": 102}), 204)

	w.travel("2026-02-12")
	priya.call("PUT", "/api/invoices/"+id+"/status", obj{"status": "paid"}, 204)
	w.expect("paid on", at(priya.get("/api/invoices/"+id), "paidOn"), "2026-02-12")
	rows := priya.download("/api/invoices.csv?from=2026-02-02&to=2026-02-02")
	w.expect("invoice CSV", rows[1:], [][]string{{
		"0101", "paid", "Harbour", "PO 4471", "Support", "2026-01", "2026-02-02", "2026-02-16", "2026-02-12", "1000.00", "20.00", "200.00", "1200.00",
	}})
	w.expect("outside the dates", len(priya.download("/api/invoices.csv?from=2026-02-03&to=2026-12-31")), 1)
	priya.call("GET", "/api/invoices.csv", nil, 400)
	priya.call("PUT", "/api/invoices/"+id+"/status", obj{"status": "issued"}, 204)
	w.expect("not paid after all", at(priya.get("/api/invoices/"+id), "paidOn"), nil)
}

func TestTimeReport(t *testing.T) {
	w := newWorld(t, "2026-03-20")
	priya := w.admin()
	sam := w.join(priya, "sam@example.com", "member")
	tom := w.join(priya, "tom@example.com", "member")
	_, project := harbour(priya, nil, sam, tom)
	internal := priya.add("/api/projects", obj{"name": "Internal", "memberIds": []int64{sam.id}})
	sam.add("/api/time", entry(project, "2026-01-05", 90))
	tom.add("/api/time", entry(project, "2026-01-06", 60))
	odd := entry(internal, "2026-01-07", 15)
	odd["billable"], odd["description"] = false, `=HYPERLINK("http://example.com"), "quoted"`
	sam.add("/api/time", odd)

	all := "/api/reports/time?from=2026-01-01&to=2026-01-31"
	report := priya.get(all)
	w.expect("total", at(report, "totalMinutes"), 165)
	w.expect("billable", at(report, "billableMinutes"), 150)
	client := str(at(priya.get("/api/clients"), 0, "id"))
	w.expect("clients", at(report, "rows"), []obj{
		{"key": client, "name": "Harbour", "detail": "", "count": 2, "totalMinutes": 150, "billableMinutes": 150},
		{"key": "", "name": "", "detail": "", "count": 1, "totalMinutes": 15, "billableMinutes": 0},
	})
	nested := priya.get(all + "&group=person&then=project&across=month")
	w.expect("columns", at(nested, "columns"), []string{"2026-01"})
	w.expect("Sam's projects", at(nested, "rows", 0, "rows"), []obj{
		{"key": project, "name": "Website", "detail": "Harbour", "count": 1, "totalMinutes": 90, "billableMinutes": 90, "cells": []int{90}},
		{"key": internal, "name": "Internal", "detail": "", "count": 1, "totalMinutes": 15, "billableMinutes": 0, "cells": []int{15}},
	})
	for _, bad := range []string{"&group=colour", "&group=client&then=client", "&across=year"} {
		priya.call("GET", all+bad, nil, 422)
	}
	w.expect("days", at(priya.get(all+"&group=day"), "rows", 0, "key"), "2026-01-05")
	w.expect("a gap is not hidden", at(priya.get("/api/reports/time?from=2026-01-04&to=2026-01-31"), "trend", "points", 0), obj{"key": "2026-01-04", "totalMinutes": 0, "billableMinutes": 0})
	before := at(priya.get("/api/reports/time?from=2026-02-01&to=2026-02-28"), "before")
	w.expect("the month before", before, obj{"from": "2026-01-01", "to": "2026-01-31", "totalMinutes": 165, "billableMinutes": 150})
	before = at(priya.get("/api/reports/time?from=2026-01-07&to=2026-01-08"), "before")
	w.expect("the two days before", before, obj{"from": "2026-01-05", "to": "2026-01-06", "totalMinutes": 150, "billableMinutes": 150})
	for query, want := range map[string]int{
		"&user=" + str(sam.id): 105, "&project=" + internal: 15, "&client=" + client: 150, "&billable=false": 15,
		"&billable=true&user=" + str(tom.id): 60,
	} {
		w.expect(query, at(priya.get(all+query), "totalMinutes"), want)
	}
	priya.call("GET", all+"&billable=maybe", nil, 400)
	priya.call("GET", all+"&client=x", nil, 400)
	priya.call("GET", "/api/reports/time?from=2026-01-01&to=2032-01-01", nil, 422)

	rows := priya.download(strings.Replace(all, "time?", "time.csv?", 1) + "&billable=false")
	w.expect("CSV", rows, [][]string{
		{"Date", "Person", "Client", "Project", "Agreement", "Description", "Hours", "Billable", "Counts in", "Locked", "Minutes"},
		{"2026-01-07", "Sam", "", "Internal", "", `'=HYPERLINK("http://example.com"), "quoted"`, "0.25", "No", "2026-01", "No", "15"},
	})
}

func TestTimeCSVKeepsLengths(t *testing.T) {
	w := newWorld(t, "2026-03-20")
	priya := w.admin()
	sam := w.join(priya, "sam@example.com", "member")
	_, project := harbour(priya, nil, sam)
	for i, minutes := range []int{20, 20, 20, 1, 7, 59, 61, 100, 1439, 1440} {
		sam.add("/api/time", entry(project, fmt.Sprintf("2026-01-%02d", i+1), minutes))
	}
	sum := func(rows [][]string) (total int) {
		t.Helper()
		last := len(rows[0]) - 1
		w.expect("the last column", rows[0][last], "Minutes")
		for _, row := range rows[1:] {
			n, err := strconv.Atoi(row[last])
			if err != nil {
				t.Fatal(err)
			}
			total += n
		}
		return total
	}
	thirds := priya.download("/api/reports/time.csv?from=2026-01-01&to=2026-01-03")
	w.expect("hours, as before", thirds[1][6], "0.33")
	w.expect("three entries of 20 minutes", sum(thirds), 60)
	dates := "from=2026-01-01&to=2026-01-31"
	w.expect("the total in the app", sum(priya.download("/api/reports/time.csv?"+dates)), at(priya.get("/api/reports/time?"+dates), "totalMinutes"))

	// Imported again, every entry is as long as it was.
	lengths := func() []any {
		out := []any{}
		for _, e := range sam.times("2026-01-01", "2026-01-31") {
			out = append(out, []any{at(e, "workedOn"), at(e, "minutes")})
		}
		return out
	}
	file, before := priya.file("/api/reports/time.csv?"+dates), lengths()
	for _, e := range sam.times("2026-01-01", "2026-01-31") {
		sam.call("DELETE", "/api/time/"+str(at(e, "id")), nil, 204)
	}
	w.expect("deleted", len(lengths()), 0)
	w.expect("imported", counts(priya.saveFile("time", file, "")), "10 0 0")
	w.expect("lengths", lengths(), before)
}

func TestActivity(t *testing.T) {
	w := newWorld(t, "2026-02-02")
	priya := w.admin()
	w.expect("setting up", priya.activity(""), []string{"Priya: Signed in with a password", "Priya: Set up Hoursettle for Marlow"})
	grace, sam := w.join(priya, "grace@example.com", "manager"), w.join(priya, "sam@example.com", "member")
	agreement, project := harbour(grace, nil, sam)

	time := sam.add("/api/time", entry(project, "2026-01-05", 90))
	sam.call("PUT", "/api/time/"+time, entry(project, "2026-01-05", 120), 204)
	w.expect("their own time is not logged", priya.activity("?area=time"), []string{})
	grace.call("PUT", "/api/time/"+time, entry(project, "2026-01-05", 60), 204)
	w.expect("someone else's is, as it was", priya.activity("?area=time"), []string{"Sam: Changed 2 hours logged by Sam on 5 January 2026: Work"})

	w.expect("to close", at(grace.get("/api/dashboard"), "toClose"), 1)
	id := str(at(grace.call("POST", "/api/agreements/"+agreement+"/close", closing("2026-01", 60, -540), 200), "invoice", "id"))
	w.expect("none left", at(grace.get("/api/dashboard"), "toClose"), 0)
	grace.call("POST", "/api/invoices/"+id+"/issue", obj{"revision": 0}, 204)
	grace.call("POST", "/api/invoices/"+id+"/issue", obj{"revision": 0}, 409) // refused, so not logged
	grace.call("PUT", "/api/invoices/"+id+"/status", obj{"status": "void"}, 204)
	grace.call("POST", "/api/agreements/"+agreement+"/reopen", nil, 204)
	w.expect("billing", priya.activity("?area=billing"), []string{
		"Sam: Reopened January 2026 for Harbour, Support",
		"Sam: Voided invoice 0001 to Harbour",
		"Sam: Issued invoice 0001 to Harbour",
		"Sam: Closed January 2026 for Harbour, Support",
		"Sam: Added the agreement Harbour, Support, from 1 January 2026",
	})

	priya.call("PUT", "/api/settings", company(nil), 204)
	priya.call("PUT", "/api/settings", company(nil), 204) // nothing changed
	w.expect("settings", priya.activity("?area=company")[0],
		"Priya: Changed the company's address, company number, payment details, tax and next invoice number")
	w.expect("said once", len(priya.activity("?area=company")), 2)

	priya.call("PUT", "/api/people/"+str(sam.id), obj{"role": "manager", "active": false}, 204)
	w.expect("access", priya.activity("?area=people")[:2], []string{
		"Priya: Turned off the account of Sam", "Priya: Made Sam a manager instead of a member",
	})

	// Long logs come in pages with nothing missed or repeated.
	for i := range 130 {
		priya.add("/api/clients", obj{"name": "Client " + str(i)})
	}
	seen, query := map[string]bool{}, ""
	for range 3 {
		page := priya.get("/api/activity" + query)
		for _, e := range at(page, "events").([]any) {
			seen[str(at(e, "id"))] = true
			query = "?before=" + str(at(e, "id"))
		}
		if at(page, "more") == false {
			break
		}
	}
	// Set up 2, two people joining 6, Harbour 3, time 1, months and
	// invoices 4, settings 1, Sam 2, and the clients just added.
	w.expect("events seen", len(seen), 19+130)
}
