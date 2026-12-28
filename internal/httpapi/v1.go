package httpapi

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/httprate"

	"github.com/morganzwest/hoursettle/internal/app"
)

// The API for other programs. docs/API.md describes it. What it sends only
// changes by adding to it.

const requestsAMinute = 300 // for each key

type keyContext struct{}

func currentKey(r *http.Request) app.Key {
	k, _ := r.Context().Value(keyContext{}).(app.Key)
	return k
}

func (s *server) v1Routes(r chi.Router) {
	r.Use(noStore, s.requireKey, httprate.Limit(requestsAMinute, time.Minute,
		httprate.WithKeyFuncs(func(r *http.Request) (string, error) { return strconv.FormatInt(currentKey(r).ID, 10), nil }),
		httprate.WithLimitHandler(func(w http.ResponseWriter, _ *http.Request) {
			writeError(w, http.StatusTooManyRequests, "This key has made too many requests. Wait a minute.")
		})))
	r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "There is nothing at this address.")
	})
	r.MethodNotAllowed(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusMethodNotAllowed, "That is not possible at this address.")
	})

	r.With(may(app.KeyClients)).Get("/clients", s.v1Clients)
	r.With(may(app.KeyClients)).Get("/clients/{id}", s.v1Client)
	r.With(may(app.KeyClientsChange)).Post("/clients", s.v1CreateClient)
	r.With(may(app.KeyClientsChange)).Patch("/clients/{id}", s.v1ChangeClient)
	r.With(may(app.KeyClients)).Get("/projects", s.v1Projects)
	r.With(may(app.KeyClients)).Get("/projects/{id}", s.v1Project)
	r.With(may(app.KeyClientsChange)).Post("/projects", s.v1CreateProject)
	r.With(may(app.KeyClientsChange)).Patch("/projects/{id}", s.v1ChangeProject)

	r.With(may(app.KeyTime)).Get("/people", s.v1People)
	r.With(may(app.KeyTime)).Get("/time", s.v1Time)
	r.With(may(app.KeyTimeChange)).Post("/time", s.v1LogTime)
	r.With(may(app.KeyTimeChange)).Patch("/time/{id}", s.v1ChangeTime)
	r.With(may(app.KeyTimeChange)).Delete("/time/{id}", s.v1DeleteTime)

	r.With(may(app.KeyInvoices)).Get("/agreements", s.v1Agreements)
	r.With(may(app.KeyInvoices)).Get("/invoices", s.v1Invoices)
	r.With(may(app.KeyInvoices)).Get("/invoices/{id}", s.v1Invoice)
	r.With(may(app.KeyInvoicesChange)).Put("/invoices/{id}/status", s.v1MarkInvoice)
}

func (s *server) requireKey(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		scheme, secret, _ := strings.Cut(r.Header.Get("Authorization"), " ")
		var key app.Key
		ok := false
		if strings.EqualFold(scheme, "Bearer") {
			var err error
			if key, ok, err = s.app.UseKey(r.Context(), strings.TrimSpace(secret)); err != nil {
				s.reply(w, r, nil, err)
				return
			}
		}
		if !ok {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeError(w, http.StatusUnauthorized, "Send an API key that works, as Authorization: Bearer hsk_…")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(app.AsKey(r.Context(), key), keyContext{}, key)))
	})
}

func may(permission string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !currentKey(r).Can(permission) {
				writeError(w, http.StatusForbidden, "This key is not allowed to do that.")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// replyID says which record was made.
func (s *server) replyID(w http.ResponseWriter, r *http.Request, id int64, err error) {
	s.reply(w, r, map[string]int64{"id": id}, err)
}

// onlyFilters refuses a filter there is not, as ignoring it would send back
// more than was meant.
func onlyFilters(w http.ResponseWriter, r *http.Request, names ...string) bool {
	for name := range r.URL.Query() {
		if !slices.Contains(names, name) {
			message := "This address has no filters."
			if len(names) > 0 {
				message = "The filters here are " + strings.Join(names, ", ") + "."
			}
			writeError(w, http.StatusBadRequest, message)
			return false
		}
		if r.URL.Query().Get(name) == "" {
			writeError(w, http.StatusBadRequest, "Give "+name+" a value, or leave it out.")
			return false
		}
	}
	return true
}

func (s *server) v1Clients(w http.ResponseWriter, r *http.Request) {
	if !onlyFilters(w, r) {
		return
	}
	out, err := s.app.KeyClients(r.Context(), currentKey(r))
	s.reply(w, r, map[string]any{"clients": out}, err)
}

func (s *server) v1Client(w http.ResponseWriter, r *http.Request) {
	if id, ok := id(w, r); ok && onlyFilters(w, r) {
		out, err := s.app.KeyClient(r.Context(), currentKey(r), id)
		s.reply(w, r, out, err)
	}
}

func (s *server) v1CreateClient(w http.ResponseWriter, r *http.Request) {
	var in app.KeyClientInput
	if read(w, r, &in) {
		id, err := s.app.KeyCreateClient(r.Context(), in)
		s.replyID(w, r, id, err)
	}
}

func (s *server) v1ChangeClient(w http.ResponseWriter, r *http.Request) {
	var in app.KeyClientInput
	if id, ok := id(w, r); ok && read(w, r, &in) {
		s.reply(w, r, nil, s.app.KeyUpdateClient(r.Context(), id, in))
	}
}

func (s *server) v1Projects(w http.ResponseWriter, r *http.Request) {
	if !onlyFilters(w, r) {
		return
	}
	out, err := s.app.KeyProjects(r.Context(), currentKey(r))
	s.reply(w, r, map[string]any{"projects": out}, err)
}

func (s *server) v1Project(w http.ResponseWriter, r *http.Request) {
	if id, ok := id(w, r); ok && onlyFilters(w, r) {
		out, err := s.app.KeyProject(r.Context(), currentKey(r), id)
		s.reply(w, r, out, err)
	}
}

func (s *server) v1CreateProject(w http.ResponseWriter, r *http.Request) {
	var in app.KeyProjectInput
	if read(w, r, &in) {
		id, err := s.app.KeySaveProject(r.Context(), 0, in)
		s.replyID(w, r, id, err)
	}
}

func (s *server) v1ChangeProject(w http.ResponseWriter, r *http.Request) {
	var in app.KeyProjectInput
	if id, ok := id(w, r); ok && read(w, r, &in) {
		_, err := s.app.KeySaveProject(r.Context(), id, in)
		s.reply(w, r, nil, err)
	}
}

func (s *server) v1People(w http.ResponseWriter, r *http.Request) {
	if !onlyFilters(w, r) {
		return
	}
	out, err := s.app.KeyPeople(r.Context())
	s.reply(w, r, map[string]any{"people": out}, err)
}

func (s *server) v1Time(w http.ResponseWriter, r *http.Request) {
	if !onlyFilters(w, r, "from", "to", "personId", "projectId", "clientId") {
		return
	}
	from, to, ok := dates(w, r)
	if !ok {
		return
	}
	f := app.TimeFilter{From: from, To: to}
	for name, field := range map[string]**int64{"personId": &f.UserID, "projectId": &f.ProjectID, "clientId": &f.ClientID} {
		if *field, ok = queryNumber(w, r, name); !ok {
			return
		}
	}
	out, err := s.app.KeyTime(r.Context(), f)
	s.reply(w, r, map[string]any{"time": out}, err)
}

func (s *server) v1LogTime(w http.ResponseWriter, r *http.Request) {
	var in app.KeyEntryInput
	if read(w, r, &in) {
		id, err := s.app.KeyLogTime(r.Context(), in)
		s.replyID(w, r, id, err)
	}
}

func (s *server) v1ChangeTime(w http.ResponseWriter, r *http.Request) {
	var in app.KeyEntryInput
	if id, ok := id(w, r); ok && read(w, r, &in) {
		s.reply(w, r, nil, s.app.KeyChangeTime(r.Context(), id, in))
	}
}

func (s *server) v1DeleteTime(w http.ResponseWriter, r *http.Request) {
	if id, ok := id(w, r); ok {
		s.reply(w, r, nil, s.app.KeyDeleteTime(r.Context(), id))
	}
}

func (s *server) v1Agreements(w http.ResponseWriter, r *http.Request) {
	if !onlyFilters(w, r) {
		return
	}
	out, err := s.app.KeyAgreements(r.Context())
	s.reply(w, r, map[string]any{"agreements": out}, err)
}

func (s *server) v1Invoices(w http.ResponseWriter, r *http.Request) {
	if !onlyFilters(w, r, "clientId", "status") {
		return
	}
	if client, ok := queryNumber(w, r, "clientId"); ok {
		out, err := s.app.KeyInvoices(r.Context(), client, r.URL.Query().Get("status"))
		s.reply(w, r, map[string]any{"invoices": out}, err)
	}
}

func (s *server) v1Invoice(w http.ResponseWriter, r *http.Request) {
	if id, ok := id(w, r); ok && onlyFilters(w, r) {
		out, err := s.app.KeyInvoice(r.Context(), id)
		s.reply(w, r, out, err)
	}
}

func (s *server) v1MarkInvoice(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Status string `json:"status"`
	}
	if id, ok := id(w, r); ok && read(w, r, &in) {
		s.reply(w, r, nil, s.app.KeyMarkInvoice(r.Context(), id, in.Status))
	}
}
