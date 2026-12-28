package app

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/crewjam/saml"
	"github.com/crewjam/saml/samlsp"
	"github.com/jackc/pgx/v5"
	"golang.org/x/oauth2"

	"github.com/morganzwest/hoursettle/internal/store"
)

const (
	ssoTimeout    = 10 * time.Minute // to finish signing in at the provider
	providerFresh = time.Hour
)

var (
	errSSO        = &Error{Invalid, "Signing in with SSO did not work. Try again."}
	errAccountOff = &Error{Conflict, "This account is turned off. Ask an admin to turn it back on."}
)

// identity is who a provider says somebody is.
type identity struct {
	Provider string `json:"provider"`
	Issuer   string `json:"issuer"`
	Subject  string `json:"subject"`
	Email    string `json:"email"`
	Name     string `json:"name"`
}

// signIn finds the user a provider has vouched for. The first time, it
// matches them by email, then by an open invite, and then creates an account
// if that is allowed.
func (a *App) signIn(ctx context.Context, who identity) (User, error) {
	email, err := checkEmail(who.Email)
	if err != nil {
		return User{}, invalid("Your identity provider did not send your email address. Ask an admin to include it.")
	}
	if who.Name = strings.TrimSpace(who.Name); who.Name == "" {
		who.Name, _, _ = strings.Cut(email, "@")
	}
	var user User
	err = a.tx(ctx, func(q *store.Queries) error {
		settings, err := q.GetAuth(ctx)
		if err != nil {
			return err
		}
		if !inDomains(email, settings.SsoDomains) {
			return conflict("%s is not from an email domain that can sign in here.", email)
		}
		key := store.GetIdentityParams{Provider: who.Provider, Issuer: who.Issuer, Subject: who.Subject}
		id, err := q.GetIdentity(ctx, key)
		var row store.User
		first := false
		switch {
		case err == nil:
			row, err = q.GetUser(ctx, id)
		case errors.Is(err, pgx.ErrNoRows):
			if row, err = a.firstVisit(ctx, q, settings, email, who.Name); err == nil {
				err = q.CreateIdentity(ctx, store.CreateIdentityParams{Provider: key.Provider, Issuer: key.Issuer, Subject: key.Subject, UserID: row.ID})
				first = true
			}
		}
		if err != nil {
			return err
		}
		if !row.Active {
			return errAccountOff
		}
		if user, err = a.user(ctx, q, row); err != nil || !first {
			return err
		}
		return a.record(As(ctx, user), q, AreaPeople, "Connected their account to %s", wayIn(who.Provider))
	})
	return user, err
}

func (a *App) firstVisit(ctx context.Context, q *store.Queries, settings store.AuthSetting, email, name string) (store.User, error) {
	row, err := q.GetUserByEmail(ctx, email)
	if !errors.Is(err, pgx.ErrNoRows) {
		return row, err
	}
	role := Member
	invite, err := q.TakeInviteFor(ctx, store.TakeInviteForParams{Lower: email, ExpiresAt: a.now()})
	switch {
	case err == nil:
		role = invite.Role
	case !errors.Is(err, pgx.ErrNoRows):
		return row, err
	case !settings.SsoCreate:
		return row, conflict("There is no account for %s yet. Ask an admin for an invite.", email)
	}
	row, err = q.CreateUser(ctx, store.CreateUserParams{Email: email, Name: shorten(name, 100), Role: role, CreatedAt: a.now()})
	if err == nil && invite.TeamID != nil {
		err = q.AddTeamMember(ctx, store.AddTeamMemberParams{TeamID: *invite.TeamID, UserID: row.ID})
	}
	return row, err
}

func shorten(s string, limit int) string {
	if r := []rune(s); len(r) > limit {
		return string(r[:limit])
	}
	return s
}

// OpenID Connect.

type cachedProvider struct {
	issuer   string
	fetched  time.Time
	provider *oidc.Provider
}

// oidcProvider reads a provider's published configuration, keeping it for a
// while.
func (a *App) oidcProvider(ctx context.Context, issuer string) (*oidc.Provider, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if c := a.cached; c.provider != nil && c.issuer == issuer && time.Since(c.fetched) < providerFresh {
		return c.provider, nil
	}
	// The provider keeps this context to fetch signing keys later on.
	p, err := oidc.NewProvider(oidc.ClientContext(context.WithoutCancel(ctx), a.http), issuer)
	if err == nil {
		a.cached = cachedProvider{issuer, time.Now(), p}
	}
	return p, err
}

// OIDCFlow is what must be remembered while someone is at the provider.
type OIDCFlow struct {
	State    string `json:"state"`
	Nonce    string `json:"nonce"`
	Verifier string `json:"verifier"`
}

func (a *App) oidcConfig(ctx context.Context) (*oauth2.Config, *oidc.Provider, error) {
	s, err := a.q.GetAuth(ctx)
	if err != nil {
		return nil, nil, err
	}
	if !s.OidcOn {
		return nil, nil, conflict("SSO is turned off.")
	}
	secret, err := a.vault.open(s.OidcSecret, "oidc")
	if err != nil {
		return nil, nil, err
	}
	p, err := a.oidcProvider(ctx, s.OidcIssuer)
	if err != nil {
		a.log.Error("identity provider unreachable", "error", err)
		return nil, nil, conflict("Your identity provider did not answer. Try again, or sign in another way.")
	}
	return &oauth2.Config{
		ClientID: s.OidcClientID, ClientSecret: secret, Endpoint: p.Endpoint(),
		RedirectURL: a.authURLs().OIDCRedirect, Scopes: []string{oidc.ScopeOpenID, "email", "profile"},
	}, p, nil
}

// StartOIDC returns where to send the browser to sign in.
func (a *App) StartOIDC(ctx context.Context) (string, OIDCFlow, error) {
	config, _, err := a.oidcConfig(ctx)
	if err != nil {
		return "", OIDCFlow{}, err
	}
	flow := OIDCFlow{State: rand.Text(), Nonce: rand.Text(), Verifier: oauth2.GenerateVerifier()}
	return config.AuthCodeURL(flow.State, oidc.Nonce(flow.Nonce), oauth2.S256ChallengeOption(flow.Verifier)), flow, nil
}

// FinishOIDC checks what the provider sent back and returns the user.
func (a *App) FinishOIDC(ctx context.Context, flow OIDCFlow, state, code string) (User, error) {
	if flow.State == "" || subtle.ConstantTimeCompare([]byte(flow.State), []byte(state)) != 1 || code == "" {
		return User{}, errSSO
	}
	config, provider, err := a.oidcConfig(ctx)
	if err != nil {
		return User{}, err
	}
	refuse := func(why string, err error) (User, error) {
		a.log.Warn("SSO refused", "why", why, "error", err)
		return User{}, errSSO
	}
	token, err := config.Exchange(oidc.ClientContext(ctx, a.http), code, oauth2.VerifierOption(flow.Verifier))
	if err != nil {
		return refuse("the code was not exchanged", err)
	}
	raw, _ := token.Extra("id_token").(string)
	checked, err := provider.VerifierContext(oidc.ClientContext(ctx, a.http), &oidc.Config{ClientID: config.ClientID, Now: a.now}).Verify(ctx, raw)
	if err != nil {
		return refuse("the ID token is not valid", err)
	}
	if subtle.ConstantTimeCompare([]byte(checked.Nonce), []byte(flow.Nonce)) != 1 {
		return refuse("the nonce does not match", nil)
	}
	var claims struct {
		Email    string `json:"email"`
		Verified any    `json:"email_verified"` // some providers send text
		Name     string `json:"name"`
	}
	if err := checked.Claims(&claims); err != nil {
		return refuse("the claims could not be read", err)
	}
	if claims.Verified == false || claims.Verified == "false" {
		return User{}, conflict("Confirm your email address with your identity provider, then try again.")
	}
	return a.signIn(ctx, identity{ByOIDC, checked.Issuer, checked.Subject, claims.Email, claims.Name})
}

// SAML.

// serviceProvider sets up Hoursettle's side of SAML from the identity
// provider's metadata.
func (a *App) serviceProvider(metadata string) (*saml.ServiceProvider, error) {
	idp, err := samlsp.ParseMetadata([]byte(metadata))
	if err != nil || len(idp.IDPSSODescriptors) == 0 {
		return nil, invalid("That is not SAML metadata from an identity provider. Paste the whole XML file.")
	}
	urls := a.authURLs()
	entity, err := url.Parse(urls.SAMLEntity)
	if err != nil {
		return nil, err
	}
	answer, err := url.Parse(urls.SAMLAnswer)
	if err != nil {
		return nil, err
	}
	sp := &saml.ServiceProvider{
		EntityID: urls.SAMLEntity, MetadataURL: *entity, AcsURL: *answer, IDPMetadata: idp,
		AuthnNameIDFormat: saml.UnspecifiedNameIDFormat, // let the provider decide
		// The address seen here is a proxy's, and people's own can change on
		// the way back. The relay already ties the answer to one browser.
		ClientAddress: func(*http.Request) string { return "" },
	}
	if sp.GetSSOBindingLocation(saml.HTTPRedirectBinding) == "" {
		return nil, invalid("That metadata has no address for signing in by redirect. Turn on the HTTP-Redirect binding at your identity provider.")
	}
	signed := false
	for _, d := range idp.IDPSSODescriptors {
		for _, k := range d.KeyDescriptors {
			signed = signed || ((k.Use == "" || k.Use == "signing") && len(k.KeyInfo.X509Data.X509Certificates) > 0)
		}
	}
	if !signed {
		return nil, invalid("That metadata has no signing certificate.")
	}
	return sp, nil
}

func (a *App) samlProvider(ctx context.Context) (*saml.ServiceProvider, error) {
	s, err := a.q.GetAuth(ctx)
	if err != nil {
		return nil, err
	}
	if !s.SamlOn {
		return nil, conflict("SAML is turned off.")
	}
	return a.serviceProvider(s.SamlMetadata)
}

// SAMLMetadata describes Hoursettle to an identity provider. It is the same
// whether or not SAML is on, so it can be set up first.
func (a *App) SAMLMetadata() ([]byte, error) {
	urls := a.authURLs()
	entity, err := url.Parse(urls.SAMLEntity)
	if err != nil {
		return nil, err
	}
	answer, err := url.Parse(urls.SAMLAnswer)
	if err != nil {
		return nil, err
	}
	sp := saml.ServiceProvider{EntityID: urls.SAMLEntity, MetadataURL: *entity, AcsURL: *answer, AuthnNameIDFormat: saml.UnspecifiedNameIDFormat}
	return samlXML(sp.Metadata())
}

// StartSAML returns where to send the browser, and a secret that the same
// browser must bring back to FinishSAML.
func (a *App) StartSAML(ctx context.Context) (string, string, error) {
	sp, err := a.samlProvider(ctx)
	if err != nil {
		return "", "", err
	}
	request, err := sp.MakeAuthenticationRequest(sp.GetSSOBindingLocation(saml.HTTPRedirectBinding), saml.HTTPRedirectBinding, saml.HTTPPostBinding)
	if err != nil {
		return "", "", err
	}
	relay := rand.Text()
	address, err := request.Redirect(relay, sp)
	if err != nil {
		return "", "", err
	}
	if err := a.q.DeleteOldSAMLRequests(ctx, a.now()); err != nil {
		return "", "", err
	}
	return address.String(), relay, a.q.CreateSAMLRequest(ctx, store.CreateSAMLRequestParams{
		RelayHash: hashSecret(relay), RequestID: request.ID, ExpiresAt: a.now().Add(ssoTimeout),
	})
}

// AnswerSAML checks the provider's answer, which the browser posts from the
// provider's site and so without its cookie. Nobody is signed in yet: the
// answer waits for the browser that asked.
func (a *App) AnswerSAML(ctx context.Context, r *http.Request) error {
	relay := hashSecret(r.PostForm.Get("RelayState"))
	request, err := a.q.GetSAMLRequest(ctx, store.GetSAMLRequestParams{RelayHash: relay, ExpiresAt: a.now()})
	if errors.Is(err, pgx.ErrNoRows) {
		return errSSO
	} else if err != nil {
		return err
	}
	sp, err := a.samlProvider(ctx)
	if err != nil {
		return err
	}
	assertion, err := sp.ParseResponse(r, []string{request.RequestID})
	if err != nil {
		var detail *saml.InvalidResponseError
		if errors.As(err, &detail) {
			err = detail.PrivateErr
		}
		a.log.Warn("SAML refused", "error", err)
		return errSSO
	}
	who := fromAssertion(assertion)
	who.Issuer = sp.IDPMetadata.EntityID
	if who.Subject == "" {
		return errSSO
	}
	answer, err := json.Marshal(who)
	if err != nil {
		return err
	}
	n, err := a.q.AnswerSAMLRequest(ctx, store.AnswerSAMLRequestParams{RelayHash: relay, Answer: answer})
	if err == nil && n == 0 {
		err = errSSO
	}
	return err
}

// FinishSAML collects the answer for the browser that started the request.
func (a *App) FinishSAML(ctx context.Context, relay string) (User, error) {
	answer, err := a.q.TakeSAMLAnswer(ctx, store.TakeSAMLAnswerParams{RelayHash: hashSecret(relay), ExpiresAt: a.now()})
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, errSSO
	} else if err != nil {
		return User{}, err
	}
	var who identity
	if err := json.Unmarshal(answer, &who); err != nil {
		return User{}, err
	}
	return a.signIn(ctx, who)
}

// Providers have no agreed names for these, so accept the usual ones.
var (
	emailNames = []string{"email", "mail", "emailaddress", "email address", "urn:oid:0.9.2342.19200300.100.1.3",
		"http://schemas.xmlsoap.org/ws/2005/05/identity/claims/emailaddress"}
	fullNames = []string{"displayname", "name", "cn", "urn:oid:2.16.840.1.113730.3.1.241", "urn:oid:2.5.4.3",
		"http://schemas.microsoft.com/identity/claims/displayname"}
	firstNames = []string{"givenname", "firstname", "first_name", "urn:oid:2.5.4.42",
		"http://schemas.xmlsoap.org/ws/2005/05/identity/claims/givenname"}
	lastNames = []string{"surname", "sn", "lastname", "last_name", "urn:oid:2.5.4.4",
		"http://schemas.xmlsoap.org/ws/2005/05/identity/claims/surname"}
)

func fromAssertion(assertion *saml.Assertion) identity {
	attributes := map[string]string{}
	for _, statement := range assertion.AttributeStatements {
		for _, attribute := range statement.Attributes {
			if len(attribute.Values) > 0 {
				attributes[strings.ToLower(attribute.Name)] = strings.TrimSpace(attribute.Values[0].Value)
			}
		}
	}
	pick := func(names []string) string {
		for _, n := range names {
			if v := attributes[n]; v != "" {
				return v
			}
		}
		return ""
	}
	who := identity{Provider: BySAML, Email: pick(emailNames), Name: pick(fullNames)}
	if who.Name == "" {
		who.Name = strings.TrimSpace(pick(firstNames) + " " + pick(lastNames))
	}
	if assertion.Subject != nil && assertion.Subject.NameID != nil {
		id := assertion.Subject.NameID
		who.Subject = id.Value
		if who.Email == "" && strings.Contains(id.Value, "@") {
			who.Email = id.Value
		}
		if id.Format == string(saml.TransientNameIDFormat) {
			who.Subject = strings.ToLower(who.Email) // the other changes every time
		}
	}
	return who
}
