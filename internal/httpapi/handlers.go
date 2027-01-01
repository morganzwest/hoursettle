package httpapi

import (
	"net/http"

	"github.com/morganzwest/hoursettle/internal/app"
	"github.com/morganzwest/hoursettle/internal/billing"
)

type created struct {
	ID int64 `json:"id"`
}

type secret struct {
	Secret string `json:"secret"`
}

// Open to everyone signed in.

func (s *server) projects(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.Projects(r.Context(), currentUser(r))
	s.reply(w, r, out, err)
}

func (s *server) balances(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.Balances(r.Context(), currentUser(r))
	s.reply(w, r, out, err)
}

func (s *server) time(w http.ResponseWriter, r *http.Request) {
	if f, ok := timeFilter(w, r); ok {
		out, err := s.app.Time(r.Context(), currentUser(r), f)
		s.reply(w, r, out, err)
	}
}

func (s *server) logTime(w http.ResponseWriter, r *http.Request) {
	var in app.TimeInput
	if read(w, r, &in) {
		id, err := s.app.LogTime(r.Context(), currentUser(r), in)
		s.reply(w, r, created{id}, err)
	}
}

func (s *server) changeTime(w http.ResponseWriter, r *http.Request) {
	var in app.TimeInput
	if id, ok := id(w, r); ok && read(w, r, &in) {
		s.reply(w, r, nil, s.app.ChangeTime(r.Context(), currentUser(r), id, in))
	}
}

func (s *server) deleteTime(w http.ResponseWriter, r *http.Request) {
	if id, ok := id(w, r); ok {
		s.reply(w, r, nil, s.app.DeleteTime(r.Context(), currentUser(r), id))
	}
}

// For teams, about their own clients.

func (s *server) dashboard(w http.ResponseWriter, r *http.Request) {
	if team, ok := queryNumber(w, r, "team"); ok {
		out, err := s.app.Dashboard(r.Context(), currentUser(r), team)
		s.reply(w, r, out, err)
	}
}

func (s *server) clients(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.ClientList(r.Context(), currentUser(r))
	s.reply(w, r, out, err)
}

func (s *server) client(w http.ResponseWriter, r *http.Request) {
	if id, ok := id(w, r); ok {
		out, err := s.app.Client(r.Context(), currentUser(r), id)
		s.reply(w, r, out, err)
	}
}

func (s *server) teams(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.Teams(r.Context(), currentUser(r))
	s.reply(w, r, out, err)
}

func (s *server) assignClient(w http.ResponseWriter, r *http.Request) {
	var in struct {
		OwnerID *int64 `json:"ownerId"`
	}
	client, ok := id(w, r)
	if !ok {
		return
	}
	if team, ok := number(w, r, "team"); ok && read(w, r, &in) {
		s.reply(w, r, nil, s.app.AssignClient(r.Context(), currentUser(r), client, team, in.OwnerID))
	}
}

// For those who run billing.

func (s *server) unassignClient(w http.ResponseWriter, r *http.Request) {
	client, ok := id(w, r)
	if !ok {
		return
	}
	if team, ok := number(w, r, "team"); ok {
		s.reply(w, r, nil, s.app.UnassignClient(r.Context(), client, team))
	}
}

func (s *server) createTeam(w http.ResponseWriter, r *http.Request) {
	var in app.TeamInput
	if read(w, r, &in) {
		id, err := s.app.SaveTeam(r.Context(), 0, in)
		s.reply(w, r, created{id}, err)
	}
}

func (s *server) updateTeam(w http.ResponseWriter, r *http.Request) {
	var in app.TeamInput
	if id, ok := id(w, r); ok && read(w, r, &in) {
		_, err := s.app.SaveTeam(r.Context(), id, in)
		s.reply(w, r, nil, err)
	}
}

func (s *server) deleteTeam(w http.ResponseWriter, r *http.Request) {
	if id, ok := id(w, r); ok {
		s.reply(w, r, nil, s.app.DeleteTeam(r.Context(), id))
	}
}

func (s *server) people(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.People(r.Context(), currentUser(r))
	s.reply(w, r, out, err)
}

// For admins.

func (s *server) updateAccess(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Role   string `json:"role"`
		Active bool   `json:"active"`
	}
	if id, ok := id(w, r); ok && read(w, r, &in) {
		s.reply(w, r, nil, s.app.UpdateAccess(r.Context(), id, in.Role, in.Active))
	}
}

// sending says whether to email a link instead of returning it.
type sending struct {
	Send bool `json:"send"`
}

func (s *server) resetPassword(w http.ResponseWriter, r *http.Request) {
	var in sending
	if id, ok := id(w, r); ok && readIfAny(w, r, &in) {
		out, err := s.app.ResetPassword(r.Context(), id, in.Send)
		s.reply(w, r, secret{out}, err)
	}
}

func (s *server) resetSignIn(w http.ResponseWriter, r *http.Request) {
	if id, ok := id(w, r); ok {
		s.reply(w, r, nil, s.app.ResetSignIn(r.Context(), id))
	}
}

func (s *server) invite(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email  string `json:"email"`
		Role   string `json:"role"`
		TeamID *int64 `json:"teamId"`
		sending
	}
	if read(w, r, &in) {
		out, err := s.app.Invite(r.Context(), in.Email, in.Role, in.TeamID, in.Send)
		s.reply(w, r, secret{out}, err)
	}
}

func (s *server) cancelInvite(w http.ResponseWriter, r *http.Request) {
	if id, ok := id(w, r); ok {
		s.reply(w, r, nil, s.app.CancelInvite(r.Context(), id))
	}
}

func (s *server) authPanel(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.AuthPanel(r.Context())
	s.reply(w, r, struct {
		app.AuthPanel
		Method string `json:"method"` // how the admin signed in
	}{out, s.sessions.GetString(r.Context(), methodKey)}, err)
}

func (s *server) updateAuth(w http.ResponseWriter, r *http.Request) {
	var in app.AuthSettings
	if read(w, r, &in) {
		s.reply(w, r, nil, s.app.UpdateAuth(r.Context(), in, s.sessions.GetString(r.Context(), methodKey)))
	}
}

func (s *server) newSCIMToken(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.NewSCIMToken(r.Context())
	s.reply(w, r, secret{out}, err)
}

func (s *server) linkGroup(w http.ResponseWriter, r *http.Request) {
	var in struct {
		TeamID *int64 `json:"teamId"`
	}
	if id, ok := id(w, r); ok && read(w, r, &in) {
		s.reply(w, r, nil, s.app.LinkSCIMGroup(r.Context(), id, in.TeamID))
	}
}

func (s *server) activity(w http.ResponseWriter, r *http.Request) {
	var area *string
	if text := r.URL.Query().Get("area"); text != "" {
		area = &text
	}
	if before, ok := queryNumber(w, r, "before"); ok {
		out, err := s.app.Activity(r.Context(), area, before)
		s.reply(w, r, out, err)
	}
}

func (s *server) settings(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.Settings(r.Context())
	s.reply(w, r, out, err)
}

func (s *server) updateSettings(w http.ResponseWriter, r *http.Request) {
	var in app.Settings
	if read(w, r, &in) {
		s.reply(w, r, nil, s.app.UpdateSettings(r.Context(), in))
	}
}

func (s *server) createClient(w http.ResponseWriter, r *http.Request) {
	var in app.Client
	if read(w, r, &in) {
		id, err := s.app.CreateClient(r.Context(), in)
		s.reply(w, r, created{id}, err)
	}
}

func (s *server) updateClient(w http.ResponseWriter, r *http.Request) {
	var in app.Client
	if id, ok := id(w, r); ok && read(w, r, &in) {
		in.ID = id
		s.reply(w, r, nil, s.app.UpdateClient(r.Context(), in))
	}
}

func (s *server) createProject(w http.ResponseWriter, r *http.Request) {
	var in app.ProjectInput
	if read(w, r, &in) {
		id, err := s.app.SaveProject(r.Context(), 0, in)
		s.reply(w, r, created{id}, err)
	}
}

func (s *server) updateProject(w http.ResponseWriter, r *http.Request) {
	var in app.ProjectInput
	if id, ok := id(w, r); ok && read(w, r, &in) {
		_, err := s.app.SaveProject(r.Context(), id, in)
		s.reply(w, r, nil, err)
	}
}

func (s *server) agreements(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.Agreements(r.Context())
	s.reply(w, r, out, err)
}

func (s *server) createAgreement(w http.ResponseWriter, r *http.Request) {
	var in app.AgreementInput
	if read(w, r, &in) {
		id, err := s.app.CreateAgreement(r.Context(), in)
		s.reply(w, r, created{id}, err)
	}
}

func (s *server) agreement(w http.ResponseWriter, r *http.Request) {
	if id, ok := id(w, r); ok {
		out, err := s.app.Agreement(r.Context(), currentUser(r), id)
		s.reply(w, r, out, err)
	}
}

func (s *server) deleteAgreement(w http.ResponseWriter, r *http.Request) {
	if id, ok := id(w, r); ok {
		s.reply(w, r, nil, s.app.DeleteAgreement(r.Context(), id))
	}
}

func (s *server) changeTerms(w http.ResponseWriter, r *http.Request) {
	var in struct {
		app.Terms
		Seen []app.Terms `json:"seen"`
	}
	if id, ok := id(w, r); ok && read(w, r, &in) {
		s.reply(w, r, nil, s.app.ChangeTerms(r.Context(), id, in.Terms, in.Seen))
	}
}

func (s *server) overrideAllowance(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Month   billing.Month    `json:"month"`
		Minutes *billing.Minutes `json:"minutes"`
	}
	if id, ok := id(w, r); ok && read(w, r, &in) {
		s.reply(w, r, nil, s.app.OverrideAllowance(r.Context(), id, in.Month, in.Minutes))
	}
}

func (s *server) ending(w http.ResponseWriter, r *http.Request) {
	id, ok := id(w, r)
	if !ok {
		return
	}
	var on billing.Date
	if err := on.UnmarshalText([]byte(r.URL.Query().Get("on"))); err != nil {
		writeError(w, http.StatusBadRequest, "Give a date.")
		return
	}
	out, err := s.app.Ending(r.Context(), id, on)
	s.reply(w, r, out, err)
}

func (s *server) endAgreement(w http.ResponseWriter, r *http.Request) {
	var in struct {
		End *billing.Date `json:"end"`
	}
	if id, ok := id(w, r); ok && read(w, r, &in) {
		s.reply(w, r, nil, s.app.EndAgreement(r.Context(), id, in.End))
	}
}

func (s *server) setInvoicedFrom(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Month *billing.Month `json:"month"` // null for the first there is
	}
	if id, ok := id(w, r); ok && read(w, r, &in) {
		s.reply(w, r, nil, s.app.SetInvoicedFrom(r.Context(), id, in.Month))
	}
}

type invoiceBody struct {
	Invoice *app.Drafted `json:"invoice"`
}

func (s *server) closeMonth(w http.ResponseWriter, r *http.Request) {
	var in app.CloseInput
	if id, ok := id(w, r); ok && read(w, r, &in) {
		ref, err := s.app.CloseMonth(r.Context(), currentUser(r), id, in)
		s.reply(w, r, invoiceBody{ref}, err)
	}
}

func (s *server) reopenMonth(w http.ResponseWriter, r *http.Request) {
	if id, ok := id(w, r); ok {
		s.reply(w, r, nil, s.app.ReopenMonth(r.Context(), id))
	}
}

func (s *server) invoiceFixedFee(w http.ResponseWriter, r *http.Request) {
	if id, ok := id(w, r); ok {
		ref, err := s.app.InvoiceFixedFee(r.Context(), id)
		s.reply(w, r, invoiceBody{ref}, err)
	}
}

func (s *server) monthEnd(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.MonthEnd(r.Context())
	s.reply(w, r, out, err)
}

func (s *server) invoices(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.Invoices(r.Context())
	s.reply(w, r, out, err)
}

func (s *server) invoice(w http.ResponseWriter, r *http.Request) {
	if id, ok := id(w, r); ok {
		out, err := s.app.Invoice(r.Context(), currentUser(r), id)
		s.reply(w, r, out, err)
	}
}

func (s *server) issueInvoice(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Revision *int32           `json:"revision"`
		Email    *app.InvoiceMail `json:"email"`
	}
	if id, ok := id(w, r); ok && readIfAny(w, r, &in) {
		s.reply(w, r, nil, s.app.IssueInvoice(r.Context(), id, in.Revision, in.Email))
	}
}

func (s *server) markInvoice(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Status string `json:"status"`
	}
	if id, ok := id(w, r); ok && read(w, r, &in) {
		s.reply(w, r, nil, s.app.MarkInvoice(r.Context(), id, in.Status))
	}
}
