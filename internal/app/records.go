package app

import (
	"context"
	"slices"
	"strings"

	"github.com/morganzwest/hoursettle/internal/billing"
	"github.com/morganzwest/hoursettle/internal/store"
)

// Client is a company you work for.
type Client struct {
	ID           int64  `json:"id"`
	Name         string `json:"name"`
	ContactName  string `json:"contactName"`
	ContactEmail string `json:"contactEmail"`
	Address      string `json:"address"`
	Active       bool   `json:"active"`
	// Reference is their purchase order or account number, for invoices.
	Reference string `json:"reference"`
	// PaymentDays is how long they have to pay. Nil means the company's usual.
	PaymentDays *int32 `json:"paymentDays"`
	// InvoiceEmail is where invoices go. Empty means the contact.
	// RemindersPaused is about late invoices, and CombineInvoices is for one
	// invoice for everything.
	InvoiceEmail    string `json:"invoiceEmail,omitempty"`
	RemindersPaused bool   `json:"remindersPaused,omitempty"`
	CombineInvoices bool   `json:"combineInvoices,omitempty"`
	AlertsPaused    bool   `json:"alertsPaused,omitempty"` // about hours used, to the client
}

func toClient(c store.Client) Client {
	return Client{
		ID: c.ID, Name: c.Name, ContactName: c.ContactName, ContactEmail: c.ContactEmail, Address: c.Address, Active: c.Active,
		Reference: c.Reference, PaymentDays: c.PaymentDays, InvoiceEmail: c.InvoiceEmail, RemindersPaused: c.RemindersPaused,
		AlertsPaused:    c.AlertsPaused,
		CombineInvoices: c.CombineInvoices,
	}
}

// withoutBilling leaves out how they pay, for those who do not see money.
func (c *Client) withoutBilling() {
	c.Reference, c.PaymentDays, c.InvoiceEmail, c.RemindersPaused, c.CombineInvoices = "", nil, "", false, false
}

func (c *Client) check() error {
	for _, err := range []error{
		text(&c.Name, "the client's name", 100),
		optional(&c.ContactName, "the contact's name", 100),
		optional(&c.Address, "the address", 500),
		optional(&c.ContactEmail, "the contact's email", 254),
		optional(&c.Reference, "the reference", 60),
	} {
		if err != nil {
			return err
		}
	}
	if c.PaymentDays != nil && (*c.PaymentDays < 0 || *c.PaymentDays > 365) {
		return errPaymentDays
	}
	for _, email := range []*string{&c.ContactEmail, &c.InvoiceEmail} {
		if *email = strings.TrimSpace(*email); *email == "" {
			continue
		}
		if _, err := checkEmail(*email); err != nil {
			return err
		}
	}
	return nil
}

const clientTaken = "There is already a client with that name."

// CreateClient adds a client.
func (a *App) CreateClient(ctx context.Context, c Client) (int64, error) {
	if err := c.check(); err != nil {
		return 0, err
	}
	var id int64
	err := a.tx(ctx, func(q *store.Queries) error {
		var err error
		id, err = q.CreateClient(ctx, store.CreateClientParams{
			Name: c.Name, ContactName: c.ContactName, ContactEmail: c.ContactEmail, Address: c.Address,
			Reference: c.Reference, PaymentDays: c.PaymentDays, InvoiceEmail: c.InvoiceEmail, CombineInvoices: c.CombineInvoices,
		})
		if err != nil {
			return taken(err, clientTaken)
		}
		if err := a.announce(ctx, q, ClientAdded, about{Client: &id}); err != nil {
			return err
		}
		return a.record(ctx, q, AreaClients, "Added the client %s", c.Name)
	})
	return id, err
}

// UpdateClient changes a client's details. Issued invoices keep the old ones.
func (a *App) UpdateClient(ctx context.Context, c Client) error {
	return a.changeClient(ctx, c.ID, func(*Client) (Client, error) { return c, nil })
}

// changeClient works out the new details from the ones there are.
func (a *App) changeClient(ctx context.Context, id int64, change func(old *Client) (Client, error)) error {
	// What was passed until now stays out, if this would let it out.
	before, err := a.q.GetClient(ctx, id)
	if err != nil {
		return missing(err, "client")
	}
	if c, err := change(new(toClient(before))); err != nil {
		return err
	} else if err := c.check(); err != nil {
		return err
	} else if before.ContactEmail != c.ContactEmail || before.AlertsPaused != c.AlertsPaused || before.Active != c.Active {
		if err := a.catchUp(ctx, id); err != nil {
			return err
		}
	}
	return a.tx(ctx, func(q *store.Queries) error {
		old, err := q.LockClient(ctx, id)
		if err != nil {
			return missing(err, "client")
		}
		c, err := change(new(toClient(old)))
		if err != nil {
			return err
		}
		if err := c.check(); err != nil {
			return err
		}
		if err := q.UpdateClient(ctx, store.UpdateClientParams(c)); err != nil {
			return taken(err, clientTaken)
		}
		if old.RemindersPaused != c.RemindersPaused {
			verb := "Paused"
			if c.RemindersPaused {
				err = q.CancelClientReminders(ctx, c.ID)
			} else {
				verb = "Started"
				err = q.SetClientRemindersFrom(ctx, store.SetClientRemindersFromParams{ID: c.ID, RemindersFrom: a.tomorrow()})
			}
			if err != nil {
				return err
			}
			if err := a.record(ctx, q, AreaClients, "%s late payment reminders for %s", verb, c.Name); err != nil {
				return err
			}
		}
		if old.AlertsPaused != c.AlertsPaused {
			verb := "Started"
			if c.AlertsPaused {
				verb = "Paused"
				if err := q.CancelClientAlerts(ctx, c.ID); err != nil {
					return err
				}
			}
			if err := a.record(ctx, q, AreaClients, "%s alerts about hours to %s", verb, c.Name); err != nil {
				return err
			}
		}
		if old.InvoiceEmail+old.ContactEmail == "" && c.InvoiceEmail+c.ContactEmail != "" {
			// They could not be reminded before. Do not start with an old one.
			if err := q.SetClientRemindersFrom(ctx, store.SetClientRemindersFromParams{ID: c.ID, RemindersFrom: a.tomorrow()}); err != nil {
				return err
			}
		}
		if old.CombineInvoices != c.CombineInvoices {
			if err := a.record(ctx, q, AreaClients, "Turned one invoice for everything %s for %s", onOff(c.CombineInvoices), c.Name); err != nil {
				return err
			}
		}
		if old.Active != c.Active {
			verb := "Archived"
			if c.Active {
				verb = "Restored"
			}
			if err := a.record(ctx, q, AreaClients, "%s the client %s", verb, c.Name); err != nil {
				return err
			}
		}
		var what changes
		what.add(old.Name != c.Name, "name")
		what.add(old.ContactName != c.ContactName, "contact")
		what.add(old.ContactEmail != c.ContactEmail, "email")
		what.add(old.InvoiceEmail != c.InvoiceEmail, "address for invoices")
		what.add(old.Address != c.Address, "address")
		what.add(old.Reference != c.Reference, "reference")
		what.add(!equalPtr(old.PaymentDays, c.PaymentDays), "payment days")
		if len(what) > 0 || old.Active != c.Active {
			if err := a.announce(ctx, q, ClientChanged, about{Client: &c.ID}); err != nil {
				return err
			}
		}
		if len(what) == 0 {
			return nil
		}
		return a.record(ctx, q, AreaClients, "Changed the %s of the client %s", what, old.Name)
	})
}

// Project is work that time is logged against. It holds no money, because
// members can see it.
type Project struct {
	ID            int64   `json:"id"`
	Name          string  `json:"name"`
	ClientID      *int64  `json:"clientId"` // null for internal work
	ClientName    string  `json:"clientName"`
	AgreementID   *int64  `json:"agreementId"` // null means never billable
	AgreementName string  `json:"agreementName"`
	Active        bool    `json:"active"`
	MemberIDs     []int64 `json:"memberIds"`
}

func toProject(r store.ListProjectsRow) Project {
	return Project{r.ID, r.Name, r.ClientID, r.ClientName, r.AgreementID, r.AgreementName, r.Active, r.MemberIds}
}

// Projects lists the projects a user can log time to: all of them for anyone
// who runs billing, and the ones they are assigned to for everyone else.
func (a *App) Projects(ctx context.Context, u User) ([]Project, error) {
	var p store.ListProjectsParams
	if !u.Can(ScopeBilling) {
		p.MemberID = &u.ID
	}
	rows, err := a.q.ListProjects(ctx, p)
	out := []Project{}
	for _, r := range rows {
		out = append(out, toProject(r))
	}
	return out, err
}

// ProjectInput is a project to create or change. FixedPrice, for a new project
// only, agrees one price for all of it.
type ProjectInput struct {
	Name        string      `json:"name"`
	ClientID    *int64      `json:"clientId"`
	AgreementID *int64      `json:"agreementId"`
	Active      bool        `json:"active"`
	MemberIDs   []int64     `json:"memberIds"`
	FixedPrice  *FixedPrice `json:"fixedPrice"`
}

// FixedPrice is one price for a whole project.
type FixedPrice struct {
	Fee      billing.Pence    `json:"feePence"`
	Estimate *billing.Minutes `json:"estimateMinutes"`
	Start    billing.Date     `json:"start"`
}

// SaveProject creates a project, or updates it if id is not 0. Internal work
// can be attached to a client later, but a project cannot move between clients.
// Time already logged stays with the agreement it was logged under.
func (a *App) SaveProject(ctx context.Context, id int64, p ProjectInput) (int64, error) {
	err := a.tx(ctx, func(q *store.Queries) error {
		var err error
		id, err = a.saveProject(ctx, q, id, p)
		return err
	})
	return id, err
}

func (a *App) saveProject(ctx context.Context, q *store.Queries, id int64, p ProjectInput) (int64, error) {
	if err := text(&p.Name, "a name for the project", 100); err != nil {
		return 0, err
	}
	err := func() error {
		var current store.Project
		if id != 0 {
			var err error
			if current, err = q.LockProject(ctx, id); err != nil {
				return missing(err, "project")
			}
			if current.ClientID != nil {
				p.ClientID = current.ClientID
			}
		}
		if p.ClientID != nil {
			if _, err := q.GetClient(ctx, *p.ClientID); err != nil {
				return missing(err, "client")
			}
		}
		if p.FixedPrice != nil {
			if id != 0 || p.ClientID == nil || p.AgreementID != nil {
				return invalid("Only a new project for a client can have a fixed price.")
			}
			agreement, err := a.createAgreement(ctx, q, AgreementInput{
				ClientID: *p.ClientID, Name: p.Name, Kind: Fixed, Start: p.FixedPrice.Start,
				FixedFee: p.FixedPrice.Fee, Estimate: p.FixedPrice.Estimate,
			})
			if err != nil {
				return err
			}
			p.AgreementID = &agreement
		}
		var before []int64
		if p.AgreementID != nil {
			row, err := q.GetAgreement(ctx, *p.AgreementID)
			if err != nil {
				return missing(err, "agreement")
			}
			if p.ClientID == nil || row.Agreement.ClientID != *p.ClientID {
				return invalid("Choose an agreement that belongs to the project's client.")
			}
			if id != 0 && !equalPtr(current.AgreementID, p.AgreementID) {
				// Its old time can be for the ones before, which come first.
				last := *p.AgreementID
				for next, err := q.ReplacementOf(ctx, &last); !noRows(err); next, err = q.ReplacementOf(ctx, &last) {
					if err != nil {
						return err
					}
					last = next.ID
				}
				if before, err = withReplaced(ctx, q, map[int64]bool{last: true}); err != nil {
					return err
				}
				if _, err := q.LockAgreements(ctx, before); err != nil {
					return err
				}
			}
			if p.AgreementID, err = successor(ctx, q, p.AgreementID); err != nil {
				return err
			}
		}
		people := slices.Compact(slices.Sorted(slices.Values(p.MemberIDs)))
		if id != 0 {
			had, err := q.ListProjectMembers(ctx, id)
			if err != nil {
				return err
			}
			if current.Name == p.Name && current.Active == p.Active && equalPtr(current.ClientID, p.ClientID) &&
				equalPtr(current.AgreementID, p.AgreementID) && slices.Equal(had, people) {
				return nil // nothing to say
			}
		}
		var err error
		if id == 0 {
			id, err = q.CreateProject(ctx, store.CreateProjectParams{Name: p.Name, ClientID: p.ClientID, AgreementID: p.AgreementID})
		} else {
			err = q.UpdateProject(ctx, store.UpdateProjectParams{ID: id, Name: p.Name, ClientID: p.ClientID, AgreementID: p.AgreementID, Active: p.Active})
		}
		if err != nil {
			return err
		}
		if err := q.RemoveProjectMembers(ctx, store.RemoveProjectMembersParams{ProjectID: id, Keep: append([]int64{}, p.MemberIDs...)}); err != nil {
			return err
		}
		if err := q.AddProjectMembers(ctx, store.AddProjectMembersParams{ProjectID: id, UserIds: people, AddedOn: a.today().Time()}); err != nil {
			return err
		}
		summary, event := "Changed the project %s", ProjectChanged
		switch {
		case current.ID == 0:
			summary, event = "Added the project %s", ProjectAdded
		case current.Active && !p.Active:
			summary = "Archived the project %s"
		case !current.Active && p.Active:
			summary = "Restored the project %s"
		}
		if err := a.announce(ctx, q, event, about{Project: &id}); err != nil {
			return err
		}
		also := ""
		if len(before) > 0 && !slices.Contains(before, *p.AgreementID) {
			before = append(before, *p.AgreementID)
		}
		for _, id := range before {
			moved, err := a.placeOld(ctx, q, id)
			if err != nil {
				return err
			}
			also += moved
		}
		return a.record(ctx, q, AreaClients, summary+"%s", p.Name, also)
	}()
	return id, err
}

// TimeInput is time to log or change.
type TimeInput struct {
	ProjectID   int64           `json:"projectId"`
	WorkedOn    billing.Date    `json:"workedOn"`
	Minutes     billing.Minutes `json:"minutes"`
	Description string          `json:"description"`
	Billable    bool            `json:"billable"`

	// Meeting is the meeting from their calendar that new time is for, if any.
	Meeting *MeetingKey `json:"meeting"`
}

func (in *TimeInput) check() error {
	if err := text(&in.Description, "what you did", 500); err != nil {
		return err
	}
	if in.WorkedOn == (billing.Date{}) {
		return invalid("Choose a day.")
	}
	if in.Minutes < 1 || in.Minutes > 24*60 {
		return invalid("Enter a time between 1 minute and 24 hours.")
	}
	return nil
}

// TimeEntry is logged time. It holds no money, because members can see it.
type TimeEntry struct {
	ID          int64           `json:"id"`
	UserID      int64           `json:"userId"`
	UserName    string          `json:"userName"`
	ProjectID   int64           `json:"projectId"`
	ProjectName string          `json:"projectName"`
	ClientID    *int64          `json:"clientId"`
	ClientName  string          `json:"clientName"`
	Agreement   string          `json:"agreementName"`
	WorkedOn    billing.Date    `json:"workedOn"`
	CountsIn    billing.Month   `json:"countsIn"`
	Minutes     billing.Minutes `json:"minutes"`
	Description string          `json:"description"`
	Billable    bool            `json:"billable"`
	Locked      bool            `json:"locked"`
}

// TimeFilter chooses which time to list. Nil leaves that part open.
type TimeFilter struct {
	From, To    billing.Date
	UserID      *int64
	ProjectID   *int64
	ClientID    *int64
	AgreementID *int64
	TeamID      *int64 // clients this team looks after
	Billable    *bool
}

func (f TimeFilter) check() error {
	if f.To.Before(f.From) || f.To.After(f.From.AddDays(5*366)) {
		return invalid("Choose a range of up to five years.")
	}
	return nil
}

// Time lists entries between two dates, newest first. A manager can ask for
// one person's or, with nil, everyone's. A member always gets their own.
func (a *App) Time(ctx context.Context, u User, f TimeFilter) ([]TimeEntry, error) {
	if err := f.check(); err != nil {
		return nil, err
	}
	if !u.Can(ScopeBilling) {
		f.UserID = &u.ID
	}
	rows, err := a.q.ListTime(ctx, store.ListTimeParams{
		FromDate: f.From.Time(), ToDate: f.To.Time(), UserID: f.UserID, ProjectID: f.ProjectID, ClientID: f.ClientID,
		AgreementID: f.AgreementID, TeamID: f.TeamID, Billable: f.Billable,
	})
	return toEntries(rows), err
}

func toEntries(rows []store.ListTimeRow) []TimeEntry {
	out := []TimeEntry{}
	for _, r := range rows {
		out = append(out, TimeEntry{
			r.ID, r.UserID, r.UserName, r.ProjectID, r.ProjectName, r.ClientID, r.ClientName, r.AgreementName, billing.DateOf(r.WorkedOn),
			monthOf(r.CountsIn), billing.Minutes(r.Minutes), r.Description, r.AgreementID != nil, r.Locked,
		})
	}
	return out
}

// inForceOn follows an agreement back to the one that work on a date is for:
// before it began, that is the one it took over from.
func inForceOn(ctx context.Context, q *store.Queries, id *int64, on billing.Date) (*int64, error) {
	for {
		row, err := q.GetAgreement(ctx, *id)
		if err != nil {
			return nil, err
		}
		if row.Agreement.ReplacesID == nil || !on.Before(billing.DateOf(row.Agreement.StartDate)) {
			return id, nil
		}
		id = row.Agreement.ReplacesID
	}
}

// successor locks an agreement, or the last one to take over from it. New time
// is for that one, even before it starts: earlier time still finds this one.
func successor(ctx context.Context, q *store.Queries, id *int64) (*int64, error) {
	for {
		if _, err := q.LockAgreement(ctx, *id); err != nil {
			return nil, missing(err, "agreement")
		}
		next, err := q.ReplacementOf(ctx, id)
		if noRows(err) {
			return id, nil
		} else if err != nil {
			return nil, err
		}
		id = &next.ID
	}
}

var errReplacedNow = conflict("The agreement for this project has just changed. Try again.")

// place decides which agreement and month an entry belongs to. For billable
// time it locks the agreement, so the month cannot close underneath it.
func (a *App) place(ctx context.Context, q *store.Queries, agreementID *int64, in TimeInput) (*int64, billing.Month, error) {
	month := in.WorkedOn.In()
	if !in.Billable {
		return nil, month, nil
	}
	if agreementID == nil {
		return nil, month, invalid("This project has no agreement, so its time cannot be billable.")
	}
	agreementID, err := inForceOn(ctx, q, agreementID, in.WorkedOn)
	if err != nil {
		return nil, month, err
	}
	if _, err := q.LockAgreement(ctx, *agreementID); noRows(err) {
		return nil, month, errReplacedNow
	} else if err != nil {
		return nil, month, err
	}
	l, err := loadLedger(ctx, q, *agreementID)
	if err != nil {
		return nil, month, err
	}
	// Another may have taken over while this waited for the lock.
	if next, err := a.replacementIn(ctx, q, *agreementID); err != nil {
		return nil, month, err
	} else if next != nil && !in.WorkedOn.Before(next.Start) {
		return nil, month, errReplacedNow
	}
	start, end := billing.DateOf(l.row.StartDate), datePtr(l.row.EndDate)
	if in.WorkedOn.Before(start) {
		return nil, month, invalid("The agreement starts on %s. Log earlier time as not billable.", formatDate(start))
	}
	if end != nil && in.WorkedOn.After(*end) {
		return nil, month, invalid("The agreement ended on %s. Log later time as not billable.", formatDate(*end))
	}
	if m := in.WorkedOn.In(); l.closed(m) && l.agreement().Elsewhere(m) {
		// It would count in a later month, and be charged for there.
		first, open := monthOf(*l.row.InvoicedFrom), ""
		if open = formatMonth(first); l.lastClosed.After(first) {
			open = "every month from " + formatMonth(*l.lastClosed) + " back to " + open
		}
		return nil, month, conflict("%s was invoiced elsewhere, and is closed. Log this as not billable, or ask a manager to reopen %s first.", formatMonth(m), open)
	}
	if l.lastClosed != nil {
		month = billing.CountingMonth(in.WorkedOn, *l.lastClosed)
	}
	if end != nil && month.After(end.In()) {
		return nil, month, conflict("This agreement has been settled for the last time. Log this as not billable, or ask a manager to reopen its final month.")
	}
	return agreementID, month, nil
}

// project returns a project the user may log time to.
func (a *App) loggable(ctx context.Context, q *store.Queries, u User, id int64) (store.Project, error) {
	p, err := q.GetProject(ctx, id)
	if err != nil {
		return p, missing(err, "project")
	}
	if !u.Can(ScopeBilling) {
		if ok, err := q.IsProjectMember(ctx, store.IsProjectMemberParams{ProjectID: id, UserID: u.ID}); err != nil {
			return p, err
		} else if !ok {
			return p, &Error{NotFound, "That project does not exist."}
		}
	}
	return p, nil
}

// LogTime records the user's own time.
func (a *App) LogTime(ctx context.Context, u User, in TimeInput) (int64, error) {
	if err := in.check(); err != nil {
		return 0, err
	}
	var id int64
	err := a.tx(ctx, func(q *store.Queries) error {
		if _, err := q.LockPerson(ctx, u.ID); err != nil {
			return err
		}
		var err error
		if id, err = a.logTime(ctx, q, u, in); err != nil || !byKey(ctx) {
			return err
		}
		return a.record(ctx, q, AreaTime, "Logged %s for %s on %s: %s", formatMinutes(in.Minutes), u.Name, formatDate(in.WorkedOn), in.Description)
	})
	return id, err
}

// putTime adds or changes time on agreements that are locked.
func (a *App) putTime(ctx context.Context, q *store.Queries, agreements []int64, fn func() error) error {
	if byKey(ctx) {
		return a.inBulk(ctx, q, agreements, fn)
	}
	return fn()
}

// logTime is LogTime with the user locked and the input checked.
func (a *App) logTime(ctx context.Context, q *store.Queries, u User, in TimeInput) (int64, error) {
	p, err := a.loggable(ctx, q, u, in.ProjectID)
	if err != nil {
		return 0, err
	}
	if !p.Active {
		return 0, conflict("%s is archived.", p.Name)
	}
	agreement, month, err := a.place(ctx, q, p.AgreementID, in)
	if err != nil {
		return 0, err
	}
	on := []int64{}
	if agreement != nil {
		on = append(on, *agreement)
	}
	var id int64
	err = a.putTime(ctx, q, on, func() error {
		id, err = q.CreateTime(ctx, store.CreateTimeParams{
			UserID: u.ID, ProjectID: p.ID, AgreementID: agreement, WorkedOn: in.WorkedOn.Time(),
			CountsIn: month.First().Time(), Minutes: int64(in.Minutes), Description: in.Description,
		})
		return err
	})
	if err != nil {
		return 0, err
	}
	if in.Meeting != nil {
		n, err := q.PutMeeting(ctx, store.PutMeetingParams{UserID: u.ID, Meeting: in.Meeting.one[:], Series: in.Meeting.series[:], EntryID: &id})
		if err != nil {
			return 0, err
		} else if n == 0 {
			return 0, conflict("That meeting is in your week already.")
		}
	}
	return id, a.weekChanged(ctx, q, u, u.ID, in.WorkedOn)
}

// ownEntry locks the owner of an entry that the user may change.
func (a *App) ownEntry(ctx context.Context, q *store.Queries, u User, id int64) (store.TimeEntry, error) {
	owner, err := q.OwnerOfTime(ctx, id)
	if err == nil {
		_, err = q.LockPerson(ctx, owner)
	}
	if err != nil {
		return store.TimeEntry{}, missing(err, "time entry")
	}
	e, err := q.GetTime(ctx, id)
	if err != nil {
		return e, missing(err, "time entry")
	}
	if e.UserID != u.ID && !u.Can(ScopeBilling) {
		return e, &Error{NotFound, "That time entry does not exist."}
	}
	return e, nil
}

// editable locks some agreements, which are those an entry is on and may move
// to, and reads it again, as its month may have changed. That has to be open.
func (a *App) editable(ctx context.Context, q *store.Queries, id int64, agreements []int64) (store.TimeEntry, error) {
	if _, err := q.LockAgreements(ctx, agreements); err != nil {
		return store.TimeEntry{}, err
	}
	e, err := q.GetTime(ctx, id)
	if err != nil || e.AgreementID == nil {
		return e, missing(err, "time entry")
	}
	l, err := loadLedger(ctx, q, *e.AgreementID)
	if err != nil {
		return e, err
	}
	if m := monthOf(e.CountsIn); l.closed(m) {
		return e, conflict("%s is closed, so this time is locked.", formatMonth(m))
	}
	return e, nil
}

func onAgreement(e store.TimeEntry) []int64 {
	if e.AgreementID == nil {
		return []int64{}
	}
	return []int64{*e.AgreementID}
}

// ChangeTime edits an entry: a user's own, or anyone's for a manager.
func (a *App) ChangeTime(ctx context.Context, u User, id int64, in TimeInput) error {
	return a.changeTime(ctx, u, id, func(store.TimeEntry) TimeInput { return in })
}

// changeTime works out the new entry from the one there is.
func (a *App) changeTime(ctx context.Context, u User, id int64, change func(old store.TimeEntry) TimeInput) error {
	return a.tx(ctx, func(q *store.Queries) error {
		e, err := a.ownEntry(ctx, q, u, id)
		if err != nil {
			return err
		}
		in := change(e)
		if err := in.check(); err != nil {
			return err
		}
		var agreement *int64
		if e.ProjectID == in.ProjectID && e.AgreementID != nil {
			// Stay with the agreement it was logged under, even if the
			// project has since moved to another, unless that is over by then.
			agreement = e.AgreementID
			old, err := q.GetAgreement(ctx, *agreement)
			if err != nil {
				return err
			}
			if end := datePtr(old.Agreement.EndDate); end != nil && in.WorkedOn.After(*end) {
				p, err := q.GetProject(ctx, in.ProjectID)
				if err != nil {
					return err
				}
				if p.AgreementID != nil {
					agreement = p.AgreementID
				}
			}
		} else if e.ProjectID == in.ProjectID {
			// They may have left the project since, and can still correct this.
			p, err := q.GetProject(ctx, in.ProjectID)
			if err != nil {
				return err
			}
			agreement = p.AgreementID
		} else {
			p, err := a.loggable(ctx, q, u, in.ProjectID)
			if err != nil {
				return err
			}
			if !p.Active {
				return conflict("%s is archived.", p.Name)
			}
			agreement = p.AgreementID
		}
		both := onAgreement(e)
		if in.Billable && agreement != nil {
			to, err := inForceOn(ctx, q, agreement, in.WorkedOn)
			if err != nil {
				return err
			}
			both = append(both, *to)
		}
		slices.Sort(both)
		both = slices.Compact(both)
		if e, err = a.editable(ctx, q, id, both); err != nil {
			return err
		}
		agreement, month, err := a.place(ctx, q, agreement, in)
		if err != nil {
			return err
		}
		err = a.putTime(ctx, q, both, func() error {
			return q.UpdateTime(ctx, store.UpdateTimeParams{
				ID: id, ProjectID: in.ProjectID, AgreementID: agreement, WorkedOn: in.WorkedOn.Time(),
				CountsIn: month.First().Time(), Minutes: int64(in.Minutes), Description: in.Description,
			})
		})
		if err != nil {
			return err
		}
		if err := a.weekChanged(ctx, q, u, e.UserID, billing.DateOf(e.WorkedOn), in.WorkedOn); err != nil {
			return err
		}
		return a.recordTime(ctx, q, u, e, "Changed")
	})
}

// DeleteTime removes an entry: a user's own, or anyone's for a manager.
func (a *App) DeleteTime(ctx context.Context, u User, id int64) error {
	return a.tx(ctx, func(q *store.Queries) error {
		e, err := a.ownEntry(ctx, q, u, id)
		if err != nil {
			return err
		}
		if e, err = a.editable(ctx, q, id, onAgreement(e)); err != nil {
			return err
		}
		if err := q.DeleteTime(ctx, id); err != nil {
			return err
		}
		if err := a.weekChanged(ctx, q, u, e.UserID, billing.DateOf(e.WorkedOn)); err != nil {
			return err
		}
		return a.recordTime(ctx, q, u, e, "Deleted")
	})
}

// recordTime notes a change to an entry, as it was before, if it belongs to
// someone else.
func (a *App) recordTime(ctx context.Context, q *store.Queries, u User, e store.TimeEntry, verb string) error {
	if e.UserID == u.ID && !byKey(ctx) {
		return nil
	}
	owner, err := q.GetUser(ctx, e.UserID)
	if err != nil {
		return err
	}
	return a.record(ctx, q, AreaTime, "%s %s logged by %s on %s: %s", verb, formatMinutes(billing.Minutes(e.Minutes)),
		owner.Name, formatDate(billing.DateOf(e.WorkedOn)), e.Description)
}
