package httpapi

import (
	"net/http"

	"github.com/morganzwest/hoursettle/internal/app"
)

func (s *server) changeDraft(w http.ResponseWriter, r *http.Request) {
	var in app.DraftInput
	if id, ok := id(w, r); ok && read(w, r, &in) {
		s.reply(w, r, nil, s.app.ChangeDraft(r.Context(), id, in))
	}
}

func (s *server) combineDrafts(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Revision *int32         `json:"revision"`
		Drafts   []app.DraftRef `json:"drafts"`
	}
	if id, ok := id(w, r); ok && read(w, r, &in) {
		s.reply(w, r, nil, s.app.CombineDrafts(r.Context(), id, in.Revision, in.Drafts))
	}
}

func (s *server) moveOut(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Revision *int32 `json:"revision"`
		Part     int64  `json:"part"`
	}
	if id, ok := id(w, r); ok && read(w, r, &in) {
		ref, err := s.app.MoveOut(r.Context(), id, in.Revision, in.Part)
		s.reply(w, r, struct {
			Invoice *app.InvoiceRef `json:"invoice"`
		}{ref}, err)
	}
}

func (s *server) redraft(w http.ResponseWriter, r *http.Request) {
	if id, ok := id(w, r); ok {
		out, err := s.app.Redraft(r.Context(), id)
		s.reply(w, r, out, err)
	}
}

func (s *server) setInvoiceOptions(w http.ResponseWriter, r *http.Request) {
	var in app.InvoiceOptions
	if id, ok := id(w, r); ok && read(w, r, &in) {
		s.reply(w, r, nil, s.app.SetInvoiceOptions(r.Context(), id, in))
	}
}
