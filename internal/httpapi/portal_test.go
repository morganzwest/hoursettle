package httpapi

import (
	"bytes"
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"testing"
)

var allView = obj{
	"time": "entries", "descriptions": true, "people": true, "unbilled": true, "openMonths": true,
	"hoursLeft": true, "invoices": true, "downloads": true,
}

func view(changes obj) obj {
	out := obj{}
	for k, v := range allView {
		out[k] = v
	}
	for k, v := range changes {
		out[k] = v
	}
	return out
}

// contact turns the portal on for a client, invites someone there and returns
// them signed in.
func (p *person) contact(client, email string) *person {
	p.w.t.Helper()
	p.call("PUT", "/api/portal-settings", obj{"enabled": true, "colour": "", "welcome": "Hello", "view": allView}, 204)
	p.call("PUT", "/api/clients/"+client+"/portal", obj{"enabled": true, "view": nil}, 204)
	secret := at(p.call("POST", "/api/clients/"+client+"/contacts", obj{"name": "Ana", "email": email}, 200), "secret").(string)
	c := p.w.visitor()
	c.call("POST", "/api/portal/links/"+secret, obj{"name": "Ana Voss", "password": password}, 200)
	return c
}

func TestPortalAccounts(t *testing.T) {
	w := newWorld(t, "2026-02-02")
	priya := w.admin()
	harbour(priya, nil)
	client := str(at(priya.get("/api/projects"), 0, "clientId"))
	other := priya.add("/api/clients", obj{"name": "Northfold"})

	// Off until someone turns it on, and nothing about the company shows.
	v := w.visitor()
	w.expect("closed", v.get("/api/portal/session"), obj{"open": false, "contact": nil})
	invite := func(client, email string, want int) string {
		t.Helper()
		out := priya.call("POST", "/api/clients/"+client+"/contacts", obj{"name": "Ana", "email": email}, want)
		s, _ := at(out, "secret").(string)
		return s
	}
	secret := invite(client, "ana@example.com", 200)
	v.call("GET", "/api/portal/links/"+secret, nil, 403)
	on := obj{"enabled": true, "colour": "#1D4ED8", "welcome": "Hello", "view": allView}
	priya.call("PUT", "/api/portal-settings", on, 204)
	v.call("GET", "/api/portal/links/"+secret, nil, 403) // still off for this client
	priya.call("PUT", "/api/clients/"+client+"/portal", obj{"enabled": true, "view": nil}, 204)
	w.expect("open", v.get("/api/portal/session"), obj{"open": true, "company": "Marlow", "colour": "#1d4ed8", "contact": nil})

	// The link works once.
	w.expect("invited", at(v.get("/api/portal/links/"+secret), "email"), "ana@example.com")
	v.call("POST", "/api/portal/links/"+secret, obj{"name": "Ana Voss", "password": "short"}, 422)
	v.call("POST", "/api/portal/links/"+secret, obj{"name": "Ana Voss", "password": password}, 200)
	v.call("POST", "/api/portal/links/"+secret, obj{"name": "Ana Voss", "password": password}, 404)
	w.expect("signed in", at(v.get("/api/portal/session"), "contact", "name"), "Ana Voss")
	invite(other, "ANA@example.com", 409)

	// A contact is not a user, and a user is not a contact.
	w.expect("not a user", at(v.get("/api/session"), "user"), nil)
	v.call("POST", "/api/login", obj{"email": "ana@example.com", "password": password}, 422)
	w.visitor().call("POST", "/api/portal/login", obj{"email": "priya@example.com", "password": password}, 422)
	both := w.visitor()
	both.call("POST", "/api/login", obj{"email": "priya@example.com", "password": password}, 200)
	both.call("POST", "/api/portal/login", obj{"email": "ana@example.com", "password": password}, 200)
	both.call("GET", "/api/projects", nil, 401)
	both.call("POST", "/api/login", obj{"email": "priya@example.com", "password": password}, 200)
	both.call("GET", "/api/portal/home", nil, 401)

	// A new password signs them out everywhere else.
	second := w.visitor()
	second.call("POST", "/api/portal/login", obj{"email": "ana@example.com", "password": password}, 200)
	v.call("POST", "/api/portal/password", obj{"current": "not this one", "new": "another password"}, 422)
	v.call("POST", "/api/portal/password", obj{"current": password, "new": "another password"}, 204)
	v.get("/api/portal/home")
	second.call("GET", "/api/portal/home", nil, 401)
	contact := str(at(priya.get("/api/clients/"+client+"/portal"), "contacts", 0, "id"))
	reset := at(priya.call("POST", "/api/contacts/"+contact+"/link", nil, 200), "secret").(string)
	w.expect("still in until the link is used", at(v.get("/api/portal/home"), "clientName"), "Harbour")
	second.call("POST", "/api/portal/links/"+reset, obj{"name": "Ana Voss", "password": password}, 200)
	v.call("GET", "/api/portal/home", nil, 401)

	// Turning it off anywhere shuts them out at once.
	shut := func(how string) {
		t.Helper()
		second.call("GET", "/api/portal/home", nil, 401)
		w.visitor().call("POST", "/api/portal/login", obj{"email": "ana@example.com", "password": password}, 403)
	}
	priya.call("PUT", "/api/clients/"+client+"/portal", obj{"enabled": false, "view": nil}, 204)
	shut("off for the client")
	priya.call("PUT", "/api/clients/"+client+"/portal", obj{"enabled": true, "view": nil}, 204)
	second.get("/api/portal/home")
	on["enabled"] = false
	priya.call("PUT", "/api/portal-settings", on, 204)
	shut("off for everyone")
	on["enabled"] = true
	priya.call("PUT", "/api/portal-settings", on, 204)
	priya.call("DELETE", "/api/contacts/"+contact, nil, 204)
	second.call("GET", "/api/portal/home", nil, 401)
	w.visitor().call("POST", "/api/portal/login", obj{"email": "ana@example.com", "password": password}, 422)

	log := strings.Join(priya.activity("?area=portal"), "\n")
	for _, line := range []string{
		"Priya: Turned the client portal on", "Priya: Turned the portal on for Harbour", "Priya: Invited ana@example.com to the portal for Harbour",
		"Ana Voss (Harbour): Accepted an invite to the portal", "Ana Voss (Harbour): Changed their portal password", "Priya: Removed Ana Voss from the portal for Harbour",
	} {
		if !strings.Contains(log, line) {
			t.Errorf("the log does not say %q:\n%s", line, log)
		}
	}
}

func TestPortalShowsOnlyWhatIsChosen(t *testing.T) {
	w := newWorld(t, "2026-02-10")
	priya := w.admin()
	sam := w.join(priya, "sam@example.com", "member")
	agreement, project := harbour(priya, nil, sam)
	client := str(at(priya.get("/api/projects"), 0, "clientId"))
	sam.add("/api/time", entry(project, "2026-01-05", 540))
	free := entry(project, "2026-01-06", 30)
	free["billable"], free["description"] = false, "Goodwill"
	sam.add("/api/time", free)
	sam.add("/api/time", entry(project, "2026-02-03", 120))
	january := str(at(priya.call("POST", "/api/agreements/"+agreement+"/close", closing("2026-01", 540, -60), 200), "invoice", "id"))
	secondClient := priya.add("/api/clients", obj{"name": "Northfold"})
	ana, joe := priya.contact(client, "ana@example.com"), priya.contact(secondClient, "joe@example.com")
	see := func(changes obj) {
		t.Helper()
		priya.call("PUT", "/api/clients/"+client+"/portal", obj{"enabled": true, "view": view(changes)}, 204)
	}

	// Everything on. A draft invoice still belongs to the company alone.
	see(nil)
	home := ana.get("/api/portal/home")
	w.expect("months", at(home, "months"), []obj{{"month": "2026-01", "minutes": 570}, {"month": "2026-02", "minutes": 120}})
	w.expect("hours used", at(home, "hours", 0, "usedMinutes"), 660)
	w.expect("hours allowed", at(home, "hours", 0, "allowedMinutes"), 1800)
	w.expect("draft invoice", at(home, "invoices"), nil)
	ana.call("GET", "/api/portal/invoices/"+january, nil, 404)
	w.expect("entries", at(ana.get("/api/portal/time?month=2026-01"), "entries"), []obj{
		{"workedOn": "2026-01-05", "project": "Website", "person": "Sam", "description": "Work", "minutes": 540, "billable": true},
		{"workedOn": "2026-01-06", "project": "Website", "person": "Sam", "description": "Goodwill", "minutes": 30, "billable": false},
	})
	ana.call("GET", "/api/portal/time?month=January", nil, 400)

	// Issued, it appears for them and nobody else.
	priya.call("POST", "/api/invoices/"+january+"/issue", obj{"revision": 0}, 204)
	w.expect("unpaid", at(ana.get("/api/portal/home"), "unpaidPence"), 1000_00)
	w.expect("invoice", at(ana.get("/api/portal/invoices/"+january), "totalPence"), 1000_00)
	joe.call("GET", "/api/portal/invoices/"+january, nil, 404)
	w.expect("another client", at(joe.get("/api/portal/home"), "months"), nil)

	// Each switch takes away exactly its own part.
	see(obj{"descriptions": false, "people": false, "unbilled": false})
	body := ana.get("/api/portal/time?month=2026-01")
	w.expect("bare entries", at(body, "entries"), []obj{{"workedOn": "2026-01-05", "project": "Website", "minutes": 540, "billable": true}})
	w.expect("no people", at(body, "people"), nil)
	see(obj{"time": "totals", "people": false})
	w.expect("totals only", ana.get("/api/portal/time?month=2026-01"), obj{"totalMinutes": 570, "projects": []obj{{"name": "Website", "minutes": 570}}})
	see(obj{"time": "none"})
	ana.call("GET", "/api/portal/time?month=2026-01", nil, 404)
	w.expect("no months", at(ana.get("/api/portal/home"), "months"), nil)
	see(obj{"invoices": false})
	home = ana.get("/api/portal/home")
	w.expect("no invoices", at(home, "invoices"), nil)
	w.expect("nothing owed is mentioned", at(home, "unpaidPence"), 0)
	ana.call("GET", "/api/portal/invoices/"+january, nil, 404)
	see(obj{"hoursLeft": false})
	w.expect("no hours", at(ana.get("/api/portal/home"), "hours"), nil)

	// Without open months, February waits until it is closed.
	see(obj{"openMonths": false})
	home = ana.get("/api/portal/home")
	w.expect("closed months", at(home, "months"), []obj{{"month": "2026-01", "minutes": 570}})
	w.expect("hours to the end of January", at(home, "hours", 0, "usedMinutes"), 540)
	w.expect("through", at(home, "hours", 0, "through"), "2026-01")
	w.expect("February", at(ana.get("/api/portal/time?month=2026-02"), "totalMinutes"), 0)
	priya.call("POST", "/api/agreements/"+agreement+"/reopen", nil, 409) // its invoice is issued
	priya.call("PUT", "/api/clients/"+client+"/portal", obj{"enabled": true, "view": view(obj{"time": "none", "hoursLeft": false, "invoices": false})}, 422)
	priya.call("PUT", "/api/clients/"+client+"/portal", obj{"enabled": true, "view": view(obj{"time": "some"})}, 422)

	// Staff see just what the client sees.
	for _, page := range []string{"home", "time?month=2026-01", "invoices/" + january} {
		w.expect("preview of "+page, priya.get("/api/clients/"+client+"/portal/preview/"+page), ana.get("/api/portal/"+page))
	}
}

func TestLogo(t *testing.T) {
	w := newWorld(t, "2026-02-02")
	priya := w.admin()
	v := w.visitor()
	v.call("GET", "/api/logo", nil, 404)
	send := func(body []byte, want int) {
		t.Helper()
		req, _ := http.NewRequest("PUT", address+"/api/logo", bytes.NewReader(body))
		req.Header.Set("Content-Type", "image/png") // whatever it really is
		res, err := priya.http.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != want {
			t.Fatalf("got %d, want %d", res.StatusCode, want)
		}
	}
	png, _ := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==")
	send([]byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`), 422)
	send(append(bytes.Clone(png), make([]byte, 1<<20)...), 422)
	send(nil, 422)
	send(png, 204)
	version := at(v.get("/api/session"), "logo").(string)
	res, err := v.http.Get(address + "/api/logo?v=" + version)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	got, _ := io.ReadAll(res.Body)
	if !bytes.Equal(got, png) || res.Header.Get("Content-Type") != "image/png" || !strings.Contains(res.Header.Get("Cache-Control"), "immutable") {
		t.Errorf("got %d bytes with %v", len(got), res.Header)
	}
	priya.call("DELETE", "/api/logo", nil, 204)
	v.call("GET", "/api/logo", nil, 404)
	w.expect("log", priya.activity("?area=company")[:2], []string{"Priya: Removed the company's logo", "Priya: Changed the company's logo"})
}
