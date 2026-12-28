package billing

// Extra is time beyond what a window includes that the client agreed to pay
// for. It adds nothing to the window. It fixes the price of hours that turn out
// to be over.
type Extra struct {
	Month    Month   // the window it is for is the one with this month in it
	Included Minutes // what that window included when the client was asked
	Minutes  Minutes
	Rate     Pence // per hour
}

// Part is some of the time a window is over, at one price.
type Part struct {
	Minutes Minutes
	Rate    Pence // per hour
	Amount  Pence
	Agreed  bool // the client agreed to it as an Extra
}

// Included is the time the window allows, with anything carried in.
func (w Window) Included() Minutes {
	total := w.CarriedIn
	for _, m := range w.Months {
		total += m.Allowed
	}
	return total
}

// Split prices the time that is billed, less any that is waived. Agreed time
// comes first, oldest agreement first, at the rate agreed or the window's if
// that is lower. Whatever nobody agreed to is last, and is waived first.
//
// An hour is agreed only if it is beyond what the window included when the
// client was asked, as well as what it includes now. If fewer were included when
// they agreed to more, what they agreed to before comes straight after those too.
func (w Window) Split(waived Minutes) []Part {
	from, used := w.Included(), w.Included()+w.Billed
	other := w.Billed
	var parts []Part
	for i, e := range w.extras {
		for _, later := range w.extras[i+1:] {
			e.Included = min(e.Included, later.Included)
		}
		from = max(from, e.Included)
		n := min(e.Minutes, used-from)
		if n <= 0 {
			break
		}
		from += n
		other -= n
		rate := min(e.Rate, w.Rate)
		if last := len(parts) - 1; last >= 0 && parts[last].Rate == rate {
			parts[last].Minutes += n
		} else {
			parts = append(parts, Part{Minutes: n, Rate: rate, Agreed: true})
		}
	}
	parts = append(parts, Part{Minutes: other, Rate: w.Rate})
	for i := len(parts) - 1; i >= 0; i-- {
		off := min(waived, parts[i].Minutes)
		waived -= off
		parts[i].Minutes -= off
		if parts[i].Amount = Charge(parts[i].Minutes, parts[i].Rate); parts[i].Minutes == 0 {
			parts = append(parts[:i], parts[i+1:]...)
		}
	}
	return parts
}
