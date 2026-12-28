package billing

import "math"

// Discount is an amount off, or a percentage off in basis points.
type Discount struct {
	Amount  Pence
	Percent int64
}

// MostCharged is the most an invoice can come to before tax, which keeps every
// sum far from overflowing.
const MostCharged Pence = 1_000_000_000_00

// Discounts works out what each discount takes off, in order. A percentage is
// of all the charges. None takes more than there is left, so the charges less
// the discounts is never below zero. It reports whether they fit: that they
// ask for no more than the charges, before rounding.
func Discounts(charges Pence, list []Discount) (off []Pence, fit bool) {
	off = make([]Pence, len(list))
	left, percent, amount := charges, int64(0), Pence(0)
	for i, d := range list {
		ask := d.Amount
		if d.Percent > 0 {
			ask, percent = Pence(divRound(int64(charges)*d.Percent, 10000)), percent+d.Percent
		} else if amount += ask; amount < 0 {
			amount = math.MaxInt64
		}
		off[i] = min(ask, left)
		left -= off[i]
	}
	if percent > 10000 || amount > charges {
		return off, false
	}
	return off, int64(amount)*10000+int64(charges)*percent <= int64(charges)*10000
}
