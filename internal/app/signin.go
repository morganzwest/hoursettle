package app

import (
	"cmp"
	"context"
	"errors"
	"net/mail"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/morganzwest/hoursettle/internal/store"
)

// Ways to sign in.
const (
	ByPassword = "password"
	ByPasskey  = "passkey"
	ByOIDC     = "oidc"
	BySAML     = "saml"
)

// When someone signing in with a password also needs a code from an
// authenticator app.
const (
	CodesOff      = "off"
	CodesOptional = "optional" // if they have set one up
	CodesRequired = "required"
)

// SignInOptions is what the sign-in page offers.
type SignInOptions struct {
	Password bool    `json:"password"`
	Passkeys bool    `json:"passkeys"`
	OIDC     *string `json:"oidc"` // the name to show, or null if off
	SAML     *string `json:"saml"`
}

// SignInOptions returns the ways to sign in that are turned on.
func (a *App) SignInOptions(ctx context.Context) (SignInOptions, error) {
	s, err := a.q.GetAuth(ctx)
	o := SignInOptions{Password: s.PasswordOn, Passkeys: a.allowPasskeys(s)}
	if s.OidcOn {
		o.OIDC = &s.OidcName
	}
	if s.SamlOn {
		o.SAML = &s.SamlName
	}
	return o, err
}

// AuthSettings is the authentication panel.
type AuthSettings struct {
	Password bool   `json:"password"`
	Passkeys bool   `json:"passkeys"`
	Codes    string `json:"codes"`

	// Domains are the email domains accepted from SSO and SCIM.
	Domains []string `json:"domains"`
	// Create gives an account to anyone from those domains who signs in with
	// SSO. Otherwise they need an invite.
	Create bool `json:"create"`

	OIDC OIDCSettings `json:"oidc"`
	SAML SAMLSettings `json:"saml"`
	SCIM bool         `json:"scim"`
}

// OIDCSettings connects an OpenID Connect provider.
type OIDCSettings struct {
	On       bool   `json:"on"`
	Name     string `json:"name"`
	Issuer   string `json:"issuer"`
	ClientID string `json:"clientId"`
	// Secret is only ever sent in. Leave it empty to keep the current one.
	Secret string `json:"secret,omitempty"`
}

// SAMLSettings connects a SAML provider.
type SAMLSettings struct {
	On       bool   `json:"on"`
	Name     string `json:"name"`
	Metadata string `json:"metadata"`
}

// AuthPanel is the settings, with what an admin needs to fill them in.
type AuthPanel struct {
	AuthSettings
	HasKey        bool        `json:"hasKey"`  // secrets can be stored
	HasName       bool        `json:"hasName"` // the address suits passkeys
	HasOIDCSecret bool        `json:"hasOidcSecret"`
	SCIMTokenAt   *time.Time  `json:"scimTokenAt"`
	URLs          AuthURLs    `json:"urls"`
	Groups        []SCIMGroup `json:"groups"`
}

// AuthURLs are the addresses to give an identity provider.
type AuthURLs struct {
	OIDCRedirect string `json:"oidcRedirect"`
	SAMLEntity   string `json:"samlEntity"`
	SAMLAnswer   string `json:"samlAnswer"`
	SCIM         string `json:"scim"`
}

func (a *App) authURLs() AuthURLs {
	return AuthURLs{
		OIDCRedirect: a.url + "/api/sso/oidc/callback",
		SAMLEntity:   a.url + "/api/sso/saml/metadata",
		SAMLAnswer:   a.url + "/api/sso/saml/acs",
		SCIM:         a.url + "/scim/v2",
	}
}

func fromAuth(s store.AuthSetting) AuthSettings {
	return AuthSettings{
		Password: s.PasswordOn, Passkeys: s.PasskeysOn, Codes: s.Codes, Domains: s.SsoDomains, Create: s.SsoCreate,
		OIDC: OIDCSettings{On: s.OidcOn, Name: s.OidcName, Issuer: s.OidcIssuer, ClientID: s.OidcClientID},
		SAML: SAMLSettings{On: s.SamlOn, Name: s.SamlName, Metadata: s.SamlMetadata},
		SCIM: s.ScimOn,
	}
}

// AuthPanel returns the authentication settings, without any secrets.
func (a *App) AuthPanel(ctx context.Context) (AuthPanel, error) {
	s, err := a.q.GetAuth(ctx)
	if err != nil {
		return AuthPanel{}, err
	}
	groups, err := a.SCIMGroups(ctx)
	return AuthPanel{
		AuthSettings: fromAuth(s), HasKey: a.vault != nil, HasName: a.passkeys != nil, HasOIDCSecret: s.OidcSecret != nil,
		SCIMTokenAt: s.ScimTokenAt, URLs: a.authURLs(), Groups: groups,
	}, err
}

// UpdateAuth changes how people sign in. method is how the admin making the
// change signed in: turning passwords off needs proof that SSO works.
func (a *App) UpdateAuth(ctx context.Context, in AuthSettings, method string) error {
	if err := in.check(a.vault != nil); err != nil {
		return err
	}
	if in.OIDC.On {
		// Ask the provider now, so a typing mistake shows here and not to
		// the next person signing in.
		if _, err := a.oidcProvider(ctx, in.OIDC.Issuer); err != nil {
			return invalid("%s did not answer as an OpenID Connect provider. Check the issuer address.", in.OIDC.Issuer)
		}
	}
	if in.SAML.On {
		if _, err := a.serviceProvider(in.SAML.Metadata); err != nil {
			return err
		}
	}
	return a.tx(ctx, func(q *store.Queries) error {
		current, err := q.LockAuth(ctx)
		if err != nil {
			return err
		}
		if current.PasswordOn && !in.Password {
			if (method != ByOIDC || !in.OIDC.On) && (method != BySAML || !in.SAML.On) {
				return conflict("To turn passwords off, first sign in with SSO yourself. That proves it works, so nobody is locked out.")
			}
		}
		if !in.Password && ((current.OidcOn && !in.OIDC.On) || (current.SamlOn && !in.SAML.On)) {
			return conflict("Turn passwords back on before turning a way to sign in off.")
		}
		secret := current.OidcSecret
		if in.OIDC.Secret != "" {
			secret = a.vault.seal(in.OIDC.Secret, "oidc")
		} else if in.OIDC.Issuer != current.OidcIssuer {
			secret = nil // never send one provider's secret to another
		}
		if in.OIDC.On && secret == nil {
			return invalid("Enter the client secret from your identity provider.")
		}
		if in.SCIM && current.ScimToken == nil {
			return invalid("Create a SCIM token first.")
		}
		err = q.UpdateAuth(ctx, store.UpdateAuthParams{
			PasswordOn: in.Password, PasskeysOn: in.Passkeys, Codes: in.Codes, SsoDomains: in.Domains, SsoCreate: in.Create,
			OidcOn: in.OIDC.On, OidcName: in.OIDC.Name, OidcIssuer: in.OIDC.Issuer, OidcClientID: in.OIDC.ClientID, OidcSecret: secret,
			SamlOn: in.SAML.On, SamlName: in.SAML.Name, SamlMetadata: in.SAML.Metadata, ScimOn: in.SCIM,
		})
		if err != nil {
			return err
		}
		what := authChanges(fromAuth(current), in)
		if len(what) == 0 {
			return nil
		}
		return a.record(ctx, q, AreaAccess, "Changed how people sign in: %s", what)
	})
}

func authChanges(old, in AuthSettings) changes {
	var what changes
	what.add(old.Password != in.Password, "passwords "+onOff(in.Password))
	what.add(old.Passkeys != in.Passkeys, "passkeys "+onOff(in.Passkeys))
	what.add(old.Codes != in.Codes, "codes "+in.Codes)
	what.add(!slices.Equal(old.Domains, in.Domains), "email domains "+cmp.Or(strings.Join(in.Domains, " "), "removed"))
	what.add(old.Create != in.Create, "accounts for anyone in those domains "+onOff(in.Create))
	what.add(old.OIDC.On != in.OIDC.On, "SSO "+onOff(in.OIDC.On))
	what.add(old.OIDC.Issuer != in.OIDC.Issuer || old.OIDC.ClientID != in.OIDC.ClientID || in.OIDC.Secret != "", "SSO provider")
	what.add(old.SAML.On != in.SAML.On, "SAML "+onOff(in.SAML.On))
	what.add(old.SAML.Metadata != in.SAML.Metadata, "SAML provider")
	what.add(old.OIDC.Name != in.OIDC.Name || old.SAML.Name != in.SAML.Name, "button names")
	what.add(old.SCIM != in.SCIM, "SCIM "+onOff(in.SCIM))
	return what
}

func (in *AuthSettings) check(hasKey bool) error {
	if !slices.Contains([]string{CodesOff, CodesOptional, CodesRequired}, in.Codes) {
		return invalid("Choose when to ask for a code.")
	}
	if !hasKey && (in.Codes == CodesRequired || in.OIDC.On || in.OIDC.Secret != "") {
		return errNoKey
	}
	domains := []string{}
	for _, d := range in.Domains {
		d = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(d), "@"))
		if _, err := mail.ParseAddress("a@" + d); err != nil || !strings.Contains(d, ".") {
			return invalid("Enter email domains like example.com.")
		}
		if !slices.Contains(domains, d) {
			domains = append(domains, d)
		}
	}
	in.Domains = domains
	if (in.OIDC.On || in.SAML.On || in.SCIM) && len(domains) == 0 {
		return invalid("Add at least one email domain, so only your own people can get in.")
	}
	if !in.Password && !in.OIDC.On && !in.SAML.On {
		return invalid("Leave at least one of passwords, SSO or SAML on.")
	}
	in.OIDC.Issuer, in.OIDC.ClientID = strings.TrimSpace(in.OIDC.Issuer), strings.TrimSpace(in.OIDC.ClientID)
	in.OIDC.Secret = strings.TrimSpace(in.OIDC.Secret)
	if in.OIDC.On {
		u, err := url.Parse(in.OIDC.Issuer)
		if err != nil || u.Host == "" || (u.Scheme != "https" && !isLocal(u)) {
			return invalid("Enter the issuer as an https:// address.")
		}
		if err := text(&in.OIDC.ClientID, "the client ID", 300); err != nil {
			return err
		}
	}
	for _, name := range []*string{&in.OIDC.Name, &in.SAML.Name} {
		if strings.TrimSpace(*name) == "" {
			*name = "SSO"
		}
		if err := optional(name, "the button name", 40); err != nil {
			return err
		}
	}
	return optional(&in.SAML.Metadata, "the metadata", 200_000)
}

func isLocal(u *url.URL) bool {
	return u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1")
}

func inDomains(email string, domains []string) bool {
	_, domain, _ := strings.Cut(email, "@")
	return slices.Contains(domains, strings.ToLower(domain))
}

// ErrLogin is returned for a wrong email or password, without saying which.
var ErrLogin = &Error{Invalid, "That email and password do not match."}

var errPasswordsOff = &Error{Conflict, "Passwords are turned off. Sign in with SSO or a passkey."}

// Login checks an email and password. The caller must then ask NextStep
// whether that is enough.
func (a *App) Login(ctx context.Context, email, password string) (User, error) {
	settings, err := a.q.GetAuth(ctx)
	if err != nil {
		return User{}, err
	}
	if !settings.PasswordOn {
		return User{}, errPasswordsOff
	}
	row, err := a.q.GetUserByEmail(ctx, strings.TrimSpace(email))
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return User{}, err
	}
	hash := nobody
	if row.PasswordHash != nil {
		hash = *row.PasswordHash
	}
	match, err := matches(ctx, password, hash)
	if err != nil {
		return User{}, err
	}
	if !match || !row.Active || row.PasswordHash == nil {
		return User{}, ErrLogin
	}
	return a.user(ctx, a.q, row)
}

// ChangePassword sets a new password for someone who knows their current one,
// and signs them out everywhere. It returns them with their new session
// version.
func (a *App) ChangePassword(ctx context.Context, u User, current, next string) (User, error) {
	if _, err := a.Login(ctx, u.Email, current); errors.Is(err, ErrLogin) {
		return u, invalid("That is not your current password.")
	} else if err != nil {
		return u, err
	}
	hash, err := hashPassword(ctx, next)
	if err != nil {
		return u, err
	}
	err = a.tx(ctx, func(q *store.Queries) error {
		if err := q.SetPassword(ctx, store.SetPasswordParams{ID: u.ID, PasswordHash: &hash}); err != nil {
			return err
		}
		if err := q.DeleteLinksFor(ctx, store.DeleteLinksForParams{Lower: u.Email, UserID: &u.ID}); err != nil {
			return err
		}
		return a.record(As(ctx, u), q, AreaAccess, "Changed their own password")
	})
	if err != nil {
		return u, err
	}
	return a.User(ctx, u.ID)
}

// Account is how one person signs in.
type Account struct {
	HasPassword   bool      `json:"hasPassword"`
	Passkeys      []Passkey `json:"passkeys"`
	Codes         bool      `json:"codes"`
	RecoveryCodes int64     `json:"recoveryCodes"` // unused ones

	// What the admin allows.
	AllowPasswords bool   `json:"allowPasswords"`
	AllowPasskeys  bool   `json:"allowPasskeys"`
	AllowCodes     string `json:"allowCodes"`
}

// Account returns a user's own sign-in methods.
func (a *App) Account(ctx context.Context, u User) (Account, error) {
	var out Account
	settings, err := a.q.GetAuth(ctx)
	if err != nil {
		return out, err
	}
	row, err := a.q.GetUser(ctx, u.ID)
	if err != nil {
		return out, err
	}
	keys, err := a.q.ListPasskeys(ctx, u.ID)
	if err != nil {
		return out, err
	}
	out = Account{
		HasPassword: row.PasswordHash != nil, Passkeys: []Passkey{},
		AllowPasswords: settings.PasswordOn, AllowPasskeys: a.allowPasskeys(settings), AllowCodes: a.codes(settings),
	}
	for _, k := range keys {
		out.Passkeys = append(out.Passkeys, Passkey{k.ID, k.Name, k.CreatedAt, k.LastUsedAt})
	}
	if out.Codes, err = a.hasCodes(ctx, u.ID); err != nil {
		return out, err
	}
	out.RecoveryCodes, err = a.q.CountRecoveryCodes(ctx, u.ID)
	return out, err
}

// ResetSignIn removes a person's passkeys and authenticator, for when they
// have lost them, and signs them out everywhere.
func (a *App) ResetSignIn(ctx context.Context, id int64) error {
	return a.tx(ctx, func(q *store.Queries) error {
		row, err := q.GetUser(ctx, id)
		if err != nil {
			return missing(err, "person")
		}
		return errors.Join(q.DeletePasskeysOf(ctx, id), q.DeleteAuthenticator(ctx, id), q.DeleteRecoveryCodes(ctx, id), q.SignOutEverywhere(ctx, id),
			a.record(ctx, q, AreaPeople, "Removed the passkeys and authenticator app of %s", row.Name))
	})
}

// SignOutEveryone ends every session, of staff and of clients, and cancels every
// invite and password link. A backup that is restored brings old ones back.
func (a *App) SignOutEveryone(ctx context.Context) error {
	return a.tx(ctx, func(q *store.Queries) error {
		for _, forget := range []func(context.Context) error{q.DeleteSessions, q.DeleteLinks, q.DeleteEveryContactReset, q.ForgetContactLinks} {
			if err := forget(ctx); err != nil {
				return err
			}
		}
		return a.record(ctx, q, AreaAccess, "Signed everyone out, and cancelled every invite and password link")
	})
}

// Unlock is for an admin who has locked themselves out, run on the server. It
// turns passwords on, removes their other sign-in steps, and returns the
// address of a link to choose a new password.
func (a *App) Unlock(ctx context.Context, email string) (string, error) {
	row, err := a.q.GetUserByEmail(ctx, email)
	if err != nil {
		return "", missing(err, "person")
	}
	if row.Role != Admin || !row.Active {
		return "", invalid("%s is not an active admin.", email)
	}
	err = a.tx(ctx, func(q *store.Queries) error {
		s, err := q.LockAuth(ctx)
		if err != nil {
			return err
		}
		err = q.UpdateAuth(ctx, store.UpdateAuthParams{
			PasswordOn: true, PasskeysOn: s.PasskeysOn, Codes: s.Codes, SsoDomains: s.SsoDomains, SsoCreate: s.SsoCreate,
			OidcOn: s.OidcOn, OidcName: s.OidcName, OidcIssuer: s.OidcIssuer, OidcClientID: s.OidcClientID, OidcSecret: s.OidcSecret,
			SamlOn: s.SamlOn, SamlName: s.SamlName, SamlMetadata: s.SamlMetadata, ScimOn: s.ScimOn,
		})
		if err != nil {
			return err
		}
		return a.record(ctx, q, AreaAccess, "Unlocked the account of %s, turning passwords on", row.Name)
	})
	if err != nil {
		return "", err
	}
	if err := a.ResetSignIn(ctx, row.ID); err != nil {
		return "", err
	}
	secret, err := a.ResetPassword(ctx, row.ID, false)
	return a.url + "/join/" + secret, err
}
