package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"net/mail"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/alexedwards/argon2id"
	"github.com/jackc/pgx/v5"

	"github.com/morganzwest/hoursettle/internal/store"
)

const (
	inviteLasts = 7 * 24 * time.Hour
	resetLasts  = 24 * time.Hour
)

// NeedsSetup reports whether nobody has set Hoursettle up yet.
func (a *App) NeedsSetup(ctx context.Context) (bool, error) {
	n, err := a.q.CountUsers(ctx)
	return n == 0, err
}

// SetupInput creates the first admin.
type SetupInput struct {
	Company  string `json:"company"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

// Setup names the company and creates its first admin. It works only once.
func (a *App) Setup(ctx context.Context, in SetupInput) (User, error) {
	if err := text(&in.Company, "your company name", 100); err != nil {
		return User{}, err
	}
	params, err := newUser(ctx, in.Name, in.Email, in.Password, Admin)
	if err != nil {
		return User{}, err
	}
	var user User
	err = a.tx(ctx, func(q *store.Queries) error {
		if err := q.LockUsers(ctx); err != nil {
			return err
		}
		if n, err := q.CountUsers(ctx); err != nil {
			return err
		} else if n > 0 {
			return conflict("Hoursettle is already set up. Sign in instead.")
		}
		if err := q.CreateSettings(ctx, in.Company); err != nil {
			return err
		}
		params.CreatedAt = a.now()
		row, err := q.CreateUser(ctx, params)
		if err != nil {
			return err
		}
		if user, err = a.user(ctx, q, row); err != nil {
			return err
		}
		return a.record(As(ctx, user), q, AreaCompany, "Set up Hoursettle for %s", in.Company)
	})
	return user, err
}

func newUser(ctx context.Context, name, email, password, role string) (store.CreateUserParams, error) {
	var p store.CreateUserParams
	if err := text(&name, "your name", 100); err != nil {
		return p, err
	}
	email, err := checkEmail(email)
	if err != nil {
		return p, err
	}
	hash, err := hashPassword(ctx, password)
	if err != nil {
		return p, err
	}
	return store.CreateUserParams{Email: email, Name: name, PasswordHash: &hash, Role: role}, nil
}

func checkEmail(email string) (string, error) {
	email = strings.TrimSpace(email)
	parsed, err := mail.ParseAddress(email)
	if err != nil || parsed.Address != email || len(email) > 254 {
		return "", invalid("Enter an email address like name@example.com.")
	}
	return email, nil
}

func hashPassword(ctx context.Context, password string) (string, error) {
	if n := utf8.RuneCountInString(password); n < 10 {
		return "", invalid("Use a password of at least 10 characters.")
	} else if n > 200 {
		return "", invalid("Use a password of 200 characters or fewer.")
	}
	done, err := hashing.start(ctx)
	if err != nil {
		return "", err
	}
	defer done()
	return argon2id.CreateHash(password, argon2id.DefaultParams)
}

// hashing is a turn at working on a password. Each takes 64 MB, so many at
// once would use up the server's memory.
var hashing = newTurns(min(max(runtime.GOMAXPROCS(0)/2, 2), 4), 40, 5*time.Second)

// turns lets a few run at once and a few more wait, for a short time. Without
// an end to the waiting, a flood of wrong passwords would keep everyone out
// long after it stopped.
type turns struct {
	running, waiting chan struct{}
	wait             time.Duration
}

func newTurns(running, waiting int, wait time.Duration) turns {
	return turns{make(chan struct{}, running), make(chan struct{}, waiting), wait}
}

var errBusy = &Error{Unavailable, "Too many people are signing in at the moment. Wait a few seconds, then try again."}

// start waits for a turn. Whoever gets one must call done.
func (t turns) start(ctx context.Context) (done func(), err error) {
	select {
	case t.waiting <- struct{}{}:
		defer func() { <-t.waiting }()
	default:
		return nil, errBusy
	}
	timeout := time.NewTimer(t.wait)
	defer timeout.Stop()
	select {
	case t.running <- struct{}{}:
		return func() { <-t.running }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timeout.C:
		return nil, errBusy
	}
}

func matches(ctx context.Context, password, hash string) (bool, error) {
	done, err := hashing.start(ctx)
	if err != nil {
		return false, err
	}
	defer done()
	return argon2id.ComparePasswordAndHash(password, hash)
}

// nobody is a hash to check against when the email is unknown, so that a
// wrong email takes as long to reject as a wrong password.
var nobody, _ = argon2id.CreateHash(rand.Text(), argon2id.DefaultParams)

// User returns one user.
func (a *App) User(ctx context.Context, id int64) (User, error) {
	row, err := a.q.GetUser(ctx, id)
	if err != nil {
		return User{}, missing(err, "person")
	}
	return a.user(ctx, a.q, row)
}

// Invite is a sign-up link that has not been used.
type Invite struct {
	ID        int64     `json:"id"`
	Email     string    `json:"email"`
	Role      string    `json:"role"`
	ExpiresAt time.Time `json:"expiresAt"`
	Team      string    `json:"team"` // empty for none
	// EmailStatus is what became of the email with their link, if there was one.
	EmailStatus  string `json:"emailStatus,omitempty"`
	EmailProblem string `json:"emailProblem,omitempty"`
}

// Person is a user as shown to those who manage them.
type Person struct {
	User
	// Protection is how they sign in, for admins only.
	Protection *Protection `json:"protection,omitempty"`
}

// Protection is the ways a person can sign in.
type Protection struct {
	Password bool  `json:"password"`
	Passkeys int64 `json:"passkeys"`
	Codes    bool  `json:"codes"`
	SSO      bool  `json:"sso"`
	SCIM     bool  `json:"scim"` // managed by the identity provider
}

// People is everyone with an account, and for admins, everyone invited.
type People struct {
	Users   []Person `json:"users"`
	Invites []Invite `json:"invites"`
}

// People lists everyone. Only admins see invites and how people sign in.
func (a *App) People(ctx context.Context, u User) (People, error) {
	out := People{Users: []Person{}, Invites: []Invite{}}
	rows, err := a.q.ListUsers(ctx)
	if err != nil {
		return out, err
	}
	protection := map[int64]*Protection{}
	if u.Can(ScopeAdmin) {
		list, err := a.q.ListProtection(ctx)
		if err != nil {
			return out, err
		}
		for _, p := range list {
			protection[p.ID] = &Protection{p.HasPassword, p.Passkeys, p.Codes, p.Sso, p.Scim}
		}
		invites, err := a.q.ListInvites(ctx, a.now())
		if err != nil {
			return out, err
		}
		for _, i := range invites {
			out.Invites = append(out.Invites, Invite(i))
		}
	}
	for _, row := range rows {
		user, err := a.user(ctx, a.q, row)
		if err != nil {
			return out, err
		}
		out.Users = append(out.Users, Person{user, protection[row.ID]})
	}
	return out, nil
}

func checkRole(role string) error {
	if role != Member && role != Manager && role != Admin {
		return invalid("Choose member, manager or admin.")
	}
	return nil
}

// Invite makes a link that lets someone create an account. They join a team
// too if one is given. Inviting the same email again replaces the earlier
// link. It is emailed if send is true, and otherwise its secret is returned.
func (a *App) Invite(ctx context.Context, email, role string, team *int64, send bool) (string, error) {
	email, err := checkEmail(email)
	if err != nil {
		return "", err
	}
	if err := checkRole(role); err != nil {
		return "", err
	}
	if team != nil {
		if _, err := a.q.GetTeam(ctx, *team); err != nil {
			return "", missing(err, "team")
		}
	}
	if _, err := a.q.GetUserByEmail(ctx, email); err == nil {
		return "", conflict("%s already has an account.", email)
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	return a.createLink(ctx, store.CreateLinkParams{Email: email, Role: role, TeamID: team, ExpiresAt: a.now().Add(inviteLasts)},
		"Invited "+email+" as "+roleName(role), mailIf(send, mailInvite))
}

// ResetPassword makes a link that lets a user choose a new password. Their
// current one works until then. The link is emailed if send is true, and
// otherwise its secret is returned.
func (a *App) ResetPassword(ctx context.Context, userID int64, send bool) (string, error) {
	user, err := a.User(ctx, userID)
	if err != nil {
		return "", err
	}
	signIn, err := a.q.GetAuth(ctx)
	if err != nil {
		return "", err
	}
	if !signIn.PasswordOn {
		return "", conflict("Passwords are turned off, so there is none to choose. %s signs in another way.", user.Name)
	}
	return a.createLink(ctx, store.CreateLinkParams{
		Email: user.Email, Role: user.Role, UserID: &user.ID, ExpiresAt: a.now().Add(resetLasts),
	}, "Made a password reset link for "+user.Name, mailIf(send, mailReset))
}

func mailIf(send bool, kind string) string {
	if send {
		return kind
	}
	return ""
}

func roleName(role string) string {
	if role == Admin {
		return "an admin"
	}
	return "a " + role
}

// oneTime is a link that works once. Only its hash is stored.
type oneTime struct {
	secret string
	hash   []byte
}

func newLink() oneTime {
	secret := rand.Text()
	return oneTime{secret, hashSecret(secret)}
}

// createLink emails the link as the kind given, or returns its secret if that
// is empty.
func (a *App) createLink(ctx context.Context, p store.CreateLinkParams, summary, mail string) (string, error) {
	link := newLink()
	p.TokenHash = link.hash
	err := a.tx(ctx, func(q *store.Queries) error {
		if err := q.DeleteLinksFor(ctx, store.DeleteLinksForParams{Lower: p.Email, UserID: p.UserID}); err != nil {
			return err
		}
		if err := q.CreateLink(ctx, p); err != nil {
			return err
		}
		if mail != "" {
			if err := a.mailLink(ctx, q, mail, p.Email, link.secret); err != nil {
				return err
			}
		}
		return a.record(ctx, q, AreaPeople, "%s", summary)
	})
	return a.handOver(link, mail, err)
}

// handOver returns a link's secret, unless it was emailed: then nobody else
// needs it.
func (a *App) handOver(link oneTime, mail string, err error) (string, error) {
	if err != nil || mail == "" {
		return link.secret, err
	}
	a.wake()
	return "", nil
}

func hashSecret(secret string) []byte {
	sum := sha256.Sum256([]byte(secret))
	return sum[:]
}

// CancelInvite stops an invite link from working.
func (a *App) CancelInvite(ctx context.Context, id int64) error {
	return a.tx(ctx, func(q *store.Queries) error {
		email, err := q.DeleteInvite(ctx, id)
		if err != nil {
			return missing(err, "invite")
		}
		return a.record(ctx, q, AreaPeople, "Cancelled the invite for %s", email)
	})
}

// Link describes a one-time link to the person opening it.
type Link struct {
	Email string `json:"email"`
	Reset bool   `json:"reset"`
	// Options is how they can sign in: with passwords off, an invite is
	// accepted by signing in with SSO instead.
	Options SignInOptions `json:"options"`
}

var errLink = &Error{NotFound, "This link has expired or has already been used. Ask an admin for a new one."}

// Link looks up a one-time link without using it.
func (a *App) Link(ctx context.Context, secret string) (Link, error) {
	row, err := a.q.GetLink(ctx, store.GetLinkParams{TokenHash: hashSecret(secret), ExpiresAt: a.now()})
	if errors.Is(err, pgx.ErrNoRows) {
		return Link{}, errLink
	}
	if err != nil {
		return Link{}, err
	}
	options, err := a.SignInOptions(ctx)
	return Link{row.Email, row.UserID != nil, options}, err
}

// UseLink creates the invited account, or sets the new password. The caller
// must then ask NextStep whether that is enough to sign in.
func (a *App) UseLink(ctx context.Context, secret, name, password string) (User, error) {
	link, err := a.Link(ctx, secret)
	if err != nil {
		return User{}, err
	}
	if !link.Options.Password {
		return User{}, errPasswordsOff
	}
	var params store.CreateUserParams
	if link.Reset {
		var hash string
		hash, err = hashPassword(ctx, password)
		params.PasswordHash = &hash
	} else {
		params, err = newUser(ctx, name, link.Email, password, Member)
	}
	if err != nil {
		return User{}, err
	}

	var user User
	err = a.tx(ctx, func(q *store.Queries) error {
		// First, as whoever turns an account off does, and then deletes its links.
		if err := q.LockUsers(ctx); err != nil {
			return err
		}
		row, err := q.TakeLink(ctx, store.TakeLinkParams{TokenHash: hashSecret(secret), ExpiresAt: a.now()})
		if errors.Is(err, pgx.ErrNoRows) {
			return errLink
		} else if err != nil {
			return err
		}
		var created store.User
		if row.UserID != nil {
			if err := q.SetPassword(ctx, store.SetPasswordParams{ID: *row.UserID, PasswordHash: params.PasswordHash}); err != nil {
				return err
			}
			// They may have asked for more than one.
			if err := q.DeleteLinksFor(ctx, store.DeleteLinksForParams{Lower: row.Email, UserID: row.UserID}); err != nil {
				return err
			}
			created, err = q.GetUser(ctx, *row.UserID)
		} else {
			params.Role, params.CreatedAt = row.Role, a.now()
			created, err = q.CreateUser(ctx, params)
			err = taken(err, "That email already has an account.")
			if err == nil && row.TeamID != nil {
				err = q.AddTeamMember(ctx, store.AddTeamMemberParams{TeamID: *row.TeamID, UserID: created.ID})
			}
		}
		if err == nil && !created.Active {
			err = errAccountOff
		}
		if err != nil {
			return err
		}
		if user, err = a.user(ctx, q, created); err != nil {
			return err
		}
		summary := "Accepted an invite as " + roleName(user.Role)
		if row.UserID != nil {
			summary = "Chose a new password from a reset link"
		}
		return a.record(As(ctx, user), q, AreaPeople, "%s", summary)
	})
	return user, err
}

// UpdateAccess changes a user's role, or turns their account on or off.
func (a *App) UpdateAccess(ctx context.Context, id int64, role string, active bool) error {
	if err := checkRole(role); err != nil {
		return err
	}
	return a.tx(ctx, func(q *store.Queries) error {
		// Stops two admins demoting each other at the same moment.
		if err := q.LockUsers(ctx); err != nil {
			return err
		}
		old, err := q.GetUser(ctx, id)
		if err != nil {
			return missing(err, "person")
		}
		if err := q.UpdateUserAccess(ctx, store.UpdateUserAccessParams{ID: id, Role: role, Active: active}); err != nil {
			return err
		}
		if !active {
			if err := a.dropCalendar(ctx, q, id); err != nil {
				return err
			}
		}
		if err := keepAdmin(ctx, q); err != nil {
			return err
		}
		if old.Role != role {
			if err := a.record(ctx, q, AreaPeople, "Made %s %s instead of %s", old.Name, roleName(role), roleName(old.Role)); err != nil {
				return err
			}
		}
		if old.Active && !active {
			// Turning it back on later must not bring an old link back.
			if err := q.DeleteLinksFor(ctx, store.DeleteLinksForParams{Lower: old.Email, UserID: &id}); err != nil {
				return err
			}
		}
		if old.Active != active {
			return a.record(ctx, q, AreaPeople, "Turned %s the account of %s", onOff(active), old.Name)
		}
		return nil
	})
}

// keepAdmin refuses a change that would leave nobody in charge.
func keepAdmin(ctx context.Context, q *store.Queries) error {
	n, err := q.CountAdmins(ctx)
	if err == nil && n == 0 {
		err = conflict("There must be at least one active admin.")
	}
	return err
}

// Settings are the company details used on invoices.
type Settings struct {
	CompanyName     string `json:"companyName"`
	Address         string `json:"address"`
	CompanyNumber   string `json:"companyNumber"`
	PaymentDetails  string `json:"paymentDetails"`
	PaymentDays     int32  `json:"paymentDays"`
	TaxLabel        string `json:"taxLabel"`
	TaxNumber       string `json:"taxNumber"`
	TaxRateBasisPts int32  `json:"taxRateBasisPoints"`
	NextInvoice     int32  `json:"nextInvoice"`
}

// Settings returns the company details.
func (a *App) Settings(ctx context.Context) (Settings, error) {
	s, err := a.q.GetSettings(ctx)
	return toSettings(s), err
}

func toSettings(s store.Setting) Settings {
	return Settings{
		CompanyName: s.CompanyName, Address: s.Address, CompanyNumber: s.CompanyNumber, PaymentDetails: s.PaymentDetails,
		PaymentDays: s.PaymentDays, TaxLabel: s.TaxLabel, TaxNumber: s.TaxNumber, TaxRateBasisPts: s.TaxRateBp, NextInvoice: s.NextInvoice,
	}
}

var errPaymentDays = invalid("Payment days must be from 0 to 365.")

const maxInvoiceNumber = 99_999_999

func (s *Settings) check() error {
	for _, err := range []error{
		text(&s.CompanyName, "your company name", 100),
		optional(&s.Address, "the address", 500),
		optional(&s.CompanyNumber, "the company number", 40),
		optional(&s.PaymentDetails, "the payment details", 1000),
		text(&s.TaxLabel, "a name for the tax", 20),
		optional(&s.TaxNumber, "the tax number", 40),
	} {
		if err != nil {
			return err
		}
	}
	if s.PaymentDays < 0 || s.PaymentDays > 365 {
		return errPaymentDays
	}
	if s.TaxRateBasisPts < 0 || s.TaxRateBasisPts > 100_00 {
		return invalid("The tax rate must be from 0%% to 100%%.")
	}
	if s.NextInvoice < 1 || s.NextInvoice > maxInvoiceNumber {
		return invalid("The next invoice number must be from 1 to %d.", maxInvoiceNumber)
	}
	return nil
}

// UpdateSettings changes the company details. Issued invoices keep the old ones.
func (a *App) UpdateSettings(ctx context.Context, s Settings) error {
	if err := s.check(); err != nil {
		return err
	}
	return a.tx(ctx, func(q *store.Queries) error {
		// Issuing an invoice waits for this lock, so the number stays free.
		row, err := q.LockSettings(ctx)
		if err != nil {
			return err
		}
		last, err := q.LastInvoiceNumber(ctx)
		if err != nil {
			return err
		}
		if s.NextInvoice <= last {
			return conflict("Invoice %04d has been issued, so the next number must be %d or higher.", last, last+1)
		}
		old := toSettings(row)
		err = q.UpdateSettings(ctx, store.UpdateSettingsParams{
			CompanyName: s.CompanyName, Address: s.Address, PaymentDetails: s.PaymentDetails, PaymentDays: s.PaymentDays,
			TaxLabel: s.TaxLabel, TaxRateBp: s.TaxRateBasisPts, CompanyNumber: s.CompanyNumber, TaxNumber: s.TaxNumber, NextInvoice: s.NextInvoice,
		})
		if err != nil {
			return err
		}
		var what changes
		what.add(old.CompanyName != s.CompanyName, "name")
		what.add(old.Address != s.Address, "address")
		what.add(old.CompanyNumber != s.CompanyNumber, "company number")
		what.add(old.PaymentDetails != s.PaymentDetails, "payment details")
		what.add(old.PaymentDays != s.PaymentDays, "payment days")
		what.add(old.TaxLabel != s.TaxLabel || old.TaxNumber != s.TaxNumber || old.TaxRateBasisPts != s.TaxRateBasisPts, "tax")
		what.add(old.NextInvoice != s.NextInvoice, "next invoice number")
		if len(what) == 0 {
			return nil
		}
		return a.record(ctx, q, AreaCompany, "Changed the company's %s", what)
	})
}
