package billing

import (
	"reflect"
	"testing"
)

func TestDiscounts(t *testing.T) {
	for _, c := range []struct {
		name    string
		charges Pence
		list    []Discount
		off     []Pence
		fit     bool
	}{
		{"none", 100, nil, []Pence{}, true},
		{"an amount", 1000, []Discount{{Amount: 250}}, []Pence{250}, true},
		{"a percentage rounds to the nearest penny", 1005, []Discount{{Percent: 1000}}, []Pence{101}, true},
		{"a percentage is of the charges, not of what is left", 1000, []Discount{{Amount: 500}, {Percent: 1000}}, []Pence{500, 100}, true},
		{"everything", 99999, []Discount{{Percent: 10000}}, []Pence{99999}, true},
		{"halves of an odd penny do not go below zero", 101, []Discount{{Percent: 5000}, {Percent: 5000}}, []Pence{51, 50}, true},
		{"too much takes only what is there", 20000, []Discount{{Amount: 50000}}, []Pence{20000}, false},
		{"too much between them", 1000, []Discount{{Amount: 600}, {Percent: 5000}}, []Pence{600, 400}, false},
		{"over by less than a penny", 101, []Discount{{Percent: 9999}, {Amount: 1}}, []Pence{101, 0}, false},
		{"nothing to take from", 0, []Discount{{Amount: 1}, {Percent: 10}}, []Pence{0, 0}, false},
		{"a percentage of nothing", 0, []Discount{{Percent: 1000}}, []Pence{0}, true},
		{"more than a number can hold", MostCharged, []Discount{{Amount: 1<<63 - 1}, {Amount: 1<<63 - 1}}, []Pence{MostCharged, 0}, false},
	} {
		off, fit := Discounts(c.charges, c.list)
		if !reflect.DeepEqual(off, c.off) || fit != c.fit {
			t.Errorf("%s: got %v, %t, want %v, %t", c.name, off, fit, c.off, c.fit)
		}
		left := c.charges
		for _, n := range off {
			left -= n
		}
		if left < 0 {
			t.Errorf("%s: %d is below zero", c.name, left)
		}
	}
}
