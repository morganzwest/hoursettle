package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/morganzwest/hoursettle/internal/app"
)

const (
	userKey    = "user"
	versionKey = "version"
)

type contextKey struct{}

// currentUser returns the signed-in user. Use it only behind requireUser.
func currentUser(r *http.Request) app.User {
	return r.Context().Value(contextKey{}).(app.User)
}

// signedIn returns the session's user, or nil if nobody is signed in or the
// session should no longer work.
func (s *server) signedIn(ctx context.Context) (*app.User, error) {
	id := s.sessions.GetInt64(ctx, userKey)
	if id == 0 {
		return nil, nil
	}
	user, err := s.app.User(ctx, id)
	var problem *app.Error
	if errors.As(err, &problem) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	if !user.Active || user.SessionVersion != s.sessions.GetInt32(ctx, versionKey) {
		return nil, nil
	}
	return &user, nil
}

func (s *server) requireUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, err := s.signedIn(r.Context())
		if err != nil {
			s.reply(w, r, nil, err)
			return
		}
		if user == nil {
			writeError(w, http.StatusUnauthorized, "Sign in to continue.")
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), contextKey{}, *user)))
	})
}

func requireManager(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !currentUser(r).IsManager() {
			writeError(w, http.StatusForbidden, "Only managers can do that.")
			return
		}
		next.ServeHTTP(w, r)
	})
}

type sessionBody struct {
	NeedsSetup bool      `json:"needsSetup"`
	User       *app.User `json:"user"`
}

func (s *server) session(w http.ResponseWriter, r *http.Request) {
	user, err := s.signedIn(r.Context())
	body := sessionBody{User: user}
	if err == nil && user == nil {
		body.NeedsSetup, err = s.app.NeedsSetup(r.Context())
	}
	s.reply(w, r, body, err)
}

// signIn starts a session and replies with the user.
func (s *server) signIn(w http.ResponseWriter, r *http.Request, user app.User, err error) {
	if err == nil {
		// A new token stops a session planted beforehand from being used.
		err = s.sessions.RenewToken(r.Context())
	}
	if err != nil {
		s.reply(w, r, nil, err)
		return
	}
	s.sessions.Put(r.Context(), userKey, user.ID)
	s.sessions.Put(r.Context(), versionKey, user.SessionVersion)
	s.reply(w, r, sessionBody{User: &user}, nil)
}

func (s *server) setup(w http.ResponseWriter, r *http.Request) {
	var in app.SetupInput
	if read(w, r, &in) {
		user, err := s.app.Setup(r.Context(), in)
		s.signIn(w, r, user, err)
	}
}

func (s *server) login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if read(w, r, &in) {
		user, err := s.app.Login(r.Context(), in.Email, in.Password)
		s.signIn(w, r, user, err)
	}
}

func (s *server) logout(w http.ResponseWriter, r *http.Request) {
	s.reply(w, r, nil, s.sessions.Destroy(r.Context()))
}

func (s *server) link(w http.ResponseWriter, r *http.Request) {
	link, err := s.app.Link(r.Context(), chi.URLParam(r, "secret"))
	s.reply(w, r, link, err)
}

func (s *server) useLink(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name     string `json:"name"`
		Password string `json:"password"`
	}
	if read(w, r, &in) {
		user, err := s.app.UseLink(r.Context(), chi.URLParam(r, "secret"), in.Name, in.Password)
		s.signIn(w, r, user, err)
	}
}
