package billing

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"
)

var (
	jan = Month{2026, time.January}
	feb = Month{2026, time.February}
	mar = Month{2026, time.March}
	apr = Month{2026, time.April}
	may = Month{2026, time.May}
	jun = Month{2026, time.June}
)

func on(m Month, day int) Date { return Date{m.Year, m.Month, day} }

func ptr[T any](v T) *T { return &v }

// harbour is the example client: 10 hours a month for £1,000, averaged over
// 3 months, with overage at £100 an hour.
func harbour(changes ...func(*Agreement)) Agreement {
	a := Agreement{
		Start:        on(jan, 1),
		WindowMonths: 3,
		Terms: []Terms{{
			From:        on(jan, 1),
			MonthlyFee:  1000_00,
			Allowance:   Hours(10),
			OverageRate: 100_00,
		}},
	}
	for _, change := range changes {
		change(&a)
	}
	return a
}

// hours lays out whole hours used in consecutive months from January.
func hours(used ...int64) map[Month]Minutes {
	m := map[Month]Minutes{}
	for i, h := range used {
		m[jan.Add(i)] = Hours(h)
	}
	return m
}

func settle(t *testing.T, a Agreement, used map[Month]Minutes, through Month) []Window {
	t.Helper()
	windows, err := Settle(a, used, through)
	if err != nil {
		t.Fatalf("Settle: %v", err)
	}
	return windows
}

func TestSettle(t *testing.T) {
	// result is how a settled window turned out, in hours.
	type result struct {
		last                                  Month
		billed, absorbed, expired, carriedOut int64
	}
	carry := func(a *Agreement) { a.Unused = CarryUnused }
	window := func(n int) func(*Agreement) { return func(a *Agreement) { a.WindowMonths = n } }
	ends := func(d Date) func(*Agreement) { return func(a *Agreement) { a.End = &d } }

	tests := []struct {
		name      string
		agreement Agreement
		used      map[Month]Minutes
		through   Month
		want      []result
	}{
		{"over on average", harbour(), hours(9, 15, 8), mar,
			[]result{{last: mar, billed: 2}}},
		{"exactly on average", harbour(), hours(9, 15, 6), mar,
			[]result{{last: mar}}},
		{"under on average", harbour(), hours(9, 15, 4), mar,
			[]result{{last: mar, expired: 2}}},
		{"under, unused carries and offsets the next window",
			harbour(carry), hours(9, 15, 4, 10, 10, 15), jun,
			[]result{{last: mar, carriedOut: 2}, {last: jun, billed: 3}}},
		{"under, carry capped at 1 hour",
			harbour(carry, func(a *Agreement) { a.CarryCap = ptr(Hours(1)) }), hours(9, 15, 4), mar,
			[]result{{last: mar, expired: 1, carriedOut: 1}}},
		{"overage resets to zero for the next window",
			harbour(), hours(9, 15, 8, 10, 10, 10), jun,
			[]result{{last: mar, billed: 2}, {last: jun}}},

		{"1-month window, unused expires", harbour(window(1)), hours(9, 15, 8), mar,
			[]result{{last: jan, expired: 1}, {last: feb, billed: 5}, {last: mar, expired: 2}}},
		{"1-month window, unused carries", harbour(window(1), carry), hours(9, 15, 8), mar,
			[]result{{last: jan, carriedOut: 1}, {last: feb, billed: 4}, {last: mar, carriedOut: 2}}},
		{"unused carries through several quiet windows", harbour(window(1), carry), hours(9, 9, 13), mar,
			[]result{{last: jan, carriedOut: 1}, {last: feb, carriedOut: 2}, {last: mar, billed: 1}}},

		{"overage absorbed",
			harbour(func(a *Agreement) { a.Overage = AbsorbOverage }), hours(9, 15, 8), mar,
			[]result{{last: mar, absorbed: 2}}},
		{"allowance rises to 15 from February",
			harbour(func(a *Agreement) {
				a.Terms = append(a.Terms, Terms{From: on(feb, 1), Allowance: Hours(15)})
			}), hours(9, 15, 8), mar,
			[]result{{last: mar, expired: 8}}},
		{"ends early, over", harbour(ends(on(feb, 28))), hours(9, 15), mar,
			[]result{{last: feb, billed: 4}}},
		{"ends early, unused cannot carry anywhere", harbour(carry, ends(on(feb, 28))), hours(9, 9), mar,
			[]result{{last: feb, expired: 2}}},
		{"ends exactly at the end of a window", harbour(ends(on(mar, 31))), hours(9, 15, 8), jun,
			[]result{{last: mar, billed: 2}}},

		{"pay as you go",
			harbour(window(1), func(a *Agreement) { a.Terms[0].Allowance = 0 }), hours(3, 0, 4), mar,
			[]result{{last: jan, billed: 3}, {last: feb}, {last: mar, billed: 4}}},
		{"fixed retainer",
			harbour(window(1), func(a *Agreement) { a.Unlimited = true }), hours(3, 90), feb,
			[]result{{last: jan}, {last: feb}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			windows := settle(t, tt.agreement, tt.used, tt.through)
			if len(windows) != len(tt.want) {
				t.Fatalf("got %d windows, want %d", len(windows), len(tt.want))
			}
			for i, w := range windows {
				if !w.Settled {
					t.Errorf("window ending %s is not settled", w.Last)
				}
				want := tt.want[i]
				if w.Last != want.last {
					t.Errorf("window %d ends %s, want %s", i, w.Last, want.last)
				}
				check := func(what string, got Minutes, wantHours int64) {
					if got != Hours(wantHours) {
						t.Errorf("window ending %s: %s = %d minutes, want %d", w.Last, what, got, Hours(wantHours))
					}
				}
				check("billed", w.Billed, want.billed)
				check("absorbed", w.Absorbed, want.absorbed)
				check("expired", w.Expired, want.expired)
				check("carried out", w.CarriedOut, want.carriedOut)
			}
		})
	}
}

func TestMonthLinesExplainTheBill(t *testing.T) {
	w := settle(t, harbour(), hours(9, 15, 8), mar)[0]

	want := []MonthLine{
		{jan, 1000_00, Hours(10), Hours(9), Hours(-1), Hours(-1)},
		{feb, 1000_00, Hours(10), Hours(15), Hours(5), Hours(4)},
		{mar, 1000_00, Hours(10), Hours(8), Hours(-2), Hours(2)},
	}
	if len(w.Months) != len(want) {
		t.Fatalf("got %d months, want %d", len(w.Months), len(want))
	}
	for i := range want {
		if w.Months[i] != want[i] {
			t.Errorf("month %d = %+v, want %+v", i, w.Months[i], want[i])
		}
	}
	if w.Amount != 200_00 {
		t.Errorf("amount = %d pence, want 20000", w.Amount)
	}
}

func TestOpenWindowIsNotBilled(t *testing.T) {
	w := settle(t, harbour(), hours(9, 15), feb)[0]
	if w.Settled || w.Billed != 0 || w.Amount != 0 {
		t.Errorf("open window was settled: %+v", w)
	}
	if w.Balance != Hours(4) {
		t.Errorf("running balance = %d minutes, want 240", w.Balance)
	}
	if w.Last != mar {
		t.Errorf("window ends %s, want %s", w.Last, mar)
	}
}

func TestLateTimeCountsInTheNextOpenMonth(t *testing.T) {
	used := hours(9, 15, 8)
	before := settle(t, harbour(), used, mar)[0]

	// March is closed when an extra hour for 10 February turns up.
	month := CountingMonth(on(feb, 10), mar)
	if month != apr {
		t.Fatalf("late time counts in %s, want %s", month, apr)
	}
	used[month] += Hours(1)

	windows := settle(t, harbour(), used, apr)
	if windows[0].Billed != before.Billed {
		t.Errorf("closed window changed from %d to %d minutes", before.Billed, windows[0].Billed)
	}
	if got := windows[1].Months[0].Used; got != Hours(1) {
		t.Errorf("April used = %d minutes, want 60", got)
	}
	if got := CountingMonth(on(may, 3), mar); got != may {
		t.Errorf("time in an open month counts in %s, want %s", got, may)
	}
}

func TestPartMonths(t *testing.T) {
	startsMid := harbour(func(a *Agreement) {
		a.Start, a.Terms[0].From = on(jan, 16), on(jan, 16)
	})
	tests := []struct {
		name      string
		agreement Agreement
		month     Month
		allowed   Minutes
		fee       Pence
	}{
		{"starts 16 January", startsMid, jan, 310, 516_13}, // 16 of 31 days
		{"following month is full", startsMid, feb, 600, 1000_00},
		{"ends 14 February",
			harbour(func(a *Agreement) { a.End = ptr(on(feb, 14)) }), feb, 300, 500_00}, // 14 of 28
		{"terms change on 15 February",
			harbour(func(a *Agreement) {
				a.Terms = append(a.Terms, Terms{From: on(feb, 15), Allowance: Hours(20), MonthlyFee: 2000_00})
			}), feb, 900, 1500_00}, // half at each
		{"terms change on the last day of the month",
			harbour(func(a *Agreement) {
				a.Terms = append(a.Terms, Terms{From: on(feb, 28), Allowance: Hours(38), MonthlyFee: 1000_00})
			}), feb, 660, 1000_00}, // 27 days at 10 hours, 1 at 38
		{"two changes in one month",
			harbour(func(a *Agreement) {
				a.Terms = append(a.Terms,
					Terms{From: on(feb, 8), Allowance: Hours(20), MonthlyFee: 1000_00},
					Terms{From: on(feb, 22), Allowance: Hours(30), MonthlyFee: 1000_00})
			}), feb, 1200, 1000_00}, // 7 days at 10, 14 at 20, 7 at 30
		{"manager overrides the allowance",
			harbour(func(a *Agreement) {
				a.Start, a.Terms[0].From = on(jan, 16), on(jan, 16)
				a.AllowanceOverrides = map[Month]Minutes{jan: Hours(10)}
			}), jan, 600, 516_13},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, w := range settle(t, tt.agreement, nil, mar) {
				for _, line := range w.Months {
					if line.Month != tt.month {
						continue
					}
					if line.Allowed != tt.allowed {
						t.Errorf("allowed = %d minutes, want %d", line.Allowed, tt.allowed)
					}
					if line.Fee != tt.fee {
						t.Errorf("fee = %d pence, want %d", line.Fee, tt.fee)
					}
					return
				}
			}
			t.Fatalf("no line for %s", tt.month)
		})
	}
}

func TestOverageUsesTheRateOnTheLastDay(t *testing.T) {
	a := harbour(func(a *Agreement) {
		a.Terms = append(a.Terms, Terms{From: on(mar, 1), Allowance: Hours(10), OverageRate: 120_00})
	})
	if w := settle(t, a, hours(9, 15, 8), mar)[0]; w.Rate != 120_00 || w.Amount != 240_00 {
		t.Errorf("rate %d, amount %d; want 12000 and 24000", w.Rate, w.Amount)
	}

	// A rise that would begin after the agreement ends never applies.
	a.Terms[1].From = on(feb, 20)
	a.End = ptr(on(feb, 14))
	if w := settle(t, a, hours(9, 15), mar)[0]; w.Rate != 100_00 {
		t.Errorf("rate = %d, want 10000", w.Rate)
	}
}

func TestAmountsRoundToTheNearestPenny(t *testing.T) {
	a := harbour(func(a *Agreement) {
		a.WindowMonths = 1
		a.Terms[0].Allowance = 0
		a.Terms[0].OverageRate = 99_99
	})
	for minutes, want := range map[Minutes]Pence{1: 167, 10: 1667, 20: 3333, 30: 5000, 60: 9999} {
		if got := settle(t, a, map[Month]Minutes{jan: minutes}, jan)[0].Amount; got != want {
			t.Errorf("%d minutes costs %d pence, want %d", minutes, got, want)
		}
	}
}

// Every minute used or allowed must end up billed, absorbed, expired or carried.
func TestNoTimeGoesMissing(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	for range 2000 {
		a := harbour(func(a *Agreement) {
			a.WindowMonths = 1 + rng.IntN(12)
			a.Overage = Overage(rng.IntN(2))
			a.Unused = Unused(rng.IntN(2))
			if rng.IntN(2) == 0 {
				a.CarryCap = ptr(Minutes(rng.IntN(900)))
			}
			if rng.IntN(2) == 0 {
				a.Terms = append(a.Terms, Terms{From: on(jan.Add(rng.IntN(20)), 2+rng.IntN(27)), Allowance: Hours(15)})
			}
			if rng.IntN(2) == 0 {
				a.End = ptr(on(jan.Add(rng.IntN(24)), 1+rng.IntN(28)))
			}
		})
		used := map[Month]Minutes{}
		for i := range 24 {
			if m := jan.Add(i); a.Covers(m) {
				used[m] = Minutes(rng.IntN(1500))
			}
		}

		var net, accounted Minutes
		windows := settle(t, a, used, jan.Add(23))
		for i, w := range windows {
			for _, line := range w.Months {
				net += line.Used - line.Allowed
			}
			accounted += w.Billed + w.Absorbed - w.Expired
			if i == len(windows)-1 {
				if w.Settled {
					accounted -= w.CarriedOut
				} else {
					accounted += w.Balance
				}
			}
		}
		if net != accounted {
			t.Fatalf("used less allowed is %d minutes, but %d accounted for\n%+v", net, accounted, a)
		}
	}
}

// An agreement that was running before anybody used this is charged from one
// month on, with the hours from before.
func TestInvoicedFrom(t *testing.T) {
	dec := Month{2026, 12}
	a := harbour(func(a *Agreement) {
		a.Start, a.InvoicedFrom = Date{2026, 7, 1}, &dec
		a.Terms[0].From = a.Start
	})
	used := map[Month]Minutes{}
	for i := range 6 {
		used[Month{2026, 7}.Add(i)] = Hours(12)
	}
	windows := settle(t, a, used, dec)
	if len(windows) != 2 {
		t.Fatalf("%d windows", len(windows))
	}
	before, now := windows[0], windows[1]
	if !before.Elsewhere || !before.Settled || before.Balance != Hours(6) || before.Billed != 0 || before.Amount != 0 || len(before.Split(0)) != 0 {
		t.Errorf("the quarter that was invoiced elsewhere: %+v", before)
	}
	if now.Elsewhere || now.Balance != Hours(6) || now.Billed != Hours(6) || now.Amount != 600_00 {
		t.Errorf("the quarter that ends here: %+v", now)
	}
	fees := []Pence{}
	for _, w := range windows {
		for _, m := range w.Months {
			fees = append(fees, m.Fee)
		}
	}
	if !slices.Equal(fees, []Pence{0, 0, 0, 0, 0, 1000_00}) {
		t.Errorf("fees %v", fees)
	}
}

func TestWindowsCrossTheYearEnd(t *testing.T) {
	nov := Month{2026, time.November}
	a := harbour(func(a *Agreement) { a.Start, a.Terms[0].From = on(nov, 1), on(nov, 1) })
	w := settle(t, a, nil, nov.Add(2))[0]
	if want := (Month{2027, time.January}); w.Last != want || !w.Settled {
		t.Errorf("window ends %s, settled %v; want %s, true", w.Last, w.Settled, want)
	}
}

func TestNothingBeforeTheAgreementStarts(t *testing.T) {
	if got := settle(t, harbour(), nil, jan.Add(-1)); len(got) != 0 {
		t.Errorf("got %d windows before the start, want none", len(got))
	}
}

func TestTimeOutsideTheAgreementIsRejected(t *testing.T) {
	ended := harbour(func(a *Agreement) { a.End = ptr(on(feb, 28)) })
	for _, m := range []Month{jan.Add(-1), mar} {
		_, err := Settle(ended, map[Month]Minutes{m: 60}, jun)
		if !errors.Is(err, ErrOutsideAgreement) {
			t.Errorf("time in %s: got error %v, want ErrOutsideAgreement", m, err)
		}
	}
	if _, err := Settle(harbour(), map[Month]Minutes{jan: -1}, jan); err == nil {
		t.Error("negative time was accepted")
	}
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name   string
		change func(*Agreement)
		want   string
	}{
		{"window too short", func(a *Agreement) { a.WindowMonths = 0 }, "window must be"},
		{"window too long", func(a *Agreement) { a.WindowMonths = 13 }, "window must be"},
		{"no terms", func(a *Agreement) { a.Terms = nil }, "no terms"},
		{"terms start late", func(a *Agreement) { a.Terms[0].From = on(jan, 2) }, "first terms begin"},
		{"terms out of order", func(a *Agreement) { a.Terms = append(a.Terms, a.Terms[0]) }, "out of order"},
		{"negative allowance", func(a *Agreement) { a.Terms[0].Allowance = -1 }, "negative figure"},
		{"negative cap", func(a *Agreement) { a.CarryCap = ptr(Minutes(-1)) }, "carry cap"},
		{"negative override", func(a *Agreement) { a.AllowanceOverrides = map[Month]Minutes{jan: -1} }, "override"},
		{"ends before it starts", func(a *Agreement) { a.End = ptr(on(jan.Add(-1), 1)) }, "before start"},
		{"impossible date", func(a *Agreement) { a.End = ptr(on(feb, 30)) }, "not a real date"},
		{"unknown overage", func(a *Agreement) { a.Overage = 9 }, "unknown overage"},
		{"unknown unused", func(a *Agreement) { a.Unused = 9 }, "unknown unused"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Settle(harbour(tt.change), nil, jan)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v, want one containing %q", err, tt.want)
			}
		})
	}
}

func ExampleSettle() {
	start := Date{2026, time.January, 1}
	agreement := Agreement{
		Start:        start,
		WindowMonths: 3,
		Terms:        []Terms{{From: start, Allowance: Hours(10), OverageRate: 100_00}},
	}
	used := map[Month]Minutes{
		{2026, time.January}:  Hours(9),
		{2026, time.February}: Hours(15),
		{2026, time.March}:    Hours(8),
	}

	windows, err := Settle(agreement, used, Month{2026, time.March})
	if err != nil {
		panic(err)
	}
	for _, line := range windows[0].Months {
		fmt.Printf("%s  %+d hours\n", line.Month, line.Variance/60)
	}
	fmt.Printf("Billed: %d hours, £%d\n", windows[0].Billed/60, windows[0].Amount/100)
	// Output:
	// 2026-01  -1 hours
	// 2026-02  +5 hours
	// 2026-03  -2 hours
	// Billed: 2 hours, £200
}
