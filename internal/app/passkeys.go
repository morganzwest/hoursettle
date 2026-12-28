package app

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"time"

	"github.com/go-webauthn/webauthn/protocol"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/morganzwest/hoursettle/internal/store"
)

const passkeyTimeout = 5 * time.Minute

// Passkey is one a user has added.
type Passkey struct {
	ID         int64      `json:"id"`
	Name       string     `json:"name"`
	CreatedAt  time.Time  `json:"createdAt"`
	LastUsedAt *time.Time `json:"lastUsedAt"`
}

// newWebAuthn returns nil for an address such as http://192.168.1.20, because
// browsers tie passkeys to a name.
func newWebAuthn(url, host string) (*webauthn.WebAuthn, error) {
	if net.ParseIP(host) != nil {
		return nil, nil
	}
	timeout := webauthn.TimeoutConfig{Enforce: true, Timeout: passkeyTimeout, TimeoutUVD: passkeyTimeout}
	return webauthn.New(&webauthn.Config{
		RPID: host, RPDisplayName: "Hoursettle", RPOrigins: []string{url},
		AuthenticatorSelection: protocol.AuthenticatorSelection{
			ResidentKey: protocol.ResidentKeyRequirementRequired, UserVerification: protocol.VerificationRequired,
		},
		Timeouts: webauthn.TimeoutsConfig{Login: timeout, Registration: timeout},
	})
}

// keyholder is a user in the form the passkey library takes.
type keyholder struct {
	user store.User
	keys []webauthn.Credential
}

func (k keyholder) WebAuthnID() []byte                         { return k.user.Handle.Bytes[:] }
func (k keyholder) WebAuthnName() string                       { return k.user.Email }
func (k keyholder) WebAuthnDisplayName() string                { return k.user.Name }
func (k keyholder) WebAuthnCredentials() []webauthn.Credential { return k.keys }

func (a *App) keyholder(ctx context.Context, row store.User) (keyholder, error) {
	k := keyholder{user: row}
	rows, err := a.q.ListPasskeys(ctx, row.ID)
	if err != nil {
		return k, err
	}
	for _, r := range rows {
		var c webauthn.Credential
		if err := json.Unmarshal(r.Credential, &c); err != nil {
			return k, err
		}
		k.keys = append(k.keys, c)
	}
	return k, nil
}

var (
	errPasskeysOff = &Error{Conflict, "Passkeys are turned off."}
	errPasskey     = &Error{Invalid, "That passkey was not accepted. Try again, or sign in another way."}
)

func (a *App) allowPasskeys(s store.AuthSetting) bool { return s.PasskeysOn && a.passkeys != nil }

func (a *App) passkeysOn(ctx context.Context) error {
	settings, err := a.q.GetAuth(ctx)
	if err == nil && !a.allowPasskeys(settings) {
		err = errPasskeysOff
	}
	return err
}

// StartPasskey begins adding a passkey. It returns options for the browser,
// and state to give back to FinishPasskey.
func (a *App) StartPasskey(ctx context.Context, u User) (options any, state []byte, err error) {
	if err := a.passkeysOn(ctx); err != nil {
		return nil, nil, err
	}
	row, err := a.q.GetUser(ctx, u.ID)
	if err != nil {
		return nil, nil, err
	}
	holder, err := a.keyholder(ctx, row)
	if err != nil {
		return nil, nil, err
	}
	creation, session, err := a.passkeys.BeginRegistration(holder,
		webauthn.WithExclusions(webauthn.Credentials(holder.keys).CredentialDescriptors()))
	if err != nil {
		return nil, nil, err
	}
	state, err = json.Marshal(session)
	return creation.Response, state, err
}

// FinishPasskey saves the passkey the browser made.
func (a *App) FinishPasskey(ctx context.Context, u User, name string, state, response []byte) error {
	if err := text(&name, "a name for the passkey", 60); err != nil {
		return err
	}
	if err := a.passkeysOn(ctx); err != nil {
		return err
	}
	var session webauthn.SessionData
	if json.Unmarshal(state, &session) != nil {
		return errPasskey
	}
	row, err := a.q.GetUser(ctx, u.ID)
	if err != nil {
		return err
	}
	holder, err := a.keyholder(ctx, row)
	if err != nil {
		return err
	}
	parsed, err := protocol.ParseCredentialCreationResponseBytes(response)
	if err != nil {
		return errPasskey
	}
	credential, err := a.passkeys.CreateCredential(holder, session, parsed)
	if err != nil {
		return errPasskey
	}
	encoded, err := json.Marshal(credential)
	if err != nil {
		return err
	}
	return a.tx(ctx, func(q *store.Queries) error {
		err := q.CreatePasskey(ctx, store.CreatePasskeyParams{
			UserID: u.ID, Name: name, CredentialID: credential.ID, Credential: encoded, CreatedAt: a.now(),
		})
		if err != nil {
			return taken(err, "That passkey has already been added.")
		}
		return a.record(As(ctx, u), q, AreaAccess, "Added the passkey %s", name)
	})
}

// DeletePasskey removes one of a user's own passkeys.
func (a *App) DeletePasskey(ctx context.Context, u User, id int64) error {
	return a.tx(ctx, func(q *store.Queries) error {
		n, err := q.DeletePasskey(ctx, store.DeletePasskeyParams{ID: id, UserID: u.ID})
		if err != nil {
			return err
		} else if n == 0 {
			return &Error{NotFound, "That passkey does not exist."}
		}
		return a.record(As(ctx, u), q, AreaAccess, "Removed one of their passkeys")
	})
}

// StartPasskeyLogin begins signing in with any passkey the browser holds.
func (a *App) StartPasskeyLogin(ctx context.Context) (options any, state []byte, err error) {
	if err := a.passkeysOn(ctx); err != nil {
		return nil, nil, err
	}
	assertion, session, err := a.passkeys.BeginDiscoverableLogin(webauthn.WithUserVerification(protocol.VerificationRequired))
	if err != nil {
		return nil, nil, err
	}
	state, err = json.Marshal(session)
	return assertion.Response, state, err
}

// FinishPasskeyLogin checks the browser's answer and returns who it belongs
// to. A passkey needs a fingerprint, face or PIN, so no code is asked for.
func (a *App) FinishPasskeyLogin(ctx context.Context, state, response []byte) (User, error) {
	if err := a.passkeysOn(ctx); err != nil {
		return User{}, err
	}
	var session webauthn.SessionData
	if json.Unmarshal(state, &session) != nil {
		return User{}, errPasskey
	}
	parsed, err := protocol.ParseCredentialRequestResponseBytes(response)
	if err != nil {
		return User{}, errPasskey
	}
	var fault error
	found, credential, err := a.passkeys.ValidatePasskeyLogin(func(_, handle []byte) (webauthn.User, error) {
		if len(handle) != 16 {
			return nil, errPasskey
		}
		row, err := a.q.GetUserByHandle(ctx, pgtype.UUID{Bytes: [16]byte(handle), Valid: true})
		if err != nil {
			if !errors.Is(err, pgx.ErrNoRows) {
				fault = err
			}
			return nil, err
		}
		holder, err := a.keyholder(ctx, row)
		if err != nil {
			fault = err
		}
		return holder, err
	}, session, parsed)
	if fault != nil {
		return User{}, fault
	}
	// A counter that has gone backwards means the passkey was copied.
	if err != nil || credential.Authenticator.CloneWarning {
		return User{}, errPasskey
	}
	row := found.(keyholder).user
	if !row.Active {
		return User{}, errAccountOff
	}
	encoded, err := json.Marshal(credential)
	if err != nil {
		return User{}, err
	}
	now := a.now()
	if err := a.q.UsePasskey(ctx, store.UsePasskeyParams{CredentialID: credential.ID, Credential: encoded, LastUsedAt: &now}); err != nil {
		return User{}, err
	}
	return a.user(ctx, a.q, row)
}
