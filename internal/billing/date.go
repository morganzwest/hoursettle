package billing

import (
	"fmt"
	"time"
)

// Month is a calendar month.
type Month struct {
	Year  int
	Month time.Month
}

// Add returns the month n months after m. n may be negative.
func (m Month) Add(n int) Month {
	t := time.Date(m.Year, m.Month+time.Month(n), 1, 0, 0, 0, 0, time.UTC)
	return Month{t.Year(), t.Month()}
}

// Sub returns the number of months from other to m.
func (m Month) Sub(other Month) int {
	return (m.Year-other.Year)*12 + int(m.Month-other.Month)
}

// Before reports whether m is earlier than other.
func (m Month) Before(other Month) bool { return m.Sub(other) < 0 }

// After reports whether m is later than other.
func (m Month) After(other Month) bool { return m.Sub(other) > 0 }

// Days returns the number of days in the month.
func (m Month) Days() int {
	return time.Date(m.Year, m.Month+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

func (m Month) first() Date { return Date{m.Year, m.Month, 1} }
func (m Month) last() Date  { return Date{m.Year, m.Month, m.Days()} }

func (m Month) String() string { return fmt.Sprintf("%04d-%02d", m.Year, int(m.Month)) }

// Date is a calendar date with no time or time zone, so an entry can never
// slip into a neighbouring month because of where the server runs.
type Date struct {
	Year  int
	Month time.Month
	Day   int
}

// In returns the month containing d.
func (d Date) In() Month { return Month{d.Year, d.Month} }

// Before reports whether d is earlier than other.
func (d Date) Before(other Date) bool { return d.time().Before(other.time()) }

// After reports whether d is later than other.
func (d Date) After(other Date) bool { return d.time().After(other.time()) }

func (d Date) String() string {
	return fmt.Sprintf("%04d-%02d-%02d", d.Year, int(d.Month), d.Day)
}

func (d Date) addDays(n int) Date {
	t := d.time().AddDate(0, 0, n)
	return Date{t.Year(), t.Month(), t.Day()}
}

func (d Date) time() time.Time {
	return time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, time.UTC)
}

func (d Date) valid() bool {
	t := d.time()
	return t.Year() == d.Year && t.Month() == d.Month && t.Day() == d.Day
}
