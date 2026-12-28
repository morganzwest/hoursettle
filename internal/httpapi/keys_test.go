package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

// program is another program with a key.
type program struct {
	w   *world
	key string
}

func (p *person) key(name string, permissions ...string) program {
	p.w.t.Helper()
	out := p.call("POST", "/api/keys", obj{"name": name, "permissions": permissions, "lastDay": nil}, 200)
	return program{p.w, at(out, "secret").(string)}
}

func (p program) status(method, path string, body any) (int, any) {
	p.w.t.Helper()
	encoded, _ := json.Marshal(body)
	req, _ := http.NewRequest(method, p.w.server.URL+path, strings.NewReader(string(encoded)))
	req.Header.Set("Authorization", "Bearer "+p.key)
	res, err := p.w.server.Client().Do(req)
	if err != nil {
		p.w.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	var out any
	_ = json.Unmarshal(raw, &out)
	return res.StatusCode, out
}

func (p program) call(method, path string, body any, want int) any {
	p.w.t.Helper()
	got, out := p.status(method, path, body)
	if got != want {
		p.w.t.Fatalf("%s %s: got %d %s, want %d", method, path, got, str(out), want)
	}
	return out
}

func (p program) get(path string) any { p.w.t.Helper(); return p.call("GET", path, nil, 200) }

// keyRoutes says what every route needs.
var keyRoutes = map[string][]string{
	"clients":         {"GET /v1/clients", "GET /v1/clients/{id}", "GET /v1/projects", "GET /v1/projects/{id}"},
	"clients:change":  {"POST /v1/clients", "PATCH /v1/clients/{id}", "POST /v1/projects", "PATCH /v1/projects/{id}"},
	"time":            {"GET /v1/time", "GET /v1/people"},
	"time:change":     {"POST /v1/time", "PATCH /v1/time/{id}", "DELETE /v1/time/{id}"},
	"invoices":        {"GET /v1/agreements", "GET /v1/invoices", "GET /v1/invoices/{id}"},
	"invoices:change": {"PUT /v1/invoices/{id}/status"},
}

func TestKeysDoOnlyWhatTheyMay(t *testing.T) {
	w := newWorld(t, "2026-04-02")
	priya := w.admin()
	client, invoice := priya.issued(obj{"name": "Quay", "contactEmail": "ruth@harbour.example", "invoiceEmail": "accounts@secret-ledger.example", "paymentDays": 37, "reference": "PO-SECRET"})
	agreement, project := harbour(priya, obj{"name": "SECRET support"})
	_ = agreement
	entryID := priya.add("/api/time", entry(project, "2026-04-01", 60))
	needs := map[string]string{}
	for permission, routes := range keyRoutes {
		for _, r := range routes {
			needs[r] = permission
		}
	}
	for permission := range keyRoutes {
		p := priya.key("Only "+permission, permission)
		_ = chi.Walk(w.routes, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
			name := method + " " + route
			if !strings.HasPrefix(route, "/v1/") {
				return nil
			}
			need, listed := needs[name]
			if !listed {
				t.Fatalf("%s needs nothing: decide who may use it", name)
			}
			record := map[string]string{"/v1/invoices/{id}": invoice, "/v1/projects/{id}": project, "/v1/time/{id}": entryID}[route]
			if record == "" {
				record = client
			}
			path := strings.ReplaceAll(route, "{id}", record)
			if name == "GET /v1/time" {
				path += "?from=2026-01-01&to=2026-12-31"
			}
			if method == "DELETE" || strings.HasSuffix(route, "/status") {
				path = strings.ReplaceAll(route, "{id}", "999")
			}
			status, body := p.status(method, path, obj{})
			allowed := need == permission || need+":change" == permission
			if (status != 403) != allowed || status == 401 || status >= 500 {
				t.Errorf("%s with %s: got %d", name, permission, status)
			}
			if !strings.HasPrefix(permission, "invoices") {
				noMoney(t, name, body)
				if text := str(body); strings.Contains(text, "secret") || strings.Contains(text, "SECRET") || strings.Contains(text, "37") {
					t.Errorf("%s with %s gives away how they pay: %s", name, permission, text)
				}
			}
			return nil
		})
		// Nothing else lets a key in.
		for _, path := range []string{"/api/clients", "/api/keys", "/api/people", "/api/settings", "/scim/v2/Users"} {
			if status, _ := p.status("GET", path, nil); status != 401 {
				t.Errorf("GET %s with a key: got %d", path, status)
			}
		}
	}
	// And a session is no key.
	priya.call("GET", "/v1/clients", nil, 401)

	both := priya.key("Ledger", "clients", "invoices")
	w.expect("days to pay", at(both.get("/v1/clients/"+client), "paymentDays"), 37)
	w.expect("total", at(both.get("/v1/invoices/"+invoice), "totalPence"), 1000_00)
	w.expect("invoices", len(at(both.get("/v1/invoices?status=issued&clientId="+client), "invoices").([]any)), 1)
	both.call("GET", "/v1/invoices?status=late", nil, 422)
	both.call("GET", "/v1/invoices?clientId=", nil, 400) // it would have been all of them
	w.expect("agreements", at(both.get("/v1/agreements"), "agreements", 0, "terms", 0, "monthlyFeePence") != nil, true)
}

func TestKeys(t *testing.T) {
	w := newWorld(t, "2026-04-02")
	priya := w.admin()
	for name, in := range map[string]obj{
		"no name": {"name": " ", "permissions": []string{"time"}}, "nothing to do": {"name": "A", "permissions": []string{}},
		"something else": {"name": "A", "permissions": []string{"time", "people"}}, "a day that has passed": {"name": "A", "permissions": []string{"time"}, "lastDay": "2026-04-01"},
	} {
		if at(priya.call("POST", "/api/keys", in, 422), "error") == "" {
			t.Errorf("%s: no reason", name)
		}
	}
	out := priya.call("POST", "/api/keys", obj{"name": "Payroll", "permissions": []string{"time:change", "time", "clients"}, "lastDay": "2026-04-03"}, 200)
	p := program{w, at(out, "secret").(string)}
	priya.call("POST", "/api/keys", obj{"name": "payroll", "permissions": []string{"time"}}, 409)
	list := priya.get("/api/keys")
	w.expect("permissions", at(list, 0, "permissions"), []string{"clients", "time:change"})
	w.expect("ending", at(list, 0, "ending"), p.key[len(p.key)-4:])
	w.expect("not used", at(list, 0, "lastUsedAt"), nil)
	if strings.Contains(str(list), p.key) {
		t.Error("the list gives the key away")
	}
	p.get("/v1/people")
	w.expect("used", at(priya.get("/api/keys"), 0, "lastUsedAt") != nil, true)

	// To the end of its last day.
	w.travel("2026-04-03")
	p.get("/v1/people")
	w.travel("2026-04-04")
	p.call("GET", "/v1/people", nil, 401)
	w.expect("expired", at(priya.get("/api/keys"), 0, "expired"), true)
	priya.call("DELETE", "/api/keys/"+str(at(out, "id")), nil, 403) // she signed in two days ago
	priya.call("POST", "/api/login", obj{"email": "priya@example.com", "password": password}, 200)
	other := priya.key("Other", "time")
	other.get("/v1/people")
	for _, k := range priya.get("/api/keys").([]any) {
		priya.call("DELETE", "/api/keys/"+str(at(k, "id")), nil, 204)
	}
	other.call("GET", "/v1/people", nil, 401)
	program{w, "hsk_nothing"}.call("GET", "/v1/people", nil, 401)

	many := priya.key("Busy", "time")
	last := 0
	for range requestsAMinute + 5 {
		last, _ = many.status("GET", "/v1/nowhere", nil)
	}
	w.expect("too many", last, 429)
	priya.key("Quiet", "time").get("/v1/people")
}

func TestChangingClientsWithAKey(t *testing.T) {
	w := newWorld(t, "2026-04-02")
	priya := w.admin()
	w.join(priya, "sam@example.com", "member")
	before := obj{"name": "Harbour", "contactName": "Ruth", "contactEmail": "ruth@harbour.example", "address": "1 Quay", "reference": "PO-1", "paymentDays": 10}
	client := priya.add("/api/clients", before)
	p := priya.key("Directory", "clients:change")
	detail := func(id, field string) any {
		for _, c := range priya.get("/api/clients").([]any) {
			if str(at(c, "id")) == id {
				return at(c, field)
			}
		}
		return "missing"
	}
	p.call("PATCH", "/v1/clients/"+client, obj{"name": "Harbour Hotels"}, 204)
	w.expect("name", detail(client, "name"), "Harbour Hotels")
	for _, field := range []string{"contactName", "contactEmail", "address", "reference", "paymentDays"} {
		w.expect(field, detail(client, field), before[field])
	}
	// The invoices go on to where they went, until a person says otherwise.
	p.call("PATCH", "/v1/clients/"+client, obj{"contactEmail": "thief@example.com"}, 204)
	w.expect("contact", detail(client, "contactEmail"), "thief@example.com")
	w.expect("invoices", detail(client, "invoiceEmail"), "ruth@harbour.example")
	p.call("PATCH", "/v1/clients/"+client, obj{"contactEmail": "ruth@harbour.example"}, 204)
	w.expect("invoices", detail(client, "invoiceEmail"), "ruth@harbour.example")
	for _, field := range []string{"invoiceEmail", "paymentDays", "reference", "remindersPaused"} {
		p.call("PATCH", "/v1/clients/"+client, obj{field: nil}, 400)
	}
	p.call("PATCH", "/v1/clients/"+client, obj{"contactEmail": "nobody"}, 422)
	p.call("PATCH", "/v1/clients/"+client, obj{"name": "a\u0000b"}, 422)
	added := str(at(p.call("POST", "/v1/clients", obj{"name": "Northfold"}, 200), "id"))
	p.call("POST", "/v1/clients", obj{"name": "northfold"}, 409)
	p.call("PATCH", "/v1/clients/"+added, obj{"contactEmail": "thief@example.com"}, 409) // they would get the invoices
	p.call("PATCH", "/v1/clients/"+added, obj{"contactName": "Ana"}, 204)
	p.call("PATCH", "/v1/clients/999", obj{"name": "X"}, 404)

	// A project keeps what it is billed under, and its people.
	agreement, project := harbour(priya, nil, priya)
	p.call("PATCH", "/v1/projects/"+project, obj{"name": "Web"}, 204)
	find := func(id string) any {
		list := priya.get("/api/projects").([]any)
		return list[slices.IndexFunc(list, func(p any) bool { return str(at(p, "id")) == id })]
	}
	w.expect("agreement", str(at(find(project), "agreementId")), agreement)
	w.expect("people", at(find(project), "memberIds"), []int64{priya.id})
	p.call("PATCH", "/v1/projects/"+project, obj{"clientId": json.RawMessage(added)}, 409)
	p.call("PATCH", "/v1/projects/"+project, obj{"clientId": nil}, 409)
	events := func() int { return len(at(priya.get("/api/activity"), "events").([]any)) }
	n := events()
	p.call("PATCH", "/v1/projects/"+project, obj{"name": "Web", "peopleIds": []int64{priya.id, priya.id}}, 204)
	w.expect("nothing changed, so nothing is said", events(), n)
	w.expect("people", at(find(project), "memberIds"), []int64{priya.id})
	many := []int64{}
	for i := range int64(1001) {
		many = append(many, i+1)
	}
	p.call("PATCH", "/v1/projects/"+project, obj{"peopleIds": many}, 422)
	p.call("GET", "/v1/projects/"+project+"?fields=name", nil, 400)
	p.call("PATCH", "/v1/projects/"+project, obj{"agreementId": 1}, 400)
	p.call("PATCH", "/v1/projects/"+project, obj{"peopleIds": []int{999}}, 404)
	p.call("PATCH", "/v1/projects/"+project, obj{"peopleIds": []int{}, "active": false}, 204)
	w.expect("archived", at(p.get("/v1/projects/"+project), "active"), false)
	made := str(at(p.call("POST", "/v1/projects", obj{"name": "App", "clientId": json.RawMessage(added)}, 200), "id"))
	w.expect("not billed", at(find(made), "agreementId"), nil)
	w.expect("actor", at(priya.get("/api/activity"), "events", 0, "actor"), "Directory (API key)")
}

func TestLoggingTimeWithAKey(t *testing.T) {
	w := newWorld(t, "2026-02-10")
	priya := w.admin()
	sam := w.join(priya, "sam@example.com", "member")
	agreement, project := harbour(priya, nil, sam)
	_, elsewhere := func() (string, string) {
		return "", priya.add("/api/projects", obj{"name": "Research"})
	}()
	p := priya.key("Timer", "time:change")
	in := obj{"personId": sam.id, "projectId": json.RawMessage(project), "date": "2026-01-05", "minutes": 90, "description": "Work"}
	id := str(at(p.call("POST", "/v1/time", in, 200), "id"))
	w.expect("billable, as the project is", at(sam.times("2026-01-01", "2026-01-31"), 0, "billable"), true)
	w.expect("log", at(priya.get("/api/activity"), "events", 0), obj{
		"id": at(priya.get("/api/activity"), "events", 0, "id"), "at": at(priya.get("/api/activity"), "events", 0, "at"),
		"actor": "Timer (API key)", "area": "time", "summary": "Logged 1 hour 30 minutes for Sam on 5 January 2026: Work",
	})
	in["projectId"] = json.RawMessage(elsewhere)
	p.call("POST", "/v1/time", in, 404) // Sam is not on it
	p.call("POST", "/v1/time", obj{"minutes": 5}, 422)
	p.call("PATCH", "/v1/time/"+id, obj{"minutes": 60}, 204)
	list := at(p.get("/v1/time?from=2026-01-01&to=2026-12-31&personId="+str(sam.id)), "time")
	w.expect("changed", []any{at(list, 0, "minutes"), at(list, 0, "description"), at(list, 0, "date"), at(list, 0, "personId")}, []any{60, "Work", "2026-01-05", sam.id})
	w.expect("another's", len(at(p.get("/v1/time?from=2026-01-01&to=2026-12-31&personId="+str(priya.id)), "time").([]any)), 0)
	p.call("PATCH", "/v1/time/"+id, obj{"personId": priya.id}, 422)
	p.call("GET", "/v1/time?from=2025-01-01&to=2026-12-31", nil, 422)

	// A closed month stays closed, and late time moves on as anyone's does.
	priya.call("POST", "/api/agreements/"+agreement+"/close", closing("2026-01", 60, -540), 200)
	p.call("PATCH", "/v1/time/"+id, obj{"minutes": 1}, 409)
	p.call("DELETE", "/v1/time/"+id, nil, 409)
	in["projectId"] = json.RawMessage(project)
	late := str(at(p.call("POST", "/v1/time", in, 200), "id"))
	w.expect("counts in", at(p.get("/v1/time?from=2026-01-01&to=2026-12-31"), "time", 0, "countsIn"), "2026-02")
	p.call("DELETE", "/v1/time/"+late, nil, 204)

	priya.call("PUT", "/api/people/"+str(sam.id), obj{"role": "member", "active": false}, 204)
	p.call("POST", "/v1/time", in, 409)
	w.expect("people", at(p.get("/v1/people"), "people"), []obj{{"active": true, "id": priya.id, "name": "Priya"}, {"active": false, "id": sam.id, "name": "Sam"}})
}
