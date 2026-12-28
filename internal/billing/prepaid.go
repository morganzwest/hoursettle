package billing

import (
	"cmp"
	"slices"
)

// Block is hours bought up front.
type Block struct {
	ID      int64
	Minutes Minutes
	From    Date
	Until   *Date // the last day to use them, or nil for no limit
}

// BlockUse is what has become of a block. The rest of it was used.
type BlockUse struct {
	Block
	Left    Minutes
	Expired Minutes
}

// Prepaid is how blocks of hours have been used up.
type Prepaid struct {
	Blocks []BlockUse // by date

	Left Minutes
	Over Minutes // used beyond every block, for the next one to pay off

	// Since the latest top-up: the hours there were just after it, and what
	// has been used and has expired since. Used includes what it paid off.
	Since   *Date
	Pool    Minutes
	Used    Minutes
	Expired Minutes
	// Missed is the part of Expired that had gone by the last day with work.
	Missed Minutes

	Months []PrepaidMonth // those in which something happened
}

// PrepaidMonth is one month of blocks being used.
type PrepaidMonth struct {
	Month   Month
	Added   Minutes
	Used    Minutes
	Expired Minutes
	Left    Minutes // at the end of it, and negative if over
}

// Draw uses up blocks with the time worked on each date, up to and including
// through. What expires first is used first. Time that no block can take is
// paid off by the next one. Time dated after through counts as if it were
// worked then, and blocks that begin later do not count yet.
//
// end is the agreement's last day, or nil. No hours last beyond it.
func Draw(blocks []Block, end *Date, used map[Date]Minutes, through Date) Prepaid {
	return draw(blocks, end, used, through, nil)
}

// draw calls each, if given, after every date on which something happened.
// expired is what was lost at the end of the day before. It stops when each
// returns false.
func draw(blocks []Block, end *Date, used map[Date]Minutes, through Date, each func(d Date, p *Prepaid, expired Minutes) bool) Prepaid {
	var p Prepaid
	worked, on := map[Date]Minutes{}, map[Date]bool{}
	for d, n := range used {
		if d.After(through) {
			d = through
		}
		if n > 0 {
			worked[d] += n
			on[d] = true
		}
	}
	for _, b := range blocks {
		if b.From.After(through) {
			continue
		}
		if end != nil && (b.Until == nil || b.Until.After(*end)) {
			b.Until = end
		}
		p.Blocks = append(p.Blocks, BlockUse{Block: b})
		on[b.From] = true
		if b.Until != nil && b.Until.Before(through) {
			on[b.Until.AddDays(1)] = true
		}
	}
	slices.SortFunc(p.Blocks, func(a, b BlockUse) int {
		return cmp.Or(a.From.compare(b.From), cmp.Compare(a.ID, b.ID))
	})
	order := []*BlockUse{} // the order they are used in
	for i := range p.Blocks {
		order = append(order, &p.Blocks[i])
	}
	slices.SortStableFunc(order, func(a, b *BlockUse) int {
		switch {
		case a.Until == nil && b.Until == nil:
			return 0
		case a.Until == nil:
			return 1
		case b.Until == nil:
			return -1
		}
		return a.Until.compare(*b.Until)
	})
	dates := []Date{}
	for d := range on {
		dates = append(dates, d)
	}
	slices.SortFunc(dates, Date.compare)

	month := func(m Month) *PrepaidMonth {
		if n := len(p.Months); n == 0 || p.Months[n-1].Month != m {
			p.Months = append(p.Months, PrepaidMonth{Month: m})
		}
		return &p.Months[len(p.Months)-1]
	}
	for _, d := range dates {
		var expired Minutes
		for _, b := range order {
			if b.Left > 0 && b.Until != nil && b.Until.Before(d) {
				expired += b.Left
				b.Expired, b.Left = b.Left, 0
			}
		}
		if expired > 0 {
			p.Left -= expired
			p.Expired += expired
			m := month(d.AddDays(-1).In())
			m.Expired += expired
			m.Left = p.Left - p.Over
		}

		var added Minutes
		for i := range p.Blocks {
			if b := &p.Blocks[i]; b.From == d {
				b.Left = b.Minutes
				added += b.Minutes
			}
		}
		if added > 0 {
			p.Since, p.Pool, p.Used, p.Expired, p.Missed = &d, p.Left+added, p.Over, 0, 0
			p.Left += added
			m := month(d.In())
			m.Added += added
		}
		// Whatever was owed, and then this day's own time.
		if need := p.Over + worked[d]; need > 0 && (added > 0 || worked[d] > 0) {
			p.Used += worked[d]
			for _, b := range order {
				if b.Until != nil && b.Until.Before(d) {
					continue
				}
				n := min(b.Left, need)
				b.Left -= n
				p.Left -= n
				need -= n
			}
			p.Over = need
			if worked[d] > 0 {
				p.Missed = p.Expired
				month(d.In()).Used += worked[d]
			}
		}
		if n := len(p.Months); n > 0 {
			p.Months[n-1].Left = p.Left - p.Over
		}
		if each != nil && !each(d, &p, expired) {
			break
		}
	}
	return p
}

const (
	lookBack   = 84  // days that the pace of prepaid hours comes from
	lookAhead  = 366 // days that it is followed for
	leastSpan  = 10  // working days before there is a pace
	worthwhile = 30  // minutes that expire, to be worth a mention
)

// Lasting is when prepaid hours run out at the pace of the last twelve weeks.
type Lasting struct {
	Basis Basis
	From  Date // the first day to ask again, if it is TooEarly

	Worked Minutes // the time that the pace comes from
	Days   int     // working days

	// Whichever comes first: the day they are used up, or some expiring unused.
	// Neither is set if that is more than a year away.
	Until    *Date
	Unused   Minutes
	UnusedOn *Date
}

// Last follows an agreement's blocks into the future. start is its first day.
func Last(blocks []Block, start Date, end *Date, used map[Date]Minutes, today Date) Lasting {
	from := today.AddDays(-lookBack)
	if start.After(from) {
		from = start
	}
	l := Lasting{Days: Workdays(from, today.AddDays(-1))}
	if l.Days < leastSpan {
		l.Basis, l.From = TooEarly, waitFor(from, leastSpan)
		return l
	}
	days, ahead := []Day{}, Minutes(0)
	filled := map[Date]Minutes{}
	for d, n := range used {
		days = append(days, Day{Worked: d, Minutes: n})
		filled[d] = n
		if !d.Before(today) {
			ahead += n
		}
	}
	var on int
	if l.Worked, on = pace(days, from, today); on < leastWorked {
		l.Basis = TooLittle
		return l
	}
	through := today.AddDays(lookAhead)
	var gone int64
	var filledIn Minutes
	for d := today; !d.After(through); d = d.AddDays(1) {
		if !isWorkday(d) {
			continue
		}
		gone++
		// What is already logged ahead comes out of the days to come.
		due := Minutes(int64(l.Worked)*gone/int64(l.Days)) - ahead
		if due > filledIn {
			filled[d] += due - filledIn
			filledIn = due
		}
	}
	draw(blocks, end, filled, through, func(d Date, p *Prepaid, expired Minutes) bool {
		if d.Before(today) || d == today && expired > 0 {
			return true
		}
		if expired >= worthwhile {
			lost := d.AddDays(-1)
			l.Unused, l.UnusedOn = RoundHours(expired), &lost
			if l.Unused == 0 {
				l.Unused = expired
			}
			return false
		}
		if p.Left == 0 {
			l.Until = &d
			if expired > 0 && p.Over >= filled[d] { // the last few minutes went the day before
				l.Until = new(d.AddDays(-1))
			}
			return false
		}
		return true
	})
	return l
}
