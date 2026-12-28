package app

import (
	"context"
	"slices"

	"github.com/morganzwest/hoursettle/internal/store"
)

// Kinds of team.
const (
	Sales   = "sales"
	Success = "success"
)

// TeamMember is a person on a team.
type TeamMember struct {
	UserID int64  `json:"userId"`
	Name   string `json:"name"`
	Lead   bool   `json:"lead"`
	Active bool   `json:"active"`
}

// Team looks after clients.
type Team struct {
	ID        int64        `json:"id"`
	Name      string       `json:"name"`
	Kind      string       `json:"kind"`
	SeesMoney bool         `json:"seesMoney"`
	Members   []TeamMember `json:"members"`
	Clients   int          `json:"clients"`
	// Synced means an identity provider's group decides who is on it.
	Synced bool `json:"synced"`
}

// Teams lists the teams a user can see: their own, or all of them for anyone
// who runs billing.
func (a *App) Teams(ctx context.Context, u User) ([]Team, error) {
	rows, err := a.q.ListTeams(ctx)
	if err != nil {
		return nil, err
	}
	members, err := a.q.ListTeamMembers(ctx)
	if err != nil {
		return nil, err
	}
	links, err := a.q.ListClientTeams(ctx)
	if err != nil {
		return nil, err
	}
	synced, err := a.q.ListLinkedTeams(ctx)
	if err != nil {
		return nil, err
	}
	out := []Team{}
	for _, r := range rows {
		mine := slices.ContainsFunc(u.Teams, func(m Membership) bool { return m.ID == r.ID })
		if !mine && !u.Can(ScopeBilling) {
			continue
		}
		t := Team{ID: r.ID, Name: r.Name, Kind: r.Kind, SeesMoney: r.SeesMoney, Members: []TeamMember{}, Synced: slices.Contains(synced, r.ID)}
		for _, m := range members {
			if m.TeamID == r.ID {
				t.Members = append(t.Members, TeamMember{m.UserID, m.Name, m.Lead, m.Active})
			}
		}
		for _, l := range links {
			if l.TeamID == r.ID {
				t.Clients++
			}
		}
		out = append(out, t)
	}
	return out, nil
}

// TeamInput creates or changes a team.
type TeamInput struct {
	Name      string      `json:"name"`
	Kind      string      `json:"kind"`
	SeesMoney bool        `json:"seesMoney"`
	Members   []TeamPlace `json:"members"`
}

// TeamPlace puts a person on a team.
type TeamPlace struct {
	UserID int64 `json:"userId"`
	Lead   bool  `json:"lead"`
}

const teamTaken = "There is already a team with that name."

// SaveTeam creates a team, or changes one if id is not 0.
func (a *App) SaveTeam(ctx context.Context, id int64, in TeamInput) (int64, error) {
	if err := text(&in.Name, "a name for the team", 60); err != nil {
		return 0, err
	}
	if in.Kind != Sales && in.Kind != Success {
		return 0, invalid("Choose sales or customer success.")
	}
	summary := "Changed the team %s"
	err := a.tx(ctx, func(q *store.Queries) error {
		if id == 0 {
			summary = "Added the team %s"
			var err error
			if id, err = q.CreateTeam(ctx, store.CreateTeamParams{Name: in.Name, Kind: in.Kind, SeesMoney: in.SeesMoney}); err != nil {
				return taken(err, teamTaken)
			}
		} else {
			n, err := q.UpdateTeam(ctx, store.UpdateTeamParams{ID: id, Name: in.Name, Kind: in.Kind, SeesMoney: in.SeesMoney})
			if err == nil && n == 0 {
				return &Error{NotFound, "That team does not exist."}
			} else if err != nil {
				return taken(err, teamTaken)
			}
		}
		synced, err := q.ListLinkedTeams(ctx)
		if err != nil {
			return err
		}
		current, err := q.ListTeamMembers(ctx)
		if err != nil {
			return err
		}
		on := map[int64]bool{}
		for _, m := range current {
			if m.TeamID == id {
				on[m.UserID] = true
			}
		}
		keep := []int64{}
		for _, m := range in.Members {
			keep = append(keep, m.UserID)
			if slices.Contains(synced, id) && !on[m.UserID] {
				return conflict("Your identity provider decides who is on this team. Add people to its group instead.")
			}
			if _, err := q.GetUser(ctx, m.UserID); err != nil {
				return missing(err, "person")
			}
			if err := q.PutTeamMember(ctx, store.PutTeamMemberParams{TeamID: id, UserID: m.UserID, Lead: m.Lead}); err != nil {
				return err
			}
		}
		if slices.Contains(synced, id) && len(keep) < len(on) {
			return conflict("Your identity provider decides who is on this team. Remove people from its group instead.")
		}
		if err := q.RemoveTeamMembersExcept(ctx, store.RemoveTeamMembersExceptParams{TeamID: id, Keep: keep}); err != nil {
			return err
		}
		return a.record(ctx, q, AreaClients, summary, in.Name)
	})
	return id, err
}

// DeleteTeam removes a team. Its people and clients stay.
func (a *App) DeleteTeam(ctx context.Context, id int64) error {
	return a.tx(ctx, func(q *store.Queries) error {
		team, err := q.GetTeam(ctx, id)
		if err != nil {
			return missing(err, "team")
		}
		if _, err := q.DeleteTeam(ctx, id); err != nil {
			return err
		}
		return a.record(ctx, q, AreaClients, "Deleted the team %s", team.Name)
	})
}

const ownerOffTeam = "Choose someone who is on that team."

// AssignClient gives a client to a team, and to a person on it if owner is
// set. Anyone who runs billing can do this. A team's lead can only choose who
// looks after a client the team already has.
func (a *App) AssignClient(ctx context.Context, u User, client, team int64, owner *int64) error {
	if _, err := a.within(ctx, u, client); err != nil {
		return err
	}
	if !u.Can(ScopeBilling) && !u.leads(team) {
		return &Error{Forbidden, "Only a team's lead or a manager can choose who looks after a client."}
	}
	return a.tx(ctx, func(q *store.Queries) error {
		row, err := q.GetTeam(ctx, team)
		if err != nil {
			return missing(err, "team")
		}
		c, err := q.GetClient(ctx, client)
		if err != nil {
			return missing(err, "client")
		}
		keeper := ""
		if owner != nil {
			members, err := q.ListTeamMembers(ctx)
			if err != nil {
				return err
			}
			i := slices.IndexFunc(members, func(m store.ListTeamMembersRow) bool { return m.TeamID == team && m.UserID == *owner && m.Active })
			if i < 0 {
				return invalid(ownerOffTeam)
			}
			keeper = ", looked after by " + members[i].Name
		}
		if u.Can(ScopeBilling) {
			err = q.PutClientTeam(ctx, store.PutClientTeamParams{ClientID: client, TeamID: team, OwnerID: owner})
		} else {
			var n int64
			n, err = q.SetClientOwner(ctx, store.SetClientOwnerParams{ClientID: client, TeamID: team, OwnerID: owner})
			if err == nil && n == 0 {
				err = errNoClient
			}
		}
		if err != nil {
			return err
		}
		return a.record(ctx, q, AreaClients, "Gave %s to the team %s%s", c.Name, row.Name, keeper)
	})
}

// UnassignClient takes a client away from a team.
func (a *App) UnassignClient(ctx context.Context, client, team int64) error {
	return a.tx(ctx, func(q *store.Queries) error {
		n, err := q.DeleteClientTeam(ctx, store.DeleteClientTeamParams{ClientID: client, TeamID: team})
		if err != nil {
			return err
		} else if n == 0 {
			return &Error{NotFound, "That team does not look after this client."}
		}
		row, err := q.GetTeam(ctx, team)
		if err != nil {
			return err
		}
		c, err := q.GetClient(ctx, client)
		if err != nil {
			return err
		}
		return a.record(ctx, q, AreaClients, "Took %s from the team %s", c.Name, row.Name)
	})
}
