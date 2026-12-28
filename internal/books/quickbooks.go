package books

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/morganzwest/hoursettle/internal/billing"
)

// Checked against developer.intuit.com in December 2026.

const (
	quickBooksScope = "com.intuit.quickbooks.accounting"
	quickBooksMinor = "75"
)

type quickBooks struct {
	caller
	signin, tokens, revoke, api, sandbox string
}

func newQuickBooks(address string, c caller) *quickBooks {
	if address != "" {
		return &quickBooks{c, address + "/connect/oauth2", address + "/oauth2/v1/tokens/bearer", address + "/v2/oauth2/tokens/revoke", address, address}
	}
	return &quickBooks{
		c, "https://appcenter.intuit.com/connect/oauth2", "https://oauth.platform.intuit.com/oauth2/v1/tokens/bearer",
		"https://developer.api.intuit.com/v2/oauth2/tokens/revoke", "https://quickbooks.api.intuit.com", "https://sandbox-quickbooks.api.intuit.com",
	}
}

func (b *quickBooks) SignIn(c Credentials, state string) string {
	return signIn(b.signin, c, quickBooksScope, state)
}

func (b *quickBooks) Exchange(ctx context.Context, c Credentials, code string) (Tokens, error) {
	return b.exchange(ctx, b.tokens, c, code)
}

func (b *quickBooks) Renew(ctx context.Context, c Credentials, refresh string) (Tokens, error) {
	return b.renew(ctx, b.tokens, c, refresh)
}

type preferences struct {
	Preferences struct {
		SalesFormsPrefs struct{ CustomTxnNumbers bool }
		CurrencyPrefs   struct{ HomeCurrency ref }
		TaxPrefs        struct{ UsingSalesTax bool }
	}
}

func (b *quickBooks) Org(ctx context.Context, c Credentials, t Tokens, chosen string) (Org, error) {
	if chosen == "" || strings.Trim(chosen, "0123456789") != "" {
		return Org{}, refused("QuickBooks did not say which company that is.")
	}
	// The address could have been made up. Reading from the company with the
	// new token proves that it was not.
	s := Session{Access: t.Access, Org: chosen, Sandbox: c.Sandbox}
	var info struct {
		CompanyInfo struct{ CompanyName, Country string }
	}
	if err := b.get(ctx, s, "companyinfo/"+chosen, nil, &info); err != nil {
		return Org{}, err
	}
	name := info.CompanyInfo.CompanyName
	if info.CompanyInfo.Country == "US" {
		return Org{}, refused("%s is a United States company in QuickBooks, where sales tax works differently. Hoursettle cannot send invoices to it.", name)
	}
	var p preferences
	if err := b.get(ctx, s, "preferences", nil, &p); err != nil {
		return Org{}, err
	}
	if home := p.Preferences.CurrencyPrefs.HomeCurrency.Value; home != "GBP" {
		return Org{}, refused("%s keeps its accounts in %s. Hoursettle's invoices are in pounds.", name, home)
	}
	if !p.Preferences.SalesFormsPrefs.CustomTxnNumbers {
		return Org{}, refused("Turn on custom transaction numbers in QuickBooks first, under Account and settings, Sales. Without them, invoices would not keep their numbers.")
	}
	return Org{ID: chosen, Name: name}, nil
}

func (b *quickBooks) Forget(ctx context.Context, c Credentials, t Tokens, _ string) error {
	return b.do(ctx, call{method: http.MethodPost, address: b.revoke, basic: &c, body: map[string]string{"token": t.Refresh}}, nil)
}

func (b *quickBooks) get(ctx context.Context, s Session, path string, query url.Values, out any) error {
	return b.send(ctx, s, http.MethodGet, path, query, nil, out)
}

func (b *quickBooks) send(ctx context.Context, s Session, method, path string, query url.Values, body, out any) error {
	address := b.api
	if s.Sandbox {
		address = b.sandbox
	}
	if query == nil {
		query = url.Values{}
	}
	query.Set("minorversion", quickBooksMinor)
	return b.do(ctx, call{
		method: method, address: address + "/v3/company/" + url.PathEscape(s.Org) + "/" + path + "?" + query.Encode(), bearer: s.Access, body: body,
		explain: quickBooksRefusal,
	}, out)
}

func quickBooksRefusal(body []byte) (string, bool) {
	var e struct {
		Fault struct {
			Error []struct {
				Message, Detail string
				Code            string `json:"code"`
			}
		}
	}
	_ = json.Unmarshal(body, &e)
	taken := false
	var said []string
	for _, f := range e.Fault.Error {
		// Duplicate request, document number and name.
		taken = taken || slices.Contains([]string{"600", "6140", "6240"}, f.Code)
		if f.Detail != "" {
			said = append(said, f.Detail)
		} else {
			said = append(said, f.Message)
		}
	}
	return strings.Join(said, " "), taken
}

// find runs a query. Its language has only ANDs, and no projections.
func find[T any](ctx context.Context, b *quickBooks, s Session, entity, where string) ([]T, error) {
	var out struct{ QueryResponse map[string]json.RawMessage }
	err := b.get(ctx, s, "query", url.Values{"query": {"select * from " + entity + " " + where}}, &out)
	if err == nil && (out.QueryResponse == nil || out.QueryResponse["Fault"] != nil) {
		// Not the same as finding nothing.
		return nil, &Problem{Reason: Unavailable, Message: "QuickBooks could not look that up."}
	}
	if err != nil || out.QueryResponse[entity] == nil {
		return nil, err
	}
	var list []T
	if err := json.Unmarshal(out.QueryResponse[entity], &list); err != nil {
		return nil, &Problem{Reason: Unavailable, Message: "QuickBooks sent an answer that could not be read.", Cause: err}
	}
	return list, nil
}

func quote(s string) string {
	return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(s) + "'"
}

func anyOf(values []string) string {
	quoted := []string{}
	for _, v := range values {
		quoted = append(quoted, quote(v))
	}
	return "(" + strings.Join(quoted, ", ") + ")"
}

type ref struct {
	Value string `json:"value"`
	Name  string `json:"name,omitempty"`
}

func (b *quickBooks) Accounts(ctx context.Context, s Session) ([]Choice, error) {
	items, err := find[struct{ ID, Name, Type, FullyQualifiedName string }](ctx, b, s, "Item", "where Active = true maxresults 1000")
	list := []Choice{}
	for _, i := range items {
		if i.Type == "Service" || i.Type == "NonInventory" {
			name := i.FullyQualifiedName
			if name == "" {
				name = i.Name
			}
			list = append(list, Choice{i.ID, name})
		}
	}
	return list, err
}

func (b *quickBooks) Taxes(ctx context.Context, s Session) ([]Tax, error) {
	var p preferences
	if err := b.get(ctx, s, "preferences", nil, &p); err != nil {
		return nil, err
	}
	if !p.Preferences.TaxPrefs.UsingSalesTax {
		return []Tax{{Choice{NoTax, "No tax"}, 0}}, nil
	}
	rates, err := find[struct {
		ID        string
		RateValue json.Number
	}](ctx, b, s, "TaxRate", "maxresults 1000")
	if err != nil {
		return nil, err
	}
	of := map[string]json.Number{}
	for _, r := range rates {
		of[r.ID] = r.RateValue
	}
	codes, err := find[struct {
		ID, Name         string
		Active, Hidden   bool
		SalesTaxRateList struct {
			TaxRateDetail []struct{ TaxRateRef ref }
		}
	}](ctx, b, s, "TaxCode", "where Active = true maxresults 1000")
	list := []Tax{}
	for _, c := range codes {
		rate, usable := int64(0), len(c.SalesTaxRateList.TaxRateDetail) > 0 && !c.Hidden
		for _, d := range c.SalesTaxRateList.TaxRateDetail {
			points, whole := basisPoints(of[d.TaxRateRef.Value])
			rate, usable = rate+points, usable && whole
		}
		if usable {
			list = append(list, Tax{Choice{c.ID, c.Name}, rate})
		}
	}
	return list, err
}

type customer struct {
	ID               string `json:"Id,omitempty"`
	DisplayName      string
	CompanyName      string `json:",omitempty"`
	PrimaryEmailAddr *struct {
		Address string
	} `json:",omitempty"`
}

func (c customer) contact() Contact {
	out := Contact{ID: c.ID, Name: c.DisplayName}
	if c.PrimaryEmailAddr != nil {
		out.Email = c.PrimaryEmailAddr.Address
	}
	return out
}

func (b *quickBooks) Contacts(ctx context.Context, s Session, search string) ([]Contact, error) {
	where := "where Active = true"
	if search != "" {
		where += " and DisplayName like " + quote("%"+search+"%")
	}
	found, err := find[customer](ctx, b, s, "Customer", where+" orderby DisplayName maxresults 250")
	list := []Contact{}
	for _, c := range found {
		list = append(list, c.contact())
	}
	return list, err
}

func (b *quickBooks) AddContact(ctx context.Context, s Session, name, email, key string) (Contact, error) {
	// These three are not allowed in a name there.
	name = strings.Join(strings.Fields(strings.ReplaceAll(name, ":", " ")), " ")
	in := customer{DisplayName: name, CompanyName: name}
	if email != "" {
		in.PrimaryEmailAddr = &struct{ Address string }{email}
	}
	var out struct{ Customer customer }
	if err := b.send(ctx, s, http.MethodPost, "customer", url.Values{"requestid": {key}}, in, &out); err != nil {
		return Contact{}, err
	}
	if out.Customer.ID == "" {
		return Contact{}, &Problem{Reason: Unclear, Message: "QuickBooks did not confirm the new customer."}
	}
	return out.Customer.contact(), nil
}

type quickBooksInvoice struct {
	ID          string `json:"Id"`
	SyncToken   string
	DocNumber   string
	TxnDate     string
	DueDate     string
	CustomerRef ref
	CurrencyRef ref
	TotalAmt    pence
	Balance     pence
	PrivateNote string
	LinkedTxn   []struct{ TxnID, TxnType string }
}

func (i quickBooksInvoice) remote() Remote {
	r := Remote{
		ID: i.ID, Number: i.DocNumber, Contact: Contact{ID: i.CustomerRef.Value, Name: i.CustomerRef.Name}, Currency: i.CurrencyRef.Value,
		Issued: parseDate(i.TxnDate), Due: parseDate(i.DueDate), Total: billing.Pence(i.TotalAmt), Paid: billing.Pence(i.TotalAmt - i.Balance),
		Status: Unpaid, version: i.SyncToken,
	}
	if r.Currency == "" {
		r.Currency = "GBP" // left out unless they use several
	}
	switch {
	case i.TotalAmt == 0:
		// Voiding makes every amount nothing, which would also look paid.
		// Hoursettle never sends an invoice for nothing.
		r.Status, r.Paid = Voided, 0
	case i.Balance == 0:
		r.Status = Paid
	}
	for _, l := range i.LinkedTxn {
		if l.TxnType == "Payment" {
			r.payments = append(r.payments, l.TxnID)
		}
	}
	return r
}

func (b *quickBooks) invoices(ctx context.Context, s Session, where string) ([]Remote, error) {
	found, err := find[quickBooksInvoice](ctx, b, s, "Invoice", where+" maxresults 1000")
	if err != nil {
		return nil, err
	}
	list, payments := []Remote{}, []string{}
	for _, i := range found {
		r := i.remote()
		if list = append(list, r); r.Status == Paid {
			payments = append(payments, r.payments...)
		}
	}
	// An invoice does not say when it was paid. Its payments do.
	on := map[string]billing.Date{}
	for some := range slices.Chunk(payments, 100) {
		found, err := find[struct{ ID, TxnDate string }](ctx, b, s, "Payment", "where Id in "+anyOf(some)+" maxresults 1000")
		if err != nil {
			return nil, err
		}
		for _, p := range found {
			on[p.ID] = parseDate(p.TxnDate)
		}
	}
	for i := range list {
		for _, p := range list[i].payments {
			if d, ok := on[p]; ok && list[i].Status == Paid && d != (billing.Date{}) && (list[i].PaidOn == nil || d.After(*list[i].PaidOn)) {
				list[i].PaidOn = &d
			}
		}
	}
	return list, nil
}

func (b *quickBooks) Numbered(ctx context.Context, s Session, numbers ...string) ([]Remote, error) {
	return b.invoices(ctx, s, "where DocNumber in "+anyOf(numbers))
}

func (b *quickBooks) Invoices(ctx context.Context, s Session, ids ...string) ([]Remote, error) {
	return b.invoices(ctx, s, "where Id in "+anyOf(ids))
}

func (b *quickBooks) Create(ctx context.Context, s Session, in Invoice, key string) (Remote, error) {
	lines := []any{}
	for _, l := range in.Lines {
		detail := map[string]any{"ItemRef": ref{Value: in.Account}, "Qty": 1, "UnitPrice": pence(l.Amount)}
		if in.TaxCode != NoTax {
			detail["TaxCodeRef"] = ref{Value: in.TaxCode}
		}
		lines = append(lines, map[string]any{
			"DetailType": "SalesItemLineDetail", "Amount": pence(l.Amount), "Description": l.Description, "SalesItemLineDetail": detail,
		})
	}
	body := map[string]any{
		"CustomerRef": ref{Value: in.Contact}, "DocNumber": in.Number, "TxnDate": in.Issued, "DueDate": in.Due,
		"CurrencyRef": ref{Value: "GBP"}, "GlobalTaxCalculation": "TaxExcluded", "Line": lines,
	}
	if in.TaxCode == NoTax {
		body["GlobalTaxCalculation"] = "NotApplicable"
	}
	if in.Reference != "" {
		body["PrivateNote"] = "Reference: " + in.Reference
	}
	var out struct{ Invoice quickBooksInvoice }
	if err := b.send(ctx, s, http.MethodPost, "invoice", url.Values{"requestid": {key}}, body, &out); err != nil {
		return Remote{}, err
	}
	if out.Invoice.ID == "" {
		return Remote{}, &Problem{Reason: Unclear, Message: "QuickBooks did not confirm the invoice."}
	}
	return out.Invoice.remote(), nil
}

func (b *quickBooks) Void(ctx context.Context, s Session, r Remote) error {
	body := map[string]any{"Id": r.ID, "SyncToken": r.version}
	return b.send(ctx, s, http.MethodPost, "invoice", url.Values{"operation": {"void"}}, body, nil)
}
