// Package stripe opens payment pages in Stripe and reads its messages. It uses
// only Checkout Sessions, so a key restricted to those is enough.
package stripe

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	base = "https://api.stripe.com/v1/checkout/sessions"
	// version fixes how requests and replies look, whatever the account's own
	// default is.
	version = "2026-12-16.endive"
	// tolerance is how old a message can be.
	tolerance = 5 * time.Minute
)

// Client talks to Stripe with one key.
type Client struct {
	HTTP *http.Client
	Key  string
}

// Session is a payment page.
type Session struct {
	ID            string            `json:"id"`
	Object        string            `json:"object"`
	Mode          string            `json:"mode"`
	Status        string            `json:"status"`         // open, complete or expired
	PaymentStatus string            `json:"payment_status"` // paid, unpaid or no_payment_required
	Amount        *int64            `json:"amount_total"`
	Currency      string            `json:"currency"`
	Live          bool              `json:"livemode"`
	URL           string            `json:"url"` // only while it is open
	PaymentIntent string            `json:"payment_intent"`
	Metadata      map[string]string `json:"metadata"`
	Customer      struct {
		Email string `json:"email"`
	} `json:"customer_details"`
}

// Paid reports whether the money has arrived.
func (s Session) Paid() bool {
	return s.Mode == "payment" && s.Status == "complete" && s.PaymentStatus == "paid"
}

// Page is a payment page to open.
type Page struct {
	ID          string // of ours, which must be new. Opening it again returns the same one
	Name        string // what is being paid for
	Description string // for the company, in Stripe
	Pence       int64
	Success     string // where to go afterwards
	Cancel      string
	Expires     time.Time
	Metadata    map[string]string
}

// Open makes a payment page.
func (c Client) Open(ctx context.Context, p Page) (Session, error) {
	form := url.Values{
		"mode":                                   {"payment"},
		"submit_type":                            {"pay"},
		"locale":                                 {"en-GB"},
		"client_reference_id":                    {p.ID},
		"success_url":                            {p.Success},
		"cancel_url":                             {p.Cancel},
		"expires_at":                             {strconv.FormatInt(p.Expires.Unix(), 10)},
		"line_items[0][quantity]":                {"1"},
		"line_items[0][price_data][currency]":    {"gbp"},
		"line_items[0][price_data][unit_amount]": {strconv.FormatInt(p.Pence, 10)},
		"line_items[0][price_data][product_data][name]": {p.Name},
		"payment_intent_data[description]":              {p.Description},
		// Otherwise Stripe may offer other currencies.
		"adaptive_pricing[enabled]": {"false"},
	}
	for k, v := range p.Metadata {
		form.Set("metadata["+k+"]", v)
	}
	return c.do(ctx, http.MethodPost, "", form, p.ID)
}

// Get looks a payment page up.
func (c Client) Get(ctx context.Context, id string) (Session, error) {
	return c.do(ctx, http.MethodGet, "/"+url.PathEscape(id), nil, "")
}

// Expire closes a payment page. It fails with Refused if somebody has already
// paid on it, or it has closed by itself.
func (c Client) Expire(ctx context.Context, id string) (Session, error) {
	return c.do(ctx, http.MethodPost, "/"+url.PathEscape(id)+"/expire", url.Values{}, "")
}

// Reason groups what can go wrong.
type Reason int

const (
	// Unavailable means Stripe could not be reached or had a fault. Try later.
	Unavailable Reason = iota
	// BadKey means it does not know the key.
	BadKey
	// NotAllowed means the key may not do this.
	NotAllowed
	// Missing means the account has no such page.
	Missing
	// Refused means the request makes no sense to it as things stand.
	Refused
)

// Problem is something Stripe, or the way to it, objected to.
type Problem struct {
	Reason  Reason
	Message string // Stripe's own words, if there were any
}

func (p *Problem) Error() string { return "stripe: " + p.Message }

func (c Client) do(ctx context.Context, method, path string, form url.Values, once string) (Session, error) {
	var out Session
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, body)
	if err != nil {
		return out, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Key)
	req.Header.Set("Stripe-Version", version)
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if once != "" {
		req.Header.Set("Idempotency-Key", once)
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return out, &Problem{Unavailable, err.Error()}
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return out, &Problem{Unavailable, err.Error()}
	}
	if res.StatusCode == http.StatusOK {
		if err := json.Unmarshal(raw, &out); err != nil || out.ID == "" {
			return out, &Problem{Unavailable, "a reply that could not be read"}
		}
		return out, nil
	}
	var reply struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal(raw, &reply) // a proxy in between may answer anything
	p := &Problem{Refused, reply.Error.Message}
	switch {
	case res.StatusCode == http.StatusUnauthorized:
		p.Reason = BadKey
	case res.StatusCode == http.StatusForbidden:
		p.Reason = NotAllowed
	case res.StatusCode == http.StatusNotFound:
		p.Reason = Missing
	case res.StatusCode >= 500, res.StatusCode == http.StatusTooManyRequests, res.StatusCode == http.StatusConflict, res.StatusCode < 400:
		p.Reason = Unavailable
	}
	if p.Message == "" {
		p.Message = "it answered " + res.Status
	}
	return out, p
}

// Event is a message from Stripe about a payment page.
type Event struct {
	Type    string
	Session Session // empty if it is about something else
}

// ErrSignature means a message was not signed with the secret, or is too old.
var ErrSignature = errors.New("the signature is not Stripe's")

// Read checks who sent a message, then reads it. The body has to be exactly
// what arrived.
func Read(body []byte, signature, secret string, now time.Time) (Event, error) {
	var out Event
	var at string
	var signatures []string
	for part := range strings.SplitSeq(signature, ",") {
		// Others, such as v0, are not to be trusted.
		switch name, value, _ := strings.Cut(strings.TrimSpace(part), "="); name {
		case "t":
			at = value
		case "v1":
			signatures = append(signatures, value)
		}
	}
	seconds, err := strconv.ParseInt(at, 10, 64)
	if err != nil || secret == "" {
		return out, ErrSignature
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(at + "."))
	mac.Write(body)
	want, good := mac.Sum(nil), false
	for _, s := range signatures {
		got, err := hex.DecodeString(s)
		good = good || err == nil && hmac.Equal(got, want)
	}
	if age := now.Sub(time.Unix(seconds, 0)); !good || age > tolerance || age < -tolerance {
		return out, ErrSignature
	}
	var event struct {
		Type string `json:"type"`
		Data struct {
			Object json.RawMessage `json:"object"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &event); err != nil {
		return out, fmt.Errorf("read a message from Stripe: %w", err)
	}
	out.Type = event.Type
	if !strings.HasPrefix(event.Type, "checkout.session.") {
		return out, nil
	}
	if err := json.Unmarshal(event.Data.Object, &out.Session); err != nil {
		return out, fmt.Errorf("read a message from Stripe: %w", err)
	}
	return out, nil
}
