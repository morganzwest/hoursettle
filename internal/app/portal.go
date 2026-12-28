package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/morganzwest/hoursettle/internal/billing"
	"github.com/morganzwest/hoursettle/internal/store"
)

// How much of its time a client can see.
const (
	TimeHidden  = "none"
	TimeTotals  = "totals" // hours for each project
	TimeEntries = "entries"
)

// PortalView is what a client can see in the portal. Its keys are stored as
// they are written here, so a new one starts off for everybody.
type PortalView struct {
	Time         string `json:"time"`
	Descriptions bool   `json:"descriptions"` // what was done, with each entry
	People       bool   `json:"people"`       // who did it
	Unbilled     bool   `json:"unbilled"`     // include time that is not charged
	OpenMonths   bool   `json:"openMonths"`   // show time before its month is closed
	HoursLeft    bool   `json:"hoursLeft"`    // hours used and left on their agreements
	Invoices     bool   `json:"invoices"`
	Downloads    bool   `json:"downloads"` // their time as a spreadsheet
}

func (v *PortalView) check() error {
	if !slices.Contains([]string{TimeHidden, TimeTotals, TimeEntries}, v.Time) {
		return invalid("Choose how much time clients can see.")
	}
	if v.Time == TimeHidden && !v.HoursLeft && !v.Invoices {
		return invalid("Leave at least one of time, hours left or invoices for clients to see.")
	}
	return nil
}

// PortalSettings are how the portal looks and works for every client.
type PortalSettings struct {
	Enabled bool       `json:"enabled"`
	Colour  string     `json:"colour"` // like #1d4ed8, or empty for none
	Welcome string     `json:"welcome"`
	View    PortalView `json:"view"`
}

func toPortalSettings(row store.PortalSetting) (PortalSettings, error) {
	s := PortalSettings{Enabled: row.Enabled, Colour: row.Colour, Welcome: row.Welcome}
	return s, json.Unmarshal(row.View, &s.View)
}

// PortalClient is a client in the list of who has the portal.
type PortalClient struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Enabled  bool   `json:"enabled"`
	Custom   bool   `json:"custom"` // has settings of its own
	Contacts int64  `json:"contacts"`
}

// PortalPanel is the portal's settings, with who has it.
type PortalPanel struct {
	PortalSettings
	URL     string         `json:"url"`
	Clients []PortalClient `json:"clients"`
}

// PortalPanel returns everything on the portal's settings page.
func (a *App) PortalPanel(ctx context.Context) (PortalPanel, error) {
	out := PortalPanel{URL: a.url + "/portal", Clients: []PortalClient{}}
	row, err := a.q.GetPortalSettings(ctx)
	if err != nil {
		return out, err
	}
	if out.PortalSettings, err = toPortalSettings(row); err != nil {
		return out, err
	}
	clients, err := a.q.ListPortalClients(ctx)
	for _, c := range clients {
		out.Clients = append(out.Clients, PortalClient(c))
	}
	return out, err
}

var colour = regexp.MustCompile(`^#[0-9a-f]{6}$`)

// UpdatePortalSettings changes the portal for every client.
func (a *App) UpdatePortalSettings(ctx context.Context, s PortalSettings) error {
	s.Colour = strings.ToLower(strings.TrimSpace(s.Colour))
	if s.Colour != "" && !colour.MatchString(s.Colour) {
		return invalid("Enter a colour like #1d4ed8.")
	}
	if err := optional(&s.Welcome, "the welcome message", 1000); err != nil {
		return err
	}
	if err := s.View.check(); err != nil {
		return err
	}
	view, err := json.Marshal(s.View)
	if err != nil {
		return err
	}
	if err := a.catchUp(ctx); err != nil {
		return err
	}
	return a.tx(ctx, func(q *store.Queries) error {
		row, err := q.LockPortalSettings(ctx)
		if err != nil {
			return err
		}
		old, err := toPortalSettings(row)
		if err != nil {
			return err
		}
		err = q.UpdatePortalSettings(ctx, store.UpdatePortalSettingsParams{Enabled: s.Enabled, Colour: s.Colour, Welcome: s.Welcome, View: view})
		if err != nil {
			return err
		}
		if old.Enabled != s.Enabled {
			if err := a.record(ctx, q, AreaPortal, "Turned the client portal %s", onOff(s.Enabled)); err != nil {
				return err
			}
		}
		var what changes
		what.add(old.Colour != s.Colour, "colour")
		what.add(old.Welcome != s.Welcome, "welcome message")
		what.add(old.View != s.View, "what clients see")
		if len(what) == 0 {
			return nil
		}
		return a.record(ctx, q, AreaPortal, "Changed the client portal's settings: %s", what)
	})
}

// portal is how things stand for one client.
type portal struct {
	open     bool // they can use it now
	settings PortalSettings
	enabled  bool        // for this client
	own      *PortalView // nil uses the company's
	view     PortalView  // the one that applies
}

func (a *App) portal(ctx context.Context, q *store.Queries, client store.Client) (portal, error) {
	row, err := q.GetPortalSettings(ctx)
	if err != nil {
		return portal{}, err
	}
	mine, err := q.GetClientPortal(ctx, client.ID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return portal{}, err
	}
	return toPortal(row, mine, client)
}

// portals is portal for every client, without asking about each.
func (a *App) portals(ctx context.Context, q *store.Queries) (func(store.Client) (portal, error), error) {
	row, err := q.GetPortalSettings(ctx)
	if err != nil {
		return nil, err
	}
	list, err := q.ListClientPortals(ctx)
	byClient := map[int64]store.ClientPortal{}
	for _, p := range list {
		byClient[p.ClientID] = p
	}
	return func(c store.Client) (portal, error) { return toPortal(row, byClient[c.ID], c) }, err
}

func toPortal(row store.PortalSetting, mine store.ClientPortal, client store.Client) (portal, error) {
	var p portal
	var err error
	if p.settings, err = toPortalSettings(row); err != nil {
		return p, err
	}
	p.view = p.settings.View
	if p.enabled = mine.Enabled; mine.View != nil {
		if err := json.Unmarshal(mine.View, &p.own); err != nil {
			return p, err
		}
		p.view = *p.own
	}
	p.open = p.settings.Enabled && p.enabled && client.Active
	return p, nil
}

// ClientPortal is the portal for one client, for those who manage it.
type ClientPortal struct {
	CompanyOn bool        `json:"companyOn"` // the portal is on for the company
	Enabled   bool        `json:"enabled"`
	View      *PortalView `json:"view"` // null uses the company's
	Defaults  PortalView  `json:"defaults"`
	URL       string      `json:"url"`
	Contacts  []Contact   `json:"contacts"`
}

// ClientPortal returns one client's portal settings and contacts.
func (a *App) ClientPortal(ctx context.Context, clientID int64) (ClientPortal, error) {
	out := ClientPortal{URL: a.url + "/portal", Contacts: []Contact{}}
	client, err := a.q.GetClient(ctx, clientID)
	if err != nil {
		return out, missing(err, "client")
	}
	p, err := a.portal(ctx, a.q, client)
	if err != nil {
		return out, err
	}
	out.CompanyOn, out.Enabled, out.View, out.Defaults = p.settings.Enabled, p.enabled, p.own, p.settings.View
	rows, err := a.q.ListContacts(ctx, clientID)
	for _, r := range rows {
		c := toContact(r.Contact, client.Name)
		c.EmailStatus, c.EmailProblem = r.EmailStatus, r.EmailProblem
		out.Contacts = append(out.Contacts, c)
	}
	return out, err
}

// UpdateClientPortal turns the portal on or off for one client, and says what
// they can see. A nil view uses the company's.
func (a *App) UpdateClientPortal(ctx context.Context, clientID int64, enabled bool, view *PortalView) error {
	params := store.PutClientPortalParams{ClientID: clientID, Enabled: enabled}
	if view != nil {
		if err := view.check(); err != nil {
			return err
		}
		var err error
		if params.View, err = json.Marshal(view); err != nil {
			return err
		}
	}
	if err := a.catchUp(ctx, clientID); err != nil {
		return err
	}
	return a.tx(ctx, func(q *store.Queries) error {
		client, err := q.LockClient(ctx, clientID)
		if err != nil {
			return missing(err, "client")
		}
		old, err := a.portal(ctx, q, client)
		if err != nil {
			return err
		}
		if err := q.PutClientPortal(ctx, params); err != nil {
			return err
		}
		if old.enabled != enabled {
			if err := a.record(ctx, q, AreaPortal, "Turned the portal %s for %s", onOff(enabled), client.Name); err != nil {
				return err
			}
		}
		switch {
		case equalPtr(old.own, view):
			return nil
		case view == nil:
			return a.record(ctx, q, AreaPortal, "Set %s to see what every client sees in the portal", client.Name)
		default:
			return a.record(ctx, q, AreaPortal, "Changed what %s can see in the portal", client.Name)
		}
	})
}

// PortalBrand is what anyone who opens the portal sees first.
type PortalBrand struct {
	Open    bool   `json:"open"`
	Company string `json:"company,omitempty"`
	Logo    string `json:"logo,omitempty"`
	Colour  string `json:"colour,omitempty"`
}

// PortalBrand returns the company's name, logo and colour, or nothing but a
// closed door if the portal is off.
func (a *App) PortalBrand(ctx context.Context) (PortalBrand, error) {
	row, err := a.q.GetPortalSettings(ctx)
	if err != nil || !row.Enabled {
		return PortalBrand{}, err
	}
	settings, err := a.q.GetSettings(ctx)
	if err != nil {
		return PortalBrand{}, err
	}
	logo, err := a.q.LogoVersion(ctx)
	return PortalBrand{Open: true, Company: settings.CompanyName, Logo: logo, Colour: row.Colour}, err
}

// PortalHome is the portal's main page. What the client may not see is left
// out.
type PortalHome struct {
	ClientName string           `json:"clientName"`
	Welcome    string           `json:"welcome"`
	View       PortalView       `json:"view"`
	Hours      []PortalHours    `json:"hours,omitempty"`
	Months     []PortalMonth    `json:"months,omitempty"`
	Invoices   []InvoiceSummary `json:"invoices,omitempty"`
	Unpaid     billing.Pence    `json:"unpaidPence"`
	Arriving   billing.Pence    `json:"arrivingPence,omitempty"` // being paid online
	Requests   []PortalRequest  `json:"requests,omitempty"`      // for extra hours
	TaxLabel   string           `json:"taxLabel,omitempty"`      // for the price of those
	Company    string           `json:"companyName,omitempty"`   // that asks for them
}

// PortalHours is how an agreement stands.
type PortalHours struct {
	Balance
	// Through is the last month counted. Null if months still open are too.
	Through *billing.Month `json:"through"`
}

// PortalMonth is a month's hours.
type PortalMonth struct {
	Month   billing.Month   `json:"month"`
	Minutes billing.Minutes `json:"minutes"`
}

// PortalHome returns what one client sees. The same goes to staff who want to
// check it.
func (a *App) PortalHome(ctx context.Context, clientID int64) (PortalHome, error) {
	client, err := a.q.GetClient(ctx, clientID)
	if err != nil {
		return PortalHome{}, missing(err, "client")
	}
	p, err := a.portal(ctx, a.q, client)
	if err != nil {
		return PortalHome{}, err
	}
	out := PortalHome{ClientName: client.Name, Welcome: p.settings.Welcome, View: p.view}
	if out.Requests, err = a.portalRequests(ctx, clientID, p.view); err != nil {
		return out, err
	} else if len(out.Requests) > 0 {
		if out.TaxLabel, err = a.taxLabel(ctx); err != nil {
			return out, err
		}
		s, err := a.q.GetSettings(ctx)
		if err != nil {
			return out, err
		}
		out.Company = s.CompanyName
	}
	if p.view.HoursLeft {
		if out.Hours, err = a.portalHours(ctx, clientID, p.view); err != nil {
			return out, err
		}
	}
	if p.view.Time != TimeHidden {
		rows, err := a.q.PortalMonths(ctx, store.PortalMonthsParams{
			ClientID: &clientID, Unbilled: p.view.Unbilled, OpenMonths: p.view.OpenMonths, ThisMonth: a.today().In().First().Time(),
		})
		if err != nil {
			return out, err
		}
		for _, r := range rows {
			out.Months = append(out.Months, PortalMonth{monthOf(r.Month), billing.Minutes(r.Minutes)})
		}
	}
	if p.view.Invoices {
		if out.Invoices, err = a.portalInvoices(ctx, clientID); err != nil {
			return out, err
		}
		for _, i := range out.Invoices {
			if i.Arriving {
				out.Arriving += i.Total
			} else if i.Status == Issued {
				out.Unpaid += i.Total
			}
		}
	}
	return out, nil
}

func (a *App) portalHours(ctx context.Context, clientID int64, view PortalView) ([]PortalHours, error) {
	ledgers, err := a.ledgers(ctx, []int64{clientID})
	if err != nil {
		return nil, err
	}
	after := succeeded(ledgers)
	var out []PortalHours
	for _, l := range ledgers {
		today, through := a.today(), (*billing.Month)(nil)
		if !view.OpenMonths {
			// Count only what has been closed, in the window that comes next.
			// Without months to close, finished ones count.
			used := map[billing.Month]billing.Minutes{}
			last := l.lastClosed
			if next := l.nextToClose(); l.agreement().Elsewhere(next.Add(-1)) {
				// Those invoiced elsewhere are as good as closed, if they are over.
				if now := today.In(); now.Before(next) {
					next = now
				}
				last = new(next.Add(-1))
			}
			if !hasMonths(l.row.Kind) {
				m := today.In().Add(-1)
				last = &m
			}
			for m, n := range l.used {
				if last != nil && !m.After(*last) {
					used[m] = n
				}
			}
			shown := *l
			shown.used, through = used, last
			shown.days = slices.DeleteFunc(slices.Clone(l.days), func(d billing.Day) bool { return last == nil || d.Counts.After(*last) })
			// Hours that have expired since are gone, whatever was worked.
			if hasMonths(l.row.Kind) {
				if today = l.firstOpen().First(); last != nil {
					today = last.Add(1).First()
				}
			}
			l = &shown
		}
		b, ok, err := l.balance(today)
		if err != nil {
			return nil, err
		}
		// An agreement that starts later has nothing to show yet. Once one is
		// over, its prepaid hours are gone, and if another took over, that has
		// what is left.
		over := (l.row.Kind == Prepaid || after[l.row.ID]) && !l.inForce(a.today())
		if ok && !over && !billing.DateOf(l.row.StartDate).After(a.today()) {
			if through != nil {
				b.Expired = 0 // some of it may have been used in the months left out
			}
			out = append(out, PortalHours{b, through})
		}
	}
	return out, nil
}

func (a *App) portalInvoices(ctx context.Context, clientID int64) ([]InvoiceSummary, error) {
	rows, err := a.q.ListInvoices(ctx, &clientID)
	if err != nil {
		return nil, err
	}
	return a.invoiceSummaries(ctx, slices.DeleteFunc(rows, func(r store.ListInvoicesRow) bool {
		return !r.InPortal || (r.Status != Issued && r.Status != Paid)
	}))
}

// PortalEntry is one piece of work, with only what the client may see.
type PortalEntry struct {
	WorkedOn    billing.Date    `json:"workedOn"`
	Project     string          `json:"project"`
	Person      string          `json:"person,omitempty"`
	Description string          `json:"description,omitempty"`
	Minutes     billing.Minutes `json:"minutes"`
	Billable    bool            `json:"billable"`
}

// PortalTime is a client's time for one month.
type PortalTime struct {
	ClientName string          `json:"-"`
	View       PortalView      `json:"-"`
	Total      billing.Minutes `json:"totalMinutes"`
	Projects   []PortalTotal   `json:"projects"`
	People     []PortalTotal   `json:"people,omitempty"`
	Entries    []PortalEntry   `json:"entries,omitempty"`
}

// PortalTotal is the time for one project or person.
type PortalTotal struct {
	Name    string          `json:"name"`
	Minutes billing.Minutes `json:"minutes"`
}

var errNotShown = &Error{NotFound, "There is nothing at this address."}

// PortalTime returns the time that counts in a month, as a client sees it.
func (a *App) PortalTime(ctx context.Context, clientID int64, m billing.Month) (PortalTime, error) {
	client, err := a.q.GetClient(ctx, clientID)
	if err != nil {
		return PortalTime{}, missing(err, "client")
	}
	p, err := a.portal(ctx, a.q, client)
	if err != nil {
		return PortalTime{}, err
	}
	if p.view.Time == TimeHidden {
		return PortalTime{}, errNotShown
	}
	out := PortalTime{ClientName: client.Name, View: p.view}
	rows, err := a.q.PortalTime(ctx, store.PortalTimeParams{
		ClientID: &clientID, Month: m.First().Time(), Unbilled: p.view.Unbilled, OpenMonths: p.view.OpenMonths,
		ThisMonth: a.today().In().First().Time(),
	})
	if err != nil {
		return out, err
	}
	projects, people := map[string]billing.Minutes{}, map[string]billing.Minutes{}
	for _, r := range rows {
		minutes := billing.Minutes(r.Minutes)
		out.Total += minutes
		projects[r.ProjectName] += minutes
		e := PortalEntry{WorkedOn: billing.DateOf(r.WorkedOn), Project: r.ProjectName, Minutes: minutes, Billable: r.AgreementID != nil}
		if p.view.People {
			people[r.UserName] += minutes
			e.Person = r.UserName
		}
		if p.view.Descriptions {
			e.Description = r.Description
		}
		if p.view.Time == TimeEntries {
			out.Entries = append(out.Entries, e)
		}
	}
	out.Projects, out.People = portalTotals(projects), portalTotals(people)
	return out, nil
}

func portalTotals(sums map[string]billing.Minutes) []PortalTotal {
	out := []PortalTotal{}
	for name, minutes := range sums {
		out = append(out, PortalTotal{name, minutes})
	}
	slices.SortFunc(out, func(a, b PortalTotal) int {
		if a.Minutes != b.Minutes {
			return int(b.Minutes - a.Minutes)
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out
}

// shownInPortal reports whether an invoice can be in the portal at all.
func shownInPortal(r store.Invoice) bool {
	return r.InPortal && (r.Status == Issued || r.Status == Paid)
}

// PortalInvoice returns an invoice that has been issued to a client, unless it
// is hidden.
func (a *App) PortalInvoice(ctx context.Context, clientID, id int64) (Invoice, error) {
	client, err := a.q.GetClient(ctx, clientID)
	if err != nil {
		return Invoice{}, missing(err, "client")
	}
	p, err := a.portal(ctx, a.q, client)
	if err != nil {
		return Invoice{}, err
	}
	r, err := a.q.GetInvoice(ctx, id)
	if err != nil {
		return Invoice{}, missing(err, "invoice")
	}
	if !p.view.Invoices || r.ClientID != clientID || !shownInPortal(r) {
		return Invoice{}, errNoInvoice
	}
	inv, err := a.invoice(ctx, r)
	for i := range inv.Parts {
		inv.Parts[i].ID, inv.Parts[i].AgreementID = 0, 0
	}
	return inv, err
}

// Logo is the company's logo.
type Logo struct {
	Type    string
	Image   []byte
	Version string
}

// MaxLogo is the largest logo accepted, in bytes.
const MaxLogo = 1 << 20

// Logo returns the company's logo.
func (a *App) Logo(ctx context.Context) (Logo, error) {
	row, err := a.q.GetLogo(ctx)
	return Logo(row), missing(err, "logo")
}

// LogoVersion says which logo is in use, or is empty without one.
func (a *App) LogoVersion(ctx context.Context) (string, error) { return a.q.LogoVersion(ctx) }

// SetLogo changes the company's logo, or removes it if image is empty.
func (a *App) SetLogo(ctx context.Context, image []byte) error {
	if len(image) == 0 {
		return a.tx(ctx, func(q *store.Queries) error {
			if n, err := q.DeleteLogo(ctx); err != nil || n == 0 {
				return err
			}
			return a.record(ctx, q, AreaCompany, "Removed the company's logo")
		})
	}
	// The type comes from the picture itself, never from what was claimed. SVG
	// is left out because it can hold scripts.
	kind := http.DetectContentType(image)
	if !slices.Contains([]string{"image/png", "image/jpeg", "image/webp"}, kind) {
		return invalid("Choose a PNG, JPEG or WebP picture.")
	}
	if len(image) > MaxLogo {
		return invalid("Choose a picture smaller than 1 MB.")
	}
	sum := sha256.Sum256(image)
	return a.tx(ctx, func(q *store.Queries) error {
		if err := q.PutLogo(ctx, store.PutLogoParams{Type: kind, Image: image, Version: hex.EncodeToString(sum[:6])}); err != nil {
			return err
		}
		return a.record(ctx, q, AreaCompany, "Changed the company's logo")
	})
}
