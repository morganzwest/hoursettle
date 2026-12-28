// Package bookstest is a stand-in for Xero and QuickBooks Online, for tests
// and for trying Hoursettle out. It keeps its accounts in memory, and follows
// their public documentation as closely as Hoursettle depends on it. The real
// services are never contacted.
package bookstest

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// The app that the server knows about.
const (
	ClientID     = "app-1"
	ClientSecret = "s3cret/with+signs"
)

// Contact is a customer in the accounts.
type Contact struct{ ID, Name, Email string }

// Line is one line of an invoice as it arrived.
type Line struct {
	Description, Account, Tax string
	Amount, TaxPence          int64
}

// Invoice is an invoice in the accounts.
type Invoice struct {
	ID, Number, Reference, Contact string
	Issued, Due, Status            string // unpaid, draft or void
	Lines                          []Line
	Subtotal, Tax, Total, Paid     int64
	PaidOn                         string
	Version                        int
}

// Answer is how the next request that changes something goes wrong.
type Answer int

// Ways to go wrong.
const (
	Lost   Answer = iota // it works, but the answer never arrives
	Down                 // 503, and nothing is done
	Busy                 // 429, and nothing is done
	Refuse               // 400, and nothing is done
)

// Server is a set of accounts at Xero or QuickBooks.
type Server struct {
	URL string

	mu       sync.Mutex
	provider string
	id       int

	// The organisation. Change them before connecting.
	OrgID, OrgName, Currency, Country string
	Numbers, SalesTax                 bool  // QuickBooks preferences
	Deny                              bool  // whoever signs in says no
	Closed                            bool  // nothing answers
	Ended                             int64 // a tax rate that is no longer offered

	redirect string
	event    string
	codes    map[string]bool
	access   map[string]bool
	refresh  string

	contacts []*Contact
	invoices []*Invoice
	replies  map[string][]byte // by idempotency key
	bodies   map[string]string
	fail     []Answer
	creates  int
	hooks    map[string]func() // by what is being asked for
}

// Handler starts a set of accounts. The address is where it will be served.
func Handler(provider, address string) *Server {
	return &Server{
		URL: address, provider: provider, OrgID: "4620816365", OrgName: "Marlow Consulting Ltd", Currency: "GBP", Country: "GB", Numbers: true, SalesTax: true,
		codes: map[string]bool{}, access: map[string]bool{}, replies: map[string][]byte{}, bodies: map[string]string{}, hooks: map[string]func(){},
	}
}

// New serves a set of accounts until the test ends.
func New(t *testing.T, provider string) *Server {
	t.Helper()
	s := Handler(provider, "")
	server := httptest.NewServer(s)
	t.Cleanup(server.Close)
	s.URL = server.URL
	return s
}

func (s *Server) nextID() string {
	s.id++
	if s.provider == "xero" {
		return fmt.Sprintf("00000000-0000-0000-0000-%012d", s.id)
	}
	return strconv.Itoa(s.id)
}

// AddContact adds a customer, as if by hand.
func (s *Server) AddContact(name, email string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := &Contact{s.nextID(), name, email}
	s.contacts = append(s.contacts, c)
	return c.ID
}

// AddInvoice adds an invoice, as if by hand.
func (s *Server) AddInvoice(i Invoice) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	i.ID = s.nextID()
	if i.Status == "" {
		i.Status = "unpaid"
	}
	s.invoices = append(s.invoices, &i)
	return i.ID
}

// Contacts is every customer.
func (s *Server) Contacts() []Contact {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Contact{}
	for _, c := range s.contacts {
		out = append(out, *c)
	}
	return out
}

// Invoices is every invoice, in the order they arrived.
func (s *Server) Invoices() []Invoice {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := []Invoice{}
	for _, i := range s.invoices {
		out = append(out, *i)
	}
	return out
}

// Creates is how many times somebody tried to create an invoice.
func (s *Server) Creates() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.creates
}

// Change alters an invoice, as if by hand.
func (s *Server) Change(number string, change func(*Invoice)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, i := range s.invoices {
		if i.Number == number {
			change(i)
			i.Version++
		}
	}
}

// Remove deletes an invoice, as if by hand.
func (s *Server) Remove(number string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.invoices = slices.DeleteFunc(s.invoices, func(i *Invoice) bool { return i.Number == number })
}

// Fail makes the next requests that change something go wrong.
func (s *Server) Fail(how ...Answer) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fail = append(s.fail, how...)
}

// What Meanwhile can wait for.
const (
	Creating   = "an invoice is created"
	Voiding    = "an invoice is voided"
	AddingWho  = "a contact is added"
	SigningOn  = "somebody signs in, or a token is renewed"
	everything = "anything else"
)

// Meanwhile runs something the next time that something is asked for, before
// it is done.
func (s *Server) Meanwhile(what string, f func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hooks[what] = f
}

// Expire ends the access token, and the refresh token too if all is true.
func (s *Server) Expire(all bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.access)
	if all {
		s.refresh = ""
	}
}

// Connected reports whether anybody is still let in.
func (s *Server) Connected() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.refresh != ""
}

// Shut makes nothing answer, or opens again.
func (s *Server) Shut(closed bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Closed = closed
}

func send(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

type object = map[string]any

// ServeHTTP answers as the service would.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	what := kind(r)
	hook := s.hooks[what]
	delete(s.hooks, what)
	s.mu.Unlock()
	if hook != nil {
		hook()
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Closed {
		send(w, http.StatusServiceUnavailable, object{})
		return
	}
	switch r.URL.Path {
	case "/identity/connect/authorize", "/connect/oauth2":
		s.authorise(w, r)
		return
	case "/connect/token", "/oauth2/v1/tokens/bearer":
		s.token(w, r)
		return
	case "/connect/revocation", "/v2/oauth2/tokens/revoke":
		if s.known(r) {
			s.refresh = ""
			clear(s.access)
		}
		w.WriteHeader(http.StatusOK)
		return
	}
	token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !s.access[token] {
		send(w, http.StatusUnauthorized, object{"Title": "Unauthorized"})
		return
	}
	if r.Method == http.MethodGet {
		s.read(w, r)
		return
	}

	body, _ := io.ReadAll(r.Body)
	key := r.Header.Get("Idempotency-Key") + r.URL.Query().Get("requestid")
	if kind(r) == Creating {
		s.creates++
	}
	how := Answer(-1)
	if len(s.fail) > 0 {
		how, s.fail = s.fail[0], s.fail[1:]
	}
	switch how {
	case Down:
		send(w, http.StatusServiceUnavailable, object{})
		return
	case Busy:
		w.Header().Set("Retry-After", "40")
		send(w, http.StatusTooManyRequests, object{})
		return
	case Refuse:
		s.refuse(w, "The account is archived", "6000")
		return
	}
	record := httptest.NewRecorder()
	if reply, again := s.replies[key]; key != "" && again {
		if s.bodies[key] != string(body) {
			s.refuse(w, "Idempotency Key: "+key+" is used with a different request.", "600")
			return
		}
		_, _ = record.Write(reply)
	} else {
		if s.provider == "xero" {
			s.changeXero(record, r, body)
		} else {
			s.changeQuickBooks(record, r, body)
		}
		if key != "" && record.Code == http.StatusOK {
			s.replies[key], s.bodies[key] = record.Body.Bytes(), string(body)
		}
	}
	if how == Lost {
		panic(http.ErrAbortHandler)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(record.Code)
	_, _ = w.Write(record.Body.Bytes())
}

func kind(r *http.Request) string {
	path := strings.ToLower(r.URL.Path)
	switch {
	case path == "/connect/token" || path == "/oauth2/v1/tokens/bearer":
		return SigningOn
	case r.Method == http.MethodGet:
		return everything
	case strings.HasSuffix(path, "/contacts") || strings.HasSuffix(path, "/customer"):
		return AddingWho
	case strings.Contains(path, "/invoices/") || r.URL.Query().Get("operation") == "void":
		return Voiding
	case strings.HasSuffix(path, "/invoices") || strings.HasSuffix(path, "/invoice"):
		return Creating
	}
	return everything
}

func (s *Server) refuse(w http.ResponseWriter, message, code string) {
	if s.provider == "xero" {
		send(w, http.StatusBadRequest, object{
			"ErrorNumber": 10, "Type": "ValidationException", "Message": "A validation exception occurred",
			"Elements": []object{{"ValidationErrors": []object{{"Message": message}}}},
		})
		return
	}
	send(w, http.StatusBadRequest, object{"Fault": object{"type": "ValidationFault", "Error": []object{{"Message": "Business Validation Error", "Detail": message, "code": code}}}})
}

// Signing in.

func (s *Server) authorise(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	back, err := url.Parse(q.Get("redirect_uri"))
	if err != nil || q.Get("client_id") != ClientID || q.Get("response_type") != "code" || q.Get("state") == "" || q.Get("scope") == "" {
		http.Error(w, "Sorry, something went wrong: unknown client", http.StatusBadRequest)
		return
	}
	answer := url.Values{"state": {q.Get("state")}}
	if s.Deny {
		answer.Set("error", "access_denied")
	} else {
		code := "code-" + s.nextID()
		s.codes[code], s.redirect, s.event = true, q.Get("redirect_uri"), "event-"+code
		answer.Set("code", code)
		if s.provider == "quickbooks" {
			answer.Set("realmId", s.OrgID)
		}
	}
	back.RawQuery = answer.Encode()
	http.Redirect(w, r, back.String(), http.StatusFound)
}

func (s *Server) known(r *http.Request) bool {
	id, secret, _ := r.BasicAuth()
	id, _ = url.QueryUnescape(id)
	secret, _ = url.QueryUnescape(secret)
	return id == ClientID && secret == ClientSecret
}

func (s *Server) token(w http.ResponseWriter, r *http.Request) {
	if !s.known(r) {
		send(w, http.StatusBadRequest, object{"error": "invalid_client"})
		return
	}
	switch r.FormValue("grant_type") {
	case "authorization_code":
		if !s.codes[r.FormValue("code")] || r.FormValue("redirect_uri") != s.redirect {
			send(w, http.StatusBadRequest, object{"error": "invalid_grant"})
			return
		}
		delete(s.codes, r.FormValue("code"))
	case "refresh_token":
		if s.refresh == "" || r.FormValue("refresh_token") != s.refresh {
			send(w, http.StatusBadRequest, object{"error": "invalid_grant"})
			return
		}
	default:
		send(w, http.StatusBadRequest, object{"error": "unsupported_grant_type"})
		return
	}
	claims, _ := json.Marshal(object{"authentication_event_id": s.event, "n": s.nextID()})
	access := "e30." + base64.RawURLEncoding.EncodeToString(claims) + ".sig"
	clear(s.access)
	s.access[access], s.refresh = true, "refresh-"+s.nextID()
	send(w, http.StatusOK, object{"access_token": access, "refresh_token": s.refresh, "expires_in": 1800, "token_type": "Bearer"})
}

// Money there is a decimal number.

func pounds(p int64) json.Number {
	return json.Number(big.NewRat(p, 100).FloatString(2))
}

func toPence(n json.Number) int64 {
	r, ok := new(big.Rat).SetString(n.String())
	if !ok {
		return 0
	}
	r.Mul(r, big.NewRat(100, 1))
	// Halves up, as amounts there are.
	return new(big.Int).Div(new(big.Int).Add(new(big.Int).Mul(r.Num(), big.NewInt(2)), r.Denom()), new(big.Int).Mul(r.Denom(), big.NewInt(2))).Int64()
}

func percent(amount, basisPoints int64) int64 {
	return toPence(json.Number(big.NewRat(amount*basisPoints, 100*10000).FloatString(6)))
}

func (s *Server) contact(id string) *Contact {
	for _, c := range s.contacts {
		if c.ID == id {
			return c
		}
	}
	return nil
}

// The rates both services start with, more or less.
var taxes = []struct {
	xero, quickbooks, name string
	rate                   int64
}{{"OUTPUT2", "6", "20% (VAT on Income)", 2000}, {"RROUTPUT", "7", "5% (VAT on Income)", 500}, {"ZERORATEDOUTPUT", "8", "Zero Rated Income", 0}, {"EXEMPTOUTPUT", "9", "Exempt Income", 0}}

func rateOf(code string) (int64, bool) {
	for _, t := range taxes {
		if code == t.xero || code == t.quickbooks {
			return t.rate, true
		}
	}
	return 0, false
}

func (s *Server) read(w http.ResponseWriter, r *http.Request) {
	if s.provider == "xero" {
		s.readXero(w, r)
	} else {
		s.readQuickBooks(w, r)
	}
}

// Xero.

func xeroDay(day string) string {
	t, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("/Date(%d+0000)/", t.UnixMilli())
}

func (s *Server) xeroInvoice(i *Invoice) object {
	status := map[string]string{"unpaid": "AUTHORISED", "draft": "DRAFT", "void": "VOIDED"}[i.Status]
	out := object{
		"InvoiceID": i.ID, "Type": "ACCREC", "InvoiceNumber": i.Number, "Reference": i.Reference, "CurrencyCode": s.Currency,
		"Contact": object{"ContactID": i.Contact}, "Date": xeroDay(i.Issued), "DueDate": xeroDay(i.Due),
		"SubTotal": pounds(i.Subtotal), "TotalTax": pounds(i.Tax), "Total": pounds(i.Total), "AmountPaid": pounds(i.Paid), "AmountCredited": pounds(0), "AmountDue": pounds(i.Total - i.Paid),
	}
	if c := s.contact(i.Contact); c != nil {
		out["Contact"] = object{"ContactID": c.ID, "Name": c.Name}
	}
	if i.Status == "unpaid" && i.Paid >= i.Total {
		status = "PAID"
		out["FullyPaidOnDate"] = xeroDay(i.PaidOn)
	}
	out["Status"] = status
	return out
}

func (s *Server) readXero(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if r.URL.Path == "/connections" {
		send(w, http.StatusOK, []object{
			{"id": "old", "authEventId": "event-before", "tenantId": "another", "tenantType": "ORGANISATION", "tenantName": "Another Company"},
			{"id": "link-1", "authEventId": s.event, "tenantId": s.OrgID, "tenantType": "ORGANISATION", "tenantName": s.OrgName},
			{"id": "practice", "authEventId": s.event, "tenantId": "practice", "tenantType": "PRACTICE", "tenantName": "Accountants"},
		})
		return
	}
	if r.Header.Get("xero-tenant-id") != s.OrgID {
		send(w, http.StatusForbidden, object{"Detail": "AuthenticationUnsuccessful"})
		return
	}
	list := []object{}
	switch strings.TrimPrefix(r.URL.Path, "/api.xro/2.0/") {
	case "Organisation":
		send(w, http.StatusOK, object{"Organisations": []object{{"Name": s.OrgName, "BaseCurrency": s.Currency, "CountryCode": s.Country}}})
	case "Accounts":
		send(w, http.StatusOK, object{"Accounts": []object{
			{"Code": "200", "Name": "Sales", "Type": "REVENUE", "Class": "REVENUE", "Status": "ACTIVE"},
			{"Code": "260", "Name": "Other Revenue", "Type": "REVENUE", "Class": "REVENUE", "Status": "ACTIVE"},
			{"Code": "270", "Name": "Old Sales", "Type": "REVENUE", "Class": "REVENUE", "Status": "ARCHIVED"},
			{"Code": "400", "Name": "Advertising", "Type": "EXPENSE", "Class": "EXPENSE", "Status": "ACTIVE"},
			{"Name": "Business Bank Account", "Type": "BANK", "Class": "ASSET", "Status": "ACTIVE"},
		}})
	case "TaxRates":
		for _, t := range taxes {
			if t.rate == s.Ended && t.rate > 0 {
				continue
			}
			list = append(list, object{"Name": t.name, "TaxType": t.xero, "Status": "ACTIVE", "CanApplyToRevenue": true, "EffectiveRate": json.Number(big.NewRat(t.rate, 100).FloatString(4))})
		}
		list = append(list, object{"Name": "20% (VAT on Expenses)", "TaxType": "INPUT2", "Status": "ACTIVE", "CanApplyToRevenue": false, "EffectiveRate": 20})
		send(w, http.StatusOK, object{"TaxRates": list})
	case "Contacts":
		for _, c := range s.contacts {
			if strings.Contains(strings.ToLower(c.Name+" "+c.Email), strings.ToLower(q.Get("searchTerm"))) {
				list = append(list, object{"ContactID": c.ID, "Name": c.Name, "EmailAddress": c.Email, "ContactStatus": "ACTIVE"})
			}
		}
		send(w, http.StatusOK, object{"Contacts": list})
	case "Invoices":
		ids, numbers := strings.Split(q.Get("IDs"), ","), strings.Split(q.Get("InvoiceNumbers"), ",")
		for _, i := range s.invoices {
			if slices.Contains(ids, i.ID) || slices.Contains(numbers, i.Number) {
				list = append(list, s.xeroInvoice(i))
			}
		}
		if q.Get("InvoiceNumbers") != "" { // a bill that happens to have the number
			list = append(list, object{"InvoiceID": "bill", "Type": "ACCPAY", "InvoiceNumber": numbers[0], "Status": "AUTHORISED", "Total": 1})
		}
		send(w, http.StatusOK, object{"Invoices": list})
	default:
		send(w, http.StatusNotFound, object{})
	}
}

func (s *Server) changeXero(w http.ResponseWriter, r *http.Request, body []byte) {
	if r.Method == http.MethodDelete {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Header.Get("xero-tenant-id") != s.OrgID {
		send(w, http.StatusForbidden, object{})
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/api.xro/2.0/")
	if id, ok := strings.CutPrefix(path, "Invoices/"); ok {
		var in struct{ InvoiceID, Status string }
		_ = json.Unmarshal(body, &in)
		for _, i := range s.invoices {
			if i.ID != id {
				continue
			}
			if i.Paid > 0 {
				s.refuse(w, "This document cannot be edited as it has a payment or credit note allocated to it.", "")
				return
			}
			i.Status = "void"
			send(w, http.StatusOK, object{"Invoices": []object{s.xeroInvoice(i)}})
			return
		}
		send(w, http.StatusNotFound, object{})
		return
	}
	if path == "Contacts" {
		var in struct {
			Contacts []struct{ Name, EmailAddress string }
		}
		_ = json.Unmarshal(body, &in)
		c := &Contact{s.nextID(), in.Contacts[0].Name, in.Contacts[0].EmailAddress}
		if s.named(c.Name) {
			s.refuse(w, "The contact name "+c.Name+" is already assigned to another contact. The contact name must be unique across all active contacts.", "")
			return
		}
		s.contacts = append(s.contacts, c)
		send(w, http.StatusOK, object{"Contacts": []object{{"ContactID": c.ID, "Name": c.Name, "EmailAddress": c.Email, "ContactStatus": "ACTIVE"}}})
		return
	}
	var in struct {
		Invoices []struct {
			Type, InvoiceNumber, Reference, Date, DueDate, Status, LineAmountTypes, CurrencyCode string

			Contact   object
			LineItems []struct {
				Description, AccountCode, TaxType string
				Quantity                          int64
				UnitAmount, TaxAmount             json.Number
			}
		}
	}
	if err := json.Unmarshal(body, &in); err != nil || len(in.Invoices) != 1 {
		s.refuse(w, "The request could not be read", "")
		return
	}
	n := in.Invoices[0]
	id, _ := n.Contact["ContactID"].(string)
	switch {
	case s.contact(id) == nil || len(n.Contact) != 1:
		s.refuse(w, "A valid contact, and nothing but its ID, must be specified", "")
		return
	case s.numbered(n.InvoiceNumber):
		s.refuse(w, "Invoice # must be unique.", "")
		return
	case n.Type != "ACCREC" || n.Status != "AUTHORISED" || n.LineAmountTypes != "Exclusive" || n.CurrencyCode != s.Currency:
		s.refuse(w, "Something about the invoice is wrong", "")
		return
	}
	i := &Invoice{ID: s.nextID(), Number: n.InvoiceNumber, Reference: n.Reference, Contact: id, Issued: n.Date, Due: n.DueDate, Status: "unpaid"}
	for _, l := range n.LineItems {
		rate, known := rateOf(l.TaxType)
		if !known || l.AccountCode == "" {
			s.refuse(w, "The TaxType code '"+l.TaxType+"' cannot be used with account code '"+l.AccountCode+"'.", "")
			return
		}
		amount := toPence(l.UnitAmount) * l.Quantity
		// It works tax out for each line, unless it is told.
		tax := percent(amount, rate)
		if l.TaxAmount != "" {
			tax = toPence(l.TaxAmount)
		}
		i.Lines = append(i.Lines, Line{l.Description, l.AccountCode, l.TaxType, amount, tax})
		i.Subtotal, i.Tax = i.Subtotal+amount, i.Tax+tax
	}
	i.Total = i.Subtotal + i.Tax
	s.invoices = append(s.invoices, i)
	send(w, http.StatusOK, object{"Invoices": []object{s.xeroInvoice(i)}})
}

func (s *Server) named(name string) bool {
	return slices.ContainsFunc(s.contacts, func(c *Contact) bool { return strings.EqualFold(c.Name, name) })
}

func (s *Server) numbered(number string) bool {
	return slices.ContainsFunc(s.invoices, func(i *Invoice) bool { return i.Number == number && i.Status != "void" })
}

// QuickBooks.

func (s *Server) quickBooksInvoice(i *Invoice) object {
	out := object{
		"Id": i.ID, "SyncToken": strconv.Itoa(i.Version), "DocNumber": i.Number, "TxnDate": i.Issued, "DueDate": i.Due, "PrivateNote": i.Reference,
		"CustomerRef": object{"value": i.Contact}, "CurrencyRef": object{"value": s.Currency}, "TotalAmt": pounds(i.Total), "Balance": pounds(i.Total - i.Paid), "LinkedTxn": []object{},
	}
	if c := s.contact(i.Contact); c != nil {
		out["CustomerRef"] = object{"value": c.ID, "name": c.Name}
	}
	if i.Status == "void" {
		out["TotalAmt"], out["Balance"], out["PrivateNote"] = 0, 0, "Voided"
	} else if i.Paid > 0 {
		out["LinkedTxn"] = []object{{"TxnId": "p" + i.ID, "TxnType": "Payment"}}
	}
	return out
}

func (s *Server) quickBooksCustomer(c *Contact) object {
	return object{"Id": c.ID, "DisplayName": c.Name, "Active": true, "PrimaryEmailAddr": object{"Address": c.Email}}
}

var (
	queryWords = regexp.MustCompile(`^select \* from (\w+) (.*)$`)
	queryValue = regexp.MustCompile(`'((?:[^'\\]|\\.)*)'`)
)

func (s *Server) readQuickBooks(w http.ResponseWriter, r *http.Request) {
	path, ok := strings.CutPrefix(r.URL.Path, "/v3/company/"+s.OrgID+"/")
	if !ok || r.URL.Query().Get("minorversion") == "" {
		send(w, http.StatusForbidden, object{"Fault": object{"Error": []object{{"code": "3202"}}}})
		return
	}
	switch {
	case strings.HasPrefix(path, "companyinfo/"):
		send(w, http.StatusOK, object{"CompanyInfo": object{"CompanyName": s.OrgName, "Country": s.Country}})
		return
	case path == "preferences":
		send(w, http.StatusOK, object{"Preferences": object{
			"SalesFormsPrefs": object{"CustomTxnNumbers": s.Numbers}, "CurrencyPrefs": object{"HomeCurrency": object{"value": s.Currency}},
			"TaxPrefs": object{"UsingSalesTax": s.SalesTax},
		}})
		return
	}
	m := queryWords.FindStringSubmatch(r.URL.Query().Get("query"))
	if path != "query" || m == nil {
		send(w, http.StatusBadRequest, object{"Fault": object{"Error": []object{{"code": "4000", "Message": "Error parsing query"}}}})
		return
	}
	values := []string{}
	for _, v := range queryValue.FindAllStringSubmatch(m[2], -1) {
		values = append(values, regexp.MustCompile(`\\(.)`).ReplaceAllString(v[1], "$1"))
	}
	list := []object{}
	switch m[1] {
	case "Item":
		list = append(list, object{"Id": "21", "Name": "Consulting", "FullyQualifiedName": "Services:Consulting", "Type": "Service"}, object{"Id": "22", "Name": "Desk", "Type": "Inventory"})
	case "TaxRate":
		for _, t := range taxes {
			list = append(list, object{"Id": "r" + t.quickbooks, "RateValue": json.Number(big.NewRat(t.rate, 100).FloatString(1))})
		}
	case "TaxCode":
		for _, t := range taxes {
			if t.rate == s.Ended && t.rate > 0 {
				continue
			}
			list = append(list, object{"Id": t.quickbooks, "Name": t.name, "Active": true, "SalesTaxRateList": object{"TaxRateDetail": []object{{"TaxRateRef": object{"value": "r" + t.quickbooks}}}}})
		}
		list = append(list, object{"Id": "2", "Name": "Out of scope", "Active": true, "SalesTaxRateList": object{"TaxRateDetail": []object{}}})
	case "Customer":
		for _, c := range s.contacts {
			if len(values) == 0 || strings.Contains(strings.ToLower(c.Name), strings.ToLower(strings.Trim(values[0], "%"))) {
				list = append(list, s.quickBooksCustomer(c))
			}
		}
	case "Invoice":
		for _, i := range s.invoices {
			if by := i.ID; slices.Contains(values, by) && strings.Contains(m[2], "Id in") || slices.Contains(values, i.Number) && strings.Contains(m[2], "DocNumber in") {
				list = append(list, s.quickBooksInvoice(i))
			}
		}
	case "Payment":
		for _, i := range s.invoices {
			if slices.Contains(values, "p"+i.ID) {
				list = append(list, object{"Id": "p" + i.ID, "TxnDate": i.PaidOn})
			}
		}
	}
	answer := object{}
	if len(list) > 0 { // nothing found is an empty answer
		answer[m[1]] = list
	}
	send(w, http.StatusOK, object{"QueryResponse": answer})
}

func (s *Server) changeQuickBooks(w http.ResponseWriter, r *http.Request, body []byte) {
	path, ok := strings.CutPrefix(r.URL.Path, "/v3/company/"+s.OrgID+"/")
	if !ok {
		send(w, http.StatusForbidden, object{})
		return
	}
	if path == "customer" {
		var in struct {
			DisplayName      string
			PrimaryEmailAddr struct{ Address string }
		}
		_ = json.Unmarshal(body, &in)
		if s.named(in.DisplayName) || strings.ContainsAny(in.DisplayName, ":\t\n") {
			s.refuse(w, "The name supplied already exists.", "6240")
			return
		}
		c := &Contact{s.nextID(), in.DisplayName, in.PrimaryEmailAddr.Address}
		s.contacts = append(s.contacts, c)
		send(w, http.StatusOK, object{"Customer": s.quickBooksCustomer(c)})
		return
	}
	if r.URL.Query().Get("operation") == "void" {
		var in struct{ ID, SyncToken string }
		_ = json.Unmarshal(body, &in)
		for _, i := range s.invoices {
			if i.ID != in.ID {
				continue
			}
			if strconv.Itoa(i.Version) != in.SyncToken {
				s.refuse(w, "You and somebody else were working on this at the same time.", "5010")
				return
			}
			i.Status, i.Version = "void", i.Version+1
			send(w, http.StatusOK, object{"Invoice": s.quickBooksInvoice(i)})
			return
		}
		s.refuse(w, "Object Not Found", "610")
		return
	}
	type value struct {
		Value string `json:"value"`
	}
	var in struct {
		DocNumber, TxnDate, DueDate, PrivateNote, GlobalTaxCalculation string

		CustomerRef value
		Line        []struct {
			DetailType, Description string
			Amount                  json.Number
			SalesItemLineDetail     struct{ ItemRef, TaxCodeRef value }
		}
	}
	if err := json.Unmarshal(body, &in); err != nil || s.contact(in.CustomerRef.Value) == nil {
		s.refuse(w, "Invalid Reference Id", "2500")
		return
	}
	if s.numbered(in.DocNumber) {
		s.refuse(w, "Duplicate Document Number Error", "6140")
		return
	}
	i := &Invoice{ID: s.nextID(), Number: in.DocNumber, Reference: in.PrivateNote, Contact: in.CustomerRef.Value, Issued: in.TxnDate, Due: in.DueDate, Status: "unpaid"}
	taxed := map[string]int64{}
	for _, l := range in.Line {
		code := l.SalesItemLineDetail.TaxCodeRef.Value
		if _, known := rateOf(code); known != s.SalesTax || l.DetailType != "SalesItemLineDetail" {
			s.refuse(w, "Make sure all your transactions have a VAT rate before you save.", "6000")
			return
		}
		amount := toPence(l.Amount)
		taxed[code] += amount
		i.Lines = append(i.Lines, Line{Description: l.Description, Account: l.SalesItemLineDetail.ItemRef.Value, Tax: code, Amount: amount})
		i.Subtotal += amount
	}
	for code, amount := range taxed {
		if rate, known := rateOf(code); known && in.GlobalTaxCalculation == "TaxExcluded" {
			i.Tax += percent(amount, rate)
		}
	}
	i.Total = i.Subtotal + i.Tax
	s.invoices = append(s.invoices, i)
	send(w, http.StatusOK, object{"Invoice": s.quickBooksInvoice(i)})
}
