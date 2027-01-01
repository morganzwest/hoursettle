package httpapi

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

// upload sends a file. Options are written as they are in the address.
func (p *person) upload(kind, file, options string, want int) any {
	p.w.t.Helper()
	req, _ := http.NewRequest("POST", address+"/api/imports/"+kind+"?file=old.csv&"+options, strings.NewReader(file))
	res, err := p.http.Do(req)
	if err != nil {
		p.w.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode != want {
		p.w.t.Fatalf("import of %s: got %d %s, want %d", kind, res.StatusCode, raw, want)
	}
	var out any
	_ = json.Unmarshal(raw, &out)
	return out
}

// saveFile previews a file, then saves it as it was shown.
func (p *person) saveFile(kind, file, options string) any {
	p.w.t.Helper()
	preview := p.upload(kind, file, options, 200)
	p.w.expect("saved by a preview", at(preview, "saved"), false)
	return p.upload(kind, file, options+"&save="+at(preview, "check").(string), 200)
}

func counts(v any) string { return fmt.Sprint(at(v, "new"), at(v, "existing"), at(v, "wrong")) }

func problems(v any) []string {
	out := []string{}
	for _, p := range at(v, "problems").([]any) {
		out = append(out, at(p, "where").(string)+": "+at(p, "message").(string))
	}
	return out
}

func (p *person) times(from, to string) []any {
	return p.get("/api/time?from=" + from + "&to=" + to).([]any)
}

func TestImportClients(t *testing.T) {
	w := newWorld(t, "2026-04-02")
	priya := w.admin()
	priya.add("/api/clients", obj{"name": "Harbour", "contactName": "Ruth", "contactEmail": "ruth@harbour.example"})
	file := "\ufeffClient;Email;Terms;Fax\r\nHARBOUR;other@example.com;10;1\r\nNorthfold;ana@northfold.example;30;2\r\nCafé Olé;;;\r\n"
	preview := priya.upload("clients", file, "", 200)
	w.expect("counts", counts(preview), "2 1 0")
	w.expect("unused", at(preview, "unused"), []string{"Fax"})
	w.expect("nothing saved", len(priya.get("/api/clients").([]any)), 1)

	priya.saveFile("clients", file, "")
	names := []any{}
	for _, c := range priya.get("/api/clients").([]any) {
		names = append(names, at(c, "name"), at(c, "contactEmail"), at(c, "paymentDays"))
	}
	w.expect("clients", names, []any{"Café Olé", "", nil, "Harbour", "ruth@harbour.example", nil, "Northfold", "ana@northfold.example", 30})
	w.expect("again", counts(priya.upload("clients", file, "", 200)), "0 3 0")

	bad := priya.upload("clients", "Name,Email,Payment days\nA,nobody,\nB,nobody,\nC,,soon\nD,,\nD,d@example.com,\nE,,\ne,,\n,,\n,x@example.com,\n", "", 200)
	w.expect("problems", problems(bad), []string{
		"Lines 2 and 3: nobody is not an email address.", "Line 4: soon is not a number of days to pay.", "Line 6: D is on line 5 too, with different details.", "Line 10: Enter the client's name.",
	})
	priya.upload("clients", "Name,Email\nA,nobody\n", "save="+at(priya.upload("clients", "Name,Email\nA,nobody\n", "", 200), "check").(string), 409)
	priya.upload("clients", "Title\nA\n", "", 422)
	priya.upload("clients", "PK\x03\x04", "", 422)
	priya.upload("invoices", "Name\nA\n", "", 404)
	priya.upload("clients", strings.Repeat("Name,x\n", 1<<20), "", 413)
	w.expect("log", at(priya.get("/api/activity"), "events", 0, "summary"), "Imported 2 clients from old.csv")

	// What is downloaded to start from can be imported as it is.
	for _, kind := range []string{"clients", "projects", "time"} {
		req, _ := http.NewRequest("GET", address+"/api/imports/"+kind+"/example.csv", nil)
		res, err := priya.http.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(res.Body)
		res.Body.Close()
		w.expect("unused headings in the example of "+kind, at(priya.upload(kind, string(raw), "", 200), "unused"), []string{})
	}
}

func TestImportProjects(t *testing.T) {
	w := newWorld(t, "2026-04-02")
	priya := w.admin()
	w.join(priya, "sam@example.com", "member")
	harbour(priya, nil)
	file := "Client,Project,Agreement,People\nHarbour,website,,\nHarbour,App,support,\"sam@example.com, Priya\"\n,Training,,\nInternal,Training,,\n"
	preview := priya.upload("projects", file, "", 200)
	w.expect("counts", counts(preview), "2 2 0")
	w.expect("said twice", at(preview, "rows", 3, "note"), "The same as line 4")
	priya.saveFile("projects", file, "")
	for _, p := range priya.get("/api/projects").([]any) {
		if at(p, "name") == "App" {
			w.expect("agreement", at(p, "agreementName"), "Support")
			w.expect("people", len(at(p, "memberIds").([]any)), 2)
		}
	}
	bad := priya.upload("projects", "Client,Project,Agreement,People\nNobody,A,,\nHarbour,B,Retainer,\n,C,Support,\nHarbour,D,,Tom\n", "", 200)
	w.expect("problems", problems(bad), []string{
		"Line 2: There is no client called Nobody. Import or add them first.",
		"Line 3: Harbour has no agreement called Retainer. Add it first, or leave this empty.",
		"Line 4: Internal has no agreement called Support. Add it first, or leave this empty.",
		"Line 5: Nobody here is called Tom. Use their email address.",
	})
}

func TestImportTime(t *testing.T) {
	w := newWorld(t, "2026-04-02")
	priya := w.admin()
	grace := w.join(priya, "grace@example.com", "manager")
	sam := w.join(priya, "sam@example.com", "member")
	agreement, project := harbour(priya, nil, sam)
	typed := sam.add("/api/time", entry(project, "2026-02-03", 90))
	priya.call("POST", "/api/agreements/"+agreement+"/close", closing("2026-01", 0, -600), 200)

	file := `Date,Person,Client,Project,Duration,Notes
03/02/2026,sam@example.com,Harbour,Website,1.5,Work
04/02/2026,SAM@example.com,harbour,WEBSITE,1:30,Two
04/02/2026,sam@example.com,Harbour,Website,1:30,Two
01/04/2026,Priya,Harbour,Website,0:45,"Three, four"
`
	preview := priya.upload("time", file, "", 200)
	w.expect("counts", counts(preview), "3 1 0")
	w.expect("typed in", at(preview, "rows", 0, "note"), "Typed in by hand")
	w.expect("said twice", at(preview, "rows", 2, "note"), "The same as line 3")
	w.expect("minutes", at(preview, "minutes"), 225)
	w.expect("will be billed", at(preview, "willBill"), []obj{{"id": json.RawMessage(agreement), "agreement": "Harbour, Support", "from": "2026-02", "to": "2026-02", "minutes": 180, "prepaid": false}})
	priya.saveFile("time", file, "")
	w.expect("entries", len(priya.times("2026-01-01", "2026-04-30")), 4)
	w.expect("again", counts(priya.upload("time", file, "", 200)), "0 4 0")
	w.expect("part of it", counts(priya.upload("time", "Date,Person,Client,Project,Hours,Description\n04/02/2026,Sam,Harbour,Website,1.5,Two\n05/02/2026,Sam Sam,Harbour,Website,1.5,Two\n", "", 200)), "0 0 2") // two people called Sam

	// Changed since, one imported and one typed in. Neither comes back.
	for _, e := range priya.times("2026-02-01", "2026-02-28") {
		if at(e, "description") == "Two" || str(at(e, "id")) == typed {
			change := entry(project, "2026-02-10", 30)
			change["description"] = "Changed"
			priya.call("PUT", "/api/time/"+str(at(e, "id")), change, 204)
		}
	}
	w.expect("after changes", counts(priya.upload("time", file, "", 200)), "0 4 0")

	// Closed months stay as they are.
	closed := "Date,Person,Client,Project,Hours,Description\n05/01/2026,sam@example.com,Harbour,Website,2,Old\n31/12/2025,sam@example.com,Harbour,Website,2,Older\n"
	preview = priya.upload("time", closed, "", 200)
	w.expect("problems", problems(preview), []string{
		"Line 2: January 2026 is closed for Harbour, Support, so its time cannot be billed.",
		"Line 3: Harbour, Support started on 1 January 2026, so earlier time cannot be billed.",
	})
	before := priya.get("/api/agreements/" + agreement)
	w.expect("not billable", at(priya.saveFile("time", closed, "notBillable=true"), "saved"), true)
	w.expect("the agreement", priya.get("/api/agreements/"+agreement), before)
	w.expect("added", len(priya.times("2025-12-01", "2026-01-31")), 2)
	w.expect("billable", at(priya.times("2025-12-01", "2026-01-31"), 0, "billable"), false)

	// Billed already, somewhere else.
	old := "Date,Person,Client,Project,Hours,Description\n20/02/2026,sam@example.com,Harbour,Website,2,Billed\n02/03/2026,sam@example.com,Harbour,Website,2,Not billed\n"
	preview = priya.saveFile("time", old, "billedTo=2026-02-28")
	w.expect("to be billed", at(preview, "willBill", 0, "minutes"), 120)
	w.expect("February", at(priya.times("2026-02-20", "2026-02-20"), 0, "billable"), false)
	w.expect("March", at(priya.times("2026-03-02", "2026-03-02"), 0, "billable"), true)

	// People who are not here can be added by an admin, as having left.
	leaver := "Date,User,Email,Client,Project,Minutes,Description,Billable\n01/04/2026,Tom Ash,tom@example.com,Harbour,Website,45,Help,No\n01/04/2026,Tom Ash,tom@example.com,Nobody,Thing,45,Help,No\n"
	preview = priya.upload("time", leaver, "", 200)
	w.expect("could be added", at(preview, "canAdd"), 1)
	w.expect("a manager cannot", at(grace.upload("time", leaver, "", 200), "canAdd"), 0)
	grace.upload("time", leaver, "addPeople=true", 403)
	preview = priya.upload("time", leaver, "addPeople=true", 200)
	w.expect("missing clients", at(preview, "newClients"), []string{"Nobody"})
	w.expect("missing projects", at(preview, "newProjects"), [][]string{{"Nobody", "Thing"}})
	req, _ := http.NewRequest("POST", address+"/api/imports/time/missing.csv?what=projects&addPeople=true", strings.NewReader(leaver))
	res, err := priya.http.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(res.Body)
	res.Body.Close()
	missing, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(raw), "\ufeff"))).ReadAll()
	w.expect("missing projects to import", missing, [][]string{{"Client", "Project", "Agreement"}, {"Nobody", "Thing", ""}})
	if err != nil {
		t.Fatal(err)
	}
	// All that is missing is listed at once, even beside somebody unknown.
	preview = priya.upload("time", leaver, "", 200)
	w.expect("missing clients", at(preview, "newClients"), []string{"Nobody"})
	w.expect("missing projects", at(preview, "newProjects"), [][]string{{"Nobody", "Thing"}})
	leaver = strings.Join(strings.Split(leaver, "\n")[:2], "\n")
	priya.saveFile("time", leaver, "addPeople=true")
	w.expect("again", counts(priya.upload("time", leaver, "addPeople=true", 200)), "0 1 0")
	for _, u := range at(priya.get("/api/people"), "users").([]any) {
		if at(u, "email") == "tom@example.com" {
			w.expect("Tom", []any{at(u, "name"), at(u, "active"), at(u, "role")}, []any{"Tom Ash", false, "member"})
		}
	}
	var joined time.Time
	if err := w.pool.QueryRow(t.Context(), "SELECT created_at FROM users WHERE email = 'tom@example.com'").Scan(&joined); err != nil {
		t.Fatal(err)
	}
	w.expect("Tom joined today", joined.Equal(w.now), true)

	w.expect("other problems", problems(priya.upload("time", "Date,Person,Client,Project,Hours,Description,Billable\n03/04/2026,Priya,Harbour,Website,1,x,\n"+
		"04/13/2026,Priya,Harbour,Website,1,x,\n01/04/2026,Priya,Harbour,Website,lots,x,\n01/04/2026,Priya,Harbour,Website,25,x,\n01/04/2026,Priya,Harbour,Website,1,,\n01/04/2026,Priya,Harbour,Website,1,x,maybe\n", "", 200)), []string{
		"Line 2: 3 April 2026 is in the future.", "Line 3: 04/13/2026 is not a date. Dates are read day first, such as 25/03/2026.",
		"Line 4: lots is not a length of time. Use 1.5 or 1:30.", "Line 5: Enter a time between 1 minute and 24 hours.",
		"Line 7: maybe is not yes or no, for whether time is billable.",
	})
}

// Files from other programs, and ones that somebody has typed into.
func TestImportTimeAsOthersWriteIt(t *testing.T) {
	w := newWorld(t, "2026-04-02")
	priya := w.admin()
	client := priya.add("/api/clients", obj{"name": "Harbour"})
	priya.add("/api/projects", obj{"name": "Website", "clientId": json.RawMessage(client)})
	file := "Date,Person,Client,Project,Hours,Minutes,Task,Notes,Billable\n" +
		"02/03/2026,Priya,Harbour,Website,1,30,Design,,No\n" + // hours, and the minutes left over
		"02/03/2026,Priya,Harbour,Website,1.5,90,Design,Pages,No\n" + // the same in both
		"02/03/2026,Priya,Harbour,Website,0,95,,,No\n" +
		"02/03/2026,Priya,Harbour,Website,1.5,20,Design,,No\n" +
		"02/03/2026,Priya,Harbour,Website,1,,Design,Call, with Ana,No\n"
	preview := priya.upload("time", file, "", 200)
	w.expect("problems", problems(preview), []string{"Line 5: Hours says 1.5 and Minutes says 20, which do not agree. Leave one of them empty.",
		"Line 6: There is something in a column without a heading. Put quotation marks around text with commas in it, or give the column a heading."})
	w.expect("minutes", at(preview, "minutes"), 275)
	w.expect("said", at(preview, "rows", 0, "note"), "Hours and Minutes added together")
	w.expect("a task", at(preview, "rows", 0, "cells", 5), "Design")
	w.expect("both", at(preview, "rows", 1, "cells", 5), "Pages")
	w.expect("neither", []any{at(preview, "rows", 2, "cells", 5), at(preview, "rows", 2, "note")}, []string{"Website", "No description, so it is the project's name"})
	w.expect("unused", at(preview, "unused"), []string{})
	file = strings.Join(strings.Split(file, "\n")[:4], "\n")
	priya.saveFile("time", file, "")
	w.expect("again", counts(priya.upload("time", file, "", 200)), "0 3 0")

	// Empty headings at the end hide nothing.
	w.expect("empty headings", problems(priya.upload("time", "Date,Person,Client,Project,Hours,Notes,,\n02/03/2026,Priya,Harbour,Website,1,5,Call,\n", "", 200)), []string{
		"Line 2: There is something in a column without a heading. Put quotation marks around text with commas in it, or give the column a heading.",
	})
	// A comma before three digits could be either kind, so nobody guesses.
	w.expect("commas", problems(priya.upload("time", "Date,Person,Client,Project,Hours,Minutes,Notes,Billable\n02/03/2026,Priya,Harbour,Website,\"1,250\",,Call,No\n"+
		"02/03/2026,Priya,Harbour,Website,,\"1,000\",Call,No\n02/03/2026,Priya,Harbour,Website,\"1,25\",,Call,No\n02/03/2026,Priya,Harbour,Website,1.250,,Call,No\n", "", 200)), []string{
		"Line 2: 1,250 could mean 1250 or 1.25. Write the one you mean, without a comma.",
		"Line 3: 1,000 could mean 1000 or 1. Write the one you mean, without a comma.",
	})
	// Time may be when it started.
	preview = priya.upload("time", "Date,Time,Duration,Person,Client,Project,Notes,Billable\n02/03/2026,09:30,1:00,Priya,Harbour,Website,x,No\n", "", 200)
	w.expect("how long", []any{at(preview, "minutes"), at(preview, "unused", 0)}, []any{60, "Time"})
	// Somebody who has been invited keeps their invitation.
	w.expect("counts", counts(preview), "1 0 0")
	priya.call("POST", "/api/invites", obj{"email": "tom@example.com", "role": "member"}, 200)
	preview = priya.upload("time", "Date,Person,Client,Project,Hours,Notes,Billable\n02/03/2026,Tom@example.com,Harbour,Website,1,x,No\n", "addPeople=true", 200)
	w.expect("invited", []any{at(preview, "canAdd"), problems(preview)}, []any{0, []string{
		"Line 2: Tom@example.com has been invited, but has not joined yet. Import their time once they have, or cancel the invitation."}})

	// A project without an agreement says what to do.
	w.expect("not billed", problems(priya.upload("time", "Date,Person,Client,Project,Hours,Notes,Billable\n02/03/2026,Priya,Harbour,Website,1,x,Yes\n", "", 200)), []string{
		"Line 2: Website is not billed under an agreement. Choose one for it in Projects first, if this time is to be billed.",
	})
	for kind, text := range map[string]string{
		"time":      "Date,Person,Client,Project,Hours,Notes\n02/03/2026,Priya,Harbour,Website,1,\"Urgent\" fix\n02/03/2026,Priya,Harbour,Website,2,\"Other\"\n",
		"clients":   "Date,Client,Project,Hours\n02/03/2026,Harbour,Website,1\n",
		"projects":  "Name,Contact,Email\nHarbour Hotels,Ruth,ruth@harbour.example\n",
		"clients ":  "Client,Name,Members\nHarbour,Website,Sam\n",
		"projects ": "Name" + strings.Repeat(",", 300) + "\nA\n",
	} {
		priya.upload(strings.TrimSpace(kind), text, "", 422)
	}
}

// Hours and Minutes say the same in a file from Hoursettle, so if they differ,
// somebody has changed one and not the other.
func TestImportTimeExportedAndChanged(t *testing.T) {
	w := newWorld(t, "2026-04-02")
	priya := w.admin()
	_, project := harbour(priya, nil)
	priya.add("/api/time", entry(project, "2026-03-02", 30))
	file := priya.file("/api/reports/time.csv?from=2026-03-01&to=2026-03-31")
	change := func(hours, minutes string) any {
		t.Helper()
		changed := strings.Replace(file, ",0.50,Yes,2026-03,No,30", ","+hours+",Yes,2026-03,No,"+minutes, 1)
		if changed == file {
			t.Fatalf("nothing to change in %s", file)
		}
		return priya.upload("time", changed, "", 200)
	}
	w.expect("as it was", counts(priya.upload("time", file, "", 200)), "0 1 0")
	for _, c := range [][2]string{{"1", "30"}, {"0", "30"}, {"0.50", "45"}, {"0.50", "0"}} {
		preview := change(c[0], c[1])
		w.expect("counts", counts(preview), "0 0 1")
		w.expect("problems", problems(preview), []string{"Line 2: Hours says " + c[0] + " and Minutes says " + c[1] + ", which do not agree. Leave one of them empty."})
	}
	for _, c := range [][2]string{{"", "45"}, {"0.75", ""}, {"0.75", "45"}} {
		preview := change(c[0], c[1])
		w.expect("counts", counts(preview), "1 0 0")
		w.expect("minutes", at(preview, "minutes"), 45)
	}

	// Other programs put the minutes left over beside the hours.
	preview := priya.upload("time", "Date,Person,Client,Project,Hours,Minutes,Notes\n02/03/2026,Priya,Harbour,Website,1,30,Call\n", "", 200)
	w.expect("added together", []any{at(preview, "minutes"), at(preview, "rows", 0, "note")}, []any{90, "Hours and Minutes added together"})
}

func TestImportIsSavedAsItWasShown(t *testing.T) {
	w := newWorld(t, "2026-03-10")
	priya := w.admin()
	agreement, project := harbour(priya, nil)
	file := "Date,Person,Client,Project,Hours,Description\n05/01/2026,Priya,Harbour,Website,2,Old\n06/02/2026,Priya,Harbour,Website,2,New\n"
	check := func(options string) string {
		return options + "&save=" + url.QueryEscape(at(priya.upload("time", file, options, 200), "check").(string))
	}
	nothing := func(what string) {
		t.Helper()
		w.expect("entries after "+what, len(priya.times("2026-01-01", "2026-03-31")), 0)
	}
	// A month closes in between.
	save := check("")
	priya.call("POST", "/api/agreements/"+agreement+"/close", closing("2026-01", 0, -600), 200)
	priya.upload("time", file, save, 409)
	nothing("a close")
	save = check("notBillable=true")
	priya.call("POST", "/api/agreements/"+agreement+"/reopen", nil, 204)
	priya.upload("time", file, save, 409)
	nothing("a reopening")
	// The agreement ends, or the project moves to another.
	save = check("")
	priya.call("PUT", "/api/agreements/"+agreement+"/end", obj{"end": "2026-01-31"}, 204)
	priya.upload("time", file, save, 409)
	priya.call("PUT", "/api/agreements/"+agreement+"/end", obj{"end": nil}, 204)
	save = check("")
	client := at(priya.get("/api/agreements/"+agreement), "clientId")
	other := priya.add("/api/agreements", obj{"clientId": client, "name": "Other", "kind": "payg", "start": "2026-01-01", "terms": obj{"overageRatePence": 100}})
	priya.call("PUT", "/api/projects/"+project, obj{"name": "Website", "clientId": client, "agreementId": json.RawMessage(other), "active": true}, 204)
	priya.upload("time", file, save, 409)
	nothing("a move")
	// With other settings, or a different file.
	save = check("")
	priya.upload("time", file, save+"&billedTo=2026-01-31", 409)
	priya.upload("time", strings.Replace(file, ",2,", ",3,", 1), save, 409)
	// As it was shown, but only once.
	priya.upload("time", file, save, 200)
	priya.upload("time", file, save, 409)
	w.expect("entries", len(priya.times("2026-01-01", "2026-03-31")), 2)
}

func TestUndoingAnImport(t *testing.T) {
	w := newWorld(t, "2026-03-10")
	priya := w.admin()
	agreement, _ := harbour(priya, nil)
	file := "Date,Person,Client,Project,Hours,Description\n05/01/2026,Priya,Harbour,Website,2,Old\n06/02/2026,Priya,Harbour,Website,2,New\n"
	priya.saveFile("time", file, "")
	first := priya.get("/api/imports")
	w.expect("to undo", at(first, 0, "undo"), 2)
	id := str(at(first, 0, "id"))
	priya.call("POST", "/api/agreements/"+agreement+"/close", closing("2026-01", 120, -480), 200)
	w.expect("locked", at(priya.get("/api/imports"), 0, "locked"), true)
	priya.call("DELETE", "/api/imports/"+id, nil, 409)
	priya.call("POST", "/api/agreements/"+agreement+"/reopen", nil, 204)
	priya.call("DELETE", "/api/imports/"+id, nil, 204)
	priya.call("DELETE", "/api/imports/"+id, nil, 409)
	w.expect("entries", len(priya.times("2026-01-01", "2026-03-31")), 0)
	priya.saveFile("time", file, "")
	w.expect("entries", len(priya.times("2026-01-01", "2026-03-31")), 2)

	priya.saveFile("clients", "Name\nNorthfold\n", "")
	priya.call("DELETE", "/api/imports/"+str(at(priya.get("/api/imports"), 0, "id")), nil, 422)
}

// As large as a file can be, so that it is known to work.
func TestImportALot(t *testing.T) {
	w := newWorld(t, "2026-03-10")
	priya := w.admin()
	harbour(priya, nil)
	var b strings.Builder
	b.WriteString("Date,Person,Client,Project,Hours,Description\n")
	for i := range 20_000 {
		fmt.Fprintf(&b, "%d/02/2026,priya@example.com,Harbour,Website,0.%d,Task %d\n", i%28+1, i%9+1, i)
	}
	w.expect("new", at(priya.saveFile("time", b.String(), ""), "new"), 20_000)
	w.expect("again", counts(priya.upload("time", b.String(), "", 200)), "0 20000 0")
	b.WriteString("1/02/2026,priya@example.com,Harbour,Website,1,One more\n")
	priya.upload("time", b.String(), "", 422)
}
