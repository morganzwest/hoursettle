package billing

import (
	"fmt"
	"testing"
)

func TestStretches(t *testing.T) {
	date := func(s string) (d Date) {
		if err := d.UnmarshalText([]byte(s)); err != nil {
			t.Fatal(err)
		}
		return d
	}
	for day, want := range map[string]string{
		"2026-03-18": "2026-03-16 2026-03-22 true",
		"2026-03-16": "2026-03-16 2026-03-22 true",
		"2026-03-22": "2026-03-16 2026-03-22 true",
		"2026-04-01": "2026-03-30 2026-03-31 true, 2026-04-01 2026-04-05 true",
		"2026-05-31": "2026-05-25 2026-05-31 true",
		"2026-02-01": "2026-01-26 2026-01-31 true, 2026-02-01 2026-02-01 false", // the month begins on a Sunday
		"2026-08-01": "2026-07-27 2026-07-31 true, 2026-08-01 2026-08-02 false",
		"2027-01-01": "2026-12-28 2026-12-31 true, 2027-01-01 2027-01-03 true",
	} {
		got := ""
		for i, s := range Stretches(date(day)) {
			if i > 0 {
				got += ", "
			}
			got += fmt.Sprint(s.First, " ", s.Last, " ", s.HasWorkday())
			if StretchOf(s.First) != s || StretchOf(s.Last) != s {
				t.Errorf("%v is not its own stretch", s)
			}
		}
		if got != want {
			t.Errorf("%s: got %s, want %s", day, got, want)
		}
	}
}
