package httpapi

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

// scopes says who may use every route. A route missing from here fails the
// test, so nobody can add one without deciding.
var scopes = map[string][]string{
	"": {
		"GET /api/session", "POST /api/logout", "POST /api/setup", "GET /api/links/{secret}", "POST /api/links/{secret}",
		"POST /api/login", "POST /api/login/code", "POST /api/login/enrol", "POST /api/login/enrol/finish",
		"POST /api/login/passkey", "POST /api/login/passkey/finish",
		"GET /api/sso/oidc", "GET /api/sso/oidc/callback",
		"GET /api/sso/saml", "POST /api/sso/saml/acs", "GET /api/sso/saml/finish", "GET /api/sso/saml/metadata",
		"GET /api/logo", "GET /api/portal/session", "POST /api/portal/login", "GET /api/portal/links/{secret}", "POST /api/portal/links/{secret}",
		"POST /api/forgot", "POST /api/portal/forgot",
		"POST /api/stripe/webhook",
	},
	// For people at a client, who are not users. No user can reach these.
	"portal": {
		"GET /api/portal/home", "GET /api/portal/time", "GET /api/portal/time.xlsx", "GET /api/portal/invoices/{invoice}", "GET /api/portal/invoices/{invoice}/pdf", "POST /api/portal/password",
		"POST /api/portal/extra/{id}", "POST /api/portal/invoices/{invoice}/pay",
	},
	"work": {
		"GET /api/projects", "GET /api/balances", "GET /api/time", "POST /api/time", "PUT /api/time/{id}", "DELETE /api/time/{id}",
		"GET /api/account", "POST /api/account/password", "POST /api/account/recovery-codes",
		"POST /api/account/passkeys", "POST /api/account/passkeys/finish", "DELETE /api/account/passkeys/{id}",
		"POST /api/account/codes", "POST /api/account/codes/finish", "DELETE /api/account/codes",
		"GET /api/week", "POST /api/week/submit", "GET /api/week/todo",
		"GET /api/timer", "POST /api/timer", "PUT /api/timer", "DELETE /api/timer", "POST /api/timer/stop",
		"GET /api/calendar", "PUT /api/calendar", "DELETE /api/calendar", "GET /api/calendar/meetings", "POST /api/calendar/ignore", "POST /api/calendar/restore",
	},
	"clients": {
		"GET /api/dashboard", "GET /api/clients", "GET /api/clients/{id}", "PUT /api/clients/{id}/teams/{team}",
		"GET /api/teams", "GET /api/approvals", "GET /api/approvals/week", "POST /api/approvals/approve", "POST /api/approvals/return", "GET /api/agreements/{id}", "GET /api/invoices/{id}", "GET /api/invoices/{id}/pdf",
		"POST /api/agreements/{id}/replay", "DELETE /api/alerts/{id}",
	},
	"billing": {
		"GET /api/people", "POST /api/teams", "PUT /api/teams/{id}", "DELETE /api/teams/{id}",
		"POST /api/clients", "PUT /api/clients/{id}", "DELETE /api/clients/{id}/teams/{team}",
		"GET /api/clients/{id}/portal", "PUT /api/clients/{id}/portal",
		"GET /api/clients/{id}/portal/preview/home", "GET /api/clients/{id}/portal/preview/time", "GET /api/clients/{id}/portal/preview/time.xlsx", "GET /api/clients/{id}/portal/preview/invoices/{invoice}", "GET /api/clients/{id}/portal/preview/invoices/{invoice}/pdf",
		"POST /api/clients/{id}/contacts", "POST /api/contacts/{id}/link", "DELETE /api/contacts/{id}",
		"POST /api/projects", "PUT /api/projects/{id}",
		"GET /api/agreements", "POST /api/agreements", "DELETE /api/agreements/{id}", "POST /api/agreements/{id}/terms",
		"PUT /api/agreements/{id}/allowance", "PUT /api/agreements/{id}/end", "PUT /api/agreements/{id}/invoiced-from", "GET /api/agreements/{id}/ending", "POST /api/agreements/{id}/close",
		"POST /api/agreements/{id}/reopen", "POST /api/agreements/{id}/invoice",
		"POST /api/agreements/{id}/top-ups", "DELETE /api/agreements/{id}/top-ups/{block}",
		"GET /api/month-end", "GET /api/reports/time", "GET /api/reports/time.csv", "GET /api/reports/agreements", "GET /api/reports/invoices", "GET /api/reports/export.xlsx",
		"GET /api/reports/saved", "POST /api/reports/saved", "DELETE /api/reports/saved/{id}", "GET /api/invoices", "GET /api/invoices.csv", "POST /api/invoices/{id}/issue", "PUT /api/invoices/{id}/status",
		"PUT /api/invoices/{id}/draft", "POST /api/invoices/{id}/combine", "POST /api/invoices/{id}/move-out", "POST /api/invoices/{id}/redraft", "PUT /api/invoices/{id}/options",
		"GET /api/invoices/{id}/email", "POST /api/invoices/{id}/email", "PUT /api/invoices/{id}/reminders", "GET /api/email-status",
		"GET /api/agreements/{id}/extra", "POST /api/agreements/{id}/extra", "GET /api/extra", "DELETE /api/extra/{id}",
		"GET /api/invoices/{id}/payments", "GET /api/payment-status", "POST /api/payments/{payment}/dealt-with",
		"GET /api/imports", "POST /api/imports/{kind}", "GET /api/imports/{kind}/example.csv", "POST /api/imports/{kind}/missing.csv", "DELETE /api/imports/{id}",
		"GET /api/books", "POST /api/books/check", "GET /api/books/contacts", "GET /api/invoices/{id}/books", "POST /api/invoices/{id}/books", "PUT /api/invoices/{id}/books/contact",
	},
	"admin": {
		"GET /api/settings", "PUT /api/settings", "PUT /api/logo", "DELETE /api/logo", "GET /api/portal-settings", "PUT /api/portal-settings", "GET /api/activity", "GET /api/auth", "PUT /api/auth", "POST /api/auth/scim-token", "PUT /api/auth/groups/{id}",
		"PUT /api/people/{id}", "POST /api/people/{id}/reset", "POST /api/people/{id}/reset-sign-in",
		"POST /api/invites", "DELETE /api/invites/{id}",
		"GET /api/time-settings", "PUT /api/time-settings",
		"GET /api/email", "PUT /api/email", "POST /api/email/test", "POST /api/email/reminders", "POST /api/email/alerts", "GET /api/email/sent",
		"GET /api/online-payment", "PUT /api/online-payment", "GET /api/profit", "GET /api/costs", "PUT /api/costs/{id}", "DELETE /api/costs/{id}",
		"GET /api/keys", "POST /api/keys", "DELETE /api/keys/{id}",
		"GET /api/webhooks", "POST /api/webhooks", "PUT /api/webhooks/{id}", "DELETE /api/webhooks/{id}", "POST /api/webhooks/{id}/secret",
		"POST /api/webhooks/{id}/test", "GET /api/webhooks/{id}/messages", "POST /api/webhooks/{id}/messages/{message}",
		"GET /api/accounting", "PUT /api/accounting/app", "POST /api/accounting/connect", "GET /api/accounting/callback",
		"DELETE /api/accounting/connection", "GET /api/accounting/choices", "PUT /api/accounting/settings",
	},
}

func TestEveryRouteHasAScope(t *testing.T) {
	w := newWorld(t, "2026-04-02")
	priya := w.admin()
	grace, maya, sam := w.join(priya, "grace@example.com", "manager"), w.join(priya, "maya@example.com", "member"), w.join(priya, "sam@example.com", "member")
	priya.team("Success", true, maya)
	people := map[string]*person{"an admin": priya, "a manager": grace, "a team's lead": maya, "a member": sam}
	has := map[string][]string{
		"an admin": {"work", "clients", "billing", "admin"}, "a manager": {"work", "clients", "billing"},
		"a team's lead": {"work", "clients"}, "a member": {"work"}, "a client's contact": {"portal"},
	}
	for name, p := range people {
		w.expect(name+"'s scopes", at(p.get("/api/session"), "user", "scopes"), has[name])
	}

	people["a client's contact"] = priya.contact(priya.add("/api/clients", obj{"name": "Northfold"}), "ana@example.com")

	scopeOf := map[string]string{}
	for scope, routes := range scopes {
		for _, route := range routes {
			scopeOf[route] = scope
		}
	}
	status := func(p *person, method, path string) int {
		req, _ := http.NewRequest(method, address+path, nil)
		res, err := p.http.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	stranger := w.visitor()
	err := chi.Walk(w.routes, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		name := method + " " + route
		if strings.HasPrefix(route, "/scim/") || strings.HasPrefix(route, "/v1/") {
			if got := status(stranger, method, strings.ReplaceAll(route, "{id}", "1")); got != 401 {
				t.Errorf("%s without a token: got %d, want 401", name, got)
			}
			return nil
		}
		if !strings.HasPrefix(route, "/api/") {
			return nil
		}
		scope, listed := scopeOf[name]
		if !listed {
			t.Errorf("%s has no scope: decide who may use it", name)
		}
		delete(scopeOf, name)
		if scope == "" {
			return nil
		}
		path := strings.NewReplacer("{id}", "999", "{team}", "999", "{block}", "999", "{invoice}", "999", "{message}", "999").Replace(route)
		if got := status(stranger, method, path); got != 401 {
			t.Errorf("%s signed out: got %d, want 401", name, got)
		}
		for who, p := range people {
			allowed := slices.Contains(has[who], scope)
			if name == "GET /api/dashboard" && who == "a team's lead" {
				allowed = false // must say which team
			}
			if got := status(p, method, path); (got != 401 && got != 403) != allowed {
				t.Errorf("%s as %s: got %d, allowed %v", name, who, got, allowed)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for route := range scopeOf {
		t.Errorf("%s is listed but does not exist", route)
	}
}

// noMoney fails if a reply mentions anything that holds an amount.
func noMoney(t *testing.T, path string, body any) {
	t.Helper()
	text := strings.ToLower(str(body))
	for _, word := range []string{"pence", "rate", "fee", "amount", "invoice"} {
		if strings.Contains(text, word) {
			t.Errorf("%s mentions %q: %s", path, word, text)
		}
	}
}

func TestMembersNeverSeeMoney(t *testing.T) {
	w := newWorld(t, "2026-03-10")
	priya := w.admin()
	sam := w.join(priya, "sam@example.com", "member")
	_, project := harbour(priya, nil, sam)
	sam.add("/api/time", entry(project, "2026-01-05", 540))
	sam.add("/api/time", entry(project, "2026-02-05", 900))
	for _, path := range []string{"/api/session", "/api/projects", "/api/balances", "/api/time?from=2026-01-01&to=2026-12-31"} {
		noMoney(t, path, sam.get(path))
	}
	balance := at(sam.get("/api/balances"), 0)
	w.expect("allowed to the end of March", at(balance, "allowedMinutes"), 1800)
	w.expect("used so far", at(balance, "usedMinutes"), 1440)
	w.expect("settles", at(balance, "last"), "2026-03")
}

func TestTeamsSeeTheirOwnClients(t *testing.T) {
	w := newWorld(t, "2026-02-10")
	priya := w.admin()
	maya, owen := w.join(priya, "maya@example.com", "member"), w.join(priya, "owen@example.com", "member")
	nadia, sam := w.join(priya, "nadia@example.com", "member"), w.join(priya, "sam@example.com", "member")
	success, sales := priya.team("Success", false, maya, owen), priya.team("Sales", true, nadia)

	agreement, project := harbour(priya, nil, sam)
	client := str(at(priya.get("/api/projects"), 0, "clientId"))
	priya.change(client, obj{"reference": "PO 4471", "paymentDays": 14})
	other := priya.add("/api/clients", obj{"name": "Northfold"})
	sam.add("/api/time", entry(project, "2026-01-05", 540))
	invoice := str(at(priya.call("POST", "/api/agreements/"+agreement+"/close", closing("2026-01", 540, -60), 200), "invoice", "id"))
	priya.call("POST", "/api/invoices/"+invoice+"/issue", obj{"revision": 0}, 204)

	// Nothing until the client is given to a team.
	w.expect("clients", maya.get("/api/clients"), []obj{})
	maya.call("GET", "/api/clients/"+client, nil, 404)
	maya.call("PUT", "/api/clients/"+client+"/teams/"+success, obj{"ownerId": maya.id}, 404)
	priya.call("PUT", "/api/clients/"+client+"/teams/"+success, obj{"ownerId": nadia.id}, 422) // not on that team
	priya.call("PUT", "/api/clients/"+client+"/teams/"+success, obj{"ownerId": owen.id}, 204)
	priya.call("PUT", "/api/clients/"+client+"/teams/"+sales, obj{"ownerId": nil}, 204)

	// Customer success see the work, and no money anywhere.
	for _, path := range []string{"/api/clients", "/api/clients/" + client, "/api/dashboard?team=" + success} {
		noMoney(t, path, maya.get(path))
	}
	page := maya.get("/api/clients/" + client)
	w.expect("how they pay", []any{at(page, "reference"), at(page, "paymentDays"), at(maya.get("/api/clients"), 0, "reference")}, []any{"", nil, ""})
	w.expect("which others see", at(nadia.get("/api/clients/"+client), "paymentDays"), 14)
	w.expect("projects", at(page, "projectList", 0, "name"), "Website")
	w.expect("agreement", at(page, "agreementList", 0, "allowanceMinutes"), 600)
	w.expect("work", at(page, "work", 0, "minutes"), 540)
	w.expect("owner", at(page, "teams", 1, "ownerName"), "Sam")
	maya.call("GET", "/api/agreements/"+agreement, nil, 404)
	maya.call("GET", "/api/invoices/"+invoice, nil, 404)

	// Sales see both.
	dashboard := nadia.get("/api/dashboard?team=" + sales)
	w.expect("monthly value", at(dashboard, "monthlyValuePence"), 1000_00)
	w.expect("months", len(at(dashboard, "months").([]any)), 6)
	w.expect("worked in January", at(dashboard, "months", 4, "usedMinutes"), 540)
	w.expect("billed in February", at(dashboard, "months", 5, "billedPence"), 1000_00)
	w.expect("agreement fee", at(nadia.get("/api/clients/"+client), "agreementList", 0, "monthlyFeePence"), 1000_00)
	w.expect("invoice", at(nadia.get("/api/invoices/"+invoice), "subtotalPence"), 1000_00)
	nadia.get("/api/agreements/" + agreement)

	// Nobody sees past their own teams.
	nadia.call("GET", "/api/dashboard?team="+success, nil, 404)
	nadia.call("GET", "/api/clients/"+other, nil, 404)
	w.expect("Nadia's teams", len(nadia.get("/api/teams").([]any)), 1)
	w.expect("a manager's teams", len(priya.get("/api/teams").([]any)), 2)
	sam.call("GET", "/api/clients/"+client, nil, 403)

	// A lead chooses who looks after a client. Others on the team cannot.
	maya.call("PUT", "/api/clients/"+client+"/teams/"+success, obj{"ownerId": maya.id}, 204)
	owen.call("PUT", "/api/clients/"+client+"/teams/"+success, obj{"ownerId": owen.id}, 403)
	maya.call("PUT", "/api/clients/"+client+"/teams/"+sales, obj{"ownerId": nil}, 403)

	// Leaving a team ends both the view and the assignment.
	priya.call("PUT", "/api/teams/"+success, obj{"name": "Success", "kind": "success", "members": []obj{{"userId": owen.id, "lead": true}}}, 204)
	maya.call("GET", "/api/clients", nil, 403)
	w.expect("owner after leaving", at(owen.get("/api/clients"), 0, "teams", 1, "ownerId"), nil)
	priya.call("DELETE", "/api/clients/"+client+"/teams/"+success, nil, 204)
	w.expect("clients after unassigning", owen.get("/api/clients"), []obj{})
}

func TestFlagsForAttention(t *testing.T) {
	w := newWorld(t, "2026-01-20")
	priya := w.admin()
	client := priya.add("/api/clients", obj{"name": "Harbour"})
	flags := func(want ...string) {
		t.Helper()
		w.expect("flags", at(priya.get("/api/clients"), 0, "flags"), append([]string{}, want...))
	}
	flags("nothing")
	agreement := priya.add("/api/agreements", obj{
		"clientId": json.RawMessage(client), "name": "Support", "kind": "monthly", "start": "2026-01-01", "billOverage": true,
		"terms": obj{"monthlyFeePence": 1000_00, "allowanceMinutes": 600, "overageRatePence": 100_00},
	})
	project := priya.add("/api/projects", obj{"name": "Website", "clientId": json.RawMessage(client), "agreementId": json.RawMessage(agreement)})
	flags("quiet")
	priya.add("/api/time", entry(project, "2026-01-19", 509))
	flags()
	priya.add("/api/time", entry(project, "2026-01-19", 1))
	flags("near")
	priya.add("/api/time", entry(project, "2026-01-19", 91))
	flags("over")
	priya.call("PUT", "/api/agreements/"+agreement+"/end", obj{"end": "2026-03-21"}, 204)
	flags("ending", "over")
}

func TestAddingAFixedPriceProject(t *testing.T) {
	w := newWorld(t, "2026-01-20")
	priya := w.admin()
	client := json.RawMessage(priya.add("/api/clients", obj{"name": "Harbour"}))
	in := obj{"name": "Site launch", "clientId": client, "fixedPrice": obj{"feePence": 0, "start": "2026-01-01"}}
	priya.call("POST", "/api/projects", in, 422)
	w.expect("nothing left behind", len(priya.get("/api/projects").([]any)), 0)
	in["fixedPrice"] = obj{"feePence": 3500_00, "estimateMinutes": 2400, "start": "2026-01-01"}
	priya.add("/api/projects", in)
	page := priya.get("/api/clients/" + string(client))
	w.expect("project's agreement", at(page, "projectList", 0, "agreementName"), "Site launch")
	w.expect("fixed price", at(page, "agreementList", 0, "fixedFeePence"), 3500_00)

	// Internal work can be given to a client later, and then stays there.
	internal := priya.add("/api/projects", obj{"name": "Research"})
	priya.call("PUT", "/api/projects/"+internal, obj{"name": "Research", "clientId": client, "active": true}, 204)
	other := json.RawMessage(priya.add("/api/clients", obj{"name": "Northfold"}))
	priya.call("PUT", "/api/projects/"+internal, obj{"name": "Research", "clientId": other, "active": true}, 204)
	w.expect("still Harbour's", len(at(priya.get("/api/clients/"+string(client)), "projectList").([]any)), 2)
}
