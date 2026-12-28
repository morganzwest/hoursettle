package app

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/morganzwest/hoursettle/internal/billing"
	"github.com/morganzwest/hoursettle/internal/store"
)

// longTimer is when a timer has probably been forgotten.
const longTimer = 10 * time.Hour

// Timer is one that is running.
type Timer struct {
	ID        int64        `json:"id"`
	StartedOn billing.Date `json:"startedOn"` // the day its time goes on
	StartedAt time.Time    `json:"startedAt"`
	Seconds   int64        `json:"seconds"` // so far, by the server's clock
	Long      bool         `json:"long"`    // they have to say how long they worked
	TimerInput
}

// TimerInput is what a timer is for. Any of it can be left until it stops.
type TimerInput struct {
	ProjectID   *int64 `json:"projectId"`
	Description string `json:"description"`
	Billable    bool   `json:"billable"`
}

// Timer returns the user's timer, or nil if none is running.
func (a *App) Timer(ctx context.Context, u User) (*Timer, error) {
	t, err := a.q.GetTimer(ctx, u.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	ran := a.ran(t)
	return &Timer{
		t.ID, billing.DateOf(t.StartedOn), t.StartedAt, int64(ran / time.Second), ran >= longTimer,
		TimerInput{t.ProjectID, t.Description, t.Billable},
	}, nil
}

func (a *App) ran(t store.Timer) time.Duration { return max(0, a.now().Sub(t.StartedAt)) }

func (a *App) checkTimer(ctx context.Context, q *store.Queries, u User, in *TimerInput) error {
	if err := optional(&in.Description, "what you did", 500); err != nil {
		return err
	}
	if in.ProjectID == nil {
		return nil
	}
	_, err := a.loggable(ctx, q, u, *in.ProjectID)
	return err
}

// StartTimer starts one, on the date where the user is.
func (a *App) StartTimer(ctx context.Context, u User, on billing.Date, in TimerInput) error {
	if on.Before(a.today().AddDays(-1)) || on.After(a.today().AddDays(1)) {
		return invalid("Check the date on this device. It says %s.", formatDate(on))
	}
	return a.tx(ctx, func(q *store.Queries) error {
		s, err := q.GetTimeSettings(ctx)
		if err != nil {
			return err
		}
		if !s.Timers {
			return conflict("The timer is turned off.")
		}
		if err := a.checkTimer(ctx, q, u, &in); err != nil {
			return err
		}
		n, err := q.StartTimer(ctx, store.StartTimerParams{
			UserID: u.ID, StartedAt: a.now(), StartedOn: on.Time(), ProjectID: in.ProjectID, Description: in.Description, Billable: in.Billable,
		})
		if err == nil && n == 0 {
			err = conflict("Your timer is already running.")
		}
		return err
	})
}

var errTimerGone = conflict("That timer has already been stopped.")

// ChangeTimer changes what a running timer is for.
func (a *App) ChangeTimer(ctx context.Context, u User, id int64, in TimerInput) error {
	return a.tx(ctx, func(q *store.Queries) error {
		if err := a.checkTimer(ctx, q, u, &in); err != nil {
			return err
		}
		n, err := q.UpdateTimer(ctx, store.UpdateTimerParams{UserID: u.ID, ID: id, ProjectID: in.ProjectID, Description: in.Description, Billable: in.Billable})
		if err == nil && n == 0 {
			err = errTimerGone
		}
		return err
	})
}

// StopTimer logs a timer's time. Minutes is how long they worked, if that is
// not how long it ran. If the time cannot be logged, the timer keeps running.
func (a *App) StopTimer(ctx context.Context, u User, id int64, in TimerInput, minutes *billing.Minutes) (entry int64, err error) {
	err = a.tx(ctx, func(q *store.Queries) error {
		if _, err := q.LockPerson(ctx, u.ID); err != nil {
			return err
		}
		t, err := q.GetTimer(ctx, u.ID)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && t.ID != id {
			return errTimerGone
		} else if err != nil {
			return err
		}
		if in.ProjectID == nil {
			return invalid("Choose a project.")
		}
		e := TimeInput{ProjectID: *in.ProjectID, WorkedOn: billing.DateOf(t.StartedOn), Description: in.Description, Billable: in.Billable}
		ran := a.ran(t)
		switch {
		case minutes != nil:
			e.Minutes = *minutes
		case ran >= longTimer:
			return invalid("The timer has been running for %s. Say how long you worked.", formatMinutes(billing.Minutes(ran/time.Minute)))
		default:
			e.Minutes = max(1, billing.Minutes(ran.Round(time.Minute)/time.Minute))
		}
		if err := e.check(); err != nil {
			return err
		}
		if entry, err = a.logTime(ctx, q, u, e); err != nil {
			return err
		}
		n, err := q.DeleteTimer(ctx, store.DeleteTimerParams{UserID: u.ID, ID: id})
		if err == nil && n == 0 {
			err = errTimerGone // it was discarded meanwhile
		}
		return err
	})
	return entry, err
}

// DiscardTimer stops a timer without logging anything.
func (a *App) DiscardTimer(ctx context.Context, u User, id int64) error {
	n, err := a.q.DeleteTimer(ctx, store.DeleteTimerParams{UserID: u.ID, ID: id})
	if err == nil && n == 0 {
		err = errTimerGone
	}
	return err
}
