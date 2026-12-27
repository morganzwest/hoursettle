// Package httpapi serves the Hoursettle HTTP API and the web app.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/alexedwards/scs/v2"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/httprate"

	"github.com/morganzwest/hoursettle/internal/app"
)

// Config is what the server needs to run.
type Config struct {
	App      *app.App
	Sessions *scs.SessionManager
	Log      *slog.Logger
	Web      fs.FS // the built web app
}

type server struct {
	app      *app.App
	sessions *scs.SessionManager
	log      *slog.Logger
}

// New returns every route.
//
// Money appears only in routes inside the managers group. Routes open to
// members return types that have no money in them.
func New(c Config) http.Handler {
	s := &server{c.App, c.Sessions, c.Log}
	r := chi.NewRouter()
	r.Use(middleware.RequestID, s.logRequests, middleware.Recoverer, secureHeaders)

	r.Get("/healthz", s.health)
	r.Route("/api", func(r chi.Router) {
		r.Use(http.NewCrossOriginProtection().Handler, s.sessions.LoadAndSave, noStore)
		r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
			writeError(w, http.StatusNotFound, "There is nothing at this address.")
		})
		r.MethodNotAllowed(func(w http.ResponseWriter, _ *http.Request) {
			writeError(w, http.StatusMethodNotAllowed, "That is not possible at this address.")
		})

		r.Get("/session", s.session)
		r.Post("/logout", s.logout)
		r.Group(func(r chi.Router) {
			// Checking a password is slow on purpose, so limit attempts.
			r.Use(httprate.Limit(20, time.Minute, httprate.WithKeyByIP(),
				httprate.WithLimitHandler(func(w http.ResponseWriter, _ *http.Request) {
					writeError(w, http.StatusTooManyRequests, "Too many attempts. Wait a minute, then try again.")
				})))
			r.Post("/setup", s.setup)
			r.Post("/login", s.login)
			r.Get("/links/{secret}", s.link)
			r.Post("/links/{secret}", s.useLink)
		})

		r.Group(func(r chi.Router) {
			r.Use(s.requireUser)
			r.Get("/projects", s.projects)
			r.Get("/balances", s.balances)
			r.Get("/time", s.time)
			r.Post("/time", s.logTime)
			r.Put("/time/{id}", s.changeTime)
			r.Delete("/time/{id}", s.deleteTime)

			r.Group(func(r chi.Router) {
				r.Use(requireManager)
				r.Get("/team", s.team)
				r.Put("/team/{id}", s.updateAccess)
				r.Post("/team/{id}/reset", s.resetPassword)
				r.Post("/invites", s.invite)
				r.Delete("/invites/{id}", s.cancelInvite)

				r.Get("/settings", s.settings)
				r.Put("/settings", s.updateSettings)

				r.Get("/clients", s.clients)
				r.Post("/clients", s.createClient)
				r.Put("/clients/{id}", s.updateClient)

				r.Post("/projects", s.createProject)
				r.Put("/projects/{id}", s.updateProject)

				r.Get("/agreements", s.agreements)
				r.Post("/agreements", s.createAgreement)
				r.Get("/agreements/{id}", s.agreement)
				r.Delete("/agreements/{id}", s.deleteAgreement)
				r.Post("/agreements/{id}/terms", s.changeTerms)
				r.Put("/agreements/{id}/allowance", s.overrideAllowance)
				r.Put("/agreements/{id}/end", s.endAgreement)
				r.Post("/agreements/{id}/close", s.closeMonth)
				r.Post("/agreements/{id}/reopen", s.reopenMonth)
				r.Post("/agreements/{id}/invoice", s.invoiceFixedFee)

				r.Get("/month-end", s.monthEnd)
				r.Get("/invoices", s.invoices)
				r.Get("/invoices/{id}", s.invoice)
				r.Post("/invoices/{id}/issue", s.issueInvoice)
				r.Put("/invoices/{id}/status", s.markInvoice)
			})
		})
	})
	r.Get("/*", web(c.Web))
	return r
}

// web serves the built files, and the app's page for every other address so
// that links into the app work.
func web(files fs.FS) http.HandlerFunc {
	server := http.FileServerFS(files)
	return func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/")
		if info, err := fs.Stat(files, name); err == nil && !info.IsDir() && name != "index.html" {
			if strings.HasPrefix(name, "assets/") {
				// Vite puts a hash of the contents in these names.
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			}
			server.ServeHTTP(w, r)
			return
		}
		page, err := fs.ReadFile(files, "index.html")
		if err != nil {
			http.Error(w, "The web app has not been built. See the README.", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(page)
	}
}

func (s *server) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.app.Ready(ctx); err != nil {
		s.log.Error("database unreachable", "error", err)
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "database unreachable"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func secureHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; "+
			"img-src 'self' data:; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer") // invite links hold a secret
		next.ServeHTTP(w, r)
	})
}

func noStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

func (s *server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)
		// The route pattern, not the path: some paths hold a secret.
		s.log.Info("request",
			"id", middleware.GetReqID(r.Context()),
			"method", r.Method,
			"route", chi.RouteContext(r.Context()).RoutePattern(),
			"status", ww.Status(),
			"duration", time.Since(started))
	})
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	// The status is already sent, so a failed write cannot be reported.
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

// reply sends a result, or explains the error.
func (s *server) reply(w http.ResponseWriter, r *http.Request, body any, err error) {
	var problem *app.Error
	switch {
	case err == nil && body == nil:
		w.WriteHeader(http.StatusNoContent)
	case err == nil:
		writeJSON(w, http.StatusOK, body)
	case errors.As(err, &problem):
		status := map[app.Reason]int{
			app.Invalid:  http.StatusUnprocessableEntity,
			app.NotFound: http.StatusNotFound,
			app.Conflict: http.StatusConflict,
		}[problem.Reason]
		writeError(w, status, problem.Message)
	case errors.Is(err, context.Canceled):
		// They have gone, so there is nobody to tell.
	default:
		s.log.Error("request failed", "id", middleware.GetReqID(r.Context()), "error", err)
		writeError(w, http.StatusInternalServerError, "Something went wrong. Try again.")
	}
}

// read decodes the request body into v. On failure it replies and returns
// false.
func read(w http.ResponseWriter, r *http.Request, v any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	d.DisallowUnknownFields()
	err := d.Decode(v)
	if err == nil && d.Decode(&struct{}{}) != io.EOF {
		err = errors.New("more than one value")
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, "That request could not be read: "+err.Error())
		return false
	}
	return true
}

// id reads the {id} in the address. On failure it replies and returns false.
func id(w http.ResponseWriter, r *http.Request) (int64, bool) {
	n, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "There is nothing at this address.")
		return 0, false
	}
	return n, true
}
