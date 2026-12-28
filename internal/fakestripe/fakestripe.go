// Package fakestripe pretends to be Stripe, for tests and the sample data. It
// stands in for the connection, so whatever uses it cannot reach the real one.
package fakestripe

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html/template"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The secrets it knows. The live key is no more real than the others.
const (
	LiveKey = "rk_live_pretend0000"
	TestKey = "rk_test_pretend0000"
	// OtherKey belongs to a different account.
	OtherKey = "rk_live_another0000"
	// WeakKey is not allowed to use Checkout.
	WeakKey = "rk_live_weak00000000"
	Secret  = "whsec_pretend"
)

const prefix = "/pretend-stripe/pay/"

type session struct {
	account string
	live    bool
	success string
	cancel  string
	name    string
	fields  map[string]any
}

// Server is a pretend Stripe. It is an http.RoundTripper.
type Server struct {
	Now func() time.Time
	// Site is where its payment pages are shown, by ServeHTTP.
	Site string
	// Send delivers a message, for ServeHTTP. Tests deliver their own.
	Send func(body []byte, signature string)

	mu              sync.Mutex
	sessions        map[string]*session
	order           []string
	replies         map[string]reply // by idempotency key
	down            bool
	refuse, revoked bool
	calls           []string
}

type reply struct {
	form   string
	status int
	body   any
}

// New returns one with nothing in it.
func New(now func() time.Time) *Server {
	return &Server{Now: now, Site: "https://pay.example", sessions: map[string]*session{}, replies: map[string]reply{}}
}

// Refuse has it open no more pages, though it still answers about old ones.
func (s *Server) Refuse(refuse bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.refuse = refuse
}

// Revoke has it accept no key, or all of them again.
func (s *Server) Revoke(revoke bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.revoked = revoke
}

// SetDown has it fail to answer, or answer again.
func (s *Server) SetDown(down bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.down = down
}

// Calls returns what it has been asked since the last time, like "POST" or
// "POST expire".
func (s *Server) Calls() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := s.calls
	s.calls = nil
	return out
}

func problem(kind, message string) any {
	return map[string]any{"error": map[string]any{"type": kind, "message": message}}
}

// RoundTrip answers a request as Stripe would.
func (s *Server) RoundTrip(r *http.Request) (*http.Response, error) {
	var body []byte
	if r.Body != nil {
		var err error
		if body, err = io.ReadAll(r.Body); err != nil {
			return nil, err
		}
		r.Body.Close()
	}
	if err := r.Context().Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.down {
		return nil, fmt.Errorf("dial tcp: no route to host")
	}
	status, answer := s.answer(r, string(body))
	raw, err := json.Marshal(answer)
	if err != nil {
		return nil, err
	}
	return &http.Response{
		StatusCode: status, Status: strconv.Itoa(status) + " " + http.StatusText(status), Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
		Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(raw)), Request: r,
	}, nil
}

func (s *Server) answer(r *http.Request, body string) (int, any) {
	const invalid = "invalid_request_error"
	key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	path, ours := strings.CutPrefix(r.URL.String(), "https://api.stripe.com/v1/checkout/sessions")
	switch {
	case !ours:
		return 404, problem(invalid, "Unrecognized request URL.")
	case s.revoked || key != LiveKey && key != TestKey && key != OtherKey && key != WeakKey:
		return 401, problem(invalid, "Invalid API Key provided.")
	case key == WeakKey:
		return 403, problem(invalid, "The provided key does not have the required permissions for this endpoint.")
	case r.Header.Get("Stripe-Version") == "":
		return 400, problem(invalid, "The pretend Stripe wants a version.")
	}
	id, action, _ := strings.Cut(strings.TrimPrefix(path, "/"), "/")
	s.calls = append(s.calls, strings.TrimSpace(r.Method+" "+action))
	if id == "" && r.Method == http.MethodPost {
		once := key + " " + r.Header.Get("Idempotency-Key")
		if old, ok := s.replies[once]; ok {
			if old.form != body {
				return 400, problem("idempotency_error", "Keys for idempotent requests can only be used with the same parameters they were first used with.")
			}
			return old.status, old.body
		}
		if s.refuse {
			return 400, problem(invalid, "Your account cannot currently make live charges.")
		}
		status, answer := s.create(key, body)
		s.replies[once] = reply{body, status, answer}
		return status, answer
	}
	x := s.sessions[id]
	if x == nil || x.account != account(key) || x.live != live(key) {
		return 404, problem(invalid, "No such checkout.session: '"+id+"'")
	}
	s.expireOld(x)
	switch {
	case r.Method == http.MethodGet && action == "":
	case r.Method == http.MethodPost && action == "expire":
		if x.fields["status"] != "open" {
			return 400, problem(invalid, "Only Checkout Sessions with a status in [\"open\"] can be expired.")
		}
		x.fields["status"], x.fields["url"] = "expired", nil
		if s.Send != nil {
			go func() { s.Send(s.Event(id, "expired")) }()
		}
	default:
		return 404, problem(invalid, "Unrecognized request URL.")
	}
	return 200, maps.Clone(x.fields)
}

func live(key string) bool { return strings.Contains(key, "_live_") }

func account(key string) string {
	if key == OtherKey {
		return "other"
	}
	return "ours"
}

func (s *Server) create(key, body string) (int, any) {
	const invalid = "invalid_request_error"
	form, err := url.ParseQuery(body)
	if err != nil {
		return 400, problem(invalid, "Invalid form.")
	}
	metadata := map[string]any{}
	known := []string{
		"mode", "submit_type", "locale", "client_reference_id", "success_url", "cancel_url", "expires_at", "line_items[0][quantity]",
		"line_items[0][price_data][currency]", "line_items[0][price_data][unit_amount]", "line_items[0][price_data][product_data][name]",
		"payment_intent_data[description]", "adaptive_pricing[enabled]",
	}
	for name, v := range form {
		if rest, ok := strings.CutPrefix(name, "metadata["); ok {
			metadata[strings.TrimSuffix(rest, "]")] = v[0]
		} else if !slices.Contains(known, name) {
			return 400, problem(invalid, "Received unknown parameter: "+name)
		}
	}
	amount, err := strconv.ParseInt(form.Get("line_items[0][price_data][unit_amount]"), 10, 64)
	expires, _ := strconv.ParseInt(form.Get("expires_at"), 10, 64)
	ahead := time.Unix(expires, 0).Sub(s.Now())
	switch {
	case form.Get("mode") != "payment", form.Get("line_items[0][quantity]") != "1", form.Get("line_items[0][price_data][currency]") != "gbp",
		form.Get("line_items[0][price_data][product_data][name]") == "", form.Get("success_url") == "":
		return 400, problem(invalid, "Missing required param.")
	case err != nil || amount < 30 || amount > 99_999_999:
		return 400, problem(invalid, "The Checkout Session's total amount must be from £0.30 to £999,999.99.")
	case ahead < 30*time.Minute-time.Minute || ahead > 24*time.Hour:
		return 400, problem(invalid, "The `expires_at` timestamp must be between 30 minutes and 24 hours from Checkout Session creation.")
	}
	id := fmt.Sprintf("cs_%d", len(s.order)+1)
	x := &session{
		account: account(key), live: live(key), success: form.Get("success_url"), cancel: form.Get("cancel_url"),
		name: form.Get("line_items[0][price_data][product_data][name]"),
		fields: map[string]any{
			"id": id, "object": "checkout.session", "mode": "payment", "status": "open", "payment_status": "unpaid", "amount_total": amount,
			"currency": "gbp", "livemode": live(key), "url": s.Site + prefix + id, "payment_intent": nil, "metadata": metadata,
			"client_reference_id": form.Get("client_reference_id"), "customer_details": nil, "expires_at": expires,
		},
	}
	s.sessions[id] = x
	s.order = append(s.order, id)
	return 200, maps.Clone(x.fields)
}

func (s *Server) expireOld(x *session) {
	if x.fields["status"] == "open" && s.Now().Unix() >= x.fields["expires_at"].(int64) {
		x.fields["status"], x.fields["url"] = "expired", nil
	}
}

// Last returns the name of the newest payment page, or "" if there is none.
func (s *Server) Last() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.order) == 0 {
		return ""
	}
	return s.order[len(s.order)-1]
}

// Set changes a payment page, as something that happened there would.
func (s *Server) Set(id string, changes map[string]any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	maps.Copy(s.sessions[id].fields, changes)
}

// Pay pays on a page. A slow payment has only set off.
func (s *Server) Pay(id, email string, slow bool) {
	status := "paid"
	if slow {
		status = "unpaid"
	}
	s.Set(id, map[string]any{
		"status": "complete", "payment_status": status, "url": nil, "payment_intent": "pi_" + id, "customer_details": map[string]any{"email": email},
	})
}

// Event writes a signed message about a page as it is now.
func (s *Server) Event(id, kind string) (body []byte, signature string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	x := s.sessions[id]
	body, _ = json.Marshal(map[string]any{
		"id": "evt_" + id + "_" + kind, "object": "event", "type": "checkout.session." + kind, "created": s.Now().Unix(),
		"livemode": x.live, "data": map[string]any{"object": x.fields},
	})
	return body, Sign(body, Secret, s.Now())
}

// Sign writes the header that goes with a message.
func Sign(body []byte, secret string, at time.Time) string {
	stamp := strconv.FormatInt(at.Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(stamp + "."))
	mac.Write(body)
	return "t=" + stamp + ",v1=" + hex.EncodeToString(mac.Sum(nil))
}

var page = template.Must(template.New("page").Parse(`<!doctype html>
<html lang="en-GB"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>Pretend payment</title>
<style>body{margin:0;background:#f5f5f5;font:15px/1.5 system-ui,sans-serif;color:#171717}main{max-width:380px;margin:10vh auto;padding:28px;background:#fff;border:1px solid #e5e5e5;border-radius:10px}
h1{font-size:20px;margin:0 0 4px}p{margin:0 0 18px;color:#666}b{display:block;font-size:28px;margin-bottom:18px}button,a{display:block;box-sizing:border-box;width:100%;margin-top:8px;padding:10px;border:1px solid #ddd;border-radius:7px;background:#fff;color:#171717;font:inherit;text-align:center;text-decoration:none;cursor:pointer}
button[value=now]{background:#171717;color:#fff;border-color:#171717}</style></head>
<body><main><h1>Pretend payment</h1><p>This sample stands in for Stripe. No money moves.</p>
{{if .Open}}{{.Name}}<b>{{.Amount}}</b><form method="post"><button name="how" value="now">Pay by card</button><button name="how" value="slow">Pay by Direct Debit, which takes days</button></form><a href="{{.Cancel}}">Go back without paying</a>
{{else}}<b>This page has closed.</b>{{end}}</main></body></html>`))

// ServeHTTP shows the payment pages of the sample data.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, prefix)
	s.mu.Lock()
	x := s.sessions[id]
	if x == nil {
		s.mu.Unlock()
		http.NotFound(w, r)
		return
	}
	s.expireOld(x)
	open := x.fields["status"] == "open"
	view := map[string]any{"Open": open, "Name": x.name, "Cancel": x.cancel, "Amount": fmt.Sprintf("£%.2f", float64(x.fields["amount_total"].(int64))/100)}
	s.mu.Unlock()
	if r.Method != http.MethodPost || !open {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = page.Execute(w, view)
		return
	}
	s.Pay(id, "accounts@client.example", r.FormValue("how") == "slow")
	if s.Send != nil {
		s.Send(s.Event(id, "completed"))
	}
	http.Redirect(w, r, x.success, http.StatusSeeOther)
}
