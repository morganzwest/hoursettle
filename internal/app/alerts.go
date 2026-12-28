package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/morganzwest/hoursettle/internal/billing"
	"github.com/morganzwest/hoursettle/internal/store"
)

// Who an alert is for.
const (
	forStaff  = "staff"
	forClient = "client"
)

// What has become of an alert. One that was skipped never goes: it was passed
// while there was nobody to tell, or by something other than time, or somebody
// stopped it.
const (
	alertWaiting = "waiting"
	alertSent    = "sent"
	alertSkipped = "skipped"
)

const (
	alertsEvery  = 5 * time.Minute  // how often to look for new ones
	staffWait    = 15 * time.Minute // so that a slip can be put right first
	expiringDays = 30               // before prepaid hours expire
	worthTelling = 30               // minutes, of those about to expire
)

// thresholds are the shares of an agreement's hours that send an alert.
var thresholds = []int32{100, 90, 75}

// measure is one thing to watch: the hours of a period, or of an estimate, or
// some that are about to expire.
type measure struct {
	period    string // what its alerts are stored under
	staffOnly bool
	reached   int32 // the highest threshold passed, or 0
	expiry    bool
	last      *billing.Date // the last day of the period, if it has one

	allowed, used billing.Minutes
	expired       billing.Minutes // prepaid hours that went unused, and are not in allowed
}

// reach sets the threshold. An allowance of no hours has none.
func (m *measure) reach() {
	if m.used <= 0 || m.allowed <= 0 {
		return
	}
	for _, t := range thresholds {
		if m.used*100 >= m.allowed*billing.Minutes(t) {
			m.reached = t
			return
		}
	}
}

// measures lists what to watch on an agreement.
func (l *ledger) measures(today billing.Date) ([]measure, error) {
	switch l.row.Kind {
	case PayAsYouGo, Retainer:
		return nil, nil
	case Fixed:
		b, ok, err := l.balance(today)
		if err != nil || !ok {
			return nil, err
		}
		m := measure{period: "project", staffOnly: true, allowed: b.Allowed, used: b.Used}
		m.reach()
		return []measure{m}, nil
	case Prepaid:
		return l.prepaidMeasures(today), nil
	}
	end := datePtr(l.row.EndDate)
	through := today.In()
	if end != nil && end.In().Before(through) {
		through = end.In()
	}
	windows, err := l.settle(through)
	if err != nil || len(windows) == 0 {
		return nil, err
	}
	// Months of this window that are still to come add their hours.
	if windows, err = l.settle(windows[len(windows)-1].Last); err != nil {
		return nil, err
	}
	out := []measure{}
	for i, w := range windows {
		if l.closed(w.Last) {
			continue
		}
		last := w.Last.Last()
		if end != nil && end.Before(last) {
			last = *end
		}
		// Time logged late can still take an earlier window over.
		now := i == len(windows)-1 && l.inForce(today)
		m := measure{period: w.First.String(), staffOnly: !now, last: &last, allowed: w.CarriedIn}
		for _, line := range w.Months {
			m.allowed += line.Allowed
			m.used += line.Used
		}
		m.reach()
		out = append(out, m)
	}
	return out, nil
}

// prepaidMeasures counts from the latest top-up. Its date and hours name the
// period, so that voiding it and topping up again the same way repeats nothing.
func (l *ledger) prepaidMeasures(today billing.Date) []measure {
	p := l.prepaid(today)
	if p.Since == nil {
		return nil
	}
	out := []measure{}
	end := datePtr(l.row.EndDate)
	if l.inForce(today) {
		var added billing.Minutes
		for _, b := range p.Blocks {
			if b.From == *p.Since {
				added += b.Minutes
			}
		}
		m := measure{period: "from " + p.Since.String() + ", " + formatMinutes(added), last: end, used: p.Used, expired: p.Expired}
		// Only time sends an alert, so what expired since anybody last worked
		// does not bring one closer.
		m.allowed = p.Pool - p.Missed
		m.reach()
		if p.Over > 0 {
			m.reached = 100
		}
		m.allowed = p.Pool - p.Expired
		// That hours expired is for staff to tell the client.
		m.staffOnly = p.Expired > 0
		out = append(out, m)
	}
	expiring := map[billing.Date]billing.Minutes{}
	for _, b := range p.Blocks {
		if b.Left > 0 && b.Until != nil {
			expiring[*b.Until] += b.Left
		}
	}
	for until, left := range expiring {
		m := measure{period: "until " + until.String(), staffOnly: true, expiry: true, last: new(until), allowed: left}
		if left >= worthTelling && !until.After(today.AddDays(expiringDays)) {
			m.reached = 100
		}
		out = append(out, m)
	}
	return out
}

// alertWay is whether alerts about a client can go out, and to whom.
type alertWay struct {
	staff  bool
	client string // one of the reasons below
}

// Why a client is or is not sent alerts.
const (
	alertsOn      = "on"
	alertsOff     = "off" // the company does not send them
	alertsPaused  = "paused"
	alertsNowhere = "nowhere" // the client has no address
	alertsHidden  = "hidden"  // the portal does not show them these hours
)

func (a *App) alertWay(s store.EmailSetting, client store.Client, p portal) alertWay {
	on := s.Enabled && !s.Held && a.canSend() == nil && client.Active
	w := alertWay{staff: on && s.StaffAlerts, client: alertsOff}
	switch {
	case !on || !s.ClientAlerts:
	case client.AlertsPaused:
		w.client = alertsPaused
	case client.ContactEmail == "":
		w.client = alertsNowhere
	case hidesHours(p):
		w.client = alertsHidden
	default:
		w.client = alertsOn
	}
	return w
}

// hidesHours reports whether a client's portal keeps the hours in an alert from
// them. That was chosen for them, so it holds while the portal is off too.
func hidesHours(p portal) bool {
	return (p.enabled || p.own != nil) && !(p.view.HoursLeft && p.view.OpenMonths)
}

// hiddenHours counts the clients with hours to run out of that hidesHours is
// true of.
func (a *App) hiddenHours(ctx context.Context) (int, error) {
	clients, err := a.q.ListClients(ctx, nil)
	if err != nil {
		return 0, err
	}
	portalOf, err := a.portals(ctx, a.q)
	if err != nil {
		return 0, err
	}
	ledgers, err := a.ledgers(ctx, nil)
	n := 0
	for _, c := range clients {
		p, err := portalOf(c)
		if err != nil {
			return 0, err
		}
		if c.Active && hidesHours(p) && slices.ContainsFunc(ledgers, func(l *ledger) bool {
			return l.row.ClientID == c.ID && l.inForce(a.today()) && slices.Contains([]string{Monthly, Rollover, Averaged, Prepaid}, l.row.Kind)
		}) {
			n++
		}
	}
	return n, err
}

func (a *App) alertWayOf(ctx context.Context, q *store.Queries, s store.EmailSetting, client store.Client) (alertWay, error) {
	p, err := a.portal(ctx, q, client)
	return a.alertWay(s, client, p), err
}

func (w alertWay) open(audience string) bool {
	if audience == forStaff {
		return w.staff
	}
	return w.client == alertsOn
}

// alertPlan is what to do about an agreement's alerts.
type alertPlan struct {
	add    []store.AddAlertParams
	forget []int64 // no longer true, or overtaken by a higher one
	skip   []int64 // waiting, or queued and not gone yet
	send   []store.HourAlert
}

func (p alertPlan) empty() bool {
	return len(p.add)+len(p.forget)+len(p.skip)+len(p.send) == 0
}

// planAlerts compares what has been reached with what is already known. If
// quiet, something other than time has just changed the figures, and whatever
// that reached is left out for good.
func (a *App) planAlerts(l *ledger, known []store.ListAlertsRow, w alertWay, quiet bool) (alertPlan, error) {
	var p alertPlan
	today, now := a.today(), a.now()
	measures, err := l.measures(today)
	if err != nil {
		return p, err
	}
	watched := map[string]bool{}
	for _, m := range measures {
		for _, audience := range []string{forStaff, forClient} {
			if audience == forClient && m.staffOnly {
				continue
			}
			watched[m.period+audience] = true
			var top int32
			var waiting *store.HourAlert
			for _, row := range known {
				k := row.HourAlert
				if k.Period != m.period || k.Audience != audience {
					continue
				}
				if k.State == alertWaiting {
					waiting = &k
				} else {
					top = max(top, k.Threshold)
				}
				if quiet && row.Queued && m.reached > k.Threshold {
					p.skip = append(p.skip, k.ID) // it would give the new figures
				}
			}
			switch {
			case waiting == nil:
			case !w.open(audience):
				p.skip = append(p.skip, waiting.ID)
				top, waiting = max(top, waiting.Threshold), nil
			case m.reached < waiting.Threshold:
				p.forget = append(p.forget, waiting.ID)
				waiting = nil
			case quiet && m.reached > waiting.Threshold:
				p.skip = append(p.skip, waiting.ID) // it would give the new figures
				top, waiting = max(top, waiting.Threshold), nil
			}
			if waiting != nil && m.reached == waiting.Threshold || m.reached <= top {
				if waiting != nil && !quiet && !waiting.DueAt.After(now) && (audience == forStaff || a.reminderHours()) {
					p.send = append(p.send, *waiting)
				}
				continue
			}
			add := store.AddAlertParams{
				AgreementID: l.row.ID, Period: m.period, Audience: audience, Threshold: m.reached,
				State: alertWaiting, DueAt: now.Add(staffWait), CreatedAt: now,
			}
			if audience == forClient {
				// One whole working day goes by first, for staff to act on.
				day := workday(workday(today.AddDays(1)).AddDays(1))
				add.DueAt = time.Date(day.Year, day.Month, day.Day, remindersOpen, 0, 0, 0, now.Location())
				if m.last != nil && day.After(*m.last) {
					add.State = alertSkipped
				}
			}
			if quiet || !w.open(audience) {
				add.State = alertSkipped
			}
			if waiting != nil && add.State == alertWaiting {
				p.forget = append(p.forget, waiting.ID)
			}
			p.add = append(p.add, add)
		}
	}
	for _, row := range known {
		if k := row.HourAlert; k.State == alertWaiting && !watched[k.Period+k.Audience] {
			p.skip = append(p.skip, k.ID)
		}
	}
	return p, nil
}

// noteAlerts brings an agreement's alerts up to date, and queues the emails
// that are due. The agreement must be locked.
func (a *App) noteAlerts(ctx context.Context, q *store.Queries, l *ledger, quiet bool) error {
	s, err := q.ShareEmailSettings(ctx)
	if err != nil {
		return err
	}
	client, err := q.GetClient(ctx, l.row.ClientID)
	if err != nil {
		return err
	}
	way, err := a.alertWayOf(ctx, q, s, client)
	if err != nil {
		return err
	}
	known, err := q.ListAlerts(ctx, []int64{l.row.ID})
	if err != nil {
		return err
	}
	p, err := a.planAlerts(l, known, way, quiet || !l.row.AlertsReady)
	if err != nil {
		return err
	}
	if !l.row.AlertsReady {
		if err := q.SetAlertsReady(ctx, l.row.ID); err != nil {
			return err
		}
	}
	for _, id := range p.forget {
		if err := q.DeleteWaitingAlert(ctx, id); err != nil {
			return err
		}
	}
	for _, id := range p.skip {
		if _, err := stopAlert(ctx, q, id); err != nil {
			return err
		}
	}
	for _, add := range p.add {
		if err := q.AddAlert(ctx, add); err != nil {
			return err
		}
	}
	for _, alert := range p.send {
		if err := a.queueAlert(ctx, q, alert, client); err != nil {
			return err
		}
	}
	return nil
}

// stopAlert keeps an alert that has not gone yet from going, even if its email
// is waiting for the mail server. It reports whether there was one.
func stopAlert(ctx context.Context, q *store.Queries, id int64) (bool, error) {
	n, err := q.SettleAlert(ctx, store.SettleAlertParams{ID: id, State: alertSkipped})
	if err == nil && n == 0 {
		n, err = q.CancelAlertEmail(ctx, id)
	}
	return n > 0, err
}

func (a *App) queueAlert(ctx context.Context, q *store.Queries, alert store.HourAlert, client store.Client) error {
	if n, err := q.SettleAlert(ctx, store.SettleAlertParams{ID: alert.ID, State: alertSent}); err != nil || n == 0 {
		return err
	}
	e := store.AddEmailParams{Kind: mailHoursClient, NextAt: a.now(), AlertID: &alert.ID}
	to := []string{client.ContactEmail}
	if alert.Audience == forStaff {
		var err error
		if to, err = q.AlertRecipients(ctx, client.ID); err != nil {
			return err
		}
		e.Kind = mailHours
	}
	for _, e.Recipient = range to {
		if err := q.AddEmail(ctx, e); err != nil {
			return err
		}
	}
	return nil
}

// changeHours changes an agreement in a way that can move its hours. Only time
// sends an alert, so any threshold that this passes is left out.
func (a *App) changeHours(ctx context.Context, id int64, fn func(*store.Queries, *ledger) error) error {
	return a.changeAgreement(ctx, id, func(q *store.Queries, l *ledger) error {
		return a.quietly(ctx, q, l, func() error { return fn(q, l) })
	})
}

// quietly is changeHours for an agreement that is locked already.
func (a *App) quietly(ctx context.Context, q *store.Queries, l *ledger, fn func() error) error {
	if err := a.noteAlerts(ctx, q, l, false); err != nil { // what time did before this
		return err
	}
	if err := fn(); err != nil {
		return err
	}
	l, err := loadLedger(ctx, q, l.row.ID)
	if err != nil {
		return err
	}
	return a.noteAlerts(ctx, q, l, true)
}

// checkAlerts looks at every agreement now and then, whether or not email is
// on: what is passed while it is off never goes.
func (a *App) checkAlerts(ctx context.Context) error {
	a.mu.Lock()
	due := !a.now().Before(a.alertsNext)
	if due {
		a.alertsNext = a.now().Add(alertsEvery)
	}
	a.mu.Unlock()
	if !due {
		return nil
	}
	defer a.wake() // there may be some to send
	return a.lookFor(ctx, nil)
}

// catchUp notes every threshold that the given clients have passed so far, or
// all of them if none are given, as things stand. Call it before a change that
// lets alerts out, so that those from before it stay out.
func (a *App) catchUp(ctx context.Context, clients ...int64) error {
	return safely(ctx, func(ctx context.Context) error { return a.lookFor(ctx, clients) })
}

// lookFor brings the alerts of some clients' agreements up to date, or of all
// if clients is nil. A fault with one does not keep the others waiting.
func (a *App) lookFor(ctx context.Context, ids []int64) error {
	s, err := a.q.GetEmailSettings(ctx)
	if err != nil {
		return err
	}
	clients, err := a.q.ListClients(ctx, ids)
	if err != nil {
		return err
	}
	portalOf, err := a.portals(ctx, a.q)
	if err != nil {
		return err
	}
	ways := map[int64]alertWay{}
	for _, c := range clients {
		p, err := portalOf(c)
		if err != nil {
			return err
		}
		ways[c.ID] = a.alertWay(s, c, p)
	}
	ledgers, err := a.ledgers(ctx, ids)
	if err != nil {
		return err
	}
	known, err := a.alertsOf(ctx, ledgers)
	if err != nil {
		return err
	}
	var faults []error
	for _, l := range ledgers {
		err := safely(ctx, func(ctx context.Context) error {
			p, err := a.planAlerts(l, known[l.row.ID], ways[l.row.ClientID], !l.row.AlertsReady)
			if err != nil || p.empty() && l.row.AlertsReady {
				return err
			}
			// Again, now that nobody can change it.
			return a.changeAgreement(ctx, l.row.ID, func(q *store.Queries, l *ledger) error { return a.noteAlerts(ctx, q, l, false) })
		})
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			faults = append(faults, fmt.Errorf("alerts for agreement %d: %w", l.row.ID, err))
		}
	}
	return errors.Join(faults...)
}

func (a *App) alertsOf(ctx context.Context, ledgers []*ledger) (map[int64][]store.ListAlertsRow, error) {
	ids, out := []int64{}, map[int64][]store.ListAlertsRow{}
	for _, l := range ledgers {
		ids = append(ids, l.row.ID)
	}
	rows, err := a.q.ListAlerts(ctx, ids)
	for _, r := range rows {
		out[r.HourAlert.AgreementID] = append(out[r.HourAlert.AgreementID], r)
	}
	return out, err
}

// alertNow is an alert with how things stand, or nil if it is no longer true.
type alertNow struct {
	measure
	row    store.HourAlert
	ledger *ledger
	client store.Client
}

func (a *App) alertNow(ctx context.Context, e store.Email) (*alertNow, error) {
	if e.AlertID == nil {
		return nil, nil // the agreement has gone, or the alert was forgotten
	}
	row, err := a.q.GetAlert(ctx, *e.AlertID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	l, err := loadLedger(ctx, a.q, row.AgreementID)
	if err != nil {
		return nil, err
	}
	client, err := a.q.GetClient(ctx, l.row.ClientID)
	if err != nil {
		return nil, err
	}
	measures, err := l.measures(a.today())
	for _, m := range measures {
		if m.period == row.Period && m.reached >= row.Threshold && (row.Audience == forStaff || !m.staffOnly) {
			return &alertNow{m, row, l, client}, err
		}
	}
	return nil, err
}

// alertFits reports whether an alert that is about to go still should.
func (a *App) alertFits(ctx context.Context, s store.EmailSetting, e store.Email) (bool, error) {
	n, err := a.alertNow(ctx, e)
	if err != nil {
		return false, err
	}
	if n == nil {
		if e.AlertID != nil {
			err = a.q.ForgetAlert(ctx, *e.AlertID)
		}
		return false, err
	}
	way, err := a.alertWayOf(ctx, a.q, s, n.client)
	if err != nil || !way.open(n.row.Audience) {
		return false, err
	}
	if n.row.Audience == forClient {
		return strings.EqualFold(e.Recipient, n.client.ContactEmail), nil
	}
	to, err := a.q.AlertRecipients(ctx, n.client.ID)
	return slices.ContainsFunc(to, func(t string) bool { return strings.EqualFold(t, e.Recipient) }), err
}

// ClientAlert is an alert that a client is about to be sent.
type ClientAlert struct {
	ID            int64        `json:"id"`
	ClientID      int64        `json:"clientId"`
	ClientName    string       `json:"clientName"`
	AgreementID   int64        `json:"agreementId"`
	AgreementName string       `json:"agreementName"`
	To            string       `json:"to"`
	On            billing.Date `json:"on"`
	CanStop       bool         `json:"canStop"`

	// What it would say now.
	Allowed billing.Minutes `json:"allowedMinutes"`
	Used    billing.Minutes `json:"usedMinutes"`
}

// clientAlerts lists what the given clients are about to be sent, soonest
// first, and says whether each is sent alerts at all.
func (a *App) clientAlerts(ctx context.Context, u User, cards []ClientCard, ledgers map[int64][]*ledger) ([]ClientAlert, map[int64]string, error) {
	out, states := []ClientAlert{}, map[int64]string{}
	s, err := a.q.GetEmailSettings(ctx)
	if err != nil {
		return out, states, err
	}
	all := []*ledger{}
	for _, c := range cards {
		all = append(all, ledgers[c.ID]...)
	}
	known, err := a.alertsOf(ctx, all)
	if err != nil {
		return out, states, err
	}
	portalOf, err := a.portals(ctx, a.q)
	if err != nil {
		return out, states, err
	}
	for _, c := range cards {
		row := store.Client{ID: c.ID, Active: c.Active, ContactEmail: c.ContactEmail, AlertsPaused: c.AlertsPaused}
		p, err := portalOf(row)
		if err != nil {
			return out, states, err
		}
		way := a.alertWay(s, row, p)
		if states[c.ID] = way.client; way.client != alertsOn {
			continue
		}
		for _, l := range ledgers[c.ID] {
			for _, r := range known[l.row.ID] {
				k := r.HourAlert
				if k.Audience != forClient || k.State != alertWaiting && !r.Queued {
					continue
				}
				measures, err := l.measures(a.today())
				if err != nil {
					return out, states, err
				}
				i := slices.IndexFunc(measures, func(m measure) bool { return m.period == k.Period && !m.staffOnly && m.reached > 0 })
				if i < 0 {
					continue // it will not go
				}
				on := billing.DateOf(k.DueAt.In(a.now().Location()))
				if next := a.nextReminderDay(); on.Before(next) {
					on = next
				}
				out = append(out, ClientAlert{
					ID: k.ID, ClientID: c.ID, ClientName: c.Name, AgreementID: l.row.ID, AgreementName: l.row.Name,
					To: c.ContactEmail, On: on, CanStop: u.Can(ScopeBilling) || c.lookedAfterBy(u),
					Allowed: measures[i].allowed, Used: measures[i].used,
				})
			}
		}
	}
	slices.SortStableFunc(out, func(x, y ClientAlert) int { return x.On.Time().Compare(y.On.Time()) })
	return out, states, nil
}

func (c ClientCard) lookedAfterBy(u User) bool {
	return slices.ContainsFunc(c.Teams, func(t ClientTeam) bool { return t.OwnerID != nil && *t.OwnerID == u.ID })
}

// StopAlert keeps one alert from going to a client.
func (a *App) StopAlert(ctx context.Context, u User, id int64) error {
	gone := &Error{NotFound, "That alert has gone, or was already stopped."}
	r, err := a.reach(ctx, u)
	if err != nil {
		return err
	}
	alert, err := a.q.GetAlert(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && alert.Audience != forClient {
		return gone
	} else if err != nil {
		return err
	}
	// Before anything is locked, or takes long enough to notice.
	if row, err := a.q.GetAgreement(ctx, alert.AgreementID); err != nil {
		return missing(err, "agreement")
	} else if !r.sees(row.Agreement.ClientID) {
		return gone
	}
	return a.changeAgreement(ctx, alert.AgreementID, func(q *store.Queries, l *ledger) error {
		if !u.Can(ScopeBilling) {
			links, err := q.ListClientTeams(ctx)
			if err != nil {
				return err
			}
			if !slices.ContainsFunc(links, func(t store.ListClientTeamsRow) bool {
				return t.ClientID == l.row.ClientID && t.OwnerID != nil && *t.OwnerID == u.ID
			}) {
				return &Error{Forbidden, "Only a manager, or whoever looks after this client, can stop it."}
			}
		}
		stopped, err := stopAlert(ctx, q, id)
		if err != nil {
			return err
		}
		if !stopped {
			return conflict("It is too late: that alert has gone, or was already stopped.")
		}
		return a.record(ctx, q, AreaClients, "Stopped the email to %s about %d%% of %s", l.clientName, alert.Threshold, l.row.Name)
	})
}
