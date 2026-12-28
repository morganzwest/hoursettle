package billing

import (
	"testing"
	"time"
)

func date(t *testing.T, text string) Date {
	t.Helper()
	var d Date
	if err := d.UnmarshalText([]byte(text)); err != nil {
		t.Fatal(err)
	}
	return d
}

// worked spreads entries like "2026-04-07": 120 over the months they count in.
func worked(t *testing.T, entries map[string]Minutes) ([]Day, map[Month]Minutes) {
	t.Helper()
	days, used := []Day{}, map[Month]Minutes{}
	for text, n := range entries {
		d := date(t, text)
		days = append(days, Day{d, d.In(), n})
		used[d.In()] += n
	}
	return days, used
}

func spring(changes ...func(*Agreement)) Agreement {
	a := harbour(changes...)
	a.Start = Date{2026, time.April, 1}
	for i := range a.Terms {
		if i == 0 {
			a.Terms[i].From = a.Start
		}
	}
	return a
}

func TestForecast(t *testing.T) {
	// The example in docs/features/agreements.md.
	entries := map[string]Minutes{
		"2026-04-07": 4 * 60, "2026-04-20": 4*60 + 30, "2026-05-05": 8 * 60, "2026-05-19": 7*60 + 30,
	}
	with := func(more map[string]Minutes) map[string]Minutes {
		out := map[string]Minutes{}
		for _, m := range []map[string]Minutes{entries, more} {
			for k, v := range m {
				out[k] += v
			}
		}
		return out
	}
	end := Date{2026, time.June, 12}
	for name, c := range map[string]struct {
		agreement Agreement
		entries   map[string]Minutes
		today     string
		basis     Basis
		from      string
		balance   Minutes
		amount    Pence
	}{
		"about 6 over":              {spring(), entries, "2026-06-01", Enough, "", Hours(6), 600_00},
		"a quarter has not gone":    {spring(), entries, "2026-04-21", TooEarly, "2026-04-22", 0, 0},
		"two days are not a pace":   {spring(), map[string]Minutes{"2026-04-07": 600, "2026-04-08": 600}, "2026-05-01", TooLittle, "", 0, 0},
		"nothing yet":               {spring(), nil, "2026-05-01", TooLittle, "", 0, 0},
		"already logged ahead":      {spring(), with(map[string]Minutes{"2026-06-20": Hours(20)}), "2026-06-01", Enough, "", Hours(14), 1400_00},
		"some logged ahead":         {spring(), with(map[string]Minutes{"2026-06-20": Hours(3)}), "2026-06-01", Enough, "", Hours(6), 600_00},
		"it ends before the window": {spring(func(a *Agreement) { a.End = &end }), entries, "2026-06-01", Enough, "", Hours(6), 600_00}, // June has 4 hours
		"extra hours are not billed": {
			spring(func(a *Agreement) { a.Overage = AbsorbOverage }), entries, "2026-06-01", Enough, "", Hours(6), 0,
		},
		"more is agreed from June": {
			spring(func(a *Agreement) {
				a.Terms = append(a.Terms, Terms{From: Date{2026, time.June, 1}, MonthlyFee: 1000_00, Allowance: Hours(16), OverageRate: 100_00})
			}), entries, "2026-06-01", Enough, "", 0, 0,
		},
	} {
		t.Run(name, func(t *testing.T) {
			days, used := worked(t, c.entries)
			f, err := Project(c.agreement, used, days, date(t, c.today))
			if err != nil {
				t.Fatal(err)
			}
			if f.Basis != c.basis {
				t.Fatalf("basis %d, want %d", f.Basis, c.basis)
			}
			if c.from != "" && f.From != date(t, c.from) {
				t.Errorf("ask again on %s, want %s", f.From, c.from)
			}
			if c.basis == Enough && (f.Window.Balance != c.balance || f.Window.Amount != c.amount) {
				t.Errorf("balance %d and %d pence, want %d and %d", f.Window.Balance, f.Window.Amount, c.balance, c.amount)
			}
		})
	}
}

// Late time counts in the window, but says nothing about its pace.
func TestForecastLeavesLateTimeOutOfThePace(t *testing.T) {
	a := harbour(func(a *Agreement) { a.WindowMonths = 1 })
	feb := Month{2026, time.February}
	days := []Day{{Date{2026, time.January, 28}, feb, Hours(4)}}
	for _, d := range []int{3, 5, 10} {
		days = append(days, Day{on(feb, d), feb, Hours(1)})
	}
	f, err := Project(a, map[Month]Minutes{feb: Hours(7)}, days, on(feb, 16))
	if err != nil {
		t.Fatal(err)
	}
	// Three hours in ten of twenty working days, so three more, and the four.
	if f.Worked != Hours(3) || f.Days != 10 || f.Window.Balance != 0 {
		t.Errorf("%d in %d days, balance %d", f.Worked, f.Days, f.Window.Balance)
	}
}

// An agreement can begin on a day when nobody works, with no day before it.
func TestForecastWithoutAWorkingDay(t *testing.T) {
	saturday := Date{2026, time.May, 30}
	a := harbour(func(a *Agreement) {
		a.Start, a.WindowMonths = saturday, 1
		a.Terms = []Terms{{From: saturday, Allowance: Hours(10)}}
	})
	for _, day := range []Date{saturday, saturday.AddDays(1)} {
		f, err := Project(a, nil, nil, day)
		if err != nil || f.Basis != TooEarly {
			t.Errorf("%s: basis %d, %v", day, f.Basis, err)
		}
	}
}

func TestReplay(t *testing.T) {
	year := map[Month]Minutes{}
	for i, h := range []int64{9, 15, 8, 12, 6, 10, 20} {
		year[Month{2026, time.January}.Add(i)] = Hours(h)
	}
	jan, jun := Month{2026, time.January}, Month{2026, time.June}
	monthly := func(a *Agreement) { a.WindowMonths = 1 }

	agreed, err := Replay(harbour(monthly), year, jan, jun)
	if err != nil {
		t.Fatal(err)
	}
	if agreed.Fees != 6000_00 || agreed.Billed != Hours(7) || agreed.Total() != 6700_00 || agreed.Used != Hours(60) || agreed.Cut {
		t.Errorf("as agreed: %+v", agreed)
	}
	quarterly, err := Replay(harbour(), year, jan, jun)
	if err != nil {
		t.Fatal(err)
	}
	if quarterly.Billed != Hours(2) || quarterly.Total() != 6200_00 || quarterly.Cut || quarterly.Months[2].Extra != 200_00 {
		t.Errorf("averaged: %+v", quarterly)
	}

	// Stopping partway through a window settles it there, and says so.
	cut, err := Replay(harbour(), year, jan, Month{2026, time.February})
	if err != nil || !cut.Cut || cut.Billed != Hours(4) {
		t.Errorf("cut short: %+v, %v", cut, err)
	}

	// What would carry on has not expired, as the agreement goes on.
	carry := func(a *Agreement) { a.WindowMonths, a.Unused = 1, CarryUnused }
	if on, err := Replay(harbour(carry), year, jan, jun); err != nil || on.Carried != Hours(4) || on.Expired != 0 {
		t.Errorf("carried: %+v, %v", on, err)
	}
	last := jun.Last()
	if over, err := Replay(harbour(carry, func(a *Agreement) { a.End = &last }), year, jan, jun); err != nil || over.Carried != 0 || over.Expired != Hours(4) {
		t.Errorf("ended: %+v, %v", over, err)
	}
	// Hours agreed on top were for one period, and have no part in it.
	extra := harbour(func(a *Agreement) { a.Extras = []Extra{{jan, Hours(30), Hours(10), 1}} })
	if o, err := Replay(extra, year, jan, jun); err != nil || o.Total() != quarterly.Total() {
		t.Errorf("with hours agreed on top: %+v, %v", o, err)
	}

	// Neither hours set by hand nor hours carried in come along, and a change
	// of terms before it starts is already in force.
	other := harbour(monthly, func(a *Agreement) {
		a.Unused = CarryUnused
		a.AllowanceOverrides = map[Month]Minutes{{2026, time.April}: 0}
		a.Terms = append(a.Terms, Terms{From: Date{2026, time.February, 10}, MonthlyFee: 500_00, Allowance: Hours(11), OverageRate: 50_00})
	})
	later, err := Replay(other, year, Month{2026, time.March}, Month{2026, time.April})
	if err != nil || later.Fees != 1000_00 || later.Billed != 0 || len(later.Months) != 2 {
		t.Errorf("from March: %+v, %v", later, err)
	}
}

func TestDraw(t *testing.T) {
	d := func(text string) Date { return date(t, text) }
	until := func(text string) *Date { return ptr(date(t, text)) }
	type use map[string]Minutes
	for name, c := range map[string]struct {
		blocks           []Block
		end              *Date
		used             use
		today            string
		left, over       Minutes
		pool, usedSince  Minutes
		expired          Minutes
		lefts, allExpiry []Minutes // for each block
	}{
		"used in part": {
			blocks: []Block{{1, Hours(50), d("2026-01-05"), nil}}, used: use{"2026-01-06": Hours(8), "2026-02-02": Hours(4)}, today: "2026-02-10",
			left: Hours(38), pool: Hours(50), usedSince: Hours(12), lefts: []Minutes{Hours(38)},
		},
		"over": {
			blocks: []Block{{1, Hours(10), d("2026-01-05"), nil}}, used: use{"2026-01-06": Hours(8), "2026-02-02": Hours(4)}, today: "2026-02-10",
			over: Hours(2), pool: Hours(10), usedSince: Hours(12), lefts: []Minutes{0},
		},
		"the next one pays off what is over": {
			blocks: []Block{{1, Hours(10), d("2026-01-05"), nil}, {2, Hours(50), d("2026-02-03"), nil}},
			used:   use{"2026-01-06": Hours(8), "2026-02-02": Hours(4), "2026-02-04": Hours(1)}, today: "2026-02-10",
			left: Hours(47), pool: Hours(50), usedSince: Hours(3), lefts: []Minutes{0, Hours(47)},
		},
		"topped up before running out": {
			blocks: []Block{{1, Hours(50), d("2026-01-05"), nil}, {2, Hours(20), d("2026-02-03"), nil}},
			used:   use{"2026-01-06": Hours(40), "2026-02-04": Hours(15)}, today: "2026-02-10",
			left: Hours(15), pool: Hours(30), usedSince: Hours(15), lefts: []Minutes{0, Hours(15)},
		},
		"what expires first goes first": {
			blocks: []Block{{1, Hours(10), d("2026-01-05"), nil}, {2, Hours(10), d("2026-01-06"), until("2026-03-31")}},
			used:   use{"2026-01-07": Hours(4)}, today: "2026-02-10",
			left: Hours(16), pool: Hours(20), usedSince: Hours(4), lefts: []Minutes{Hours(10), Hours(6)},
		},
		"usable on the last day": {
			blocks: []Block{{1, Hours(10), d("2026-01-05"), until("2026-01-31")}}, used: use{"2026-01-31": Hours(4)}, today: "2026-01-31",
			left: Hours(6), pool: Hours(10), usedSince: Hours(4), lefts: []Minutes{Hours(6)},
		},
		"gone the day after": {
			blocks: []Block{{1, Hours(10), d("2026-01-05"), until("2026-01-31")}}, used: use{"2026-01-31": Hours(4), "2026-02-01": Hours(1)}, today: "2026-02-01",
			over: Hours(1), pool: Hours(10), usedSince: Hours(5), expired: Hours(6), lefts: []Minutes{0}, allExpiry: []Minutes{Hours(6)},
		},
		"the agreement ends": {
			blocks: []Block{{1, Hours(10), d("2026-01-05"), nil}}, end: until("2026-01-20"), used: use{"2026-01-06": Hours(4)}, today: "2026-02-01",
			pool: Hours(10), usedSince: Hours(4), expired: Hours(6), lefts: []Minutes{0}, allExpiry: []Minutes{Hours(6)},
		},
		"later blocks do not count yet, and time ahead does": {
			blocks: []Block{{1, Hours(10), d("2026-01-05"), until("2026-01-31")}, {2, Hours(10), d("2026-02-01"), nil}},
			used:   use{"2026-02-06": Hours(4)}, today: "2026-01-20",
			left: Hours(6), pool: Hours(10), usedSince: Hours(4), lefts: []Minutes{Hours(6)},
		},
		"no blocks at all": {used: use{"2026-02-06": Hours(4)}, today: "2026-02-20", over: Hours(4), usedSince: Hours(4)},
	} {
		t.Run(name, func(t *testing.T) {
			used := map[Date]Minutes{}
			var total Minutes
			for text, n := range c.used {
				used[d(text)] = n
				total += n
			}
			p := Draw(c.blocks, c.end, used, d(c.today))
			if p.Left != c.left || p.Over != c.over || p.Pool != c.pool || p.Used != c.usedSince || p.Expired != c.expired {
				t.Errorf("left %d, over %d, pool %d, used %d, expired %d", p.Left, p.Over, p.Pool, p.Used, p.Expired)
			}
			if p.Left-p.Over != p.Pool-p.Used-p.Expired {
				t.Error("the figures since the last top-up do not add up")
			}
			var bought, left, gone, months Minutes
			for i, b := range p.Blocks {
				if b.Left != c.lefts[i] || c.allExpiry != nil && b.Expired != c.allExpiry[i] {
					t.Errorf("block %d: left %d, expired %d", b.ID, b.Left, b.Expired)
				}
				bought, left, gone = bought+b.Minutes, left+b.Left, gone+b.Expired
			}
			if bought-gone-total != p.Left-p.Over || left != p.Left {
				t.Error("hours went missing")
			}
			for _, m := range p.Months {
				if months += m.Added - m.Used - m.Expired; months != m.Left {
					t.Errorf("%s: left %d, want %d", m.Month, m.Left, months)
				}
			}
		})
	}
}

func TestLasting(t *testing.T) {
	d := func(text string) Date { return date(t, text) }
	used := map[Date]Minutes{}
	// Two hours each weekday for four weeks.
	for day := d("2026-01-05"); day.Before(d("2026-02-02")); day = day.AddDays(1) {
		if isWorkday(day) {
			used[day] = Hours(2)
		}
	}
	start, today := d("2026-01-05"), d("2026-02-02")
	block := func(h int64, until *Date) []Block { return []Block{{1, Hours(h), start, until}} }

	if l := Last(block(50, nil), start, nil, used, today); l.Until == nil || *l.Until != d("2026-02-06") || l.Worked != Hours(40) || l.Days != 20 {
		t.Errorf("runs out: %+v", l)
	}
	if l := Last(block(100, ptr(d("2026-02-15"))), start, nil, used, today); l.Until != nil || l.UnusedOn == nil || *l.UnusedOn != d("2026-02-15") || l.Unused != Hours(40) {
		t.Errorf("expires: %+v", l)
	}
	if l := Last(block(5000, nil), start, nil, used, today); l.Until != nil || l.UnusedOn != nil || l.Basis != Enough {
		t.Errorf("more than a year: %+v", l)
	}
	// The last few minutes expire, too few to mention.
	slow := map[Date]Minutes{start: 5, d("2026-01-06"): 5, d("2026-01-07"): 5}
	if l := Last([]Block{{1, 35, start, ptr(d("2026-02-04"))}}, start, nil, slow, today); l.Until == nil || *l.Until != d("2026-02-04") || l.UnusedOn != nil {
		t.Errorf("a few minutes expire: %+v", l)
	}
	if l := Last(block(50, nil), start, nil, used, d("2026-01-12")); l.Basis != TooEarly || l.From != d("2026-01-17") {
		t.Errorf("early: %+v", l)
	}
	if l := Last(block(50, nil), start, nil, map[Date]Minutes{start: 60}, today); l.Basis != TooLittle {
		t.Errorf("little: %+v", l)
	}
}

func TestAddMonths(t *testing.T) {
	for _, c := range [][2]string{{"2026-11-30", "2027-02-28"}, {"2027-11-30", "2028-02-29"}, {"2026-01-31", "2026-04-30"}, {"2026-04-01", "2026-07-01"}} {
		if got := date(t, c[0]).AddMonths(3); got != date(t, c[1]) {
			t.Errorf("%s and 3 months is %s, want %s", c[0], got, c[1])
		}
	}
}
