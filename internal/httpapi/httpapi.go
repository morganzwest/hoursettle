// Package httpapi serves the Hoursettle HTTP API and the web app.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net"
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

	// HTTPS is true if people reach the server over HTTPS.
	HTTPS bool
	// BehindProxy is true if every request comes through a proxy that adds
	// the visitor's address to X-Forwarded-For. Without a proxy, a visitor
	// could write anything there.
	BehindProxy bool
}

type server struct {
	app      *app.App
	sessions *scs.SessionManager
	log      *slog.Logger
}

// New returns every route.
//
// Each one belongs to a scope, which says who may use it. What a route in the
// clients scope returns also depends on which clients the user's teams look
// after, and whether those teams see money: internal/app decides that.
func New(c Config) http.Handler {
	s := &server{c.App, c.Sessions, c.Log}
	r := chi.NewRouter()
	if c.BehindProxy {
		r.Use(realAddress)
	}
	r.Use(middleware.RequestID, s.logRequests, middleware.Recoverer, secureHeaders(c.HTTPS))

	r.Get("/healthz", s.health)
	r.Route("/scim/v2", s.scimRoutes)
	r.Route("/v1", s.v1Routes)
	r.Route("/api", func(r chi.Router) {
		sameSite := http.NewCrossOriginProtection()
		// A SAML provider answers by having the browser post a form here from
		// its own site. Nobody is signed in by this request alone.
		sameSite.AddInsecureBypassPattern("POST /api/sso/saml/acs")
		r.Use(sameSite.Handler, s.sessions.LoadAndSave, noStore)
		r.NotFound(func(w http.ResponseWriter, _ *http.Request) {
			writeError(w, http.StatusNotFound, "There is nothing at this address.")
		})
		r.MethodNotAllowed(func(w http.ResponseWriter, _ *http.Request) {
			writeError(w, http.StatusMethodNotAllowed, "That is not possible at this address.")
		})

		r.Get("/session", s.session)
		r.Post("/logout", s.logout)
		r.Get("/sso/saml/metadata", s.samlMetadata)
		r.Get("/logo", s.logo)
		r.Get("/portal/session", s.portalSession)
		r.With(slowDown(600)).Post("/stripe/webhook", s.stripeWebhook) // signed by Stripe
		r.Group(func(r chi.Router) {
			r.Use(slowDown(20)) // for anyone guessing
			r.Post("/setup", s.setup)
			r.Post("/login", s.login)
			r.Post("/login/code", s.loginCode)
			r.Post("/login/enrol/finish", s.loginEnrolFinish)
			r.Get("/links/{secret}", s.link)
			r.Post("/links/{secret}", s.useLink)
			r.Post("/portal/login", s.portalLogin)
			r.Get("/portal/links/{secret}", s.portalLink)
			r.Post("/portal/links/{secret}", s.usePortalLink)
			r.Post("/forgot", s.forgot)
			r.Post("/portal/forgot", s.portalForgot)
		})
		r.Group(func(r chi.Router) {
			r.Use(slowDown(120)) // nothing to guess, but no reason to do more
			r.Post("/login/enrol", s.loginEnrol)
			r.Post("/login/passkey", s.loginPasskey)
			r.Post("/login/passkey/finish", s.loginPasskeyFinish)
			r.Get("/sso/oidc", s.oidcStart)
			r.Get("/sso/oidc/callback", s.oidcFinish)
			r.Get("/sso/saml", s.samlStart)
			r.Post("/sso/saml/acs", s.samlAnswer)
			r.Get("/sso/saml/finish", s.samlFinish)
		})

		// Portal: people at a client, for that client's own work.
		r.Group(func(r chi.Router) {
			r.Use(s.requireContact)
			r.With(slowDownContact(5)).Post("/portal/password", s.portalPassword) // it checks the old one
			r.With(s.slowDownEach(20)).Post("/portal/extra/{id}", s.answerExtra)
			r.With(s.slowDownEach(20)).Post("/portal/invoices/{invoice}/pay", s.payInvoice)
			r.Route("/portal", func(r chi.Router) { s.portalRoutes(r, ownClient) })
		})

		r.Group(func(r chi.Router) {
			r.Use(s.requireUser)

			// Work: everyone, for what is theirs.
			r.Group(func(r chi.Router) {
				r.Use(require(app.ScopeWork))
				r.Get("/projects", s.projects)
				r.Get("/balances", s.balances)
				r.Get("/time", s.time)
				r.Post("/time", s.logTime)
				r.Put("/time/{id}", s.changeTime)
				r.Delete("/time/{id}", s.deleteTime)

				r.Get("/week", s.week)
				r.Post("/week/submit", s.submitWeek)
				r.Get("/week/todo", s.todo)
				r.Get("/timer", s.timer)
				r.Post("/timer", s.startTimer)
				r.Put("/timer", s.changeTimer)
				r.Delete("/timer", s.discardTimer)
				r.Post("/timer/stop", s.stopTimer)
				r.Get("/calendar", s.calendar)
				r.With(slowDownPerson(5)).Put("/calendar", s.saveCalendar) // each one has the server fetch it
				r.Delete("/calendar", s.removeCalendar)
				r.With(s.slowDownEach(60)).Get("/calendar/meetings", s.meetings)
				r.With(s.slowDownEach(60)).Post("/calendar/ignore", s.ignoreMeeting)
				r.With(s.slowDownEach(60)).Post("/calendar/restore", s.restoreMeeting)

				r.Get("/account", s.account)
				r.With(slowDownPerson(5)).Post("/account/password", s.changePassword) // it checks the old one
				r.Group(func(r chi.Router) {
					r.Use(s.requireRecent)
					r.Post("/account/passkeys", s.addPasskey)
					r.Post("/account/passkeys/finish", s.addPasskeyFinish)
					r.Delete("/account/passkeys/{id}", s.deletePasskey)
					r.Post("/account/codes", s.addCodes)
					r.Post("/account/codes/finish", s.addCodesFinish)
					r.Delete("/account/codes", s.deleteCodes)
					r.Post("/account/recovery-codes", s.newRecoveryCodes)
				})
			})

			// Clients: people on a sales or customer success team, for that
			// team's clients. Anyone who runs billing, for all of them.
			r.Group(func(r chi.Router) {
				r.Use(require(app.ScopeClients))
				r.Get("/dashboard", s.dashboard)
				r.Get("/clients", s.clients)
				r.Get("/clients/{id}", s.client)
				r.Put("/clients/{id}/teams/{team}", s.assignClient)
				r.Get("/teams", s.teams)
				r.Get("/approvals", s.approvals)
				r.Get("/approvals/week", s.approvalDetail)
				r.With(slowDownPerson(60)).Post("/approvals/approve", s.approveWeek)
				r.With(slowDownPerson(60)).Post("/approvals/return", s.returnWeek)
				r.Get("/agreements/{id}", s.agreement)
				r.Post("/agreements/{id}/replay", s.replay)
				r.Delete("/alerts/{id}", s.stopAlert)
				r.Get("/invoices/{id}", s.invoice)
				r.With(s.slowDownEach(30)).Get("/invoices/{id}/pdf", s.invoicePDF)
			})

			// Billing: managers and admins.
			r.Group(func(r chi.Router) {
				r.Use(require(app.ScopeBilling))
				r.Get("/people", s.people)
				r.Post("/teams", s.createTeam)
				r.Put("/teams/{id}", s.updateTeam)
				r.Delete("/teams/{id}", s.deleteTeam)

				r.Post("/clients", s.createClient)
				r.Put("/clients/{id}", s.updateClient)
				r.Delete("/clients/{id}/teams/{team}", s.unassignClient)

				r.Get("/clients/{id}/portal", s.clientPortal)
				r.Put("/clients/{id}/portal", s.updateClientPortal)
				r.Route("/clients/{id}/portal/preview", func(r chi.Router) { s.portalRoutes(r, id) })
				r.Post("/clients/{id}/contacts", s.inviteContact)
				r.Post("/contacts/{id}/link", s.contactLink)
				r.Delete("/contacts/{id}", s.removeContact)

				r.Post("/projects", s.createProject)
				r.Put("/projects/{id}", s.updateProject)

				r.Get("/agreements", s.agreements)
				r.Post("/agreements", s.createAgreement)
				r.Delete("/agreements/{id}", s.deleteAgreement)
				r.Post("/agreements/{id}/terms", s.changeTerms)
				r.Put("/agreements/{id}/allowance", s.overrideAllowance)
				r.Get("/agreements/{id}/ending", s.ending)
				r.Put("/agreements/{id}/end", s.endAgreement)
				r.Put("/agreements/{id}/invoiced-from", s.setInvoicedFrom)
				r.Post("/agreements/{id}/close", s.closeMonth)
				r.Post("/agreements/{id}/reopen", s.reopenMonth)
				r.Post("/agreements/{id}/invoice", s.invoiceFixedFee)
				r.Post("/agreements/{id}/top-ups", s.topUp)
				r.Delete("/agreements/{id}/top-ups/{block}", s.removeTopUp)

				r.Get("/month-end", s.monthEnd)
				r.Get("/reports/time", s.timeReport)
				r.Get("/reports/time.csv", s.timeCSV)
				r.Get("/reports/agreements", s.agreementReport)
				r.Get("/reports/invoices", s.invoiceReport)
				r.Get("/reports/export.xlsx", s.export)
				r.Get("/reports/saved", s.savedReports)
				r.Post("/reports/saved", s.saveReport)
				r.Delete("/reports/saved/{id}", s.deleteReport)
				r.Get("/invoices", s.invoices)
				r.Get("/invoices.csv", s.invoicesCSV)
				r.Post("/invoices/{id}/issue", s.issueInvoice)
				r.Put("/invoices/{id}/status", s.markInvoice)
				r.Put("/invoices/{id}/draft", s.changeDraft)
				r.Post("/invoices/{id}/combine", s.combineDrafts)
				r.Post("/invoices/{id}/move-out", s.moveOut)
				r.Post("/invoices/{id}/redraft", s.redraft)
				r.Put("/invoices/{id}/options", s.setInvoiceOptions)
				r.Get("/invoices/{id}/email", s.invoiceEmails)
				r.Post("/invoices/{id}/email", s.emailInvoice)
				r.Put("/invoices/{id}/reminders", s.setReminders)
				r.Get("/email-status", s.emailStatus)

				r.Get("/agreements/{id}/extra", s.quoteExtra)
				r.Post("/agreements/{id}/extra", s.askExtra)
				r.Get("/extra", s.recentExtra)
				r.Delete("/extra/{id}", s.withdrawExtra)
				r.Get("/invoices/{id}/payments", s.invoicePayments)
				r.Get("/payment-status", s.paymentStatus)
				r.Post("/payments/{payment}/dealt-with", s.dealWithPayment)
				s.billingConnections(r)
			})

			// Admin: people, sign-in and the company's details.
			r.Group(func(r chi.Router) {
				r.Use(require(app.ScopeAdmin))
				r.Get("/settings", s.settings)
				r.Put("/settings", s.updateSettings)
				r.Put("/logo", s.setLogo)
				r.Delete("/logo", s.deleteLogo)
				r.Get("/portal-settings", s.portalPanel)
				r.Put("/portal-settings", s.updatePortal)
				r.Get("/activity", s.activity)
				r.Get("/time-settings", s.timePanel)
				r.Put("/time-settings", s.updateTimeSettings)
				r.Get("/auth", s.authPanel)
				r.Get("/email", s.emailPanel)
				r.Get("/email/sent", s.sentEmails)
				r.Post("/email/reminders", s.previewReminders)
				r.Post("/email/alerts", s.previewAlerts)
				r.Get("/online-payment", s.stripePanel)
				r.Get("/profit", s.profit)
				r.Get("/costs", s.costs)
				r.Put("/costs/{id}", s.setCost)
				r.Delete("/costs/{id}", s.deleteCost)
				s.adminConnections(r)
				r.Group(func(r chi.Router) {
					r.Use(s.requireRecent)
					r.Put("/email", s.updateEmail)
					r.Put("/online-payment", s.updateStripe)
					r.Post("/email/test", s.testEmail)
					r.Put("/people/{id}", s.updateAccess)
					r.Post("/people/{id}/reset", s.resetPassword)
					r.Post("/people/{id}/reset-sign-in", s.resetSignIn)
					r.Post("/invites", s.invite)
					r.Delete("/invites/{id}", s.cancelInvite)
					r.Put("/auth", s.updateAuth)
					r.Post("/auth/scim-token", s.newSCIMToken)
					r.Put("/auth/groups/{id}", s.linkGroup)
				})
			})
		})
	})
	r.Get("/*", web(c.Web))
	return r
}

// slowDown limits how many requests a minute one address can make.
func slowDown(limit int) func(http.Handler) http.Handler {
	return limitBy(limit, httprate.KeyByIP)
}

// slowDownEach limits whoever is signed in, so that people who share an
// address do not hold each other up.
func (s *server) slowDownEach(limit int) func(http.Handler) http.Handler {
	return limitBy(limit, func(r *http.Request) (string, error) { return s.sessions.Token(r.Context()), nil })
}

// slowDownPerson limits a person, however many times they are signed in.
func slowDownPerson(limit int) func(http.Handler) http.Handler {
	return limitBy(limit, func(r *http.Request) (string, error) { return strconv.FormatInt(currentUser(r).ID, 10), nil })
}

func slowDownContact(limit int) func(http.Handler) http.Handler {
	return limitBy(limit, func(r *http.Request) (string, error) { return strconv.FormatInt(currentContact(r).ID, 10), nil })
}

func limitBy(limit int, key httprate.KeyFunc) func(http.Handler) http.Handler {
	return httprate.Limit(limit, time.Minute, httprate.WithKeyFuncs(key),
		httprate.WithLimitHandler(func(w http.ResponseWriter, _ *http.Request) {
			writeError(w, http.StatusTooManyRequests, "Too many attempts. Wait a minute, then try again.")
		}))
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
			http.Error(w, "The web app has not been built. See docs/DEVELOPING.md.", http.StatusNotFound)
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

// realAddress replaces the proxy's address with the visitor's. The proxy adds
// that to the end of the header, and anything before it came from the visitor.
func realAddress(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if lines := r.Header.Values("X-Forwarded-For"); len(lines) > 0 {
			list := strings.Split(lines[len(lines)-1], ",")
			if ip := net.ParseIP(strings.TrimSpace(list[len(list)-1])); ip != nil {
				r.RemoteAddr = net.JoinHostPort(ip.String(), "0")
			}
		}
		next.ServeHTTP(w, r)
	})
}

func secureHeaders(https bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; "+
				"img-src 'self' data:; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("Referrer-Policy", "no-referrer") // invite links hold a secret
			if https {
				h.Set("Strict-Transport-Security", "max-age=31536000")
			}
			next.ServeHTTP(w, r)
		})
	}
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
			app.Invalid:     http.StatusUnprocessableEntity,
			app.NotFound:    http.StatusNotFound,
			app.Conflict:    http.StatusConflict,
			app.Forbidden:   http.StatusForbidden,
			app.Unavailable: http.StatusServiceUnavailable,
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

// readIfAny is read, for a body that can be left out.
func readIfAny(w http.ResponseWriter, r *http.Request, v any) bool {
	return r.ContentLength == 0 || read(w, r, v)
}

// id reads the {id} in the address. On failure it replies and returns false.
func id(w http.ResponseWriter, r *http.Request) (int64, bool) { return number(w, r, "id") }

func number(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	n, err := strconv.ParseInt(chi.URLParam(r, name), 10, 64)
	if err != nil {
		writeError(w, http.StatusNotFound, "There is nothing at this address.")
		return 0, false
	}
	return n, true
}

// queryNumber reads an optional number after the ? in the address. On failure
// it replies and returns false.
func queryNumber(w http.ResponseWriter, r *http.Request, name string) (*int64, bool) {
	text := r.URL.Query().Get(name)
	if text == "" {
		return nil, true
	}
	n, err := strconv.ParseInt(text, 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "Give "+name+" as a number.")
		return nil, false
	}
	return &n, true
}
