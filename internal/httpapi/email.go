package httpapi

import (
	"mime"
	"net/http"
	"strconv"

	"github.com/morganzwest/hoursettle/internal/app"
)

// sendPDF replies with a file to download.
func (s *server) sendPDF(w http.ResponseWriter, r *http.Request, file app.PDF, err error) {
	if err != nil {
		s.reply(w, r, nil, err)
		return
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": file.Name}))
	w.Header().Set("Content-Length", strconv.Itoa(len(file.Data)))
	_, _ = w.Write(file.Data)
}

func (s *server) forgot(w http.ResponseWriter, r *http.Request) { s.askForLink(w, r, false) }

func (s *server) portalForgot(w http.ResponseWriter, r *http.Request) { s.askForLink(w, r, true) }

func (s *server) askForLink(w http.ResponseWriter, r *http.Request, contact bool) {
	var in struct {
		Email string `json:"email"`
	}
	if read(w, r, &in) {
		s.reply(w, r, nil, s.app.AskForLink(r.Context(), in.Email, contact))
	}
}

// For those who run billing.

func (s *server) invoicePDF(w http.ResponseWriter, r *http.Request) {
	if id, ok := id(w, r); ok {
		out, err := s.app.InvoicePDF(r.Context(), currentUser(r), id)
		s.sendPDF(w, r, out, err)
	}
}

func (s *server) invoiceEmails(w http.ResponseWriter, r *http.Request) {
	if id, ok := id(w, r); ok {
		out, err := s.app.InvoiceEmails(r.Context(), id)
		s.reply(w, r, out, err)
	}
}

func (s *server) emailInvoice(w http.ResponseWriter, r *http.Request) {
	var in app.InvoiceMail
	if id, ok := id(w, r); ok && read(w, r, &in) {
		s.reply(w, r, nil, s.app.EmailInvoice(r.Context(), id, in))
	}
}

func (s *server) setReminders(w http.ResponseWriter, r *http.Request) {
	var in struct {
		On bool `json:"on"`
	}
	if id, ok := id(w, r); ok && read(w, r, &in) {
		s.reply(w, r, nil, s.app.SetInvoiceReminders(r.Context(), id, in.On))
	}
}

func (s *server) emailStatus(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.EmailStatus(r.Context())
	s.reply(w, r, out, err)
}

// For admins.

func (s *server) emailPanel(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.EmailPanel(r.Context())
	s.reply(w, r, out, err)
}

func (s *server) updateEmail(w http.ResponseWriter, r *http.Request) {
	var in app.EmailSettings
	if read(w, r, &in) {
		s.reply(w, r, nil, s.app.UpdateEmail(r.Context(), in))
	}
}

func (s *server) testEmail(w http.ResponseWriter, r *http.Request) {
	var in app.EmailSettings
	if read(w, r, &in) {
		s.reply(w, r, nil, s.app.TestEmail(r.Context(), currentUser(r), in))
	}
}

func (s *server) previewReminders(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Days []int32 `json:"days"`
		Note string  `json:"note"`
	}
	if read(w, r, &in) {
		out, err := s.app.PreviewReminders(r.Context(), in.Days, in.Note)
		s.reply(w, r, out, err)
	}
}

func (s *server) previewAlerts(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Note string `json:"note"`
	}
	if read(w, r, &in) {
		out, err := s.app.PreviewAlerts(r.Context(), in.Note)
		s.reply(w, r, out, err)
	}
}

func (s *server) sentEmails(w http.ResponseWriter, r *http.Request) {
	before, ok := queryNumber(w, r, "before")
	if !ok {
		return
	}
	var status *string
	if text := r.URL.Query().Get("status"); text != "" {
		status = &text
	}
	out, err := s.app.SentEmails(r.Context(), status, before)
	s.reply(w, r, out, err)
}
