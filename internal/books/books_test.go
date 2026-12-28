package books

import (
	"encoding/json"
	"testing"

	"github.com/morganzwest/hoursettle/internal/billing"
)

func TestShareTax(t *testing.T) {
	for _, rate := range []int64{0, 500, 1750, 2000} {
		for _, amounts := range [][]billing.Pence{{1}, {1000_01, 333_33}, {333, 333, 333}, {99, 1, 0, 50_000}, {7, 7, 7, 7, 7, 7, 7}} {
			var total, shared billing.Pence
			for _, a := range amounts {
				total += a
			}
			tax := billing.Tax(total, rate)
			for i, s := range ShareTax(amounts, tax) {
				shared += s
				// No share is more than a penny from what the line alone would give.
				if d := s - billing.Tax(amounts[i], rate); d < -1 || d > 1 {
					t.Errorf("%v at %d: line %d has %d", amounts, rate, i, s)
				}
			}
			if shared != tax {
				t.Errorf("%v at %d: shares add up to %d, not %d", amounts, rate, shared, tax)
			}
		}
	}
}

func TestPence(t *testing.T) {
	for in, want := range map[string]pence{"12": 1200, "12.5": 1250, "12.50": 1250, "12.3400": 1234, "0.1": 10, "-3.05": -305, `"7.99"`: 799, "1.005": 101, "null": 0, "0.29": 29, "1234567.89": 123456789} {
		var got pence
		if err := json.Unmarshal([]byte(in), &got); err != nil || got != want {
			t.Errorf("%s: got %d %v, want %d", in, got, err, want)
		}
	}
	for in, want := range map[pence]string{0: "0.00", 5: "0.05", 123456: "1234.56", -305: "-3.05"} {
		if got, _ := json.Marshal(in); string(got) != want {
			t.Errorf("%d: got %s, want %s", in, got, want)
		}
	}
	if json.Unmarshal([]byte("1e5"), new(pence)) == nil {
		t.Error("1e5 was read")
	}
}

func TestBasisPoints(t *testing.T) {
	for in, want := range map[json.Number]int64{"20": 2000, "20.0000": 2000, "17.5": 1750, "5.25": 525, "0": 0} {
		if got, ok := basisPoints(in); !ok || got != want {
			t.Errorf("%s: got %d %v", in, got, ok)
		}
	}
	if _, ok := basisPoints("6.6667"); ok {
		t.Error("a rate that is too fine was read")
	}
}
