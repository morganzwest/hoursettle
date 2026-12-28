package app

import (
	"context"
	"crypto/x509"
	"errors"
	"net"
	"net/url"
	"sync"
	"time"
)

// connecting keeps track of the work that is for other services. It is apart
// from sending email, so that neither waits for the other.
type connecting struct {
	tell, keep chan struct{} // to look for webhooks, and at the accounts, now
	busy       sync.WaitGroup

	mu    sync.Mutex
	going map[int64]bool // webhooks that are being told something
	last  map[string]time.Time
}

func newConnecting() *connecting {
	return &connecting{
		tell: make(chan struct{}, 1), keep: make(chan struct{}, 1), going: map[int64]bool{}, last: map[string]time.Time{},
	}
}

// wake has the work looked at now. Call it once a change is committed.
func (c *connecting) wake() {
	wake(c.tell)
	wake(c.keep)
}

// start runs f by itself, unless the last one for the same webhook has not
// finished.
func (c *connecting) start(id int64, f func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.going[id] {
		return
	}
	c.going[id] = true
	c.busy.Go(func() {
		defer func() {
			c.mu.Lock()
			defer c.mu.Unlock()
			delete(c.going, id)
		}()
		f()
	})
}

// time reports whether something was last done long enough ago to do again.
func (c *connecting) time(what string, now time.Time, every time.Duration) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if last, ok := c.last[what]; ok && now.Sub(last) < every && !now.Before(last) {
		return false
	}
	c.last[what] = now
	return true
}

// connect does the work for other services, until ctx ends.
func (a *App) connect(ctx context.Context) {
	if a.connectionsOff {
		if err := a.q.CancelAllWebhookMessages(ctx); err != nil && ctx.Err() == nil {
			a.log.Error("webhooks could not be cancelled", "error", err)
		}
		return
	}
	var work sync.WaitGroup
	work.Go(func() { a.repeat(ctx, a.connecting.tell, a.tell) })
	work.Go(func() { a.repeat(ctx, a.connecting.keep, a.keepBooks) })
	work.Wait()
	a.connecting.busy.Wait()
}

// connectOnce does what is waiting to be done with other services, once.
func (a *App) connectOnce(ctx context.Context) error {
	if a.connectionsOff {
		return a.q.CancelAllWebhookMessages(ctx)
	}
	err := errors.Join(safely(ctx, a.tell), safely(ctx, a.keepBooks))
	a.connecting.busy.Wait()
	return err
}

// unreached says why an address could not be reached, in general terms.
func unreached(err error) string {
	var dns *net.DNSError
	var unknown x509.UnknownAuthorityError
	var host x509.HostnameError
	var bad x509.CertificateInvalidError
	var u *url.Error
	switch {
	case errors.As(err, &dns):
		return "There is no server with that name."
	case errors.As(err, &unknown), errors.As(err, &host), errors.As(err, &bad):
		return "Its certificate is not valid."
	case errors.As(err, &u) && u.Timeout():
		return "It did not answer within 10 seconds."
	}
	return "It could not be reached."
}
