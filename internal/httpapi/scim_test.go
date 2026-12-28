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
