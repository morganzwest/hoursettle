package billing

import (
	"errors"
	"fmt"
)

// ErrOutsideAgreement means time was recorded in a month the agreement does
// not cover.
var ErrOutsideAgreement = errors.New("time recorded outside the agreement")

// MonthLine is one month's figures within a window.
type MonthLine struct {
	Month    Month
	Fee      Pence // invoiced every month, whatever the window
	Allowed  Minutes
	Used     Minutes
	Variance Minutes // Used less Allowed: positive is over
	Balance  Minutes // running total for the window, including CarriedIn
}

// Window is a run of months settled together.
type Window struct {
	First, Last Month
	Months      []MonthLine

	// CarriedIn is unused time brought in from the previous window.
	CarriedIn Minutes

	// Balance is time used, less time allowed, less CarriedIn.
	Balance Minutes

	// Elsewhere means that all of it was invoiced somewhere else, so nothing
	// is Billed however far over it is.
	Elsewhere bool

	// Settled is false while the window still has months to run. The fields
	// below stay zero until then.
	Settled bool

	Billed   Minutes // charged at Rate
	Rate     Pence   // per hour, as in force on the window's last day
	Amount   Pence   // charge for Billed, excluding monthly fees: the sum of Split(0)
	Absorbed Minutes // over, but not charged

	Expired    Minutes // unused and dropped
	CarriedOut Minutes // unused and moved to the next window

	extras []Extra
}

// Settle works through an agreement from its start up to and including the
// month through, and returns each window in order. The last window is left
// unsettled if it has months still to run.
//
// used holds billable minutes by the month they count in, which for late
// entries is not the month they were worked: see CountingMonth. Months after
// through are ignored.
func Settle(a Agreement, used map[Month]Minutes, through Month) ([]Window, error) {
	if err := a.Validate(); err != nil {
		return nil, fmt.Errorf("invalid agreement: %w", err)
	}
	for m, minutes := range used {
		if minutes < 0 {
			return nil, fmt.Errorf("negative time recorded in %s", m)
		}
		if minutes > 0 && !a.Covers(m) {
			return nil, fmt.Errorf("%w: %d minutes in %s", ErrOutsideAgreement, minutes, m)
		}
	}

	var windows []Window
	var carried Minutes
	for first := a.Start.In(); !first.After(through) && a.Covers(first); first = first.Add(a.WindowMonths) {
		w := a.window(first, carried, used, through)
		windows = append(windows, w)
		carried = w.CarriedOut
	}
	return windows, nil
}

func (a Agreement) window(first Month, carriedIn Minutes, used map[Month]Minutes, through Month) Window {
	w := Window{
		First:     first,
		Last:      first.Add(a.WindowMonths - 1),
		CarriedIn: carriedIn,
		Balance:   -carriedIn,
	}
	final := false // the agreement ends in this window
	if a.End != nil && !a.End.In().After(w.Last) {
		w.Last = a.End.In()
		final = true
	}

	for m := w.First; !m.After(w.Last) && !m.After(through); m = m.Add(1) {
		line := MonthLine{Month: m, Fee: a.fee(m), Used: used[m]}
		if !a.Unlimited {
			line.Allowed = a.allowance(m)
			line.Variance = line.Used - line.Allowed
		}
		w.Balance += line.Variance
		line.Balance = w.Balance
		w.Months = append(w.Months, line)
	}

	if w.Last.After(through) {
		return w
	}
	w.Settled, w.Elsewhere = true, a.Elsewhere(w.Last)
	switch {
	case w.Balance > 0 && w.Elsewhere:
	case w.Balance > 0 && a.Overage == AbsorbOverage:
		w.Absorbed = w.Balance
	case w.Balance > 0:
		lastDay := w.Last.Last()
		if final {
			lastDay = *a.End
		}
		w.Billed = w.Balance
		w.Rate = a.OverageRate(lastDay)
		for _, e := range a.Extras {
			if !e.Month.Before(w.First) && !e.Month.After(w.Last) {
				w.extras = append(w.extras, e)
			}
		}
		for _, p := range w.Split(0) {
			w.Amount += p.Amount
		}
	case w.Balance < 0:
		unused := -w.Balance
		if a.Unused == CarryUnused && !final {
			w.CarriedOut = unused
			if a.CarryCap != nil {
				w.CarriedOut = min(unused, *a.CarryCap)
			}
		}
		w.Expired = unused - w.CarriedOut
	}
	return w
}

// CountingMonth returns the month that time worked on a date counts in. Time
// added after its month was closed counts in the next open month, so invoices
// already issued never change.
func CountingMonth(worked Date, closedThrough Month) Month {
	if m := worked.In(); m.After(closedThrough) {
		return m
	}
	return closedThrough.Add(1)
}
