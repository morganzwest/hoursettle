package billing

import (
	"reflect"
	"testing"
)

// supportWindow is one month with 10 hours at £120 for any over.
func supportWindow(t *testing.T, used Minutes, included *Minutes, extras ...Extra) Window {
	t.Helper()
	m := Month{2026, 3}
	a := Agreement{
		Start: m.First(), WindowMonths: 1, Extras: extras,
		Terms: []Terms{{From: m.First(), Allowance: Hours(10), OverageRate: 120_00}},
	}
	if included != nil {
		a.AllowanceOverrides = map[Month]Minutes{m: *included}
	}
	windows, err := Settle(a, map[Month]Minutes{m: used}, m)
	if err != nil {
		t.Fatal(err)
	}
	return windows[0]
}

func TestAgreedHoursFixThePrice(t *testing.T) {
	m := Month{2026, 3}
	extra := func(included, hours int64, rate Pence) Extra { return Extra{m, Hours(included), Hours(hours), rate} }
	agreed := func(hours int64, rate Pence) Part { return Part{Hours(hours), rate, Pence(hours) * rate, true} }
	other := func(hours int64) Part { return Part{Hours(hours), 120_00, Pence(hours) * 120_00, false} }
	eight, twelve := Hours(8), Hours(12)
	for name, c := range map[string]struct {
		used     int64
		included *Minutes
		waived   int64
		extras   []Extra
		want     []Part
	}{
		"nothing agreed":               {used: 14, want: []Part{other(4)}},
		"not over":                     {used: 9, extras: []Extra{extra(10, 8, 100_00)}},
		"some of what was agreed":      {used: 14, extras: []Extra{extra(10, 8, 100_00)}, want: []Part{agreed(4, 100_00)}},
		"more than was agreed":         {used: 20, extras: []Extra{extra(10, 8, 100_00)}, want: []Part{agreed(8, 100_00), other(2)}},
		"the rate has fallen since":    {used: 14, extras: []Extra{extra(10, 8, 150_00)}, want: []Part{agreed(4, 120_00)}},
		"a second request adds":        {used: 25, extras: []Extra{extra(10, 8, 100_00), extra(10, 5, 110_00)}, want: []Part{agreed(8, 100_00), agreed(5, 110_00), other(2)}},
		"two at one rate are one":      {used: 25, extras: []Extra{extra(10, 8, 100_00), extra(10, 5, 100_00)}, want: []Part{agreed(13, 100_00), other(2)}},
		"fewer hours included now":     {used: 12, included: &eight, extras: []Extra{extra(10, 8, 100_00)}, want: []Part{agreed(2, 100_00), other(2)}},
		"all below what was included":  {used: 10, included: &eight, extras: []Extra{extra(10, 8, 100_00)}, want: []Part{other(2)}},
		"fewer when they agreed again": {used: 14, included: &eight, extras: []Extra{extra(10, 4, 100_00), extra(8, 1, 110_00)}, want: []Part{agreed(4, 100_00), agreed(1, 110_00), other(1)}},
		"more hours included now":      {used: 21, included: &twelve, extras: []Extra{extra(10, 8, 100_00)}, want: []Part{agreed(8, 100_00), other(1)}},
		"waived hours were not agreed": {used: 20, waived: 1, extras: []Extra{extra(10, 8, 100_00)}, want: []Part{agreed(8, 100_00), other(1)}},
		"then the last agreed":         {used: 25, waived: 4, extras: []Extra{extra(10, 8, 100_00), extra(10, 5, 110_00)}, want: []Part{agreed(8, 100_00), agreed(3, 110_00)}},
		"everything waived":            {used: 20, waived: 10, extras: []Extra{extra(10, 8, 100_00)}},
		"another month's agreement":    {used: 14, extras: []Extra{{m.Add(1), Hours(10), Hours(8), 100_00}}, want: []Part{other(4)}},
	} {
		t.Run(name, func(t *testing.T) {
			w := supportWindow(t, Hours(c.used), c.included, c.extras...)
			got := w.Split(Hours(c.waived))
			if len(got) == 0 && len(c.want) == 0 {
				return
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}

func TestFollows(t *testing.T) {
	m := Month{2026, 3}
	extra := func(included, hours int64) Extra { return Extra{m, Hours(included), Hours(hours), 100_00} }
	for name, c := range map[string]struct {
		included int64
		extras   []Extra
		want     Minutes
	}{
		"none":                {included: 10},
		"as it was":           {included: 10, extras: []Extra{extra(10, 8), extra(10, 5)}, want: Hours(13)},
		"more included now":   {included: 12, extras: []Extra{extra(10, 8)}, want: Hours(8)},
		"fewer included now":  {included: 8, extras: []Extra{extra(10, 8)}},
		"agreed again since":  {included: 8, extras: []Extra{extra(10, 8), extra(8, 1)}, want: Hours(9)},
		"only the first does": {included: 10, extras: []Extra{extra(10, 2), extra(14, 3)}, want: Hours(2)},
	} {
		if got := Follows(Hours(c.included), c.extras); got != c.want {
			t.Errorf("%s: got %v, want %v", name, got, c.want)
		}
	}
}

// Two prices are rounded each by itself, and the window's amount is what the
// invoice's lines add up to.
func TestAmountIsTheSumOfItsParts(t *testing.T) {
	m := Month{2026, 3}
	w := supportWindow(t, Hours(10)+2, nil, Extra{m, Hours(10), 1, 100_10})
	var sum Pence
	for _, p := range w.Split(0) {
		sum += p.Amount
	}
	if want := Charge(1, 100_10) + Charge(1, 120_00); w.Amount != want || sum != want {
		t.Errorf("amount %d, sum of the parts %d, want %d", w.Amount, sum, want)
	}
}
