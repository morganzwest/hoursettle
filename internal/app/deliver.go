package app

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/morganzwest/hoursettle/internal/mailer"
	"github.com/morganzwest/hoursettle/internal/store"
)

const checkEvery = 15 * time.Second

// Run does the work that nobody is waiting for, until ctx ends. It finishes
// the message it is sending first.
func (a *App) Run(ctx context.Context) {
	tick := time.NewTicker(checkEvery)
	defer tick.Stop()
	for {
		if err := a.Work(ctx); err != nil && ctx.Err() == nil {
			a.log.Error("background work failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		case <-a.woken:
		}
	}
}

// wake has Run look for work now. Call it once the work is committed.
func (a *App) wake() {
	select {
	case a.woken <- struct{}{}:
	default: // it is about to look anyway
	}
}

// Work does whatever is waiting to be done.
func (a *App) Work(ctx context.Context) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("panic: %v\n%s", p, debug.Stack())
		}
	}()
	// First, as it is quick and may cancel a reminder.
	return errors.Join(a.checkPayments(ctx), a.sendMail(ctx))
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
		// It may be a backup, whose payments are out of date.
		if err := a.q.CancelEmails(ctx, store.CancelEmailsParams{Kind: new(mailReminder)}); err != nil {
			return err
		}
		return a.q.DelayReminders(ctx, a.tomorrow())
	}
	if err := a.queueReminders(ctx, s); err != nil {
		return err
	}
	for ctx.Err() == nil {
		// Whoever asked for a link while others were being sent is not kept
		// waiting for the rest.
		if err := a.answerAll(ctx); err != nil {
			return err
		}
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
	message, err := l.message(settings, e.Recipient, fmt.Sprintf("%d.%d", e.ID, e.CreatedAt.UnixMicro()))
	if err != nil {
		return err
	}
	// Last, so that as little as possible can change before it goes.
	if fit, err := a.stillFits(ctx, s, e); err != nil {
		return err
	} else if !fit {
		return a.q.FinishEmail(ctx, store.FinishEmailParams{ID: e.ID, Attempts: e.Attempts, Status: "cancelled"})
	}
	if e.Kind == mailReminder && !a.reminderHours() {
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

// stillFits reports whether a message should still go: its link works, or its
// invoice is still owed.
func (a *App) stillFits(ctx context.Context, s store.EmailSetting, e store.Email) (bool, error) {
	if e.LinkHash != nil {
		works, err := a.q.LinkWorks(ctx, store.LinkWorksParams{TokenHash: e.LinkHash, ExpiresAt: a.now()})
		if err != nil || !works {
			return false, err
		}
		return a.leadsSomewhere(ctx, e)
	}
	if e.RequestID != nil {
		return a.requestFits(ctx, e)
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
	arriving, err := a.arriving(ctx, a.q, inv.ID)
	if err != nil || arriving[inv.ID] {
		return false, err
	}
	client, err := a.q.GetClient(ctx, inv.ClientID)
	return s.Reminders && inv.Status == Issued && !inv.RemindersStopped && !client.RemindersPaused, err
}

// leadsSomewhere reports whether whoever gets a link can still use it.
func (a *App) leadsSomewhere(ctx context.Context, e store.Email) (bool, error) {
	switch e.Kind {
	case mailPortalInvite, mailPortalReset:
		c, err := a.q.GetContactByEmail(ctx, e.Recipient)
		if err == nil {
			_, err = a.Contact(ctx, c.ID)
		}
		if errors.Is(err, pgx.ErrNoRows) || isProblem(err) {
			return false, nil // removed, or the portal is off for them
		}
		return err == nil, err
	case mailReset:
		u, err := a.q.GetUserByEmail(ctx, e.Recipient)
		if errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		} else if err != nil {
			return false, err
		}
		signIn, err := a.q.GetAuth(ctx)
		return u.Active && signIn.PasswordOn, err
	}
	return true, nil
}

// answerAll turns requests for links into emails. It needs no mail server, so
// it goes on while there is a problem with it.
func (a *App) answerAll(ctx context.Context) error {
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
		return q.PostponeEmail(ctx, store.PostponeEmailParams{ID: e.ID, Attempts: e.Attempts, NextAt: a.now()})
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
