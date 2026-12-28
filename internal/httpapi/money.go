package httpapi

import (
	"errors"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/morganzwest/hoursettle/internal/app"
	"github.com/morganzwest/hoursettle/internal/billing"
)

// Extra hours, online payment and profit.

// stripeWebhook takes messages from Stripe. What is signed is the body exactly
// as it arrived, so nothing may read it first.
func (s *server) stripeWebhook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "That request could not be read.")
		return
	}
	err = s.app.StripeEvent(r.Context(), body, r.Header.Get("Stripe-Signature"))
	if errors.Is(err, app.ErrStripeSignature) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	} else if errors.Is(err, app.ErrStripeUnready) {
		// Anybody could have sent it, so say no more. Stripe tries again later.
		s.log.Warn("webhook", "error", err)
		writeError(w, http.StatusServiceUnavailable, "Not at the moment.")
		return
	}
	s.reply(w, r, nil, err)
}

// For a contact only. Staff who check what a client sees cannot use these.

func (s *server) payInvoice(w http.ResponseWriter, r *http.Request) {
	if invoice, ok := number(w, r, "invoice"); ok {
		address, err := s.app.Pay(r.Context(), currentContact(r), invoice)
		s.reply(w, r, map[string]string{"url": address}, err)
	}
}

func (s *server) answerExtra(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Agree *bool  `json:"agree"`
		Note  string `json:"note"`
	}
	if id, ok := id(w, r); ok && read(w, r, &in) {
		if in.Agree == nil {
			writeError(w, http.StatusBadRequest, "Say whether you agree.")
			return
		}
		s.reply(w, r, nil, s.app.AnswerExtra(r.Context(), currentContact(r), id, *in.Agree, in.Note))
	}
}

// For those who run billing.

func (s *server) quoteExtra(w http.ResponseWriter, r *http.Request) {
	if id, ok := id(w, r); ok {
		if m, ok := queryMonth(w, r); ok {
			out, err := s.app.QuoteExtra(r.Context(), id, m)
			s.reply(w, r, out, err)
		}
	}
}

func (s *server) askExtra(w http.ResponseWriter, r *http.Request) {
	var in app.ExtraInput
	if id, ok := id(w, r); ok && read(w, r, &in) {
		request, err := s.app.AskExtra(r.Context(), currentUser(r), id, in)
		s.reply(w, r, map[string]int64{"id": request}, err)
	}
}

func (s *server) recentExtra(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.RecentRequests(r.Context())
	s.reply(w, r, out, err)
}

func (s *server) withdrawExtra(w http.ResponseWriter, r *http.Request) {
	if id, ok := id(w, r); ok {
		s.reply(w, r, nil, s.app.WithdrawExtra(r.Context(), id))
	}
}

func (s *server) invoicePayments(w http.ResponseWriter, r *http.Request) {
	if id, ok := id(w, r); ok {
		out, err := s.app.InvoicePayments(r.Context(), id)
		s.reply(w, r, out, err)
	}
}

func (s *server) paymentStatus(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.PaymentStatus(r.Context())
	s.reply(w, r, out, err)
}

func (s *server) dealWithPayment(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Problem string `json:"problem"`
	}
	if read(w, r, &in) {
		s.reply(w, r, nil, s.app.DealWithPayment(r.Context(), currentUser(r), chi.URLParam(r, "payment"), in.Problem))
	}
}

// For admins.

func (s *server) stripePanel(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.StripePanel(r.Context())
	s.reply(w, r, out, err)
}

func (s *server) updateStripe(w http.ResponseWriter, r *http.Request) {
	var in app.StripeSettings
	if read(w, r, &in) {
		s.reply(w, r, nil, s.app.UpdateStripe(r.Context(), in))
	}
}

func (s *server) profit(w http.ResponseWriter, r *http.Request) {
	var from, to billing.Month
	if from.UnmarshalText([]byte(r.URL.Query().Get("from"))) != nil || to.UnmarshalText([]byte(r.URL.Query().Get("to"))) != nil {
		writeError(w, http.StatusBadRequest, "Give the months like 2026-03.")
		return
	}
	out, err := s.app.Profit(r.Context(), from, to)
	s.reply(w, r, out, err)
}

func (s *server) costs(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.Costs(r.Context())
	s.reply(w, r, out, err)
}

func (s *server) setCost(w http.ResponseWriter, r *http.Request) {
	var in struct {
		From  *billing.Date  `json:"from"`
		Pence *billing.Pence `json:"hourPence"`
	}
	if id, ok := id(w, r); ok && read(w, r, &in) {
		if in.Pence == nil {
			writeError(w, http.StatusBadRequest, "Give the cost.")
			return
		}
		s.reply(w, r, nil, s.app.SetCost(r.Context(), id, app.Cost{From: in.From, Pence: *in.Pence}))
	}
}

func (s *server) deleteCost(w http.ResponseWriter, r *http.Request) {
	id, ok := id(w, r)
	if !ok {
		return
	}
	var from *billing.Date
	if text := r.URL.Query().Get("from"); text != "" {
		from = new(billing.Date)
		if err := from.UnmarshalText([]byte(text)); err != nil {
			writeError(w, http.StatusBadRequest, "Give the date like 2026-03-31.")
			return
		}
	}
	s.reply(w, r, nil, s.app.DeleteCost(r.Context(), id, from))
}
