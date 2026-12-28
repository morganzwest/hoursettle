package app

import (
	"context"
	"slices"

	"github.com/morganzwest/hoursettle/internal/store"
)

// Roles a user can have.
const (
	Member  = "member"  // their own work, and their teams' clients
	Manager = "manager" // every client, and the billing
	Admin   = "admin"   // everything, including people and sign-in
)

// Scope is a part of Hoursettle a user can reach. Every route in the API
// belongs to exactly one.
type Scope string

// The scopes.
const (
	ScopeWork    Scope = "work"    // log your own time on your own projects
	ScopeClients Scope = "clients" // see the clients your teams look after, or all of them with ScopeBilling
	ScopeBilling Scope = "billing" // run billing for every client
	ScopeAdmin   Scope = "admin"   // manage people, sign-in and company settings
)

// Membership is a user's place on a team.
type Membership struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Lead      bool   `json:"lead"`
	SeesMoney bool   `json:"seesMoney"`
}

// User is a person who can sign in, and what they can reach.
type User struct {
	ID     int64        `json:"id"`
	Email  string       `json:"email"`
	Name   string       `json:"name"`
	Role   string       `json:"role"`
	Active bool         `json:"active"`
	Teams  []Membership `json:"teams"`
	Scopes []Scope      `json:"scopes"`

	// SessionVersion changes when existing sessions should stop working.
	SessionVersion int32 `json:"-"`
}

// Can reports whether the user has a scope.
func (u User) Can(s Scope) bool { return slices.Contains(u.Scopes, s) }

func (u User) leads(team int64) bool {
	return slices.ContainsFunc(u.Teams, func(m Membership) bool { return m.ID == team && m.Lead })
}

// user adds a person's teams, and works out their scopes from those and
// their role.
func (a *App) user(ctx context.Context, q *store.Queries, row store.User) (User, error) {
	u := User{
		ID: row.ID, Email: row.Email, Name: row.Name, Role: row.Role, Active: row.Active,
		Teams: []Membership{}, Scopes: []Scope{ScopeWork}, SessionVersion: row.SessionVersion,
	}
	teams, err := q.ListMemberships(ctx, row.ID)
	for _, t := range teams {
		u.Teams = append(u.Teams, Membership{t.TeamID, t.Name, t.Kind, t.Lead, t.SeesMoney})
	}
	if len(teams) > 0 || row.Role != Member {
		u.Scopes = append(u.Scopes, ScopeClients)
	}
	if row.Role != Member {
		u.Scopes = append(u.Scopes, ScopeBilling)
	}
	if row.Role == Admin {
		u.Scopes = append(u.Scopes, ScopeAdmin)
	}
	return u, err
}

// reach is the set of clients a user can see, and which of those they can see
// the money for.
type reach struct {
	all   bool
	money map[int64]bool // one entry for each client in reach
}

func (r reach) sees(client int64) bool      { return r.all || has(r.money, client) }
func (r reach) seesMoney(client int64) bool { return r.all || r.money[client] }

func has(m map[int64]bool, k int64) bool { _, ok := m[k]; return ok }

// ids is the clients in reach, in the form queries take: nil means all.
func (r reach) ids() []int64 {
	if r.all {
		return nil
	}
	out := []int64{}
	for id := range r.money {
		out = append(out, id)
	}
	return out
}

func (a *App) reach(ctx context.Context, u User) (reach, error) {
	if u.Can(ScopeBilling) {
		return reach{all: true}, nil
	}
	r := reach{money: map[int64]bool{}}
	links, err := a.q.ListClientTeams(ctx)
	for _, l := range links {
		for _, t := range u.Teams {
			if t.ID == l.TeamID {
				// Any one of their teams seeing the money is enough.
				r.money[l.ClientID] = r.money[l.ClientID] || t.SeesMoney
			}
		}
	}
	return r, err
}

var errNoClient = &Error{NotFound, "That client does not exist."}

// within returns NotFound for a client out of reach, so that its existence
// is not given away.
func (a *App) within(ctx context.Context, u User, client int64) (reach, error) {
	r, err := a.reach(ctx, u)
	if err == nil && !r.sees(client) {
		err = errNoClient
	}
	return r, err
}
