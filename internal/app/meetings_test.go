package app

import "testing"

func TestForgettingACalendar(t *testing.T) {
	r := newCalendarReader(nil)
	first, second := &keptCalendar{}, &keptCalendar{}
	r.keep(1, first)
	r.keep(1, second)
	if first.drop.Stop() {
		t.Error("one that was replaced is held until its timer runs out")
	}
	r.keep(2, &keptCalendar{})
	r.forget(1)
	if second.drop.Stop() {
		t.Error("so is one that was removed")
	}
	if r.forgetAll(); len(r.kept) > 0 {
		t.Error("not all forgotten")
	}
}
