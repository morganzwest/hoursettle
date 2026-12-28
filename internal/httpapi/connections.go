package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/morganzwest/hoursettle/internal/app"
	"github.com/morganzwest/hoursettle/internal/billing"
	"github.com/morganzwest/hoursettle/internal/books"
)

const (
	accountingKey       = "accounting"        // state while they are at Xero or QuickBooks
	accountingNoticeKey = "accounting-notice" // why connecting failed, shown once
)

// billingConnections are for whoever runs billing.
func (s *server) billingConnections(r chi.Router) {
	files := s.slowDownEach(30) // as each can be large
	r.Get("/imports", s.imports)
	r.With(files).Post("/imports/{kind}", s.importFile)
	r.Get("/imports/{kind}/example.csv", s.importExample)
	r.With(files).Post("/imports/{kind}/missing.csv", s.importMissing)
	r.Delete("/imports/{id}", s.undoImport)

	r.Get("/books", s.books)
	r.With(s.slowDownEach(6)).Post("/books/check", s.checkBooks)
	r.Get("/books/contacts", s.bookContacts)
	r.Get("/invoices/{id}/books", s.invoiceBook)
	r.Post("/invoices/{id}/books", s.sendToBooks)
	r.Put("/invoices/{id}/books/contact", s.chooseBookContact)
}

// adminConnections are for admins. Changing anything needs a recent sign-in,
// as each can let something else in, or send the company's money elsewhere.
func (s *server) adminConnections(r chi.Router) {
	r.Get("/keys", s.keys)
	r.Get("/webhooks", s.webhooks)
	r.Get("/webhooks/{id}/messages", s.webhookMessages)
	r.Post("/webhooks/{id}/test", s.testWebhook)
	r.Post("/webhooks/{id}/messages/{message}", s.resendWebhook)
	r.Get("/accounting", s.accounting)
	r.Get("/accounting/choices", s.accountingChoices)
	r.Get("/accounting/callback", s.accountingFinish)
	r.Group(func(r chi.Router) {
		r.Use(s.requireRecent)
		r.Post("/keys", s.createKey)
		r.Delete("/keys/{id}", s.deleteKey)
		r.Post("/webhooks", s.createWebhook)
		r.Put("/webhooks/{id}", s.updateWebhook)
		r.Delete("/webhooks/{id}", s.deleteWebhook)
		r.Post("/webhooks/{id}/secret", s.newWebhookSecret)
		r.Put("/accounting/app", s.updateAccountingApp)
		r.Post("/accounting/connect", s.accountingStart)
		r.Delete("/accounting/connection", s.disconnectAccounting)
		r.Put("/accounting/settings", s.updateAccounting)
	})
}

func (s *server) imports(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.Imports(r.Context())
	s.reply(w, r, out, err)
}

// readImport reads a file and what to do with it. The file is the whole body,
// so that nothing about it has to be escaped.
func (s *server) readImport(w http.ResponseWriter, r *http.Request) (app.ImportPreview, error, bool) {
	// A large file takes longer than anything else that is sent here.
	if err := http.NewResponseController(w).SetReadDeadline(time.Now().Add(5 * time.Minute)); err != nil {
		s.log.Warn("no more time for a file", "error", err)
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, app.MostImported))
	if _, big := errors.AsType[*http.MaxBytesError](err); big {
		writeError(w, http.StatusRequestEntityTooLarge, "That file is larger than 5 MB. Split it into several.")
		return app.ImportPreview{}, nil, false
	} else if err != nil {
		writeError(w, http.StatusBadRequest, "The file did not arrive. Try again.")
		return app.ImportPreview{}, nil, false
	}
	query := r.URL.Query()
	o := app.ImportOptions{
		Kind: chi.URLParam(r, "kind"), File: query.Get("file"), Save: query.Get("save"),
		NotBillable: query.Get("notBillable") == "true", AddPeople: query.Get("addPeople") == "true",
	}
	if text := query.Get("billedTo"); text != "" {
		o.BilledTo = new(billing.Date)
		if err := o.BilledTo.UnmarshalText([]byte(text)); err != nil {
			writeError(w, http.StatusBadRequest, "Give billedTo as a date like 2026-03-31.")
			return app.ImportPreview{}, nil, false
		}
	}
	out, err := s.app.Import(r.Context(), currentUser(r), raw, o)
	return out, err, true
}

func (s *server) importFile(w http.ResponseWriter, r *http.Request) {
	if out, err, ok := s.readImport(w, r); ok {
		s.reply(w, r, out, err)
	}
}

func (s *server) importExample(w http.ResponseWriter, r *http.Request) {
	kind := chi.URLParam(r, "kind")
	rows, err := app.ImportExample(kind)
	if err != nil {
		s.reply(w, r, nil, err)
		return
	}
	writeCSV(w, "example-"+kind+".csv", rows)
}

// importMissing makes a file of the clients or projects that a file of time
// needs and are not here, to import first.
func (s *server) importMissing(w http.ResponseWriter, r *http.Request) {
	what := r.URL.Query().Get("what")
	out, err, ok := s.readImport(w, r)
	if !ok {
		return
	} else if err != nil {
		s.reply(w, r, nil, err)
		return
	}
	rows := [][]string{{"Name"}}
	if what != app.ImportProjects {
		what = app.ImportClients
		for _, c := range out.NewClients {
			rows = append(rows, []string{plain(c)})
		}
	} else {
		rows = [][]string{{"Client", "Project", "Agreement"}}
		for _, p := range out.NewProjects {
			rows = append(rows, []string{plain(p[0]), plain(p[1]), ""})
		}
	}
	writeCSV(w, "missing-"+what+".csv", rows)
}

func (s *server) undoImport(w http.ResponseWriter, r *http.Request) {
	if id, ok := id(w, r); ok {
		s.reply(w, r, nil, s.app.UndoImport(r.Context(), currentUser(r), id))
	}
}

func (s *server) keys(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.Keys(r.Context())
	s.reply(w, r, out, err)
}

func (s *server) createKey(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name        string        `json:"name"`
		Permissions []string      `json:"permissions"`
		LastDay     *billing.Date `json:"lastDay"`
	}
	if !read(w, r, &in) {
		return
	}
	id, secret, err := s.app.CreateKey(r.Context(), currentUser(r), app.Key{Name: in.Name, Permissions: in.Permissions, LastDay: in.LastDay})
	s.reply(w, r, map[string]any{"id": id, "secret": secret}, err)
}

func (s *server) deleteKey(w http.ResponseWriter, r *http.Request) {
	if id, ok := id(w, r); ok {
		s.reply(w, r, nil, s.app.DeleteKey(r.Context(), id))
	}
}

type webhookBody struct {
	URL     string   `json:"url"`
	Events  []string `json:"events"`
	Enabled bool     `json:"enabled"`
}

func (s *server) webhooks(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.Webhooks(r.Context())
	s.reply(w, r, out, err)
}

func (s *server) createWebhook(w http.ResponseWriter, r *http.Request) {
	var in webhookBody
	if !read(w, r, &in) {
		return
	}
	id, secret, err := s.app.CreateWebhook(r.Context(), app.Webhook{URL: in.URL, Events: in.Events})
	s.reply(w, r, map[string]any{"id": id, "secret": secret}, err)
}

func (s *server) updateWebhook(w http.ResponseWriter, r *http.Request) {
	var in webhookBody
	if id, ok := id(w, r); ok && read(w, r, &in) {
		s.reply(w, r, nil, s.app.UpdateWebhook(r.Context(), app.Webhook{ID: id, URL: in.URL, Events: in.Events, Enabled: in.Enabled}))
	}
}

func (s *server) deleteWebhook(w http.ResponseWriter, r *http.Request) {
	if id, ok := id(w, r); ok {
		s.reply(w, r, nil, s.app.DeleteWebhook(r.Context(), id))
	}
}

func (s *server) newWebhookSecret(w http.ResponseWriter, r *http.Request) {
	if id, ok := id(w, r); ok {
		secret, err := s.app.NewWebhookSecret(r.Context(), id)
		s.reply(w, r, map[string]string{"secret": secret}, err)
	}
}

func (s *server) webhookMessages(w http.ResponseWriter, r *http.Request) {
	id, ok := id(w, r)
	if !ok {
		return
	}
	if before, ok := queryNumber(w, r, "before"); ok {
		out, err := s.app.WebhookMessages(r.Context(), id, before)
		s.reply(w, r, out, err)
	}
}

func (s *server) testWebhook(w http.ResponseWriter, r *http.Request) {
	if id, ok := id(w, r); ok {
		s.reply(w, r, nil, s.app.TestWebhook(r.Context(), id))
	}
}

func (s *server) resendWebhook(w http.ResponseWriter, r *http.Request) {
	id, ok := id(w, r)
	if !ok {
		return
	}
	if message, ok := number(w, r, "message"); ok {
		s.reply(w, r, nil, s.app.ResendWebhook(r.Context(), id, message))
	}
}

func (s *server) accounting(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.Accounting(r.Context())
	if err == nil {
		out.Notice = s.sessions.PopString(r.Context(), accountingNoticeKey)
	}
	s.reply(w, r, out, err)
}

func (s *server) updateAccountingApp(w http.ResponseWriter, r *http.Request) {
	var in app.AccountingApp
	if read(w, r, &in) {
		s.reply(w, r, nil, s.app.UpdateAccountingApp(r.Context(), in))
	}
}

func (s *server) accountingChoices(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.AccountingChoices(r.Context())
	s.reply(w, r, out, err)
}

func (s *server) updateAccounting(w http.ResponseWriter, r *http.Request) {
	var in app.AccountingSettings
	if read(w, r, &in) {
		s.reply(w, r, nil, s.app.UpdateAccountingSettings(r.Context(), in))
	}
}

// accountingStart returns where to go to connect, and remembers that it was
// this person who asked.
func (s *server) accountingStart(w http.ResponseWriter, r *http.Request) {
	address, flow, err := s.app.StartAccounting(r.Context())
	if err == nil {
		var state []byte
		if state, err = json.Marshal(flow); err == nil {
			s.sessions.Put(r.Context(), accountingKey, string(state))
		}
	}
	s.reply(w, r, map[string]string{"url": address}, err)
}

func (s *server) accountingFinish(w http.ResponseWriter, r *http.Request) {
	var flow app.AccountingFlow
	// Nothing stored leaves the flow empty, which is refused.
	_ = json.Unmarshal([]byte(s.sessions.PopString(r.Context(), accountingKey)), &flow)
	if err := s.app.FinishAccounting(r.Context(), flow, r.URL.Query()); err != nil {
		message := "Something went wrong. Try again."
		if problem, ok := errors.AsType[*app.Error](err); ok {
			message = problem.Message
		} else {
			s.log.Error("accounting not connected", "error", err)
		}
		s.sessions.Put(r.Context(), accountingNoticeKey, message)
	}
	http.Redirect(w, r, "/connections", http.StatusSeeOther)
}

func (s *server) disconnectAccounting(w http.ResponseWriter, r *http.Request) {
	s.reply(w, r, nil, s.app.DisconnectAccounting(r.Context()))
}

func (s *server) books(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.Books(r.Context())
	// Null says that nothing is connected, which is not the same as no reply.
	s.reply(w, r, map[string]any{"books": out}, err)
}

func (s *server) checkBooks(w http.ResponseWriter, r *http.Request) {
	s.reply(w, r, nil, s.app.CheckBooks(r.Context()))
}

func (s *server) bookContacts(w http.ResponseWriter, r *http.Request) {
	out, err := s.app.BookContacts(r.Context(), r.URL.Query().Get("search"))
	s.reply(w, r, out[:min(len(out), 50)], err)
}

func (s *server) invoiceBook(w http.ResponseWriter, r *http.Request) {
	if id, ok := id(w, r); ok {
		out, err := s.app.InvoiceBook(r.Context(), id)
		s.reply(w, r, out, err)
	}
}

func (s *server) sendToBooks(w http.ResponseWriter, r *http.Request) {
	var in struct {
		AddClient bool `json:"addClient"`
	}
	if id, ok := id(w, r); ok && readIfAny(w, r, &in) {
		s.reply(w, r, nil, s.app.SendToBooks(r.Context(), id, in.AddClient))
	}
}

func (s *server) chooseBookContact(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Book int64  `json:"bookId"`
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if id, ok := id(w, r); ok && read(w, r, &in) {
		s.reply(w, r, nil, s.app.ChooseBookContact(r.Context(), id, in.Book, books.Contact{ID: in.ID, Name: in.Name}))
	}
}
