package httpapi

import (
	"context"
	"errors"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/morganzwest/hoursettle/internal/app"
	"github.com/morganzwest/hoursettle/internal/billing"
)

// People at a client sign in to the portal separately from users. A session
// holds one or the other, never both, so neither can be mistaken for the
// other.
const (
	contactKey        = "contact"
	contactVersionKey = "contact-version"
)

type contactContext struct{}

// currentContact returns the signed-in contact. Use it only behind
// requireContact.
func currentContact(r *http.Request) app.Contact {
	return r.Context().Value(contactContext{}).(app.Contact)
}

// contact returns the session's contact, or nil if there is none, they have
// been removed or the portal is no longer on for them.
func (s *server) contact(ctx context.Context) (*app.Contact, error) {
	id := s.sessions.GetInt64(ctx, contactKey)
	if id == 0 {
		return nil, nil
	}
	c, err := s.app.Contact(ctx, id)
	var problem *app.Error
	if errors.As(err, &problem) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	if c.SessionCount != s.sessions.GetInt32(ctx, contactVersionKey) {
		return nil, nil
	}
	return &c, nil
}

func (s *server) requireContact(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := s.contact(r.Context())
		if err != nil {
			s.reply(w, r, nil, err)
			return
		}
		if c == nil {
			writeError(w, http.StatusUnauthorized, "Sign in to continue.")
			return
		}
		ctx := context.WithValue(app.AsContact(r.Context(), *c), contactContext{}, *c)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

type portalSession struct {
	app.PortalBrand
	Contact *app.Contact `json:"contact"`
	Email   bool         `json:"email,omitempty"` // can send a link for a forgotten password
}

func (s *server) portalSession(w http.ResponseWriter, r *http.Request) {
	var body portalSession
	var err error
	if body.PortalBrand, err = s.app.PortalBrand(r.Context()); err == nil && body.Open {
		if body.Contact, err = s.contact(r.Context()); err == nil {
			body.Email, _, err = s.app.EmailOn(r.Context())
		}
	}
	s.reply(w, r, body, err)
}

// beginPortal signs a contact in, and replies with the contact.
func (s *server) beginPortal(w http.ResponseWriter, r *http.Request, c app.Contact, err error) {
	ctx := r.Context()
	if err == nil {
		// Start again with nothing from whoever used this browser before.
		if err = s.sessions.Clear(ctx); err == nil {
			err = s.sessions.RenewToken(ctx)
		}
	}
	if err == nil {
		s.sessions.Put(ctx, contactKey, c.ID)
		s.sessions.Put(ctx, contactVersionKey, c.SessionCount)
		err = s.app.RecordPortalSignIn(ctx, c)
	}
	s.reply(w, r, c, err)
}

func (s *server) portalLogin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if read(w, r, &in) {
		c, err := s.app.PortalLogin(r.Context(), in.Email, in.Password)
		s.beginPortal(w, r, c, err)
	}
}

func (s *server) portalLink(w http.ResponseWriter, r *http.Request) {
	c, err := s.app.PortalLink(r.Context(), chi.URLParam(r, "secret"))
	s.reply(w, r, c, err)
}

func (s *server) usePortalLink(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name     string `json:"name"`
		Password string `json:"password"`
	}
	if read(w, r, &in) {
		c, err := s.app.UsePortalLink(r.Context(), chi.URLParam(r, "secret"), in.Name, in.Password)
		s.beginPortal(w, r, c, err)
	}
}

func (s *server) portalPassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if read(w, r, &in) {
		c, err := s.app.ChangePortalPassword(r.Context(), currentContact(r), in.Current, in.New)
		if err == nil {
			// Every other session has ended. This one carries on.
			if err = s.sessions.RenewToken(r.Context()); err == nil {
				s.sessions.Put(r.Context(), contactVersionKey, c.SessionCount)
			}
		}
		s.reply(w, r, nil, err)
	}
}

// whose says which client a portal route is about. For a contact that is
// always their own. For staff checking what a client sees, it is in the
// address.
type whose func(http.ResponseWriter, *http.Request) (int64, bool)

func ownClient(_ http.ResponseWriter, r *http.Request) (int64, bool) {
	return currentContact(r).ClientID, true
}

// portalRoutes are the portal's pages, for a contact or for staff.
func (s *server) portalRoutes(r chi.Router, client whose) {
	r.Get("/home", func(w http.ResponseWriter, r *http.Request) {
		if id, ok := client(w, r); ok {
			out, err := s.app.PortalHome(r.Context(), id)
			s.reply(w, r, out, err)
		}
	})
	r.Get("/time", func(w http.ResponseWriter, r *http.Request) {
		if id, ok := client(w, r); ok {
			if m, ok := queryMonth(w, r); ok {
				out, err := s.app.PortalTime(r.Context(), id, m)
				s.reply(w, r, out, err)
			}
		}
	})
	r.Get("/time.xlsx", func(w http.ResponseWriter, r *http.Request) {
		if id, ok := client(w, r); ok {
			if m, ok := queryMonth(w, r); ok {
				s.portalExport(w, r, id, m)
			}
		}
	})
	r.Get("/invoices/{invoice}", func(w http.ResponseWriter, r *http.Request) {
		if id, ok := client(w, r); ok {
			if invoice, ok := number(w, r, "invoice"); ok {
				out, err := s.app.PortalInvoicePage(r.Context(), id, invoice)
				s.reply(w, r, out, err)
			}
		}
	})
	r.With(s.slowDownEach(30)).Get("/invoices/{invoice}/pdf", func(w http.ResponseWriter, r *http.Request) {
		if id, ok := client(w, r); ok {
			if invoice, ok := number(w, r, "invoice"); ok {
				out, err := s.app.PortalInvoicePDF(r.Context(), id, invoice)
				s.sendPDF(w, r, out, err)
			}
		}
	})
}

func queryMonth(w http.ResponseWriter, r *http.Request) (billing.Month, bool) {
	var m billing.Month
	if err := m.UnmarshalText([]byte(r.URL.Query().Get("month"))); err != nil {
		writeError(w, http.StatusBadRequest, "Give the month like 2026-03.")
		return m, false
	}
	return m, true
}

// For those who run billing.

func (s *server) clientPortal(w http.ResponseWriter, r *http.Request) {
	if id, ok := id(w, r); ok {
		out, err := s.app.ClientPortal(r.Context(), id)
		s.reply(w, r, out, err)
	}
}

func (s *server) updateClientPortal(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Enabled bool            `json:"enabled"`
		View    *app.PortalView `json:"view"`
	}
	if id, ok := id(w, r); ok && read(w, r, &in) {
		s.reply(w, r, nil, s.app.UpdateClientPortal(r.Context(), id, in.Enabled, in.View))
	}
}

func (s *server) inviteContact(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name  string `json:"name"`
		Email string `json:"email"`
		sending
	}
	if id, ok := id(w, r); ok && read(w, r, &in) {
		link, err := s.app.InviteContact(r.Context(), id, in.Name, in.Email, in.Send)
		s.reply(w, r, secret{link}, err)
	}
}

func (s *server) contactLink(w http.ResponseWriter, r *http.Request) {
	var in sending
	if id, ok := id(w, r); ok && readIfAny(w, r, &in) {
		link, err := s.app.ContactLink(r.Context(), id, in.Send)
		s.reply(w, r, secret{link}, err)
	}
}

func (s *server) removeContact(w http.ResponseWriter, r *http.Request) {
	if id, ok := id(w, r); ok {
		s.reply(w, r, nil, s.app.RemoveContact(r.Context(), id))
	}
}

// For admins.

func (s *server) portalPanel(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.PortalPanel(r.Context())
	s.reply(w, r, out, err)
}

func (s *server) updatePortal(w http.ResponseWriter, r *http.Request) {
	var in app.PortalSettings
	if read(w, r, &in) {
		s.reply(w, r, nil, s.app.UpdatePortalSettings(r.Context(), in))
	}
}

// logo is open to everyone, because the portal's sign-in page shows it.
func (s *server) logo(w http.ResponseWriter, r *http.Request) {
	logo, err := s.app.Logo(r.Context())
	if err != nil {
		s.reply(w, r, nil, err)
		return
	}
	w.Header().Set("Content-Type", logo.Type)
	if r.URL.Query().Get("v") == logo.Version {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	}
	_, _ = w.Write(logo.Image)
}

func (s *server) setLogo(w http.ResponseWriter, r *http.Request) {
	image, err := io.ReadAll(http.MaxBytesReader(w, r.Body, app.MaxLogo))
	var large *http.MaxBytesError
	switch {
	case errors.As(err, &large):
		writeError(w, http.StatusUnprocessableEntity, "Choose a picture smaller than 1 MB.")
	case err != nil:
		writeError(w, http.StatusBadRequest, "That request could not be read.")
	case len(image) == 0:
		writeError(w, http.StatusUnprocessableEntity, "Choose a picture.")
	default:
		s.reply(w, r, nil, s.app.SetLogo(r.Context(), image))
	}
}

func (s *server) deleteLogo(w http.ResponseWriter, r *http.Request) {
	s.reply(w, r, nil, s.app.SetLogo(r.Context(), nil))
}
