package httpapi

import (
	"net/http"
	"strconv"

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
	var from, to billing.Date
	query := r.URL.Query()
	if from.UnmarshalText([]byte(query.Get("from"))) != nil || to.UnmarshalText([]byte(query.Get("to"))) != nil {
		writeError(w, http.StatusBadRequest, "Give from and to as dates like 2026-03-31.")
		return
	}
	var user *int64
	if text := query.Get("user"); text != "" {
		n, err := strconv.ParseInt(text, 10, 64)
		if err != nil {
			writeError(w, http.StatusBadRequest, "Give user as a number.")
			return
		}
		user = &n
	}
	out, err := s.app.Time(r.Context(), currentUser(r), from, to, user)
	s.reply(w, r, out, err)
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

// Managers only, from here on.

func (s *server) team(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.Team(r.Context())
	s.reply(w, r, out, err)
}

func (s *server) updateAccess(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Role   string `json:"role"`
		Active bool   `json:"active"`
	}
	if id, ok := id(w, r); ok && read(w, r, &in) {
		s.reply(w, r, nil, s.app.UpdateAccess(r.Context(), id, in.Role, in.Active))
	}
}

func (s *server) resetPassword(w http.ResponseWriter, r *http.Request) {
	if id, ok := id(w, r); ok {
		out, err := s.app.ResetPassword(r.Context(), id)
		s.reply(w, r, secret{out}, err)
	}
}

func (s *server) invite(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	if read(w, r, &in) {
		out, err := s.app.Invite(r.Context(), in.Email, in.Role)
		s.reply(w, r, secret{out}, err)
	}
}

func (s *server) cancelInvite(w http.ResponseWriter, r *http.Request) {
	if id, ok := id(w, r); ok {
		s.reply(w, r, nil, s.app.CancelInvite(r.Context(), id))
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

func (s *server) clients(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.Clients(r.Context())
	s.reply(w, r, out, err)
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
	var in app.Project
	if read(w, r, &in) {
		in.ID = 0
		id, err := s.app.SaveProject(r.Context(), in)
		s.reply(w, r, created{id}, err)
	}
}

func (s *server) updateProject(w http.ResponseWriter, r *http.Request) {
	var in app.Project
	if id, ok := id(w, r); ok && read(w, r, &in) {
		in.ID = id
		_, err := s.app.SaveProject(r.Context(), in)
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
		out, err := s.app.Agreement(r.Context(), id)
		s.reply(w, r, out, err)
	}
}

func (s *server) deleteAgreement(w http.ResponseWriter, r *http.Request) {
	if id, ok := id(w, r); ok {
		s.reply(w, r, nil, s.app.DeleteAgreement(r.Context(), id))
	}
}

func (s *server) changeTerms(w http.ResponseWriter, r *http.Request) {
	var in app.Terms
	if id, ok := id(w, r); ok && read(w, r, &in) {
		s.reply(w, r, nil, s.app.ChangeTerms(r.Context(), id, in))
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

func (s *server) endAgreement(w http.ResponseWriter, r *http.Request) {
	var in struct {
		End *billing.Date `json:"end"`
	}
	if id, ok := id(w, r); ok && read(w, r, &in) {
		s.reply(w, r, nil, s.app.EndAgreement(r.Context(), id, in.End))
	}
}

type invoiceBody struct {
	Invoice *app.InvoiceRef `json:"invoice"`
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
		out, err := s.app.Invoice(r.Context(), id)
		s.reply(w, r, out, err)
	}
}

func (s *server) issueInvoice(w http.ResponseWriter, r *http.Request) {
	if id, ok := id(w, r); ok {
		s.reply(w, r, nil, s.app.IssueInvoice(r.Context(), id))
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
