package app

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"image/png"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"

	"github.com/morganzwest/hoursettle/internal/store"
)

const (
	codePeriod    = 30 // seconds each code lasts
	codeTries     = 5
	codeLockout   = 15 * time.Minute
	recoveryCount = 10
)

// Steps still to come after a password is accepted.
const (
	StepCode  = "code"  // enter a code from the authenticator app
	StepEnrol = "enrol" // set up the authenticator app first
)

var errCode = &Error{Invalid, "That code is not right. Check the app and try the latest one."}

// codes is the setting that applies: without a key, none can be stored.
func (a *App) codes(s store.AuthSetting) string {
	if a.vault == nil {
		return CodesOff
	}
	return s.Codes
}

func (a *App) hasCodes(ctx context.Context, user int64) (bool, error) {
	row, err := a.q.GetAuthenticator(ctx, user)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return row.Confirmed, err
}

// NextStep says what someone must do after giving the right password: nothing
// if it is empty.
func (a *App) NextStep(ctx context.Context, u User) (string, error) {
	settings, err := a.q.GetAuth(ctx)
	if err != nil || a.codes(settings) == CodesOff {
		return "", err
	}
	on, err := a.hasCodes(ctx, u.ID)
	switch {
	case err != nil:
		return "", err
	case on:
		return StepCode, nil
	case settings.Codes == CodesRequired:
		return StepEnrol, nil
	}
	return "", nil
}

// CodeSetup is what an authenticator app needs to start making codes.
type CodeSetup struct {
	QR     string `json:"qr"`     // an image to scan, as a data: address
	Secret string `json:"secret"` // to type in instead
}

func codePurpose(user int64) string { return "authenticator " + formatID(user) }

// StartCodes makes a new secret for a user's authenticator app. It counts for
// nothing until FinishCodes sees the first code.
func (a *App) StartCodes(ctx context.Context, u User) (CodeSetup, error) {
	var setup CodeSetup
	settings, err := a.q.GetAuth(ctx)
	if err != nil {
		return setup, err
	}
	if a.vault == nil {
		return setup, errNoKey
	}
	if settings.Codes == CodesOff {
		return setup, conflict("Your admin has turned authenticator codes off.")
	}
	if on, err := a.hasCodes(ctx, u.ID); err != nil {
		return setup, err
	} else if on {
		return setup, conflict("You have already set up an authenticator app. Remove it first.")
	}
	key, err := totp.Generate(totp.GenerateOpts{Issuer: "Hoursettle", AccountName: u.Email})
	if err != nil {
		return setup, err
	}
	image, err := key.Image(232, 232)
	if err != nil {
		return setup, err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, image); err != nil {
		return setup, err
	}
	err = a.q.PutAuthenticator(ctx, store.PutAuthenticatorParams{UserID: u.ID, Secret: a.vault.seal(key.Secret(), codePurpose(u.ID))})
	return CodeSetup{"data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes()), key.Secret()}, err
}

// FinishCodes turns codes on once the app shows a right one, and returns
// recovery codes to keep somewhere safe.
func (a *App) FinishCodes(ctx context.Context, u User, code string) ([]string, error) {
	if on, err := a.hasCodes(ctx, u.ID); err != nil {
		return nil, err
	} else if on {
		return nil, conflict("You have already set up an authenticator app.")
	}
	if err := a.checkCode(ctx, u.ID, code); err != nil {
		return nil, err
	}
	return a.newRecoveryCodes(ctx, u, "Set up an authenticator app")
}

// CheckCode accepts a code from the user's authenticator app, or one of their
// recovery codes. Each works once.
func (a *App) CheckCode(ctx context.Context, u User, code string) error {
	if on, err := a.hasCodes(ctx, u.ID); err != nil {
		return err
	} else if !on {
		return conflict("You have not set up an authenticator app.")
	}
	return a.checkCode(ctx, u.ID, code)
}

func (a *App) checkCode(ctx context.Context, user int64, code string) error {
	code = strings.ToLower(strings.NewReplacer(" ", "", "-", "").Replace(code))
	var refusal error
	err := a.tx(ctx, func(q *store.Queries) error {
		row, err := q.LockAuthenticator(ctx, user)
		if err != nil {
			return missing(err, "authenticator")
		}
		if row.LockedUntil != nil && a.now().Before(*row.LockedUntil) {
			refusal = conflict("Too many wrong codes. Try again in 15 minutes.")
			return nil
		}
		secret, err := a.vault.open(row.Secret, codePurpose(user))
		if err != nil {
			return err
		}
		if len(code) == int(otp.DigitsSix) {
			step := a.now().Unix() / codePeriod
			// Phones' clocks drift, so the codes either side count too.
			for _, s := range []int64{step, step - 1, step + 1} {
				want, err := totp.GenerateCode(secret, time.Unix(s*codePeriod, 0))
				if err != nil {
					return err
				}
				if s > row.LastStep && subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 {
					return q.AcceptCode(ctx, store.AcceptCodeParams{UserID: user, LastStep: s})
				}
			}
		} else if row.Confirmed {
			n, err := q.UseRecoveryCode(ctx, store.UseRecoveryCodeParams{UserID: user, CodeHash: hashSecret(code)})
			if err != nil {
				return err
			}
			if n > 0 {
				return q.AcceptCode(ctx, store.AcceptCodeParams{UserID: user, LastStep: row.LastStep})
			}
		}
		// Record the failure, so the transaction must succeed.
		refusal = errCode
		p := store.RejectCodeParams{UserID: user, Failures: row.Failures + 1}
		if p.Failures >= codeTries {
			until := a.now().Add(codeLockout)
			p.Failures, p.LockedUntil = 0, &until
		}
		return q.RejectCode(ctx, p)
	})
	return errors.Join(err, refusal)
}

// NewRecoveryCodes replaces a user's recovery codes. They cannot be shown
// again.
func (a *App) NewRecoveryCodes(ctx context.Context, u User) ([]string, error) {
	return a.newRecoveryCodes(ctx, u, "Made new recovery codes")
}

func (a *App) newRecoveryCodes(ctx context.Context, u User, summary string) ([]string, error) {
	if on, err := a.hasCodes(ctx, u.ID); err != nil {
		return nil, err
	} else if !on {
		return nil, conflict("Set up an authenticator app first.")
	}
	codes, hashes := []string{}, [][]byte{}
	for range recoveryCount {
		code := strings.ToLower(rand.Text()[:12])
		codes = append(codes, code[:4]+"-"+code[4:8]+"-"+code[8:])
		hashes = append(hashes, hashSecret(code))
	}
	return codes, a.tx(ctx, func(q *store.Queries) error {
		if err := q.DeleteRecoveryCodes(ctx, u.ID); err != nil {
			return err
		}
		if err := q.AddRecoveryCodes(ctx, store.AddRecoveryCodesParams{UserID: u.ID, Hashes: hashes}); err != nil {
			return err
		}
		return a.record(As(ctx, u), q, AreaAccess, "%s", summary)
	})
}

// RemoveCodes stops asking a user for codes.
func (a *App) RemoveCodes(ctx context.Context, u User) error {
	settings, err := a.q.GetAuth(ctx)
	if err != nil {
		return err
	}
	if a.codes(settings) == CodesRequired {
		return conflict("Everyone must use an authenticator app here. Ask an admin if you need to move to a new phone.")
	}
	return a.tx(ctx, func(q *store.Queries) error {
		return errors.Join(q.DeleteAuthenticator(ctx, u.ID), q.DeleteRecoveryCodes(ctx, u.ID),
			a.record(As(ctx, u), q, AreaAccess, "Removed their authenticator app"))
	})
}
