package billing

// Outcome is what an agreement comes to over some months.
type Outcome struct {
	Months []OutcomeMonth

	Fees  Pence
	Extra Pence // for hours over
	Used  Minutes

	Billed   Minutes // over, and charged
	Absorbed Minutes // over, and not charged
	Expired  Minutes // unused
	Carried  Minutes // unused, and there for the months after

	// Cut is true if the last window was settled before it had run its course.
	Cut bool
}

// OutcomeMonth is one month of an Outcome.
type OutcomeMonth struct {
	Month Month
	Used  Minutes
	Fee   Pence
	Extra Pence
}

// Total is everything charged, before tax.
func (o Outcome) Total() Pence { return o.Fees + o.Extra }

// Replay works out what an agreement comes to over the months from and to, as
// if it had begun and ended with them. Two agreements replayed over the same
// months can be compared: neither has time carried in, a month's allowance set
// by hand, hours agreed on top, or a bill that is still to come. Months that
// were invoiced elsewhere count like any other.
func Replay(a Agreement, used map[Month]Minutes, from, to Month) (Outcome, error) {
	start, end := from.First(), to.Last()
	if a.Start.After(start) {
		start = a.Start
	}
	cut := a.End == nil || a.End.After(end)
	if !cut {
		end = *a.End
	}
	r := a
	r.Start, r.End, r.Terms, r.AllowanceOverrides, r.Extras, r.InvoicedFrom = start, &end, nil, nil, nil, nil
	for _, t := range a.Terms {
		switch {
		case t.From.After(end):
		case !t.From.After(start):
			t.From = start
			r.Terms = []Terms{t}
		default:
			r.Terms = append(r.Terms, t)
		}
	}
	some := map[Month]Minutes{}
	for m, n := range used {
		if r.Covers(m) {
			some[m] = n
		}
	}

	var out Outcome
	windows, err := Settle(r, some, to)
	for _, w := range windows {
		for _, m := range w.Months {
			line := OutcomeMonth{Month: m.Month, Used: m.Used, Fee: m.Fee}
			if m.Month == w.Last {
				line.Extra = w.Amount
			}
			out.Months = append(out.Months, line)
			out.Used += m.Used
			out.Fees += m.Fee
		}
		out.Extra += w.Amount
		out.Billed += w.Billed
		out.Absorbed += w.Absorbed
		out.Expired += w.Expired
		out.Cut = cut && !a.Unlimited && w.Last.Sub(w.First)+1 < a.WindowMonths
	}
	if err == nil && cut && !out.Cut && r.Unused == CarryUnused {
		// It goes on, so what it carries has not gone.
		r.End = a.End
		if windows, err = Settle(r, some, to); err == nil {
			last := windows[len(windows)-1]
			out.Carried, out.Expired = last.CarriedOut, out.Expired-last.CarriedOut
		}
	}
	return out, err
}
