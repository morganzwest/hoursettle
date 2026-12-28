package app

import (
	"context"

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
}

func (c *Client) check() error {
	for _, err := range []error{
		text(&c.Name, "the client's name", 100),
		optional(&c.ContactName, "the contact's name", 100),
		optional(&c.Address, "the address", 500),
		optional(&c.ContactEmail, "the contact's email", 254),
	} {
		if err != nil {
			return err
		}
	}
	if c.ContactEmail != "" {
		_, err := checkEmail(c.ContactEmail)
		return err
	}
	return nil
}

const clientTaken = "There is already a client with that name."

// CreateClient adds a client.
func (a *App) CreateClient(ctx context.Context, c Client) (int64, error) {
	if err := c.check(); err != nil {
		return 0, err
	}
	row, err := a.q.CreateClient(ctx, store.CreateClientParams{
		Name: c.Name, ContactName: c.ContactName, ContactEmail: c.ContactEmail, Address: c.Address,
	})
	return row.ID, taken(err, clientTaken)
}

// UpdateClient changes a client's details. Issued invoices keep the old ones.
func (a *App) UpdateClient(ctx context.Context, c Client) error {
	if err := c.check(); err != nil {
		return err
	}
	n, err := a.q.UpdateClient(ctx, store.UpdateClientParams(c))
	if err == nil && n == 0 {
		return errNoClient
	}
	return taken(err, clientTaken)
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
	if err := text(&p.Name, "a name for the project", 100); err != nil {
		return 0, err
	}
	err := a.tx(ctx, func(q *store.Queries) error {
		if id != 0 {
			current, err := q.GetProject(ctx, id)
			if err != nil {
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
			agreement, err := createAgreement(ctx, q, AgreementInput{
				ClientID: *p.ClientID, Name: p.Name, Kind: Fixed, Start: p.FixedPrice.Start,
				FixedFee: p.FixedPrice.Fee, Estimate: p.FixedPrice.Estimate,
			})
			if err != nil {
				return err
			}
			p.AgreementID = &agreement
		}
		if p.AgreementID != nil {
			row, err := q.GetAgreement(ctx, *p.AgreementID)
			if err != nil {
				return missing(err, "agreement")
			}
			if p.ClientID == nil || row.Agreement.ClientID != *p.ClientID {
				return invalid("Choose an agreement that belongs to the project's client.")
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
		if err := q.ClearProjectMembers(ctx, id); err != nil {
			return err
		}
		return q.AddProjectMembers(ctx, store.AddProjectMembersParams{ProjectID: id, UserIds: p.MemberIDs})
	})
	return id, err
}

// TimeInput is time to log or change.
type TimeInput struct {
	ProjectID   int64           `json:"projectId"`
	WorkedOn    billing.Date    `json:"workedOn"`
	Minutes     billing.Minutes `json:"minutes"`
	Description string          `json:"description"`
	Billable    bool            `json:"billable"`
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
	ClientName  string          `json:"clientName"`
	WorkedOn    billing.Date    `json:"workedOn"`
	CountsIn    billing.Month   `json:"countsIn"`
	Minutes     billing.Minutes `json:"minutes"`
	Description string          `json:"description"`
	Billable    bool            `json:"billable"`
	Locked      bool            `json:"locked"`
}

// Time lists entries between two dates, newest first. A manager can ask for
// one person's or, with nil, everyone's. A member always gets their own.
func (a *App) Time(ctx context.Context, u User, from, to billing.Date, userID *int64) ([]TimeEntry, error) {
	if to.Before(from) || to.After(from.AddDays(366)) {
		return nil, invalid("Choose a range of up to a year.")
	}
	if !u.Can(ScopeBilling) {
		userID = &u.ID
	}
	rows, err := a.q.ListTime(ctx, store.ListTimeParams{FromDate: from.Time(), ToDate: to.Time(), UserID: userID})
	out := []TimeEntry{}
	for _, r := range rows {
		out = append(out, TimeEntry{
			r.ID, r.UserID, r.UserName, r.ProjectID, r.ProjectName, r.ClientName, billing.DateOf(r.WorkedOn),
			monthOf(r.CountsIn), billing.Minutes(r.Minutes), r.Description, r.AgreementID != nil, r.Locked,
		})
	}
	return out, err
}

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
	if _, err := q.LockAgreement(ctx, *agreementID); err != nil {
		return nil, month, err
	}
	l, err := loadLedger(ctx, q, *agreementID)
	if err != nil {
		return nil, month, err
	}
	start, end := billing.DateOf(l.row.StartDate), datePtr(l.row.EndDate)
	if in.WorkedOn.Before(start) {
		return nil, month, invalid("The agreement starts on %s. Log earlier time as not billable.", formatDate(start))
	}
	if end != nil && in.WorkedOn.After(*end) {
		return nil, month, invalid("The agreement ended on %s. Log later time as not billable.", formatDate(*end))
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
		p, err := a.loggable(ctx, q, u, in.ProjectID)
		if err != nil {
			return err
		}
		if !p.Active {
			return conflict("%s is archived.", p.Name)
		}
		agreement, month, err := a.place(ctx, q, p.AgreementID, in)
		if err != nil {
			return err
		}
		id, err = q.CreateTime(ctx, store.CreateTimeParams{
			UserID: u.ID, ProjectID: p.ID, AgreementID: agreement, WorkedOn: in.WorkedOn.Time(),
			CountsIn: month.First().Time(), Minutes: int64(in.Minutes), Description: in.Description,
		})
		return err
	})
	return id, err
}

// editable locks an entry the user may change, and checks its month is open.
func (a *App) editable(ctx context.Context, q *store.Queries, u User, id int64) (store.TimeEntry, error) {
	e, err := q.GetTime(ctx, id)
	if err != nil {
		return e, missing(err, "time entry")
	}
	if e.UserID != u.ID && !u.Can(ScopeBilling) {
		return e, &Error{NotFound, "That time entry does not exist."}
	}
	if e.AgreementID != nil {
		if _, err := q.LockAgreement(ctx, *e.AgreementID); err != nil {
			return e, err
		}
		l, err := loadLedger(ctx, q, *e.AgreementID)
		if err != nil {
			return e, err
		}
		if m := monthOf(e.CountsIn); l.closed(m) {
			return e, conflict("%s is closed, so this time is locked.", formatMonth(m))
		}
	}
	return e, nil
}

// ChangeTime edits an entry: a user's own, or anyone's for a manager.
func (a *App) ChangeTime(ctx context.Context, u User, id int64, in TimeInput) error {
	if err := in.check(); err != nil {
		return err
	}
	return a.tx(ctx, func(q *store.Queries) error {
		e, err := a.editable(ctx, q, u, id)
		if err != nil {
			return err
		}
		var agreement *int64
		if e.ProjectID == in.ProjectID && e.AgreementID != nil {
			// Stay with the agreement it was logged under, even if the
			// project has since moved to another.
			agreement = e.AgreementID
		} else {
			p, err := a.loggable(ctx, q, u, in.ProjectID)
			if err != nil {
				return err
			}
			agreement = p.AgreementID
		}
		agreement, month, err := a.place(ctx, q, agreement, in)
		if err != nil {
			return err
		}
		return q.UpdateTime(ctx, store.UpdateTimeParams{
			ID: id, ProjectID: in.ProjectID, AgreementID: agreement, WorkedOn: in.WorkedOn.Time(),
			CountsIn: month.First().Time(), Minutes: int64(in.Minutes), Description: in.Description,
		})
	})
}

// DeleteTime removes an entry: a user's own, or anyone's for a manager.
func (a *App) DeleteTime(ctx context.Context, u User, id int64) error {
	return a.tx(ctx, func(q *store.Queries) error {
		if _, err := a.editable(ctx, q, u, id); err != nil {
			return err
		}
		return q.DeleteTime(ctx, id)
	})
}
