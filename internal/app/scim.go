package app

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/xml"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/morganzwest/hoursettle/internal/store"
)

func samlXML(v any) ([]byte, error) { return xml.MarshalIndent(v, "", "  ") }

// SCIMUser is a person as an identity provider manages them. It cannot see or
// set roles: those stay with Hoursettle's admins.
type SCIMUser struct {
	ID         int64
	Email      string
	Name       string
	ExternalID *string
	Active     bool
}

// SCIMGroup is a group sent by the identity provider.
type SCIMGroup struct {
	ID         int64   `json:"id"`
	Name       string  `json:"name"`
	ExternalID *string `json:"-"`
	TeamID     *int64  `json:"teamId"` // the team it decides the members of
	Members    []int64 `json:"members"`
}

// NewSCIMToken makes the token an identity provider signs in with, replacing
// any earlier one. It cannot be shown again.
func (a *App) NewSCIMToken(ctx context.Context) (string, error) {
	token, now := rand.Text()+rand.Text(), a.now()
	return token, a.tx(ctx, func(q *store.Queries) error {
		if err := q.SetSCIMToken(ctx, store.SetSCIMTokenParams{ScimToken: hashSecret(token), ScimTokenAt: &now}); err != nil {
			return err
		}
		return a.record(ctx, q, AreaAccess, "Made a new SCIM token")
	})
}

// CheckSCIMToken reports whether SCIM is on and the token is the current one.
func (a *App) CheckSCIMToken(ctx context.Context, token string) (bool, error) {
	s, err := a.q.GetAuth(ctx)
	return s.ScimOn && s.ScimToken != nil && subtle.ConstantTimeCompare(s.ScimToken, hashSecret(token)) == 1, err
}

func toSCIMUser(u store.User) SCIMUser { return SCIMUser{u.ID, u.Email, u.Name, u.ScimID, u.Active} }

// SCIMUsers lists people, or just the one with an email or external ID.
func (a *App) SCIMUsers(ctx context.Context, email, externalID *string) ([]SCIMUser, error) {
	rows, err := a.q.ListSCIMUsers(ctx, store.ListSCIMUsersParams{Email: email, ScimID: externalID})
	out := []SCIMUser{}
	for _, r := range rows {
		out = append(out, toSCIMUser(r))
	}
	return out, err
}

// SCIMUser returns one person.
func (a *App) SCIMUser(ctx context.Context, id int64) (SCIMUser, error) {
	row, err := a.q.GetUser(ctx, id)
	if err == nil && row.ScimDeleted {
		err = pgx.ErrNoRows
	}
	return toSCIMUser(row), missing(err, "person")
}

func (a *App) checkSCIMUser(ctx context.Context, q *store.Queries, u *SCIMUser) error {
	email, err := checkEmail(u.Email)
	if err != nil {
		return err
	}
	settings, err := q.GetAuth(ctx)
	if err != nil {
		return err
	}
	if !inDomains(email, settings.SsoDomains) {
		return invalid("%s is not from an email domain that is allowed here.", email)
	}
	u.Email = email
	if u.Name == "" {
		u.Name = email
	}
	u.Name = shorten(u.Name, 100)
	return nil
}

const emailTaken = "That email already has an account."

// CreateSCIMUser adds a person as a member. If the provider deleted an account
// with their address before, that one comes back, as a new one would start.
func (a *App) CreateSCIMUser(ctx context.Context, u SCIMUser) (SCIMUser, error) {
	err := a.tx(ctx, func(q *store.Queries) error {
		if err := q.LockUsers(ctx); err != nil {
			return err
		}
		if err := a.checkSCIMUser(ctx, q, &u); err != nil {
			return err
		}
		row, err := q.GetUserByEmail(ctx, u.Email)
		added := errors.Is(err, pgx.ErrNoRows)
		if added {
			row, err = q.CreateUser(ctx, store.CreateUserParams{Email: u.Email, Name: u.Name, Role: Member, CreatedAt: a.now()})
			err = taken(err, emailTaken)
		} else if err == nil && !row.ScimDeleted {
			err = conflict(emailTaken)
		}
		if err != nil {
			return err
		}
		u.ID = row.ID
		if err := a.saveSCIMUser(ctx, q, u, false); err != nil {
			return err
		}
		if added {
			return a.record(ctx, q, AreaPeople, "Added %s (%s)", u.Name, u.Email)
		}
		if row.Active {
			// An admin has turned it on again since, and decides what it can do.
			if err := keepAdmin(ctx, q); err != nil {
				return err
			}
			return a.record(ctx, q, AreaPeople, "Started managing the account of %s (%s)", u.Name, u.Email)
		}
		if err := startAgain(ctx, q, row); err != nil {
			return err
		}
		return a.record(ctx, q, AreaPeople, "Brought back the earlier account of %s for %s (%s), as a member with its access reset", row.Name, u.Name, u.Email)
	})
	return u, err
}

// startAgain leaves an account that is off with the access of a new one: a
// member with no way to sign in yet, no projects, and only the teams that the
// provider's groups put it on. Time, invoices and the activity log stay with it.
func startAgain(ctx context.Context, q *store.Queries, row store.User) error {
	for _, reset := range []func(context.Context, int64) error{
		q.ResetAccess, q.DeletePasskeysOf, q.DeleteAuthenticator, q.DeleteRecoveryCodes, q.DeleteIdentitiesOf, q.LeaveTeams, q.LeaveProjects,
	} {
		if err := reset(ctx, row.ID); err != nil {
			return err
		}
	}
	linked, err := q.ListLinkedTeams(ctx)
	if err != nil {
		return err
	}
	for _, team := range linked {
		if err := q.SyncTeamAdditions(ctx, team); err != nil {
			return err
		}
	}
	return q.DeleteLinksFor(ctx, store.DeleteLinksForParams{Lower: row.Email, UserID: &row.ID})
}

func (a *App) saveSCIMUser(ctx context.Context, q *store.Queries, u SCIMUser, deleted bool) error {
	// The person first, so that a calendar being saved right now is gone too.
	err := taken(q.UpdateSCIMUser(ctx, store.UpdateSCIMUserParams{
		ID: u.ID, Email: u.Email, Name: u.Name, ScimID: u.ExternalID, Active: u.Active, ScimDeleted: deleted,
	}), emailTaken)
	if err != nil || u.Active {
		return err
	}
	return a.dropCalendar(ctx, q, u.ID)
}

// ChangeSCIMUser applies a change to a person. Turning them off signs them
// out at once. Turning them on again keeps their access, unless the provider
// gave the account to somebody else while it was off.
func (a *App) ChangeSCIMUser(ctx context.Context, id int64, change func(*SCIMUser) error) (SCIMUser, error) {
	var u SCIMUser
	err := a.tx(ctx, func(q *store.Queries) error {
		if err := q.LockUsers(ctx); err != nil {
			return err
		}
		row, err := q.GetUser(ctx, id)
		if err == nil && row.ScimDeleted {
			err = pgx.ErrNoRows
		}
		if err != nil {
			return missing(err, "person")
		}
		u = toSCIMUser(row)
		if err := change(&u); err != nil {
			return err
		}
		// Someone from before SCIM may have another domain. That is only a
		// problem if the provider is trying to change it.
		if u.Email != row.Email {
			if err := a.checkSCIMUser(ctx, q, &u); err != nil {
				return err
			}
		} else if u.Name = shorten(u.Name, 100); u.Name == "" {
			u.Name = row.Name
		}
		if err := a.saveSCIMUser(ctx, q, u, false); err != nil {
			return err
		}
		if u.Email != row.Email || !u.Active {
			// Whoever has the old address must not get in with a link sent to it,
			// nor with an old link once the account is back on.
			if err := q.DeleteLinksFor(ctx, store.DeleteLinksForParams{Lower: row.Email, UserID: &id}); err != nil {
				return err
			}
		}
		if !row.Active && row.ScimID != nil && u.ExternalID != nil && *row.ScimID != *u.ExternalID {
			// The provider's own ID for a person stays the same, so this is another.
			if err := startAgain(ctx, q, row); err != nil {
				return err
			}
			if err := a.record(ctx, q, AreaPeople, "Gave the earlier account of %s to %s (%s), as a member with its access reset", row.Name, u.Name, u.Email); err != nil {
				return err
			}
		}
		if err := keepAdmin(ctx, q); err != nil {
			return err
		}
		if row.Active != u.Active {
			if err := a.record(ctx, q, AreaPeople, "Turned %s the account of %s", onOff(u.Active), u.Name); err != nil {
				return err
			}
		}
		var what changes
		what.add(row.Name != u.Name, "name")
		what.add(row.Email != u.Email, "email")
		if len(what) == 0 {
			return nil
		}
		return a.record(ctx, q, AreaPeople, "Changed the %s of %s to %s (%s)", what, row.Name, u.Name, u.Email)
	})
	return u, err
}

// DeleteSCIMUser turns a person's account off and hides them from the
// provider. Their time and invoices still need them, so they are not erased.
func (a *App) DeleteSCIMUser(ctx context.Context, id int64) error {
	return a.tx(ctx, func(q *store.Queries) error {
		if err := q.LockUsers(ctx); err != nil {
			return err
		}
		row, err := q.GetUser(ctx, id)
		if err == nil && row.ScimDeleted {
			err = pgx.ErrNoRows
		}
		if err != nil {
			return missing(err, "person")
		}
		u := toSCIMUser(row)
		u.Active, u.ExternalID = false, nil
		if err := q.DeleteLinksFor(ctx, store.DeleteLinksForParams{Lower: row.Email, UserID: &id}); err != nil {
			return err
		}
		if err := a.saveSCIMUser(ctx, q, u, true); err != nil {
			return err
		}
		groups, err := listSCIMGroups(ctx, q, nil, nil)
		if err != nil {
			return err
		}
		for _, g := range groups {
			if i := slices.Index(g.Members, id); i >= 0 {
				g.Members = slices.Delete(g.Members, i, i+1)
				if err := saveSCIMGroup(ctx, q, g); err != nil {
					return err
				}
			}
		}
		if err := keepAdmin(ctx, q); err != nil {
			return err
		}
		return a.record(ctx, q, AreaPeople, "Removed %s, turning off their account", row.Name)
	})
}

func listSCIMGroups(ctx context.Context, q *store.Queries, id *int64, name *string) ([]SCIMGroup, error) {
	rows, err := q.ListSCIMGroups(ctx, store.ListSCIMGroupsParams{ID: id, Name: name})
	out := []SCIMGroup{}
	for _, r := range rows {
		out = append(out, SCIMGroup{r.ID, r.Name, r.ExternalID, r.TeamID, r.MemberIds})
	}
	return out, err
}

// SCIMGroups lists every group the provider has sent.
func (a *App) SCIMGroups(ctx context.Context) ([]SCIMGroup, error) {
	return listSCIMGroups(ctx, a.q, nil, nil)
}

func getSCIMGroup(ctx context.Context, q *store.Queries, id int64) (SCIMGroup, error) {
	list, err := listSCIMGroups(ctx, q, &id, nil)
	if err == nil && len(list) == 0 {
		return SCIMGroup{}, &Error{NotFound, "That group does not exist."}
	} else if err != nil {
		return SCIMGroup{}, err
	}
	return list[0], nil
}

// SCIMGroup returns one group.
func (a *App) SCIMGroup(ctx context.Context, id int64) (SCIMGroup, error) {
	return getSCIMGroup(ctx, a.q, id)
}

// saveSCIMGroup stores a group and its members, and passes them on to its
// team.
func saveSCIMGroup(ctx context.Context, q *store.Queries, g SCIMGroup) error {
	if err := text(&g.Name, "a name for the group", 200); err != nil {
		return err
	}
	if err := q.UpdateSCIMGroup(ctx, store.UpdateSCIMGroupParams{ID: g.ID, Name: g.Name, ExternalID: g.ExternalID}); err != nil {
		return taken(err, "There is already a group with that name.")
	}
	if err := q.ClearSCIMGroupMembers(ctx, g.ID); err != nil {
		return err
	}
	if err := q.AddSCIMGroupMembers(ctx, store.AddSCIMGroupMembersParams{GroupID: g.ID, UserIds: g.Members}); err != nil {
		return err
	}
	return syncTeam(ctx, q, g.TeamID)
}

// syncTeam makes a team's members match the groups linked to it.
func syncTeam(ctx context.Context, q *store.Queries, team *int64) error {
	if team == nil {
		return nil
	}
	if err := q.SyncTeamRemovals(ctx, *team); err != nil {
		return err
	}
	return q.SyncTeamAdditions(ctx, *team)
}

// CreateSCIMGroup adds a group. An admin then links it to a team.
func (a *App) CreateSCIMGroup(ctx context.Context, g SCIMGroup) (SCIMGroup, error) {
	err := a.tx(ctx, func(q *store.Queries) error {
		if err := text(&g.Name, "a name for the group", 200); err != nil {
			return err
		}
		var err error
		if g.ID, err = q.CreateSCIMGroup(ctx, store.CreateSCIMGroupParams{Name: g.Name, ExternalID: g.ExternalID}); err != nil {
			return taken(err, "There is already a group with that name.")
		}
		if err := saveSCIMGroup(ctx, q, g); err != nil {
			return err
		}
		if g, err = getSCIMGroup(ctx, q, g.ID); err != nil {
			return err
		}
		return a.record(ctx, q, AreaPeople, "Added the group %s", g.Name)
	})
	return g, err
}

// ChangeSCIMGroup applies a change to a group.
func (a *App) ChangeSCIMGroup(ctx context.Context, id int64, change func(*SCIMGroup) error) (SCIMGroup, error) {
	var g SCIMGroup
	err := a.tx(ctx, func(q *store.Queries) error {
		// One change at a time, so that two do not each undo the other.
		if err := q.LockUsers(ctx); err != nil {
			return err
		}
		var err error
		if g, err = getSCIMGroup(ctx, q, id); err != nil {
			return err
		}
		old := g.Name
		before := slices.Clone(g.Members)
		if err := change(&g); err != nil {
			return err
		}
		if err := saveSCIMGroup(ctx, q, g); err != nil {
			return err
		}
		if g, err = getSCIMGroup(ctx, q, id); err != nil {
			return err
		}
		var what changes
		what.add(old != g.Name, "name")
		what.add(!sameMembers(before, g.Members), "people")
		if len(what) == 0 {
			return nil
		}
		return a.record(ctx, q, AreaPeople, "Changed the %s in the group %s", what, g.Name)
	})
	return g, err
}

// DeleteSCIMGroup removes a group. A team it was linked to keeps its people,
// and is managed by hand again.
func (a *App) DeleteSCIMGroup(ctx context.Context, id int64) error {
	return a.tx(ctx, func(q *store.Queries) error {
		g, err := getSCIMGroup(ctx, q, id)
		if err != nil {
			return err
		}
		if _, err := q.DeleteSCIMGroup(ctx, id); err != nil {
			return err
		}
		if err := resyncTeam(ctx, q, g.TeamID); err != nil {
			return err
		}
		return a.record(ctx, q, AreaPeople, "Deleted the group %s", g.Name)
	})
}

// resyncTeam updates a team that has lost a group, if it still has another.
func resyncTeam(ctx context.Context, q *store.Queries, team *int64) error {
	linked, err := q.ListLinkedTeams(ctx)
	if err != nil || team == nil || !slices.Contains(linked, *team) {
		return err
	}
	return syncTeam(ctx, q, team)
}

// LinkSCIMGroup makes a group decide who is on a team, or stops it if team is
// nil.
func (a *App) LinkSCIMGroup(ctx context.Context, id int64, team *int64) error {
	return a.tx(ctx, func(q *store.Queries) error {
		var name string
		if team != nil {
			t, err := q.GetTeam(ctx, *team)
			if err != nil {
				return missing(err, "team")
			}
			name = t.Name
		}
		before, err := getSCIMGroup(ctx, q, id)
		if err != nil {
			return err
		}
		if _, err := q.LinkSCIMGroup(ctx, store.LinkSCIMGroupParams{ID: id, TeamID: team}); err != nil {
			return err
		}
		if err := resyncTeam(ctx, q, before.TeamID); err != nil {
			return err
		}
		if err := syncTeam(ctx, q, team); err != nil {
			return err
		}
		if team == nil {
			return a.record(ctx, q, AreaAccess, "Unlinked the group %s from its team", before.Name)
		}
		return a.record(ctx, q, AreaAccess, "Let the group %s decide who is on the team %s", before.Name, name)
	})
}
