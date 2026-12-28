package app

import (
	"context"
	"slices"
	"time"

	"github.com/morganzwest/hoursettle/internal/billing"
	"github.com/morganzwest/hoursettle/internal/store"
)

// block is hours bought up front, with what they cost.
type block struct {
	billing.Block
	price   billing.Pence
	invoice *InvoiceRef // nil if there was nothing to pay
}

// counts reports whether its hours can be used. Voiding the invoice takes
// them back.
func (b block) counts() bool { return b.invoice == nil || b.invoice.Status != Void }

// loadBlocks adds what prepaid hours are worked out from.
func loadBlocks(ctx context.Context, q *store.Queries, ledgers []*ledger) error {
	byID, ids := map[int64]*ledger{}, []int64{}
	for _, l := range ledgers {
		if l.row.Kind == Prepaid {
			byID[l.row.ID], ids = l, append(ids, l.row.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := q.ListBlocks(ctx, ids)
	if err != nil {
		return err
	}
	for _, r := range rows {
		b := block{Block: billing.Block{
			ID: r.ID, Minutes: billing.Minutes(r.Minutes), From: billing.DateOf(r.StartsOn), Until: datePtr(r.ExpiresOn),
		}, price: billing.Pence(r.PricePence)}
		if r.InvoiceID != nil {
			b.invoice = &InvoiceRef{*r.InvoiceID, *r.InvoiceStatus, r.InvoiceNumber}
		}
		byID[r.AgreementID].blocks = append(byID[r.AgreementID].blocks, b)
	}
	return loadDays(ctx, q, byID, time.Time{})
}

func loadDays(ctx context.Context, q *store.Queries, byID map[int64]*ledger, since time.Time) error {
	ids := []int64{}
	for id, l := range byID {
		ids, l.days = append(ids, id), nil
	}
	rows, err := q.WorkedByDay(ctx, store.WorkedByDayParams{Ids: ids, Since: since})
	for _, r := range rows {
		l := byID[r.AgreementID]
		l.days = append(l.days, billing.Day{Worked: billing.DateOf(r.WorkedOn), Counts: monthOf(r.CountsIn), Minutes: billing.Minutes(r.Minutes)})
	}
	return err
}

// purchase is what the calculation needs: the blocks that count, and the time
// worked on each date.
func (l *ledger) purchase() ([]billing.Block, map[billing.Date]billing.Minutes) {
	blocks, used := []billing.Block{}, map[billing.Date]billing.Minutes{}
	for _, b := range l.blocks {
		if b.counts() {
			blocks = append(blocks, b.Block)
		}
	}
	for _, d := range l.days {
		used[d.Worked] += d.Minutes
	}
	return blocks, used
}

func (l *ledger) prepaid(today billing.Date) billing.Prepaid {
	blocks, used := l.purchase()
	return billing.Draw(blocks, datePtr(l.row.EndDate), used, today)
}

// prepaidBalance counts from the latest top-up. Hours that have expired since
// are no longer there to use.
func (l *ledger) prepaidBalance(b *Balance, today billing.Date) {
	p := l.prepaid(today)
	b.Allowed, b.Used, b.Expired = p.Pool-p.Expired, p.Used, p.Expired
	for _, use := range p.Blocks {
		if use.Left == 0 || use.Until == nil || b.Expires != nil && use.Until.After(*b.Expires) {
			continue
		}
		if b.Expires == nil || use.Until.Before(*b.Expires) {
			b.Expires, b.Expiring = use.Until, 0
		}
		b.Expiring += use.Left
	}
}

// PrepaidDetail is an agreement's blocks and what became of them, newest
// first.
type PrepaidDetail struct {
	Blocks []BlockView    `json:"blocks"`
	Months []PrepaidMonth `json:"months"`
	// Latest is the last block added, to send with the next top-up.
	Latest int64 `json:"latest"`
}

// BlockView is one block of hours.
type BlockView struct {
	ID      int64           `json:"id"`
	Minutes billing.Minutes `json:"minutes"`
	Price   billing.Pence   `json:"pricePence"`
	From    billing.Date    `json:"from"`
	Until   *billing.Date   `json:"until"`  // the last day to use them, which is no later than the agreement's
	Months  *int            `json:"months"` // the time limit chosen
	Left    billing.Minutes `json:"leftMinutes"`
	Expired billing.Minutes `json:"expiredMinutes"`
	Later   bool            `json:"later"` // it has not begun
	Invoice *InvoiceRef     `json:"invoice"`
}

// PrepaidMonth is what happened to prepaid hours in one month.
type PrepaidMonth struct {
	Month   billing.Month   `json:"month"`
	Added   billing.Minutes `json:"addedMinutes"`
	Used    billing.Minutes `json:"usedMinutes"`
	Expired billing.Minutes `json:"expiredMinutes"`
	Left    billing.Minutes `json:"leftMinutes"` // negative if over
}

func (l *ledger) prepaidDetail(today billing.Date) *PrepaidDetail {
	out := &PrepaidDetail{Blocks: []BlockView{}, Months: []PrepaidMonth{}, Latest: l.latestBlock()}
	p := l.prepaid(today)
	for _, b := range l.blocks {
		v := BlockView{ID: b.ID, Minutes: b.Minutes, Price: b.price, From: b.From, Until: earlier(b.Until, datePtr(l.row.EndDate)), Months: monthsBetween(b.Block), Later: b.From.After(today), Invoice: b.invoice}
		if v.Later && b.counts() {
			v.Left = b.Minutes
		}
		for _, use := range p.Blocks {
			if use.ID == b.ID {
				v.Left, v.Expired = use.Left, use.Expired
			}
		}
		out.Blocks = append(out.Blocks, v)
	}
	for _, m := range p.Months {
		out.Months = append(out.Months, PrepaidMonth(m))
	}
	slices.Reverse(out.Blocks)
	slices.Reverse(out.Months)
	return out
}

// earlier returns the first of two dates, either of which may be missing.
func earlier(a, b *billing.Date) *billing.Date {
	if a == nil || b != nil && b.Before(*a) {
		return b
	}
	return a
}

var lifetimes = []int{3, 6, 12, 24} // months that hours can last

// lastsUntil is the last of a number of months from a date. Three months from
// 31 August end on 30 November.
func lastsUntil(from billing.Date, months int) billing.Date {
	until := from.AddMonths(months)
	if until.Day == from.Day {
		until = until.AddDays(-1)
	}
	return until
}

func monthsBetween(b billing.Block) *int {
	if b.Until != nil {
		for _, n := range lifetimes {
			if lastsUntil(b.From, n) == *b.Until {
				return &n
			}
		}
	}
	return nil
}

func (l *ledger) latestBlock() int64 {
	var latest int64
	for _, b := range l.blocks {
		latest = max(latest, b.ID)
	}
	return latest
}

// TopUpInput is a block of hours to add.
type TopUpInput struct {
	Minutes billing.Minutes `json:"minutes"`
	Price   billing.Pence   `json:"pricePence"`
	From    billing.Date    `json:"from"`
	Months  *int            `json:"months"` // how long they last, or null for no limit

	// Latest is the last block on the page that this was entered on. Adding
	// fails if there has been another since.
	Latest int64 `json:"latest"`
}

func (in TopUpInput) check() error {
	switch {
	case in.Minutes <= 0:
		return invalid("Enter the hours bought.")
	case in.Minutes > mostMinutes || in.Price > mostPence:
		return invalid("That is more than one block can hold.")
	case in.Price < 0:
		return invalid("The price cannot be negative.")
	case in.Months != nil && !slices.Contains(lifetimes, *in.Months):
		return invalid("Hours can last 3, 6, 12 or 24 months, or until they are used.")
	case in.From == (billing.Date{}):
		return invalid("Choose the day the hours start.")
	case in.From.Year > latestYear:
		return invalid("Check the day the hours start. It is after %d.", latestYear)
	}
	return nil
}

// TopUp adds hours to a prepaid agreement, and drafts an invoice for them.
func (a *App) TopUp(ctx context.Context, id int64, in TopUpInput) error {
	return a.changeHours(ctx, id, func(q *store.Queries, l *ledger) error {
		if l.row.Kind != Prepaid {
			return invalid("Only prepaid hours can be topped up.")
		}
		if in.Latest != l.latestBlock() {
			return conflict("Somebody else has just topped this up. Check whether it still needs more.")
		}
		return a.addBlock(ctx, q, l, in)
	})
}

func (a *App) addBlock(ctx context.Context, q *store.Queries, l *ledger, in TopUpInput) error {
	if err := in.check(); err != nil {
		return err
	}
	if in.From.Before(billing.DateOf(l.row.StartDate)) {
		return invalid("The agreement starts on %s. Hours can start from then.", formatDate(billing.DateOf(l.row.StartDate)))
	}
	if l.row.EndDate != nil && in.From.After(billing.DateOf(*l.row.EndDate)) {
		return invalid("The agreement ends on %s. Hours have to start by then.", formatDate(billing.DateOf(*l.row.EndDate)))
	}
	p := store.CreateBlockParams{
		AgreementID: l.row.ID, Minutes: int64(in.Minutes), PricePence: int64(in.Price), StartsOn: in.From.Time(), CreatedAt: a.now(),
	}
	if in.Months != nil {
		p.ExpiresOn = timePtr(new(lastsUntil(in.From, *in.Months)))
	}
	what := l.topUpLine(in.Minutes, datePtr(p.ExpiresOn), datePtr(l.row.EndDate), a.today())
	if in.Price > 0 {
		if _, err := q.LockClient(ctx, l.row.ClientID); err != nil {
			return err
		}
		id, err := newInvoice(ctx, q, l.row.ClientID, "", true, false)
		if err != nil {
			return err
		}
		part, err := q.CreatePart(ctx, store.CreatePartParams{InvoiceID: id, AgreementID: l.row.ID, Name: l.row.Name, TopUp: true})
		if err != nil {
			return err
		}
		if err := addCharges(ctx, q, id, part, []InvoiceLine{{Description: what, Amount: in.Price}}); err != nil {
			return err
		}
		p.InvoiceID = &id
	}
	if _, err := q.CreateBlock(ctx, p); err != nil {
		return err
	}
	return a.record(ctx, q, AreaBilling, "Topped up %s by %s from %s, for %s", l, formatMinutes(in.Minutes), formatDate(in.From), formatPence(in.Price))
}

// topUpLine is what an invoice says about a block. Hours for work that is over
// were never there to be used, so it gives no date for them.
func (l *ledger) topUpLine(minutes billing.Minutes, until, end *billing.Date, today billing.Date) string {
	line := formatMinutes(minutes) + " of " + l.row.Name
	if until = earlier(until, end); until != nil && !until.Before(today) {
		line += ", to use by " + formatDate(*until)
	}
	return line
}

// renameTopUps puts the right date on invoices that are still drafts, when an
// agreement is about to end on another day.
func (a *App) renameTopUps(ctx context.Context, q *store.Queries, l *ledger, end *billing.Date) error {
	locked := false
	for _, b := range l.blocks {
		if b.invoice == nil || b.invoice.Status != Draft {
			continue
		}
		line := l.topUpLine(b.Minutes, b.Until, end, a.today())
		if line == l.topUpLine(b.Minutes, b.Until, datePtr(l.row.EndDate), a.today()) {
			continue
		}
		if !locked {
			if _, err := q.LockClient(ctx, l.row.ClientID); err != nil {
				return err
			}
			locked = true
		}
		inv, err := q.LockInvoice(ctx, b.invoice.ID)
		if err != nil {
			return err
		}
		if inv.Status != Draft {
			continue // it was issued just now
		}
		if err := q.RenameTopUp(ctx, store.RenameTopUpParams{InvoiceID: inv.ID, Description: line}); err != nil {
			return err
		}
	}
	return nil
}

// RemoveTopUp takes back hours that nobody has been billed for.
func (a *App) RemoveTopUp(ctx context.Context, id, blockID int64) error {
	return a.changeHours(ctx, id, func(q *store.Queries, l *ledger) error {
		i := slices.IndexFunc(l.blocks, func(b block) bool { return b.ID == blockID })
		if i < 0 {
			return &Error{NotFound, "That top-up does not exist."}
		}
		return a.removeBlock(ctx, q, l, l.blocks[i])
	})
}

// removeBlock takes hours off a locked agreement, with the draft that is for
// them.
func (a *App) removeBlock(ctx context.Context, q *store.Queries, l *ledger, b block) error {
	if b.invoice != nil {
		// Look again under a lock, in case it is being issued right now.
		if _, err := q.LockClient(ctx, l.row.ClientID); err != nil {
			return err
		}
		inv, err := q.LockInvoice(ctx, b.invoice.ID)
		if err != nil {
			return err
		}
		if inv.Status != Draft {
			return conflict("This top-up has been invoiced. Void invoice %04d to take its hours back.", *inv.Number)
		}
	}
	if err := q.DeleteBlock(ctx, b.ID); err != nil {
		return err
	}
	if b.invoice != nil {
		if err := q.DeleteInvoice(ctx, b.invoice.ID); err != nil {
			return err
		}
	}
	return a.record(ctx, q, AreaBilling, "Removed the top-up of %s by %s from %s", l, formatMinutes(b.Minutes), formatDate(b.From))
}
