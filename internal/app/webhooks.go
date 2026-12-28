package app

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/morganzwest/hoursettle/internal/billing"
	"github.com/morganzwest/hoursettle/internal/outbound"
	"github.com/morganzwest/hoursettle/internal/store"
)

// What a webhook can be told about.
const (
	ClientAdded     = "client.added"
	ClientChanged   = "client.changed"
	ProjectAdded    = "project.added"
	ProjectChanged  = "project.changed"
	MonthClosed     = "month.closed"
	MonthReopened   = "month.reopened"
	InvoiceIssued   = "invoice.issued"
	InvoicePaid     = "invoice.paid"
	InvoiceUnpaid   = "invoice.unpaid"
	InvoiceVoided   = "invoice.voided"
	webhookTest     = "test"
	mostWebhooks    = 10
	webhookKept     = 30 * 24 * time.Hour
	webhookExpires  = 24 * time.Hour
	webhookSweeps   = time.Hour
	webhookPurpose  = "webhook signing secret"
	connectionsWait = "Connections are turned off on the server."
)

var webhookEvents = []string{
	ClientAdded, ClientChanged, ProjectAdded, ProjectChanged, MonthClosed, MonthReopened,
	InvoiceIssued, InvoicePaid, InvoiceUnpaid, InvoiceVoided,
}

// webhookWaits is how long to leave after each try that fails. After the last,
// it has failed for good.
var webhookWaits = []time.Duration{time.Minute, 5 * time.Minute, 30 * time.Minute, 2 * time.Hour, 6 * time.Hour, 12 * time.Hour}

// Webhook is an address to tell when something happens.
type Webhook struct {
	ID      int64    `json:"id"`
	URL     string   `json:"url"`
	Events  []string `json:"events"`
	Enabled bool     `json:"enabled"`
	// Problem is why the latest message was not accepted, or empty.
	Problem string     `json:"problem"`
	LastAt  *time.Time `json:"lastAt"`
}

// WebhookMessage is one thing an address was told, or will be.
type WebhookMessage struct {
	ID        int64      `json:"id"`
	MessageID string     `json:"messageId"`
	Event     string     `json:"event"`
	Status    string     `json:"status"` // waiting, accepted, failed or cancelled
	Attempts  int32      `json:"attempts"`
	Answer    *int32     `json:"answer"` // the HTTP status
	Problem   string     `json:"problem"`
	At        time.Time  `json:"at"`
	TriedAt   *time.Time `json:"triedAt"`
	NextAt    *time.Time `json:"nextAt"` // for one that is waiting
}

// WebhookMessages is a page of them, newest first.
type WebhookMessages struct {
	Messages []WebhookMessage `json:"messages"`
	More     bool             `json:"more"`
}

// Webhooks lists the addresses.
func (a *App) Webhooks(ctx context.Context) ([]Webhook, error) {
	rows, err := a.q.ListWebhooks(ctx)
	out := []Webhook{}
	for _, r := range rows {
		w := Webhook{ID: r.ID, URL: r.Url, Events: r.Events, Enabled: r.Enabled, LastAt: r.LastTriedAt}
		if r.LastStatus != "accepted" {
			w.Problem = r.LastProblem
		}
		out = append(out, w)
	}
	return out, err
}

func (a *App) checkWebhook(w *Webhook) error {
	if err := text(&w.URL, "an address", 500); err != nil {
		return err
	}
	u, err := url.Parse(w.URL)
	switch {
	case err != nil || u.Hostname() == "" || u.Opaque != "":
		return invalid("Enter an address like https://example.com/hoursettle.")
	case u.Scheme != "https":
		return invalid("The address must start with https://, so that nobody can read the messages on their way.")
	case u.User != nil:
		return invalid("Leave the username and password out of the address. The receiver can check the signature instead.")
	case u.Fragment != "":
		return invalid("Leave out the part of the address after #.")
	}
	// What a name leads to is checked each time, when connecting to it.
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil && !a.anyAddress && !outbound.Public(ip) {
		return errWebhookPrivate
	}
	seen := []string{}
	for _, e := range w.Events {
		if !slices.Contains(webhookEvents, e) {
			return invalid("%q is not something to be told about.", e)
		}
		if !slices.Contains(seen, e) {
			seen = append(seen, e)
		}
	}
	if w.Events = seen; len(seen) == 0 {
		return invalid("Choose what to be told about.")
	}
	return nil
}

var errWebhookPrivate = invalid("That address is not on the public internet. Hoursettle only sends to addresses that are.")

func newWebhookSecret() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return "whsec_" + base64.StdEncoding.EncodeToString(b)
}

// CreateWebhook adds an address. It returns the secret that messages are
// signed with, which is not shown again.
func (a *App) CreateWebhook(ctx context.Context, w Webhook) (id int64, secret string, err error) {
	if a.vault == nil {
		return 0, "", errNoKey
	}
	if err := a.checkWebhook(&w); err != nil {
		return 0, "", err
	}
	secret = newWebhookSecret()
	err = a.tx(ctx, func(q *store.Queries) error {
		if err := q.LockWebhooks(ctx); err != nil {
			return err
		}
		if n, err := q.CountWebhooks(ctx); err != nil {
			return err
		} else if n >= mostWebhooks {
			return conflict("There can be %d addresses. Delete one first.", mostWebhooks)
		}
		id, err = q.CreateWebhook(ctx, store.CreateWebhookParams{
			Url: w.URL, Events: w.Events, Enabled: true, Secret: a.vault.seal(secret, webhookPurpose), CreatedAt: a.now(),
		})
		if err != nil {
			return err
		}
		return a.record(ctx, q, AreaCompany, "Added a webhook to %s", hostOf(w.URL))
	})
	return id, secret, err
}

// hostOf is the part of an address worth keeping in a log: the rest can hold a
// secret.
func hostOf(address string) string {
	u, err := url.Parse(address)
	if err != nil {
		return "an address"
	}
	return u.Host
}

// UpdateWebhook changes an address, what it is told, or whether it is told
// anything.
func (a *App) UpdateWebhook(ctx context.Context, w Webhook) error {
	if err := a.checkWebhook(&w); err != nil {
		return err
	}
	defer a.connecting.wake() // for any that were hurried
	return a.tx(ctx, func(q *store.Queries) error {
		old, err := q.LockWebhook(ctx, w.ID)
		if err != nil {
			return missing(err, "webhook")
		}
		if err := q.UpdateWebhook(ctx, store.UpdateWebhookParams{ID: w.ID, Url: w.URL, Events: w.Events, Enabled: w.Enabled}); err != nil {
			return err
		}
		if old.Enabled != w.Enabled {
			if !w.Enabled {
				if err := q.CancelWebhookMessages(ctx, w.ID); err != nil {
					return err
				}
			}
			if err := a.record(ctx, q, AreaCompany, "Turned %s the webhook to %s", onOff(w.Enabled), hostOf(w.URL)); err != nil {
				return err
			}
		}
		if old.Url != w.URL {
			// Perhaps it is right now.
			if err := q.HurryWebhookMessages(ctx, store.HurryWebhookMessagesParams{WebhookID: w.ID, Now: a.now()}); err != nil {
				return err
			}
		}
		var what changes
		what.add(old.Url != w.URL, "address")
		what.add(!slices.Equal(old.Events, w.Events), "events")
		if len(what) == 0 {
			return nil
		}
		return a.record(ctx, q, AreaCompany, "Changed the %s of the webhook to %s", what, hostOf(old.Url))
	})
}

// NewWebhookSecret replaces an address's signing secret.
func (a *App) NewWebhookSecret(ctx context.Context, id int64) (string, error) {
	if a.vault == nil {
		return "", errNoKey
	}
	secret := newWebhookSecret()
	return secret, a.tx(ctx, func(q *store.Queries) error {
		w, err := q.LockWebhook(ctx, id)
		if err != nil {
			return missing(err, "webhook")
		}
		if err := q.SetWebhookSecret(ctx, store.SetWebhookSecretParams{ID: id, Secret: a.vault.seal(secret, webhookPurpose)}); err != nil {
			return err
		}
		return a.record(ctx, q, AreaCompany, "Replaced the signing secret of the webhook to %s", hostOf(w.Url))
	})
}

// DeleteWebhook forgets an address and its messages.
func (a *App) DeleteWebhook(ctx context.Context, id int64) error {
	return a.tx(ctx, func(q *store.Queries) error {
		w, err := q.LockWebhook(ctx, id)
		if err != nil {
			return missing(err, "webhook")
		}
		if err := q.DeleteWebhook(ctx, id); err != nil {
			return err
		}
		return a.record(ctx, q, AreaCompany, "Deleted the webhook to %s", hostOf(w.Url))
	})
}

// WebhookMessages returns up to 50 messages before the one given, or the
// latest.
func (a *App) WebhookMessages(ctx context.Context, id int64, before *int64) (WebhookMessages, error) {
	out := WebhookMessages{Messages: []WebhookMessage{}}
	if _, err := a.q.GetWebhook(ctx, id); err != nil {
		return out, missing(err, "webhook")
	}
	rows, err := a.q.ListWebhookMessages(ctx, store.ListWebhookMessagesParams{WebhookID: id, Before: before})
	out.More = len(rows) > 50
	for _, r := range rows[:min(len(rows), 50)] {
		m := WebhookMessage{
			ID: r.ID, MessageID: r.MessageID, Event: r.Event, Status: r.Status, Attempts: r.Attempts, Answer: r.Answer,
			Problem: r.Problem, At: r.CreatedAt, TriedAt: r.TriedAt,
		}
		if r.Status == "waiting" {
			m.NextAt = &r.NextAt
		}
		out.Messages = append(out.Messages, m)
	}
	return out, err
}

// TestWebhook sends an address a message that means nothing.
func (a *App) TestWebhook(ctx context.Context, id int64) error {
	return a.tellAgain(ctx, id, func(*store.Queries) (store.WebhookMessage, error) {
		message, body, err := a.webhookBody(webhookTest, about{})
		return store.WebhookMessage{MessageID: message, Event: webhookTest, Body: body}, err
	})
}

// ResendWebhook sends a message again, with the same number. One that waits
// for its next try is tried now.
func (a *App) ResendWebhook(ctx context.Context, id, message int64) error {
	return a.tellAgain(ctx, id, func(q *store.Queries) (store.WebhookMessage, error) {
		m, err := q.GetWebhookMessage(ctx, store.GetWebhookMessageParams{ID: message, WebhookID: id})
		return m, missing(err, "message")
	})
}

func (a *App) tellAgain(ctx context.Context, id int64, which func(*store.Queries) (store.WebhookMessage, error)) error {
	if a.connectionsOff {
		return conflict(connectionsWait)
	}
	defer a.connecting.wake()
	return a.tx(ctx, func(q *store.Queries) error {
		w, err := q.LockWebhook(ctx, id)
		if err != nil {
			return missing(err, "webhook")
		}
		if !w.Enabled {
			return conflict("Turn this webhook on first.")
		}
		m, err := which(q)
		if err != nil {
			return err
		}
		if m.Status == "waiting" {
			return q.HurryWebhookMessages(ctx, store.HurryWebhookMessagesParams{WebhookID: id, Now: a.now(), Message: &m.ID})
		}
		return q.AddWebhookMessage(ctx, store.AddWebhookMessageParams{WebhookID: id, MessageID: m.MessageID, Event: m.Event, Body: m.Body, NextAt: a.now()})
	})
}

// about is what a message says something happened to: numbers in the API, and
// nothing else.
type about struct {
	Client    *int64         `json:"clientId,omitempty"`
	Project   *int64         `json:"projectId,omitempty"`
	Agreement *int64         `json:"agreementId,omitempty"`
	Month     *billing.Month `json:"month,omitempty"`
	Invoice   *int64         `json:"invoiceId,omitempty"`
}

func (a *App) webhookBody(event string, what about) (id, body string, err error) {
	id = "msg_" + rand.Text()
	raw, err := json.Marshal(struct {
		ID   string    `json:"id"`
		Type string    `json:"type"`
		At   time.Time `json:"timestamp"`
		Data about     `json:"data"`
	}{id, event, a.now().UTC().Truncate(time.Second), what})
	return id, string(raw), err
}

// announce queues a message to every address that wants to know. Call it in
// the same transaction as the change, so that nothing is said of one that did
// not happen.
func (a *App) announce(ctx context.Context, q *store.Queries, event string, what about) error {
	if a.connectionsOff {
		return nil
	}
	id, body, err := a.webhookBody(event, what)
	if err != nil {
		return err
	}
	return q.Announce(ctx, store.AnnounceParams{MessageID: id, Event: event, Body: body, Now: a.now()})
}

// tell starts sending what is waiting, to each address by itself, so that one
// that is slow does not hold up another. It does not wait for them.
func (a *App) tell(ctx context.Context) error {
	now := a.now()
	if a.connecting.time("webhooks", now, webhookSweeps) {
		if err := a.q.ExpireWebhookMessages(ctx, store.ExpireWebhookMessagesParams{Before: now.Add(-webhookExpires), Now: now}); err != nil {
			return err
		}
		if err := a.q.DeleteOldWebhookMessages(ctx, now.Add(-webhookKept)); err != nil {
			return err
		}
	}
	due, err := a.q.ListWebhooksDue(ctx, now)
	for _, id := range due {
		a.connecting.start(id, func() {
			defer func() {
				if p := recover(); p != nil {
					a.log.Error("webhook failed", "webhook", id, "error", fmt.Sprintf("panic: %v\n%s", p, debug.Stack()))
				}
			}()
			if err := a.tellOne(ctx, id); err != nil && ctx.Err() == nil {
				a.log.Error("webhook failed", "webhook", id, "error", err)
			}
		})
	}
	return err
}

// tellOne sends what is waiting for one address, until something is not
// accepted.
func (a *App) tellOne(ctx context.Context, id int64) error {
	for ctx.Err() == nil {
		w, err := a.q.GetWebhook(ctx, id) // each time, in case it was changed
		if errors.Is(err, pgx.ErrNoRows) || err == nil && !w.Enabled {
			return nil
		} else if err != nil {
			return err
		}
		m, err := a.q.ClaimWebhookMessage(ctx, store.ClaimWebhookMessageParams{WebhookID: id, Now: a.now(), Until: a.now().Add(time.Minute)})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		} else if err != nil {
			return err
		}
		// One that has started is finished, even if the server is told to stop.
		done := context.WithoutCancel(ctx)
		answer, problem := a.post(done, w, m)
		p := store.FinishWebhookMessageParams{ID: m.ID, Attempts: m.Attempts, Status: "accepted", NextAt: a.now(), Answer: answer, Problem: problem}
		if problem != "" {
			if p.Status = "failed"; int(m.Attempts) <= len(webhookWaits) {
				p.Status, p.NextAt = "waiting", a.now().Add(webhookWaits[m.Attempts-1])
			}
		}
		if err := a.q.FinishWebhookMessage(done, p); err != nil || problem != "" {
			return err
		}
	}
	return nil
}

// post sends one message. It returns the status that came back, if one did,
// and what was wrong.
func (a *App) post(ctx context.Context, w store.Webhook, m store.WebhookMessage) (*int32, string) {
	secret, err := a.vault.open(w.Secret, webhookPurpose)
	if err != nil {
		return nil, "Its signing secret cannot be read, because HOURSETTLE_SECRET_KEY has changed. Make a new secret."
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.Url, strings.NewReader(m.Body))
	if err != nil {
		return nil, "The address could not be used."
	}
	at := strconv.FormatInt(a.now().Unix(), 10)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Hoursettle")
	req.Header.Set("Webhook-Id", m.MessageID)
	req.Header.Set("Webhook-Timestamp", at)
	req.Header.Set("Webhook-Signature", signWebhook(secret, m.MessageID, at, m.Body))
	res, err := a.webhooks.Do(req)
	switch {
	case errors.Is(err, outbound.ErrPrivate):
		return nil, errWebhookPrivate.Error()
	case err != nil:
		// The details could tell somebody about the server's own network.
		a.log.Info("webhook not delivered", "webhook", w.ID, "error", withoutURL(err))
		return nil, unreached(err)
	}
	_ = res.Body.Close() // what it says is of no interest
	answer := new(int32(res.StatusCode))
	switch {
	case res.StatusCode >= 200 && res.StatusCode < 300:
		return answer, ""
	case res.StatusCode >= 300 && res.StatusCode < 400:
		return answer, "It sent the message somewhere else, which Hoursettle does not follow. Use the final address."
	}
	return answer, "It answered " + strings.TrimSpace(strconv.Itoa(res.StatusCode)+" "+http.StatusText(res.StatusCode)) + "."
}

// withoutURL drops the address from an error, as it can hold a secret.
func withoutURL(err error) error {
	if u, ok := errors.AsType[*url.Error](err); ok {
		return u.Err
	}
	return err
}

// signWebhook signs a message as the Standard Webhooks specification says.
func signWebhook(secret, id, at, body string) string {
	key, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(secret, "whsec_"))
	h := hmac.New(sha256.New, key)
	h.Write([]byte(id + "." + at + "." + body))
	return "v1," + base64.StdEncoding.EncodeToString(h.Sum(nil))
}
