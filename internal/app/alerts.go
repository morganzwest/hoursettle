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
	over      bool   // the period is
	later     bool   // it has not begun
	staffOnly bool
	reached   int32 // the highest threshold passed, or 0
	expiry    bool
	last      *billing.Date // the last day of the period, if it has one

	allowed, used billing.Minutes
	extra         billing.Minutes // agreed on top, and in allowed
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

// ahead is time that counts in a run of months, and whose day has not come.
func (l *ledger) ahead(today billing.Date, first, last billing.Month) billing.Minutes {
	var n billing.Minutes
	for _, d := range l.days {
		if d.Worked.After(today) && !d.Counts.Before(first) && !d.Counts.After(last) {
			n += d.Minutes
		}
	}
	return n
}

// measures lists what to watch on an agreement. Time that is dated ahead is
// left out until its day. It needs withDays.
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
		for _, d := range l.days {
			if d.Worked.After(today) {
				m.used -= d.Minutes
			}
		}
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
		if l.closed(w.Last) || w.Elsewhere {
			continue
		}
		last := w.Last.Last()
		if end != nil && end.Before(last) {
			last = *end
		}
		// Time logged late can still take an earlier window over.
		now := i == len(windows)-1 && l.inForce(today)
		m := measure{period: w.First.String(), over: !now, staffOnly: !now, last: &last, allowed: w.CarriedIn, used: -l.ahead(today, w.First, w.Last)}
		for _, line := range w.Months {
			m.allowed += line.Allowed
			m.used += line.Used
		}
		// Agreeing to extra hours starts another count, as a top-up does.
		if m.extra = billing.Follows(w.Included(), l.extrasIn(w)); m.extra > 0 {
			m.allowed += m.extra
			m.period += " and " + formatMinutes(m.extra)
		}
		m.reach()
		out = append(out, m)
	}
	return out, nil
}

// pool counts from the latest top-up on a date, with the time worked up to
// today. The top-up's date and every hour bought by then name the period, so
// that any top-up begins another, and voiding one and topping up again the same
// way repeats nothing.
func (l *ledger) pool(today, on billing.Date) []measure {
	then := *l
	then.days = slices.DeleteFunc(slices.Clone(l.days), func(d billing.Day) bool { return d.Worked.After(today) })
	p := then.prepaid(on)
	if p.Since == nil || !l.inForce(on) {
		return nil
	}
	var bought billing.Minutes
	for _, b := range p.Blocks {
		bought += b.Minutes
	}
	m := measure{period: "from " + p.Since.String() + ", " + formatMinutes(bought), last: datePtr(l.row.EndDate), used: p.Used, expired: p.Expired}
	// Only time sends an alert, so what expired since anybody last worked does
	// not bring one closer.
	m.allowed = p.Pool - p.Missed
	m.reach()
	if p.Over > 0 {
		m.reached = 100
	}
	m.allowed = p.Pool - p.Expired
	// That hours expired is for staff to tell the client.
	m.staffOnly = p.Expired > 0
	return []measure{m}
}

// laterPools are those of the top-ups that have not begun. What they will have
// to pay off by then is not news on the day.
func (l *ledger) laterPools(today billing.Date) []measure {
	out := []measure{}
	if l.row.Kind == Prepaid {
		for i, b := range l.blocks {
			if b.counts() && b.From.After(today) && !slices.ContainsFunc(l.blocks[:i], func(o block) bool { return o.counts() && o.From == b.From }) {
				for _, m := range l.pool(today, b.From) {
					m.later = true
					out = append(out, m)
				}
			}
		}
	}
	return out
}

func (l *ledger) prepaidMeasures(today billing.Date) []measure {
	out := l.pool(today, today)
	expiring := map[billing.Date]billing.Minutes{}
	for _, b := range l.prepaid(today).Blocks {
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
	drop   []int64 // queued, and overtaken; it is due again if that was a slip
	skip   []int64 // waiting, or queued and not gone yet
	send   []store.HourAlert
}

func (p alertPlan) empty() bool {
	return len(p.add)+len(p.forget)+len(p.drop)+len(p.skip)+len(p.send) == 0
}

// telling is how much of what has been reached is news. The rest is left out
// for good.
type telling int

const (
	tellAll  telling = iota // somebody logged time
	tellNow                 // time came in from a file or by a key: only this period
	tellNone                // something other than time changed the figures
)

// planAlerts compares what has been reached with what is already known.
func (a *App) planAlerts(l *ledger, known []store.ListAlertsRow, w alertWay, tell telling) (alertPlan, error) {
	var p alertPlan
	today, now := a.today(), a.now()
	measures, err := l.measures(today)
	if err != nil {
		return p, err
	}
	measures = append(measures, l.laterPools(today)...)
	watched := map[string]bool{}
	for _, m := range measures {
		quiet := m.later || tell == tellNone || tell == tellNow && m.over
		for _, audience := range []string{forStaff, forClient} {
			if audience == forClient && m.staffOnly {
				continue
			}
			watched[m.period+audience] = true
			var top int32
			var waiting *store.HourAlert
			var queued []int64 // but not gone yet, and overtaken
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
				if row.Queued && m.reached > k.Threshold {
					queued = append(queued, k.ID)
				}
			}
			if quiet {
				p.skip = append(p.skip, queued...) // they would give the new figures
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
			if add.State == alertWaiting { // instead of any that it overtakes
				p.drop = append(p.drop, queued...)
				if waiting != nil {
					p.forget = append(p.forget, waiting.ID)
				}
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
func (a *App) noteAlerts(ctx context.Context, q *store.Queries, l *ledger, tell telling) error {
	return a.noteAll(ctx, q, []*ledger{l}, tell)
}

// noteAll is noteAlerts for several, which are read together: a file can have
// time for hundreds, and nobody else can change them meanwhile.
func (a *App) noteAll(ctx context.Context, q *store.Queries, ledgers []*ledger, tell telling) error {
	s, err := q.ShareEmailSettings(ctx)
	if err != nil {
		return err
	}
	ids := []int64{}
	for _, l := range ledgers {
		ids = append(ids, l.row.ClientID)
	}
	list, err := q.ListClients(ctx, ids)
	if err != nil {
		return err
	}
	clients := map[int64]store.Client{}
	for _, c := range list {
		clients[c.ID] = c
	}
	portalOf, err := a.portals(ctx, q)
	if err != nil {
		return err
	}
	if err := a.withDays(ctx, q, ledgers); err != nil {
		return err
	}
	known, err := alertsOf(ctx, q, ledgers)
	if err != nil {
		return err
	}
	for _, l := range ledgers {
		client := clients[l.row.ClientID]
		p, err := portalOf(client)
		if err != nil {
			return err
		}
		tell := tell
		if !l.row.AlertsReady {
			tell = tellNone
		}
		plan, err := a.planAlerts(l, known[l.row.ID], a.alertWay(s, client, p), tell)
		if err != nil {
			return err
		}
		if err := a.carryOut(ctx, q, l, client, plan); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) carryOut(ctx context.Context, q *store.Queries, l *ledger, client store.Client, p alertPlan) error {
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
	for _, id := range p.drop {
		// Its email does not go without it, unless some of them have already.
		if err := q.ForgetAlert(ctx, id); err != nil {
			return err
		}
	}
	for _, id := range append(p.skip, p.drop...) {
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
	if err := a.noteAlerts(ctx, q, l, tellAll); err != nil { // what time did before this
		return err
	}
	if err := fn(); err != nil {
		return err
	}
	l, err := loadLedger(ctx, q, l.row.ID)
	if err != nil {
		return err
	}
	return a.noteAlerts(ctx, q, l, tellNone)
}

// inBulk adds time from a file, or by a key. That may be a year of it, so it is
// only news about the period that each agreement is in now. The agreements must
// be locked.
func (a *App) inBulk(ctx context.Context, q *store.Queries, agreements []int64, fn func() error) error {
	note := func(tell telling) error {
		rows, err := q.ListAgreements(ctx, store.ListAgreementsParams{Ids: agreements})
		if err != nil {
			return err
		}
		ledgers, err := loadLedgers(ctx, q, rows)
		if err != nil {
			return err
		}
		return a.noteAll(ctx, q, ledgers, tell)
	}
	if len(agreements) == 0 {
		return fn()
	}
	if err := note(tellAll); err != nil { // what time did before this
		return err
	}
	if err := fn(); err != nil {
		return err
	}
	return note(tellNow)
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
	faults, err := a.lookFor(ctx, nil)
	return errors.Join(append(faults, err)...)
}

// catchUp notes every threshold that the given clients have passed so far, or
// all of them if none are given, as things stand. Call it before a change that
// lets alerts out, so that those from before it stay out. An agreement that
// cannot be worked out has no alerts to let out, and does not stop the change.
func (a *App) catchUp(ctx context.Context, clients ...int64) error {
	return safely(ctx, func(ctx context.Context) error {
		faults, err := a.lookFor(ctx, clients)
		for _, fault := range faults {
			a.log.Error("alerts not checked", "error", fault)
		}
		return err
	})
}

// lookFor brings the alerts of some clients' agreements up to date, or of all
// if clients is nil. A fault with one does not keep the others waiting, and
// comes back apart from what stopped all of them.
func (a *App) lookFor(ctx context.Context, ids []int64) (faults []error, err error) {
	s, err := a.q.GetEmailSettings(ctx)
	if err != nil {
		return nil, err
	}
	clients, err := a.q.ListClients(ctx, ids)
	if err != nil {
		return nil, err
	}
	portalOf, err := a.portals(ctx, a.q)
	if err != nil {
		return nil, err
	}
	ways := map[int64]alertWay{}
	for _, c := range clients {
		p, err := portalOf(c)
		if err != nil {
			return nil, err
		}
		ways[c.ID] = a.alertWay(s, c, p)
	}
	ledgers, err := a.ledgers(ctx, ids)
	if err != nil {
		return nil, err
	}
	if err := a.withDays(ctx, a.q, ledgers); err != nil {
		return nil, err
	}
	known, err := alertsOf(ctx, a.q, ledgers)
	if err != nil {
		return nil, err
	}
	for _, l := range ledgers {
		err := safely(ctx, func(ctx context.Context) error {
			tell := tellAll
			if !l.row.AlertsReady {
				tell = tellNone
			}
			p, err := a.planAlerts(l, known[l.row.ID], ways[l.row.ClientID], tell)
			if err != nil || p.empty() && l.row.AlertsReady {
				return err
			}
			// Again, now that nobody can change it.
			return a.changeAgreement(ctx, l.row.ID, func(q *store.Queries, l *ledger) error { return a.noteAlerts(ctx, q, l, tellAll) })
		})
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			faults = append(faults, fmt.Errorf("alerts for agreement %d: %w", l.row.ID, err))
		}
	}
	return faults, nil
}

func alertsOf(ctx context.Context, q *store.Queries, ledgers []*ledger) (map[int64][]store.ListAlertsRow, error) {
	ids, out := []int64{}, map[int64][]store.ListAlertsRow{}
	for _, l := range ledgers {
		ids = append(ids, l.row.ID)
	}
	rows, err := q.ListAlerts(ctx, ids)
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
	if err := a.withDays(ctx, a.q, []*ledger{l}); err != nil {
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
	known, err := alertsOf(ctx, a.q, all)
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
