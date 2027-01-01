package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/morganzwest/hoursettle/internal/billing"
	"github.com/morganzwest/hoursettle/internal/store"
)

// Kinds of agreement. All but Fixed and Prepaid are settings of the same
// calculation, month by month.
const (
	PayAsYouGo = "payg"
	Retainer   = "retainer"
	Monthly    = "monthly"
	Rollover   = "rollover"
	Averaged   = "averaged"
	Fixed      = "fixed"
	Prepaid    = "prepaid"
)

// Terms are an agreement's figures from a date onwards.
type Terms struct {
	From        billing.Date    `json:"from"`
	MonthlyFee  billing.Pence   `json:"monthlyFeePence"`
	Allowance   billing.Minutes `json:"allowanceMinutes"`
	OverageRate billing.Pence   `json:"overageRatePence"`
}

// AgreementInput describes a new agreement. Settings that do not apply to its
// kind are ignored.
type AgreementInput struct {
	ClientID     int64            `json:"clientId"`
	Name         string           `json:"name"`
	Kind         string           `json:"kind"`
	Start        billing.Date     `json:"start"`
	End          *billing.Date    `json:"end"`
	WindowMonths int32            `json:"windowMonths"`
	BillOverage  bool             `json:"billOverage"`
	CarryUnused  bool             `json:"carryUnused"`
	CarryCap     *billing.Minutes `json:"carryCapMinutes"`
	Terms        Terms            `json:"terms"`
	FixedFee     billing.Pence    `json:"fixedFeePence"`
	Estimate     *billing.Minutes `json:"estimateMinutes"`

	// Block is the first one, of prepaid hours.
	Block *TopUpInput `json:"block"`
	// Replaces is an agreement that ends the day before this one starts, and
	// hands over its projects.
	Replaces *int64 `json:"replaces"`
	// InvoicedFrom is the first month to invoice, if the ones before it were
	// invoiced somewhere else.
	InvoicedFrom *billing.Month `json:"invoicedFrom"`
}

// Limits on what can be entered. They are far beyond any real agreement, and
// keep sums within what can be stored.
const (
	earliestYear = 2000
	latestYear   = 2100
	mostMinutes  = 100_000 * 60
	mostPence    = 10_000_000_00
)

var errTooLarge = invalid("Those figures are too large.")

func tooLarge(pence []*billing.Pence, minutes []*billing.Minutes) bool {
	return slices.ContainsFunc(pence, func(p *billing.Pence) bool { return p != nil && *p > mostPence }) ||
		slices.ContainsFunc(minutes, func(m *billing.Minutes) bool { return m != nil && *m > mostMinutes })
}

// hasMonths reports whether a kind of agreement is settled month by month.
func hasMonths(kind string) bool { return kind != Fixed && kind != Prepaid }

// normalise applies what each kind of agreement implies.
func (in *AgreementInput) normalise() error {
	if err := text(&in.Name, "a name for the agreement", 100); err != nil {
		return err
	}
	if in.Start == (billing.Date{}) {
		return invalid("Choose a start date.")
	}
	if in.Start.Year < earliestYear {
		return invalid("Check the start date. It is before %d.", earliestYear)
	}
	if in.Start.Year > latestYear {
		return invalid("Check the start date. It is after %d.", latestYear)
	}
	if tooLarge([]*billing.Pence{&in.FixedFee, &in.Terms.MonthlyFee, &in.Terms.OverageRate}, []*billing.Minutes{&in.Terms.Allowance, in.CarryCap, in.Estimate}) {
		return errTooLarge
	}
	if in.Kind != Averaged {
		in.WindowMonths = 1
	}
	if in.Kind != Rollover && in.Kind != Averaged {
		in.CarryUnused = false
	}
	if in.Kind == Rollover {
		in.CarryUnused = true
	}
	if !in.CarryUnused {
		in.CarryCap = nil
	}
	in.Terms.From = in.Start
	normaliseTerms(in.Kind, &in.Terms)
	if !hasMonths(in.Kind) {
		in.InvoicedFrom = nil
	}
	var err error
	if in.InvoicedFrom, err = invoicedFrom(in.InvoicedFrom, in.Start); err != nil {
		return err
	}

	switch in.Kind {
	case PayAsYouGo:
		in.BillOverage = true
	case Retainer, Fixed, Prepaid:
		in.BillOverage = false
	case Averaged:
		if in.WindowMonths < 2 || in.WindowMonths > 12 {
			return invalid("Average over 2 to 12 months.")
		}
	case Monthly, Rollover:
	default:
		return invalid("Choose a type of agreement.")
	}
	if in.Kind == Fixed {
		if in.FixedFee <= 0 {
			return invalid("Enter the fixed price.")
		}
		if in.Estimate != nil && *in.Estimate < 0 {
			return invalid("The estimate cannot be negative.")
		}
	}
	return nil
}

// invoicedFrom checks the first month to invoice. It is nil if that is the
// first month there is. It can be after the end, if none of it is invoiced here.
func invoicedFrom(m *billing.Month, start billing.Date) (*billing.Month, error) {
	switch {
	case m == nil || !m.After(start.In()):
		return nil, nil
	case m.Year > latestYear:
		return nil, invalid("Check the first month to invoice. It is after %d.", latestYear)
	}
	return m, nil
}

func monthTime(m *billing.Month) *time.Time {
	if m == nil {
		return nil
	}
	return new(m.First().Time())
}

// SetInvoicedFrom says which month is the first to invoice here, for an
// agreement that nothing has been closed for yet.
func (a *App) SetInvoicedFrom(ctx context.Context, id int64, m *billing.Month) error {
	return a.tx(ctx, func(q *store.Queries) error {
		others, err := lockWithOld(ctx, q, id)
		if err != nil {
			return err
		}
		l, err := loadLedger(ctx, q, id)
		if err != nil {
			return missing(err, "agreement")
		}
		if err := a.quietly(ctx, q, l, func() error { return a.setInvoicedFrom(ctx, q, l, m) }); err != nil {
			return err
		}
		return a.takeOver(ctx, q, others)
	})
}

// lockWithOld locks an agreement, and any others that could take over the time
// that it has because that was imported as already billed. It returns those.
func lockWithOld(ctx context.Context, q *store.Queries, id int64) ([]int64, error) {
	projects, err := q.ShareProjectsOfBilled(ctx, id)
	if err != nil {
		return nil, err
	}
	ids := map[int64]bool{id: true}
	for _, p := range projects {
		if p.AgreementID != nil {
			ids[*p.AgreementID] = true
		}
	}
	list, err := withReplaced(ctx, q, ids)
	if err != nil {
		return nil, err
	}
	if _, err := q.LockAgreements(ctx, list); err != nil {
		return nil, err
	}
	return slices.DeleteFunc(list, func(other int64) bool { return other == id }), nil
}

// takeOver lets agreements that are locked have time that counts nowhere now.
func (a *App) takeOver(ctx context.Context, q *store.Queries, ids []int64) error {
	for _, id := range ids {
		moved, err := a.placeOld(ctx, q, id)
		if err != nil || moved == "" {
			if err != nil {
				return err
			}
			continue
		}
		l, err := loadLedger(ctx, q, id)
		if err != nil {
			return err
		}
		if err := a.record(ctx, q, AreaBilling, "Changed the hours of %s%s", l, moved); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) setInvoicedFrom(ctx context.Context, q *store.Queries, l *ledger, m *billing.Month) error {
	id := l.row.ID
	if !hasMonths(l.row.Kind) {
		return invalid("This type of agreement is not invoiced by the month.")
	}
	if l.lastClosed != nil {
		return conflict("%s is closed. Reopen every closed month before you change this.", formatMonth(*l.lastClosed))
	}
	m, err := invoicedFrom(m, billing.DateOf(l.row.StartDate))
	if err != nil {
		return err
	}
	if err := q.SetInvoicedFrom(ctx, store.SetInvoicedFromParams{ID: id, InvoicedFrom: monthTime(m)}); err != nil {
		return err
	}
	l.row.InvoicedFrom = monthTime(m)
	if err := q.PutTimeBack(ctx, store.PutTimeBackParams{AgreementID: id, InvoicedFrom: l.nextToClose().First().Time()}); err != nil {
		return err
	}
	moved, err := l.placeBilled(ctx, q)
	if err != nil {
		return err
	}
	if err := a.record(ctx, q, AreaBilling, "Set %s as the first month to invoice for %s%s", formatMonth(l.nextToClose()), l, moved); err != nil {
		return err
	}
	// There is nothing left to agree about a period that is not charged here.
	if r := l.waiting(); r != nil && l.agreement().Elsewhere(monthOf(r.LastMonth)) {
		return a.withdraw(ctx, q, l, *r) // last, as it changes emails
	}
	return nil
}

// placeBilled makes time that was imported as already billed count, if it is
// from a month that was invoiced elsewhere, and not if it is from any other. It
// returns what that changed, to put after what caused it. Call it whenever a
// project gets an agreement, or an agreement other months. Once a month has been
// closed, it waits until that is reopened.
func (l *ledger) placeBilled(ctx context.Context, q *store.Queries) (string, error) {
	if !hasMonths(l.row.Kind) || l.lastClosed != nil {
		return "", nil
	}
	n, err := q.PlaceBilledTime(ctx, store.PlaceBilledTimeParams{
		ID: l.row.ID, InvoicedFrom: l.nextToClose().First().Time(), FirstDay: l.row.StartDate, LastDay: l.row.EndDate,
	})
	switch {
	case n.Added > 0:
		return fmt.Sprintf(", and counted %s that had been imported as already billed", formatMinutes(billing.Minutes(n.Added))), err
	case n.Removed > 0:
		return fmt.Sprintf(", and left out %s that had been imported as already billed", formatMinutes(billing.Minutes(n.Removed))), err
	}
	return "", err
}

// placeOld is placeBilled for an agreement that is locked, but not loaded.
func (a *App) placeOld(ctx context.Context, q *store.Queries, id int64) (moved string, err error) {
	l, err := loadLedger(ctx, q, id)
	if err != nil {
		return "", err
	}
	err = a.quietly(ctx, q, l, func() error {
		moved, err = l.placeBilled(ctx, q)
		return err
	})
	return moved, err
}

func normaliseTerms(kind string, t *Terms) {
	switch kind {
	case PayAsYouGo:
		t.MonthlyFee, t.Allowance = 0, 0
	case Retainer:
		t.Allowance, t.OverageRate = 0, 0
	case Fixed, Prepaid:
		*t = Terms{From: t.From}
	}
}

// CreateAgreement adds an agreement to a client.
func (a *App) CreateAgreement(ctx context.Context, in AgreementInput) (int64, error) {
	var id int64
	err := a.tx(ctx, func(q *store.Queries) error {
		var err error
		id, err = a.createAgreement(ctx, q, in)
		return err
	})
	return id, err
}

func (a *App) createAgreement(ctx context.Context, q *store.Queries, in AgreementInput) (int64, error) {
	if err := in.normalise(); err != nil {
		return 0, err
	}
	p := store.CreateAgreementParams{
		ClientID: in.ClientID, Name: in.Name, Kind: in.Kind,
		StartDate: in.Start.Time(), EndDate: timePtr(in.End), WindowMonths: in.WindowMonths,
		BillOverage: in.BillOverage, CarryUnused: in.CarryUnused, CarryCapMinutes: (*int64)(in.CarryCap), ReplacesID: in.Replaces,
		InvoicedFrom: monthTime(in.InvoicedFrom),
	}
	if in.Kind == Fixed {
		p.FixedFeePence, p.EstimateMinutes = (*int64)(&in.FixedFee), (*int64)(in.Estimate)
	}
	check := ledger{row: store.Agreement{
		Kind: p.Kind, StartDate: p.StartDate, EndDate: p.EndDate, WindowMonths: p.WindowMonths,
		BillOverage: p.BillOverage, CarryUnused: p.CarryUnused, CarryCapMinutes: p.CarryCapMinutes,
	}, terms: []Terms{in.Terms}}
	if err := check.agreement().Validate(); err != nil {
		return 0, invalid("Check the agreement: %s.", err)
	}

	if in.Kind == Prepaid && in.Block == nil {
		return 0, invalid("Enter the hours bought.")
	}

	client, err := q.GetClient(ctx, in.ClientID)
	if err != nil {
		return 0, missing(err, "client")
	}
	if in.Replaces != nil {
		if _, err := q.LockProjectsOf(ctx, *in.Replaces); err != nil {
			return 0, err
		}
		before, err := a.endForNext(ctx, q, *in.Replaces, in)
		if err != nil {
			return 0, err
		}
		p.ReplacedEnd = before
		if p.InvoicedFrom, err = stillElsewhere(ctx, q, in, datePtr(before)); err != nil {
			return 0, err
		}
	}
	id, err := q.CreateAgreement(ctx, p)
	if err != nil {
		return 0, err
	}
	if err := q.PutTerms(ctx, termsParams(id, in.Terms)); err != nil {
		return 0, err
	}
	if err := a.record(ctx, q, AreaBilling, "Added the agreement %s, %s, from %s", client.Name, in.Name, formatDate(in.Start)); err != nil {
		return 0, err
	}
	if in.Replaces != nil {
		old, err := q.GetAgreement(ctx, *in.Replaces)
		if err != nil {
			return 0, err
		}
		n, err := a.moveProjects(ctx, q, *in.Replaces, id)
		if err != nil {
			return 0, err
		}
		moved, err := a.placeOld(ctx, q, id)
		if err != nil {
			return 0, err
		}
		if err := a.record(ctx, q, AreaBilling, "Moved %s from %s, %s to %s%s", plural(n, "project"), client.Name, old.Agreement.Name, in.Name, moved); err != nil {
			return 0, err
		}
	}
	if in.Kind != Prepaid {
		return id, nil
	}
	l, err := loadLedger(ctx, q, id)
	if err != nil {
		return 0, err
	}
	in.Block.From = in.Start
	return id, a.addBlock(ctx, q, l, *in.Block)
}

// stillElsewhere is the first month to invoice for an agreement that takes over
// from another. It is no earlier than it was, or months that were invoiced
// elsewhere would be invoiced again. If all of the old one was, up to the end it
// had already, that says nothing about the rest of its last month.
func stillElsewhere(ctx context.Context, q *store.Queries, in AgreementInput, end *billing.Date) (*time.Time, error) {
	old, err := q.GetAgreement(ctx, *in.Replaces)
	if err != nil {
		return nil, missing(err, "agreement")
	}
	if m := monthPtr(old.Agreement.InvoicedFrom); m != nil && (end == nil || !end.Before(in.Start) || *m != end.In().Add(1)) && hasMonths(in.Kind) && (in.InvoicedFrom == nil || m.After(*in.InvoicedFrom)) {
		in.InvoicedFrom = m
	}
	m, err := invoicedFrom(in.InvoicedFrom, in.Start)
	return monthTime(m), err
}

// moveProjects bills every project under another agreement.
func (a *App) moveProjects(ctx context.Context, q *store.Queries, from, to int64) (int, error) {
	ids, err := q.MoveProjects(ctx, store.MoveProjectsParams{NewID: to, OldID: from})
	if err != nil {
		return 0, err
	}
	for _, id := range ids {
		if err := a.announce(ctx, q, ProjectChanged, about{Project: &id}); err != nil {
			return 0, err
		}
	}
	return len(ids), nil
}

// endForNext ends an agreement the day before the one that replaces it. It
// returns the end date there was until then.
func (a *App) endForNext(ctx context.Context, q *store.Queries, id int64, next AgreementInput) (*time.Time, error) {
	if _, err := q.LockAgreement(ctx, id); err != nil {
		return nil, missing(err, "agreement")
	}
	l, err := loadLedger(ctx, q, id)
	if err != nil {
		return nil, err
	}
	if after, err := q.ReplacementOf(ctx, &id); err == nil {
		return nil, conflict("%s has been replaced already, by %s from %s.", l.row.Name, after.Name, formatDate(billing.DateOf(after.StartDate)))
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	last := next.Start.AddDays(-1)
	switch {
	case l.row.ClientID != next.ClientID:
		return nil, invalid("An agreement can only be replaced by one for the same client.")
	case last.Before(billing.DateOf(l.row.StartDate)):
		return nil, invalid("Start after %s, when %s did.", formatDate(billing.DateOf(l.row.StartDate)), l.row.Name)
	case l.row.EndDate != nil && !billing.DateOf(*l.row.EndDate).After(last):
		return l.row.EndDate, nil // it ends by then anyway
	}
	was := l.row.EndDate
	if hasMonths(l.row.Kind) && hasMonths(next.Kind) && l.lastClosed == nil {
		// Time that was imported as already billed goes along with its project.
		if n, err := q.FreeBilledTime(ctx, store.FreeBilledTimeParams{AgreementID: id, LastDay: last.Time(), NextLast: timePtr(next.End)}); err != nil {
			return nil, err
		} else if n > 0 {
			if l, err = loadLedger(ctx, q, id); err != nil {
				return nil, err
			}
		}
	}
	return was, a.quietly(ctx, q, l, func() error { return a.endAgreement(ctx, q, l, &last) })
}

func termsParams(id int64, t Terms) store.PutTermsParams {
	return store.PutTermsParams{
		AgreementID: id, FromDate: t.From.Time(), MonthlyFeePence: int64(t.MonthlyFee),
		AllowanceMinutes: int64(t.Allowance), OverageRatePence: int64(t.OverageRate),
	}
}

// DeleteAgreement removes an agreement that has never been used. If it took
// over from another, that one carries on as it did before.
func (a *App) DeleteAgreement(ctx context.Context, id int64) error {
	return a.tx(ctx, func(q *store.Queries) error {
		row, err := q.GetAgreement(ctx, id)
		if err != nil {
			return missing(err, "agreement")
		}
		before := row.Agreement.ReplacesID // which cannot change
		if before != nil {
			if _, err := q.LockProjectsOf(ctx, id); err != nil {
				return err
			}
		}
		others, err := lockWithOld(ctx, q, id) // and the one before it
		if err != nil {
			return err
		}
		l, err := loadLedger(ctx, q, id)
		if err != nil {
			return err
		}
		for _, b := range l.blocks {
			if b.invoice != nil && b.invoice.Status != Draft {
				message := "Its hours have been invoiced, so it stays on record and cannot be deleted. Set an end date instead."
				if before != nil {
					message = "Its hours have been invoiced, so it stays on record and cannot be deleted. To go back to the old terms, add an agreement like the one before and move the projects to it."
				}
				return conflict("%s", message)
			}
			if err := a.removeBlock(ctx, q, l, b); err != nil {
				return err
			}
		}
		// Time that came to it by itself is no reason to keep it.
		none := *l
		none.row.InvoicedFrom = nil
		if _, err := none.placeBilled(ctx, q); err != nil {
			return err
		}
		var moved int
		if before != nil {
			// The one before it cannot carry on beside the one after.
			if next, err := q.ReplacementOf(ctx, &id); err == nil {
				return conflict("%s took over from this on %s. Delete that first, if it has not been used.", next.Name, formatDate(billing.DateOf(next.StartDate)))
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if moved, err = a.moveProjects(ctx, q, id, *before); err != nil {
				return err
			}
		}
		err = q.DeleteAgreement(ctx, id)
		var pg *pgconn.PgError
		if errors.As(err, &pg) && (pg.Code == "23503" || pg.Code == "23001") {
			return conflict("This agreement has projects, time, invoices or requests for extra hours, so it cannot be deleted. Set an end date instead.")
		} else if err != nil {
			return err
		}
		if err := a.record(ctx, q, AreaBilling, "Deleted the agreement %s", l); err != nil {
			return err
		}
		if err := a.takeOver(ctx, q, others); err != nil || before == nil {
			return err
		}
		old, err := loadLedger(ctx, q, *before)
		if err != nil {
			return err
		}
		if moved > 0 {
			if err := a.record(ctx, q, AreaBilling, "Moved %s back from %s to %s", plural(moved, "project"), l, old.row.Name); err != nil {
				return err
			}
		}
		end, was := datePtr(old.row.EndDate), datePtr(l.row.ReplacedEnd)
		if end == nil || was != nil && was.Before(billing.DateOf(l.row.StartDate)) {
			return nil // it did not end for this one
		}
		if same, err := old.keepsClosed(was); err != nil {
			return err
		} else if !same {
			return conflict("%s has closed its final month. Reopen that first, so that it can carry on.", old.row.Name)
		}
		return a.quietly(ctx, q, old, func() error { return a.endAgreement(ctx, q, old, was) })
	})
}

// ledger is everything needed to work out one agreement.
type ledger struct {
	row        store.Agreement
	clientName string
	terms      []Terms
	overrides  map[billing.Month]billing.Minutes
	used       map[billing.Month]billing.Minutes
	lastClosed *billing.Month

	// For prepaid hours. Anything else has days only after withDays.
	blocks   []block
	days     []billing.Day
	requests []store.ExtraRequest // for extra hours, oldest first
}

func (l *ledger) String() string { return l.clientName + ", " + l.row.Name }

func loadLedger(ctx context.Context, q *store.Queries, id int64) (*ledger, error) {
	row, err := q.GetAgreement(ctx, id)
	if err != nil {
		return nil, missing(err, "agreement")
	}
	list, err := loadLedgers(ctx, q, []store.ListAgreementsRow{store.ListAgreementsRow(row)})
	if err != nil {
		return nil, err
	}
	return list[0], nil
}

// loadLedgers fills in several agreements at once.
func loadLedgers(ctx context.Context, q *store.Queries, rows []store.ListAgreementsRow) ([]*ledger, error) {
	out, byID, ids := []*ledger{}, map[int64]*ledger{}, []int64{}
	for _, r := range rows {
		l := &ledger{
			row: r.Agreement, clientName: r.ClientName,
			overrides: map[billing.Month]billing.Minutes{},
			used:      map[billing.Month]billing.Minutes{},
		}
		out, ids = append(out, l), append(ids, r.Agreement.ID)
		byID[r.Agreement.ID] = l
	}
	terms, err := q.ListTerms(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, t := range terms {
		l := byID[t.AgreementID]
		l.terms = append(l.terms, Terms{
			billing.DateOf(t.FromDate), billing.Pence(t.MonthlyFeePence),
			billing.Minutes(t.AllowanceMinutes), billing.Pence(t.OverageRatePence),
		})
	}
	overrides, err := q.ListOverrides(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, o := range overrides {
		byID[o.AgreementID].overrides[monthOf(o.Month)] = billing.Minutes(o.Minutes)
	}
	used, err := q.UsedByMonth(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, u := range used {
		byID[u.AgreementID].used[monthOf(u.CountsIn)] = billing.Minutes(u.Minutes)
	}
	closed, err := q.LastClosedMonths(ctx, ids)
	for _, c := range closed {
		m := monthOf(c.Month)
		byID[c.AgreementID].lastClosed = &m
	}
	if err != nil {
		return nil, err
	}
	requests, err := q.ListExtraRequests(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, r := range requests {
		byID[r.AgreementID].requests = append(byID[r.AgreementID].requests, r)
	}
	return out, loadBlocks(ctx, q, out)
}

// agreement puts the stored settings into the form the calculation uses.
func (l *ledger) agreement() billing.Agreement {
	b := billing.Agreement{
		Start: billing.DateOf(l.row.StartDate), End: datePtr(l.row.EndDate),
		Unlimited:    l.row.Kind == Retainer || !hasMonths(l.row.Kind),
		WindowMonths: int(l.row.WindowMonths), Overage: billing.AbsorbOverage,
		CarryCap: (*billing.Minutes)(l.row.CarryCapMinutes), AllowanceOverrides: l.overrides,
		Extras: l.extras(), InvoicedFrom: monthPtr(l.row.InvoicedFrom),
	}
	if l.row.BillOverage {
		b.Overage = billing.BillOverage
	}
	if l.row.CarryUnused {
		b.Unused = billing.CarryUnused
	}
	for _, t := range l.terms {
		b.Terms = append(b.Terms, billing.Terms(t))
	}
	return b
}

func (l *ledger) settle(through billing.Month) ([]billing.Window, error) {
	return billing.Settle(l.agreement(), l.used, through)
}

func (l *ledger) closed(m billing.Month) bool {
	return l.lastClosed != nil && !m.After(*l.lastClosed)
}

// firstOpen is the earliest month that has not been closed.
func (l *ledger) firstOpen() billing.Month {
	if l.lastClosed != nil {
		return l.lastClosed.Add(1)
	}
	return monthOf(l.row.StartDate)
}

// nextToClose is the month to close next. Those that were invoiced elsewhere
// are closed with the first one that was not.
func (l *ledger) nextToClose() billing.Month {
	next := l.firstOpen()
	if from := monthPtr(l.row.InvoicedFrom); from != nil && from.After(next) {
		return *from
	}
	return next
}

// settlesFrom is the first month that a close decides anything about. That is
// the month being closed, unless ones that were invoiced elsewhere go with it.
func (l *ledger) settlesFrom(w billing.Window) billing.Month {
	first := l.firstOpen()
	if !l.row.CarryUnused && w.First.After(first) {
		return w.First // the periods before it make no difference
	}
	return first
}

// changeAgreement locks an agreement so its time and months stay still, then
// runs fn.
func (a *App) changeAgreement(ctx context.Context, id int64, fn func(*store.Queries, *ledger) error) error {
	return a.tx(ctx, func(q *store.Queries) error {
		if _, err := q.LockAgreement(ctx, id); err != nil {
			return missing(err, "agreement")
		}
		l, err := loadLedger(ctx, q, id)
		if err != nil {
			return err
		}
		return fn(q, l)
	})
}

// ChangeTerms sets new figures from a date onwards. Seen is every set of terms
// on the page that they were entered on, or nil to go ahead whatever they are
// now.
func (a *App) ChangeTerms(ctx context.Context, id int64, t Terms, seen []Terms) error {
	if t.MonthlyFee < 0 || t.Allowance < 0 || t.OverageRate < 0 {
		return invalid("Fees, hours and rates cannot be negative.")
	}
	if tooLarge([]*billing.Pence{&t.MonthlyFee, &t.OverageRate}, []*billing.Minutes{&t.Allowance}) {
		return errTooLarge
	}
	return a.changeHours(ctx, id, func(q *store.Queries, l *ledger) error {
		switch {
		case !hasMonths(l.row.Kind):
			return invalid("This type of agreement has no monthly terms.")
		case t.From.Before(billing.DateOf(l.row.StartDate)):
			return invalid("New terms cannot begin before the agreement does.")
		case l.row.EndDate != nil && t.From.After(billing.DateOf(*l.row.EndDate)):
			return invalid("New terms cannot begin after the agreement ends.")
		case l.closed(t.From.In()):
			return conflict("%s is closed. New terms can begin from 1 %s.", formatMonth(t.From.In()), formatMonth(l.firstOpen()))
		case seen != nil && !slices.Equal(seen, l.terms):
			return conflict("The terms have changed since you opened this. Check the figures, then save again.")
		}
		normaliseTerms(l.row.Kind, &t)
		if err := q.PutTerms(ctx, termsParams(id, t)); err != nil {
			return err
		}
		var parts []string
		if l.row.Kind != PayAsYouGo {
			parts = append(parts, formatPence(t.MonthlyFee)+" a month")
		}
		if l.row.Kind != PayAsYouGo && l.row.Kind != Retainer {
			parts = append(parts, formatMinutes(t.Allowance))
		}
		if l.row.Kind != Retainer {
			parts = append(parts, formatPence(t.OverageRate)+" an hour")
		}
		return a.record(ctx, q, AreaBilling, "Set new terms for %s from %s: %s", l, formatDate(t.From), joinWords(parts))
	})
}

// OverrideAllowance replaces one month's allowance, or restores the calculated
// one if minutes is nil.
func (a *App) OverrideAllowance(ctx context.Context, id int64, m billing.Month, minutes *billing.Minutes) error {
	if minutes != nil && *minutes < 0 {
		return invalid("The allowance cannot be negative.")
	}
	if tooLarge(nil, []*billing.Minutes{minutes}) {
		return errTooLarge
	}
	return a.changeHours(ctx, id, func(q *store.Queries, l *ledger) error {
		switch {
		case l.agreement().Unlimited || l.row.Kind == PayAsYouGo:
			return invalid("This type of agreement has no allowance.")
		case !l.agreement().Covers(m):
			return invalid("The agreement does not cover %s.", formatMonth(m))
		case l.closed(m):
			return conflict("%s is closed.", formatMonth(m))
		}
		month := m.First().Time()
		if minutes == nil {
			if err := q.DeleteOverride(ctx, store.DeleteOverrideParams{AgreementID: id, Month: month}); err != nil {
				return err
			}
			return a.record(ctx, q, AreaBilling, "Restored the usual hours for %s in %s", l, formatMonth(m))
		}
		if err := q.PutOverride(ctx, store.PutOverrideParams{AgreementID: id, Month: month, Minutes: int64(*minutes)}); err != nil {
			return err
		}
		return a.record(ctx, q, AreaBilling, "Set the hours for %s in %s to %s", l, formatMonth(m), formatMinutes(*minutes))
	})
}

// EndAgreement sets the last day covered, or makes it open-ended if end is nil.
func (a *App) EndAgreement(ctx context.Context, id int64, end *billing.Date) error {
	return a.changeHours(ctx, id, func(q *store.Queries, l *ledger) error { return a.endAgreement(ctx, q, l, end) })
}

// Ending is what an agreement settled by the month comes to if it ends on a
// date, with the time there is so far.
type Ending struct {
	Billed   billing.Minutes `json:"billedMinutes"`
	Amount   billing.Pence   `json:"amountPence"`
	Absorbed billing.Minutes `json:"absorbedMinutes"` // over, and not billed
	Expired  billing.Minutes `json:"expiredMinutes"`  // unused
}

// Ending works out what would be settled last if an agreement ended on a date.
func (a *App) Ending(ctx context.Context, id int64, on billing.Date) (Ending, error) {
	l, err := loadLedger(ctx, a.q, id)
	if err != nil {
		return Ending{}, err
	}
	if !hasMonths(l.row.Kind) || on.Before(billing.DateOf(l.row.StartDate)) || on.Year > latestYear {
		return Ending{}, invalid("It cannot end then.")
	}
	last, err := a.q.LastWorkedOn(ctx, &id)
	if err == nil && billing.DateOf(last).After(on) {
		return Ending{}, loggedAfter(billing.DateOf(last))
	} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return Ending{}, err
	}
	// What was logged late counts in the last month, as endAgreement has it.
	if late := l.takeLate(on.In()); late > 0 {
		if l.closed(on.In()) {
			return Ending{}, lateAfterClosed(on.In(), late)
		}
		l.used[on.In()] += late
	}
	l.row.EndDate = timePtr(&on)
	windows, err := l.settle(on.In())
	if err != nil {
		return Ending{}, err
	}
	w := windows[len(windows)-1]
	return Ending{w.Billed, w.Amount, w.Absorbed, w.Expired + w.CarriedOut}, nil
}

// takeLate leaves out the time that counts after a month, and returns how much
// there was.
func (l *ledger) takeLate(after billing.Month) (late billing.Minutes) {
	maps.DeleteFunc(l.used, func(m billing.Month, minutes billing.Minutes) bool {
		if m.After(after) {
			late += minutes
			return true
		}
		return false
	})
	return late
}

func loggedAfter(last billing.Date) error {
	return conflict("Time has been logged up to %s. Move it, or choose a later date.", formatDate(last))
}

// lateAfterClosed is for time that would have to count in a month that has
// been settled without it.
func lateAfterClosed(m billing.Month, late billing.Minutes) error {
	return conflict("%s of work was logged after %s was closed. Reopen it, or choose a later date.", formatMinutes(late), formatMonth(m))
}

// Replacement is the agreement that took over from another.
type Replacement struct {
	ID    int64        `json:"id"`
	Name  string       `json:"name"`
	Start billing.Date `json:"start"`
}

func (a *App) replacement(ctx context.Context, id int64) (*Replacement, error) {
	return a.replacementIn(ctx, a.q, id)
}

func (a *App) replacementIn(ctx context.Context, q *store.Queries, id int64) (*Replacement, error) {
	next, err := q.ReplacementOf(ctx, &id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	return &Replacement{next.ID, next.Name, billing.DateOf(next.StartDate)}, nil
}

func (a *App) endAgreement(ctx context.Context, q *store.Queries, l *ledger, end *billing.Date) error {
	if l.row.EndDate != nil && l.closed(monthOf(*l.row.EndDate)) {
		if same, err := l.keepsClosed(end); err != nil {
			return err
		} else if !same {
			return conflict("The final month is closed. Reopen it before changing the end date.")
		}
	}
	next, err := q.ReplacementOf(ctx, &l.row.ID)
	if err == nil {
		if from := billing.DateOf(next.StartDate); end == nil || !end.Before(from) {
			return conflict("%s takes over on %s, so this has to end before then. Unless that one has been used or invoiced, deleting it lets this carry on.", next.Name, formatDate(from))
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if end != nil {
		if end.Before(billing.DateOf(l.row.StartDate)) {
			return invalid("The agreement cannot end before it starts.")
		}
		if l.closed(end.In()) {
			if same, err := l.keepsClosed(end); err != nil {
				return err
			} else if !same {
				return conflict("%s is closed. Reopen it, or choose a later date.", formatMonth(end.In()))
			}
		}
		last, err := q.LastWorkedOn(ctx, &l.row.ID)
		if err == nil && billing.DateOf(last).After(*end) {
			return loggedAfter(billing.DateOf(last))
		} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if l.closed(end.In()) {
			then := ledger{used: maps.Clone(l.used)}
			if late := then.takeLate(end.In()); late > 0 {
				return lateAfterClosed(end.In(), late)
			}
		}
		for _, b := range l.blocks {
			if b.counts() && b.From.After(*end) {
				return conflict("There is a top-up from %s. Remove or void it, or choose a later date.", formatDate(b.From))
			}
		}
	}
	if err := q.SetAgreementEnd(ctx, store.SetAgreementEndParams{ID: l.row.ID, EndDate: timePtr(end)}); err != nil {
		return err
	}
	if end != nil {
		// Time that was logged late, while a month since opened again was
		// closed, counts in a later one. There may be none now.
		if err := q.PullTimeBack(ctx, store.PullTimeBackParams{AgreementID: &l.row.ID, LastMonth: end.In().First().Time()}); err != nil {
			return err
		}
	}
	if err := a.renameTopUps(ctx, q, l, end); err != nil {
		return err
	}
	if err := a.endWhileWaiting(ctx, q, l, end); err != nil {
		return err
	}
	then := *l
	then.row.EndDate = timePtr(end)
	moved, err := then.placeBilled(ctx, q) // it may cover more days
	if err != nil {
		return err
	}
	if end == nil {
		return a.record(ctx, q, AreaBilling, "Removed the end date of %s%s", l, moved)
	}
	return a.record(ctx, q, AreaBilling, "Set %s to end on %s%s", l, formatDate(*end), moved)
}

// keepsClosed reports whether another end date leaves every closed month as it
// was settled, as when an agreement ends with the last of them.
func (l *ledger) keepsClosed(end *billing.Date) (bool, error) {
	if l.lastClosed == nil {
		return true, nil
	}
	if end != nil && end.Before(l.lastClosed.Last()) {
		return false, nil
	}
	then := *l
	then.used = maps.Clone(l.used)
	then.takeLate(*l.lastClosed)
	was, err := then.settle(*l.lastClosed)
	if err != nil {
		return false, err
	}
	then.row.EndDate = timePtr(end)
	now, err := then.settle(*l.lastClosed)
	return reflect.DeepEqual(was, now), err
}

// endWhileWaiting withdraws a request for extra hours if another end date means
// that its period is not the one the client was asked about.
func (a *App) endWhileWaiting(ctx context.Context, q *store.Queries, l *ledger, end *billing.Date) error {
	request := l.waiting()
	if request == nil {
		return nil
	}
	asked, _, err := l.wholeWindow(monthOf(request.FirstMonth))
	if err != nil {
		return err
	}
	then := *l
	then.row.EndDate = timePtr(end)
	now, ok, err := then.wholeWindow(monthOf(request.FirstMonth))
	if err != nil {
		return err
	}
	cut := l.row.EndDate == nil || end != nil && end.Before(billing.DateOf(*l.row.EndDate))
	if short := cut && end != nil && end.Before(now.Last.Last()); ok && !short && now.Last == asked.Last {
		return nil
	}
	return a.withdraw(ctx, q, l, *request)
}

// MonthView is one month's figures.
type MonthView struct {
	Month    billing.Month   `json:"month"`
	Closed   bool            `json:"closed"`
	Fee      billing.Pence   `json:"feePence"`
	Allowed  billing.Minutes `json:"allowedMinutes"`
	Used     billing.Minutes `json:"usedMinutes"`
	Variance billing.Minutes `json:"varianceMinutes"`
	Balance  billing.Minutes `json:"balanceMinutes"`
	// Elsewhere means it was not invoiced here, but before.
	Elsewhere bool `json:"elsewhere,omitempty"`
}

// WindowView is a run of months settled together.
type WindowView struct {
	First        billing.Month   `json:"first"`
	Last         billing.Month   `json:"last"`
	Months       []MonthView     `json:"months"`
	Settled      bool            `json:"settled"`
	CarriedIn    billing.Minutes `json:"carriedInMinutes"`
	Balance      billing.Minutes `json:"balanceMinutes"`
	Billed       billing.Minutes `json:"billedMinutes"` // before any waiver
	Waived       billing.Minutes `json:"waivedMinutes"`
	WaivedReason string          `json:"waivedReason"`
	Rate         billing.Pence   `json:"ratePence"`
	Amount       billing.Pence   `json:"amountPence"` // after any waiver
	Absorbed     billing.Minutes `json:"absorbedMinutes"`
	Expired      billing.Minutes `json:"expiredMinutes"`
	CarriedOut   billing.Minutes `json:"carriedOutMinutes"`
	// Parts are the prices behind Amount: agreed extra hours, then the rest.
	Parts    []PartView      `json:"parts"`
	Included billing.Minutes `json:"includedMinutes"` // so far, with anything carried in
	Extra    billing.Minutes `json:"extraMinutes"`    // agreed for this window
	CanAsk   bool            `json:"canAsk"`          // for extra hours
}

// PartView is some of the hours billed, at one price.
type PartView struct {
	Minutes billing.Minutes `json:"minutes"`
	Rate    billing.Pence   `json:"ratePence"`
	Amount  billing.Pence   `json:"amountPence"`
	Agreed  bool            `json:"agreed"`
}

func viewParts(parts []billing.Part) []PartView {
	out := []PartView{}
	for _, p := range parts {
		out = append(out, PartView(p))
	}
	return out
}

// waive shows a window as it was closed.
func (v *WindowView) waive(w billing.Window, s store.Settlement) {
	v.Waived, v.WaivedReason, v.Amount = billing.Minutes(s.WaivedMinutes), s.WaivedReason, billing.Pence(s.AmountPence)
	v.Parts = viewParts(w.Split(v.Waived))
}

func (l *ledger) view(w billing.Window) WindowView {
	v := WindowView{
		First: w.First, Last: w.Last, Settled: w.Settled, CarriedIn: w.CarriedIn, Balance: w.Balance,
		Billed: w.Billed, Rate: w.Rate, Amount: w.Amount, Absorbed: w.Absorbed,
		Expired: w.Expired, CarriedOut: w.CarriedOut, Months: []MonthView{},
		Parts: viewParts(w.Split(0)), Included: w.Included(), Extra: l.agreedExtra(w), CanAsk: l.canAsk(w),
	}
	for _, m := range w.Months {
		v.Months = append(v.Months, MonthView{m.Month, l.closed(m.Month), m.Fee, m.Allowed, m.Used, m.Variance, m.Balance, l.agreement().Elsewhere(m.Month)})
	}
	return v
}

// AgreementSummary is an agreement's settings.
type AgreementSummary struct {
	ID           int64            `json:"id"`
	ClientID     int64            `json:"clientId"`
	ClientName   string           `json:"clientName"`
	Name         string           `json:"name"`
	Kind         string           `json:"kind"`
	Start        billing.Date     `json:"start"`
	End          *billing.Date    `json:"end"`
	WindowMonths int32            `json:"windowMonths"`
	BillOverage  bool             `json:"billOverage"`
	CarryUnused  bool             `json:"carryUnused"`
	CarryCap     *billing.Minutes `json:"carryCapMinutes"`
	FixedFee     *billing.Pence   `json:"fixedFeePence"`
	Estimate     *billing.Minutes `json:"estimateMinutes"`
	Terms        []Terms          `json:"terms"`
	// InvoicedFrom is the first month invoiced here, if not the first there is.
	InvoicedFrom *billing.Month `json:"invoicedFrom,omitempty"`
	// Succeeded is whether another has taken over from it. Only in the list.
	Succeeded bool `json:"succeeded,omitempty"`
}

func (l *ledger) summary() AgreementSummary {
	r := l.row
	return AgreementSummary{
		ID: r.ID, ClientID: r.ClientID, ClientName: l.clientName, Name: r.Name, Kind: r.Kind,
		Start: billing.DateOf(r.StartDate), End: datePtr(r.EndDate), WindowMonths: r.WindowMonths,
		BillOverage: r.BillOverage, CarryUnused: r.CarryUnused, CarryCap: (*billing.Minutes)(r.CarryCapMinutes),
		FixedFee: (*billing.Pence)(r.FixedFeePence), Estimate: (*billing.Minutes)(r.EstimateMinutes), Terms: l.terms,
		InvoicedFrom: monthPtr(l.row.InvoicedFrom),
	}
}

// AgreementDetail is an agreement with its full history.
type AgreementDetail struct {
	AgreementSummary
	FirstOpen billing.Month                     `json:"firstOpen"`
	CanReopen bool                              `json:"canReopen"`
	Used      billing.Minutes                   `json:"usedMinutes"`
	Overrides map[billing.Month]billing.Minutes `json:"overrides"`
	Windows   []WindowView                      `json:"windows"` // newest first
	Invoice   *InvoiceRef                       `json:"invoice"` // for a fixed price
	Balance   *Standing                         `json:"balance"` // null if there is nothing to run out of
	Prepaid   *PrepaidDetail                    `json:"prepaid,omitempty"`
	Replaces  string                            `json:"replaces,omitempty"` // the name of the one it took over from
	Replaced  *Replacement                      `json:"replacedBy,omitempty"`
	Requests  []ExtraRequest                    `json:"requests"` // for extra hours, newest first
}

// Agreements lists every agreement's settings.
func (a *App) Agreements(ctx context.Context) ([]AgreementSummary, error) {
	ledgers, err := a.ledgers(ctx, nil)
	after, out := succeeded(ledgers), []AgreementSummary{}
	for _, l := range ledgers {
		s := l.summary()
		s.Succeeded = after[s.ID]
		out = append(out, s)
	}
	return out, err
}

// succeeded returns the agreements that another of them took over from.
func succeeded(ledgers []*ledger) map[int64]bool {
	out := map[int64]bool{}
	for _, l := range ledgers {
		if l.row.ReplacesID != nil {
			out[*l.row.ReplacesID] = true
		}
	}
	return out
}

// ledgers loads every agreement with the given clients, or with any client if
// clients is nil.
func (a *App) ledgers(ctx context.Context, clients []int64) ([]*ledger, error) {
	rows, err := a.q.ListAgreements(ctx, store.ListAgreementsParams{ClientIds: clients})
	if err != nil {
		return nil, err
	}
	return loadLedgers(ctx, a.q, rows)
}

// moneyLedger loads an agreement for someone who may see its client's money.
// Nobody else learns that it exists, not even from how long this takes.
func (a *App) moneyLedger(ctx context.Context, u User, id int64) (*ledger, error) {
	r, err := a.reach(ctx, u)
	if err != nil {
		return nil, err
	}
	row, err := a.q.GetAgreement(ctx, id)
	if err != nil {
		return nil, missing(err, "agreement")
	} else if !r.seesMoney(row.Agreement.ClientID) {
		return nil, missing(pgx.ErrNoRows, "agreement")
	}
	return loadLedger(ctx, a.q, id)
}

// Agreement returns one agreement and its history up to this month, to anyone
// who may see its client's money.
func (a *App) Agreement(ctx context.Context, u User, id int64) (AgreementDetail, error) {
	l, err := a.moneyLedger(ctx, u, id)
	if err != nil {
		return AgreementDetail{}, err
	}
	d := AgreementDetail{
		AgreementSummary: l.summary(), FirstOpen: l.firstOpen(), CanReopen: l.lastClosed != nil,
		Overrides: l.overrides, Windows: []WindowView{}, Requests: []ExtraRequest{},
	}
	if d.Requests, err = a.toExtraRequests(ctx, l.row.ClientID, l.requests); err != nil {
		return d, err
	}
	slices.Reverse(d.Requests)
	for _, m := range l.used {
		d.Used += m
	}
	if l.row.ReplacesID != nil {
		old, err := a.q.GetAgreement(ctx, *l.row.ReplacesID)
		if err != nil {
			return d, err
		}
		d.Replaces = old.Agreement.Name
	}
	if d.Replaced, err = a.replacement(ctx, id); err != nil {
		return d, err
	}
	if err := a.withDays(ctx, a.q, []*ledger{l}); err != nil {
		return d, err
	}
	if d.Balance, err = l.standing(a.today(), true); err != nil {
		return d, err
	}
	switch l.row.Kind {
	case Fixed:
		d.Invoice, err = a.liveInvoice(ctx, a.q, id, nil)
		return d, err
	case Prepaid:
		d.Prepaid = l.prepaidDetail(a.today())
		if d.Balance == nil {
			// Its own page shows how it ended, or is about to begin.
			d.Balance = &Standing{Balance: l.emptyBalance()}
			l.prepaidBalance(&d.Balance.Balance, a.today())
		}
		return d, nil
	}
	windows, err := l.settle(a.today().In())
	if err != nil {
		return d, err
	}
	settlements, err := a.q.ListSettlements(ctx, id)
	if err != nil {
		return d, err
	}
	for _, w := range windows {
		v := l.view(w)
		for _, s := range settlements {
			if monthOf(s.Month) == w.Last {
				v.waive(w, s)
			}
		}
		d.Windows = append(d.Windows, v)
	}
	slices.Reverse(d.Windows)
	return d, nil
}

// Balance is how much time an agreement has left. It holds no money, because
// members can see it.
type Balance struct {
	AgreementID   int64           `json:"agreementId"`
	ClientName    string          `json:"clientName"`
	AgreementName string          `json:"agreementName"`
	Kind          string          `json:"kind"`
	Last          *billing.Month  `json:"last"` // when it settles, if it does
	Allowed       billing.Minutes `json:"allowedMinutes"`
	Used          billing.Minutes `json:"usedMinutes"`
	// Extra is what the client agreed to on top.
	Extra billing.Minutes `json:"extraMinutes,omitempty"`

	// The next prepaid hours to expire, and the last day to use them.
	Expires  *billing.Date   `json:"expires,omitempty"`
	Expiring billing.Minutes `json:"expiringMinutes,omitempty"`
	// Prepaid hours that have expired since the latest top-up.
	Expired billing.Minutes `json:"expiredMinutes,omitempty"`
}

// Balances returns the time left on the agreements behind a user's projects.
func (a *App) Balances(ctx context.Context, u User) ([]Standing, error) {
	projects, err := a.Projects(ctx, u)
	if err != nil {
		return nil, err
	}
	behind := map[int64][]int64{} // the projects of each agreement
	for _, p := range projects {
		if p.AgreementID != nil && p.Active {
			behind[*p.AgreementID] = append(behind[*p.AgreementID], p.ID)
		}
	}
	ids := slices.AppendSeq([]int64{}, maps.Keys(behind)) // never nil, which would mean all of them
	rows, err := a.q.ListAgreements(ctx, store.ListAgreementsParams{Ids: ids})
	if err != nil {
		return nil, err
	}
	// Until one that takes over begins, its projects are still with the last.
	for i, r := range rows {
		next := r.Agreement
		for billing.DateOf(next.StartDate).After(a.today()) && next.ReplacesID != nil {
			row, err := a.q.GetAgreement(ctx, *next.ReplacesID)
			if err != nil {
				return nil, err
			}
			behind[row.Agreement.ID] = append(behind[row.Agreement.ID], behind[next.ID]...)
			rows[i], next = store.ListAgreementsRow(row), row.Agreement
		}
	}
	slices.SortStableFunc(rows, func(x, y store.ListAgreementsRow) int { return cmp.Compare(x.Agreement.ID, y.Agreement.ID) })
	rows = slices.CompactFunc(rows, func(x, y store.ListAgreementsRow) bool { return x.Agreement.ID == y.Agreement.ID })
	slices.SortStableFunc(rows, func(x, y store.ListAgreementsRow) int {
		return cmp.Or(cmp.Compare(strings.ToLower(x.ClientName), strings.ToLower(y.ClientName)), x.Agreement.StartDate.Compare(y.Agreement.StartDate))
	})
	ledgers, err := loadLedgers(ctx, a.q, rows)
	if err != nil {
		return nil, err
	}
	if err := a.withDays(ctx, a.q, ledgers); err != nil {
		return nil, err
	}
	out := []Standing{}
	for _, l := range ledgers {
		if s, err := l.standing(a.today(), false); err != nil {
			return nil, err
		} else if s != nil {
			s.Projects = behind[l.row.ID]
			out = append(out, *s)
		}
	}
	return out, nil
}

func (l *ledger) emptyBalance() Balance {
	return Balance{AgreementID: l.row.ID, ClientName: l.clientName, AgreementName: l.row.Name, Kind: l.row.Kind}
}

// balance reports false for agreements with nothing to run out of.
func (l *ledger) balance(today billing.Date) (Balance, bool, error) {
	b := l.emptyBalance()
	if l.row.Kind == Prepaid {
		if !l.inForce(today) {
			return b, false, nil
		}
		l.prepaidBalance(&b, today)
		return b, true, nil
	}
	if l.row.Kind == Fixed {
		if l.row.EstimateMinutes == nil {
			return b, false, nil
		}
		b.Allowed = billing.Minutes(*l.row.EstimateMinutes)
		for _, m := range l.used {
			b.Used += m
		}
		return b, true, nil
	}
	if l.row.Kind == PayAsYouGo || l.row.Kind == Retainer || !l.agreement().Covers(today.In()) {
		return b, false, nil
	}
	windows, err := l.settle(today.In())
	if err != nil {
		return b, false, err
	}
	// Work to the end of the window, so months still to come add their hours.
	last := windows[len(windows)-1].Last
	if windows, err = l.settle(last); err != nil {
		return b, false, err
	}
	w := windows[len(windows)-1]
	b.Last, b.Allowed, b.Used, b.Extra = &last, w.Included(), used(w), billing.Follows(w.Included(), l.extrasIn(w))
	return b, true, nil
}
