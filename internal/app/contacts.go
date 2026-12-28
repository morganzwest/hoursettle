package app

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/alexedwards/argon2id"
	"github.com/jackc/pgx/v5"

	"github.com/morganzwest/hoursettle/internal/store"
)

// Contact is someone at a client who can sign in to the portal. They are not a
// User, and can reach nothing else.
type Contact struct {
	ID           int64      `json:"id"`
	ClientID     int64      `json:"-"`
	ClientName   string     `json:"clientName"`
	Name         string     `json:"name"`
	Email        string     `json:"email"`
	Joined       bool       `json:"joined"` // has chosen a password
	LinkExpires  *time.Time `json:"linkExpiresAt,omitempty"`
	LastSignIn   *time.Time `json:"lastSignInAt,omitempty"`
	SessionCount int32      `json:"-"` // raised to sign them out everywhere
	// EmailStatus is what became of the email with their link, if there was one.
	EmailStatus  string `json:"emailStatus,omitempty"`
	EmailProblem string `json:"emailProblem,omitempty"`
}

func toContact(c store.Contact, client string) Contact {
	return Contact{
		ID: c.ID, ClientID: c.ClientID, ClientName: client, Name: c.Name, Email: c.Email, Joined: c.PasswordHash != nil,
		LinkExpires: c.LinkExpiresAt, LastSignIn: c.LastSignInAt, SessionCount: c.SessionVersion,
	}
}

// InviteContact adds someone at a client, with a link that lets them choose a
// password. It is emailed if send is true, and otherwise its secret is
// returned.
func (a *App) InviteContact(ctx context.Context, clientID int64, name, email string, send bool) (string, error) {
	if err := text(&name, "their name", 100); err != nil {
		return "", err
	}
	email, err := checkEmail(email)
	if err != nil {
		return "", err
	}
	link, mail := newLink(), mailIf(send, mailPortalInvite)
	expires := a.now().Add(inviteLasts)
	err = a.tx(ctx, func(q *store.Queries) error {
		client, err := q.GetClient(ctx, clientID)
		if err != nil {
			return missing(err, "client")
		}
		_, err = q.CreateContact(ctx, store.CreateContactParams{
			ClientID: clientID, Name: name, Email: email, LinkHash: link.hash, LinkExpiresAt: &expires,
		})
		if err != nil {
			return taken(err, "Someone with that email already has access to the portal.")
		}
		if send {
			if err := a.mailContact(ctx, q, client, mail, email, link.secret); err != nil {
				return err
			}
		}
		return a.record(ctx, q, AreaPortal, "Invited %s to the portal for %s", email, client.Name)
	})
	return a.handOver(link, mail, err)
}

// mailContact queues a link to the portal, if the portal would let them in.
func (a *App) mailContact(ctx context.Context, q *store.Queries, client store.Client, kind, to, secret string) error {
	if p, err := a.portal(ctx, q, client); err != nil {
		return err
	} else if !p.open {
		return conflict("Turn the portal on for %s first, or the link will not work.", client.Name)
	}
	return a.mailLink(ctx, q, kind, to, secret)
}

// ContactLink makes a new link that lets a contact choose a password. It
// replaces any earlier link. Their current password works until then. The
// link is emailed if send is true, and otherwise its secret is returned.
func (a *App) ContactLink(ctx context.Context, id int64, send bool) (string, error) {
	link, mail := newLink(), mailIf(send, mailPortalInvite)
	err := a.tx(ctx, func(q *store.Queries) error {
		c, client, err := getContact(ctx, q, id)
		if err != nil {
			return err
		}
		expires := a.now().Add(inviteLasts)
		if c.PasswordHash != nil {
			expires = a.now().Add(resetLasts)
			mail = mailIf(send, mailPortalReset)
		}
		if err := q.DeleteContactResets(ctx, id); err != nil {
			return err
		}
		if err := q.SetContactLink(ctx, store.SetContactLinkParams{ID: id, LinkHash: link.hash, LinkExpiresAt: &expires}); err != nil {
			return err
		}
		if send {
			if err := a.mailContact(ctx, q, client, mail, c.Email, link.secret); err != nil {
				return err
			}
		}
		return a.record(ctx, q, AreaPortal, "Made a new portal link for %s at %s", c.Name, client.Name)
	})
	return a.handOver(link, mail, err)
}

// RemoveContact ends a contact's access at once.
func (a *App) RemoveContact(ctx context.Context, id int64) error {
	return a.tx(ctx, func(q *store.Queries) error {
		c, client, err := getContact(ctx, q, id)
		if err != nil {
			return err
		}
		if err := q.DeleteContact(ctx, id); err != nil {
			return err
		}
		return a.record(ctx, q, AreaPortal, "Removed %s from the portal for %s", c.Name, client.Name)
	})
}

func getContact(ctx context.Context, q *store.Queries, id int64) (store.Contact, store.Client, error) {
	c, err := q.GetContact(ctx, id)
	if err != nil {
		return c, store.Client{}, missing(err, "contact")
	}
	client, err := q.GetClient(ctx, c.ClientID)
	return c, client, err
}

var errPortalOff = &Error{Forbidden, "The client portal is not available. Get in touch with the company you work with."}

// Contact returns someone who may use the portal now, or a Forbidden error if
// it has been turned off for them.
func (a *App) Contact(ctx context.Context, id int64) (Contact, error) {
	row, client, err := getContact(ctx, a.q, id)
	if err != nil {
		return Contact{}, err
	}
	return a.admit(ctx, row, client)
}

func (a *App) admit(ctx context.Context, row store.Contact, client store.Client) (Contact, error) {
	p, err := a.portal(ctx, a.q, client)
	if err == nil && !p.open {
		err = errPortalOff
	}
	return toContact(row, client.Name), err
}

// PortalLogin checks a contact's email and password.
func (a *App) PortalLogin(ctx context.Context, email, password string) (Contact, error) {
	row, err := a.q.GetContactByEmail(ctx, strings.TrimSpace(email))
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Contact{}, err
	}
	hash := nobody
	if row.PasswordHash != nil {
		hash = *row.PasswordHash
	}
	match, err := argon2id.ComparePasswordAndHash(password, hash)
	if err != nil {
		return Contact{}, err
	}
	if !match || row.PasswordHash == nil {
		return Contact{}, ErrLogin
	}
	return a.Contact(ctx, row.ID)
}

// RecordPortalSignIn notes that a contact has signed in.
func (a *App) RecordPortalSignIn(ctx context.Context, c Contact) error {
	return a.tx(ctx, func(q *store.Queries) error {
		now := a.now()
		if err := q.ContactSignedIn(ctx, store.ContactSignedInParams{ID: c.ID, LastSignInAt: &now}); err != nil {
			return err
		}
		return a.record(AsContact(ctx, c), q, AreaPortal, "Signed in to the portal")
	})
}

// PortalLink looks up a contact's link without using it.
func (a *App) PortalLink(ctx context.Context, secret string) (Contact, error) {
	row, err := a.q.GetContactByLink(ctx, store.GetContactByLinkParams{LinkHash: hashSecret(secret), Now: a.now()})
	if errors.Is(err, pgx.ErrNoRows) {
		return Contact{}, errPortalLink
	} else if err != nil {
		return Contact{}, err
	}
	return a.Contact(ctx, row.ID)
}

var errPortalLink = &Error{NotFound, "This link has expired or has already been used. Ask the person who sent it for a new one."}

// UsePortalLink sets a contact's password, and signs them out elsewhere.
func (a *App) UsePortalLink(ctx context.Context, secret, name, password string) (Contact, error) {
	c, err := a.PortalLink(ctx, secret)
	if err != nil {
		return c, err
	}
	if err := text(&name, "your name", 100); err != nil {
		return c, err
	}
	hash, err := hashPassword(password)
	if err != nil {
		return c, err
	}
	err = a.tx(ctx, func(q *store.Queries) error {
		now := a.now()
		id, err := q.TakeContactLink(ctx, store.TakeContactLinkParams{LinkHash: hashSecret(secret), LinkExpiresAt: &now})
		if errors.Is(err, pgx.ErrNoRows) {
			id, err = q.TakeContactReset(ctx, store.TakeContactResetParams{LinkHash: hashSecret(secret), ExpiresAt: now})
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return errPortalLink
		} else if err != nil {
			return err
		}
		row, err := setContactPassword(ctx, q, id, name, hash)
		if err != nil {
			return err
		}
		summary := "Accepted an invite to the portal"
		if c.Joined {
			summary = "Chose a new portal password from a link"
		}
		c = toContact(row, c.ClientName)
		return a.record(AsContact(ctx, c), q, AreaPortal, "%s", summary)
	})
	return c, err
}

// setContactPassword signs a contact out everywhere, and ends every link they
// have.
func setContactPassword(ctx context.Context, q *store.Queries, id int64, name, hash string) (store.Contact, error) {
	if err := q.DeleteContactResets(ctx, id); err != nil {
		return store.Contact{}, err
	}
	return q.SetContactPassword(ctx, store.SetContactPasswordParams{ID: id, PasswordHash: &hash, Name: name})
}

// ChangePortalPassword sets a new password for a contact who knows their
// current one, and signs them out everywhere else.
func (a *App) ChangePortalPassword(ctx context.Context, c Contact, current, next string) (Contact, error) {
	if _, err := a.PortalLogin(ctx, c.Email, current); errors.Is(err, ErrLogin) {
		return c, invalid("That is not your current password.")
	} else if err != nil {
		return c, err
	}
	hash, err := hashPassword(next)
	if err != nil {
		return c, err
	}
	err = a.tx(ctx, func(q *store.Queries) error {
		row, err := setContactPassword(ctx, q, c.ID, c.Name, hash)
		if err != nil {
			return missing(err, "contact")
		}
		c = toContact(row, c.ClientName)
		return a.record(AsContact(ctx, c), q, AreaPortal, "Changed their portal password")
	})
	return c, err
}
