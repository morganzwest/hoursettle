package billing

import "testing"

func TestDateText(t *testing.T) {
	var d Date
	if err := d.UnmarshalText([]byte("2028-02-29")); err != nil || d.String() != "2028-02-29" {
		t.Errorf("got %s, %v", d, err)
	}
	if err := d.UnmarshalText([]byte("2026-02-29")); err == nil {
		t.Error("29 February 2026 was accepted")
	}
	var m Month
	if err := m.UnmarshalText([]byte("2026-03")); err != nil || m != mar {
		t.Errorf("got %s, %v", m, err)
	}
	if err := m.UnmarshalText([]byte("March")); err == nil {
		t.Error("a month name was accepted")
	}
	if text, _ := on(mar, 5).MarshalText(); string(text) != "2026-03-05" {
		t.Errorf("date written as %s", text)
	}
}

func TestTaxRoundsToTheNearestPenny(t *testing.T) {
	for amount, want := range map[Pence]Pence{1200_00: 240_00, 2: 0, 3: 1, 0: 0} {
		if got := Tax(amount, 20_00); got != want {
			t.Errorf("tax on %d is %d, want %d", amount, got, want)
		}
	}
}
