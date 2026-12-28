package httpapi

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/morganzwest/hoursettle/internal/app"
	"github.com/morganzwest/hoursettle/internal/outbound"
)

// receiver is another company's server.
type receiver struct {
	*httptest.Server
	mu     sync.Mutex
	got    []http.Header
	bodies []string
	answer int
	wait   chan struct{} // if set, the answer waits for it
}

func newReceiver(t *testing.T) *receiver {
	r := &receiver{answer: 204}
	r.Server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		r.mu.Lock()
		r.got, r.bodies = append(r.got, req.Header), append(r.bodies, string(body))
		answer, wait := r.answer, r.wait
		r.mu.Unlock()
		if wait != nil {
			<-wait
		}
		if answer == 302 {
			w.Header().Set("Location", "https://example.com")
		}
		w.WriteHeader(answer)
		_, _ = io.WriteString(w, "a secret in the answer")
	}))
	t.Cleanup(r.Close)
	return r
}

func (r *receiver) take() ([]http.Header, []string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	got, bodies := r.got, r.bodies
	r.got, r.bodies = nil, nil
	return got, bodies
}

func (r *receiver) answers(status int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.answer = status
}

// hooked is a world that may send webhooks to servers on this computer.
func hooked(t *testing.T, today string) (*world, *receiver) {
	r := newReceiver(t)
	roots := x509.NewCertPool()
	roots.AddCert(r.Certificate())
	return newWorldWith(t, today, func(o *app.Options) { o.Webhooks = outbound.ForTests(roots) }), r
}

func (w *world) work() {
	w.t.Helper()
	if err := w.app.Work(w.t.Context()); err != nil {
		w.t.Fatal(err)
	}
}

var everything = []string{"client.added", "client.changed", "project.added", "project.changed", "month.closed", "month.reopened", "invoice.issued", "invoice.paid", "invoice.unpaid", "invoice.voided"}

func TestWebhooksSayWhatHappened(t *testing.T) {
	w, r := hooked(t, "2026-02-10")
	priya := w.admin()
	out := priya.call("POST", "/api/webhooks", obj{"url": r.URL + "/hook?token=x", "events": everything}, 200)
	secret := at(out, "secret").(string)
	client := priya.add("/api/clients", obj{"name": "Harbour Secret"})
	project := priya.add("/api/projects", obj{"name": "Site", "clientId": json.RawMessage(client), "fixedPrice": obj{"feePence": 1000_00, "start": "2026-01-01"}})
	agreement := str(at(priya.get("/api/agreements"), 0, "id"))
	invoice := str(at(priya.call("POST", "/api/agreements/"+agreement+"/invoice", nil, 200), "invoice", "id"))
	for _, step := range [][2]string{{"POST", "issue"}, {"PUT", "paid"}, {"PUT", "issued"}, {"PUT", "void"}} {
		if step[0] == "POST" {
			priya.call("POST", "/api/invoices/"+invoice+"/issue", obj{"revision": 0}, 204)
		} else {
			priya.call("PUT", "/api/invoices/"+invoice+"/status", obj{"status": step[1]}, 204)
		}
	}
	// Nothing is said of what did not happen.
	priya.call("POST", "/api/clients", obj{"name": "harbour secret"}, 409)
	priya.call("PUT", "/api/clients/"+client, obj{"name": "Harbour Secret", "active": true}, 204)
	priya.call("PUT", "/api/clients/"+client, obj{"name": "Harbour", "active": true}, 204)
	support, _ := harbour2(priya, client)
	priya.call("POST", "/api/agreements/"+support+"/close", closing("2026-01", 0, -600), 200)
	priya.call("POST", "/api/agreements/"+support+"/reopen", nil, 204)
	w.work()

	headers, bodies := r.take()
	types := []string{}
	data := map[string]any{}
	for i, body := range bodies {
		var m any
		_ = json.Unmarshal([]byte(body), &m)
		name := at(m, "type").(string)
		types, data[name] = append(types, name), at(m, "data")
		h := headers[i]
		w.expect("id", h.Get("Webhook-Id"), at(m, "id"))
		w.expect("time", h.Get("Webhook-Timestamp"), strconv.FormatInt(w.now.Unix(), 10))
		key, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(secret, "whsec_"))
		mac := hmac.New(sha256.New, key)
		mac.Write([]byte(h.Get("Webhook-Id") + "." + h.Get("Webhook-Timestamp") + "." + body))
		w.expect("signature", h.Get("Webhook-Signature"), "v1,"+base64.StdEncoding.EncodeToString(mac.Sum(nil)))
		for _, word := range []string{"Harbour", "Site", "pence", "1000", "http"} {
			if strings.Contains(body, word) {
				t.Errorf("%s says %q: %s", name, word, body)
			}
		}
	}
	w.expect("events", types, []string{"client.added", "project.added", "invoice.issued", "invoice.paid", "invoice.unpaid", "invoice.voided", "client.changed", "project.added", "month.closed", "month.reopened"})
	w.expect("the client", data["client.changed"], obj{"clientId": json.RawMessage(client)})
	w.expect("the invoice", data["invoice.paid"], obj{"invoiceId": json.RawMessage(invoice)})
	w.expect("the month", data["month.closed"], obj{"agreementId": json.RawMessage(support), "month": "2026-01"})
	_ = project
	if text := str(priya.get("/api/webhooks")); strings.Contains(text, secret) || strings.Contains(str(at(priya.get("/api/activity"), "events")), "token") {
		t.Error("a secret can be read back")
	}
	w.work()
	if _, again := r.take(); len(again) != 0 {
		t.Errorf("%d were sent twice", len(again))
	}
}

// harbour2 adds an agreement and a project to a client that is there.
func harbour2(p *person, client string) (agreement, project string) {
	p.w.t.Helper()
	agreement = p.add("/api/agreements", obj{
		"clientId": json.RawMessage(client), "name": "Support", "kind": "averaged", "start": "2026-01-01", "windowMonths": 3, "billOverage": true,
		"terms": obj{"monthlyFeePence": 1000_00, "allowanceMinutes": 600, "overageRatePence": 100_00},
	})
	return agreement, p.add("/api/projects", obj{"name": "Website", "clientId": json.RawMessage(client), "agreementId": json.RawMessage(agreement)})
}

func TestWebhooksThatFail(t *testing.T) {
	w, r := hooked(t, "2026-02-10")
	priya := w.admin()
	id := str(at(priya.call("POST", "/api/webhooks", obj{"url": r.URL, "events": everything}, 200), "id"))
	message := func() any { return at(priya.get("/api/webhooks/"+id+"/messages"), "messages", 0) }
	r.answers(500)
	priya.add("/api/clients", obj{"name": "Harbour"})
	tries := 0
	start := w.now
	when := []string{}
	for range 24 * 60 {
		w.work()
		if _, got := r.take(); len(got) > 0 {
			tries += len(got)
			when = append(when, w.now.Sub(start).String())
		}
		w.now = w.now.Add(time.Minute)
		if at(message(), "status") == "failed" {
			break
		}
		if next, _ := time.Parse(time.RFC3339, at(message(), "nextAt").(string)); next.After(w.now) {
			w.now = next // nothing happens before then
		}
	}
	w.expect("tried after", when, []string{"0s", "1m0s", "6m0s", "36m0s", "2h36m0s", "8h36m0s", "20h36m0s"})
	w.expect("message", []any{at(message(), "status"), at(message(), "answer"), at(message(), "problem")}, []any{"failed", 500, "It answered 500 Internal Server Error."})
	w.expect("the address", at(priya.get("/api/webhooks"), 0, "problem"), "It answered 500 Internal Server Error.")
	if strings.Contains(str(priya.get("/api/webhooks/"+id+"/messages")), "a secret") {
		t.Error("the answer can be read")
	}

	// A message that waits is tried now if somebody asks, or puts the address right.
	waits := func() {
		t.Helper()
		for w.now = w.now.Add(time.Hour); ; w.now = w.now.Add(6 * time.Minute) {
			w.work()
			if _, got := r.take(); len(got) == 0 {
				return
			}
		}
	}
	for name, hurry := range map[string]func(){
		"asked for": func() { priya.call("POST", "/api/webhooks/"+id+"/messages/"+str(at(message(), "id")), nil, 204) },
		"new address": func() {
			priya.call("PUT", "/api/webhooks/"+id, obj{"url": r.URL + "/" + rand.Text(), "events": everything, "enabled": true}, 204)
		},
	} {
		r.answers(500)
		priya.add("/api/clients", obj{"name": name})
		waits()
		r.answers(200)
		priya.login("priya@example.com", 200)
		hurry()
		w.work()
		_, got := r.take()
		w.expect(name, []any{len(got), at(message(), "status")}, []any{1, "accepted"})
	}
	priya.login("priya@example.com", 200)
	priya.call("PUT", "/api/webhooks/"+id, obj{"url": r.URL, "events": everything, "enabled": true}, 204)

	// Sent again by hand, it has the same number.
	first := at(message(), "messageId")
	priya.call("POST", "/api/webhooks/"+id+"/messages/"+str(at(message(), "id")), nil, 204)
	w.work()
	headers, _ := r.take()
	w.expect("sent again", headers[0].Get("Webhook-Id"), first)
	w.expect("the address", at(priya.get("/api/webhooks"), 0, "problem"), "")
	r.answers(302)
	priya.call("POST", "/api/webhooks/"+id+"/test", nil, 204)
	w.work()
	w.expect("redirected", at(message(), "problem"), "It sent the message somewhere else, which Hoursettle does not follow. Use the final address.")

	// Turned off, nothing waits. A long stop does not end in a flood.
	priya.call("POST", "/api/login", obj{"email": "priya@example.com", "password": password}, 200)
	priya.call("PUT", "/api/webhooks/"+id, obj{"url": r.URL, "events": everything, "enabled": false}, 204)
	w.expect("dropped", at(message(), "status"), "cancelled")
	priya.call("POST", "/api/webhooks/"+id+"/test", nil, 409)
	priya.call("PUT", "/api/webhooks/"+id, obj{"url": r.URL, "events": everything, "enabled": true}, 204)
	r.take()
	priya.add("/api/clients", obj{"name": "Northfold"})
	w.now = w.now.Add(25 * time.Hour)
	w.work()
	_, late := r.take()
	w.expect("sent late", len(late), 0)
	w.expect("expired", at(message(), "status"), "failed")
	w.now = w.now.Add(31 * 24 * time.Hour)
	w.work()
	priya.call("POST", "/api/login", obj{"email": "priya@example.com", "password": password}, 200)
	w.expect("kept", len(at(priya.get("/api/webhooks/"+id+"/messages"), "messages").([]any)), 0)
	priya.call("DELETE", "/api/webhooks/"+id, nil, 204)
}

// One that never answers does not hold up another, or the work after it.
func TestASlowWebhookHoldsNothingUp(t *testing.T) {
	w, slow := hooked(t, "2026-02-10")
	quick := newReceiver(t)
	slow.wait = make(chan struct{})
	priya := w.admin()
	priya.call("POST", "/api/webhooks", obj{"url": slow.URL, "events": everything}, 200)
	priya.call("POST", "/api/webhooks", obj{"url": quick.URL, "events": everything}, 200)
	priya.add("/api/clients", obj{"name": "Harbour"})
	done := make(chan struct{})
	go func() { defer close(done); _ = w.app.Work(t.Context()) }()
	for range 100 {
		if _, got := quick.take(); len(got) == 1 {
			close(slow.wait)
			<-done
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	close(slow.wait)
	<-done
	t.Error("the quick one was held up")
}

func TestWebhookAddresses(t *testing.T) {
	w := newWorld(t, "2026-02-10")
	priya := w.admin()
	for _, u := range []string{
		"", "http://example.com", "https://", "https://user:pass@example.com", "https://example.com/#x", "ftp://example.com", "javascript:alert(1)",
		"https://127.0.0.1", "https://[::1]/", "https://10.0.0.1", "https://169.254.169.254/latest", "https://[::ffff:10.0.0.1]", "https://" + strings.Repeat("a", 500) + ".example",
	} {
		priya.call("POST", "/api/webhooks", obj{"url": u, "events": everything}, 422)
	}
	priya.call("POST", "/api/webhooks", obj{"url": "https://example.com", "events": []string{}}, 422)
	priya.call("POST", "/api/webhooks", obj{"url": "https://example.com", "events": []string{"test"}}, 422)
	// A name that leads to this computer is only found out when connecting.
	id := str(at(priya.call("POST", "/api/webhooks", obj{"url": "https://localhost:1/", "events": everything}, 200), "id"))
	priya.call("POST", "/api/webhooks/"+id+"/test", nil, 204)
	w.work()
	w.expect("refused", at(priya.get("/api/webhooks/"+id+"/messages"), "messages", 0, "problem"), "That address is not on the public internet. Hoursettle only sends to addresses that are.")
	for range 9 {
		priya.call("POST", "/api/webhooks", obj{"url": "https://example.com", "events": everything}, 200)
	}
	priya.call("POST", "/api/webhooks", obj{"url": "https://example.com", "events": everything}, 409)
}

func TestConnectionsTurnedOff(t *testing.T) {
	w := newWorldWith(t, "2026-02-10", func(o *app.Options) { o.ConnectionsOff = true })
	priya := w.admin()
	id := str(at(priya.call("POST", "/api/webhooks", obj{"url": "https://example.com", "events": everything}, 200), "id"))
	priya.add("/api/clients", obj{"name": "Harbour"})
	priya.call("POST", "/api/webhooks/"+id+"/test", nil, 409)
	w.work()
	w.expect("messages", len(at(priya.get("/api/webhooks/"+id+"/messages"), "messages").([]any)), 0)
	w.expect("off", at(priya.get("/api/accounting"), "off"), true)
	priya.call("POST", "/api/accounting/connect", nil, 409)
}
