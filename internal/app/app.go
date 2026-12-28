// Package app holds what Hoursettle does: accounts, agreements, time, closing
// months and invoices. It knows nothing about HTTP.
package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/morganzwest/hoursettle/internal/billing"
	"github.com/morganzwest/hoursettle/internal/outbound"
	"github.com/morganzwest/hoursettle/internal/store"
)

// App runs Hoursettle against a database.
type App struct {
	pool       *pgxpool.Pool
	q          *store.Queries
	now        func() time.Time
	log        *slog.Logger
	url        string // where people reach Hoursettle, without a trailing slash
	vault      *vault
	passkeys   *webauthn.WebAuthn
	http       *http.Client // for reaching an identity provider
	emailOff   bool
	stripeHTTP *http.Client
	pretend    bool          // stripeHTTP leads to a pretend Stripe
	woken      chan struct{} // see Run
	asked      chan struct{} // for somebody who asked for a link
	paying     chan struct{} // for a payment to check

	mu     sync.Mutex
	cached cachedProvider
	// When to find out again whether Stripe can be reached.
	stripeRetry time.Time

	alertsNext time.Time // when to look for them again, guarded by mu

	drawing chan struct{} // holds one for each PDF being downloaded
	logo    cachedLogo

	calendars      *calendarReader
	connectionsOff bool
	connecting     *connecting
	webhooks       *http.Client
	anyAddress     bool          // webhooks can go to this computer, for tests
	booksAt        string        // a stand-in for Xero and QuickBooks, for tests
	renewing       sync.Mutex    // guards renewal
	renewal        *renewal      // the one going on, if any
	importing      chan struct{} // holds one for each file being read
}

// Options are the settings that come from the server's environment.
type Options struct {
	// URL is where people reach Hoursettle. Passkeys and SSO are tied to it.
	URL string
	// SecretKey encrypts stored secrets. Authenticator codes and OpenID
	// Connect stay off without one.
	SecretKey string
	// EmailOff stops all email, whatever the settings say.
	EmailOff bool
	// Calendars fetches people's calendars, in tests. If nil, it is a client
	// that only reaches public addresses.
	Calendars http.RoundTripper
	Now       func() time.Time // time.Now if nil
	Log       *slog.Logger     // discarded if nil

	// ConnectionsOff stops webhooks, accounting and Stripe, whatever the
	// settings say.
	ConnectionsOff bool
	// Webhooks sends webhooks in place of the usual client, and BooksAt is the
	// address of a stand-in for Xero and QuickBooks. Both are for tests.
	Webhooks *http.Client
	BooksAt  string
	// Stripe stands in for the connection to Stripe, for tests and the sample
	// data. Nothing reaches the real one then.
	Stripe http.RoundTripper
}

// DefaultURL is used when no URL is given.
const DefaultURL = "http://localhost:8080"

// New returns an App.
func New(pool *pgxpool.Pool, o Options) (*App, error) {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	u, err := url.Parse(strings.TrimSuffix(cmp.Or(o.URL, DefaultURL), "/"))
	if err != nil || u.Host == "" || u.Path != "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, fmt.Errorf("%q is not an address like https://hours.example.com", o.URL)
	}
	v, err := newVault(o.SecretKey)
	if err != nil {
		return nil, err
	}
	keys, err := newWebAuthn(u.String(), u.Hostname())
	if err != nil {
		return nil, err
	}
	stripe := &http.Client{
		Timeout: 10 * time.Second, Transport: o.Stripe,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, // it holds a key
	}
	webhooks := o.Webhooks
	if webhooks == nil {
		webhooks = outbound.New()
	}
	return &App{
		pool: pool, q: store.New(pool), now: o.Now, log: o.Log, url: u.String(), vault: v, passkeys: keys,
		http: &http.Client{Timeout: 10 * time.Second}, emailOff: o.EmailOff, woken: make(chan struct{}, 1), asked: make(chan struct{}, 1),
		paying: make(chan struct{}, 1), stripeHTTP: stripe, pretend: o.Stripe != nil,
		calendars: newCalendarReader(o.Calendars),
		drawing:   make(chan struct{}, 2), connectionsOff: o.ConnectionsOff, connecting: newConnecting(),
		webhooks: webhooks, anyAddress: o.Webhooks != nil, booksAt: o.BooksAt, importing: make(chan struct{}, 2),
	}, nil
}

// Now is the current time.
func (a *App) Now() time.Time { return a.now() }

func (a *App) today() billing.Date { return billing.DateOf(a.now()) }

func (a *App) tomorrow() *time.Time { return new(a.today().AddDays(1).Time()) }

// tx runs fn in a transaction, committing only if it succeeds.
func (a *App) tx(ctx context.Context, fn func(*store.Queries) error) error {
	return busy(pgx.BeginFunc(ctx, a.pool, func(tx pgx.Tx) error { return fn(a.q.WithTx(tx)) }))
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
	// Forbidden means they can see it, but may not do this to it.
	Forbidden
	// Unavailable means it cannot be done just now, but could be in a moment.
	Unavailable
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

// isProblem reports whether an error is one to show, and not a fault.
func isProblem(err error) bool {
	_, ok := errors.AsType[*Error](err)
	return ok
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
	if strings.ContainsRune(*value, 0) {
		return invalid("There is a character in %s that cannot be saved.", what)
	}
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

func monthPtr(t *time.Time) *billing.Month {
	if t == nil {
		return nil
	}
	m := monthOf(*t)
	return &m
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

// formatPence writes an amount of money as £1,200.00.
func formatPence(p billing.Pence) string {
	sign := ""
	if p < 0 {
		sign, p = "−", -p
	}
	pounds := strconv.FormatInt(int64(p/100), 10)
	for i := len(pounds) - 3; i > 0; i -= 3 {
		pounds = pounds[:i] + "," + pounds[i:]
	}
	return fmt.Sprintf("%s£%s.%02d", sign, pounds, p%100)
}

func formatID(id int64) string { return strconv.FormatInt(id, 10) }
