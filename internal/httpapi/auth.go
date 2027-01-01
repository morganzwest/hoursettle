package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/morganzwest/hoursettle/internal/app"
)

// What a session holds. Someone part way through signing in has only the
// pending keys, and can do nothing else until they finish.
const (
	userKey    = "user"
	versionKey = "version"
	methodKey  = "method" // how they signed in
	sinceKey   = "since"  // when they signed in

	pendingKey        = "pending" // right password, code still to come
	pendingVersionKey = "pending-version"
	pendingSinceKey   = "pending-since"

	passkeyKey = "passkey" // state while the browser asks for a passkey
	oidcKey    = "oidc"    // state while they are at the identity provider
	samlKey    = "saml"
	nextKey    = "next"   // where to go after SSO
	noticeKey  = "notice" // why SSO failed, shown once
)

const (
	pendingLasts = 10 * time.Minute
	recentLasts  = 15 * time.Minute
)

type contextKey struct{}

// currentUser returns the signed-in user. Use it only behind requireUser.
func currentUser(r *http.Request) app.User {
	return r.Context().Value(contextKey{}).(app.User)
}

// load returns the user a session points to, or nil if they should no longer
// be let in.
func (s *server) load(ctx context.Context, idKey, version string) (*app.User, error) {
	id := s.sessions.GetInt64(ctx, idKey)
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
	if !user.Active || user.SessionVersion != s.sessions.GetInt32(ctx, version) {
		return nil, nil
	}
	return &user, nil
}

// signedIn returns the session's user, or nil if nobody is signed in.
func (s *server) signedIn(ctx context.Context) (*app.User, error) {
	return s.load(ctx, userKey, versionKey)
}

// pending returns the user who has given their password but not a code.
func (s *server) pending(ctx context.Context) (*app.User, error) {
	if s.app.Now().Sub(time.Unix(s.sessions.GetInt64(ctx, pendingSinceKey), 0)) > pendingLasts {
		return nil, nil
	}
	return s.load(ctx, pendingKey, pendingVersionKey)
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
		ctx := context.WithValue(app.As(r.Context(), *user), contextKey{}, *user)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func require(scope app.Scope) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !currentUser(r).Can(scope) {
				writeError(w, http.StatusForbidden, "You do not have access to that.")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// requireRecent protects changes to how people sign in, so that finding an
// unlocked computer is not enough to take over an account.
func (s *server) requireRecent(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.app.Now().Sub(time.Unix(s.sessions.GetInt64(r.Context(), sinceKey), 0)) > recentLasts {
			writeJSON(w, http.StatusForbidden, map[string]string{
				"error": "Sign in again to change this. It has been a while since you did.", "code": "recent",
			})
			return
		}
		next.ServeHTTP(w, r)
	})
}

type sessionBody struct {
	NeedsSetup bool      `json:"needsSetup"`
	User       *app.User `json:"user"`
	// Logo is the version of the company's logo, if it has one.
	Logo string `json:"logo,omitempty"`
	// Step is what is left to do before they are signed in.
	Step string `json:"step,omitempty"`
	// Options and Notice are for the sign-in page.
	Options *app.SignInOptions `json:"options,omitempty"`
	Notice  string             `json:"notice,omitempty"`
	Portal  bool               `json:"portal,omitempty"` // clients can sign in elsewhere
	Email   bool               `json:"email"`            // links can be emailed
	// Reminders is whether the company sends them about late invoices.
	Reminders bool `json:"reminders,omitempty"`
	// Time is which ways to log and check time are on for them.
	Time *app.TimeFeatures `json:"time,omitempty"`
}

func (s *server) session(w http.ResponseWriter, r *http.Request) {
	body, err := s.describeSession(r.Context())
	s.reply(w, r, body, err)
}

func (s *server) describeSession(ctx context.Context) (sessionBody, error) {
	var body sessionBody
	var err error
	if body.Logo, err = s.app.LogoVersion(ctx); err != nil {
		return body, err
	}
	var reminders bool
	if body.Email, reminders, err = s.app.EmailOn(ctx); err != nil {
		return body, err
	}
	if body.User, err = s.signedIn(ctx); err != nil || body.User != nil {
		if err == nil {
			body.Reminders = reminders && body.User.Can(app.ScopeBilling)
			var features app.TimeFeatures
			features, err = s.app.TimeFeatures(ctx, *body.User)
			body.Time = &features
		}
		return body, err
	}
	if body.NeedsSetup, err = s.app.NeedsSetup(ctx); err != nil || body.NeedsSetup {
		return body, err
	}
	options, err := s.app.SignInOptions(ctx)
	if err != nil {
		return body, err
	}
	brand, err := s.app.PortalBrand(ctx)
	if err != nil {
		return body, err
	}
	body.Portal = brand.Open
	body.Options, body.Notice = &options, s.sessions.PopString(ctx, noticeKey)
	if user, err := s.pending(ctx); err != nil {
		return body, err
	} else if user != nil {
		body.Step, err = s.app.NextStep(ctx, *user)
		return body, err
	}
	return body, nil
}

// begin starts a signed-in session.
func (s *server) begin(ctx context.Context, user app.User, method string) error {
	// A new token stops a session planted beforehand from being used.
	if err := s.sessions.RenewToken(ctx); err != nil {
		return err
	}
	for _, key := range []string{pendingKey, pendingVersionKey, pendingSinceKey, passkeyKey, oidcKey, samlKey, noticeKey, contactKey, contactVersionKey, accountingKey, accountingNoticeKey} {
		s.sessions.Remove(ctx, key)
	}
	s.sessions.Put(ctx, userKey, user.ID)
	s.sessions.Put(ctx, versionKey, user.SessionVersion)
	s.sessions.Put(ctx, methodKey, method)
	s.sessions.Put(ctx, sinceKey, s.app.Now().Unix())
	return s.app.RecordSignIn(ctx, user, method)
}

// signIn finishes signing in, and replies with the user.
func (s *server) signIn(w http.ResponseWriter, r *http.Request, user app.User, method string, err error) {
	if err == nil {
		err = s.begin(r.Context(), user, method)
	}
	if err != nil {
		s.reply(w, r, nil, err)
		return
	}
	body, err := s.describeSession(r.Context())
	s.reply(w, r, body, err)
}

// afterPassword signs someone in, or asks for their code first.
func (s *server) afterPassword(w http.ResponseWriter, r *http.Request, user app.User, err error) {
	ctx := r.Context()
	var step string
	if err == nil {
		step, err = s.app.NextStep(ctx, user)
	}
	if err != nil || step == "" {
		s.signIn(w, r, user, app.ByPassword, err)
		return
	}
	if err := s.sessions.RenewToken(ctx); err != nil {
		s.reply(w, r, nil, err)
		return
	}
	s.sessions.Remove(ctx, userKey)
	s.sessions.Put(ctx, pendingKey, user.ID)
	s.sessions.Put(ctx, pendingVersionKey, user.SessionVersion)
	s.sessions.Put(ctx, pendingSinceKey, s.app.Now().Unix())
	s.reply(w, r, sessionBody{Step: step}, nil)
}

func (s *server) setup(w http.ResponseWriter, r *http.Request) {
	var in app.SetupInput
	if read(w, r, &in) {
		user, err := s.app.Setup(r.Context(), in)
		s.signIn(w, r, user, app.ByPassword, err)
	}
}

func (s *server) login(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if read(w, r, &in) {
		user, err := s.app.Login(r.Context(), in.Email, in.Password)
		s.afterPassword(w, r, user, err)
	}
}

// waiting returns the user whose code is awaited, if the step is the one they
// are on. On failure it replies and returns false.
func (s *server) waiting(w http.ResponseWriter, r *http.Request, step string) (app.User, bool) {
	user, err := s.pending(r.Context())
	if err != nil {
		s.reply(w, r, nil, err)
		return app.User{}, false
	}
	if user != nil {
		current, err := s.app.NextStep(r.Context(), *user)
		if err != nil {
			s.reply(w, r, nil, err)
			return app.User{}, false
		}
		if current == step {
			return *user, true
		}
	}
	writeError(w, http.StatusUnauthorized, "That took too long. Enter your password again.")
	return app.User{}, false
}

type codeInput struct {
	Code string `json:"code"`
}

func (s *server) loginCode(w http.ResponseWriter, r *http.Request) {
	var in codeInput
	if user, ok := s.waiting(w, r, app.StepCode); ok && read(w, r, &in) {
		s.signIn(w, r, user, app.ByPassword, s.app.CheckCode(r.Context(), user, in.Code))
	}
}

func (s *server) loginEnrol(w http.ResponseWriter, r *http.Request) {
	if user, ok := s.waiting(w, r, app.StepEnrol); ok {
		out, err := s.app.StartCodes(r.Context(), user)
		s.reply(w, r, out, err)
	}
}

type recoveryBody struct {
	RecoveryCodes []string `json:"recoveryCodes"`
}

func (s *server) loginEnrolFinish(w http.ResponseWriter, r *http.Request) {
	var in codeInput
	if user, ok := s.waiting(w, r, app.StepEnrol); ok && read(w, r, &in) {
		codes, err := s.app.FinishCodes(r.Context(), user, in.Code)
		if err == nil {
			err = s.begin(r.Context(), user, app.ByPassword)
		}
		s.reply(w, r, recoveryBody{codes}, err)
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
		// A new password does not replace the second step.
		s.afterPassword(w, r, user, err)
	}
}

// Passkeys.

func (s *server) startPasskey(w http.ResponseWriter, r *http.Request, options any, state []byte, err error) {
	if err == nil {
		s.sessions.Put(r.Context(), passkeyKey, string(state))
	}
	s.reply(w, r, options, err)
}

func (s *server) loginPasskey(w http.ResponseWriter, r *http.Request) {
	options, state, err := s.app.StartPasskeyLogin(r.Context())
	s.startPasskey(w, r, options, state, err)
}

func (s *server) loginPasskeyFinish(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Response json.RawMessage `json:"response"`
	}
	if read(w, r, &in) {
		state := s.sessions.PopString(r.Context(), passkeyKey)
		user, err := s.app.FinishPasskeyLogin(r.Context(), []byte(state), in.Response)
		s.signIn(w, r, user, app.ByPasskey, err)
	}
}

func (s *server) addPasskey(w http.ResponseWriter, r *http.Request) {
	options, state, err := s.app.StartPasskey(r.Context(), currentUser(r))
	s.startPasskey(w, r, options, state, err)
}

func (s *server) addPasskeyFinish(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name     string          `json:"name"`
		Response json.RawMessage `json:"response"`
	}
	if read(w, r, &in) {
		state := s.sessions.PopString(r.Context(), passkeyKey)
		s.reply(w, r, nil, s.app.FinishPasskey(r.Context(), currentUser(r), in.Name, []byte(state), in.Response))
	}
}

func (s *server) deletePasskey(w http.ResponseWriter, r *http.Request) {
	if id, ok := id(w, r); ok {
		s.reply(w, r, nil, s.app.DeletePasskey(r.Context(), currentUser(r), id))
	}
}

// A user's own account.

func (s *server) account(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.Account(r.Context(), currentUser(r))
	s.reply(w, r, out, err)
}

func (s *server) changePassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if read(w, r, &in) {
		user, err := s.app.ChangePassword(r.Context(), currentUser(r), in.Current, in.New)
		if err == nil {
			// Every other session has ended. This one carries on.
			if err = s.sessions.RenewToken(r.Context()); err == nil {
				s.sessions.Put(r.Context(), versionKey, user.SessionVersion)
			}
		}
		s.reply(w, r, nil, err)
	}
}

func (s *server) addCodes(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.StartCodes(r.Context(), currentUser(r))
	s.reply(w, r, out, err)
}

func (s *server) addCodesFinish(w http.ResponseWriter, r *http.Request) {
	var in codeInput
	if read(w, r, &in) {
		codes, err := s.app.FinishCodes(r.Context(), currentUser(r), in.Code)
		s.reply(w, r, recoveryBody{codes}, err)
	}
}

func (s *server) deleteCodes(w http.ResponseWriter, r *http.Request) {
	s.reply(w, r, nil, s.app.RemoveCodes(r.Context(), currentUser(r)))
}

func (s *server) newRecoveryCodes(w http.ResponseWriter, r *http.Request) {
	codes, err := s.app.NewRecoveryCodes(r.Context(), currentUser(r))
	s.reply(w, r, recoveryBody{codes}, err)
}

// SSO. The browser visits these addresses itself, so they answer by sending
// it somewhere, and leave a notice for the sign-in page if something is wrong.

// localPath returns an address within the app, or / for anything else.
func localPath(path string) string {
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") || strings.ContainsAny(path, "\\\r\n\t") {
		return "/"
	}
	return path
}

func (s *server) leave(w http.ResponseWriter, r *http.Request, address string, err error) {
	if err != nil {
		var problem *app.Error
		message := "Something went wrong. Try again."
		if errors.As(err, &problem) {
			message = problem.Message
		} else {
			s.log.Error("SSO failed", "error", err)
		}
		s.sessions.Put(r.Context(), noticeKey, message)
		address = "/login"
	}
	http.Redirect(w, r, address, http.StatusSeeOther)
}

// arrive finishes signing in with SSO. The provider decides whether to ask
// for a second step, so no code is asked for here.
func (s *server) arrive(w http.ResponseWriter, r *http.Request, user app.User, method string, err error) {
	next := localPath(s.sessions.PopString(r.Context(), nextKey))
	if err == nil {
		err = s.begin(r.Context(), user, method)
	}
	s.leave(w, r, next, err)
}

func (s *server) oidcStart(w http.ResponseWriter, r *http.Request) {
	address, flow, err := s.app.StartOIDC(r.Context())
	if err == nil {
		var state []byte
		if state, err = json.Marshal(flow); err == nil {
			s.sessions.Put(r.Context(), oidcKey, string(state))
			s.sessions.Put(r.Context(), nextKey, r.URL.Query().Get("next"))
		}
	}
	s.leave(w, r, address, err)
}

func (s *server) oidcFinish(w http.ResponseWriter, r *http.Request) {
	var flow app.OIDCFlow
	// Nothing stored leaves the flow empty, which is refused.
	_ = json.Unmarshal([]byte(s.sessions.PopString(r.Context(), oidcKey)), &flow)
	query := r.URL.Query()
	user, err := s.app.FinishOIDC(r.Context(), flow, query.Get("state"), query.Get("code"))
	s.arrive(w, r, user, app.ByOIDC, err)
}

func (s *server) samlMetadata(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.SAMLMetadata()
	if err != nil {
		s.reply(w, r, nil, err)
		return
	}
	w.Header().Set("Content-Type", "application/samlmetadata+xml")
	w.Header().Set("Content-Disposition", `attachment; filename="hoursettle-saml.xml"`)
	_, _ = w.Write(out)
}

func (s *server) samlStart(w http.ResponseWriter, r *http.Request) {
	address, relay, err := s.app.StartSAML(r.Context())
	if err == nil {
		s.sessions.Put(r.Context(), samlKey, relay)
		s.sessions.Put(r.Context(), nextKey, r.URL.Query().Get("next"))
	}
	s.leave(w, r, address, err)
}

func (s *server) samlAnswer(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 256<<10) // real answers are a few KB
	if err := r.ParseForm(); err != nil {
		writeError(w, http.StatusBadRequest, "That request could not be read.")
		return
	}
	if err := s.app.AnswerSAML(r.Context(), r); err != nil {
		var problem *app.Error
		if !errors.As(err, &problem) {
			s.reply(w, r, nil, err)
			return
		}
	}
	// The cookie is missing from a post that began on another site, so carry
	// on in a request that has it. If the answer was refused there is nothing
	// waiting, and that request says so.
	http.Redirect(w, r, "/api/sso/saml/finish", http.StatusSeeOther)
}

func (s *server) samlFinish(w http.ResponseWriter, r *http.Request) {
	user, err := s.app.FinishSAML(r.Context(), s.sessions.PopString(r.Context(), samlKey))
	s.arrive(w, r, user, app.BySAML, err)
}
