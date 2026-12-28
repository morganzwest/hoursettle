package billing

import (
	"slices"
	"testing"
)

func TestShare(t *testing.T) {
	for _, c := range []struct {
		amount  Pence
		weights []Pence
		want    []Pence
	}{
		{100, []Pence{1, 1, 1}, []Pence{33, 33, 34}},
		{-100, []Pence{1, 1, 1}, []Pence{-33, -33, -34}},
		{50, []Pence{300, 0, 100}, []Pence{37, 0, 13}},
		{50, []Pence{0, 0}, []Pence{50, 0}},
		{50, nil, []Pence{}},
		{0, []Pence{5}, []Pence{0}},
		{MostCharged, []Pence{MostCharged, MostCharged}, []Pence{MostCharged / 2, MostCharged / 2}},
	} {
		if got := Share(c.amount, c.weights); !slices.Equal(got, c.want) {
			t.Errorf("Share(%d, %v) = %v, want %v", c.amount, c.weights, got, c.want)
		}
	}
}
