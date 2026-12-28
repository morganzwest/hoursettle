// Package billing works out what a client owes under an agreement.
//
// It is plain calculation: no database, no HTTP and no clock. Callers pass in
// an agreement and the billable minutes used each month, and get back every
// settlement window with the figures needed to explain the bill.
package billing

import (
	"errors"
	"fmt"
)

// Minutes is a length of time in whole minutes.
type Minutes int64

// Hours returns h whole hours.
func Hours(h int64) Minutes { return Minutes(h * 60) }

// Pence is an amount of money in whole pence.
type Pence int64

// Overage says what happens to time used beyond the allowance.
type Overage int

const (
	// BillOverage charges it at the overage rate.
	BillOverage Overage = iota
	// AbsorbOverage records it but does not charge for it.
	AbsorbOverage
)

// Unused says what happens to allowance left over when a window ends.
type Unused int

const (
	// ExpireUnused drops it.
	ExpireUnused Unused = iota
	// CarryUnused moves it into the next window, up to Agreement.CarryCap.
	CarryUnused
)

// Terms are the figures in force from a date until the next Terms begin.
type Terms struct {
	From        Date
	MonthlyFee  Pence
	Allowance   Minutes // per full month
	OverageRate Pence   // per hour
}

// Agreement describes how a client is charged.
//
// The usual types are all settings of the same calculation:
//
//	Pay as you go    no fee, no allowance, WindowMonths 1
//	Fixed retainer   a fee, Unlimited
//	Monthly hours    WindowMonths 1, ExpireUnused
//	Rollover         WindowMonths 1, CarryUnused
//	Averaged hours   WindowMonths 2 to 12
type Agreement struct {
	Start Date
	End   *Date // last day covered, or nil if open-ended

	// Terms must be in date order, and the first must begin on Start.
	Terms []Terms

	// Unlimited means hours are recorded but never measured or charged for.
	Unlimited bool

	// WindowMonths is how many months are averaged before settling, 1 to 12.
	// Windows are fixed blocks counted from the month containing Start.
	WindowMonths int

	Overage  Overage
	Unused   Unused
	CarryCap *Minutes // nil means no cap

	// AllowanceOverrides replaces the calculated allowance for a month.
	AllowanceOverrides map[Month]Minutes

	// Extras are the hours over that the client agreed to, oldest first.
	Extras []Extra

	// InvoicedFrom is the first month that is charged for here. Those before
	// it were invoiced somewhere else: their hours count, and nothing is
	// charged for them. A window that began before it and ends after settles as
	// usual, because what it comes to is only known at its end.
	InvoicedFrom *Month
}

// Elsewhere reports whether a month was invoiced somewhere else.
func (a Agreement) Elsewhere(m Month) bool {
	return a.InvoicedFrom != nil && m.Before(*a.InvoicedFrom)
}

// Validate reports every problem with the agreement.
func (a Agreement) Validate() error {
	var errs []error
	add := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }

	if !a.Start.valid() {
		add("start date %s is not a real date", a.Start)
	}
	if a.End != nil {
		if !a.End.valid() {
			add("end date %s is not a real date", *a.End)
		} else if a.End.Before(a.Start) {
			add("end date %s is before start date %s", *a.End, a.Start)
		}
	}
	if a.WindowMonths < 1 || a.WindowMonths > 12 {
		add("window must be 1 to 12 months, got %d", a.WindowMonths)
	}
	if a.Overage != BillOverage && a.Overage != AbsorbOverage {
		add("unknown overage setting %d", a.Overage)
	}
	if a.Unused != ExpireUnused && a.Unused != CarryUnused {
		add("unknown unused hours setting %d", a.Unused)
	}
	if a.CarryCap != nil && *a.CarryCap < 0 {
		add("carry cap cannot be negative")
	}
	for m, allowance := range a.AllowanceOverrides {
		if allowance < 0 {
			add("allowance override for %s cannot be negative", m)
		}
	}

	if len(a.Terms) == 0 {
		add("agreement has no terms")
	}
	for i, t := range a.Terms {
		if !t.From.valid() {
			add("terms date %s is not a real date", t.From)
		}
		if i == 0 && t.From != a.Start {
			add("first terms begin %s, but the agreement starts %s", t.From, a.Start)
		}
		if i > 0 && !t.From.After(a.Terms[i-1].From) {
			add("terms from %s are out of order", t.From)
		}
		if t.MonthlyFee < 0 || t.Allowance < 0 || t.OverageRate < 0 {
			add("terms from %s contain a negative figure", t.From)
		}
	}
	return errors.Join(errs...)
}

// Covers reports whether any day of m falls within the agreement.
func (a Agreement) Covers(m Month) bool {
	return !m.Before(a.Start.In()) && (a.End == nil || !m.After(a.End.In()))
}

// prorated adds up a monthly figure over the days of m that the agreement
// covers, using whichever terms were in force on each day.
func (a Agreement) prorated(m Month, figure func(Terms) int64) int64 {
	var total int64
	for i, t := range a.Terms {
		first, last := m.First(), m.Last()
		if t.From.After(first) {
			first = t.From
		}
		if a.End != nil && a.End.Before(last) {
			last = *a.End
		}
		if i+1 < len(a.Terms) {
			if final := a.Terms[i+1].From.AddDays(-1); final.Before(last) {
				last = final
			}
		}
		if last.Before(first) {
			continue
		}
		total += figure(t) * int64(last.Day-first.Day+1)
	}
	return divRound(total, int64(m.Days()))
}

func (a Agreement) allowance(m Month) Minutes {
	if override, ok := a.AllowanceOverrides[m]; ok {
		return override
	}
	return Minutes(a.prorated(m, func(t Terms) int64 { return int64(t.Allowance) }))
}

func (a Agreement) fee(m Month) Pence {
	if a.Elsewhere(m) {
		return 0
	}
	return Pence(a.prorated(m, func(t Terms) int64 { return int64(t.MonthlyFee) }))
}

// OverageRate returns the rate in force on d.
func (a Agreement) OverageRate(d Date) Pence {
	var rate Pence
	for _, t := range a.Terms {
		if t.From.After(d) {
			break
		}
		rate = t.OverageRate
	}
	return rate
}

// Charge returns the price of a length of time at an hourly rate, to the
// nearest penny.
func Charge(m Minutes, hourly Pence) Pence {
	return Pence(divRound(int64(m)*int64(hourly), 60))
}

// Tax returns the tax on an amount at a rate in hundredths of a percent, to
// the nearest penny.
func Tax(amount Pence, basisPoints int64) Pence {
	return Pence(divRound(int64(amount)*basisPoints, 100_00))
}

// divRound divides non-negative n by d, rounding halves up.
func divRound(n, d int64) int64 { return (n + d/2) / d }
