package app

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/morganzwest/hoursettle/internal/billing"
	"github.com/morganzwest/hoursettle/internal/mailer"
	"github.com/morganzwest/hoursettle/internal/store"
)

// composeAlert writes an alert about an agreement's hours. It never mentions
// money, whoever it is for. If there is nothing left to say it is empty, and
// alertFits stops it.
func (a *App) composeAlert(ctx context.Context, e store.Email, s EmailSettings, company string) (letter, error) {
	n, err := a.alertNow(ctx, e)
	if err != nil || n == nil {
		return letter{}, err
	}
	if n.row.Audience == forClient {
		l := n.clientLetter(greeting(n.client, e.Recipient), s.AlertNote, company)
		open, err := a.opensHours(ctx, n.client, e.Recipient)
		if open {
			l.Button, l.Link = "See your hours", a.url+"/portal"
		}
		return l, err
	}
	standing, err := n.ledger.standing(a.today(), false)
	if err != nil {
		return letter{}, err
	}
	l := n.staffLetter(a.today())
	// An earlier period has nothing to come, and neither has an estimate.
	if (!n.staffOnly || n.expired > 0) && standing != nil && standing.Forecast != nil {
		if text := standing.Forecast.sentence(); text != "" {
			l.Paragraphs = append(l.Paragraphs, text)
		}
	}
	told, err := a.clientTold(ctx, n)
	if told != "" {
		l.After = append(l.After, told)
	}
	l.Button, l.Link = "Open "+n.client.Name, a.url+"/clients/"+formatID(n.client.ID)
	l.Foot = "This goes to whoever looks after " + n.client.Name + ", or to managers if nobody does."
	return l, err
}

// AlertPreview is what an alert says to a client.
type AlertPreview struct {
	Subject string `json:"subject"`
	Text    string `json:"text"`
}

// PreviewAlerts shows what a client is sent, about hours that are made up.
func (a *App) PreviewAlerts(ctx context.Context, note string) ([]AlertPreview, error) {
	s := EmailSettings{Security: mailer.TLS, Port: 465, AlertNote: note}
	if err := s.check(); err != nil {
		return nil, err
	}
	company, err := a.q.GetSettings(ctx)
	if err != nil {
		return nil, err
	}
	month := a.today().In()
	last := month.Last()
	n := alertNow{ledger: &ledger{row: store.Agreement{Name: "Support", Kind: Monthly, BillOverage: true}}}
	out := []AlertPreview{}
	for _, used := range []billing.Minutes{billing.Hours(27), billing.Hours(32)} {
		n.measure = measure{period: month.String(), last: &last, allowed: billing.Hours(30), used: used}
		l := n.clientLetter("Hello,", s.AlertNote, company.CompanyName)
		out = append(out, AlertPreview{l.Subject, l.text()})
	}
	return out, nil
}

// clientTold says who at the client is about to hear the same, and when.
func (a *App) clientTold(ctx context.Context, n *alertNow) (string, error) {
	alerts, err := a.q.ListAlerts(ctx, []int64{n.row.AgreementID})
	for _, r := range alerts {
		k := r.HourAlert
		if k.Audience == forClient && k.State == alertWaiting && k.Period == n.row.Period {
			who := n.client.ContactEmail
			if n.client.ContactName != "" {
				who = n.client.ContactName + " at " + n.client.Name + " (" + n.client.ContactEmail + ")"
			}
			on := billing.DateOf(k.DueAt.In(a.now().Location()))
			return who + " will be emailed about these hours on " + on.Time().Format("Monday 2 January") + ". You can stop that on the client's page.", err
		}
	}
	return "", err
}

// opensHours reports whether an address belongs to someone who can see this
// client's hours in the portal.
func (a *App) opensHours(ctx context.Context, client store.Client, email string) (bool, error) {
	c, err := a.q.GetContactByEmail(ctx, email)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	} else if err != nil {
		return false, err
	}
	p, err := a.portal(ctx, a.q, client)
	return err == nil && p.open && p.view.HoursLeft && c.ClientID == client.ID && c.PasswordHash != nil, err
}

// span is the months or dates that the hours are for, as "April to June 2026".
func (n *alertNow) span() string {
	if n.last == nil || n.ledger.row.Kind == Prepaid {
		return ""
	}
	var first billing.Month
	month, _, _ := strings.Cut(n.period, " ")
	if first.UnmarshalText([]byte(month)) != nil {
		return ""
	}
	last := n.last.In()
	switch {
	case first == last:
		return formatMonth(last)
	case first.Year == last.Year:
		return first.Month.String() + " to " + formatMonth(last)
	}
	return formatMonth(first) + " to " + formatMonth(last)
}

// percent is how much is used, never rounded up to a threshold.
func (m measure) percent() string { return formatID(int64(m.used*100/max(m.allowed, 1))) + "%" }

func (n *alertNow) facts() []fact {
	out := []fact{{"Used", formatMinutes(n.used) + " of " + formatMinutes(n.allowed)}}
	if left := n.allowed - n.used; left > 0 {
		out = append(out, fact{"Left", formatMinutes(left)})
	} else if left < 0 {
		out = append(out, fact{"Over", formatMinutes(-left)})
	}
	if n.extra > 0 {
		out = append(out, fact{"Extra hours agreed", formatMinutes(n.extra) + ", counted above"})
	}
	if n.expired > 0 {
		out = append(out, fact{"Expired unused", formatMinutes(n.expired)})
	}
	return out
}

func (n *alertNow) staffLetter(today billing.Date) letter {
	if n.expiry {
		return letter{
			Subject:    n.ledger.String() + ": " + formatMinutes(n.allowed) + " to use by " + formatDate(*n.last),
			Heading:    formatMinutes(n.allowed) + " will expire",
			Paragraphs: []string{n.client.Name + " has " + formatMinutes(n.allowed) + " left in " + n.ledger.row.Name + " that can be used up to and including " + formatDate(*n.last) + "."},
			After:      []string{"Hoursettle does not tell the client about this. You may want to."},
		}
	}
	what := "hours"
	if n.ledger.row.Kind == Fixed {
		what = "the estimate"
	}
	status := n.percent() + " of " + what + " used"
	switch {
	case n.used == n.allowed:
		status = "all " + formatMinutes(n.allowed) + " used"
	case n.used > n.allowed && n.ledger.row.Kind == Fixed:
		status = formatMinutes(n.used-n.allowed) + " over the estimate"
	case n.used > n.allowed:
		status = formatMinutes(n.used-n.allowed) + " over"
	}
	l := letter{Subject: n.ledger.String() + ": " + status, Heading: n.ledger.String() + ": " + status, Facts: n.facts()}
	if span := n.span(); span != "" {
		l.Facts = append(l.Facts, fact{"For", span})
		if days := billing.Workdays(today, *n.last); n.last.Before(today) {
			l.Facts = append(l.Facts, fact{"Ended", formatDate(*n.last) + ", and not closed yet"})
		} else {
			l.Facts = append(l.Facts, fact{"Ends", formatDate(*n.last) + ", " + plural(days, "working day") + " to go"})
		}
	}
	switch row := n.ledger.row; {
	case row.Kind == Fixed:
		l.After = []string{"The price stays the same, however long it takes."}
	case row.Kind == Prepaid:
		l.After = []string{"Time beyond these hours comes off the next top-up."}
	case row.BillOverage:
		l.After = []string{"Time beyond these hours is charged as extra."}
	default:
		l.After = []string{"Time beyond these hours is not charged."}
	}
	return l
}

func (n *alertNow) clientLetter(greeting, note, company string) letter {
	name, prepaid := n.ledger.row.Name, n.ledger.row.Kind == Prepaid
	hours := formatMinutes(n.allowed) + " agreed"
	if span := n.span(); span != "" {
		hours += " for " + span
	}
	if prepaid {
		hours = formatMinutes(n.allowed) + " that you bought"
	}
	subject := name + ": " + n.percent() + " of your hours used"
	text := "You have used " + formatMinutes(n.used) + " of the " + hours + "."
	switch {
	case n.used == n.allowed:
		subject = name + ": all " + formatMinutes(n.allowed) + " used"
		text = "You have used all of the " + hours + "."
	case n.used > n.allowed:
		subject = name + ": " + formatMinutes(n.used-n.allowed) + " over your hours"
		text = "You have used " + formatMinutes(n.used) + ". That is " + formatMinutes(n.used-n.allowed) + " more than the " + hours + "."
	}
	next := "Time beyond these hours is not charged."
	if prepaid {
		next = "Time beyond these hours comes off the next ones you buy."
	} else if n.ledger.row.BillOverage {
		next = "Time beyond these hours is charged as extra."
	}
	foot := ""
	if !prepaid {
		foot = "Some of this time may still be corrected before the month is closed."
	}
	return letter{
		Subject: subject, Heading: "Your hours for " + name, Foot: foot, Paragraphs: []string{greeting, text}, Facts: n.facts(),
		After: append(append([]string{next}, paragraphs(note)...),
			"If you would like to talk about this, reply to this email.", "Thank you,\n"+company),
	}
}

// sentence is the forecast in words, or empty if there is none to make yet.
func (f *Forecast) sentence() string {
	const pace = "At this pace, "
	switch f.State {
	case ForecastAgreed:
		return pace + "about " + formatMinutes(f.Minutes) + " of the " + formatExtra(f.Extra) + " agreed will be used by " + formatDate(*f.Until) + "."
	case ForecastOver:
		if f.Already {
			return pace + "it will be about " + formatMinutes(f.Minutes) + " over in all by " + formatDate(*f.Until) + "."
		}
		text := pace + "it will be about " + formatMinutes(f.Minutes) + " over by " + formatDate(*f.Until)
		if f.Extra > 0 {
			text += ", besides the " + formatExtra(f.Extra) + " agreed"
		}
		return text + "."
	case ForecastSpare:
		return pace + "about " + formatMinutes(f.Minutes) + " will be left on " + formatDate(*f.Until) + "."
	case ForecastTarget:
		return pace + "it will end on " + formatDate(*f.Until) + " close to the hours agreed."
	case ForecastLasts:
		return pace + "the hours last until about " + formatDate(*f.Until) + "."
	case ForecastExpires:
		return pace + "about " + formatMinutes(f.Minutes) + " will not be used by " + formatDate(*f.Until) + ", when they expire."
	case ForecastLong:
		return pace + "the hours last more than a year."
	}
	return ""
}
