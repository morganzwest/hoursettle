package billing

import "time"

// Stretch is the part of a week that falls in one month: usually all of it,
// from Monday to Sunday. Weeks are approved in stretches, so that closing a
// month never waits for a week that has not ended.
type Stretch struct{ First, Last Date }

// Monday returns the first day of d's week.
func Monday(d Date) Date { return d.AddDays(-int(d.Time().Weekday()+6) % 7) }

// StretchOf returns the stretch that d is in.
func StretchOf(d Date) Stretch {
	s := Stretch{Monday(d), Monday(d).AddDays(6)}
	if first := d.In().First(); s.First.Before(first) {
		s.First = first
	}
	if last := d.In().Last(); s.Last.After(last) {
		s.Last = last
	}
	return s
}

// Stretches returns the one or two stretches in the week that d is in.
func Stretches(d Date) []Stretch {
	s := StretchOf(Monday(d))
	if end := Monday(d).AddDays(6); s.Last != end {
		return []Stretch{s, StretchOf(end)}
	}
	return []Stretch{s}
}

// HasWorkday reports whether any of the stretch is from Monday to Friday.
func (s Stretch) HasWorkday() bool {
	return s.First.Time().Weekday() != time.Saturday && s.First.Time().Weekday() != time.Sunday
}
