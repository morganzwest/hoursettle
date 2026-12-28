package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

// excel downloads an Excel file.
func (p *person) excel(path string) *excelize.File {
	p.w.t.Helper()
	res, err := p.http.Get(address + path)
	if err != nil {
		p.w.t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 || !strings.Contains(res.Header.Get("Content-Disposition"), ".xlsx") {
		p.w.t.Fatalf("%s: %d %s", path, res.StatusCode, body)
	}
	f, err := excelize.OpenReader(bytes.NewReader(body))
	if err != nil {
		p.w.t.Fatal(err)
	}
	p.w.t.Cleanup(func() { f.Close() })
	return f
}

// table returns a sheet as people see it.
func table(t *testing.T, f *excelize.File, sheet string) [][]string {
	t.Helper()
	rows, err := f.GetRows(sheet)
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func TestExport(t *testing.T) {
	w := newWorld(t, "2026-04-20")
	priya := w.admin()
	priya.call("PUT", "/api/settings", company(nil), 204)
	sam := w.join(priya, "sam@example.com", "member")
	agreement, project := harbour(priya, nil, sam)
	client := str(at(priya.get("/api/projects"), 0, "clientId"))
	internal := priya.add("/api/projects", obj{"name": "Internal", "memberIds": []int64{sam.id}})
	for day, minutes := range map[string]int{"2026-01-05": 540, "2026-02-05": 900, "2026-03-05": 480} {
		sam.add("/api/time", entry(project, day, minutes))
	}
	odd := entry(internal, "2026-01-07", 15)
	odd["billable"], odd["description"] = false, "=1+1"
	sam.add("/api/time", odd)
	invoice := ""
	for _, c := range []obj{closing("2026-01", 540, -60), closing("2026-02", 900, 240), closing("2026-03", 480, 120)} {
		invoice = str(at(priya.call("POST", "/api/agreements/"+agreement+"/close", c, 200), "invoice", "id"))
		priya.call("POST", "/api/invoices/"+invoice+"/issue", obj{"revision": 0}, 204)
	}
	priya.call("PUT", "/api/invoices/"+invoice+"/status", obj{"status": "paid"}, 204)

	quarter := "from=2026-01-01&to=2026-03-31"
	report := priya.get("/api/reports/agreements?" + quarter)
	row := at(report, "rows", 0)
	for key, want := range map[string]any{
		"allowedMinutes": 1800, "usedMinutes": 1920, "billedMinutes": 120, "feesPence": 3000_00, "extraPence": 200_00, "perHourPence": 100_00, "openMonths": 0,
	} {
		w.expect(key, at(row, key), want)
	}
	w.expect("part of the quarter", at(priya.get("/api/reports/agreements?from=2026-02-01&to=2026-02-28"), "rows", 0, "extraPence"), 0)

	money := priya.get("/api/reports/invoices?from=2026-04-01&to=2026-04-30")
	w.expect("invoiced", at(money, "subtotalPence"), 3200_00)
	w.expect("owed", at(money, "owedTotal", "totalPence"), 2400_00)
	w.expect("not late", at(money, "owedTotal", "latePence", 0), 2400_00)
	w.expect("days to pay", at(money, "daysToPay"), 0)
	w.travel("2026-06-25") // due on 20 May
	priya.call("POST", "/api/login", obj{"email": "priya@example.com", "password": password}, 200)
	w.expect("36 days late", at(priya.get("/api/reports/invoices?from=2026-04-01&to=2026-04-30"), "owedTotal", "latePence"), []int{0, 0, 2400_00, 0, 0})
	w.expect("another client", at(priya.get("/api/reports/invoices?from=2026-04-01&to=2026-04-30&client=999"), "count"), 0)

	f := priya.excel("/api/reports/export.xlsx?from=2026-01-01&to=2026-04-30&group=client&then=project&across=month")
	w.expect("sheets", f.GetSheetList(), []string{
		"Summary", "By client and project", "Clients", "Projects", "People", "Clients by month", "Agreements", "Agreements by month",
		"Invoices", "Unpaid", "Time entries", "Harbour",
	})
	w.expect("grouped", table(t, f, "By client and project"), [][]string{
		{"Client", "Project", "Jan 2026", "Feb 2026", "Mar 2026", "Hours", "Billable hours", "Billable share", "Entries"},
		{"Harbour", "Website", "9.00", "15.00", "8.00", "32.00", "32.00", "100%", "3"},
		{"Internal", "Internal", "0.25", "0.00", "0.00", "0.25", "0.00", "0%", "1"},
		{"Total", "", "9.25", "15.00", "8.00", "32.25", "32.00", "99%", "4"},
	})
	w.expect("agreements", table(t, f, "Agreements")[1], []string{
		"Harbour", "Support", "Averaged hours", "40.00", "32.00", "2.00", "0.00", "£4,000.00", "£200.00", "£4,200.00", "£131.25", "1",
	})
	w.expect("invoices", table(t, f, "Invoices")[1:], [][]string{
		{"0101", "Harbour", "", "Support", "Jan 2026", "20 Apr 2026", "20 May 2026", "", "Overdue", "£1,000.00", "£200.00", "£1,200.00", "£1,200.00"},
		{"0102", "Harbour", "", "Support", "Feb 2026", "20 Apr 2026", "20 May 2026", "", "Overdue", "£1,000.00", "£200.00", "£1,200.00", "£1,200.00"},
		{"0103", "Harbour", "", "Support", "Mar 2026", "20 Apr 2026", "20 May 2026", "20 Apr 2026", "Paid", "£1,200.00", "£240.00", "£1,440.00", "£0.00"},
		{"Total", "", "", "", "", "", "", "", "", "£3,200.00", "£640.00", "£3,840.00", "£2,400.00"},
	})
	w.expect("entries", table(t, f, "Time entries")[2], []string{
		"7 Jan 2026", "Sam", "Internal", "Internal", "", "=1+1", "0.25", "No", "Jan 2026", "No",
	})
	if formula, _ := f.GetCellFormula("Time entries", "F3"); formula != "" {
		t.Errorf("text someone typed became the formula %q", formula)
	}

	// The figures saved in the file are what its formulas come to.
	sums := 0
	for _, sheet := range f.GetSheetList() {
		for r, row := range table(t, f, sheet) {
			for c := range row {
				at, _ := excelize.CoordinatesToCellName(c+1, r+1)
				if formula, _ := f.GetCellFormula(sheet, at); formula != "" {
					sums++
					worked, err := f.CalcCellValue(sheet, at)
					if saved, _ := f.GetCellValue(sheet, at); err != nil || worked != saved {
						t.Errorf("%s!%s is %q but %s comes to %q (%v)", sheet, at, saved, formula, worked, err)
					}
				}
			}
		}
	}
	if sums < 40 {
		t.Errorf("only %d formulas", sums)
	}

	// Choosing what goes in.
	f = priya.excel("/api/reports/export.xlsx?" + quarter + "&client=" + client + "&sheets=entries&columns=hours,date&hours=clock")
	w.expect("chosen sheets", f.GetSheetList(), []string{"Summary", "Time entries"})
	w.expect("chosen columns", table(t, f, "Time entries"), [][]string{
		{"Date", "Hours"}, {"5 Jan 2026", "9:00"}, {"5 Feb 2026", "15:00"}, {"5 Mar 2026", "8:00"}, {"Total", "32:00"},
	})
	w.expect("described", slices.Contains(slices.Concat(table(t, f, "Summary")...), "Client: Harbour"), true)
	f = priya.excel("/api/reports/export.xlsx?" + quarter + "&group=person&then=project&sheets=report")
	w.expect("the client sits beside its project", table(t, f, "By person and project")[0][:3], []string{"Person", "Client", "Project"})
	w.expect("with nothing in it", len(table(t, priya.excel("/api/reports/export.xlsx?from=2025-01-01&to=2025-01-31"), "Time entries")), 1)
	priya.call("GET", "/api/reports/export.xlsx?"+quarter+"&sheets=secrets", nil, 400)
	priya.call("GET", "/api/reports/export.xlsx?"+quarter+"&columns=salary", nil, 400)
	priya.call("GET", "/api/reports/export.xlsx?"+quarter+"&client=999", nil, 404)
}

func TestAwkwardSheetNames(t *testing.T) {
	w := newWorld(t, "2026-01-20")
	priya := w.admin()
	names := []string{"Summary", "History", "A/B: [test]?", strings.Repeat("Very long name ", 5) + "one", strings.Repeat("Very long name ", 5) + "two", "'Quoted'"}
	for _, name := range names {
		client := priya.add("/api/clients", obj{"name": name})
		project := priya.add("/api/projects", obj{"name": "Work", "clientId": json.RawMessage(client), "memberIds": []int64{priya.id}})
		e := entry(project, "2026-01-05", 60)
		e["billable"], e["description"] = false, "Bell \u0007 and <tags> & more"
		priya.add("/api/time", e)
	}
	f := priya.excel("/api/reports/export.xlsx?from=2026-01-01&to=2026-01-31&sheets=each-client")
	w.expect("sheets", f.GetSheetList(), []string{
		"Summary", "Quoted", "A B   test", "History 2", "Summary 2", "Very long name Very long name V", "Very long name Very long name 2",
	})
	w.expect("text", strings.HasSuffix(table(t, f, "Quoted")[1][4], "and <tags> & more"), true)
}

func TestSavedReports(t *testing.T) {
	w := newWorld(t, "2026-01-20")
	priya := w.admin()
	grace := w.join(priya, "grace@example.com", "manager")
	save := func(p *person, name, query string, shared bool) string {
		t.Helper()
		return p.add("/api/reports/saved", obj{"name": name, "query": query, "shared": shared})
	}
	mine := save(priya, "Monthly", "group=client", false)
	w.expect("the same name replaces it", save(priya, "monthly", "group=project", false), mine)
	shared := save(priya, "Everyone's", "group=person", true)
	names := func(p *person) []any {
		out := []any{}
		for _, r := range p.get("/api/reports/saved").([]any) {
			out = append(out, at(r, "name"), at(r, "query"), at(r, "mine"))
		}
		return out
	}
	w.expect("Priya's", names(priya), []any{"Everyone's", "group=person", true, "monthly", "group=project", true})
	w.expect("Grace's", names(grace), []any{"Everyone's", "group=person", false})
	grace.call("DELETE", "/api/reports/saved/"+shared, nil, 404)
	priya.call("DELETE", "/api/reports/saved/"+shared, nil, 204)
	w.expect("gone", names(grace), []any{})
	priya.call("POST", "/api/reports/saved", obj{"name": " ", "query": "", "shared": false}, 422)
}

func TestPortalDownload(t *testing.T) {
	w := newWorld(t, "2026-01-20")
	priya := w.admin()
	sam := w.join(priya, "sam@example.com", "member")
	_, project := harbour(priya, nil, sam)
	client := str(at(priya.get("/api/projects"), 0, "clientId"))
	sam.add("/api/time", entry(project, "2026-01-05", 90))
	ana := priya.contact(client, "ana@example.com")
	path := "/api/portal/time.xlsx?month=2026-01"
	w.expect("everything", table(t, ana.excel(path), "Time"), [][]string{
		{"Date", "Project", "Person", "Work", "Hours", "Charged"}, {"5 Jan 2026", "Website", "Sam", "Work", "1.50", "Yes"}, {"Total", "", "", "", "1.50"},
	})
	see := func(v obj) {
		t.Helper()
		priya.call("PUT", "/api/clients/"+client+"/portal", obj{"enabled": true, "view": view(v)}, 204)
	}
	see(obj{"time": "totals", "people": false})
	w.expect("totals only", ana.excel(path).GetSheetList(), []string{"Summary", "Projects"})
	see(obj{"descriptions": false, "people": false, "unbilled": false})
	w.expect("bare entries", table(t, ana.excel(path), "Time")[0], []string{"Date", "Project", "Hours"})
	see(obj{"downloads": false})
	ana.call("GET", path, nil, 404)
}
