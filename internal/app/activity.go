package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/morganzwest/hoursettle/internal/store"
)

// Areas group the activity log.
const (
	AreaBilling = "billing" // agreements, months and invoices
	AreaClients = "clients" // clients, projects and teams
	AreaTime    = "time"    // changes to someone else's time
	AreaPeople  = "people"  // accounts
	AreaAccess  = "access"  // signing in, and how it is set up
	AreaPortal  = "portal"  // the client portal, and what clients do there
	AreaCompany = "company" // company settings
)

// Event is one line of the activity log.
type Event struct {
	ID      int64     `json:"id"`
	At      time.Time `json:"at"`
	Actor   string    `json:"actor"`
	Area    string    `json:"area"`
	Summary string    `json:"summary"`
}

// ActivityPage is some of the log, newest first.
type ActivityPage struct {
	Events []Event `json:"events"`
	More   bool    `json:"more"`
}

const activityPage = 100

// Activity returns up to 100 events before the one given, or the latest.
func (a *App) Activity(ctx context.Context, area *string, before *int64) (ActivityPage, error) {
	rows, err := a.q.ListEvents(ctx, store.ListEventsParams{Area: area, Before: before, Most: activityPage + 1})
	out := ActivityPage{Events: []Event{}, More: len(rows) > activityPage}
	for _, r := range rows[:min(len(rows), activityPage)] {
		out.Events = append(out.Events, Event{r.ID, r.At, r.Actor, r.Area, r.Summary})
	}
	return out, err
}

type actorKey struct{}

type actor struct {
	id   *int64
	name string
	key  bool // an API key
}

// As returns a context in which changes are recorded as made by u.
func As(ctx context.Context, u User) context.Context {
	return context.WithValue(ctx, actorKey{}, actor{id: &u.ID, name: u.Name})
}

// AsContact returns a context in which changes are recorded as made by someone
// at a client.
func AsContact(ctx context.Context, c Contact) context.Context {
	return context.WithValue(ctx, actorKey{}, actor{name: c.Name + " (" + c.ClientName + ")"})
}

// AsProvider returns a context in which changes are recorded as made by the
// identity provider.
func AsProvider(ctx context.Context) context.Context {
	return context.WithValue(ctx, actorKey{}, actor{name: "Identity provider"})
}

// AsKey returns a context in which changes are recorded as made by an API key.
func AsKey(ctx context.Context, k Key) context.Context {
	return context.WithValue(ctx, actorKey{}, actor{name: k.Name + " (API key)", key: true})
}

func byKey(ctx context.Context) bool {
	who, _ := ctx.Value(actorKey{}).(actor)
	return who.key
}

// record adds to the activity log. Call it in the same transaction as the
// change, so that neither is kept without the other. Without an actor in the
// context, the change was made by a command run on the server.
func (a *App) record(ctx context.Context, q *store.Queries, area, format string, args ...any) error {
	who, ok := ctx.Value(actorKey{}).(actor)
	if !ok {
		who.name = "Server"
	}
	return q.AddEvent(ctx, store.AddEventParams{
		At: a.now(), ActorID: who.id, Actor: who.name, Area: area, Summary: fmt.Sprintf(format, args...),
	})
}

// RecordSignIn notes that someone has signed in.
func (a *App) RecordSignIn(ctx context.Context, u User, method string) error {
	return a.record(As(ctx, u), a.q, AreaAccess, "Signed in with %s", wayIn(method))
}

func wayIn(method string) string {
	return map[string]string{ByPassword: "a password", ByPasskey: "a passkey", ByOIDC: "SSO", BySAML: "SAML"}[method]
}

// changes collects the names of what is different, to describe an edit.
type changes []string

func (c *changes) add(different bool, name string) {
	if different {
		*c = append(*c, name)
	}
}

func (c changes) String() string { return joinWords(c) }

// joinWords writes a list as "a, b and c".
func joinWords(words []string) string {
	if len(words) < 2 {
		return strings.Join(words, "")
	}
	last := len(words) - 1
	return strings.Join(words[:last], ", ") + " and " + words[last]
}

// sameMembers reports whether two lists hold the same people in any order.
func sameMembers(a, b []int64) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(slices.Compact(a), slices.Compact(b))
}

func equalPtr[T comparable](a, b *T) bool {
	return (a == nil) == (b == nil) && (a == nil || *a == *b)
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}
