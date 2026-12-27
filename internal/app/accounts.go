package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/alexedwards/argon2id"
	"github.com/jackc/pgx/v5"

	"github.com/morganzwest/hoursettle/internal/store"
)

// Roles a user can have.
const (
	Member  = "member"
	Manager = "manager"
)

const (
	inviteLasts = 7 * 24 * time.Hour
	resetLasts  = 24 * time.Hour
)

// User is a person who can sign in.
type User struct {
	ID     int64  `json:"id"`
	Email  string `json:"email"`
	Name   string `json:"name"`
	Role   string `json:"role"`
	Active bool   `json:"active"`

	// SessionVersion changes when existing sessions should stop working.
	SessionVersion int32 `json:"-"`
}

// IsManager reports whether the user runs billing.
func (u User) IsManager() bool { return u.Role == Manager }

func toUser(u store.User) User {
	return User{u.ID, u.Email, u.Name, u.Role, u.Active, u.SessionVersion}
}

// ErrLogin is returned for a wrong email or password, without saying which.
var ErrLogin = &Error{Invalid, "That email and password do not match."}

// NeedsSetup reports whether nobody has set Hoursettle up yet.
func (a *App) NeedsSetup(ctx context.Context) (bool, error) {
	n, err := a.q.CountUsers(ctx)
	return n == 0, err
}

// SetupInput creates the first manager.
type SetupInput struct {
	Company  string `json:"company"`
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

// Setup names the company and creates its first manager. It works only once.
func (a *App) Setup(ctx context.Context, in SetupInput) (User, error) {
	if err := text(&in.Company, "your company name", 100); err != nil {
		return User{}, err
	}
	params, err := newUser(in.Name, in.Email, in.Password, Manager)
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
		row, err := q.CreateUser(ctx, params)
		user = toUser(row)
		return err
	})
	return user, err
}

func newUser(name, email, password, role string) (store.CreateUserParams, error) {
	var p store.CreateUserParams
	if err := text(&name, "your name", 100); err != nil {
		return p, err
	}
	email, err := checkEmail(email)
	if err != nil {
		return p, err
	}
	hash, err := hashPassword(password)
	if err != nil {
		return p, err
	}
	return store.CreateUserParams{Email: email, Name: name, PasswordHash: hash, Role: role}, nil
}

func checkEmail(email string) (string, error) {
	email = strings.TrimSpace(email)
	parsed, err := mail.ParseAddress(email)
	if err != nil || parsed.Address != email || len(email) > 254 {
		return "", invalid("Enter an email address like name@example.com.")
	}
	return email, nil
}

func hashPassword(password string) (string, error) {
	if n := utf8.RuneCountInString(password); n < 10 {
		return "", invalid("Use a password of at least 10 characters.")
	} else if n > 200 {
		return "", invalid("Use a password of 200 characters or fewer.")
	}
	return argon2id.CreateHash(password, argon2id.DefaultParams)
}

// nobody is a hash to check against when the email is unknown, so that a
// wrong email takes as long to reject as a wrong password.
var nobody, _ = argon2id.CreateHash(rand.Text(), argon2id.DefaultParams)

// Login checks an email and password.
func (a *App) Login(ctx context.Context, email, password string) (User, error) {
	row, err := a.q.GetUserByEmail(ctx, strings.TrimSpace(email))
	hash := row.PasswordHash
	if errors.Is(err, pgx.ErrNoRows) {
		hash = nobody
	} else if err != nil {
		return User{}, err
	}
	match, err := argon2id.ComparePasswordAndHash(password, hash)
	if err != nil {
		return User{}, err
	}
	if !match || !row.Active {
		return User{}, ErrLogin
	}
	return toUser(row), nil
}

// User returns one user.
func (a *App) User(ctx context.Context, id int64) (User, error) {
	row, err := a.q.GetUser(ctx, id)
	return toUser(row), missing(err, "person")
}

// Invite is a sign-up link that has not been used.
type Invite struct {
	ID        int64     `json:"id"`
	Email     string    `json:"email"`
	Role      string    `json:"role"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// Team is everyone with an account, and everyone invited to have one.
type Team struct {
	Users   []User   `json:"users"`
	Invites []Invite `json:"invites"`
}

// Team lists users and open invites.
func (a *App) Team(ctx context.Context) (Team, error) {
	users, err := a.q.ListUsers(ctx)
	if err != nil {
		return Team{}, err
	}
	invites, err := a.q.ListInvites(ctx, a.now())
	if err != nil {
		return Team{}, err
	}
	team := Team{Users: []User{}, Invites: []Invite{}}
	for _, u := range users {
		team.Users = append(team.Users, toUser(u))
	}
	for _, i := range invites {
		team.Invites = append(team.Invites, Invite(i))
	}
	return team, nil
}

func checkRole(role string) error {
	if role != Member && role != Manager {
		return invalid("Choose member or manager.")
	}
	return nil
}

// Invite returns the secret for a link that lets someone create an account.
// Inviting the same email again replaces the earlier link.
func (a *App) Invite(ctx context.Context, email, role string) (string, error) {
	email, err := checkEmail(email)
	if err != nil {
		return "", err
	}
	if err := checkRole(role); err != nil {
		return "", err
	}
	if _, err := a.q.GetUserByEmail(ctx, email); err == nil {
		return "", conflict("%s already has an account.", email)
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	return a.createLink(ctx, store.CreateLinkParams{Email: email, Role: role, ExpiresAt: a.now().Add(inviteLasts)})
}

// ResetPassword returns the secret for a link that lets a user choose a new
// password. Their current one works until then.
func (a *App) ResetPassword(ctx context.Context, userID int64) (string, error) {
	user, err := a.User(ctx, userID)
	if err != nil {
		return "", err
	}
	return a.createLink(ctx, store.CreateLinkParams{
		Email: user.Email, Role: user.Role, UserID: &user.ID, ExpiresAt: a.now().Add(resetLasts),
	})
}

func (a *App) createLink(ctx context.Context, p store.CreateLinkParams) (string, error) {
	secret := rand.Text()
	p.TokenHash = hashSecret(secret)
	return secret, a.tx(ctx, func(q *store.Queries) error {
		if err := q.DeleteLinksFor(ctx, p.Email); err != nil {
			return err
		}
		return q.CreateLink(ctx, p)
	})
}

func hashSecret(secret string) []byte {
	sum := sha256.Sum256([]byte(secret))
	return sum[:]
}

// CancelInvite stops an invite link from working.
func (a *App) CancelInvite(ctx context.Context, id int64) error {
	n, err := a.q.DeleteInvite(ctx, id)
	if err == nil && n == 0 {
		err = pgx.ErrNoRows
	}
	return missing(err, "invite")
}

// Link describes a one-time link to the person opening it.
type Link struct {
	Email string `json:"email"`
	Reset bool   `json:"reset"`
}

var errLink = &Error{NotFound, "This link has expired or has already been used. Ask a manager for a new one."}

// Link looks up a one-time link without using it.
func (a *App) Link(ctx context.Context, secret string) (Link, error) {
	row, err := a.q.GetLink(ctx, store.GetLinkParams{TokenHash: hashSecret(secret), ExpiresAt: a.now()})
	if errors.Is(err, pgx.ErrNoRows) {
		return Link{}, errLink
	}
	return Link{row.Email, row.UserID != nil}, err
}

// UseLink creates the invited account, or sets the new password.
func (a *App) UseLink(ctx context.Context, secret, name, password string) (User, error) {
	link, err := a.Link(ctx, secret)
	if err != nil {
		return User{}, err
	}
	var params store.CreateUserParams
	if link.Reset {
		params.PasswordHash, err = hashPassword(password)
	} else {
		params, err = newUser(name, link.Email, password, Member)
	}
	if err != nil {
		return User{}, err
	}

	var user User
	err = a.tx(ctx, func(q *store.Queries) error {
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
			created, err = q.GetUser(ctx, *row.UserID)
		} else {
			params.Role = row.Role
			created, err = q.CreateUser(ctx, params)
			err = taken(err, "That email already has an account.")
		}
		if err == nil && !created.Active {
			err = conflict("This account is turned off. Ask a manager to turn it back on.")
		}
		user = toUser(created)
		return err
	})
	return user, err
}

// UpdateAccess changes a user's role, or turns their account on or off.
func (a *App) UpdateAccess(ctx context.Context, id int64, role string, active bool) error {
	if err := checkRole(role); err != nil {
		return err
	}
	return a.tx(ctx, func(q *store.Queries) error {
		// Stops two managers demoting each other at the same moment.
		if err := q.LockUsers(ctx); err != nil {
			return err
		}
		if _, err := q.GetUser(ctx, id); err != nil {
			return missing(err, "person")
		}
		if err := q.UpdateUserAccess(ctx, store.UpdateUserAccessParams{ID: id, Role: role, Active: active}); err != nil {
			return err
		}
		n, err := q.CountManagers(ctx)
		if err == nil && n == 0 {
			err = conflict("There must be at least one active manager.")
		}
		return err
	})
}

// Settings are the company details used on invoices.
type Settings struct {
	CompanyName     string `json:"companyName"`
	Address         string `json:"address"`
	PaymentDetails  string `json:"paymentDetails"`
	PaymentDays     int32  `json:"paymentDays"`
	TaxLabel        string `json:"taxLabel"`
	TaxRateBasisPts int32  `json:"taxRateBasisPoints"`
	NextInvoice     int32  `json:"nextInvoice"`
}

// Settings returns the company details.
func (a *App) Settings(ctx context.Context) (Settings, error) {
	s, err := a.q.GetSettings(ctx)
	return Settings{s.CompanyName, s.Address, s.PaymentDetails, s.PaymentDays, s.TaxLabel, s.TaxRateBp, s.NextInvoice}, err
}

// UpdateSettings changes the company details. Issued invoices keep the old ones.
func (a *App) UpdateSettings(ctx context.Context, s Settings) error {
	for _, check := range []error{
		text(&s.CompanyName, "your company name", 100),
		optional(&s.Address, "the address", 500),
		optional(&s.PaymentDetails, "the payment details", 1000),
		text(&s.TaxLabel, "a name for the tax", 20),
	} {
		if check != nil {
			return check
		}
	}
	if s.PaymentDays < 0 || s.PaymentDays > 365 {
		return invalid("Payment days must be from 0 to 365.")
	}
	if s.TaxRateBasisPts < 0 || s.TaxRateBasisPts > 100_00 {
		return invalid("The tax rate must be from 0%% to 100%%.")
	}
	return a.q.UpdateSettings(ctx, store.UpdateSettingsParams{
		CompanyName: s.CompanyName, Address: s.Address, PaymentDetails: s.PaymentDetails,
		PaymentDays: s.PaymentDays, TaxLabel: s.TaxLabel, TaxRateBp: s.TaxRateBasisPts,
	})
}
