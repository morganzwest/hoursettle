package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/rand/v2"
	"runtime/debug"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/morganzwest/hoursettle/internal/mailer"
	"github.com/morganzwest/hoursettle/internal/store"
)

const (
	checkEvery    = 15 * time.Second
	answersWithin = 10 * time.Second // for a link, at most
)

// Run does the work that nobody is waiting for, until ctx ends. It finishes
// the message it is sending first.
func (a *App) Run(ctx context.Context) {
	var work sync.WaitGroup
	work.Go(func() { a.repeat(ctx, a.woken, a.sendMail) })
	// By itself, so that a slow mail server does not hold it up: only so many
	// requests are kept.
	work.Go(func() { a.repeat(ctx, a.asked, a.answerAll) })
	work.Go(func() { a.repeat(ctx, nil, a.checkAlerts) })
	work.Go(func() { a.repeat(ctx, a.paying, a.checkPayments) })
	work.Go(func() { a.connect(ctx) })
	work.Wait()
}

// repeat does some work every so often, and whenever it is woken.
func (a *App) repeat(ctx context.Context, woken <-chan struct{}, work func(context.Context) error) {
	tick := time.NewTicker(checkEvery)
	defer tick.Stop()
	for {
		if err := safely(ctx, work); err != nil && ctx.Err() == nil {
			a.log.Error("background work failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-woken:
		}
	}
}

func safely(ctx context.Context, work func(context.Context) error) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panic: %v\n%s", p, debug.Stack())
		}
	}()
	return work(ctx)
}

// wake has Run look for work now. Call it once the work is committed.
func (a *App) wake() { wake(a.woken) }

func wake(woken chan<- struct{}) {
	select {
	case woken <- struct{}{}:
	default: // it is about to look anyway
	}
}

// Work does whatever is waiting to be done, once.
func (a *App) Work(ctx context.Context) error {
	return errors.Join(a.checkPayments(ctx), a.answerAll(ctx), a.checkAlerts(ctx), a.sendMail(ctx), a.connectOnce(ctx))
}

func (a *App) sendMail(ctx context.Context) error {
	now := a.now()
	if err := a.q.ExpireEmails(ctx, store.ExpireEmailsParams{Before: now.Add(-mailWaits), Now: now}); err != nil {
		return err
	}
	if err := a.q.DeleteOldEmails(ctx, now.Add(-mailKept)); err != nil {
		return err
	}
	if err := a.q.DeleteOldContactResets(ctx, now); err != nil {
		return err
	}
	s, on, err := a.mailSettings(ctx, a.q)
	if err != nil {
		return err
	}
	if !on {
		return a.hold(ctx, s)
	}
	if s.Held {
		if err := a.catchUp(ctx); err != nil { // hours used meanwhile are left out too
			return err
		}
		if err := a.q.ReleaseEmail(ctx, a.tomorrow()); err != nil {
			return err
		}
		s.RemindersFrom = a.tomorrow()
		if err := a.q.HoldNudges(ctx, *a.tomorrow()); err != nil {
			return err
		}
	}
	if err := a.queueReminders(ctx, s); err != nil {
		return err
	}
	if err := a.queueNudges(ctx); err != nil {
		return err
	}
	for ctx.Err() == nil {
		// Read each time, in case it was changed or turned off meanwhile.
		s, on, err := a.mailSettings(ctx, a.q)
		if err != nil || !on || s.RetryAt != nil && a.now().Before(*s.RetryAt) {
			return err
		}
		e, err := a.q.ClaimEmail(ctx, store.ClaimEmailParams{Now: a.now(), Until: a.now().Add(2 * sendingTakes)})
		if errors.Is(err, pgx.ErrNoRows) {
			return a.checkAgain(ctx, s)
		} else if err != nil {
			return err
		}
		// A message that has started going out is finished, even if the server
		// is told to stop. Otherwise it could go out again later.
		one, cancel := context.WithTimeout(context.WithoutCancel(ctx), sendingTakes)
		err = a.deliver(one, s, e)
		cancel()
		if err != nil {
			return fmt.Errorf("email %d: %w", e.ID, err)
		}
	}
	return nil
}

// hold drops what is waiting if the server was started without email. It may
// be a restored backup, in which case all of it may have gone already, and
// clients that seem to be late may have paid.
func (a *App) hold(ctx context.Context, s store.EmailSetting) error {
	if !s.Enabled {
		return nil
	}
	if n, err := a.q.HoldEmail(ctx); err != nil || n > 0 {
		a.log.Warn("email is turned on, but nothing is sent", "reason", a.canSend(), "error", err)
	}
	return a.q.StopEmails(ctx, "Email was off on the server.")
}

// checkAgain finds out whether a mail server that had a problem works now, when
// there is nothing waiting that would show it.
func (a *App) checkAgain(ctx context.Context, s store.EmailSetting) error {
	if s.Problem == "" {
		return nil
	}
	settings := toEmailSettings(s)
	password, _, err := a.mailPassword(settings, s)
	if err == nil {
		err = mailFault(mailer.Check(ctx, a.mailServer(settings, password)))
	}
	if ctx.Err() != nil || err != nil && !isProblem(err) {
		return err
	}
	if err == nil {
		return setProblem(ctx, a.q, s, "", nil)
	}
	return setProblem(ctx, a.q, s, err.Error(), new(a.now().Add(15*time.Minute)))
}

// setProblem notes what is wrong with the mail server that s describes, or
// that nothing is.
func setProblem(ctx context.Context, q *store.Queries, s store.EmailSetting, problem string, retry *time.Time) error {
	return q.SetEmailProblem(ctx, store.SetEmailProblemParams{
		Problem: problem, RetryAt: retry, Host: s.Host, Port: s.Port, Security: s.Security, Username: s.Username, Password: s.Password,
	})
}

// deliver sends one message, or decides that it should not go. An error means
// that it was not even tried, and that it will be again in a few minutes.
func (a *App) deliver(ctx context.Context, s store.EmailSetting, e store.Email) error {
	settings := toEmailSettings(s)
	password, _, err := a.mailPassword(settings, s)
	if isProblem(err) {
		return a.holdEverything(ctx, s, e, err.Error())
	} else if err != nil {
		return err
	}
	l, err := a.compose(ctx, e, settings)
	if isProblem(err) {
		return a.q.FinishEmail(ctx, store.FinishEmailParams{ID: e.ID, Attempts: e.Attempts, Status: "failed", Problem: err.Error()})
	} else if err != nil {
		return err
	}
	// The same each time it is tried. A hash, as the time would give away how
	// long a request for a link took to answer.
	id := sha256.Sum256(fmt.Appendf(nil, "%d %d %x", e.ID, e.CreatedAt.UnixMicro(), e.LinkHash))
	message, err := l.message(settings, e.Recipient, hex.EncodeToString(id[:12]))
	if err != nil {
		return err
	}
	// Last, so that as little as possible can change before it goes.
	stands, err := a.q.EmailStands(ctx, store.EmailStandsParams{ID: e.ID, Attempts: e.Attempts})
	if err != nil || !stands {
		return err
	}
	if fit, err := a.stillFits(ctx, s, e); isProblem(err) {
		return a.q.FinishEmail(ctx, store.FinishEmailParams{ID: e.ID, Attempts: e.Attempts, Status: "failed", Problem: err.Error()})
	} else if err != nil {
		return err
	} else if !fit {
		return a.q.FinishEmail(ctx, store.FinishEmailParams{ID: e.ID, Attempts: e.Attempts, Status: "cancelled"})
	}
	if e.Kind == mailReminder {
		// It may have been paid in the accounts.
		if wait, err := a.reminderWaits(ctx, a.q, *e.InvoiceID); err != nil {
			return err
		} else if wait {
			return a.q.PostponeEmail(ctx, store.PostponeEmailParams{
				ID: e.ID, Attempts: e.Attempts, NextAt: a.now().Add(15 * time.Minute), Problem: "It waits until the accounts have been checked for payments.",
			})
		}
	}
	if (e.Kind == mailReminder || e.Kind == mailHoursClient) && !a.reminderHours() {
		open := a.nextReminderDay().Time()
		at := time.Date(open.Year(), open.Month(), open.Day(), remindersOpen, 0, 0, 0, a.now().Location())
		if at.Sub(e.CreatedAt) > mailWaits {
			return a.q.FinishEmail(ctx, store.FinishEmailParams{
				ID: e.ID, Attempts: e.Attempts, Status: "failed", Problem: "It could not be sent in office hours.",
			})
		}
		return a.q.PostponeEmail(ctx, store.PostponeEmailParams{ID: e.ID, Attempts: e.Attempts, NextAt: at, Problem: e.Problem})
	}

	err = mailer.Send(ctx, a.mailServer(settings, password), message)
	// However long that took, there is time to note what came of it.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err == nil {
		return a.delivered(ctx, s, e)
	}
	p, ok := errors.AsType[*mailer.Problem](err)
	if !ok {
		return err
	}
	a.log.Warn("email not sent", "id", e.ID, "kind", e.Kind, "problem", p.Message, "error", p.Cause)
	if p.Reason == mailer.Unavailable {
		return a.holdEverything(ctx, s, e, p.Message)
	}
	// The server works, whatever it thought of this message.
	if s.Problem != "" {
		if err := setProblem(ctx, a.q, s, "", nil); err != nil {
			return err
		}
	}
	if p.Reason == mailer.Refused {
		return a.q.FinishEmail(ctx, store.FinishEmailParams{ID: e.ID, Attempts: e.Attempts, Status: "failed", Problem: p.Message})
	}
	wait := time.Minute << min(e.Attempts, 6)
	return a.q.PostponeEmail(ctx, store.PostponeEmailParams{ID: e.ID, Attempts: e.Attempts, NextAt: a.now().Add(min(wait, time.Hour)), Problem: p.Message})
}

// holdEverything has all mail wait, as the rest would not get through either.
func (a *App) holdEverything(ctx context.Context, s store.EmailSetting, e store.Email, problem string) error {
	wait := time.Minute
	if s.Problem != "" {
		wait = 5 * time.Minute
	}
	if err := setProblem(ctx, a.q, s, problem, new(a.now().Add(wait))); err != nil {
		return err
	}
	return a.q.PostponeEmail(ctx, store.PostponeEmailParams{ID: e.ID, Attempts: e.Attempts, NextAt: a.now(), Problem: problem})
}

func (a *App) delivered(ctx context.Context, s store.EmailSetting, e store.Email) error {
	return a.tx(ctx, func(q *store.Queries) error {
		// The settings first, as UpdateEmail does, or the two could each wait
		// for the other.
		if s.Problem != "" {
			if err := setProblem(ctx, q, s, "", nil); err != nil {
				return err
			}
		}
		now := a.now()
		if err := q.FinishEmail(ctx, store.FinishEmailParams{ID: e.ID, Attempts: e.Attempts, Status: "sent", SentAt: &now}); err != nil {
			return err
		}
		if e.AlertID != nil {
			if err := q.AlertWent(ctx, *e.AlertID); err != nil {
				return err
			}
		}
		if e.Kind == mailHoursClient {
			alert, err := q.GetAlert(ctx, *e.AlertID)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil // its agreement was deleted meanwhile
			} else if err != nil {
				return err
			}
			row, err := q.GetAgreement(ctx, alert.AgreementID)
			if err != nil {
				return err
			}
			return a.record(ctx, q, AreaClients, "Told %s about the hours used of %s, at %s", row.ClientName, row.Agreement.Name, e.Recipient)
		}
		if e.Kind != mailReminder || e.IsCopy {
			return nil
		}
		inv, err := q.GetInvoice(ctx, *e.InvoiceID)
		if err != nil {
			return err
		}
		return a.record(ctx, q, AreaBilling, "Reminded %s about invoice %04d, at %s", inv.BuyerName, *inv.Number, e.Recipient)
	})
}

// stillFits reports whether a message should still go: its link works, its
// invoice is still owed, or its alert is still true. A problem means that it
// should have, but cannot.
func (a *App) stillFits(ctx context.Context, s store.EmailSetting, e store.Email) (bool, error) {
	if e.LinkHash != nil {
		works, err := a.q.LinkWorks(ctx, store.LinkWorksParams{TokenHash: e.LinkHash, ExpiresAt: a.now()})
		if err != nil || !works {
			return false, err
		}
		err = a.leadsSomewhere(ctx, e)
		return err == nil, err
	}
	if e.Kind == mailHours || e.Kind == mailHoursClient {
		return a.alertFits(ctx, s, e)
	}
	if e.RequestID != nil {
		return a.requestFits(ctx, e)
	}
	if e.Week != nil {
		return a.weekEmailFits(ctx, e)
	}
	if e.InvoiceID == nil {
		return true, nil
	}
	inv, err := a.q.GetInvoice(ctx, *e.InvoiceID)
	if err != nil {
		return false, err
	}
	if e.Kind != mailReminder {
		return inv.Status == Issued || inv.Status == Paid, nil
	}
	attempts, err := a.attempts(ctx, a.q, inv.ID)
	if err != nil || attempts[inv.ID] == payProcessing {
		return false, err
	}
	client, err := a.q.GetClient(ctx, inv.ClientID)
	return s.Reminders && inv.Status == Issued && !inv.RemindersStopped && !client.RemindersPaused, err
}

// leadsSomewhere checks that whoever gets a link can still use it.
func (a *App) leadsSomewhere(ctx context.Context, e store.Email) error {
	switch e.Kind {
	case mailPortalInvite, mailPortalReset:
		c, err := a.q.GetContactByEmail(ctx, e.Recipient)
		if err != nil {
			return missing(err, "contact")
		}
		if _, err = a.Contact(ctx, c.ID); isProblem(err) {
			return conflict("The portal was off when it was due to go.")
		}
		return err
	case mailReset:
		u, err := a.q.GetUserByEmail(ctx, e.Recipient)
		if err != nil {
			return missing(err, "person")
		}
		if !u.Active {
			return conflict("The account was off when it was due to go.")
		}
		signIn, err := a.q.GetAuth(ctx)
		if err == nil && !signIn.PasswordOn {
			err = conflict("Passwords were off when it was due to go.")
		}
		return err
	}
	return nil
}

// answerAll turns requests for links into emails. It needs no mail server, so
// it goes on while there is a problem with it.
func (a *App) answerAll(ctx context.Context) error {
	if _, on, err := a.mailSettings(ctx, a.q); err != nil || !on {
		return err
	}
	for ctx.Err() == nil {
		e, err := a.q.ClaimAsking(ctx, store.ClaimAskingParams{Now: a.now(), Until: a.now().Add(time.Minute)})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		} else if err != nil {
			return err
		}
		if err := a.answer(ctx, e); err != nil {
			return fmt.Errorf("email %d: %w", e.ID, err)
		}
	}
	return nil
}

// answer looks for whoever asked for a link. If there is somebody, the request
// becomes an email to the address stored for them, never the one typed. If
// not, or they have had several, it goes no further.
func (a *App) answer(ctx context.Context, e store.Email) error {
	return a.tx(ctx, func(q *store.Queries) error {
		p, err := a.linkFor(ctx, q, e)
		if err != nil {
			return err
		}
		if p == nil {
			return q.DeleteEmail(ctx, e.ID)
		}
		if err := q.AnswerAsking(ctx, *p); err != nil {
			return err
		}
		// Messages go one after another. If this one went at once, somebody who
		// asked for a link of their own right after it could tell that it did.
		wait := time.Second + rand.N(answersWithin-time.Second)
		time.AfterFunc(wait, a.wake)
		return q.PostponeEmail(ctx, store.PostponeEmailParams{ID: e.ID, Attempts: e.Attempts, NextAt: a.now().Add(wait)})
	})
}

func (a *App) linkFor(ctx context.Context, q *store.Queries, e store.Email) (*store.AnswerAskingParams, error) {
	p := &store.AnswerAskingParams{ID: e.ID, Kind: mailReset}
	link := newLink()
	expires := a.now().Add(resetLasts)
	tooMany := func() (bool, error) {
		n, err := q.LinksAskedFor(ctx, store.LinksAskedForParams{
			Kind: p.Kind, Recipient: p.Recipient, Recent: a.now().Add(-5 * time.Minute), Since: a.now().Add(-24 * time.Hour),
		})
		return n.Recent > 0 || n.Today >= 5, err
	}
	if e.Kind == askedByContact {
		row, err := q.GetContactByEmail(ctx, e.Recipient)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		} else if err != nil {
			return nil, err
		}
		if _, err := a.Contact(ctx, row.ID); isProblem(err) {
			return nil, nil // the portal is off for them
		} else if err != nil {
			return nil, err
		}
		p.Kind, p.Recipient = mailPortalReset, row.Email
		if stop, err := tooMany(); err != nil || stop {
			return nil, err
		}
		if err := q.AddContactReset(ctx, store.AddContactResetParams{LinkHash: link.hash, ContactID: row.ID, ExpiresAt: expires}); err != nil {
			return nil, err
		}
	} else {
		// So that the account cannot be turned off before its link is there to
		// be deleted.
		if err := q.LockUsers(ctx); err != nil {
			return nil, err
		}
		row, err := q.GetUserByEmail(ctx, e.Recipient)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && !row.Active {
			return nil, nil
		} else if err != nil {
			return nil, err
		}
		p.Recipient = row.Email
		signIn, err := q.GetAuth(ctx)
		if err != nil {
			return nil, err
		}
		password := row.PasswordHash != nil && signIn.PasswordOn
		if !password {
			p.Kind = mailSSO
		}
		if stop, err := tooMany(); err != nil || stop {
			return nil, err
		}
		if !password {
			return p, nil
		}
		// Beside any other link, so that asking never cancels one.
		err = q.CreateLink(ctx, store.CreateLinkParams{TokenHash: link.hash, Email: row.Email, Role: row.Role, UserID: &row.ID, ExpiresAt: expires})
		if err != nil {
			return nil, err
		}
	}
	p.Secret, p.LinkHash = a.vault.seal(link.secret, linkPurpose), link.hash
	return p, nil
}
