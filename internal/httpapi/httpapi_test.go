package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/alexedwards/scs/v2"
	"github.com/go-chi/chi/v5"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/morganzwest/hoursettle/internal/app"
	"github.com/morganzwest/hoursettle/internal/fakestripe"
	"github.com/morganzwest/hoursettle/internal/testdb"
)

const (
	password = "a long password"
	address  = "http://hoursettle.test" // where the app believes it is
)

// world is a running server with a clock the test controls.
type world struct {
	t      *testing.T
	now    time.Time
	app    *app.App
	pool   *pgxpool.Pool
	config Config
	server *httptest.Server
	routes chi.Routes
	stripe *fakestripe.Server
	site   http.HandlerFunc // where calendars are
}

func newWorld(t *testing.T, today string) *world {
	t.Helper()
	return newWorldWith(t, today, func(*app.Options) {})
}

func newWorldWith(t *testing.T, today string, change func(*app.Options)) *world {
	t.Helper()
	t.Parallel()
	w := &world{t: t}
	w.travel(today)
	log := slog.New(slog.NewTextHandler(t.Output(), nil)) // shown when a test fails
	w.pool = testdb.New(t)
	w.stripe = fakestripe.New(func() time.Time { return w.now })
	options := app.Options{URL: address, SecretKey: strings.Repeat("test key ", 4), Now: func() time.Time { return w.now }, Log: log, Calendars: calendarSite{w}, Stripe: w.stripe}
	change(&options)
	a, err := app.New(w.pool, options)
	if err != nil {
		t.Fatal(err)
	}
	w.app = a
	w.config = Config{
		App:      a,
		Sessions: scs.New(),
		Log:      log,
		Web: fstest.MapFS{
			"index.html":    {Data: []byte("<title>Hoursettle</title>")},
			"assets/app.js": {Data: []byte("run()")},
		},
	}
	handler := New(w.config)
	w.routes = handler.(chi.Routes)
	w.server = httptest.NewServer(handler)
	t.Cleanup(w.server.Close)
	return w
}

func (w *world) travel(today string) {
	now, err := time.Parse(time.DateOnly, today)
	if err != nil {
		w.t.Fatal(err)
	}
	w.now = now.Add(9 * time.Hour)
}

// person is a browser with its own cookies.
type person struct {
	w    *world
	http *http.Client
	id   int64
}

type obj = map[string]any

func (w *world) visitor() *person {
	jar, _ := cookiejar.New(nil)
	// The app's own address leads to the test server, and any other is real.
	dial := func(ctx context.Context, network, to string) (net.Conn, error) {
		if to == "hoursettle.test:80" {
			to = w.server.Listener.Addr().String()
		}
		return new(net.Dialer).DialContext(ctx, network, to)
	}
	transport := &http.Transport{DialContext: dial}
	w.t.Cleanup(transport.CloseIdleConnections)
	return &person{w: w, http: &http.Client{Jar: jar, Transport: transport}}
}

// call sends a request, checks the status and returns the decoded body.
func (p *person) call(method, path string, body any, want int) any {
	p.w.t.Helper()
	var reader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			p.w.t.Fatal(err)
		}
		reader = bytes.NewReader(encoded)
	}
	req, err := http.NewRequest(method, address+path, reader)
	if err != nil {
		p.w.t.Fatal(err)
	}
	res, err := p.http.Do(req)
	if err != nil {
		p.w.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	if res.StatusCode != want {
		p.w.t.Fatalf("%s %s: got %d %s, want %d", method, path, res.StatusCode, raw, want)
	}
	var out any
	if len(raw) > 0 && strings.Contains(res.Header.Get("Content-Type"), "json") {
		if err := json.Unmarshal(raw, &out); err != nil {
			p.w.t.Fatalf("%s %s: %v in %s", method, path, err, raw)
		}
	}
	return out
}

func (p *person) get(path string) any { p.w.t.Helper(); return p.call("GET", path, nil, 200) }
func (p *person) add(path string, body obj) string {
	p.w.t.Helper()
	return str(at(p.call("POST", path, body, 200), "id"))
}

func str(v any) string { b, _ := json.Marshal(v); return string(b) }

// at digs into a decoded body: at(v, "items", 0, "month").
func at(v any, path ...any) any {
	for _, step := range path {
		switch s := step.(type) {
		case string:
			m, _ := v.(obj)
			v = m[s]
		case int:
			list, _ := v.([]any)
			if s >= len(list) {
				return nil
			}
			v = list[s]
		}
	}
	return v
}

func (w *world) expect(what string, got, want any) {
	w.t.Helper()
	if str(got) != str(want) {
		w.t.Errorf("%s = %s, want %s", what, str(got), str(want))
	}
}

// admin sets Hoursettle up.
func (w *world) admin() *person {
	w.t.Helper()
	p := w.visitor()
	out := p.call("POST", "/api/setup", obj{"company": "Marlow", "name": "Priya", "email": "priya@example.com", "password": password}, 200)
	p.id = int64(at(out, "user", "id").(float64))
	return p
}

// team creates a team led by the first person given, and returns its ID.
func (p *person) team(name string, money bool, people ...*person) string {
	p.w.t.Helper()
	members := []obj{}
	for i, m := range people {
		members = append(members, obj{"userId": m.id, "lead": i == 0})
	}
	return p.add("/api/teams", obj{"name": name, "kind": "success", "seesMoney": money, "members": members})
}

func (w *world) join(admin *person, email, role string) *person {
	w.t.Helper()
	secret := at(admin.call("POST", "/api/invites", obj{"email": email, "role": role}, 200), "secret").(string)
	p := w.visitor()
	out := p.call("POST", "/api/links/"+secret, obj{"name": "Sam", "password": password}, 200)
	p.id = int64(at(out, "user", "id").(float64))
	return p
}

// harbour sets up the example client, 10 hours a month averaged over 3, with a
// project the given people are on. It returns the agreement and project ids.
func harbour(manager *person, changes obj, people ...*person) (agreement, project string) {
	manager.w.t.Helper()
	client := manager.add("/api/clients", obj{"name": "Harbour"})
	in := obj{
		"clientId": json.RawMessage(client), "name": "Support", "kind": "averaged", "start": "2026-01-01",
		"windowMonths": 3, "billOverage": true,
		"terms": obj{"monthlyFeePence": 1000_00, "allowanceMinutes": 600, "overageRatePence": 100_00},
	}
	for k, v := range changes {
		in[k] = v
	}
	agreement = manager.add("/api/agreements", in)
	ids := []int64{}
	for _, p := range people {
		ids = append(ids, p.id)
	}
	project = manager.add("/api/projects", obj{
		"name": "Website", "clientId": json.RawMessage(client), "agreementId": json.RawMessage(agreement), "memberIds": ids,
	})
	return agreement, project
}

func entry(project, day string, minutes int) obj {
	return obj{"projectId": json.RawMessage(project), "workedOn": day, "minutes": minutes, "description": "Work", "billable": true}
}

func closing(month string, used, balance int) obj {
	return obj{"month": month, "usedMinutes": used, "balanceMinutes": balance}
}

func TestAccounts(t *testing.T) {
	w := newWorld(t, "2026-04-02")
	w.expect("needsSetup", at(w.visitor().get("/api/session"), "needsSetup"), true)
	priya := w.admin()
	w.visitor().call("POST", "/api/setup", obj{"company": "X", "name": "X", "email": "x@example.com", "password": password}, 409)
	w.expect("needsSetup", at(w.visitor().get("/api/session"), "needsSetup"), false)

	v := w.visitor()
	v.call("POST", "/api/login", obj{"email": "priya@example.com", "password": "wrong password"}, 422)
	v.call("POST", "/api/login", obj{"email": "nobody@example.com", "password": password}, 422)
	v.call("POST", "/api/login", obj{"email": "PRIYA@example.com", "password": password}, 200)
	v.get("/api/clients")
	v.call("POST", "/api/logout", nil, 204)
	v.call("GET", "/api/clients", nil, 401)

	// An invite works once, and only for a week.
	secret := at(priya.call("POST", "/api/invites", obj{"email": "sam@example.com", "role": "member"}, 200), "secret").(string)
	w.expect("invited email", at(v.get("/api/links/"+secret), "email"), "sam@example.com")
	v.call("POST", "/api/links/"+secret, obj{"name": "Sam", "password": "short"}, 422)
	sam := w.visitor()
	samID := str(at(sam.call("POST", "/api/links/"+secret, obj{"name": "Sam", "password": password}, 200), "user", "id"))
	v.call("POST", "/api/links/"+secret, obj{"name": "Sam", "password": password}, 404)
	priya.call("POST", "/api/invites", obj{"email": "sam@example.com", "role": "member"}, 409)
	old := at(priya.call("POST", "/api/invites", obj{"email": "tom@example.com", "role": "member"}, 200), "secret").(string)
	w.travel("2026-04-10")
	v.call("GET", "/api/links/"+old, nil, 404)

	// A password reset signs the person out everywhere else.
	priya.call("POST", "/api/people/"+samID+"/reset", nil, 403) // she signed in eight days ago
	priya.call("POST", "/api/login", obj{"email": "priya@example.com", "password": password}, 200)
	reset := at(priya.call("POST", "/api/people/"+samID+"/reset", nil, 200), "secret").(string)
	sam.get("/api/projects")
	again := w.visitor()
	again.call("POST", "/api/links/"+reset, obj{"name": "", "password": "another password"}, 200)
	sam.call("GET", "/api/projects", nil, 401)
	again.get("/api/projects")

	// Turning an account off works at once, but someone must be in charge.
	priya.call("PUT", "/api/people/"+samID, obj{"role": "member", "active": false}, 204)
	again.call("GET", "/api/projects", nil, 401)
	again.call("POST", "/api/login", obj{"email": "sam@example.com", "password": "another password"}, 422)
	priyaID := str(priya.id)
	priya.call("PUT", "/api/people/"+priyaID, obj{"role": "member", "active": true}, 409)
	priya.call("PUT", "/api/people/"+priyaID, obj{"role": "manager", "active": false}, 409)
	priya.get("/api/people")
}

func TestMembersReachOnlyTheirOwnWork(t *testing.T) {
	w := newWorld(t, "2026-01-20")
	priya := w.admin()
	sam, tom := w.join(priya, "sam@example.com", "member"), w.join(priya, "tom@example.com", "member")
	_, project := harbour(priya, nil, sam)

	id := sam.add("/api/time", entry(project, "2026-01-05", 60))
	tom.call("POST", "/api/time", entry(project, "2026-01-05", 60), 404)
	tom.call("PUT", "/api/time/"+id, entry(project, "2026-01-05", 90), 404)
	tom.call("DELETE", "/api/time/"+id, nil, 404)
	w.expect("Tom's projects", len(tom.get("/api/projects").([]any)), 0)

	// Asking for someone else's time still returns only your own.
	everyone := "/api/time?from=2026-01-01&to=2026-01-31"
	w.expect("Tom's time", len(tom.get(everyone+"&user="+str(sam.id)).([]any)), 0)
	w.expect("a manager's view", len(priya.get(everyone).([]any)), 1)
	priya.call("PUT", "/api/time/"+id, entry(project, "2026-01-05", 90), 204)
	w.expect("corrected time", at(sam.get(everyone), 0, "minutes"), 90)
}

// The example in the README: 9, 15 and 8 hours against 10 a month.
func TestAFullQuarter(t *testing.T) {
	w := newWorld(t, "2026-03-20")
	priya := w.admin()
	sam := w.join(priya, "sam@example.com", "member")
	priya.call("PUT", "/api/settings", obj{
		"companyName": "Marlow", "address": "", "paymentDetails": "", "paymentDays": 30,
		"taxLabel": "VAT", "taxRateBasisPoints": 2000, "nextInvoice": 1,
	}, 204)
	agreement, project := harbour(priya, nil, sam)
	january := sam.add("/api/time", entry(project, "2026-01-05", 540))
	sam.add("/api/time", entry(project, "2026-02-05", 900))
	sam.add("/api/time", entry(project, "2026-03-05", 480))
	end := "/api/agreements/" + agreement

	// Months close in order, and only once they are over.
	priya.call("POST", end+"/close", closing("2026-02", 900, 240), 409)
	priya.call("POST", end+"/close", closing("2026-01", 540, -60), 200)
	priya.call("POST", end+"/close", closing("2026-01", 540, -60), 409)
	priya.call("POST", end+"/close", closing("2026-02", 900, 240), 200)
	priya.call("POST", end+"/close", closing("2026-03", 480, 120), 409)

	// Closing locks the time.
	sam.call("PUT", "/api/time/"+january, entry(project, "2026-01-05", 600), 409)
	sam.call("DELETE", "/api/time/"+january, nil, 409)

	w.travel("2026-04-02")
	item := at(priya.get("/api/month-end"), "items", 0)
	w.expect("month", at(item, "month"), "2026-03")
	w.expect("billed", at(item, "window", "billedMinutes"), 120)

	// Someone adds time while the manager is looking at the old figures.
	extra := sam.add("/api/time", entry(project, "2026-03-31", 60))
	priya.call("POST", end+"/close", closing("2026-03", 480, 120), 409)
	sam.call("DELETE", "/api/time/"+extra, nil, 204)
	id := str(at(priya.call("POST", end+"/close", closing("2026-03", 480, 120), 200), "invoice", "id"))

	// Late time leaves the closed quarter alone and counts in April.
	sam.add("/api/time", entry(project, "2026-02-10", 60))
	late := at(sam.get("/api/time?from=2026-02-10&to=2026-02-10"), 0)
	w.expect("late time counts in", at(late, "countsIn"), "2026-04")

	inv := priya.get("/api/invoices/" + id)
	w.expect("lines", at(inv, "lines"), []obj{
		{"amountPence": 1000_00, "description": "Monthly fee, March 2026"},
		{"amountPence": 200_00, "description": "2 hours over the agreed hours, at £100.00 an hour"},
	})
	w.expect("total", at(inv, "totalPence"), 1440_00)
	w.expect("statement months", len(at(inv, "parts", 0, "statement", "months").([]any)), 3)
	w.expect("number before issue", at(inv, "number"), nil)

	// Issuing fixes the details, whatever changes afterwards.
	priya.call("POST", "/api/invoices/"+id+"/issue", obj{"revision": 0}, 204)
	priya.call("POST", "/api/invoices/"+id+"/issue", obj{"revision": 0}, 409)
	priya.call("PUT", "/api/settings", obj{
		"companyName": "Renamed", "address": "", "paymentDetails": "", "paymentDays": 30,
		"taxLabel": "VAT", "taxRateBasisPoints": 0, "nextInvoice": 2,
	}, 204)
	inv = priya.get("/api/invoices/" + id)
	w.expect("number", at(inv, "number"), 1)
	w.expect("due", at(inv, "dueOn"), "2026-05-02")
	w.expect("seller", at(inv, "sellerName"), "Marlow")
	w.expect("total", at(inv, "totalPence"), 1440_00)

	// A mistake: void, reopen, correct, close again.
	priya.call("POST", end+"/reopen", nil, 409)
	priya.call("PUT", "/api/invoices/"+id+"/status", obj{"status": "void"}, 204)
	priya.call("PUT", "/api/invoices/"+id+"/status", obj{"status": "paid"}, 409)
	priya.call("POST", end+"/reopen", nil, 204)
	sam.add("/api/time", entry(project, "2026-03-30", 60))
	id = str(at(priya.call("POST", end+"/close", closing("2026-03", 540, 180), 200), "invoice", "id"))
	w.expect("corrected subtotal", at(priya.get("/api/invoices/"+id), "subtotalPence"), 1300_00)
	priya.call("POST", "/api/invoices/"+id+"/issue", obj{"revision": 0}, 204)
	w.expect("next number", at(priya.get("/api/invoices/"+id), "number"), 2)

	w.travel("2026-05-03")
	w.expect("overdue", at(priya.get("/api/invoices/"+id), "overdue"), true)
	priya.call("PUT", "/api/invoices/"+id+"/status", obj{"status": "paid"}, 204)
	w.expect("overdue once paid", at(priya.get("/api/invoices/"+id), "overdue"), false)
}

func TestWaivingOverage(t *testing.T) {
	w := newWorld(t, "2026-02-02")
	priya := w.admin()
	agreement, project := harbour(priya, obj{"kind": "monthly"})
	priya.add("/api/time", entry(project, "2026-01-05", 780)) // 3 hours over
	path := "/api/agreements/" + agreement

	in := closing("2026-01", 780, 180)
	in["waiveMinutes"] = 60
	priya.call("POST", path+"/close", in, 422) // no reason
	in["reason"] = "Our mistake"
	in["waiveMinutes"] = 240
	priya.call("POST", path+"/close", in, 422) // more than there is
	in["waiveMinutes"] = 60
	id := str(at(priya.call("POST", path+"/close", in, 200), "invoice", "id"))
	inv := priya.get("/api/invoices/" + id)
	w.expect("subtotal", at(inv, "subtotalPence"), 1200_00)
	w.expect("waived on the statement", at(inv, "parts", 0, "statement", "waivedMinutes"), 60)
	if strings.Contains(str(inv), "Our mistake") {
		t.Error("the private reason is on the invoice")
	}
	window := at(priya.get(path), "windows", 1)
	w.expect("reason in the history", at(window, "waivedReason"), "Our mistake")
	w.expect("amount in the history", at(window, "amountPence"), 200_00)
}

func TestChangingAnAgreement(t *testing.T) {
	w := newWorld(t, "2026-02-10")
	priya := w.admin()
	agreement, project := harbour(priya, nil)
	path := "/api/agreements/" + agreement
	priya.add("/api/time", entry(project, "2026-01-05", 540))
	priya.call("POST", path+"/close", closing("2026-01", 540, -60), 200)

	terms := obj{"from": "2026-01-15", "monthlyFeePence": 1500_00, "allowanceMinutes": 900, "overageRatePence": 100_00}
	priya.call("POST", path+"/terms", terms, 409) // January is closed
	terms["from"] = "2026-02-01"
	priya.call("POST", path+"/terms", terms, 204)
	w.expect("February allowance", at(priya.get(path), "windows", 0, "months", 1, "allowedMinutes"), 900)
	priya.call("PUT", path+"/allowance", obj{"month": "2026-01", "minutes": 0}, 409)
	priya.call("PUT", path+"/allowance", obj{"month": "2026-02", "minutes": 300}, 204)
	w.expect("overridden allowance", at(priya.get(path), "windows", 0, "months", 1, "allowedMinutes"), 300)
	priya.call("PUT", path+"/allowance", obj{"month": "2026-02", "minutes": nil}, 204)

	// It cannot end before time already logged, or in a closed month.
	priya.add("/api/time", entry(project, "2026-02-09", 60))
	priya.call("PUT", path+"/end", obj{"end": "2026-02-08"}, 409)
	priya.call("PUT", path+"/end", obj{"end": "2026-01-31"}, 409)
	priya.call("PUT", path+"/end", obj{"end": "2026-02-09"}, 204)
	priya.call("POST", "/api/time", entry(project, "2026-02-10", 60), 422)

	// Ending early settles early, even partway through the month.
	item := at(priya.get("/api/month-end"), "items", 0)
	w.expect("settled", at(item, "window", "settled"), true)
	priya.call("POST", path+"/close", obj{
		"month": "2026-02", "usedMinutes": at(item, "line", "usedMinutes"), "balanceMinutes": at(item, "window", "balanceMinutes"),
	}, 200)
	priya.call("POST", "/api/time", entry(project, "2026-02-09", 60), 409)
	priya.call("PUT", path+"/end", obj{"end": nil}, 409)
	priya.call("DELETE", path, nil, 409)
}

func TestTermsThatChangedMeanwhile(t *testing.T) {
	w := newWorld(t, "2026-02-10")
	priya := w.admin()
	agreement, _ := harbour(priya, nil)
	path := "/api/agreements/" + agreement
	seen := at(priya.get(path), "terms")

	// Terms from a later date leave the ones before them alone.
	later := obj{"from": "2026-03-01", "monthlyFeePence": 1200_00, "allowanceMinutes": 600, "overageRatePence": 100_00, "seen": seen}
	priya.call("POST", path+"/terms", later, 204)
	earlier := obj{"from": "2026-02-01", "monthlyFeePence": 1000_00, "allowanceMinutes": 720, "overageRatePence": 100_00, "seen": seen}
	w.expect("refusal", at(priya.call("POST", path+"/terms", earlier, 409), "error"), "The terms have changed since you opened this. Check the figures, then save again.")
	now := at(priya.get(path), "terms").([]any)
	w.expect("terms after a refusal", len(now), 2)

	earlier["seen"] = now
	priya.call("POST", path+"/terms", earlier, 204)
	now = at(priya.get(path), "terms").([]any)
	w.expect("terms", len(now), 3)
	w.expect("February", []any{at(now, 1, "from"), at(now, 1, "monthlyFeePence"), at(now, 1, "allowanceMinutes")}, []any{"2026-02-01", 1000_00, 720})
	w.expect("March", []any{at(now, 2, "from"), at(now, 2, "monthlyFeePence"), at(now, 2, "allowanceMinutes")}, []any{"2026-03-01", 1200_00, 600})

	// Without saying what was seen, they are set as before.
	delete(earlier, "seen")
	priya.call("POST", path+"/terms", earlier, 204)
}

func TestMovingAProjectKeepsPastTime(t *testing.T) {
	w := newWorld(t, "2026-01-20")
	priya := w.admin()
	first, project := harbour(priya, nil)
	id := priya.add("/api/time", entry(project, "2026-01-05", 60))
	client := at(priya.get("/api/projects"), 0, "clientId")
	second := priya.add("/api/agreements", obj{
		"clientId": client, "name": "Extra", "kind": "payg", "start": "2026-01-01", "terms": obj{"overageRatePence": 90_00},
	})
	priya.call("PUT", "/api/projects/"+project, obj{"name": "Website", "agreementId": json.RawMessage(second), "active": true}, 204)
	priya.call("PUT", "/api/time/"+id, entry(project, "2026-01-06", 90), 204)
	w.expect("time on the first agreement", at(priya.get("/api/agreements/"+first), "usedMinutes"), 90)
	priya.add("/api/time", entry(project, "2026-01-07", 30))
	w.expect("time on the second agreement", at(priya.get("/api/agreements/"+second), "usedMinutes"), 30)
}

// Somebody who has left a project can correct what they logged on it, whether
// it is billable or not, and that stays as it was unless they change it.
func TestCorrectingTimeAfterLeavingAProject(t *testing.T) {
	w := newWorld(t, "2026-01-20")
	priya := w.admin()
	sam := w.join(priya, "sam@example.com", "member")
	agreement, project := harbour(priya, nil, sam)
	internal := priya.add("/api/projects", obj{"name": "Internal", "memberIds": []int64{sam.id}})
	with := func(e obj, changes obj) obj {
		for k, v := range changes {
			e[k] = v
		}
		return e
	}
	billed := sam.add("/api/time", entry(project, "2026-01-05", 120))
	free := sam.add("/api/time", with(entry(project, "2026-01-06", 60), obj{"billable": false}))
	other := sam.add("/api/time", with(entry(internal, "2026-01-07", 30), obj{"billable": false}))
	priya.call("PUT", "/api/projects/"+project, obj{"name": "Website", "agreementId": json.RawMessage(agreement), "active": true, "memberIds": []int64{}}, 204)
	w.expect("Sam's projects", len(sam.get("/api/projects").([]any)), 1)

	// stand is what the entries on the project say, oldest first, and the time billed.
	stand := func(what string, want ...any) {
		t.Helper()
		got := []any{}
		for _, day := range []string{"2026-01-05", "2026-01-06"} {
			e := at(sam.times(day, day), 0)
			got = append(got, at(e, "description"), at(e, "billable"))
		}
		w.expect(what, append(got, at(priya.get("/api/agreements/"+agreement), "usedMinutes")), want)
	}
	sam.call("PUT", "/api/time/"+billed, with(entry(project, "2026-01-05", 120), obj{"description": "Design"}), 204)
	sam.call("PUT", "/api/time/"+free, with(entry(project, "2026-01-06", 60), obj{"description": "Travel", "billable": false}), 204)
	stand("corrected", "Design", true, "Travel", false, 120)

	// By a key, which leaves out whatever stays the same.
	p := priya.key("Tracker", "time:change")
	p.call("PATCH", "/v1/time/"+billed, obj{"description": "Designs"}, 204)
	p.call("PATCH", "/v1/time/"+free, obj{"description": "Travelling"}, 204)
	stand("corrected by a key", "Designs", true, "Travelling", false, 120)

	// A mistake about what is billable can be put right.
	sam.call("PUT", "/api/time/"+billed, with(entry(project, "2026-01-05", 120), obj{"billable": false}), 204)
	stand("not billable", "Work", false, "Travelling", false, 0)
	sam.call("PUT", "/api/time/"+billed, entry(project, "2026-01-05", 120), 204)
	stand("billable again", "Work", true, "Travelling", false, 120)

	// That is all they can do there.
	sam.call("POST", "/api/time", entry(project, "2026-01-08", 60), 404)
	sam.call("PUT", "/api/time/"+other, entry(project, "2026-01-07", 30), 404)
	p.call("PATCH", "/v1/time/"+other, obj{"projectId": json.RawMessage(project)}, 404)

	// After the agreement ends, either kind can still be moved to a later day.
	priya.call("PUT", "/api/agreements/"+agreement+"/end", obj{"end": "2026-01-10"}, 204)
	sam.call("PUT", "/api/time/"+billed, entry(project, "2026-01-12", 120), 422) // it cannot be billed
	sam.call("PUT", "/api/time/"+billed, with(entry(project, "2026-01-12", 120), obj{"billable": false}), 204)
	sam.call("PUT", "/api/time/"+free, with(entry(project, "2026-01-13", 60), obj{"billable": false}), 204)
}

// What was not billable can be made so after its month is closed, and then
// counts in the next open one. What was billable is locked.
func TestCorrectingTimeInAClosedMonthAfterLeaving(t *testing.T) {
	w := newWorld(t, "2026-02-10")
	priya := w.admin()
	sam := w.join(priya, "sam@example.com", "member")
	agreement, project := harbour(priya, nil, sam)
	travel := func(billable bool) obj {
		e := entry(project, "2026-01-06", 30)
		e["description"], e["billable"] = "Travel", billable
		return e
	}
	billed := sam.add("/api/time", entry(project, "2026-01-05", 60))
	free := sam.add("/api/time", travel(false))
	priya.call("POST", "/api/agreements/"+agreement+"/close", closing("2026-01", 60, -540), 200)
	priya.call("PUT", "/api/projects/"+project, obj{"name": "Website", "agreementId": json.RawMessage(agreement), "active": true, "memberIds": []int64{}}, 204)

	sam.call("PUT", "/api/time/"+billed, entry(project, "2026-01-05", 90), 409)
	sam.call("DELETE", "/api/time/"+billed, nil, 409)
	stands := func(what string, want ...any) {
		t.Helper()
		e := at(sam.times("2026-01-06", "2026-01-06"), 0)
		w.expect(what, []any{at(e, "description"), at(e, "billable"), at(e, "countsIn")}, want)
	}
	sam.call("PUT", "/api/time/"+free, travel(false), 204)
	stands("still not billable", "Travel", false, "2026-01")
	sam.call("PUT", "/api/time/"+free, travel(true), 204)
	stands("billable now", "Travel", true, "2026-02")
}

// Time can follow its project to a newer agreement, once its own is over.
func TestMovingTimeToANewerAgreementAfterLeaving(t *testing.T) {
	w := newWorld(t, "2026-01-20")
	priya := w.admin()
	sam := w.join(priya, "sam@example.com", "member")
	first, project := harbour(priya, nil, sam)
	id := sam.add("/api/time", entry(project, "2026-01-05", 60))
	priya.call("PUT", "/api/agreements/"+first+"/end", obj{"end": "2026-01-10"}, 204)
	second := priya.add("/api/agreements", obj{
		"clientId": at(priya.get("/api/projects"), 0, "clientId"), "name": "Extra", "kind": "payg", "start": "2026-01-11", "terms": obj{"overageRatePence": 90_00},
	})
	priya.call("PUT", "/api/projects/"+project, obj{"name": "Website", "agreementId": json.RawMessage(second), "active": true, "memberIds": []int64{}}, 204)
	used := func(what string, want ...int) {
		t.Helper()
		w.expect(what, []any{at(priya.get("/api/agreements/"+first), "usedMinutes"), at(priya.get("/api/agreements/"+second), "usedMinutes")}, want)
	}

	sam.call("PUT", "/api/time/"+id, entry(project, "2026-01-09", 90), 204)
	used("before the end", 90, 0)
	sam.call("PUT", "/api/time/"+id, entry(project, "2026-01-12", 90), 204)
	used("after the end", 0, 90)
}

// An archived project takes no new time, by whichever way. What is on it
// already can still be corrected, or moved off it.
func TestTimeOnAnArchivedProject(t *testing.T) {
	w := newWorld(t, "2026-01-20")
	priya := w.admin()
	sam := w.join(priya, "sam@example.com", "member")
	agreement, project := harbour(priya, nil, sam)
	internal := priya.add("/api/projects", obj{"name": "Internal", "memberIds": []int64{sam.id}})
	p := priya.key("Tracker", "time:change")
	save := func(active bool, members ...int64) {
		t.Helper()
		priya.call("PUT", "/api/projects/"+project, obj{"name": "Website", "agreementId": json.RawMessage(agreement), "active": active, "memberIds": append([]int64{}, members...)}, 204)
	}
	free := func(project, day string) obj {
		e := entry(project, day, 30)
		e["billable"] = false
		return e
	}
	there := sam.add("/api/time", entry(project, "2026-01-05", 120))
	also := sam.add("/api/time", free(project, "2026-01-06"))
	other := sam.add("/api/time", free(internal, "2026-01-07"))
	onto := obj{"projectId": json.RawMessage(project)}
	save(false, sam.id)

	refused := p.call("POST", "/v1/time", obj{"personId": sam.id, "projectId": json.RawMessage(project), "date": "2026-01-08", "minutes": 60, "description": "Work"}, 409)
	w.expect("new time", at(refused, "error"), "Website is archived.")
	w.expect("moved by a key", at(p.call("PATCH", "/v1/time/"+other, onto, 409), "error"), "Website is archived.")
	for _, who := range []*person{sam, priya} {
		w.expect("moved by a person", at(who.call("PUT", "/api/time/"+other, entry(project, "2026-01-07", 30), 409), "error"), "Website is archived.")
	}
	w.expect("where it was", at(sam.times("2026-01-07", "2026-01-07"), 0, "projectId"), json.RawMessage(internal))

	p.call("PATCH", "/v1/time/"+there, obj{"projectId": json.RawMessage(project), "date": "2026-01-08", "minutes": 90, "description": "Design"}, 204)
	e := at(sam.times("2026-01-08", "2026-01-08"), 0)
	w.expect("corrected", []any{at(e, "minutes"), at(e, "description"), at(e, "billable")}, []any{90, "Design", true})
	p.call("PATCH", "/v1/time/"+there, obj{"billable": false}, 204)
	w.expect("not billable", at(priya.get("/api/agreements/"+agreement), "usedMinutes"), 0)
	p.call("PATCH", "/v1/time/"+there, obj{"billable": true}, 204)
	w.expect("billable again", at(priya.get("/api/agreements/"+agreement), "usedMinutes"), 90)

	// Somebody who has left it can do the same, and no more.
	save(false)
	sam.call("PUT", "/api/time/"+there, entry(project, "2026-01-05", 60), 204)
	sam.call("PUT", "/api/time/"+also, free(project, "2026-01-08"), 204)
	sam.call("PUT", "/api/time/"+other, free(project, "2026-01-07"), 404)
	sam.call("DELETE", "/api/time/"+there, nil, 204)

	// It can be moved off, but not back until the project is restored.
	save(false, sam.id)
	p.call("PATCH", "/v1/time/"+also, obj{"projectId": json.RawMessage(internal)}, 204)
	p.call("PATCH", "/v1/time/"+also, onto, 409)
	save(true, sam.id)
	p.call("PATCH", "/v1/time/"+also, onto, 204)
}

func TestFixedPriceProject(t *testing.T) {
	w := newWorld(t, "2026-01-20")
	priya := w.admin()
	agreement, project := harbour(priya, obj{"kind": "fixed", "fixedFeePence": 3500_00, "estimateMinutes": 2400})
	priya.add("/api/time", entry(project, "2026-01-05", 60))
	w.expect("estimate", at(priya.get("/api/balances"), 0, "allowedMinutes"), 2400)
	w.expect("month end", len(at(priya.get("/api/month-end"), "items").([]any)), 0)
	path := "/api/agreements/" + agreement + "/invoice"
	id := str(at(priya.call("POST", path, nil, 200), "invoice", "id"))
	priya.call("POST", path, nil, 409)
	w.expect("subtotal", at(priya.get("/api/invoices/"+id), "subtotalPence"), 3500_00)
}

func TestTimeThatCannotBeBilled(t *testing.T) {
	w := newWorld(t, "2026-01-20")
	priya := w.admin()
	_, project := harbour(priya, obj{"start": "2026-01-10"})
	priya.call("POST", "/api/time", entry(project, "2026-01-09", 60), 422) // before it starts
	internal := priya.add("/api/projects", obj{"name": "Internal"})
	priya.call("POST", "/api/time", entry(internal, "2026-01-12", 60), 422) // no agreement
	free := entry(internal, "2026-01-12", 60)
	free["billable"] = false
	priya.add("/api/time", free)
	for _, minutes := range []int{0, -5, 1441} {
		priya.call("POST", "/api/time", entry(project, "2026-01-12", minutes), 422)
	}
}

func TestServing(t *testing.T) {
	w := newWorld(t, "2026-01-20")
	fetch := func(method, path, site string) (int, string, http.Header) {
		req, _ := http.NewRequest(method, w.server.URL+path, nil)
		req.Header.Set("Sec-Fetch-Site", site)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(body), res.Header
	}
	for _, path := range []string{"/", "/clients/4", "/join/secret", "/index.html"} {
		if status, body, _ := fetch("GET", path, "none"); status != 200 || !strings.Contains(body, "Hoursettle") {
			t.Errorf("%s: %d %s", path, status, body)
		}
	}
	if _, body, h := fetch("GET", "/assets/app.js", "same-origin"); body != "run()" || !strings.Contains(h.Get("Cache-Control"), "immutable") {
		t.Errorf("asset: %s %v", body, h)
	}
	if status, _, _ := fetch("GET", "/api/missing", "same-origin"); status != 404 {
		t.Errorf("missing API route: %d", status)
	}
	if status, _, _ := fetch("POST", "/api/logout", "cross-site"); status != 403 {
		t.Errorf("a request from another site was allowed: %d", status)
	}
	if status, _, _ := fetch("GET", "/healthz", "none"); status != 200 {
		t.Errorf("health: %d", status)
	}
}

func TestTooManyLogins(t *testing.T) {
	w := newWorld(t, "2026-01-20")
	for range 20 {
		w.visitor().call("POST", "/api/login", obj{"email": "a@example.com", "password": "x"}, 422)
	}
	w.visitor().call("POST", "/api/login", obj{"email": "a@example.com", "password": "x"}, 429)
}

// Behind a proxy, one visitor guessing passwords must not lock everyone out,
// and must not get more guesses by making addresses up.
func TestBehindAProxy(t *testing.T) {
	w := newWorld(t, "2026-01-20")
	w.config.BehindProxy, w.config.HTTPS = true, true
	handler := New(w.config)
	login := func(forwarded ...string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/api/login", strings.NewReader(`{"email":"a@example.com","password":"x"}`))
		for _, f := range forwarded {
			req.Header.Add("X-Forwarded-For", f)
		}
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		return res
	}
	for i := range 20 {
		if res := login(fmt.Sprintf("198.51.100.%d, 203.0.113.7", i)); res.Code != 422 {
			t.Fatalf("try %d: %d", i, res.Code)
		}
	}
	for _, forwarded := range [][]string{{"203.0.113.7"}, {"8.8.8.8, 203.0.113.7"}, {"8.8.8.8", "203.0.113.7"}} {
		if res := login(forwarded...); res.Code != 429 {
			t.Errorf("%v: %d, want 429", forwarded, res.Code)
		}
	}
	res := login("203.0.113.8")
	if res.Code != 422 {
		t.Errorf("another visitor: %d, want 422", res.Code)
	}
	if res.Header().Get("Strict-Transport-Security") == "" {
		t.Error("HTTPS is not enforced")
	}
}
