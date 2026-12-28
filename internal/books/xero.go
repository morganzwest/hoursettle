package books

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/morganzwest/hoursettle/internal/billing"
)

// Checked against developer.xero.com in December 2026.

// xeroScopes is the least that will do. The scopes for one kind of record
// replaced "accounting.transactions" in March 2026.
const xeroScopes = "offline_access accounting.invoices accounting.contacts accounting.settings.read"

type xero struct {
	caller
	login, identity, api string
}

func newXero(address string, c caller) *xero {
	if address != "" {
		return &xero{c, address, address, address}
	}
	return &xero{c, "https://login.xero.com", "https://identity.xero.com", "https://api.xero.com"}
}

func (x *xero) SignIn(c Credentials, state string) string {
	return signIn(x.login+"/identity/connect/authorize", c, xeroScopes, state)
}

func (x *xero) Exchange(ctx context.Context, c Credentials, code string) (Tokens, error) {
	return x.exchange(ctx, x.identity+"/connect/token", c, code)
}

func (x *xero) Renew(ctx context.Context, c Credentials, refresh string) (Tokens, error) {
	return x.renew(ctx, x.identity+"/connect/token", c, refresh)
}

// signedInWith reads which visit to Xero a token came from. The token is
// straight from Xero, so its signature need not be checked.
func signedInWith(access string) string {
	parts := strings.Split(access, ".")
	if len(parts) != 3 {
		return ""
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return ""
	}
	var claims struct {
		Event string `json:"authentication_event_id"`
	}
	_ = json.Unmarshal(raw, &claims)
	return claims.Event
}

func (x *xero) Org(ctx context.Context, _ Credentials, t Tokens, _ string) (Org, error) {
	var all []struct {
		ID     string `json:"id"`
		Event  string `json:"authEventId"`
		Tenant string `json:"tenantId"`
		Type   string `json:"tenantType"`
		Name   string `json:"tenantName"`
	}
	if err := x.do(ctx, call{method: http.MethodGet, address: x.api + "/connections", bearer: t.Access}, &all); err != nil {
		return Org{}, err
	}
	// The list has every organisation that was ever chosen for this app. The
	// ones from this visit are marked with it.
	event := signedInWith(t.Access)
	var found, before []Org
	for _, c := range all {
		if c.Type != "ORGANISATION" {
			continue
		}
		o := Org{ID: c.Tenant, Name: c.Name, Connection: c.ID}
		if before = append(before, o); event != "" && c.Event == event {
			found = append(found, o)
		}
	}
	if len(found) == 0 {
		found = before // they chose one that was allowed before
	}
	if len(found) != 1 {
		return Org{}, refused("Choose one organisation in Xero. If it was more than one, disconnect the others from this app in Xero first, under Settings, Connected apps.")
	}
	var out struct {
		Organisations []struct{ Name, BaseCurrency string }
	}
	if err := x.get(ctx, Session{Access: t.Access, Org: found[0].ID}, "Organisation", nil, &out); err != nil {
		return Org{}, err
	}
	if len(out.Organisations) != 1 {
		return Org{}, refused("Xero did not say which organisation that is.")
	}
	if o := out.Organisations[0]; o.BaseCurrency != "GBP" {
		return Org{}, refused("%s keeps its accounts in %s. Hoursettle's invoices are in pounds.", o.Name, o.BaseCurrency)
	}
	return found[0], nil
}

func (x *xero) Forget(ctx context.Context, c Credentials, t Tokens, connection string) error {
	if connection != "" {
		if err := x.do(ctx, call{method: http.MethodDelete, address: x.api + "/connections/" + url.PathEscape(connection), bearer: t.Access}, nil); err != nil && !IsReason(err, SignedOut) {
			return err
		}
	}
	return x.do(ctx, call{method: http.MethodPost, address: x.identity + "/connect/revocation", basic: &c, form: url.Values{"token": {t.Refresh}}}, nil)
}

func (x *xero) get(ctx context.Context, s Session, path string, query url.Values, out any) error {
	return x.send(ctx, s, http.MethodGet, path, query, nil, "", out)
}

func (x *xero) send(ctx context.Context, s Session, method, path string, query url.Values, body any, key string, out any) error {
	address := x.api + "/api.xro/2.0/" + path
	if len(query) > 0 {
		address += "?" + query.Encode()
	}
	headers := map[string]string{"xero-tenant-id": s.Org}
	if key != "" {
		headers["Idempotency-Key"] = key
	}
	return x.do(ctx, call{method: method, address: address, bearer: s.Access, body: body, headers: headers, explain: xeroRefusal}, out)
}

func xeroRefusal(body []byte) (string, bool) {
	var e struct {
		Message, Detail string
		Elements        []struct {
			ValidationErrors []struct{ Message string }
		}
	}
	_ = json.Unmarshal(body, &e)
	var said []string
	for _, el := range e.Elements {
		for _, v := range el.ValidationErrors {
			said = append(said, v.Message)
		}
	}
	message := strings.Join(said, " ")
	if message == "" {
		message = e.Message + e.Detail
	}
	low := strings.ToLower(message)
	return message, strings.Contains(low, "must be unique") || strings.Contains(low, "already assigned") || strings.Contains(low, "used with a different request")
}

func (x *xero) Accounts(ctx context.Context, s Session) ([]Choice, error) {
	var out struct {
		Accounts []struct{ Code, Name, Type, Class, Status string }
	}
	if err := x.get(ctx, s, "Accounts", nil, &out); err != nil {
		return nil, err
	}
	list := []Choice{}
	for _, a := range out.Accounts {
		// Only an account with a code can be named on an invoice.
		if a.Status == "ACTIVE" && a.Code != "" && (a.Class == "REVENUE" || a.Type == "REVENUE" || a.Type == "SALES" || a.Type == "OTHERINCOME") {
			list = append(list, Choice{a.Code, a.Code + ", " + a.Name})
		}
	}
	return list, nil
}

func (x *xero) Taxes(ctx context.Context, s Session) ([]Tax, error) {
	var out struct {
		TaxRates []struct {
			Name, TaxType, Status string
			CanApplyToRevenue     any
			EffectiveRate         json.Number
		}
	}
	if err := x.get(ctx, s, "TaxRates", nil, &out); err != nil {
		return nil, err
	}
	list := []Tax{}
	for _, t := range out.TaxRates {
		rate, whole := basisPoints(t.EffectiveRate)
		if t.Status == "ACTIVE" && whole && (t.CanApplyToRevenue == true || t.CanApplyToRevenue == "true") {
			list = append(list, Tax{Choice{t.TaxType, t.Name}, rate})
		}
	}
	return list, nil
}

type xeroContact struct {
	ContactID     string `json:",omitempty"`
	Name          string `json:",omitempty"`
	EmailAddress  string `json:",omitempty"`
	ContactStatus string `json:",omitempty"`
}

func (x *xero) Contacts(ctx context.Context, s Session, search string) ([]Contact, error) {
	query := url.Values{"page": {"1"}, "pageSize": {"250"}, "summaryOnly": {"true"}, "order": {"Name"}}
	if search != "" {
		query.Set("searchTerm", search)
	}
	var out struct{ Contacts []xeroContact }
	if err := x.get(ctx, s, "Contacts", query, &out); err != nil {
		return nil, err
	}
	list := []Contact{}
	for _, c := range out.Contacts {
		if c.ContactStatus == "ACTIVE" || c.ContactStatus == "" {
			list = append(list, Contact{c.ContactID, c.Name, c.EmailAddress})
		}
	}
	return list, nil
}

func (x *xero) AddContact(ctx context.Context, s Session, name, email, key string) (Contact, error) {
	var out struct{ Contacts []xeroContact }
	body := map[string]any{"Contacts": []xeroContact{{Name: name, EmailAddress: email}}}
	if err := x.send(ctx, s, http.MethodPut, "Contacts", nil, body, key, &out); err != nil {
		return Contact{}, err
	}
	if len(out.Contacts) != 1 || out.Contacts[0].ContactID == "" {
		return Contact{}, &Problem{Reason: Unclear, Message: "Xero did not confirm the new contact."}
	}
	return Contact{out.Contacts[0].ContactID, out.Contacts[0].Name, out.Contacts[0].EmailAddress}, nil
}

type xeroLine struct {
	Description string
	Quantity    int
	UnitAmount  pence
	AccountCode string
	TaxType     string
	TaxAmount   pence
}

type xeroInvoice struct {
	InvoiceID       string
	Type            string
	InvoiceNumber   string
	Contact         xeroContact
	Date, DueDate   string
	Status          string
	CurrencyCode    string
	Total           pence
	AmountPaid      pence
	AmountCredited  pence
	AmountDue       pence
	FullyPaidOnDate string
}

var xeroDate = regexp.MustCompile(`^/Date\((-?\d+)`)

// date reads /Date(1518685950940+0000)/, or an ordinary date.
func (x *xero) date(s string) billing.Date {
	if m := xeroDate.FindStringSubmatch(s); m != nil {
		ms, _ := strconv.ParseInt(m[1], 10, 64)
		return billing.DateOf(time.UnixMilli(ms).UTC())
	}
	return parseDate(s)
}

func (x *xero) remote(i xeroInvoice) Remote {
	r := Remote{
		ID: i.InvoiceID, Number: i.InvoiceNumber, Contact: Contact{ID: i.Contact.ContactID, Name: i.Contact.Name}, Currency: i.CurrencyCode,
		Issued: x.date(i.Date), Due: x.date(i.DueDate), Total: billing.Pence(i.Total), Paid: billing.Pence(i.AmountPaid + i.AmountCredited),
	}
	switch i.Status {
	case "PAID":
		r.Status = Paid
		if d := x.date(i.FullyPaidOnDate); d != (billing.Date{}) {
			r.PaidOn = &d
		}
	case "VOIDED", "DELETED":
		r.Status = Voided
	case "AUTHORISED":
		r.Status = Unpaid
	default:
		r.Status = Draft
	}
	return r
}

func (x *xero) invoices(ctx context.Context, s Session, by string, values []string) ([]Remote, error) {
	var out struct{ Invoices []xeroInvoice }
	query := url.Values{by: {strings.Join(values, ",")}, "page": {"1"}, "pageSize": {"250"}}
	if err := x.get(ctx, s, "Invoices", query, &out); err != nil {
		return nil, err
	}
	list := []Remote{}
	for _, i := range out.Invoices {
		if i.Type == "ACCREC" { // a bill can have the same number
			list = append(list, x.remote(i))
		}
	}
	return list, nil
}

func (x *xero) Numbered(ctx context.Context, s Session, numbers ...string) ([]Remote, error) {
	return x.invoices(ctx, s, "InvoiceNumbers", numbers)
}

func (x *xero) Invoices(ctx context.Context, s Session, ids ...string) ([]Remote, error) {
	return x.invoices(ctx, s, "IDs", ids)
}

func (x *xero) Create(ctx context.Context, s Session, in Invoice, key string) (Remote, error) {
	lines := []xeroLine{}
	for _, l := range in.Lines {
		lines = append(lines, xeroLine{
			Description: l.Description, Quantity: 1, UnitAmount: pence(l.Amount), AccountCode: in.Account, TaxType: in.TaxCode, TaxAmount: pence(l.Tax),
		})
	}
	body := map[string]any{"Invoices": []any{map[string]any{
		"Type": "ACCREC", "Status": "AUTHORISED", "InvoiceNumber": in.Number, "Reference": in.Reference, "CurrencyCode": "GBP",
		// Anything more about the contact would change it there.
		"Contact": xeroContact{ContactID: in.Contact},
		"Date":    in.Issued, "DueDate": in.Due, "LineAmountTypes": "Exclusive", "LineItems": lines,
	}}}
	var out struct{ Invoices []xeroInvoice }
	// PUT only ever creates. POST would change an invoice with this number.
	if err := x.send(ctx, s, http.MethodPut, "Invoices", nil, body, key, &out); err != nil {
		return Remote{}, err
	}
	if len(out.Invoices) != 1 || out.Invoices[0].InvoiceID == "" {
		return Remote{}, &Problem{Reason: Unclear, Message: "Xero did not confirm the invoice."}
	}
	return x.remote(out.Invoices[0]), nil
}

func (x *xero) Void(ctx context.Context, s Session, r Remote) error {
	status := "VOIDED"
	if r.Status == Draft {
		status = "DELETED" // all that a draft can be
	}
	body := map[string]any{"InvoiceID": r.ID, "Status": status}
	return x.send(ctx, s, http.MethodPost, "Invoices/"+url.PathEscape(r.ID), nil, body, "", nil)
}
