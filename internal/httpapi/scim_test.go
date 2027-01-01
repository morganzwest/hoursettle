package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"testing"
)

// directory is an identity provider pushing accounts over SCIM.
type directory struct {
	w     *world
	token string
}

func (d *directory) call(method, path, body string, want int) any {
	d.w.t.Helper()
	req, _ := http.NewRequest(method, address+"/scim/v2"+path, bytes.NewReader([]byte(body)))
	req.Header.Set("Authorization", "Bearer "+d.token)
	req.Header.Set("Content-Type", "application/scim+json")
	res, err := d.w.visitor().http.Do(req)
	if err != nil {
		d.w.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode != want {
		d.w.t.Fatalf("%s %s: got %d %s, want %d", method, path, res.StatusCode, raw, want)
	}
	var out any
	_ = json.Unmarshal(raw, &out)
	return out
}

func TestSCIM(t *testing.T) {
	w := newWorld(t, "2026-04-02")
	priya := w.admin()
	priya.auth(obj{"scim": true, "domains": []string{"example.com"}}, 422) // no token yet
	d := &directory{w, at(priya.call("POST", "/api/auth/scim-token", nil, 200), "secret").(string)}
	d.call("GET", "/Users", "", 401) // still off
	priya.auth(obj{"scim": true, "domains": []string{"example.com"}}, 204)
	(&directory{w, "guess"}).call("GET", "/Users", "", 401)
	d.call("GET", "/ServiceProviderConfig", "", 200)

	// Accounts, as Okta creates them.
	find := func(filter string) any {
		t.Helper()
		return d.call("GET", "/Users?filter="+url.QueryEscape(filter), "", 200)
	}
	w.expect("not there yet", at(find(`userName eq "maya@example.com"`), "totalResults"), 0)
	made := d.call("POST", "/Users", `{"schemas":["urn:ietf:params:scim:schemas:core:2.0:User"],"userName":"maya@example.com","externalId":"00u1",
		"name":{"givenName":"Maya","familyName":"Lind"},"emails":[{"primary":true,"value":"maya@example.com","type":"work"}],"active":true,"locale":"en-GB"}`, 201)
	maya := at(made, "id").(string)
	w.expect("name", at(made, "displayName"), "Maya Lind")
	w.expect("clash", at(d.call("POST", "/Users", `{"userName":"MAYA@example.com"}`, 409), "scimType"), "uniqueness")
	d.call("POST", "/Users", `{"userName":"maya@elsewhere.example"}`, 400)
	w.expect("found by external ID", at(find(`externalId eq "00u1"`), "Resources", 0, "id"), maya)
	w.expect("found by name", at(find(`userName eq "Maya@example.com"`), "Resources", 0, "id"), maya)
	d.call("GET", `/Users?filter=`+url.QueryEscape(`title co "x"`), "", 400)
	page := d.call("GET", "/Users?startIndex=2&count=1", "", 200)
	w.expect("second page", at(page, "Resources", 0, "id"), maya)
	w.expect("total", at(page, "totalResults"), 2)
	w.expect("role", at(priya.get("/api/people"), "users", 0, "role"), "member")

	// They choose a password from a link, as anyone else would.
	link := at(priya.call("POST", "/api/people/"+maya+"/reset", nil, 200), "secret").(string)
	browser := w.visitor()
	browser.call("POST", "/api/links/"+link, obj{"password": password}, 200)

	// Groups decide who is on a team once they are linked.
	group := at(d.call("POST", "/Groups", `{"displayName":"Success people","members":[]}`, 201), "id").(string)
	team := priya.team("Success", false, priya)
	priya.call("PUT", "/api/auth/groups/"+group, obj{"teamId": json.RawMessage(team)}, 204)
	members := func(want int) {
		t.Helper()
		w.expect("on the team", len(at(priya.get("/api/teams"), 0, "members").([]any)), want)
	}
	members(0)
	patch := func(path, operations string, want int) any {
		t.Helper()
		return d.call("PATCH", path, `{"schemas":["urn:ietf:params:scim:api:messages:2.0:PatchOp"],"Operations":[`+operations+`]}`, want)
	}
	patch("/Groups/"+group, `{"op":"Add","path":"members","value":[{"value":"`+maya+`"}]}`, 200)
	members(1)
	browser.get("/api/clients")
	priya.call("PUT", "/api/teams/"+team, obj{"name": "Success", "kind": "success", "members": []obj{}}, 409) // the group decides
	priya.call("PUT", "/api/teams/"+team, obj{"name": "Success", "kind": "success", "members": []obj{{"userId": json.RawMessage(maya), "lead": true}}}, 204)
	patch("/Groups/"+group, `{"op":"add","path":"members","value":[{"value":"`+maya+`"}]}`, 200)
	w.expect("still the lead", at(priya.get("/api/teams"), 0, "members", 0, "lead"), true)
	patch("/Groups/"+group, `{"op":"remove","path":"members[value eq \"`+maya+`\"]"}`, 200)
	members(0)
	patch("/Groups/"+group, `{"op":"replace","value":{"id":"`+group+`","displayName":"Success"}},{"op":"replace","path":"members","value":[{"value":"`+maya+`"}]}`, 200)
	members(1)
	w.expect("renamed", at(d.call("GET", "/Groups?filter="+url.QueryEscape(`displayName eq "Success"`), "", 200), "Resources", 0, "id"), group)

	// Changes, as Entra sends them.
	patch("/Users/"+maya, `{"op":"Replace","path":"name.givenName","value":"May"}`, 200)
	w.expect("given name alone", at(d.call("GET", "/Users/"+maya, "", 200), "displayName"), "May Lind")
	patch("/Users/"+maya, `{"op":"Replace","path":"active","value":"perhaps"}`, 400)
	if _, err := w.pool.Exec(t.Context(), "INSERT INTO calendars (user_id, address, site) VALUES ($1, 'x', 'calendar.example')", maya); err != nil {
		t.Fatal(err)
	}
	w.expect("off", at(patch("/Users/"+maya, `{"op":"Replace","path":"active","value":"False"}`, 200), "active"), false)
	browser.call("GET", "/api/projects", nil, 401)
	var calendars int
	if err := w.pool.QueryRow(t.Context(), "SELECT count(*) FROM calendars").Scan(&calendars); err != nil || calendars != 0 {
		t.Errorf("%d calendars left, %v", calendars, err)
	}
	w.expect("back on", at(patch("/Users/"+maya, `{"op":"replace","value":{"active":true}}`, 200), "active"), true)

	// A link sent to an old address is no way in once the address has changed.
	reset := at(priya.call("POST", "/api/people/"+maya+"/reset", obj{}, 200), "secret").(string)
	browser.get("/api/links/" + reset)
	patch("/Users/"+maya, `{"op":"replace","path":"userName","value":"may@example.com"}`, 200)
	browser.call("GET", "/api/links/"+reset, nil, 404)
	patch("/Users/"+maya, `{"op":"replace","path":"userName","value":"maya@example.com"}`, 200)

	// The last admin stays, whatever the provider says.
	patch("/Users/"+str(priya.id), `{"op":"replace","value":{"active":false}}`, 409)
	d.call("DELETE", "/Users/"+str(priya.id), "", 409)

	// Deleting turns the account off and frees it to be made again.
	d.call("DELETE", "/Users/"+maya, "", 204)
	d.call("GET", "/Users/"+maya, "", 404)
	members(0)
	w.expect("same account", at(d.call("POST", "/Users", `{"userName":"maya@example.com","displayName":"Maya Lind","active":true}`, 201), "id"), maya)
	d.call("DELETE", "/Groups/"+group, "", 204)

	old := *d
	d.token = at(priya.call("POST", "/api/auth/scim-token", nil, 200), "secret").(string)
	old.call("GET", "/Users", "", 401)
	d.call("GET", "/Users", "", 200)
}

// directory turns SCIM on, with any other changes to how people sign in.
func (p *person) directory(changes obj) *directory {
	p.w.t.Helper()
	d := &directory{p.w, at(p.call("POST", "/api/auth/scim-token", nil, 200), "secret").(string)}
	in := obj{"scim": true, "domains": []string{"example.com"}}
	for k, v := range changes {
		in[k] = v
	}
	p.auth(in, 204)
	return d
}

func (d *directory) patch(id int64, fields string) {
	d.w.t.Helper()
	d.call("PATCH", "/Users/"+str(id), `{"Operations":[{"op":"replace","value":`+fields+`}]}`, 200)
}

// about returns someone as the People page shows them.
func (p *person) about(id int64) any {
	p.w.t.Helper()
	for _, u := range at(p.get("/api/people"), "users").([]any) {
		if str(at(u, "id")) == str(id) {
			return u
		}
	}
	p.w.t.Fatalf("nobody has the ID %d", id)
	return nil
}

func TestAddingSomeoneAgainOverSCIM(t *testing.T) {
	w := newWorld(t, "2026-04-02")
	priya := w.admin()
	provider := newIssuer(w)
	d := priya.directory(obj{"oidc": obj{"on": true, "name": "", "issuer": provider.URL, "clientId": "hours", "secret": "client-secret"}})

	// An admin with every way to sign in, a team, a project and some time.
	sam := w.join(priya, "sam@example.com", "admin")
	key := &securityKey{}
	made := key.create(sam.call("POST", "/api/account/passkeys", nil, 200))
	sam.call("POST", "/api/account/passkeys/finish", obj{"name": "Laptop", "response": made}, 204)
	secret := at(sam.call("POST", "/api/account/codes", nil, 200), "secret").(string)
	sam.call("POST", "/api/account/codes/finish", w.code(secret), 200)
	other := w.visitor()
	w.expect("notice", other.sso(provider, "s1", "sam@example.com", nil), nil)
	priya.team("Success", false, sam)
	_, project := harbour(priya, nil, sam)
	sam.add("/api/time", entry(project, "2026-04-01", 60))
	payroll := sam.key("Payroll", "time")
	link := func() string {
		t.Helper()
		return at(priya.call("POST", "/api/people/"+str(sam.id)+"/reset", nil, 200), "secret").(string)
	}
	before := link()

	d.call("DELETE", "/Users/"+str(sam.id), "", 204)
	while := link()
	again := d.call("POST", "/Users", `{"userName":"Sam@example.com","displayName":"Sam Reed","externalId":"00u2"}`, 201)
	w.expect("the same account", at(again, "id"), str(sam.id))
	w.expect("activity", at(priya.get("/api/activity?area=people"), "events", 0, "summary"),
		"Brought back the earlier account of Sam for Sam Reed (Sam@example.com), as a member with its access reset")

	// It starts as a new one would.
	now := priya.about(sam.id)
	w.expect("active", at(now, "active"), true)
	w.expect("role", at(now, "role"), "member")
	w.expect("teams", at(now, "teams"), []any{})
	w.expect("ways to sign in", at(now, "protection"), obj{"password": false, "passkeys": 0, "codes": false, "sso": false, "scim": true})
	w.expect("on the team", len(at(priya.get("/api/teams"), 0, "members").([]any)), 0)
	var left int
	if err := w.pool.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM passkeys) + (SELECT count(*) FROM authenticators)
		+ (SELECT count(*) FROM recovery_codes) + (SELECT count(*) FROM identities)`).Scan(&left); err != nil || left != 0 {
		t.Errorf("%d ways to sign in left, %v", left, err)
	}
	sam.call("GET", "/api/projects", nil, 401)
	other.call("GET", "/api/projects", nil, 401)
	v := w.visitor()
	v.login("sam@example.com", 422)
	v.call("POST", "/api/login/passkey/finish", key.answer(v.call("POST", "/api/login/passkey", nil, 200), 0x05, address), 422)
	w.expect("refused", v.sso(provider, "s1", "sam.old@example.com", nil) != nil, true)
	v.call("GET", "/api/links/"+before, nil, 404)
	v.call("GET", "/api/links/"+while, nil, 404)

	// Their time stays, and so does a key, which is the company's.
	w.expect("time", at(priya.get("/api/time?from=2026-04-01&to=2026-04-30"), 0, "minutes"), 60)
	payroll.get("/v1/people")

	// From here on it is like any other account.
	v.call("POST", "/api/links/"+link(), obj{"password": "another password"}, 200)
	w.expect("projects", len(v.get("/api/projects").([]any)), 0)
	v.call("GET", "/api/people", nil, 403)
}

func TestTurningAccountsOnAgain(t *testing.T) {
	w := newWorld(t, "2026-04-02")
	priya := w.admin()
	d := priya.directory(nil)
	sam := w.join(priya, "sam@example.com", "admin")
	path := "/api/people/" + str(sam.id)
	byHand := func(p *person, active bool) {
		t.Helper()
		p.call("PUT", path, obj{"role": "admin", "active": active}, 204)
	}
	check := func(what, role string, hasPassword bool) {
		t.Helper()
		now := priya.about(sam.id)
		w.expect(what+": active", at(now, "active"), true)
		w.expect(what+": role", at(now, "role"), role)
		w.expect(what+": password", at(now, "protection", "password"), hasPassword)
	}

	// The same person keeps everything.
	d.patch(sam.id, `{"externalId":"00u1"}`)
	d.patch(sam.id, `{"active":false}`)
	d.patch(sam.id, `{"active":true}`)
	check("the provider", "admin", true)
	d.patch(sam.id, `{"active":false}`)
	d.patch(sam.id, `{"active":true,"externalId":"00u1"}`)
	check("the provider, with the same ID", "admin", true)
	byHand(priya, false)
	byHand(priya, true)
	check("an admin", "admin", true)
	w.visitor().login("sam@example.com", 200)

	// Another ID is another person, who gets only what the groups say.
	priya.team("Sales", false, sam)
	team := priya.team("Success", false, sam)
	group := at(d.call("POST", "/Groups", `{"displayName":"Success","members":[{"value":"`+str(sam.id)+`"}]}`, 201), "id").(string)
	priya.call("PUT", "/api/auth/groups/"+group, obj{"teamId": json.RawMessage(team)}, 204)
	d.patch(sam.id, `{"active":false}`)
	d.patch(sam.id, `{"active":true,"externalId":"00u2"}`)
	check("another ID", "member", false)
	teams := at(priya.about(sam.id), "teams")
	w.expect("teams", len(teams.([]any)), 1)
	w.expect("team", at(teams, 0, "name"), "Success")
	w.expect("lead", at(teams, 0, "lead"), false)

	// It is the same if the ID comes first.
	byHand(priya, true)
	d.patch(sam.id, `{"active":false}`)
	d.patch(sam.id, `{"externalId":"00u3"}`)
	d.patch(sam.id, `{"active":true}`)
	check("another ID first", "member", false)

	// A new ID for somebody who is at work changes nothing else.
	byHand(priya, true)
	d.patch(sam.id, `{"externalId":"00u4"}`)
	check("a new ID while on", "admin", false)

	// An account that an admin turned on since stays as it is, and the last
	// admin stays in charge.
	reset := at(priya.call("POST", path+"/reset", nil, 200), "secret").(string)
	w.visitor().call("POST", "/api/links/"+reset, obj{"password": password}, 200)
	d.call("DELETE", "/Users/"+str(sam.id), "", 204)
	byHand(priya, true)
	back := w.visitor()
	back.login("sam@example.com", 200)
	back.call("PUT", "/api/people/"+str(priya.id), obj{"role": "admin", "active": false}, 204)
	d.call("POST", "/Users", `{"userName":"sam@example.com","active":false}`, 409)
	w.expect("the same account", at(d.call("POST", "/Users", `{"userName":"sam@example.com"}`, 201), "id"), str(sam.id))
	back.get("/api/auth")
	w.expect("role", at(back.about(sam.id), "role"), "admin")
}
