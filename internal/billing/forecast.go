package billing

import (
	"slices"
	"time"
)

// Day is time worked on one date. It counts in that date's month, or in a
// later one if the month had been closed.
type Day struct {
	Worked  Date
	Counts  Month
	Minutes Minutes
}

// Basis says whether there is enough to make a forecast from.
type Basis int

const (
	// Enough means the forecast can be used.
	Enough Basis = iota
	// TooEarly means that not enough of the period has gone.
	TooEarly
	// TooLittle means that people have worked on too few days.
	TooLittle
)

const (
	leastWorked = 3  // days with work on them, before a pace means anything
	mostWaited  = 15 // working days before a forecast is made, in a long window
)

// Forecast is where a window will end if work goes on at the same pace.
type Forecast struct {
	Basis Basis
	From  Date // the first day to ask again, if it is TooEarly
	Until Date // the window's last day

	// Worked is the time that the pace comes from, over Days working days.
	Worked Minutes
	Days   int

	// Window is how it would settle. If there is not Enough to go on it holds
	// only what is logged.
	Window Window
}

// Workdays counts Monday to Friday between two dates, with both of them.
func Workdays(from, to Date) int {
	n := 0
	for d := from; !d.After(to); d = d.AddDays(1) {
		if isWorkday(d) {
			n++
		}
	}
	return n
}

func isWorkday(d Date) bool {
	day := d.Time().Weekday()
	return day != time.Saturday && day != time.Sunday
}

// waitFor returns the first day on which this many working days have gone.
func waitFor(from Date, workdays int) Date {
	d := from
	for ; workdays > 0; d = d.AddDays(1) {
		if isWorkday(d) {
			workdays--
		}
	}
	return d
}

// pace adds up the time worked in a run of finished days.
func pace(days []Day, from, before Date) (worked Minutes, on int) {
	seen := map[Date]bool{}
	for _, d := range days {
		if d.Minutes > 0 && !d.Worked.Before(from) && d.Worked.Before(before) {
			worked += d.Minutes
			seen[d.Worked] = true
		}
	}
	return worked, len(seen)
}

// Project fills the rest of the window that today falls in with time at the
// pace so far, and settles it. today must be covered by the agreement. days
// holds the days behind used, or at least those that count in that window.
func Project(a Agreement, used map[Month]Minutes, days []Day, today Date) (Forecast, error) {
	windows, err := Settle(a, used, today.In())
	if err != nil {
		return Forecast{}, err
	}
	now := windows[len(windows)-1]
	days = slices.DeleteFunc(slices.Clone(days), func(d Day) bool { return d.Counts.Before(now.First) || d.Counts.After(now.Last) })
	first := now.First.First()
	if a.Start.After(first) {
		first = a.Start
	}
	f := Forecast{Until: now.Last.Last()}
	if a.End != nil && a.End.Before(f.Until) {
		f.Until = *a.End
	}
	settle := func(extra Minutes) error {
		filled := map[Month]Minutes{}
		for m, n := range used {
			filled[m] = n
		}
		filled[now.Last] += extra
		windows, err := Settle(a, filled, now.Last)
		if err == nil {
			f.Window = windows[len(windows)-1]
		}
		return err
	}
	if err := settle(0); err != nil {
		return f, err
	}

	total := Workdays(first, f.Until)
	f.Days = Workdays(first, today.AddDays(-1))
	needed := max(1, min((total+3)/4, mostWaited))
	if f.Days < needed {
		f.Basis, f.From = TooEarly, waitFor(first, needed)
		return f, nil
	}
	var on int
	if f.Worked, on = pace(days, first, today); on < leastWorked {
		f.Basis = TooLittle
		return f, nil
	}
	var ahead Minutes
	for _, d := range days {
		if !d.Worked.Before(today) {
			ahead += d.Minutes
		}
	}
	extra := max(0, Minutes(divRound(int64(f.Worked)*int64(total-f.Days), int64(f.Days)))-ahead)
	// To a whole hour, so that every figure from it agrees with the others.
	balance := f.Window.Balance + extra
	extra = max(0, extra+RoundHours(balance)-balance)
	return f, settle(extra)
}

// RoundHours rounds to a whole hour.
func RoundHours(m Minutes) Minutes {
	if m < 0 {
		return -RoundHours(-m)
	}
	return Minutes(divRound(int64(m), 60)) * 60
}
