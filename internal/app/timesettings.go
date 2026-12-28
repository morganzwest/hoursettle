package app

import (
	"context"
	"slices"
	"time"

	"github.com/morganzwest/hoursettle/internal/billing"
	"github.com/morganzwest/hoursettle/internal/store"
)

// TimeSettings is what a company uses to get its time logged and checked.
type TimeSettings struct {
	Approval     string           `json:"approval"`
	ApprovalFrom billing.Date     `json:"approvalFrom"` // a Monday
	WeekMinutes  *billing.Minutes `json:"weekMinutes"`  // expected of everyone on a project
	Nudges       bool             `json:"nudges"`
	// Skip is the next Friday, if no email goes then.
	Skip      *billing.Date `json:"skip"`
	Timers    bool          `json:"timers"`
	Calendars bool          `json:"calendars"`
	// People have a figure of their own. 0 is none.
	People []ExpectedHours `json:"people"`
}

// ExpectedHours is one person's own figure for a week.
type ExpectedHours struct {
	UserID  int64           `json:"userId"`
	Minutes billing.Minutes `json:"weekMinutes"`
}

// TimePanel is the time settings page.
type TimePanel struct {
	TimeSettings
	NextNudge billing.Date `json:"nextNudge"` // if there is one
	EmailOn   bool         `json:"emailOn"`
	// CalendarsBlocked says why calendars cannot be turned on.
	CalendarsBlocked string `json:"calendarsBlocked,omitempty"`
}

// nudgeHour is when emails about missing time go, on a Friday.
const nudgeHour = 16

// nextFriday is the next day that emails about missing time could go.
func (a *App) nextFriday() billing.Date {
	today := a.today()
	friday := billing.Monday(today).AddDays(4)
	if today.After(friday) || today == friday && a.now().Hour() >= nudgeHour {
		friday = friday.AddDays(7)
	}
	return friday
}

// skips returns a Friday, if it is the one to skip.
func skips(s store.TimeSetting, friday billing.Date) *billing.Date {
	if s.NudgesSkip == nil || billing.DateOf(*s.NudgesSkip) != friday {
		return nil
	}
	return &friday
}

// TimePanel returns the time settings.
func (a *App) TimePanel(ctx context.Context) (TimePanel, error) {
	s, err := a.q.GetTimeSettings(ctx)
	if err != nil {
		return TimePanel{}, err
	}
	own, err := a.q.ListExpectedHours(ctx)
	if err != nil {
		return TimePanel{}, err
	}
	next := a.nextFriday()
	out := TimePanel{TimeSettings: toTimeSettings(s, own), NextNudge: next}
	out.Skip = skips(s, next)
	if s.Approval == approvalOff {
		out.ApprovalFrom = billing.Monday(a.today())
	}
	if a.vault == nil {
		out.CalendarsBlocked = errNoKey.Message
	}
	out.EmailOn, _, err = a.EmailOn(ctx)
	return out, err
}

func toTimeSettings(s store.TimeSetting, own []store.ExpectedHour) TimeSettings {
	out := TimeSettings{
		Approval: s.Approval, ApprovalFrom: billing.DateOf(s.ApprovalFrom), Nudges: s.Nudges, Timers: s.Timers, Calendars: s.Calendars,
		People: []ExpectedHours{},
	}
	if s.WeekMinutes != nil {
		out.WeekMinutes = new(billing.Minutes(*s.WeekMinutes))
	}
	for _, p := range own {
		out.People = append(out.People, ExpectedHours{p.UserID, billing.Minutes(p.WeekMinutes)})
	}
	return out
}

func (s *TimeSettings) check() error {
	const wholeWeek = 7 * 24 * 60
	if !slices.Contains([]string{approvalOff, approvalWarn, approvalBlock}, s.Approval) {
		return invalid("Choose what happens to time that is not approved.")
	}
	if s.Approval != approvalOff && (billing.Monday(s.ApprovalFrom) != s.ApprovalFrom || s.ApprovalFrom.Year < 2000) {
		return invalid("Choose the Monday that approval starts from.")
	}
	if s.WeekMinutes != nil && (*s.WeekMinutes < 1 || *s.WeekMinutes > wholeWeek) {
		return invalid("Enter hours for a week, or leave them empty.")
	}
	seen := map[int64]bool{}
	for _, p := range s.People {
		if p.Minutes < 0 || p.Minutes > wholeWeek {
			return invalid("Enter hours for a week for each person, or 0 for none.")
		}
		if seen[p.UserID] {
			return invalid("Choose each person once.")
		}
		seen[p.UserID] = true
	}
	return nil
}

// UpdateTimeSettings changes them. An email that is newly due waits until the
// next Friday, so that turning something on never sends to everybody at once.
func (a *App) UpdateTimeSettings(ctx context.Context, in TimeSettings) error {
	if err := in.check(); err != nil {
		return err
	}
	return a.tx(ctx, func(q *store.Queries) error {
		row, err := q.LockTimeSettings(ctx)
		if err != nil {
			return err
		}
		rows, err := q.ListExpectedHours(ctx)
		if err != nil {
			return err
		}
		old := toTimeSettings(row, rows)
		if in.Calendars && !old.Calendars && a.vault == nil {
			return errNoKey
		}
		p := store.UpdateTimeSettingsParams{
			Approval: in.Approval, ApprovalFrom: in.ApprovalFrom.Time(), Nudges: in.Nudges, NudgesFrom: row.NudgesFrom,
			NudgesSkip: row.NudgesSkip, Timers: in.Timers, Calendars: in.Calendars,
		}
		if in.Approval == approvalOff {
			p.ApprovalFrom = row.ApprovalFrom
		} else if old.Approval == approvalOff || in.ApprovalFrom.After(old.ApprovalFrom) {
			// A new start. What was changed before it no longer matters.
			if err := q.ForgetLateWeeks(ctx); err != nil {
				return err
			}
		}
		if in.WeekMinutes != nil {
			p.WeekMinutes = new(int32(*in.WeekMinutes))
		}
		if in.Nudges && !old.Nudges || !equalPtr(in.WeekMinutes, old.WeekMinutes) {
			p.NudgesFrom = *a.tomorrow()
		}
		skipped := skips(row, a.nextFriday())
		if in.Skip != nil && *in.Skip != a.nextFriday() {
			in.Skip = skipped // that Friday has gone since they opened the page
		}
		if !equalPtr(in.Skip, skipped) {
			if row.NudgesSkip != nil && billing.DateOf(*row.NudgesSkip) == a.today() {
				p.NudgesFrom = *a.tomorrow() // today is still skipped
			}
			p.NudgesSkip = nil
			if in.Skip != nil {
				p.NudgesSkip = new(in.Skip.Time())
			}
		}
		if err := q.UpdateTimeSettings(ctx, p); err != nil {
			return err
		}
		if old.Calendars && !in.Calendars {
			// Nobody could remove their own any more.
			if err := q.DeleteCalendars(ctx); err != nil {
				return err
			}
			if err := q.ForgetIgnored(ctx, nil); err != nil {
				return err
			}
			a.calendars.forgetAll()
		}
		people, err := a.updateExpectedHours(ctx, q, rows, in.People)
		if err != nil {
			return err
		}

		if old.Approval != in.Approval {
			summary := map[string]string{
				approvalOff:   "Turned weekly approval off",
				approvalWarn:  "Turned weekly approval on, with a warning at month end",
				approvalBlock: "Turned weekly approval on. A month cannot be closed until its weeks are approved",
			}[in.Approval]
			if old.Approval != approvalOff && in.Approval != approvalOff {
				summary = map[string]string{
					approvalWarn:  "Changed weekly approval. A month can be closed before its weeks are approved",
					approvalBlock: "Changed weekly approval. A month cannot be closed until its weeks are approved",
				}[in.Approval]
			}
			if err := a.record(ctx, q, AreaCompany, "%s", summary); err != nil {
				return err
			}
		}
		for _, change := range []struct {
			what     string
			was, now bool
		}{{"emails about missing time", old.Nudges, in.Nudges}, {"the live timer", old.Timers, in.Timers}, {"calendar suggestions", old.Calendars, in.Calendars}} {
			if change.was != change.now {
				if err := a.record(ctx, q, AreaCompany, "Turned %s %s", change.what, onOff(change.now)); err != nil {
					return err
				}
			}
		}
		var what changes
		what.add(old.Approval != approvalOff && in.Approval != approvalOff && old.ApprovalFrom != in.ApprovalFrom, "first week to approve")
		what.add(!equalPtr(old.WeekMinutes, in.WeekMinutes) || people, "expected hours")
		what.add(!equalPtr(in.Skip, skipped), "next email about missing time")
		if len(what) == 0 {
			return nil
		}
		return a.record(ctx, q, AreaCompany, "Changed the time settings: %s", what)
	})
}

func (a *App) updateExpectedHours(ctx context.Context, q *store.Queries, old []store.ExpectedHour, people []ExpectedHours) (changed bool, err error) {
	was := map[int64]int32{}
	for _, p := range old {
		was[p.UserID] = p.WeekMinutes
	}
	for _, p := range people {
		minutes, had := was[p.UserID]
		delete(was, p.UserID)
		if had && billing.Minutes(minutes) == p.Minutes {
			continue
		}
		if _, err := q.GetUser(ctx, p.UserID); err != nil {
			return false, missing(err, "person")
		}
		changed = true
		if err := q.PutExpectedHours(ctx, store.PutExpectedHoursParams{UserID: p.UserID, WeekMinutes: int32(p.Minutes), NudgesFrom: *a.tomorrow()}); err != nil {
			return false, err
		}
	}
	for id := range was {
		changed = true
		if err := q.DeleteExpectedHours(ctx, id); err != nil {
			return false, err
		}
		if today := a.today(); today.Time().Weekday() == time.Friday {
			// As if this week's had gone, or it could go within the minute.
			if _, err := q.AddNudge(ctx, store.AddNudgeParams{UserID: id, Week: billing.Monday(today).Time()}); err != nil {
				return false, err
			}
		}
	}
	return changed, nil
}

// TimeFeatures is what the web app shows somebody.
type TimeFeatures struct {
	Approval bool `json:"approval"`
	Expected bool `json:"expected"` // they have hours to log each week
	Timer    bool `json:"timer"`
	Calendar bool `json:"calendar"`
	// Approver is whether they could approve somebody's week.
	Approver bool `json:"approver"`
}

// TimeFeatures returns what is on for a user.
func (a *App) TimeFeatures(ctx context.Context, u User) (TimeFeatures, error) {
	s, err := a.q.GetTimeSettings(ctx)
	if err != nil {
		return TimeFeatures{}, err
	}
	out := TimeFeatures{
		Approval: s.Approval != approvalOff, Calendar: s.Calendars && a.vault != nil,
		Approver: s.Approval != approvalOff && u.approves(),
	}
	w, err := a.worker(ctx, a.q, u.ID)
	if err != nil {
		return out, err
	}
	out.Expected = w != nil && expects(s, *w) > 0
	logs := u.Can(ScopeBilling) || w != nil && w.OnProject // or they have nothing to use the rest for
	out.Timer = s.Timers && logs
	if s.Calendars && !logs {
		// They can still remove one that they connected.
		if c, err := a.Calendar(ctx, u); err != nil {
			return out, err
		} else if !c.Connected {
			out.Calendar = false
		}
	}
	if !out.Timer {
		// One that was running when they were turned off can still be stopped.
		t, err := a.Timer(ctx, u)
		if err != nil {
			return out, err
		}
		out.Timer = t != nil
	}
	return out, nil
}
