// Package app holds what Hoursettle does: accounts, agreements, time, closing
// months and invoices. It knows nothing about HTTP.
package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/morganzwest/hoursettle/internal/billing"
	"github.com/morganzwest/hoursettle/internal/store"
)

// App runs Hoursettle against a database.
type App struct {
	pool *pgxpool.Pool
	q    *store.Queries
	now  func() time.Time
}

// New returns an App. now supplies the current time, so tests can set it.
func New(pool *pgxpool.Pool, now func() time.Time) *App {
	return &App{pool: pool, q: store.New(pool), now: now}
}

func (a *App) today() billing.Date { return billing.DateOf(a.now()) }

// tx runs fn in a transaction, committing only if it succeeds.
func (a *App) tx(ctx context.Context, fn func(*store.Queries) error) error {
	return pgx.BeginFunc(ctx, a.pool, func(tx pgx.Tx) error { return fn(a.q.WithTx(tx)) })
}

// Ready reports whether the database can be reached.
func (a *App) Ready(ctx context.Context) error { return a.pool.Ping(ctx) }

// Reason groups the errors a person can act on.
type Reason int

const (
	// Invalid means the request itself needs correcting.
	Invalid Reason = iota
	// NotFound means the thing asked for does not exist, or is not theirs to see.
	NotFound
	// Conflict means the request does not fit how things stand now.
	Conflict
)

// Error is a problem worth showing to the person who caused it. Any other
// error is a fault in Hoursettle.
type Error struct {
	Reason  Reason
	Message string
}

func (e *Error) Error() string { return e.Message }

func invalid(format string, args ...any) error {
	return &Error{Invalid, fmt.Sprintf(format, args...)}
}

func conflict(format string, args ...any) error {
	return &Error{Conflict, fmt.Sprintf(format, args...)}
}

// missing turns "no rows" into a NotFound error naming what was missing.
func missing(err error, what string) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return &Error{NotFound, "That " + what + " does not exist."}
	}
	return err
}

// taken turns a broken uniqueness rule into a Conflict error.
func taken(err error, message string) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return &Error{Conflict, message}
	}
	return err
}

// text trims a required value and checks its length.
func text(value *string, what string, limit int) error {
	*value = strings.TrimSpace(*value)
	if *value == "" {
		return invalid("Enter %s.", what)
	}
	return optional(value, what, limit)
}

func optional(value *string, what string, limit int) error {
	*value = strings.TrimSpace(*value)
	if utf8.RuneCountInString(*value) > limit {
		return invalid("Shorten %s to %d characters or fewer.", what, limit)
	}
	return nil
}

func monthOf(t time.Time) billing.Month { return billing.DateOf(t).In() }

func datePtr(t *time.Time) *billing.Date {
	if t == nil {
		return nil
	}
	d := billing.DateOf(*t)
	return &d
}

func timePtr(d *billing.Date) *time.Time {
	if d == nil {
		return nil
	}
	t := d.Time()
	return &t
}

// formatDate writes a date as 31 March 2026.
func formatDate(d billing.Date) string { return d.Time().Format("2 January 2006") }

// formatMonth writes a month as March 2026.
func formatMonth(m billing.Month) string { return m.First().Time().Format("January 2006") }

// formatMinutes writes a length of time as 2 hours 30 minutes.
func formatMinutes(m billing.Minutes) string {
	count := func(n billing.Minutes, unit string) string {
		if n == 1 {
			return "1 " + unit
		}
		return fmt.Sprintf("%d %ss", n, unit)
	}
	switch hours, minutes := m/60, m%60; {
	case hours == 0:
		return count(minutes, "minute")
	case minutes == 0:
		return count(hours, "hour")
	default:
		return count(hours, "hour") + " " + count(minutes, "minute")
	}
}

func formatPence(p billing.Pence) string { return fmt.Sprintf("£%d.%02d", p/100, p%100) }
