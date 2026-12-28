package app

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/morganzwest/hoursettle/internal/billing"
	"github.com/morganzwest/hoursettle/internal/mailer"
	"github.com/morganzwest/hoursettle/internal/store"
)

// Kinds of email. The last two are requests for a link, which become one of
// the others once somebody with that address is found.
const (
	mailInvite       = "invite"
	mailReset        = "reset"
	mailSSO          = "sso" // instead of a reset, for someone without a password
	mailPortalInvite = "portal-invite"
	mailPortalReset  = "portal-reset"
	mailInvoice      = "invoice"
	mailReminder     = "reminder"
	mailHours        = "hours" // an alert to staff
	mailHoursClient  = "hours-client"
	mailNudge        = "nudge" // about missing time
	mailReturned     = "week-returned"
	askedByStaff     = "forgot"
	askedByContact   = "portal-forgot"
)

const (
	mailWaits    = 24 * time.Hour                // before it is given up on
	mailKept     = 90 * 24 * time.Hour           // in the list of what was sent
	sendingTakes = mailer.Patience + time.Minute // at most, for one message
	mostTo       = 5                             // addresses for one invoice
	mostAsking   = 200                           // requests for links waiting at once
)

// EmailSettings are the company's mail server, and when it sends reminders.
type EmailSettings struct {
	Enabled  bool   `json:"enabled"`
	Host     string `json:"host"`
	Port     int32  `json:"port"`
	Security string `json:"security"`
	Username string `json:"username"`
	// Password is only ever sent in. Empty keeps the one stored.
	Password    string  `json:"password,omitempty"`
	FromName    string  `json:"fromName"`
	FromAddress string  `json:"fromAddress"`
	ReplyTo     string  `json:"replyTo"`
	CopyTo      string  `json:"copyTo"`
	Reminders   bool    `json:"reminders"`
	Days        []int32 `json:"reminderDays"`
	Note        string  `json:"reminderNote"`
	// Alerts about hours, and what to add to those for clients.
	StaffAlerts  bool   `json:"staffAlerts"`
	ClientAlerts bool   `json:"clientAlerts"`
	AlertNote    string `json:"alertNote"`
}

func toEmailSettings(s store.EmailSetting) EmailSettings {
	return EmailSettings{
		Enabled: s.Enabled, Host: s.Host, Port: s.Port, Security: s.Security, Username: s.Username, FromName: s.FromName,
		FromAddress: s.FromAddress, ReplyTo: s.ReplyTo, CopyTo: s.CopyTo, Reminders: s.Reminders, Days: s.ReminderDays, Note: s.ReminderNote,
		StaffAlerts: s.StaffAlerts, ClientAlerts: s.ClientAlerts, AlertNote: s.AlertNote,
	}
}

func (s *EmailSettings) check() error {
	for _, err := range []error{
		optional(&s.Host, "the server", 253), optional(&s.Username, "the username", 254), optional(&s.FromName, "the from name", 100),
		optional(&s.FromAddress, "the from address", 254), optional(&s.ReplyTo, "the reply address", 254), optional(&s.CopyTo, "the copy address", 254),
		optional(&s.Note, "what to add to reminders", 1000), optional(&s.AlertNote, "what to add to alerts", 1000),
	} {
		if err != nil {
			return err
		}
	}
	if !slices.Contains([]string{mailer.STARTTLS, mailer.TLS, mailer.None}, s.Security) {
		return invalid("Choose how the connection is encrypted.")
	}
	if s.Port < 1 || s.Port > 65535 {
		return invalid("The port must be from 1 to 65535.")
	}
	if strings.ContainsFunc(s.Host+s.FromName, unicode.IsControl) || strings.ContainsAny(s.Host, " /@") {
		return invalid("Enter the server's name, such as smtp.example.com.")
	}
	for _, address := range []*string{&s.FromAddress, &s.ReplyTo, &s.CopyTo} {
		if *address == "" {
			continue
		}
		var err error
		if *address, err = checkEmail(*address); err != nil {
			return err
		}
	}
	if !printable(s.Note) || !printable(s.AlertNote) {
		return errUnprintable
	}
	if s.Days == nil {
		s.Days = []int32{}
	}
	slices.Sort(s.Days)
	s.Days = slices.Compact(s.Days)
	if len(s.Days) > 3 {
		return invalid("Choose up to three reminders.")
	}
	for _, d := range s.Days {
		if d < 1 || d > 180 {
			return invalid("Reminders go from 1 to 180 days after the due date.")
		}
	}
	if s.Reminders && len(s.Days) == 0 {
		return invalid("Choose at least one day for reminders.")
	}
	return nil
}

var errUnprintable = invalid("The message has characters in it that cannot be sent.")

// complete checks what sending needs, beyond being well formed.
func (s *EmailSettings) complete() error {
	switch {
	case s.Host == "":
		return invalid("Enter the mail server.")
	case s.FromAddress == "":
		return invalid("Enter the address mail comes from.")
	case s.FromName == "":
		return invalid("Enter the name mail comes from.")
	}
	return nil
}

// mailPassword returns the password to use with a server, and how to store
// it. The stored one is only for the server it was entered for: otherwise
// anyone who can change the settings could have it sent to a server of theirs.
func (a *App) mailPassword(s EmailSettings, old store.EmailSetting) (string, []byte, error) {
	if s.Username == "" {
		return "", nil, nil
	}
	if a.vault == nil {
		return "", nil, errNoKey
	}
	purpose := fmt.Sprintf("email password for %q at %s:%d with %s", s.Username, s.Host, s.Port, s.Security)
	if s.Password != "" {
		if err := optional(new(s.Password), "the password", 500); err != nil {
			return "", nil, err
		}
		return s.Password, a.vault.seal(s.Password, purpose), nil
	}
	if old.Password == nil {
		return "", nil, invalid("Enter the password for the mail server.")
	}
	if !sameServer(s, old) {
		return "", nil, invalid("Enter the password again. The saved one is only for the server and username it was entered for.")
	}
	plain, err := a.vault.open(old.Password, purpose)
	if err != nil {
		return "", nil, conflict("The saved password cannot be read, because HOURSETTLE_SECRET_KEY has changed. Enter it again.")
	}
	return plain, old.Password, nil
}

// canSend says why email cannot be used at all, if it cannot.
func (a *App) canSend() error {
	switch {
	case a.emailOff:
		return conflict("HOURSETTLE_EMAIL is off on the server, so nothing is sent.")
	case a.vault == nil:
		return errNoKey
	}
	return nil
}

// reachable refuses to put links in email that only work on this machine. A
// mail server that is close by is somebody trying it out.
func (a *App) reachable(ctx context.Context, s EmailSettings) error {
	u, err := url.Parse(a.url)
	if err != nil {
		return err
	}
	ip := net.ParseIP(u.Hostname())
	if u.Hostname() != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return nil
	}
	if mailer.Nearby(ctx, s.Host) != nil {
		return conflict("Set HOURSETTLE_URL to the address people use first. Links in email would lead to %s, which only works on the server itself.", a.url)
	}
	return nil
}

func (a *App) mailServer(s EmailSettings, password string) mailer.Server {
	return mailer.Server{Host: s.Host, Port: int(s.Port), Security: s.Security, Username: s.Username, Password: password}
}

// mailFault turns a problem with the mail server into one to show.
func mailFault(err error) error {
	if p, ok := errors.AsType[*mailer.Problem](err); ok {
		return &Error{Conflict, p.Message}
	}
	return err
}

// EmailPanel is the email page.
type EmailPanel struct {
	EmailSettings
	HasPassword bool   `json:"hasPassword"`
	Blocked     string `json:"blocked,omitempty"` // why it cannot be turned on
	Problem     string `json:"problem,omitempty"` // with the server, now
	// Late counts invoices past their due date, and Next is when the next
	// reminder goes.
	Late int           `json:"late"`
	Next *billing.Date `json:"next"`
	// Hidden counts clients who are not sent alerts because their portal
	// keeps these hours from them.
	Hidden int `json:"hidden"`
}

// EmailPanel returns everything on the email page except what was sent.
func (a *App) EmailPanel(ctx context.Context) (EmailPanel, error) {
	row, err := a.q.GetEmailSettings(ctx)
	if err != nil {
		return EmailPanel{}, err
	}
	out := EmailPanel{EmailSettings: toEmailSettings(row), HasPassword: row.Password != nil, Problem: row.Problem}
	if err := a.canSend(); err != nil {
		out.Blocked = err.Error()
	}
	if out.FromName == "" && !out.Enabled {
		s, err := a.q.GetSettings(ctx)
		if err != nil {
			return out, err
		}
		out.FromName = s.CompanyName
	}
	plans, err := a.reminders(ctx, row, nil)
	for _, p := range plans {
		if p.due.Before(a.today()) {
			out.Late++
		}
		if p.State == reminderNext && (out.Next == nil || p.On.Before(*out.Next)) {
			out.Next = p.On
		}
	}
	if err != nil {
		return out, err
	}
	out.Hidden, err = a.hiddenHours(ctx)
	return out, err
}

// UpdateEmail changes the mail server and reminders. Turning email on, or
// changing the server while it is on, connects to the server first.
func (a *App) UpdateEmail(ctx context.Context, s EmailSettings) error {
	if err := s.check(); err != nil {
		return err
	}
	old, err := a.q.GetEmailSettings(ctx)
	if err != nil {
		return err
	}
	if !s.Enabled && s.Password == "" && old.Password != nil && s.Username != "" {
		// Off, and with a server that the saved password is not for. Forget it.
		if !sameServer(s, old) {
			old.Password = nil
		}
	}
	var sealed []byte
	if s.Enabled {
		if err := a.canSend(); err != nil {
			return err
		}
		if err := s.complete(); err != nil {
			return err
		}
		if err := a.reachable(ctx, s); err != nil {
			return err
		}
		password, stored, err := a.mailPassword(s, old)
		if err != nil {
			return err
		}
		check, cancel := context.WithTimeout(ctx, 25*time.Second) // before the browser gives up
		defer cancel()
		if err := mailer.Check(check, a.mailServer(s, password)); err != nil {
			return mailFault(err)
		}
		sealed = stored
	} else if s.Username != "" {
		if sealed = old.Password; s.Password != "" {
			if _, sealed, err = a.mailPassword(s, old); err != nil {
				return err
			}
		}
	}

	if err := a.catchUp(ctx); err != nil {
		return err
	}
	return a.tx(ctx, func(q *store.Queries) error {
		old, err := q.LockEmailSettings(ctx)
		if err != nil {
			return err
		}
		from := old.RemindersFrom
		later := s.Reminders && (!old.Reminders || !slices.Equal(s.Days, old.ReminderDays) || s.Enabled && !old.Enabled)
		if later {
			from = a.tomorrow() // so that there is time to check who is about to get one
		}
		if err := q.UpdateEmailSettings(ctx, store.UpdateEmailSettingsParams{
			Enabled: s.Enabled, Host: s.Host, Port: s.Port, Security: s.Security, Username: s.Username, Password: sealed,
			FromName: s.FromName, FromAddress: s.FromAddress, ReplyTo: s.ReplyTo, CopyTo: s.CopyTo,
			Reminders: s.Reminders, ReminderDays: s.Days, ReminderNote: s.Note, RemindersFrom: from,
			StaffAlerts: s.StaffAlerts, ClientAlerts: s.ClientAlerts, AlertNote: s.AlertNote,
		}); err != nil {
			return err
		}
		if s.Enabled && !old.Enabled {
			if err := q.HoldNudges(ctx, *a.tomorrow()); err != nil {
				return err
			}
		}
		if old.Enabled && !s.Enabled {
			if err := q.StopEmails(ctx, "Email was turned off before it went."); err != nil {
				return err
			}
		}
		if later || old.Reminders && !s.Reminders {
			if err := q.CancelEmails(ctx, store.CancelEmailsParams{Kind: new(mailReminder)}); err != nil {
				return err
			}
		}
		for _, alerts := range []struct {
			kind, who string
			was, is   bool
		}{{mailHours, "the team", old.StaffAlerts, s.StaffAlerts}, {mailHoursClient, "clients", old.ClientAlerts, s.ClientAlerts}} {
			if alerts.was == alerts.is {
				continue
			}
			if !alerts.is {
				if err := q.CancelEmails(ctx, store.CancelEmailsParams{Kind: &alerts.kind}); err != nil {
					return err
				}
			}
			if err := a.record(ctx, q, AreaCompany, "Turned alerts about hours to %s %s", alerts.who, onOff(alerts.is)); err != nil {
				return err
			}
		}
		if old.Enabled != s.Enabled {
			if err := a.record(ctx, q, AreaCompany, "Turned email %s", onOff(s.Enabled)); err != nil {
				return err
			}
		}
		if old.Reminders != s.Reminders {
			if err := a.record(ctx, q, AreaCompany, "Turned late payment reminders %s", onOff(s.Reminders)); err != nil {
				return err
			}
		}
		var what changes
		what.add(old.Host != s.Host || old.Port != s.Port || old.Security != s.Security, "mail server")
		what.add(old.Username != s.Username || s.Password != "", "sign-in")
		what.add(old.FromName != s.FromName || old.FromAddress != s.FromAddress, "from address")
		what.add(old.ReplyTo != s.ReplyTo, "reply address")
		what.add(old.CopyTo != s.CopyTo, "copy address")
		what.add(!slices.Equal(old.ReminderDays, s.Days) || old.ReminderNote != s.Note, "reminders")
		what.add(old.AlertNote != s.AlertNote, "what alerts to clients add")
		if len(what) == 0 {
			return nil
		}
		return a.record(ctx, q, AreaCompany, "Changed the email settings: %s", what)
	})
}

// TestEmail sends one to the person asking, with settings not yet saved.
func (a *App) TestEmail(ctx context.Context, u User, s EmailSettings) error {
	if err := s.check(); err != nil {
		return err
	}
	if err := a.canSend(); err != nil {
		return err
	}
	if err := s.complete(); err != nil {
		return err
	}
	old, err := a.q.GetEmailSettings(ctx)
	if err != nil {
		return err
	}
	password, _, err := a.mailPassword(s, old)
	if err != nil {
		return err
	}
	l := letter{
		Subject: "A test from Hoursettle", Heading: "Email works",
		Paragraphs: []string{"Hoursettle can send email through " + s.Host + ". If you have not yet, turn on Send email and save the settings."},
	}
	message, err := l.message(s, u.Email, fmt.Sprintf("test.%d", a.now().UnixNano()))
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second) // before the browser gives up
	defer cancel()
	if err := mailer.Send(ctx, a.mailServer(s, password), message); err != nil {
		return mailFault(err)
	}
	if old.Problem == "" || !sameServer(s, old) || s.Password != "" {
		return nil
	}
	if err := setProblem(ctx, a.q, old, "", nil); err != nil {
		return err
	}
	a.wake() // for whatever was waiting
	return nil
}

func sameServer(s EmailSettings, old store.EmailSetting) bool {
	return s.Host == old.Host && s.Port == old.Port && s.Security == old.Security && s.Username == old.Username
}

// EmailOn reports whether email can be sent now, and whether late clients are
// sent reminders.
func (a *App) EmailOn(ctx context.Context) (on, reminders bool, err error) {
	s, on, err := a.mailSettings(ctx, a.q)
	return on, on && s.Reminders, err
}

func (a *App) mailSettings(ctx context.Context, q *store.Queries) (store.EmailSetting, bool, error) {
	s, err := q.GetEmailSettings(ctx)
	return s, err == nil && s.Enabled && a.canSend() == nil, err
}

var errEmailOff = conflict("Email is not set up. An admin can do that on the Email page.")

const linkPurpose = "secret link in an email"

// mustSend returns the settings to queue an email with. Email stays on until
// the transaction ends.
func (a *App) mustSend(ctx context.Context, q *store.Queries) (store.EmailSetting, error) {
	s, err := q.ShareEmailSettings(ctx)
	if err == nil && (!s.Enabled || a.canSend() != nil) {
		err = errEmailOff
	}
	return s, err
}

// mailLink queues an email with a one-time link in it.
func (a *App) mailLink(ctx context.Context, q *store.Queries, kind, to, secret string) error {
	if _, err := a.mustSend(ctx, q); err != nil {
		return err
	}
	return q.AddEmail(ctx, store.AddEmailParams{
		Kind: kind, Recipient: to, Secret: a.vault.seal(secret, linkPurpose), LinkHash: hashSecret(secret), NextAt: a.now(),
	})
}

// AskForLink sends a link for choosing a password to whoever has this address,
// as a user or as a client's contact. It says the same, and takes as long,
// whether or not anyone does: finding out is left to deliver.
func (a *App) AskForLink(ctx context.Context, email string, contact bool) error {
	email, err := checkEmail(email)
	if err != nil {
		return err
	}
	_, on, err := a.mailSettings(ctx, a.q)
	if err != nil {
		return err
	}
	if !on {
		return conflict("Email is not set up here. Ask whoever invited you for a new link.")
	}
	kind := askedByStaff
	if contact {
		kind = askedByContact
	}
	n, err := a.q.CountAsking(ctx)
	if err != nil {
		return err
	}
	if n >= mostAsking {
		a.log.Warn("too many requests for links at once, so one was dropped")
		return nil
	}
	if err := a.q.AddEmail(ctx, store.AddEmailParams{Kind: kind, Recipient: email, NextAt: a.now()}); err != nil {
		return err
	}
	wake(a.asked)
	return nil
}

// SentEmail is a line in the list of what was sent.
type SentEmail struct {
	ID        int64      `json:"id"`
	Kind      string     `json:"kind"`
	To        string     `json:"to"`
	Copy      bool       `json:"copy,omitempty"`
	InvoiceID *int64     `json:"invoiceId,omitempty"`
	Number    *int32     `json:"number,omitempty"`
	Client    string     `json:"clientName,omitempty"`
	Agreement string     `json:"agreementName,omitempty"` // that an alert is about
	Status    string     `json:"status"`
	Problem   string     `json:"problem,omitempty"`
	At        time.Time  `json:"at"`
	SentAt    *time.Time `json:"sentAt"`
	NextAt    *time.Time `json:"nextAt,omitempty"` // when it is tried again
}

// SentPage is some of what was sent, newest first.
type SentPage struct {
	Emails  []SentEmail `json:"emails"`
	More    bool        `json:"more"`
	All     int64       `json:"all"`
	Waiting int64       `json:"waiting"`
	Failed  int64       `json:"failed"`
}

const sentPage = 50

// SentEmails lists email from the last 90 days. A nil status means any.
func (a *App) SentEmails(ctx context.Context, status *string, before *int64) (SentPage, error) {
	out := SentPage{Emails: []SentEmail{}}
	since := a.now().Add(-mailKept)
	n, err := a.q.CountEmails(ctx, since)
	if err != nil {
		return out, err
	}
	out.All, out.Waiting, out.Failed = n.Everything, n.Waiting, n.Failed
	rows, err := a.q.ListEmails(ctx, store.ListEmailsParams{Since: since, Status: status, Before: before, Most: sentPage + 1})
	out.More = len(rows) > sentPage
	for _, r := range rows[:min(len(rows), sentPage)] {
		e := SentEmail{
			ID: r.ID, Kind: r.Kind, To: r.Recipient, Copy: r.IsCopy, InvoiceID: r.InvoiceID, Number: r.Number,
			Status: r.Status, Problem: r.Problem, At: r.CreatedAt, SentAt: r.SentAt,
		}
		if r.BuyerName != nil {
			e.Client = *r.BuyerName
		}
		if r.AgreementName != nil {
			e.Client, e.Agreement = *r.ClientName, *r.AgreementName
		}
		if r.Status == "waiting" && r.Problem != "" {
			e.NextAt = &r.NextAt
		}
		out.Emails = append(out.Emails, e)
	}
	return out, err
}
