// Package books talks to Xero and QuickBooks Online: signing in, creating and
// voiding invoices, and reading what has been paid. It keeps nothing, and
// knows nothing about the rest of Hoursettle.
package books

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/morganzwest/hoursettle/internal/billing"
)

// The services.
const (
	Xero       = "xero"
	QuickBooks = "quickbooks"
)

// Name is what people call a service.
func Name(provider string) string {
	return map[string]string{Xero: "Xero", QuickBooks: "QuickBooks"}[provider]
}

// Patience is how long one request may take.
const Patience = 30 * time.Second

// Credentials are a company's own app at the service.
type Credentials struct {
	ID, Secret string
	Redirect   string // where people come back to after signing in
	// Sandbox is for QuickBooks development keys, which only work with test
	// companies.
	Sandbox bool
}

// Tokens let Hoursettle in. Renewing them replaces both.
type Tokens struct {
	Access  string
	Until   time.Time
	Refresh string
}

// Org is a set of accounts.
type Org struct {
	ID, Name string
	// Connection is Xero's name for the link between its organisation and the
	// app, needed to end it.
	Connection string
}

// Session is one set of accounts and a way in.
type Session struct {
	Access, Org string
	Sandbox     bool
}

// Choice is an account, or a product or service, that sales can go to.
type Choice struct {
	Code string `json:"code"`
	Name string `json:"name"`
}

// Tax is a tax rate there, in basis points.
type Tax struct {
	Choice
	Rate int64 `json:"rateBasisPoints"`
}

// NoTax is the code for a company that is not set up to charge any.
const NoTax = "-"

// Contact is a customer there.
type Contact struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
}

// Line is one charge, and its share of the tax.
type Line struct {
	Description string
	Amount, Tax billing.Pence
}

// Invoice is an invoice to create.
type Invoice struct {
	Number, Reference string
	Contact           string // its ID there
	Issued, Due       billing.Date
	Account, TaxCode  string
	Lines             []Line
}

// How an invoice stands there.
const (
	Unpaid = "unpaid"
	Paid   = "paid"
	Voided = "void"
	Draft  = "draft"
)

// Remote is an invoice as it is there.
type Remote struct {
	ID, Number  string
	Contact     Contact
	Status      string
	Currency    string
	Issued, Due billing.Date
	Total, Paid billing.Pence // Paid includes credit
	PaidOn      *billing.Date
	version     string // QuickBooks wants this back to change it
	payments    []string
}

// Service is Xero or QuickBooks.
type Service interface {
	// SignIn is where to send somebody to let Hoursettle in.
	SignIn(c Credentials, state string) string
	// Exchange turns what they came back with into tokens.
	Exchange(ctx context.Context, c Credentials, code string) (Tokens, error)
	Renew(ctx context.Context, c Credentials, refresh string) (Tokens, error)
	// Org finds the accounts somebody chose, and checks that they will do.
	// QuickBooks says which in the address they come back to.
	Org(ctx context.Context, c Credentials, t Tokens, chosen string) (Org, error)
	// Forget ends the connection there.
	Forget(ctx context.Context, c Credentials, t Tokens, connection string) error

	Accounts(ctx context.Context, s Session) ([]Choice, error)
	Taxes(ctx context.Context, s Session) ([]Tax, error)
	// Contacts finds active contacts whose name has the words in it.
	Contacts(ctx context.Context, s Session, search string) ([]Contact, error)
	AddContact(ctx context.Context, s Session, name, email, key string) (Contact, error)

	// Numbered finds invoices by number.
	Numbered(ctx context.Context, s Session, numbers ...string) ([]Remote, error)
	// Invoices reads invoices by ID. Any that are gone are left out.
	Invoices(ctx context.Context, s Session, ids ...string) ([]Remote, error)
	Create(ctx context.Context, s Session, in Invoice, key string) (Remote, error)
	Void(ctx context.Context, s Session, r Remote) error
}

// New returns a service. An address, for tests, is used in place of the real
// one.
func New(provider, address string, client *http.Client) Service {
	c := *client
	c.Timeout = Patience
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if provider == QuickBooks {
		return newQuickBooks(address, caller{"QuickBooks", &c})
	}
	return newXero(address, caller{"Xero", &c})
}

// Reason groups what can go wrong.
type Reason int

const (
	// Unavailable means that nothing was done, and it may work later.
	Unavailable Reason = iota
	// Unclear means that it may have been done.
	Unclear
	// SignedOut means the tokens no longer work.
	SignedOut
	// Refused means it will not be done until something is changed.
	Refused
	// Taken means that there is already something with that number or name.
	Taken
)

// Problem is something to tell a person.
type Problem struct {
	Reason  Reason
	Message string
	Wait    time.Duration // how long the service asked for, if it did
	Cause   error
}

func (p *Problem) Error() string { return p.Message }
func (p *Problem) Unwrap() error { return p.Cause }

// IsReason reports whether an error is a problem of one kind.
func IsReason(err error, r Reason) bool {
	p, ok := errors.AsType[*Problem](err)
	return ok && p.Reason == r
}

func refused(format string, args ...any) error {
	return &Problem{Reason: Refused, Message: fmt.Sprintf(format, args...)}
}

// caller sends requests to one service.
type caller struct {
	name   string
	client *http.Client
}

type call struct {
	method, address string
	basic           *Credentials
	bearer          string
	form            url.Values
	body            any
	headers         map[string]string
	// explain reads the service's own words out of a refusal, and says whether
	// it was because the number or name is taken.
	explain func(body []byte) (message string, taken bool)
}

const mostRead = 20 << 20

// do sends a request and decodes the answer into out, unless it is nil.
func (c caller) do(ctx context.Context, r call, out any) error {
	var body io.Reader
	kind := ""
	if r.form != nil {
		body, kind = strings.NewReader(r.form.Encode()), "application/x-www-form-urlencoded"
	} else if r.body != nil {
		encoded, err := json.Marshal(r.body)
		if err != nil {
			return err
		}
		body, kind = bytes.NewReader(encoded), "application/json"
	}
	req, err := http.NewRequestWithContext(ctx, r.method, r.address, body)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if kind != "" {
		req.Header.Set("Content-Type", kind)
	}
	if r.basic != nil {
		req.SetBasicAuth(url.QueryEscape(r.basic.ID), url.QueryEscape(r.basic.Secret))
	} else {
		req.Header.Set("Authorization", "Bearer "+r.bearer)
	}
	for k, v := range r.headers {
		req.Header.Set(k, v)
	}

	// Until an answer is read in full, a change may or may not have been made.
	lost := Unclear
	if r.method == http.MethodGet {
		lost = Unavailable
	} else {
		// Go would quietly send one with an Idempotency-Key again. Whether to
		// is decided by whoever asked, who looks first.
		req.GetBody = nil
	}
	res, err := c.client.Do(req)
	if err != nil {
		if op, ok := errors.AsType[*net.OpError](err); ok && op.Op == "dial" {
			lost = Unavailable // it never got there
		}
		return &Problem{Reason: lost, Message: c.name + " did not answer.", Cause: withoutAddress(err)}
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, mostRead))
	if err != nil {
		return &Problem{Reason: lost, Message: c.name + " did not finish its answer.", Cause: err}
	}
	cause := fmt.Errorf("%s answered %d", c.name, res.StatusCode)
	switch {
	case res.StatusCode >= 200 && res.StatusCode < 300:
		if out == nil {
			return nil
		}
		if err := json.Unmarshal(raw, out); err != nil {
			return &Problem{Reason: lost, Message: c.name + " sent an answer that could not be read.", Cause: err}
		}
		return nil
	case res.StatusCode == http.StatusUnauthorized, res.StatusCode == http.StatusForbidden:
		return &Problem{Reason: SignedOut, Message: c.name + " no longer lets Hoursettle in.", Cause: cause}
	case res.StatusCode == http.StatusTooManyRequests:
		wait, _ := strconv.Atoi(res.Header.Get("Retry-After"))
		return &Problem{Reason: Unavailable, Message: c.name + " is busy.", Wait: time.Duration(min(max(wait, 0), 24*60*60)) * time.Second, Cause: cause}
	case res.StatusCode >= 500 || res.StatusCode == http.StatusRequestTimeout:
		return &Problem{Reason: lost, Message: c.name + " is not working at the moment.", Cause: cause}
	}
	p := &Problem{Reason: Refused, Message: c.name + " refused it.", Cause: cause}
	if r.explain != nil {
		message, taken := r.explain(raw)
		if message = tidy(message); message != "" {
			p.Message = c.name + " refused it: " + message
		}
		if taken {
			p.Reason = Taken
		}
	}
	return p
}

// withoutAddress drops the address from an error, as it can hold a name.
func withoutAddress(err error) error {
	if u, ok := errors.AsType[*url.Error](err); ok {
		return u.Err
	}
	return err
}

// tidy makes a service's own words fit in a sentence.
func tidy(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 300 {
		s = string(r[:300]) + "…"
	}
	if s != "" && !strings.ContainsAny(s[len(s)-1:], ".!?…") && !strings.HasSuffix(s, "…") {
		s += "."
	}
	return s
}

// token asks for tokens, which both services do in the same way.
func (c caller) token(ctx context.Context, address string, app Credentials, form url.Values) (Tokens, error) {
	var out struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
		Lasts   int    `json:"expires_in"`
	}
	started := time.Now()
	problem := ""
	err := c.do(ctx, call{method: http.MethodPost, address: address, basic: &app, form: form, explain: func(body []byte) (string, bool) {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(body, &e)
		problem = e.Error
		return e.Error, false
	}}, &out)
	switch {
	case problem == "invalid_grant":
		return Tokens{}, &Problem{Reason: SignedOut, Message: c.name + " no longer lets Hoursettle in.", Cause: err}
	case problem == "invalid_client" || problem == "unauthorized_client" || IsReason(err, SignedOut):
		// Not about the person: the app's own details are wrong.
		return Tokens{}, &Problem{Reason: SignedOut, Message: c.name + " does not recognise the app. Check its client ID and secret.", Cause: err}
	case err != nil:
		return Tokens{}, err
	case out.Access == "" || out.Refresh == "":
		return Tokens{}, &Problem{Reason: Unclear, Message: c.name + " sent an answer that could not be read."}
	}
	return Tokens{out.Access, started.Add(time.Duration(out.Lasts) * time.Second), out.Refresh}, nil
}

func (c caller) exchange(ctx context.Context, address string, app Credentials, code string) (Tokens, error) {
	return c.token(ctx, address, app, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {app.Redirect}})
}

func (c caller) renew(ctx context.Context, address string, app Credentials, refresh string) (Tokens, error) {
	return c.token(ctx, address, app, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh}})
}

func signIn(address string, app Credentials, scope, state string) string {
	return address + "?" + url.Values{
		"response_type": {"code"}, "client_id": {app.ID}, "redirect_uri": {app.Redirect}, "scope": {scope}, "state": {state},
	}.Encode()
}

// pence is an amount of money, written there as a decimal number.
type pence billing.Pence

func (p pence) MarshalJSON() ([]byte, error) {
	sign := ""
	if p < 0 {
		sign, p = "-", -p
	}
	return fmt.Appendf(nil, "%s%d.%02d", sign, p/100, p%100), nil
}

// UnmarshalJSON reads 12, 12.5, 12.50 or 12.5000 without ever going through
// a floating-point number. Anything finer than a penny is rounded.
func (p *pence) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "null" || s == "" {
		return nil
	}
	digits, negative := strings.CutPrefix(s, "-")
	whole, part, _ := strings.Cut(digits, ".")
	pounds, err := strconv.ParseInt(whole, 10, 64)
	if err != nil || pounds > 1e14 || strings.Trim(part, "0123456789") != "" {
		return fmt.Errorf("%q is not an amount", s)
	}
	part += "000"
	n, _ := strconv.ParseInt(part[:2], 10, 64)
	if n += pounds * 100; part[2] >= '5' {
		n++
	}
	if negative {
		n = -n
	}
	*p = pence(n)
	return nil
}

// basisPoints reads a percentage such as 20 or 17.5000. It reports false for
// one that is finer than Hoursettle can hold.
func basisPoints(n json.Number) (int64, bool) {
	whole, part, _ := strings.Cut(n.String(), ".")
	units, err := strconv.ParseInt(whole, 10, 32)
	if err != nil || units < 0 || strings.Trim(part, "0123456789") != "" {
		return 0, false
	}
	part += "00"
	n2, _ := strconv.ParseInt(part[:2], 10, 64)
	return units*100 + n2, strings.Trim(part[2:], "0") == ""
}

func parseDate(s string) billing.Date {
	var d billing.Date
	if len(s) >= 10 {
		_ = d.UnmarshalText([]byte(s[:10]))
	}
	return d
}

// ShareTax splits an invoice's tax between its lines in proportion, so that
// the shares add up to it exactly.
func ShareTax(amounts []billing.Pence, tax billing.Pence) []billing.Pence {
	out := make([]billing.Pence, len(amounts))
	var total, done, given int64
	for _, a := range amounts {
		total += int64(a)
	}
	if total == 0 {
		return out
	}
	for i, a := range amounts {
		// Each line gets what brings the running total to its fair share.
		done += int64(a)
		so := (2*done*int64(tax) + total) / (2 * total)
		out[i] = billing.Pence(so - given)
		given = so
	}
	return out
}
