package app

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/morganzwest/hoursettle/internal/billing"
	"github.com/morganzwest/hoursettle/internal/store"
)

// Locks are taken in this order, so that nobody waits for each other:
// agreements by ID, the client, invoices by ID, then settings. What is on a
// draft moves only under the client's lock.

// Limits on what a manager adds to an invoice.
const (
	mostAdded     = 50
	mostNote      = 1000
	mostLine      = 200
	mostLinePence = 10_000_000_00
)

// sheet is an invoice with everything on it.
type sheet struct {
	row   store.Invoice
	parts []store.InvoicePart
	lines []store.InvoiceLine
}

func loadSheet(ctx context.Context, q *store.Queries, row store.Invoice) (sheet, error) {
	s := sheet{row: row}
	var err error
	if s.parts, err = q.ListParts(ctx, row.ID); err != nil {
		return s, err
	}
	s.lines, err = q.ListInvoiceLines(ctx, row.ID)
	return s, err
}

// lockDraft locks a draft that has not changed since somebody saw it.
func lockDraft(ctx context.Context, q *store.Queries, id int64, seen *int32) (sheet, error) {
	row, err := q.LockInvoice(ctx, id)
	if err != nil {
		return sheet{}, missing(err, "invoice")
	}
	switch {
	case row.Status != Draft:
		return sheet{}, conflict("This invoice has already been issued.")
	case seen == nil:
		return sheet{}, invalid("Say which revision of the draft you have seen.")
	case *seen != row.Revision:
		return sheet{}, conflict("This draft has changed since you opened it. Check it, then try again.")
	}
	return loadSheet(ctx, q, row)
}

// lockClientOf locks the client an invoice belongs to, before the invoice.
func lockClientOf(ctx context.Context, q *store.Queries, id int64) (store.Client, error) {
	row, err := q.GetInvoice(ctx, id)
	if err != nil {
		return store.Client{}, missing(err, "invoice")
	}
	return q.LockClient(ctx, row.ClientID)
}

func (s sheet) names() string {
	list := []string{}
	for _, p := range s.parts {
		if !slices.Contains(list, p.Name) {
			list = append(list, p.Name)
		}
	}
	return joinWords(list)
}

func (s sheet) String() string { return s.row.BuyerName + ", " + s.names() }

// plus adds up charges, and stops just past the most there can be, so that no
// price is large enough to wrap round.
func plus(sum, more billing.Pence) billing.Pence {
	const past = billing.MostCharged + 1
	return min(sum+min(more, past), past)
}

func errTooMuch() error {
	return invalid("An invoice can come to %s at most.", formatPence(billing.MostCharged))
}

// charges is everything on it before discounts.
func (s sheet) charges() billing.Pence {
	var sum billing.Pence
	for _, l := range s.lines {
		if l.Kind != LineDiscount {
			sum = plus(sum, billing.Pence(l.AmountPence))
		}
	}
	return sum
}

func (s sheet) subtotal() billing.Pence {
	var sum billing.Pence
	for _, l := range s.lines {
		sum += billing.Pence(l.AmountPence)
	}
	return sum
}

func (s sheet) discounts() []store.InvoiceLine {
	return slices.DeleteFunc(slices.Clone(s.lines), func(l store.InvoiceLine) bool { return l.Kind != LineDiscount })
}

// takeOff works out what the discounts take off, and whether they fit.
func (s sheet) takeOff() ([]billing.Pence, bool) {
	list := []billing.Discount{}
	for _, l := range s.discounts() {
		var d billing.Discount
		if l.PercentBp != nil {
			d.Percent = int64(*l.PercentBp)
		} else {
			d.Amount = billing.Pence(*l.DiscountPence)
		}
		list = append(list, d)
	}
	return billing.Discounts(s.charges(), list)
}

func (s sheet) hasPercent() bool {
	return slices.ContainsFunc(s.lines, func(l store.InvoiceLine) bool { return l.PercentBp != nil })
}

// waiting names the first part whose month is open again, or is empty.
func (s sheet) waiting() string {
	for _, p := range s.parts {
		if p.DraftedAt == nil {
			return partLabel(p.Name, monthPtr(p.Month))
		}
	}
	return ""
}

// plain reports whether nothing was done to a draft since it was made for one
// agreement, so that nothing is lost by deleting it.
func (s sheet) plain() bool {
	return len(s.parts) == 1 && !s.added() && s.row.InPortal && s.row.Joins
}

// added reports whether a manager put anything on it.
func (s sheet) added() bool {
	return s.row.Note != "" || slices.ContainsFunc(s.lines, func(l store.InvoiceLine) bool { return l.Kind != lineCharge })
}

// problem says why a draft cannot be issued, or is empty.
func (s sheet) problem() string {
	if month := s.waiting(); month != "" {
		return month + " is open again. Close it, or take it off this draft."
	}
	if _, fit := s.takeOff(); !fit {
		return errTooMuchOff(s.charges()).Error()
	}
	return ""
}

// topUp reports whether it is for prepaid hours, which keep an invoice of
// their own: voiding it takes the hours back.
func (s sheet) topUp() bool {
	return slices.ContainsFunc(s.parts, func(p store.InvoicePart) bool { return p.TopUp })
}

// unsettled says why nothing can join a draft yet, or is nil. What its
// discounts take off has to be known, so that it does not change.
func (s sheet) unsettled() error {
	if month := s.waiting(); month != "" && len(s.discounts()) > 0 {
		return conflict("%s is open again, so what the discounts on its draft come to is not known yet. Close it, or take it off its draft.", month)
	}
	if _, fit := s.takeOff(); !fit {
		return conflict("The discounts on the draft for %s come to more than it charges. Make them smaller first.", s.names())
	}
	return nil
}

func errTooMuchOff(charges billing.Pence) error {
	return invalid("The discounts come to more than the %s charged. Make them smaller.", formatPence(charges))
}

// changed works out a draft's discounts again, and marks it as changed.
func (a *App) changed(ctx context.Context, q *store.Queries, row store.Invoice) (sheet, error) {
	s, err := loadSheet(ctx, q, row)
	if err != nil {
		return s, err
	}
	off, _ := s.takeOff()
	n := 0
	for i, l := range s.lines {
		if l.Kind != LineDiscount {
			continue
		}
		if amount := -int64(off[n]); amount != l.AmountPence {
			if err := q.SetLineAmount(ctx, store.SetLineAmountParams{ID: l.ID, AmountPence: amount}); err != nil {
				return s, err
			}
			s.lines[i].AmountPence = amount
		}
		n++
	}
	return s, q.ChangeDraft(ctx, store.ChangeDraftParams{ID: row.ID, Note: row.Note, InPortal: row.InPortal, Joins: row.Joins})
}

// fixDiscounts makes each discount the amount it came to, because more charges
// are about to join.
func fixDiscounts(ctx context.Context, q *store.Queries, s sheet) error {
	for _, l := range s.discounts() {
		what := l.Description
		if l.PercentBp != nil {
			of := ", " + formatPercent(*l.PercentBp) + " of " + formatPence(s.charges())
			if room := mostLine - utf8.RuneCountInString(of); utf8.RuneCountInString(what) > room {
				what = strings.TrimSpace(string([]rune(what)[:room-1])) + "…"
			}
			what += of
		}
		if err := q.FixDiscount(ctx, store.FixDiscountParams{ID: l.ID, Description: what}); err != nil {
			return err
		}
	}
	return nil
}

// Drafted is the draft that charges went on.
type Drafted struct {
	InvoiceRef
	Joined bool `json:"joined,omitempty"` // it was there already
	Fixed  bool `json:"fixed,omitempty"`  // and had a percentage discount, which does not cover them
	Hidden bool `json:"hidden,omitempty"` // from the portal, as the void invoice before it was
	Kept   bool `json:"kept,omitempty"`   // discounts of a fixed amount, whatever the month comes to now
}

// draftCharges puts what an agreement came to on a draft: where its place was
// kept, or with the client's other charges if they get one invoice, or on a
// new one. It returns nil if there is nothing to charge and nothing waiting.
func (a *App) draftCharges(ctx context.Context, q *store.Queries, l *ledger, m *billing.Month, lines []InvoiceLine, s *Statement) (*Drafted, error) {
	client, err := q.LockClient(ctx, l.row.ClientID)
	if err != nil {
		return nil, err
	}
	statement, err := s.encode()
	if err != nil {
		return nil, err
	}
	place, err := q.GetLivePart(ctx, livePart(l.row.ID, m))
	if err == nil {
		return a.fillPlace(ctx, q, client, place, lines, statement)
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if len(lines) == 0 {
		return nil, nil
	}

	// What was kept from the client stays so, when it is put right.
	hidden, err := q.WasHidden(ctx, store.WasHiddenParams(livePart(l.row.ID, m)))
	if err != nil {
		return nil, err
	}
	var draft *sheet
	if client.CombineInvoices && !hidden {
		if draft, err = joinable(ctx, q, client.ID, lines); err != nil {
			return nil, err
		}
	}
	out := &Drafted{InvoiceRef: InvoiceRef{Status: Draft}, Joined: draft != nil, Hidden: hidden}
	if draft != nil {
		out.ID, out.Fixed = draft.row.ID, draft.hasPercent()
		if err := fixDiscounts(ctx, q, *draft); err != nil {
			return nil, err
		}
	} else if out.ID, err = newInvoice(ctx, q, client.ID, "", !hidden, true); err != nil {
		return nil, err
	}
	p := store.CreatePartParams{InvoiceID: out.ID, AgreementID: l.row.ID, Name: l.row.Name, Statement: statement, Month: livePart(l.row.ID, m).Month}
	part, err := q.CreatePart(ctx, p)
	if err != nil {
		return nil, err
	}
	if err := addCharges(ctx, q, out.ID, part, lines); err != nil {
		return nil, err
	}
	if draft == nil {
		return out, nil
	}
	if _, err := a.changed(ctx, q, draft.row); err != nil {
		return nil, err
	}
	return out, a.record(ctx, q, AreaBilling, "Added %s to a draft invoice for %s", partLabel(l.row.Name, m), client.Name)
}

// joinable locks the oldest of a client's drafts that new charges can join, if
// there is one.
func joinable(ctx context.Context, q *store.Queries, clientID int64, lines []InvoiceLine) (*sheet, error) {
	ids, err := q.ListJoinable(ctx, clientID)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		row, err := q.LockInvoice(ctx, id)
		if err != nil {
			return nil, err
		}
		s, err := loadSheet(ctx, q, row)
		if err != nil {
			return nil, err
		}
		// It may have been changed, issued or hidden while this waited for it.
		if row.Status != Draft || !row.InPortal || !row.Joins || s.unsettled() != nil {
			continue
		}
		sum := s.charges()
		for _, l := range lines {
			sum = plus(sum, l.Amount)
		}
		if sum <= billing.MostCharged {
			return &s, nil
		}
	}
	return nil, nil
}

func addCharges(ctx context.Context, q *store.Queries, invoice, part int64, lines []InvoiceLine) error {
	for i, line := range lines {
		if err := q.CreateInvoiceLine(ctx, store.CreateInvoiceLineParams{
			InvoiceID: invoice, PartID: &part, Position: int32(i), Kind: lineCharge, Description: line.Description, AmountPence: int64(line.Amount),
		}); err != nil {
			return err
		}
	}
	return nil
}

// fillPlace puts a month's charges back on the draft that kept a place for it.
func (a *App) fillPlace(ctx context.Context, q *store.Queries, client store.Client, place store.GetLivePartRow, lines []InvoiceLine, statement []byte) (*Drafted, error) {
	row, err := q.LockInvoice(ctx, place.ID)
	if err != nil {
		return nil, err
	}
	s, err := loadSheet(ctx, q, row)
	if err != nil {
		return nil, err
	}
	switch {
	case place.DraftedAt != nil:
		return nil, conflict("This month is already on an invoice.")
	case len(lines) == 0 && len(s.parts) > 1:
		// Nothing to charge, so it is no longer on there.
		if err := q.DeletePart(ctx, place.PartID); err != nil {
			return nil, err
		}
		_, err := a.changed(ctx, q, row)
		return nil, err
	case len(lines) == 0 && !s.added():
		return nil, q.DeleteInvoice(ctx, row.ID)
	}
	if err := q.FillPart(ctx, store.FillPartParams{ID: place.PartID, Statement: statement}); err != nil {
		return nil, err
	}
	if err := addCharges(ctx, q, row.ID, place.PartID, lines); err != nil {
		return nil, err
	}
	if s, err = a.changed(ctx, q, row); err != nil {
		return nil, err
	}
	if len(s.parts) > 1 && s.charges() > billing.MostCharged {
		return nil, errTooMuch()
	}
	i := slices.IndexFunc(s.parts, func(p store.InvoicePart) bool { return p.ID == place.PartID })
	kept := slices.ContainsFunc(s.lines, func(l store.InvoiceLine) bool { return l.DiscountPence != nil })
	return &Drafted{InvoiceRef: InvoiceRef{ID: row.ID, Status: Draft}, Joined: true, Kept: kept},
		a.record(ctx, q, AreaBilling, "Added %s to a draft invoice for %s", partLabel(s.parts[i].Name, monthPtr(s.parts[i].Month)), client.Name)
}

// takeCharges takes a month off its draft, because it is being opened again.
func (a *App) takeCharges(ctx context.Context, q *store.Queries, l *ledger, m billing.Month) error {
	if _, err := q.LockClient(ctx, l.row.ClientID); err != nil {
		return err
	}
	place, err := q.GetLivePart(ctx, livePart(l.row.ID, &m))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	} else if err != nil {
		return err
	}
	// Locked, in case it is being issued right now.
	row, err := q.LockInvoice(ctx, place.ID)
	if err != nil {
		return err
	}
	if row.Status == Issued || row.Status == Paid {
		return conflict("Invoice %04d has been issued for %s. Void it before reopening the month.", *row.Number, formatMonth(m))
	} else if row.Status == Void {
		return nil
	}
	s, err := loadSheet(ctx, q, row)
	if err != nil {
		return err
	}
	// One that follows a hidden invoice was made visible by somebody, which a
	// new one would forget.
	shown, err := q.WasHidden(ctx, store.WasHiddenParams(livePart(l.row.ID, &m)))
	if err != nil {
		return err
	}
	if s.plain() && !shown {
		return q.DeleteInvoice(ctx, row.ID)
	}
	if err := q.DeletePartLines(ctx, &place.PartID); err != nil {
		return err
	}
	if err := q.EmptyPart(ctx, place.PartID); err != nil {
		return err
	}
	_, err = a.changed(ctx, q, row)
	return err
}

// DraftLine is a line or a discount to add to a draft. A discount has an
// amount or a percentage, both given as what it takes off.
type DraftLine struct {
	Kind        string         `json:"kind"`
	Description string         `json:"description"`
	Amount      *billing.Pence `json:"amountPence"`
	Percent     *int32         `json:"percentBasisPoints"`
}

func (l *DraftLine) check() error {
	what := "the line"
	switch l.Kind {
	case LineAdded:
	case LineDiscount:
		what = "the discount"
	default:
		return invalid("Add a line or a discount.")
	}
	if err := text(&l.Description, "what "+what+" is for", mostLine); err != nil {
		return err
	}
	if !printable(l.Description) || strings.ContainsAny(l.Description, "\r\n\t") {
		return invalid("Write what %s is for on one line.", what)
	}
	if l.Percent != nil {
		if l.Kind != LineDiscount || l.Amount != nil {
			return invalid("Give %q an amount.", l.Description)
		}
		if *l.Percent < 1 || *l.Percent > 10000 {
			return invalid("Take off more than 0%%, and up to 100%%, for %q.", l.Description)
		}
		return nil
	}
	if l.Amount == nil {
		return invalid("Give %q an amount.", l.Description)
	}
	if *l.Amount < 0 {
		return invalid("The amount of %q cannot be below zero.", l.Description)
	}
	if *l.Amount > mostLinePence {
		return invalid("The amount of %q can be up to %s.", l.Description, formatPence(mostLinePence))
	}
	return nil
}

func (l DraftLine) params(invoice int64, position int) store.CreateInvoiceLineParams {
	p := store.CreateInvoiceLineParams{InvoiceID: invoice, Position: int32(position), Kind: l.Kind, Description: l.Description, PercentBp: l.Percent}
	switch {
	case l.Kind == LineAdded:
		p.AmountPence = int64(*l.Amount)
	case l.Amount != nil:
		p.DiscountPence = (*int64)(l.Amount) // its amount is worked out after
	}
	return p
}

func (l DraftLine) is(row store.InvoiceLine) bool {
	p := l.params(row.InvoiceID, 0)
	return p.Kind == row.Kind && p.Description == row.Description && equalPtr(p.PercentBp, row.PercentBp) &&
		equalPtr(p.DiscountPence, row.DiscountPence) && (p.Kind == LineDiscount || p.AmountPence == row.AmountPence)
}

// DraftInput is everything a manager adds to a draft. It replaces what was
// added before.
type DraftInput struct {
	Revision *int32      `json:"revision"`
	Lines    []DraftLine `json:"lines"`
	Note     string      `json:"note"`
}

// ChangeDraft changes what was added to a draft.
func (a *App) ChangeDraft(ctx context.Context, id int64, in DraftInput) error {
	if len(in.Lines) > mostAdded {
		return invalid("Add up to %d lines and discounts.", mostAdded)
	}
	for i := range in.Lines {
		if err := in.Lines[i].check(); err != nil {
			return err
		}
	}
	// In the order they are kept in, so that saving without a change is one.
	slices.SortStableFunc(in.Lines, func(a, b DraftLine) int { return strings.Compare(a.Kind, b.Kind) })
	in.Note = strings.ReplaceAll(in.Note, "\r\n", "\n")
	if err := optional(&in.Note, "the note", mostNote); err != nil {
		return err
	}
	if !printable(in.Note) {
		return invalid("The note has characters in it that cannot be printed.")
	}
	return a.tx(ctx, func(q *store.Queries) error {
		old, err := lockDraft(ctx, q, id, in.Revision)
		if err != nil {
			return err
		}
		added := slices.DeleteFunc(slices.Clone(old.lines), func(l store.InvoiceLine) bool { return l.Kind == lineCharge })
		if in.Note == old.row.Note && slices.EqualFunc(in.Lines, added, DraftLine.is) {
			return nil
		}
		if err := q.DeleteAddedLines(ctx, id); err != nil {
			return err
		}
		for i, l := range in.Lines {
			if err := q.CreateInvoiceLine(ctx, l.params(id, i)); err != nil {
				return err
			}
		}
		old.row.Note = in.Note
		s, err := a.changed(ctx, q, old.row)
		if err != nil {
			return err
		}
		if s.charges() > billing.MostCharged {
			return errTooMuch()
		}
		// While a month is open there is no telling what there is to take from.
		if _, fit := s.takeOff(); !fit && s.waiting() == "" {
			return errTooMuchOff(s.charges())
		}
		if before, after := old.subtotal(), s.subtotal(); before != after {
			return a.record(ctx, q, AreaBilling, "Changed the draft invoice for %s from %s to %s before tax", s, formatPence(before), formatPence(after))
		}
		return a.record(ctx, q, AreaBilling, "Changed the wording of the draft invoice for %s", s)
	})
}

// DraftRef is a draft, as somebody saw it.
type DraftRef struct {
	ID       int64  `json:"id"`
	Revision *int32 `json:"revision"`
}

// CombineDrafts moves everything on a client's other drafts onto one, and
// deletes them. The total before tax is what they came to together.
func (a *App) CombineDrafts(ctx context.Context, id int64, revision *int32, others []DraftRef) error {
	if len(others) == 0 {
		return invalid("Choose a draft to bring in.")
	}
	all := append([]DraftRef{{id, revision}}, others...)
	slices.SortFunc(all, func(a, b DraftRef) int { return int(min(max(a.ID-b.ID, -1), 1)) })
	if len(slices.CompactFunc(slices.Clone(all), func(a, b DraftRef) bool { return a.ID == b.ID })) != len(all) {
		return invalid("Choose each draft once.")
	}
	return a.tx(ctx, func(q *store.Queries) error {
		client, err := lockClientOf(ctx, q, id)
		if err != nil {
			return err
		}
		sheets := map[int64]sheet{}
		for _, d := range all {
			s, err := lockDraft(ctx, q, d.ID, d.Revision)
			if err != nil {
				return err
			}
			if s.row.ClientID != client.ID {
				return invalid("Those drafts are for different clients.")
			}
			if s.topUp() {
				return invalid("A top-up of prepaid hours keeps an invoice of its own.")
			}
			if err := s.unsettled(); err != nil {
				return err
			}
			if err := fixDiscounts(ctx, q, s); err != nil {
				return err
			}
			sheets[d.ID] = s
		}

		into := sheets[id]
		notes, what := []string{into.row.Note}, []string{into.names()}
		parts := slices.Clone(into.parts)
		// Where the next added line goes, and how many of those there are.
		after, added := int32(0), 0
		count := func(s sheet) {
			last := after
			for _, l := range s.lines {
				if l.Kind != lineCharge {
					after, added = max(after, last+l.Position+1), added+1
				}
			}
		}
		count(into)
		for _, o := range others {
			s := sheets[o.ID]
			parts = append(parts, s.parts...)
			if err := placeParts(ctx, q, id, parts); err != nil { // before its old invoice goes
				return err
			}
			// Each keeps its order, after those of the one before.
			if err := q.MoveAddedLines(ctx, store.MoveAddedLinesParams{IntoInvoice: id, After: after, FromInvoice: o.ID}); err != nil {
				return err
			}
			count(s)
			if !slices.Contains(notes, s.row.Note) {
				notes = append(notes, s.row.Note)
			}
			into.row.InPortal = into.row.InPortal && s.row.InPortal
			what = append(what, s.names())
			if err := q.DeleteInvoice(ctx, o.ID); err != nil {
				return err
			}
		}
		if added > mostAdded {
			return invalid("Together they have %d added lines and discounts. The most is %d.", added, mostAdded)
		}
		into.row.Note = strings.Join(slices.DeleteFunc(notes, func(n string) bool { return n == "" }), "\n\n")
		if utf8.RuneCountInString(into.row.Note) > mostNote {
			return invalid("Together their notes are longer than %d characters. Shorten one first.", mostNote)
		}
		s, err := a.changed(ctx, q, into.row)
		if err != nil {
			return err
		}
		if s.charges() > billing.MostCharged {
			return errTooMuch()
		}
		return a.record(ctx, q, AreaBilling, "Combined %d draft invoices for %s: %s", len(all), client.Name, joinWords(what))
	})
}

// placeParts puts parts on an invoice, with the months of an agreement
// together and in order, whichever draft each of them was on.
func placeParts(ctx context.Context, q *store.Queries, invoice int64, parts []store.InvoicePart) error {
	first := map[int64]int{}
	for i, p := range parts {
		if _, ok := first[p.AgreementID]; !ok {
			first[p.AgreementID] = i
		}
	}
	sorted := slices.Clone(parts)
	slices.SortStableFunc(sorted, func(a, b store.InvoicePart) int {
		if n := cmp.Compare(first[a.AgreementID], first[b.AgreementID]); n != 0 || a.Month == nil || b.Month == nil {
			return n
		}
		return a.Month.Compare(*b.Month)
	})
	for i, p := range sorted {
		if err := q.MovePart(ctx, store.MovePartParams{ID: p.ID, InvoiceID: invoice, Position: int32(i)}); err != nil {
			return err
		}
	}
	return nil
}

// MoveOut moves one part of a draft to a draft of its own. If its month is
// open again there is nothing to move, so its place is taken off, and the
// draft goes too if that was all: then, and only then, it returns nil.
func (a *App) MoveOut(ctx context.Context, id int64, revision *int32, part int64) (*InvoiceRef, error) {
	var out *InvoiceRef
	err := a.tx(ctx, func(q *store.Queries) error {
		client, err := lockClientOf(ctx, q, id)
		if err != nil {
			return err
		}
		s, err := lockDraft(ctx, q, id, revision)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(s.parts, func(p store.InvoicePart) bool { return p.ID == part })
		if i < 0 {
			return &Error{NotFound, "That is not on this invoice."}
		}
		p := s.parts[i]
		label := partLabel(p.Name, monthPtr(p.Month))
		if p.DraftedAt == nil {
			if len(s.parts) == 1 {
				if err := q.DeleteInvoice(ctx, id); err != nil {
					return err
				}
				return a.record(ctx, q, AreaBilling, "Deleted the draft invoice for %s", s)
			}
			out = &InvoiceRef{ID: id, Status: Draft}
			if err := q.DeletePart(ctx, part); err != nil {
				return err
			}
			if _, err := a.changed(ctx, q, s.row); err != nil {
				return err
			}
			return a.record(ctx, q, AreaBilling, "Took %s off a draft invoice for %s", label, client.Name)
		}
		if len(s.parts) == 1 {
			return invalid("There is nothing else on this draft.")
		}
		to, err := newInvoice(ctx, q, client.ID, "", s.row.InPortal, false)
		if err != nil {
			return err
		}
		out = &InvoiceRef{ID: to, Status: Draft}
		if err := q.MovePart(ctx, store.MovePartParams{ID: part, InvoiceID: to}); err != nil {
			return err
		}
		if _, err := a.changed(ctx, q, s.row); err != nil {
			return err
		}
		return a.record(ctx, q, AreaBilling, "Moved %s for %s to a draft invoice of its own", label, client.Name)
	})
	return out, err
}

// Redrafted is a new draft made from a void invoice.
type Redrafted struct {
	InvoiceRef
	LeftOut []string `json:"leftOut"` // opened again or invoiced since
}

// Redraft makes a new draft with whatever on a void invoice is on no other.
func (a *App) Redraft(ctx context.Context, id int64) (Redrafted, error) {
	out := Redrafted{InvoiceRef: InvoiceRef{Status: Draft}, LeftOut: []string{}}
	err := a.tx(ctx, func(q *store.Queries) error {
		row, err := q.GetInvoice(ctx, id)
		if err != nil {
			return missing(err, "invoice")
		}
		if row.Status != Void {
			return conflict("Only a void invoice can be drafted again.")
		}
		s, err := loadSheet(ctx, q, row)
		if err != nil {
			return err
		}
		if s.topUp() {
			return conflict("Voiding this invoice took its hours back. Top up again instead.")
		}
		agreements := []int64{}
		for _, p := range s.parts {
			agreements = append(agreements, p.AgreementID)
		}
		slices.Sort(agreements)
		for _, agreement := range slices.Compact(agreements) {
			if _, err := q.LockAgreement(ctx, agreement); err != nil {
				return err
			}
		}
		client, err := q.LockClient(ctx, row.ClientID)
		if err != nil {
			return err
		}
		free, err := q.ListFreeParts(ctx, id)
		if err != nil {
			return err
		}
		if len(free) == 0 {
			return conflict("Everything on this invoice has been reopened or invoiced since.")
		}
		// On its own, so that nothing joins what is being corrected.
		if out.ID, err = newInvoice(ctx, q, client.ID, row.Note, row.InPortal, false); err != nil {
			return err
		}
		parts := map[int64]int64{}
		for _, p := range free {
			if parts[p.ID], err = q.CreatePart(ctx, store.CreatePartParams{
				InvoiceID: out.ID, AgreementID: p.AgreementID, Name: p.Name, Month: p.Month, Statement: p.Statement, DraftedAt: p.DraftedAt,
			}); err != nil {
				return err
			}
		}
		for _, p := range s.parts {
			if parts[p.ID] == 0 {
				out.LeftOut = append(out.LeftOut, partLabel(p.Name, monthPtr(p.Month)))
			}
		}
		for _, l := range s.lines {
			line := store.CreateInvoiceLineParams{
				InvoiceID: out.ID, Position: l.Position, Kind: l.Kind, Description: l.Description, AmountPence: l.AmountPence,
				PercentBp: l.PercentBp, DiscountPence: l.DiscountPence,
			}
			if l.PartID != nil {
				part, ok := parts[*l.PartID]
				if !ok {
					continue
				}
				line.PartID = &part
			}
			if err := q.CreateInvoiceLine(ctx, line); err != nil {
				return err
			}
		}
		if row, err = q.GetInvoice(ctx, out.ID); err != nil {
			return err
		}
		if _, err := a.changed(ctx, q, row); err != nil {
			return err
		}
		return a.record(ctx, q, AreaBilling, "Drafted invoice %04d to %s again", *s.row.Number, client.Name)
	})
	return out, err
}

// InvoiceOptions are the switches on an invoice. Nil leaves one as it is.
type InvoiceOptions struct {
	InPortal *bool `json:"inPortal"`
	Joins    *bool `json:"joins"` // whether new charges can join this draft
}

// SetInvoiceOptions changes the switches on an invoice.
func (a *App) SetInvoiceOptions(ctx context.Context, id int64, in InvoiceOptions) error {
	defer wake(a.paying) // to close the payment page of one that is hidden
	return a.tx(ctx, func(q *store.Queries) error {
		inv, err := q.LockInvoice(ctx, id)
		if err != nil {
			return missing(err, "invoice")
		}
		if inv.Status == Void {
			return conflict("A void invoice is never in the portal.")
		}
		if in.Joins != nil && inv.Status != Draft {
			return conflict("This invoice has already been issued.")
		}
		p := store.SetInvoiceOptionsParams{ID: id, InPortal: inv.InPortal, Joins: inv.Joins}
		if in.InPortal != nil {
			p.InPortal = *in.InPortal
		}
		if in.Joins != nil {
			s, err := loadSheet(ctx, q, inv)
			if err != nil {
				return err
			}
			if s.topUp() && *in.Joins {
				return invalid("A top-up of prepaid hours keeps an invoice of its own.")
			}
			p.Joins = *in.Joins
		}
		if err := q.SetInvoiceOptions(ctx, p); err != nil {
			return err
		}
		what := "a draft invoice for " + inv.BuyerName
		if inv.Number != nil {
			what = "invoice " + formatInvoice(*inv.Number) + " to " + inv.BuyerName
		}
		if p.InPortal != inv.InPortal {
			summary := "Hid %s from the portal"
			if p.InPortal {
				summary = "Chose to show %s in the portal"
			} else if _, err := q.CheckPaymentsNow(ctx, store.CheckPaymentsNowParams{Now: a.now(), Invoice: &id}); err != nil {
				return err
			}
			if err := a.record(ctx, q, AreaBilling, summary, what); err != nil {
				return err
			}
		}
		if p.Joins != inv.Joins {
			return a.record(ctx, q, AreaBilling, "Turned adding new charges to %s %s", what, onOff(p.Joins))
		}
		return nil
	})
}

// InvoiceDesk is what staff see around an invoice, and clients never do.
type InvoiceDesk struct {
	ClientID int64 `json:"clientId"`
	Revision int32 `json:"revision"`
	InPortal bool  `json:"inPortal"`
	// PortalOn is whether the client has the portal, and PortalOpen whether
	// they can see invoices there now.
	PortalOn   bool `json:"portalOn"`
	PortalOpen bool `json:"portalOpen"`
	// For a draft: why it cannot be issued, the client's other drafts and, if
	// they get one invoice for everything, whether more can join it and what
	// has not been closed yet. Unprinted is what its PDF could not show, which
	// does not stop it.
	Problem   string       `json:"problem,omitempty"`
	Unprinted []Unprinted  `json:"unprinted,omitempty"`
	Others    []OtherDraft `json:"others,omitempty"`
	Joins     *bool        `json:"joins,omitempty"`
	Unclosed  []string     `json:"unclosed,omitempty"`
	// CanRedraft is for a void invoice.
	CanRedraft bool `json:"canRedraft,omitempty"`
	// TopUp is the prepaid hours it is for. Voiding it takes them back.
	TopUp billing.Minutes `json:"topUpMinutes,omitempty"`
}

// OtherDraft is another draft for the same client.
type OtherDraft struct {
	ID       int64         `json:"id"`
	Revision int32         `json:"revision"`
	Name     string        `json:"name"`
	Subtotal billing.Pence `json:"subtotalPence"`
	Percent  bool          `json:"percent,omitempty"` // has a percentage discount
	Hidden   bool          `json:"hidden,omitempty"`  // from the portal
}

func (a *App) desk(ctx context.Context, row store.Invoice) (*InvoiceDesk, error) {
	d := &InvoiceDesk{ClientID: row.ClientID, Revision: row.Revision, InPortal: row.InPortal}
	client, err := a.q.GetClient(ctx, row.ClientID)
	if err != nil {
		return nil, err
	}
	p, err := a.portal(ctx, a.q, client)
	if err != nil {
		return nil, err
	}
	d.PortalOn, d.PortalOpen = p.settings.Enabled && p.enabled, p.open && p.view.Invoices
	block, err := a.q.BlockOfInvoice(ctx, &row.ID)
	if err == nil {
		d.TopUp = billing.Minutes(block.Minutes)
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if row.Status == Void {
		free, err := a.q.ListFreeParts(ctx, row.ID)
		d.CanRedraft = len(free) > 0
		return d, err
	}
	if row.Status != Draft {
		return d, nil
	}
	s, err := loadSheet(ctx, a.q, row)
	if err != nil {
		return nil, err
	}
	d.Problem = s.problem()
	if s.topUp() {
		return d, nil // nothing else goes on it
	}
	others, err := a.q.ListDrafts(ctx, store.ListDraftsParams{ClientID: row.ClientID, LeaveOut: row.ID})
	if err != nil {
		return nil, err
	}
	ids := []int64{}
	for _, o := range others {
		ids = append(ids, o.ID)
	}
	parts, err := a.q.ListPartsOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	lines, err := a.q.ListLinesOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, o := range others {
		other := sheet{
			row:   o,
			parts: slices.DeleteFunc(slices.Clone(parts), func(p store.InvoicePart) bool { return p.InvoiceID != o.ID }),
			lines: slices.DeleteFunc(slices.Clone(lines), func(l store.InvoiceLine) bool { return l.InvoiceID != o.ID }),
		}
		if other.topUp() {
			continue
		}
		labels := []string{}
		for _, p := range other.parts {
			labels = append(labels, partLabel(p.Name, monthPtr(p.Month)))
		}
		d.Others = append(d.Others, OtherDraft{o.ID, o.Revision, strings.Join(labels, "; "), other.subtotal(), other.hasPercent(), !o.InPortal})
	}
	if !client.CombineInvoices {
		return d, nil
	}
	d.Joins = &row.Joins
	ledgers, err := a.ledgers(ctx, []int64{client.ID})
	if err != nil {
		return nil, err
	}
	for _, l := range ledgers {
		m, ready := l.closable(a.today())
		here := slices.ContainsFunc(s.parts, func(p store.InvoicePart) bool {
			return p.DraftedAt == nil && p.AgreementID == l.row.ID && monthOf(*p.Month) == m
		})
		if ready && !here {
			d.Unclosed = append(d.Unclosed, partLabel(l.row.Name, &m))
		}
	}
	return d, nil
}
