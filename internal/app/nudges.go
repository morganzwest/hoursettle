package app

import (
	"context"
	"slices"
	"time"

	"github.com/morganzwest/hoursettle/internal/billing"
	"github.com/morganzwest/hoursettle/internal/store"
)

// queueNudges emails everybody who has time missing, once each, from 4 pm on a
// Friday.
func (a *App) queueNudges(ctx context.Context) error {
	today := a.today()
	if today.Time().Weekday() != time.Friday || a.now().Hour() < nudgeHour {
		return nil
	}
	s, err := a.q.GetTimeSettings(ctx)
	if err != nil || !nudgesOn(s, today) {
		return err
	}
	monday := billing.Monday(today)
	done, err := a.q.ListNudged(ctx, monday.Time())
	if err != nil {
		return err
	}
	workers, err := a.q.ListWorkers(ctx, store.ListWorkersParams{})
	if err != nil {
		return err
	}
	for _, w := range workers {
		if expects(s, w) == 0 || slices.Contains(done, w.ID) {
			continue
		}
		err := a.tx(ctx, func(q *store.Queries) error {
			person, err := q.LockPerson(ctx, w.ID)
			if err != nil {
				return err
			}
			// Whether or not they are short, so that this is settled once.
			n, err := q.AddNudge(ctx, store.AddNudgeParams{UserID: w.ID, Week: monday.Time()})
			if err != nil || n == 0 {
				return err
			}
			short, err := a.shortWeek(ctx, q, w.ID, monday)
			if err != nil || short == nil {
				return err
			}
			return a.queueWeekEmail(ctx, q, mailNudge, person, monday)
		})
		if err != nil {
			return err
		}
	}
	return a.q.DeleteOldNudges(ctx, monday.AddDays(-28).Time())
}

func nudgesOn(s store.TimeSetting, friday billing.Date) bool {
	return s.Nudges && !friday.Time().Before(s.NudgesFrom) && (s.NudgesSkip == nil || billing.DateOf(*s.NudgesSkip) != friday)
}

// nudges reports whether somebody could get an email on a Friday.
func (a *App) nudges(s store.TimeSetting, w store.ListWorkersRow, friday billing.Date) bool {
	from, ok := a.logsSince(w)
	return ok && nudgesOn(s, friday) && !friday.Time().Before(w.OwnFrom) && from.Before(billing.Monday(friday))
}

// weekEmails is how many of one kind somebody gets about one week in a day.
const weekEmails = 3

// queueWeekEmail adds an email about somebody's week, if email is on.
func (a *App) queueWeekEmail(ctx context.Context, q *store.Queries, kind string, to store.User, first billing.Date) error {
	if _, err := a.mustSend(ctx, q); err == errEmailOff {
		return nil
	} else if err != nil {
		return err
	}
	// One that is still waiting would say the same thing.
	if err := q.CancelWeekEmails(ctx, store.CancelWeekEmailsParams{Kind: kind, UserID: &to.ID, Week: new(first.Time())}); err != nil {
		return err
	}
	if n, err := q.CountWeekEmails(ctx, store.CountWeekEmailsParams{
		Lower: to.Email, Kind: kind, UserID: &to.ID, Week: new(first.Time()), Since: a.now().Add(-24 * time.Hour),
	}); err != nil || n >= weekEmails {
		return err
	}
	return q.AddWeekEmail(ctx, store.AddWeekEmailParams{Kind: kind, Recipient: to.Email, UserID: &to.ID, Week: new(first.Time()), NextAt: a.now()})
}

// shortWeek is a week with time missing.
type shortWeek struct {
	expected, logged billing.Minutes
	empty            []string // weekdays with nothing
}

// shortWeek works out what is missing from somebody's week by its Friday, or
// returns nil if they should not hear about it.
func (a *App) shortWeek(ctx context.Context, q *store.Queries, person int64, monday billing.Date) (*shortWeek, error) {
	friday := monday.AddDays(4)
	s, err := q.GetTimeSettings(ctx)
	if err != nil {
		return nil, err
	}
	w, err := a.worker(ctx, q, person)
	if err != nil || w == nil || !a.nudges(s, *w, friday) {
		return nil, err
	}
	out := &shortWeek{expected: expects(s, *w)}
	days, err := q.MinutesByDay(ctx, store.MinutesByDayParams{UserID: person, FromDay: monday.Time(), ToDay: monday.AddDays(6).Time()})
	if err != nil {
		return nil, err
	}
	worked := map[billing.Date]bool{}
	for _, d := range days {
		out.logged += billing.Minutes(d.Minutes)
		worked[billing.DateOf(d.WorkedOn)] = true
	}
	if out.logged >= out.expected {
		return nil, nil
	}
	for i := range 5 {
		if d := monday.AddDays(i); !worked[d] {
			out.empty = append(out.empty, d.Time().Weekday().String())
		}
	}
	for _, part := range billing.Stretches(monday) {
		if !part.HasWorkday() {
			continue
		}
		w, err := a.week(ctx, q, person, store.User{ID: person}, part)
		if err != nil {
			return nil, err
		}
		if needsApproval(s, w) && finished(w) {
			continue // too late to submit it
		}
		if w.Status != weekSubmitted && w.Status != weekApproved {
			return out, nil
		}
	}
	return nil, nil // they have said that this is all, or cannot any more
}

// weekEmailFits reports whether an email about a week is still true.
func (a *App) weekEmailFits(ctx context.Context, e store.Email) (bool, error) {
	first := billing.DateOf(*e.Week)
	person, err := a.q.GetUser(ctx, *e.UserID)
	if err != nil || !person.Active || person.Email != e.Recipient {
		return false, err // an old address may be somebody else's by now
	}
	if e.Kind == mailNudge {
		if a.today() != first.AddDays(4) {
			return false, nil
		}
		short, err := a.shortWeek(ctx, a.q, *e.UserID, first)
		return short != nil, err
	}
	sheet, err := a.q.GetTimesheet(ctx, store.GetTimesheetParams{UserID: *e.UserID, FirstDay: *e.Week})
	return sheet.Status == weekReturned, err
}

func (a *App) weekLink(first billing.Date) string {
	return a.url + "/week?week=" + billing.Monday(first).String()
}

func (a *App) composeNudge(ctx context.Context, e store.Email) (letter, error) {
	monday := billing.DateOf(*e.Week)
	w, err := a.shortWeek(ctx, a.q, *e.UserID, monday)
	if err != nil {
		return letter{}, err
	}
	if w == nil {
		w = &shortWeek{} // it is about to be cancelled
	}
	title := "Your week is " + formatMinutes(w.expected-w.logged) + " short"
	l := letter{
		Subject: title, Heading: title,
		Facts:  []fact{{"Logged", formatMinutes(w.logged)}, {"Expected", formatMinutes(w.expected)}},
		Button: "Open your week", Link: a.weekLink(monday),
		Foot: "If that is everything for this week, you can say so there.",
	}
	switch n := len(w.empty); {
	case n == 5:
		l.Paragraphs = []string{"Nothing is logged for this week yet."}
	case n > 0:
		l.Paragraphs = []string{"Nothing is logged for " + joinWords(w.empty) + "."}
	default:
		l.Paragraphs = []string{"Every day has some time, but there is less than usual."}
	}
	return l, nil
}

func (a *App) composeReturned(ctx context.Context, e store.Email) (letter, error) {
	first := billing.DateOf(*e.Week)
	sheet, err := a.q.GetTimesheet(ctx, store.GetTimesheetParams{UserID: *e.UserID, FirstDay: *e.Week})
	if err != nil {
		return letter{}, err
	}
	by := "Somebody"
	if sheet.DecidedBy != nil {
		person, err := a.q.GetUser(ctx, *sheet.DecidedBy)
		if err != nil {
			return letter{}, err
		}
		by = person.Name
	}
	return letter{
		Subject: "Your week of " + formatDate(first) + " was sent back", Heading: "Your week was sent back",
		Paragraphs: append([]string{by + " sent back your week of " + formatDate(first) + ":"}, paragraphs(sheet.Reason)...),
		After:      []string{"Fix the time, then submit the week again."},
		Button:     "Open the week", Link: a.weekLink(first),
	}, nil
}
