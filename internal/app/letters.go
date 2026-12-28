package app

import (
	"context"
	"errors"
	"html/template"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/morganzwest/hoursettle/internal/billing"
	"github.com/morganzwest/hoursettle/internal/mailer"
	"github.com/morganzwest/hoursettle/internal/store"
)

// letter is the contents of an email, before it is laid out.
type letter struct {
	Subject    string
	Heading    string
	Paragraphs []string // a line break inside one is kept
	Facts      []fact
	After      []string // paragraphs that follow the facts
	Button     string
	Link       string
	Foot       string
	PDF        []byte
	PDFName    string
}

type fact struct{ Label, Value string }

// Mail programs understand little more than tables and inline styles.
var letterPage = template.Must(template.New("letter").Funcs(template.FuncMap{
	"lines": func(s string) []string { return strings.Split(s, "\n") },
}).Parse(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width"><title>{{.Subject}}</title></head>
<body style="margin:0;padding:24px 12px;background:#f5f5f5;font-family:-apple-system,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;font-size:15px;line-height:1.5;color:#171717">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0"><tr><td align="center">
<table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="max-width:520px;background:#ffffff;border:1px solid #e5e5e5;border-radius:8px"><tr><td style="padding:28px">
<p style="margin:0 0 20px;font-weight:600">{{.From}}</p>
<h1 style="margin:0 0 16px;font-size:20px;line-height:1.3;font-weight:600">{{.Heading}}</h1>
{{define "paragraph"}}<p style="margin:0 0 16px">{{range $i, $l := lines .}}{{if $i}}<br>{{end}}{{$l}}{{end}}</p>
{{end}}{{range .Paragraphs}}{{template "paragraph" .}}{{end}}{{if .Facts}}<table role="presentation" cellpadding="0" cellspacing="0" style="margin:0 0 16px">
{{range .Facts}}<tr><td style="padding:2px 20px 2px 0;color:#737373">{{.Label}}</td><td style="padding:2px 0;font-weight:600">{{.Value}}</td></tr>
{{end}}</table>
{{end}}{{range .After}}{{template "paragraph" .}}{{end}}{{if .Link}}<p style="margin:8px 0 16px"><a href="{{.Link}}" style="display:inline-block;padding:9px 16px;background:#171717;border-radius:6px;color:#ffffff;font-weight:600;text-decoration:none">{{.Button}}</a></p>
<p style="margin:0 0 8px;font-size:13px;color:#737373">Or open this address:<br><a href="{{.Link}}" style="color:#737373;word-break:break-all">{{.Link}}</a></p>
{{end}}{{if .Foot}}<p style="margin:0;font-size:13px;color:#737373">{{.Foot}}</p>
{{end}}</td></tr></table>
</td></tr></table>
</body></html>
`))

func (l letter) text() string {
	parts := append([]string{l.Heading}, l.Paragraphs...)
	if len(l.Facts) > 0 {
		lines := []string{}
		for _, f := range l.Facts {
			lines = append(lines, f.Label+": "+f.Value)
		}
		parts = append(parts, strings.Join(lines, "\n"))
	}
	parts = append(parts, l.After...)
	if l.Link != "" {
		parts = append(parts, l.Button+":\n"+l.Link)
	}
	if l.Foot != "" {
		parts = append(parts, l.Foot)
	}
	return strings.Join(parts, "\n\n") + "\n"
}

// message lays a letter out for one address.
func (l letter) message(s EmailSettings, to, id string) (mailer.Message, error) {
	var html strings.Builder
	err := letterPage.Execute(&html, struct {
		letter
		From string
	}{l, s.FromName})
	domain := s.FromAddress[strings.LastIndex(s.FromAddress, "@")+1:]
	return mailer.Message{
		ID: id + "@" + domain, FromName: s.FromName, From: s.FromAddress, ReplyTo: s.ReplyTo, To: to,
		// Names come from people, and a line break in a subject could start
		// another header.
		Subject: strings.Join(strings.Fields(l.Subject), " "),
		Text:    l.text(), HTML: html.String(), Attachment: l.PDF, AttachmentName: l.PDFName,
	}, err
}

// compose writes a queued email, as things are now.
func (a *App) compose(ctx context.Context, e store.Email, s EmailSettings) (letter, error) {
	company, err := a.q.GetSettings(ctx)
	if err != nil {
		return letter{}, err
	}
	name := company.CompanyName
	var secret string
	if e.Secret != nil {
		if secret, err = a.vault.open(e.Secret, linkPurpose); err != nil {
			return letter{}, conflict("The link in it cannot be read, because HOURSETTLE_SECRET_KEY has changed. Make a new one.")
		}
	}
	const oneDay, oneWeek = "The link works once, for 24 hours.", "The link works once, for a week."
	const notYou = " If you did not ask for it, you can ignore this: nothing has changed."
	switch e.Kind {
	case mailInvite:
		signIn, err := a.q.GetAuth(ctx)
		if err != nil {
			return letter{}, err
		}
		start := "Choose a password to get started."
		if !signIn.PasswordOn {
			start = "Accept the invite to get started."
		}
		return letter{
			Subject: "Join " + name + " on Hoursettle", Heading: "Join " + name,
			Paragraphs: []string{name + " uses Hoursettle to keep track of time. " + start},
			Button:     "Accept the invite", Link: a.url + "/join/" + secret, Foot: oneWeek,
		}, nil
	case mailReset:
		return letter{
			Subject: "Choose a new password", Heading: "Choose a new password",
			Paragraphs: []string{"This link lets you choose a new password for Hoursettle at " + name + "."},
			Button:     "Choose a password", Link: a.url + "/join/" + secret, Foot: oneDay + notYou,
		}, nil
	case mailSSO:
		return letter{
			Subject: "Signing in to Hoursettle", Heading: "You sign in another way",
			Paragraphs: []string{"Somebody asked for a password link for this address. Your account at " + name + " does not use a password. You sign in another way, such as through your company or with a passkey."},
			Button:     "Go to the sign-in page", Link: a.url + "/login", Foot: "If you cannot get in, ask an admin at " + name + ".",
		}, nil
	case mailPortalInvite:
		return letter{
			Subject: "Your client portal at " + name, Heading: "Your client portal",
			Paragraphs: []string{name + " has given you a page where you can see the work done for you. Choose a password to open it."},
			Button:     "Choose a password", Link: a.url + "/portal/join/" + secret, Foot: oneWeek,
		}, nil
	case mailPortalReset:
		return letter{
			Subject: "Choose a new password for " + name, Heading: "Choose a new password",
			Paragraphs: []string{"This link lets you choose a new password for the client portal at " + name + "."},
			Button:     "Choose a password", Link: a.url + "/portal/join/" + secret, Foot: oneDay + notYou,
		}, nil
	case mailInvoice, mailReminder:
		return a.composeInvoice(ctx, e, s)
	case mailHours, mailHoursClient:
		return a.composeAlert(ctx, e, s, name)
	case mailExtra, mailExtraReply:
		return a.composeExtra(ctx, e, name)
	case mailNudge:
		return a.composeNudge(ctx, e)
	case mailReturned:
		return a.composeReturned(ctx, e)
	}
	return letter{}, errors.New("unknown kind of email " + e.Kind)
}

func (a *App) composeInvoice(ctx context.Context, e store.Email, s EmailSettings) (letter, error) {
	row, err := a.q.GetInvoice(ctx, *e.InvoiceID)
	if err != nil {
		return letter{}, err
	}
	inv, err := a.invoice(ctx, row)
	if err != nil {
		return letter{}, err
	}
	client, err := a.q.GetClient(ctx, row.ClientID)
	if err != nil {
		return letter{}, err
	}
	var l letter
	if e.Kind == mailInvoice {
		l = letter{Subject: inv.title() + " from " + inv.SellerName, Heading: inv.title(), Paragraphs: paragraphs(e.Note)}
	} else {
		l = reminderLetter(inv, greeting(client, e.Recipient), s.Note, a.today())
	}
	l.Facts = []fact{{"Invoice", formatInvoice(*inv.Number)}, {"Amount due", formatPence(inv.Total)}, {"Due", formatDate(*inv.DueOn)}}
	if inv.PaidOn != nil {
		l.Facts = []fact{{"Invoice", formatInvoice(*inv.Number)}, {"Total", formatPence(inv.Total)}, {"Paid", formatDate(*inv.PaidOn)}}
	}
	if e.IsCopy {
		to, err := a.q.ListSentWith(ctx, store.ListSentWithParams{InvoiceID: e.InvoiceID, Kind: e.Kind, CreatedAt: e.CreatedAt})
		if err != nil {
			return l, err
		}
		l.Subject = "Copy: " + l.Subject
		l.Paragraphs = slices.Insert(l.Paragraphs, 0, "This is a copy for your records. The original is for "+joinWords(to)+".")
	}
	if inv.Reference != "" {
		l.Facts = append(l.Facts, fact{"Your reference", inv.Reference})
	}
	if l.PDF, err = a.invoicePDF(ctx, inv); err != nil {
		return l, err
	}
	l.PDFName = inv.fileName()
	l.Foot = "Attached: " + l.PDFName
	if !shownInPortal(row) {
		return l, nil
	}
	if open, err := a.opensInvoices(ctx, client, e.Recipient); err != nil {
		return l, err
	} else if open {
		l.Button, l.Link = "View invoice", a.url+"/portal/invoices/"+formatID(inv.ID)
		if s, err := a.q.GetStripeSettings(ctx); err != nil {
			return l, err
		} else if can, err := a.payable(ctx, s, inv); err != nil {
			return l, err
		} else if can && !inv.Arriving {
			l.Button = "View and pay"
		}
	}
	return l, nil
}

// reminderLetter chases an unpaid invoice.
func reminderLetter(inv Invoice, greeting, note string, today billing.Date) letter {
	title := strings.ToLower(inv.title()[:1]) + inv.title()[1:]
	late := int(today.Time().Sub(inv.DueOn.Time()) / (24 * time.Hour))
	l := letter{
		Subject: "Reminder: " + title + " from " + inv.SellerName, Heading: "A reminder about " + title,
		Paragraphs: []string{
			greeting,
			inv.title() + " was due on " + formatDate(*inv.DueOn) + ", " + plural(late, "day") + " ago, and we have not seen the payment yet. A copy is attached.",
		},
		After: append(paragraphs(note),
			"If you have already paid it, thank you, and please ignore this. If something is wrong with it, reply to this email and tell us.",
			"Thank you,\n"+inv.SellerName),
	}
	return l
}

// greeting uses a name only for the person it belongs to.
func greeting(c store.Client, to string) string {
	if c.ContactName != "" && strings.EqualFold(to, c.ContactEmail) {
		return "Hello " + c.ContactName + ","
	}
	return "Hello,"
}

func paragraphs(text string) []string {
	out := []string{}
	for _, p := range strings.Split(strings.ReplaceAll(text, "\r", ""), "\n\n") {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// opensInvoices reports whether an address belongs to someone who can see
// this client's invoices in the portal.
func (a *App) opensInvoices(ctx context.Context, client store.Client, email string) (bool, error) {
	c, err := a.q.GetContactByEmail(ctx, email)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	p, err := a.portal(ctx, a.q, client)
	return err == nil && p.open && p.view.Invoices && c.ClientID == client.ID && c.PasswordHash != nil, err
}

// ReminderPreview is what one reminder says.
type ReminderPreview struct {
	Day     int32  `json:"day"`
	Subject string `json:"subject"`
	Text    string `json:"text"`
}

// PreviewReminders shows each reminder, about an invoice that is made up.
func (a *App) PreviewReminders(ctx context.Context, days []int32, note string) ([]ReminderPreview, error) {
	s := EmailSettings{Security: mailer.TLS, Port: 465, Days: days, Note: note}
	if err := s.check(); err != nil {
		return nil, err
	}
	company, err := a.q.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	out := []ReminderPreview{}
	for _, d := range s.Days {
		due := a.today().AddDays(-int(d))
		number := int32(12)
		inv := Invoice{InvoiceRef: InvoiceRef{Number: &number}, DueOn: &due, SellerName: company.CompanyName}
		l := reminderLetter(inv, "Hello,", s.Note, a.today())
		l.Facts = []fact{{"Invoice", "0012"}, {"Amount due", "£1,200.00"}, {"Due", formatDate(due)}}
		l.Foot = "Attached: " + inv.fileName()
		out = append(out, ReminderPreview{d, l.Subject, l.text()})
	}
	return out, nil
}
