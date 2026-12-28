package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/morganzwest/hoursettle/internal/billing"
	"github.com/morganzwest/hoursettle/internal/store"
)

// How a stretch of somebody's week stands.
const (
	weekOpen      = "open"
	weekSubmitted = "submitted"
	weekApproved  = "approved"
	weekReturned  = "returned" // sent back, with a reason
)

// What happens at month end to time that nobody has approved.
const (
	approvalOff   = "off"
	approvalWarn  = "warn"
	approvalBlock = "block"
)

const (
	emptyWeeks = 5   // how far back a week with no time in it is asked for
	weeksAhead = 371 // days that a week can be submitted early
)

func needsApproval(s store.TimeSetting, w store.ListWeeksRow) bool {
	return s.Approval != approvalOff && (w.Late || !w.FirstDay.Before(s.ApprovalFrom))
}

// finished reports whether every invoice that a week's time could be on has
// been drawn up, so that approving it would change nothing.
func finished(w store.ListWeeksRow) bool { return w.Billable > 0 && w.Locked == w.Billable }

// emptied reports whether time was put in a week from before approval began,
// and taken out again.
func emptied(s store.TimeSetting, w store.ListWeeksRow) bool {
	return w.Status == weekOpen && w.Minutes == 0 && w.FirstDay.Before(s.ApprovalFrom)
}

func stretch(w store.ListWeeksRow) billing.Stretch {
	return billing.StretchOf(billing.DateOf(w.FirstDay))
}

// canApprove reports whether somebody could approve a stretch of a person's
// time. Nobody approves their own, unless nobody else can.
func (a *App) canApprove(ctx context.Context, q *store.Queries, by, person int64, s billing.Stretch) (bool, error) {
	list, err := approvers(ctx, q, person, s)
	is := func(id int64) func(store.ListApproversRow) bool {
		return func(r store.ListApproversRow) bool { return r.ID == id }
	}
	return slices.ContainsFunc(list, is(by)) && (by != person || len(list) == 1), err
}

func approvers(ctx context.Context, q *store.Queries, person int64, s billing.Stretch) ([]store.ListApproversRow, error) {
	return q.ListApprovers(ctx, store.ListApproversParams{UserID: person, FirstDay: s.First.Time(), LastDay: s.Last.Time()})
}

// weekChanged sends the weeks of some days back for approval, once the time in
// them has changed, unless whoever changed it could approve them anyway. The
// owner of the time is locked. It does this while approval is off too, or a
// change made then would pass as approved when it is turned on again.
func (a *App) weekChanged(ctx context.Context, q *store.Queries, by User, owner int64, days ...billing.Date) error {
	sheets, err := a.weeksToAsk(ctx, q, by, owner, days)
	if err != nil {
		return err
	}
	for _, sheet := range sheets {
		if err := q.PutTimesheet(ctx, store.PutTimesheetParams(sheet)); err != nil {
			return err
		}
	}
	return nil
}

// weeksToAsk returns the weeks that a change would send back, as they would
// then be.
func (a *App) weeksToAsk(ctx context.Context, q *store.Queries, by User, owner int64, days []billing.Date) ([]store.Timesheet, error) {
	if owner != by.ID && by.Can(ScopeBilling) {
		return nil, nil // whichever week it is
	}
	s, err := q.GetTimeSettings(ctx)
	if err != nil {
		return nil, err
	}
	out := []store.Timesheet{}
	done := map[billing.Stretch]bool{}
	for _, d := range days {
		part := billing.StretchOf(d)
		if done[part] {
			continue
		}
		done[part] = true
		sheet, err := q.GetTimesheet(ctx, store.GetTimesheetParams{UserID: owner, FirstDay: part.First.Time()})
		if errors.Is(err, pgx.ErrNoRows) {
			sheet = store.Timesheet{UserID: owner, FirstDay: part.First.Time(), Status: weekOpen}
		} else if err != nil {
			return nil, err
		}
		// Otherwise time could be put in an old week to get round approval. Until
		// the first week has begun, there is nothing to get round.
		late := s.Approval != approvalOff && !s.ApprovalFrom.After(a.today().Time()) && part.First.Time().Before(s.ApprovalFrom) && !sheet.Late
		if sheet.Status != weekApproved && !late {
			continue
		}
		if ok, err := a.canApprove(ctx, q, by.ID, owner, part); err != nil {
			return nil, err
		} else if ok {
			continue
		}
		if sheet.Status == weekApproved {
			sheet.Status, sheet.Changed = weekSubmitted, true
		}
		sheet.Late = sheet.Late || late
		out = append(out, sheet)
	}
	return out, nil
}

// expects is the time a person should log in a week, or 0 for none.
func expects(s store.TimeSetting, w store.ListWorkersRow) billing.Minutes {
	switch {
	case w.OwnMinutes != nil:
		return billing.Minutes(*w.OwnMinutes)
	case s.WeekMinutes != nil && w.OnProject:
		return billing.Minutes(*s.WeekMinutes)
	}
	return 0
}

// logsSince is the first day from which a person should have time in every
// week, if they should at all: when they joined, or were put on a project.
func (a *App) logsSince(w store.ListWorkersRow) (day billing.Date, ok bool) {
	day = a.dateHere(w.CreatedAt)
	if w.OwnMinutes != nil {
		return day, *w.OwnMinutes > 0
	}
	if on := billing.DateOf(w.OnSince); on.After(day) {
		day = on
	}
	return day, w.OnProject
}

// worker returns what is expected of one person, or nil if their account is off.
func (a *App) worker(ctx context.Context, q *store.Queries, id int64) (*store.ListWorkersRow, error) {
	rows, err := q.ListWorkers(ctx, store.ListWorkersParams{UserID: &id})
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return &rows[0], nil
}

func (a *App) dateHere(t time.Time) billing.Date { return billing.DateOf(t.In(a.now().Location())) }

// waitingWeeks lists the weeks that need approval and do not have it, oldest
// first: those with time in them, and recent ones that somebody who should be
// logging time has left empty. The viewer decides which count as covered. It
// can be for one person, or for those on the teams that somebody leads.
func (a *App) waitingWeeks(ctx context.Context, s store.TimeSetting, viewer int64, person, ledBy *int64) ([]store.ListWeeksRow, error) {
	if s.Approval == approvalOff {
		return nil, nil
	}
	start, err := a.q.EarliestLateWeek(ctx)
	if err != nil {
		return nil, err
	}
	if s.ApprovalFrom.Before(start) {
		start = s.ApprovalFrom
	}
	today := a.today()
	rows, err := a.q.ListWeeks(ctx, store.ListWeeksParams{
		Viewer: viewer, UserID: person, FromDay: start, ToDay: today.AddDays(weeksAhead).Time(), Waiting: true, Starts: s.ApprovalFrom, LedBy: ledBy,
	})
	if err != nil {
		return nil, err
	}
	type key struct {
		person int64
		first  billing.Date
	}
	known := map[key]bool{}
	for _, r := range rows {
		known[key{r.UserID, billing.DateOf(r.FirstDay)}] = true
	}
	rows = slices.DeleteFunc(rows, func(w store.ListWeeksRow) bool { return finished(w) || emptied(s, w) })

	since := billing.Monday(today).AddDays(-7 * emptyWeeks)
	sheets, err := a.q.ListTimesheets(ctx, store.ListTimesheetsParams{FirstDay: since.In().First().Time(), UserID: person})
	if err != nil {
		return nil, err
	}
	for _, t := range sheets {
		known[key{t.UserID, billing.DateOf(t.FirstDay)}] = true
	}
	workers, err := a.q.ListWorkers(ctx, store.ListWorkersParams{UserID: person, LedBy: ledBy})
	if err != nil {
		return nil, err
	}
	for _, w := range workers {
		from, ok := a.logsSince(w)
		if !ok {
			continue
		}
		for monday := since; !monday.After(today); monday = monday.AddDays(7) {
			for _, part := range billing.Stretches(monday) {
				if part.Last.Before(today) && part.HasWorkday() && !part.First.Time().Before(s.ApprovalFrom) &&
					!part.Last.Before(from) && !known[key{w.ID, part.First}] {
					rows = append(rows, store.ListWeeksRow{UserID: w.ID, Name: w.Name, Active: true, FirstDay: part.First.Time(), Covered: true, Status: weekOpen})
				}
			}
		}
	}
	slices.SortStableFunc(rows, func(a, b store.ListWeeksRow) int { return a.FirstDay.Compare(b.FirstDay) })
	return rows, nil
}

// week returns one stretch of a person's time, as the viewer sees it.
func (a *App) week(ctx context.Context, q *store.Queries, viewer int64, person store.User, part billing.Stretch) (store.ListWeeksRow, error) {
	rows, err := q.ListWeeks(ctx, store.ListWeeksParams{Viewer: viewer, UserID: &person.ID, FromDay: part.First.Time(), ToDay: part.Last.Time()})
	if err != nil || len(rows) > 0 {
		return append(rows, store.ListWeeksRow{})[0], err
	}
	return store.ListWeeksRow{UserID: person.ID, Name: person.Name, Active: person.Active, FirstDay: part.First.Time(), Covered: true, Status: weekOpen}, nil
}

// WeekView is what the board says about one of your weeks.
type WeekView struct {
	Approval bool             `json:"approval"`
	Parts    []WeekPart       `json:"parts"`
	Minutes  billing.Minutes  `json:"minutes"`
	Expected *billing.Minutes `json:"expectedMinutes"`
	// Nudged is whether an email will go this Friday if there is time missing.
	Nudged bool `json:"nudged"`
	// Overdue is other weeks to submit, from before this one or sent back.
	Overdue []WeekRef `json:"overdue"`
}

// WeekRef names part of a week.
type WeekRef struct {
	First  billing.Date `json:"first"`
	Last   billing.Date `json:"last"`
	Status string       `json:"status"`
}

// WeekPart is a week, or the part of it in one month.
type WeekPart struct {
	WeekRef
	Minutes billing.Minutes `json:"minutes"`
	Changed bool            `json:"changed"` // since it was approved
	Note    string          `json:"note"`
	Reason  string          `json:"reason"` // it was sent back
	By      string          `json:"by"`     // who approved it, or sent it back
	Needed  bool            `json:"needed"` // it needs approval, or has it
	Asked   bool            `json:"asked"`  // needs to be submitted, sooner or later
	Closed  bool            `json:"closed"` // its months are, so nothing is left to approve
	// Approvers are the others who can approve it, those closest to the work first.
	Approvers []string `json:"approvers"`
}

// Week describes the user's own week.
func (a *App) Week(ctx context.Context, u User, day billing.Date) (WeekView, error) {
	out := WeekView{Parts: []WeekPart{}, Overdue: []WeekRef{}}
	s, err := a.q.GetTimeSettings(ctx)
	if err != nil {
		return out, err
	}
	out.Approval = s.Approval != approvalOff
	worker, err := a.worker(ctx, a.q, u.ID)
	if err != nil {
		return out, err
	}
	for _, part := range billing.Stretches(day) {
		w, err := a.week(ctx, a.q, u.ID, store.User{ID: u.ID, Name: u.Name, Active: true}, part)
		if err != nil {
			return out, err
		}
		out.Minutes += billing.Minutes(w.Minutes)
		p := WeekPart{
			WeekRef: WeekRef{part.First, part.Last, w.Status}, Minutes: billing.Minutes(w.Minutes), Changed: w.Changed,
			Note: w.Note, Reason: w.Reason, By: w.DecidedBy, Needed: needsApproval(s, w), Closed: finished(w),
			Approvers: []string{},
		}
		if out.Approval {
			list, err := approvers(ctx, a.q, u.ID, part)
			if err != nil {
				return out, err
			}
			for _, r := range list {
				if r.ID != u.ID {
					p.Approvers = append(p.Approvers, r.Name)
				}
			}
		}
		// An empty week is asked for only from those who should have time in it.
		expected := false
		if worker != nil && part.HasWorkday() && !emptied(s, w) {
			from, ok := a.logsSince(*worker)
			expected = ok && !part.Last.Before(from)
		}
		p.Asked = p.Needed && !p.Closed && (w.Status == weekOpen && (w.Minutes > 0 || expected) || w.Status == weekReturned)
		out.Parts = append(out.Parts, p)
	}
	if worker != nil {
		if n := expects(s, *worker); n > 0 {
			out.Expected = &n
			// Only while the email is still to come.
			friday := billing.Monday(day).AddDays(4)
			out.Nudged = billing.Monday(day) == billing.Monday(a.today()) && a.nextFriday() == friday && a.nudges(s, *worker, friday)
		}
	}
	if out.Nudged {
		if out.Nudged, _, err = a.EmailOn(ctx); err != nil {
			return out, err
		}
	}
	if !out.Approval {
		return out, nil
	}
	overdue, err := a.unsubmitted(ctx, s, u)
	for _, o := range overdue {
		if billing.Monday(o.First) != billing.Monday(day) {
			out.Overdue = append(out.Overdue, o)
		}
	}
	return out, err
}

// unsubmitted lists the user's weeks that were sent back, or are over and were
// never submitted. One in two months is there once, by what was sent back if
// either was.
func (a *App) unsubmitted(ctx context.Context, s store.TimeSetting, u User) ([]WeekRef, error) {
	rows, err := a.waitingWeeks(ctx, s, u.ID, &u.ID, nil)
	out := []WeekRef{}
	for _, r := range rows {
		part := stretch(r)
		if r.Status == weekReturned || r.Status == weekOpen && part.Last.Before(billing.Monday(a.today())) {
			ref := WeekRef{part.First, part.Last, r.Status}
			if n := len(out); n == 0 || billing.Monday(out[n-1].First) != billing.Monday(part.First) {
				out = append(out, ref)
			} else if r.Status == weekReturned && out[n-1].Status != weekReturned {
				out[n-1] = ref
			}
		}
	}
	return out, err
}

// WeekInput submits a week, by the first day of each part.
type WeekInput struct {
	Weeks []billing.Date `json:"weeks"`
	Note  string         `json:"note"`
}

// SubmitWeek says that the user has logged all of their time for a week. If
// nobody else could approve it, that approves it.
func (a *App) SubmitWeek(ctx context.Context, u User, in WeekInput) error {
	if err := optional(&in.Note, "the note", 500); err != nil {
		return err
	}
	if len(in.Weeks) == 0 || len(in.Weeks) > 2 {
		return invalid("Choose a week.")
	}
	for _, d := range in.Weeks {
		if billing.StretchOf(d).First != d || d.After(a.today().AddDays(weeksAhead)) {
			return invalid("Choose a week from this year.")
		}
	}
	return a.tx(ctx, func(q *store.Queries) error {
		person, err := q.LockPerson(ctx, u.ID)
		if err != nil {
			return err
		}
		s, err := q.GetTimeSettings(ctx)
		if err != nil {
			return err
		}
		now := a.now()
		for _, d := range in.Weeks {
			part := billing.StretchOf(d)
			w, err := a.week(ctx, q, u.ID, person, part)
			if err != nil {
				return err
			}
			if !needsApproval(s, w) && d.Before(a.today().AddDays(-weeksAhead)) {
				return invalid("Choose a week from this year.")
			}
			if w.Status == weekApproved {
				continue // the other half of the week is what they mean
			}
			if needsApproval(s, w) && finished(w) {
				return conflict("%s is closed, so there is nothing to submit.", formatMonth(d.In()))
			}
			p := store.PutTimesheetParams{
				UserID: u.ID, FirstDay: d.Time(), Status: weekSubmitted, Changed: w.Changed, Late: w.Late, Note: in.Note, SubmittedAt: &now,
			}
			if needsApproval(s, w) {
				if ok, err := a.canApprove(ctx, q, u.ID, u.ID, part); err != nil {
					return err
				} else if ok {
					p.Status, p.Changed, p.DecidedBy, p.DecidedAt = weekApproved, false, &u.ID, &now
				}
			}
			if err := q.PutTimesheet(ctx, p); err != nil {
				return err
			}
		}
		return nil
	})
}

// Approvals is the weeks that somebody can approve.
type Approvals struct {
	Submitted []ApprovalWeek `json:"submitted"`
	// Missing is weeks that are over and not submitted, or were sent back.
	Missing []ApprovalWeek `json:"missing"`
	// Beyond counts weeks with time in them for clients that this lead does
	// not see, which a manager approves.
	Beyond int `json:"beyond"`
	// Approved is what was approved lately, in case one was a mistake.
	Approved []PersonWeek `json:"approved"`
}

// approvedLately is for how many days an approved week is easy to find again.
const approvedLately = 14

// ApprovalWeek is one person's week.
type ApprovalWeek struct {
	WeekRef
	UserID      int64           `json:"userId"`
	UserName    string          `json:"userName"`
	Active      bool            `json:"active"`
	Minutes     billing.Minutes `json:"minutes"`
	Billable    billing.Minutes `json:"billableMinutes"`
	Locked      billing.Minutes `json:"lockedMinutes"` // in months already closed
	Changed     bool            `json:"changed"`
	Note        string          `json:"note"`
	Reason      string          `json:"reason"`
	SubmittedAt *time.Time      `json:"submittedAt"`
	Over        bool            `json:"over"`
	// Version is what they approve. It changes with the time, and with what
	// anybody has decided.
	Version string `json:"version"`
	// Expected is for the whole week, so it is left out for part of one.
	Expected *billing.Minutes `json:"expectedMinutes"`
}

func (a *App) approvalWeek(w store.ListWeeksRow, expected map[int64]billing.Minutes) ApprovalWeek {
	part := stretch(w)
	out := ApprovalWeek{
		WeekRef: WeekRef{part.First, part.Last, w.Status}, UserID: w.UserID, UserName: w.Name, Active: w.Active,
		Minutes: billing.Minutes(w.Minutes), Billable: billing.Minutes(w.Billable), Locked: billing.Minutes(w.Locked),
		Changed: w.Changed, Note: w.Note, Reason: w.Reason, SubmittedAt: w.SubmittedAt, Over: part.Last.Before(a.today()), Version: version(w),
	}
	if n := expected[w.UserID]; n > 0 && len(billing.Stretches(part.First)) == 1 {
		out.Expected = &n
	}
	return out
}

func version(w store.ListWeeksRow) string {
	at := int64(0)
	if w.SubmittedAt != nil {
		at = w.SubmittedAt.UnixMicro()
	}
	return fmt.Sprintf("%s-%d-%s", w.Status, at, w.Version)
}

func (u User) approves() bool {
	return u.Can(ScopeBilling) || slices.ContainsFunc(u.Teams, func(m Membership) bool { return m.Lead })
}

// Approvals lists the weeks that the user can approve, oldest first, and those
// that were approved lately, newest first. A lead sees only what they approved.
func (a *App) Approvals(ctx context.Context, u User) (Approvals, error) {
	s, err := a.q.GetTimeSettings(ctx)
	if err != nil {
		return Approvals{}, err
	}
	out, err := a.toApprove(ctx, s, u)
	if err != nil || !u.approves() || s.Approval == approvalOff {
		return out, err
	}
	rows, err := a.q.ListApprovedLately(ctx, store.ListApprovedLatelyParams{
		Since: new(a.now().AddDate(0, 0, -approvedLately)), Starts: s.ApprovalFrom, Viewer: u.ID, Anybody: u.Can(ScopeBilling),
	})
	for _, r := range rows {
		out.Approved = append(out.Approved, personWeek(r.UserID, r.Name, r.FirstDay, weekApproved))
	}
	return out, err
}

func (a *App) toApprove(ctx context.Context, s store.TimeSetting, u User) (Approvals, error) {
	out := Approvals{Submitted: []ApprovalWeek{}, Missing: []ApprovalWeek{}, Approved: []PersonWeek{}}
	if !u.approves() {
		return out, nil
	}
	var ledBy *int64
	if !u.Can(ScopeBilling) {
		ledBy = &u.ID
	}
	rows, err := a.waitingWeeks(ctx, s, u.ID, nil, ledBy)
	if err != nil {
		return out, err
	}
	workers, err := a.q.ListWorkers(ctx, store.ListWorkersParams{})
	if err != nil {
		return out, err
	}
	expected := map[int64]billing.Minutes{}
	for _, w := range workers {
		expected[w.ID] = expects(s, w)
	}
	for _, r := range rows {
		if r.UserID == u.ID {
			if r.Status != weekSubmitted {
				continue
			}
			if ok, err := a.canApprove(ctx, a.q, u.ID, u.ID, stretch(r)); err != nil {
				return out, err
			} else if !ok {
				continue
			}
		}
		w := a.approvalWeek(r, expected)
		switch {
		case ledBy != nil && !r.Covered:
			if r.Status == weekSubmitted {
				out.Beyond++
			}
		case r.Status == weekSubmitted:
			out.Submitted = append(out.Submitted, w)
		case w.Over || r.Status == weekReturned:
			out.Missing = append(out.Missing, w)
		}
	}
	return out, nil
}

// Todo is how many weeks wait for the user: their own to submit, and other
// people's to approve.
type Todo struct {
	Mine      int `json:"mine"`
	Approvals int `json:"approvals"`
}

// Todo counts what the menu shows.
func (a *App) Todo(ctx context.Context, u User) (Todo, error) {
	var out Todo
	s, err := a.q.GetTimeSettings(ctx)
	if err != nil || s.Approval == approvalOff {
		return out, err
	}
	mine, err := a.unsubmitted(ctx, s, u)
	if err != nil {
		return out, err
	}
	list, err := a.toApprove(ctx, s, u)
	return Todo{len(mine), len(list.Submitted)}, err
}

// ApprovalDetail is a week with the time in it.
type ApprovalDetail struct {
	ApprovalWeek
	Time []TimeEntry `json:"time"`
}

var (
	errWeekMoved = conflict("This week has changed since you opened it. Check it, then decide.")
	// The same whether it is out of their reach or there is no such person.
	errNotApprover = &Error{NotFound, "That is not a week you can approve."}
	errNoWeek      = invalid("Choose a week.")
)

// ApprovalDetail returns one week to somebody who can approve it.
func (a *App) ApprovalDetail(ctx context.Context, u User, person int64, first billing.Date) (ApprovalDetail, error) {
	out := ApprovalDetail{}
	part := billing.StretchOf(first)
	if part.First != first {
		return out, errNoWeek
	}
	// All from one moment, so that the version is of the time shown.
	err := a.view(ctx, func(q *store.Queries) error {
		if ok, err := a.canApprove(ctx, q, u.ID, person, part); err != nil {
			return err
		} else if !ok {
			return errNotApprover
		}
		row, err := q.GetUser(ctx, person)
		if err != nil {
			return missing(err, "person")
		}
		w, err := a.week(ctx, q, u.ID, row, part)
		if err != nil {
			return err
		}
		expected := map[int64]billing.Minutes{}
		s, err := q.GetTimeSettings(ctx)
		if err != nil {
			return err
		}
		if !needsApproval(s, w) {
			return errNotApprover // or a lead could read any week there ever was
		}
		if worker, err := a.worker(ctx, q, person); err != nil {
			return err
		} else if worker != nil {
			expected[person] = expects(s, *worker)
		}
		rows, err := q.ListTime(ctx, store.ListTimeParams{FromDate: part.First.Time(), ToDate: part.Last.Time(), UserID: &person})
		out = ApprovalDetail{a.approvalWeek(w, expected), toEntries(rows)}
		return err
	})
	return out, err
}

// Decision approves a week or sends it back.
type Decision struct {
	UserID  int64        `json:"userId"`
	First   billing.Date `json:"first"`
	Version string       `json:"version"`
	Reason  string       `json:"reason"`
}

// decide locks a person's week for somebody who can approve it.
func (a *App) decide(ctx context.Context, u User, d Decision, fn func(*store.Queries, store.User, store.ListWeeksRow, *store.PutTimesheetParams) error) error {
	part := billing.StretchOf(d.First)
	if part.First != d.First {
		return errNoWeek
	}
	return a.tx(ctx, func(q *store.Queries) error {
		person, err := q.LockPerson(ctx, d.UserID)
		if errors.Is(err, pgx.ErrNoRows) {
			return errNotApprover
		} else if err != nil {
			return err
		}
		if ok, err := a.canApprove(ctx, q, u.ID, person.ID, part); err != nil {
			return err
		} else if !ok {
			return errNotApprover
		}
		// So that no month closes on this week while it is decided.
		if _, err := q.LockAgreementsOfWeek(ctx, store.LockAgreementsOfWeekParams{UserID: person.ID, FirstDay: part.First.Time(), LastDay: part.Last.Time()}); err != nil {
			return err
		}
		s, err := q.GetTimeSettings(ctx)
		if err != nil {
			return err
		}
		w, err := a.week(ctx, q, u.ID, person, part)
		if err != nil {
			return err
		}
		switch {
		case s.Approval == approvalOff:
			return conflict("Approving weeks is turned off.")
		case !needsApproval(s, w):
			return conflict("This week is from before approval began.")
		case finished(w):
			return conflict("The months this time counts in are closed, so there is nothing left to approve.")
		case version(w) != d.Version:
			return errWeekMoved
		}
		now := a.now()
		p := store.PutTimesheetParams{
			UserID: person.ID, FirstDay: w.FirstDay, Status: w.Status, Changed: w.Changed, Late: w.Late, Note: w.Note,
			SubmittedAt: w.SubmittedAt, DecidedBy: &u.ID, DecidedAt: &now,
		}
		if err := fn(q, person, w, &p); err != nil {
			return err
		}
		return q.PutTimesheet(ctx, p)
	})
}

// ApproveWeek approves a week as the approver saw it. One that is over can be
// approved without being submitted, for a person who is not there to do it.
func (a *App) ApproveWeek(ctx context.Context, u User, d Decision) error {
	return a.decide(ctx, u, d, func(q *store.Queries, person store.User, w store.ListWeeksRow, p *store.PutTimesheetParams) error {
		if w.Status == weekApproved {
			return conflict("This week is already approved.")
		}
		p.Status, p.Changed = weekApproved, false
		if w.Status == weekSubmitted {
			return nil
		}
		if !stretch(w).Last.Before(a.today()) {
			return conflict("%s has not submitted this week, and it is not over yet.", person.Name)
		}
		return a.record(ctx, q, AreaTime, "Approved the week of %s for %s, who had not submitted it", formatDate(stretch(w).First), person.Name)
	})
}

// ReturnWeek sends a week back, with a reason. It can be one that was approved
// by mistake, as long as its months are open.
func (a *App) ReturnWeek(ctx context.Context, u User, d Decision) error {
	if err := text(&d.Reason, "a reason, so that they know what to fix", 500); err != nil {
		return err
	}
	if !printable(d.Reason) {
		return errUnprintable
	}
	err := a.decide(ctx, u, d, func(q *store.Queries, person store.User, w store.ListWeeksRow, p *store.PutTimesheetParams) error {
		if w.Status != weekSubmitted && w.Status != weekApproved {
			return conflict("Only a week that was submitted can be sent back.")
		}
		p.Status, p.Reason = weekReturned, d.Reason
		if err := a.record(ctx, q, AreaTime, "Sent back the week of %s to %s: %s", formatDate(d.First), person.Name, d.Reason); err != nil {
			return err
		}
		if !person.Active || person.ID == u.ID {
			return nil
		}
		return a.queueWeekEmail(ctx, q, mailReturned, person, d.First)
	})
	if err == nil {
		a.wake()
	}
	return err
}

// PersonWeek names a week, and whose it is.
type PersonWeek struct {
	WeekRef
	UserID   int64  `json:"userId"`
	UserName string `json:"userName"`
}

func personWeek(person int64, name string, first time.Time, status string) PersonWeek {
	part := billing.StretchOf(billing.DateOf(first))
	return PersonWeek{WeekRef{part.First, part.Last, status}, person, name}
}

// unapproved lists the weeks with time in some of an agreement's months that
// nobody has approved, and whether that stops the last of them from closing.
func (a *App) unapproved(ctx context.Context, q *store.Queries, agreement int64, first, last billing.Month) ([]PersonWeek, bool, error) {
	out := []PersonWeek{}
	s, err := q.GetTimeSettings(ctx)
	if err != nil || s.Approval == approvalOff {
		return out, false, err
	}
	rows, err := q.ListUnapproved(ctx, store.ListUnapprovedParams{AgreementID: &agreement, FirstMonth: first.First().Time(), LastMonth: last.First().Time(), Starts: s.ApprovalFrom})
	for _, r := range rows {
		out = append(out, personWeek(r.UserID, r.Name, r.FirstDay, r.Status))
	}
	return out, s.Approval == approvalBlock && len(out) > 0, err
}

// checkMonths adds what approval has to say about months to close.
func (a *App) checkMonths(ctx context.Context, items []MonthEndItem) error {
	s, err := a.q.GetTimeSettings(ctx)
	if err != nil || s.Approval == approvalOff {
		return err
	}
	var ask store.ListUnsubmittedParams
	byAgreement := map[int64]*MonthEndItem{}
	for i := range items {
		item := &items[i]
		if item.Unapproved, item.Blocked, err = a.unapproved(ctx, a.q, item.Agreement.ID, item.settlesFrom, item.Month); err != nil {
			return err
		}
		first, last := item.settlesFrom.First().Time(), item.Month.Last().Time()
		for _, start := range []time.Time{item.Agreement.Start.Time(), s.ApprovalFrom} {
			if start.After(first) {
				first = start
			}
		}
		for _, end := range []*billing.Date{item.Agreement.End, new(a.today())} {
			if end != nil && end.Time().Before(last) {
				last = end.Time()
			}
		}
		if first.After(last) {
			continue
		}
		byAgreement[item.Agreement.ID] = item
		ask.AgreementIds, ask.FirstDays, ask.LastDays = append(ask.AgreementIds, item.Agreement.ID), append(ask.FirstDays, first), append(ask.LastDays, last)
	}
	if len(ask.AgreementIds) == 0 {
		return nil
	}
	rows, err := a.q.ListUnsubmitted(ctx, ask) // all at once, as it is slow to ask for each
	for _, r := range rows {
		item, w := byAgreement[r.AgreementID], personWeek(r.ID, r.Name, r.FirstDay, r.Status)
		if !slices.ContainsFunc(item.Unapproved, func(u PersonWeek) bool { return u.UserID == w.UserID && u.First == w.First }) {
			item.Unsubmitted = append(item.Unsubmitted, w)
		}
	}
	return err
}

func weeksAre(n int) string {
	return plural(n, "week") + cmp.Or(map[int]string{1: " is"}[n], " are")
}

// view runs fn against one unchanging view of the database.
func (a *App) view(ctx context.Context, fn func(*store.Queries) error) error {
	return pgx.BeginTxFunc(ctx, a.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly},
		func(tx pgx.Tx) error { return fn(a.q.WithTx(tx)) })
}
