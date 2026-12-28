package httpapi

import (
	"net/http"

	"github.com/morganzwest/hoursettle/internal/app"
)

// replay changes nothing. It is a POST because the terms to try are a form.
func (s *server) replay(w http.ResponseWriter, r *http.Request) {
	var in app.ReplayInput
	if id, ok := id(w, r); ok && read(w, r, &in) {
		out, err := s.app.Replay(r.Context(), currentUser(r), id, in)
		s.reply(w, r, out, err)
	}
}

func (s *server) stopAlert(w http.ResponseWriter, r *http.Request) {
	if id, ok := id(w, r); ok {
		s.reply(w, r, nil, s.app.StopAlert(r.Context(), currentUser(r), id))
	}
}

func (s *server) topUp(w http.ResponseWriter, r *http.Request) {
	var in app.TopUpInput
	if id, ok := id(w, r); ok && read(w, r, &in) {
		s.reply(w, r, nil, s.app.TopUp(r.Context(), id, in))
	}
}

func (s *server) removeTopUp(w http.ResponseWriter, r *http.Request) {
	agreement, ok := id(w, r)
	if !ok {
		return
	}
	if block, ok := number(w, r, "block"); ok {
		s.reply(w, r, nil, s.app.RemoveTopUp(r.Context(), agreement, block))
	}
}
