package billing

import "math/bits"

// Share divides an amount in proportion to the weights, which are not below
// zero. The shares always add up to the amount. If every weight is zero, the
// first takes it all.
func Share(amount Pence, weights []Pence) []Pence {
	out := make([]Pence, len(weights))
	var total uint64
	for _, w := range weights {
		total += uint64(w)
	}
	if len(out) == 0 || total == 0 {
		if len(out) > 0 {
			out[0] = amount
		}
		return out
	}
	sign := Pence(1)
	if amount < 0 {
		sign, amount = -1, -amount
	}
	var sum uint64
	var given Pence
	for i, w := range weights {
		// What everyone so far should have had, so that rounding never builds up.
		sum += uint64(w)
		hi, lo := bits.Mul64(uint64(amount), sum)
		so, _ := bits.Div64(hi, lo, total)
		out[i] = sign * (Pence(so) - given)
		given = Pence(so)
	}
	return out
}
