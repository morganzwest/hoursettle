package app

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/morganzwest/hoursettle/internal/billing"
	"github.com/morganzwest/hoursettle/internal/store"
)

// What an API key may do. Being able to change something includes seeing it.
const (
	KeyClients        = "clients" // and projects
	KeyClientsChange  = "clients:change"
	KeyTime           = "time" // and people's names
	KeyTimeChange     = "time:change"
	KeyInvoices       = "invoices" // and agreements: anything about money
	KeyInvoicesChange = "invoices:change"
)

var keyPermissions = []string{KeyClients, KeyClientsChange, KeyTime, KeyTimeChange, KeyInvoices, KeyInvoicesChange}

const (
	keyPrefix = "hsk_"
	mostKeys  = 50
	// MostKeyDays is the longest range of time one request can ask for.
	MostKeyDays = 366
)

// Key lets another program use the API.
type Key struct {
	ID          int64         `json:"id"`
	Name        string        `json:"name"`
	Permissions []string      `json:"permissions"`
	LastDay     *billing.Date `json:"lastDay"`
	Ending      string        `json:"ending"` // of the key itself
	Expired     bool          `json:"expired"`
	MadeBy      string        `json:"madeBy"`
	MakerLeft   bool          `json:"makerLeft"`
	CreatedAt   time.Time     `json:"createdAt"`
	LastUsedAt  *time.Time    `json:"lastUsedAt"`
}

// Can reports whether the key has a permission.
func (k Key) Can(permission string) bool {
	return slices.Contains(k.Permissions, permission) || slices.Contains(k.Permissions, permission+":change")
}

// Keys lists every key.
func (a *App) Keys(ctx context.Context) ([]Key, error) {
	rows, err := a.q.ListKeys(ctx)
	out := []Key{}
	for _, r := range rows {
		last := datePtr(r.LastDay)
		out = append(out, Key{
			ID: r.ID, Name: r.Name, Permissions: r.Permissions, LastDay: last, Ending: r.Ending, Expired: a.past(last),
			MadeBy: r.MadeBy, MakerLeft: !r.MakerActive, CreatedAt: r.CreatedAt, LastUsedAt: r.LastUsedAt,
		})
	}
	return out, err
}

func (a *App) past(last *billing.Date) bool { return last != nil && last.Before(a.today()) }

// CreateKey makes a key. It returns the key itself, which is not kept and
// cannot be shown again.
func (a *App) CreateKey(ctx context.Context, u User, k Key) (id int64, secret string, err error) {
	if err := text(&k.Name, "a name for the key", 60); err != nil {
		return 0, "", err
	}
	if !printable(k.Name) {
		return 0, "", invalid("The name has characters in it that cannot be used.")
	}
	chosen := []string{}
	for _, p := range keyPermissions {
		// Seeing goes without saying for one that can change.
		if slices.Contains(k.Permissions, p) && !slices.Contains(k.Permissions, p+":change") {
			chosen = append(chosen, p)
		}
	}
	for _, p := range k.Permissions {
		if !slices.Contains(keyPermissions, p) {
			return 0, "", invalid("%q is not something a key can do.", p)
		}
	}
	if len(chosen) == 0 {
		return 0, "", invalid("Choose what the key can do.")
	}
	if a.past(k.LastDay) {
		return 0, "", invalid("Choose a last day that has not passed.")
	}
	secret = keyPrefix + rand.Text()
	err = a.tx(ctx, func(q *store.Queries) error {
		if err := q.LockKeys(ctx); err != nil {
			return err
		}
		if n, err := q.CountKeys(ctx); err != nil {
			return err
		} else if n >= mostKeys {
			return conflict("There can be %d keys. Delete one first.", mostKeys)
		}
		id, err = q.CreateKey(ctx, store.CreateKeyParams{
			Name: k.Name, Hash: hashSecret(secret), Ending: secret[len(secret)-4:], Permissions: chosen,
			LastDay: timePtr(k.LastDay), CreatedBy: &u.ID, CreatedAt: a.now(),
		})
		if err != nil {
			return taken(err, "There is already a key with that name.")
		}
		return a.record(ctx, q, AreaAccess, "Made the API key %s", k.Name)
	})
	return id, secret, err
}

// DeleteKey stops a key at once.
func (a *App) DeleteKey(ctx context.Context, id int64) error {
	return a.tx(ctx, func(q *store.Queries) error {
		name, err := q.DeleteKey(ctx, id)
		if err != nil {
			return missing(err, "key")
		}
		return a.record(ctx, q, AreaAccess, "Deleted the API key %s", name)
	})
}

// UseKey finds the key that a program sent, if it still works.
func (a *App) UseKey(ctx context.Context, secret string) (Key, bool, error) {
	if !strings.HasPrefix(secret, keyPrefix) {
		return Key{}, false, nil
	}
	r, err := a.q.GetKeyByHash(ctx, hashSecret(secret))
	if errors.Is(err, pgx.ErrNoRows) {
		return Key{}, false, nil
	} else if err != nil {
		return Key{}, false, err
	}
	if a.past(datePtr(r.LastDay)) {
		return Key{}, false, nil
	}
	return Key{ID: r.ID, Name: r.Name, Permissions: r.Permissions}, true, a.q.TouchKey(ctx, store.TouchKeyParams{ID: r.ID, Now: a.now()})
}

// The types below are what the API sends and takes. They are apart from those
// of the web app, so that a change to one does not change the other. Money, and
// anything about how a client pays, is in fields that are left out of a reply
// unless the key may see it.

// KeyClient is a client.
type KeyClient struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	ContactName  string `json:"contactName"`
	ContactEmail string `json:"contactEmail"`
	Address      string `json:"address"`
	Active       bool   `json:"active"`
	*KeyBilling
}

// KeyBilling is how a client is billed.
type KeyBilling struct {
	Reference    string `json:"reference"`
	InvoiceEmail string `json:"invoiceEmail"`
	PaymentDays  *int32 `json:"paymentDays"` // null for the company's usual
}

// KeyClientInput is a client to add or change. Whatever is nil stays as it is.
type KeyClientInput struct {
	Name         *string `json:"name"`
	ContactName  *string `json:"contactName"`
	ContactEmail *string `json:"contactEmail"`
	Address      *string `json:"address"`
	Active       *bool   `json:"active"`
}

func set[T any](to *T, from *T) {
	if from != nil {
		*to = *from
	}
}

func toKeyClient(k Key, c store.Client) KeyClient {
	out := KeyClient{ID: c.ID, Name: c.Name, ContactName: c.ContactName, ContactEmail: c.ContactEmail, Address: c.Address, Active: c.Active}
	if k.Can(KeyInvoices) {
		out.KeyBilling = &KeyBilling{c.Reference, c.InvoiceEmail, c.PaymentDays}
	}
	return out
}

// KeyClients lists clients.
func (a *App) KeyClients(ctx context.Context, k Key) ([]KeyClient, error) {
	rows, err := a.q.ListClients(ctx, nil)
	out := []KeyClient{}
	for _, c := range rows {
		out = append(out, toKeyClient(k, c))
	}
	return out, err
}

// KeyClient returns one client.
func (a *App) KeyClient(ctx context.Context, k Key, id int64) (KeyClient, error) {
	c, err := a.q.GetClient(ctx, id)
	return toKeyClient(k, c), missing(err, "client")
}

// KeyCreateClient adds a client.
func (a *App) KeyCreateClient(ctx context.Context, in KeyClientInput) (int64, error) {
	var c Client
	if in.Active != nil && !*in.Active {
		return 0, invalid("A new client starts active.")
	}
	in.onto(&c)
	return a.CreateClient(ctx, c)
}

func (in KeyClientInput) onto(c *Client) {
	set(&c.Name, in.Name)
	set(&c.ContactName, in.ContactName)
	set(&c.ContactEmail, in.ContactEmail)
	set(&c.Address, in.Address)
	set(&c.Active, in.Active)
}

// KeyUpdateClient changes a client. Their invoices go on to where they went
// before: a key that could redirect them could have them paid to somebody else,
// or read them. If they went nowhere, a person has to say where first. Alerts
// about hours stop until a person has looked at the new address.
func (a *App) KeyUpdateClient(ctx context.Context, id int64, in KeyClientInput) error {
	return a.changeClient(ctx, id, func(old *Client) (Client, error) {
		c := *old
		in.onto(&c)
		if strings.EqualFold(strings.TrimSpace(c.ContactEmail), old.ContactEmail) {
			return c, nil
		}
		c.AlertsPaused = true
		if old.InvoiceEmail != "" {
			return c, nil
		}
		if old.ContactEmail == "" {
			return c, conflict("This client's invoices would go to that address, and a key cannot choose that. Somebody has to enter an email address for the client in Hoursettle first.")
		}
		c.InvoiceEmail = old.ContactEmail
		return c, nil
	})
}

// KeyProject is a project.
type KeyProject struct {
	ID        int64   `json:"id"`
	Name      string  `json:"name"`
	ClientID  *int64  `json:"clientId"` // null for internal work
	Billable  bool    `json:"billable"` // whether time on it can be
	Active    bool    `json:"active"`
	PeopleIDs []int64 `json:"peopleIds"`
	*KeyAgreementRef
}

// KeyAgreementRef is what a project is billed under.
type KeyAgreementRef struct {
	AgreementID *int64 `json:"agreementId"`
}

// KeyProjectInput is a project to add or change. Whatever is left out stays as
// it is.
type KeyProjectInput struct {
	Name      *string  `json:"name"`
	ClientID  sent     `json:"clientId"`
	Active    *bool    `json:"active"`
	PeopleIDs *[]int64 `json:"peopleIds"`
}

// sent is a number that can be null, or left out.
type sent struct {
	There bool
	Value *int64
}

// UnmarshalJSON is only called if it was not left out.
func (s *sent) UnmarshalJSON(raw []byte) error {
	s.There = true
	return json.Unmarshal(raw, &s.Value)
}

// mostProjectPeople is how many people a key can put on a project at once.
const mostProjectPeople = 1000

func toKeyProject(k Key, r store.ListProjectsRow) KeyProject {
	out := KeyProject{ID: r.ID, Name: r.Name, ClientID: r.ClientID, Billable: r.AgreementID != nil, Active: r.Active, PeopleIDs: r.MemberIds}
	if k.Can(KeyInvoices) {
		out.KeyAgreementRef = &KeyAgreementRef{r.AgreementID}
	}
	return out
}

// KeyProjects lists projects.
func (a *App) KeyProjects(ctx context.Context, k Key) ([]KeyProject, error) {
	rows, err := a.q.ListProjects(ctx, store.ListProjectsParams{})
	out := []KeyProject{}
	for _, r := range rows {
		out = append(out, toKeyProject(k, r))
	}
	return out, err
}

// KeyProject returns one project.
func (a *App) KeyProject(ctx context.Context, k Key, id int64) (KeyProject, error) {
	rows, err := a.q.ListProjects(ctx, store.ListProjectsParams{})
	for _, r := range rows {
		if r.ID == id {
			return toKeyProject(k, r), nil
		}
	}
	if err == nil {
		err = pgx.ErrNoRows
	}
	return KeyProject{}, missing(err, "project")
}

// KeySaveProject adds a project, or changes one if id is not 0. What it is
// billed under stays as it is.
func (a *App) KeySaveProject(ctx context.Context, id int64, in KeyProjectInput) (int64, error) {
	err := a.tx(ctx, func(q *store.Queries) error {
		p := ProjectInput{Active: true, MemberIDs: []int64{}}
		if id != 0 {
			old, err := q.LockProject(ctx, id)
			if err != nil {
				return missing(err, "project")
			}
			p.Name, p.ClientID, p.AgreementID, p.Active = old.Name, old.ClientID, old.AgreementID, old.Active
			if p.MemberIDs, err = q.ListProjectMembers(ctx, id); err != nil {
				return err
			}
			if in.ClientID.There && old.ClientID != nil && !equalPtr(in.ClientID.Value, old.ClientID) {
				return conflict("A project cannot leave its client.")
			}
		} else if in.Active != nil && !*in.Active {
			return invalid("A new project starts active.")
		}
		set(&p.Name, in.Name)
		set(&p.Active, in.Active)
		if in.ClientID.There {
			p.ClientID = in.ClientID.Value
		}
		if in.PeopleIDs != nil {
			p.MemberIDs = slices.Compact(slices.Sorted(slices.Values(*in.PeopleIDs)))
			if len(p.MemberIDs) > mostProjectPeople {
				return invalid("A project can have up to %d people.", mostProjectPeople)
			}
			if n, err := q.CountTheseUsers(ctx, p.MemberIDs); err != nil {
				return err
			} else if int(n) != len(p.MemberIDs) {
				return missing(pgx.ErrNoRows, "person")
			}
		}
		var err error
		id, err = a.saveProject(ctx, q, id, p)
		return err
	})
	return id, err
}

// KeyPerson is somebody who logs time.
type KeyPerson struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	Active bool   `json:"active"`
}

// KeyPeople lists people's names, to say whose time is whose.
func (a *App) KeyPeople(ctx context.Context) ([]KeyPerson, error) {
	rows, err := a.q.ListUsers(ctx)
	out := []KeyPerson{}
	for _, r := range rows {
		out = append(out, KeyPerson{r.ID, r.Name, r.Active})
	}
	return out, err
}

// KeyEntry is time that was logged.
type KeyEntry struct {
	ID          int64           `json:"id"`
	PersonID    int64           `json:"personId"`
	ProjectID   int64           `json:"projectId"`
	ClientID    *int64          `json:"clientId"`
	Date        billing.Date    `json:"date"`
	CountsIn    billing.Month   `json:"countsIn"`
	Minutes     billing.Minutes `json:"minutes"`
	Description string          `json:"description"`
	Billable    bool            `json:"billable"`
	Locked      bool            `json:"locked"` // its month is closed
}

// KeyEntryInput is time to log or change. Whatever is nil stays as it is.
type KeyEntryInput struct {
	PersonID    *int64           `json:"personId"` // only for new time
	ProjectID   *int64           `json:"projectId"`
	Date        *billing.Date    `json:"date"`
	Minutes     *billing.Minutes `json:"minutes"`
	Description *string          `json:"description"`
	Billable    *bool            `json:"billable"` // if the project is, for new time
}

func (in KeyEntryInput) onto(t *TimeInput) {
	set(&t.ProjectID, in.ProjectID)
	set(&t.WorkedOn, in.Date)
	set(&t.Minutes, in.Minutes)
	set(&t.Description, in.Description)
	set(&t.Billable, in.Billable)
}

// KeyTime lists time between two dates, newest first.
func (a *App) KeyTime(ctx context.Context, f TimeFilter) ([]KeyEntry, error) {
	if f.To.Before(f.From) || f.To.After(f.From.AddDays(MostKeyDays-1)) {
		return nil, invalid("Ask for up to a year at a time.")
	}
	rows, err := a.q.ListTime(ctx, store.ListTimeParams{
		FromDate: f.From.Time(), ToDate: f.To.Time(), UserID: f.UserID, ProjectID: f.ProjectID, ClientID: f.ClientID,
	})
	out := []KeyEntry{}
	for _, r := range rows {
		out = append(out, KeyEntry{
			r.ID, r.UserID, r.ProjectID, r.ClientID, billing.DateOf(r.WorkedOn), monthOf(r.CountsIn), billing.Minutes(r.Minutes),
			r.Description, r.AgreementID != nil, r.Locked,
		})
	}
	return out, err
}

// owner is the person whose time it is. A key does only what they could.
func (a *App) owner(ctx context.Context, id int64) (User, error) {
	u, err := a.User(ctx, id)
	if err == nil && !u.Active {
		err = conflict("%s has left, so their time cannot be changed.", u.Name)
	}
	return u, err
}

// KeyLogTime logs time for somebody.
func (a *App) KeyLogTime(ctx context.Context, in KeyEntryInput) (int64, error) {
	if in.PersonID == nil || in.ProjectID == nil {
		return 0, invalid("Say whose time it is, and on which project.")
	}
	u, err := a.owner(ctx, *in.PersonID)
	if err != nil {
		return 0, err
	}
	p, err := a.q.GetProject(ctx, *in.ProjectID)
	if err != nil {
		return 0, missing(err, "project")
	}
	t := TimeInput{Billable: p.AgreementID != nil}
	in.onto(&t)
	return a.LogTime(ctx, u, t)
}

func (a *App) entryOwner(ctx context.Context, id int64) (User, error) {
	e, err := a.q.GetTime(ctx, id)
	if err != nil {
		return User{}, missing(err, "time entry")
	}
	return a.owner(ctx, e.UserID)
}

// KeyChangeTime changes an entry.
func (a *App) KeyChangeTime(ctx context.Context, id int64, in KeyEntryInput) error {
	u, err := a.entryOwner(ctx, id)
	if err != nil {
		return err
	}
	if in.PersonID != nil && *in.PersonID != u.ID {
		return invalid("Time cannot be given to somebody else. Delete it, and log it for them.")
	}
	return a.changeTime(ctx, u, id, func(old store.TimeEntry) TimeInput {
		t := TimeInput{
			ProjectID: old.ProjectID, WorkedOn: billing.DateOf(old.WorkedOn), Minutes: billing.Minutes(old.Minutes),
			Description: old.Description, Billable: old.AgreementID != nil,
		}
		in.onto(&t)
		return t
	})
}

// KeyDeleteTime deletes an entry.
func (a *App) KeyDeleteTime(ctx context.Context, id int64) error {
	u, err := a.entryOwner(ctx, id)
	if err != nil {
		return err
	}
	return a.DeleteTime(ctx, u, id)
}

// KeyAgreement is an agreement.
type KeyAgreement struct {
	ID         int64          `json:"id"`
	ClientID   int64          `json:"clientId"`
	Name       string         `json:"name"`
	Kind       string         `json:"kind"`
	Start      billing.Date   `json:"start"`
	End        *billing.Date  `json:"end"`
	LastClosed *billing.Month `json:"lastClosedMonth"`
	// InvoicedFrom is null if every month there is was invoiced here.
	InvoicedFrom *billing.Month `json:"invoicedFromMonth"`
	FixedFee     *billing.Pence `json:"fixedFeePence"`
	Terms        []KeyTerms     `json:"terms"`
	Prepaid      *KeyPrepaid    `json:"prepaid"` // null for any other kind
}

// KeyPrepaid is how prepaid hours stand today.
type KeyPrepaid struct {
	Left   billing.Minutes `json:"leftMinutes"` // below zero if over
	TopUps []KeyTopUp      `json:"topUps"`
}

// KeyTopUp is hours that were bought, unless their invoice is void.
type KeyTopUp struct {
	From      billing.Date    `json:"from"`
	Until     *billing.Date   `json:"until"` // the last day to use them
	Minutes   billing.Minutes `json:"minutes"`
	Left      billing.Minutes `json:"leftMinutes"`
	Price     billing.Pence   `json:"pricePence"`
	InvoiceID *int64          `json:"invoiceId"`
}

func (l *ledger) keyPrepaid(today billing.Date) *KeyPrepaid {
	var b Balance
	l.prepaidBalance(&b, today)
	out := &KeyPrepaid{Left: b.Allowed - b.Used, TopUps: []KeyTopUp{}}
	for _, v := range l.prepaidDetail(today).Blocks {
		if v.Invoice != nil && v.Invoice.Status == Void {
			continue
		}
		t := KeyTopUp{From: v.From, Until: v.Until, Minutes: v.Minutes, Left: v.Left, Price: v.Price}
		if v.Invoice != nil {
			t.InvoiceID = &v.Invoice.ID
		}
		out.TopUps = append(out.TopUps, t)
	}
	return out
}

// KeyTerms are an agreement's figures from a date onwards.
type KeyTerms struct {
	From        billing.Date    `json:"from"`
	MonthlyFee  billing.Pence   `json:"monthlyFeePence"`
	Allowance   billing.Minutes `json:"allowanceMinutes"`
	OverageRate billing.Pence   `json:"overageRatePence"`
}

// KeyAgreements lists agreements.
func (a *App) KeyAgreements(ctx context.Context) ([]KeyAgreement, error) {
	list, err := a.ledgers(ctx, nil)
	out := []KeyAgreement{}
	for _, l := range list {
		g := KeyAgreement{
			ID: l.row.ID, ClientID: l.row.ClientID, Name: l.row.Name, Kind: l.row.Kind, Start: billing.DateOf(l.row.StartDate),
			End: datePtr(l.row.EndDate), LastClosed: l.lastClosed, InvoicedFrom: monthPtr(l.row.InvoicedFrom), FixedFee: (*billing.Pence)(l.row.FixedFeePence), Terms: []KeyTerms{},
		}
		if l.row.Kind == Prepaid {
			g.Prepaid = l.keyPrepaid(a.today()) // and it has no terms
			out = append(out, g)
			continue
		}
		for _, t := range l.terms {
			g.Terms = append(g.Terms, KeyTerms(t))
		}
		out = append(out, g)
	}
	return out, err
}

// KeyInvoice is an invoice. A list leaves out the lines.
type KeyInvoice struct {
	ID         int64  `json:"id"`
	Number     *int32 `json:"number"` // null for a draft
	Status     string `json:"status"`
	ClientID   int64  `json:"clientId"`
	ClientName string `json:"clientName"`
	// For is what it charges for. A list leaves it out.
	For       []KeyInvoiceFor  `json:"for,omitempty"`
	IssuedOn  *billing.Date    `json:"issuedOn"`
	DueOn     *billing.Date    `json:"dueOn"`
	PaidOn    *billing.Date    `json:"paidOn"`
	Reference string           `json:"reference"`
	Lines     []KeyInvoiceLine `json:"lines,omitempty"`
	Subtotal  billing.Pence    `json:"subtotalPence"`
	TaxRate   int32            `json:"taxRateBasisPoints"`
	Tax       billing.Pence    `json:"taxPence"`
	Total     billing.Pence    `json:"totalPence"`
}

// KeyInvoiceFor is a month of an agreement, its fixed price, or a top-up.
type KeyInvoiceFor struct {
	AgreementID int64          `json:"agreementId"`
	Month       *billing.Month `json:"month"` // null for a fixed price or a top-up
	// TopUp is the prepaid hours it is for. Voiding the invoice takes them back.
	TopUp billing.Minutes `json:"topUpMinutes,omitempty"`
}

// KeyInvoiceLine is one charge before tax, or a discount, which is below zero.
type KeyInvoiceLine struct {
	Description string        `json:"description"`
	Amount      billing.Pence `json:"amountPence"`
}

// KeyInvoices lists invoices, drafts first and then newest first.
func (a *App) KeyInvoices(ctx context.Context, client *int64, status string) ([]KeyInvoice, error) {
	if status != "" && !slices.Contains([]string{Draft, Issued, Paid, Void}, status) {
		return nil, invalid("Give a status of draft, issued, paid or void.")
	}
	list, err := a.Invoices(ctx)
	out := []KeyInvoice{}
	for _, i := range list {
		if client != nil && i.ClientID != *client || status != "" && i.Status != status {
			continue
		}
		out = append(out, KeyInvoice{
			ID: i.ID, Number: i.Number, Status: i.Status, ClientID: i.ClientID, ClientName: i.ClientName,
			IssuedOn: i.IssuedOn, DueOn: i.DueOn, PaidOn: i.PaidOn, Reference: i.Reference,
			Subtotal: i.Subtotal, TaxRate: i.TaxRate, Tax: i.Tax, Total: i.Total,
		})
	}
	return out, err
}

// KeyMarkInvoice marks an invoice as issued, paid or void. If it is already,
// that is fine, so that a program can ask again after hearing nothing.
func (a *App) KeyMarkInvoice(ctx context.Context, id int64, status string) error {
	inv, err := a.q.GetInvoice(ctx, id)
	if err != nil {
		return missing(err, "invoice")
	}
	if inv.Status == status && status != Draft {
		return nil
	}
	return a.MarkInvoice(ctx, id, status)
}

// KeyInvoice returns one invoice with its lines.
func (a *App) KeyInvoice(ctx context.Context, id int64) (KeyInvoice, error) {
	r, err := a.q.GetInvoice(ctx, id)
	if err != nil {
		return KeyInvoice{}, missing(err, "invoice")
	}
	i, err := a.invoice(ctx, r)
	if err != nil {
		return KeyInvoice{}, err
	}
	block, err := a.q.BlockOfInvoice(ctx, &id)
	if err != nil && !noRows(err) {
		return KeyInvoice{}, err
	}
	out := KeyInvoice{
		ID: i.ID, Number: i.Number, Status: i.Status, ClientID: r.ClientID, ClientName: i.BuyerName,
		IssuedOn: i.IssuedOn, DueOn: i.DueOn, PaidOn: i.PaidOn, Reference: i.Reference,
		Subtotal: i.Subtotal, TaxRate: i.TaxRate, Tax: i.Tax, Total: i.Total,
	}
	for _, p := range i.Parts {
		out.For = append(out.For, KeyInvoiceFor{p.AgreementID, p.Month, billing.Minutes(block.Minutes)})
	}
	for _, l := range i.Lines {
		out.Lines = append(out.Lines, KeyInvoiceLine{l.label(), l.Amount})
	}
	return out, nil
}
