package app

import (
	"context"
	"slices"

	"github.com/morganzwest/hoursettle/internal/billing"
	"github.com/morganzwest/hoursettle/internal/store"
)

// What a forecast says.
const (
	ForecastEarly   = "early"  // too early to say
	ForecastLittle  = "little" // too little work to say
	ForecastOver    = "over"
	ForecastAgreed  = "agreed" // over, by no more than the client agreed to
	ForecastTarget  = "target"
	ForecastSpare   = "spare"
	ForecastLasts   = "lasts"   // prepaid hours last until a date
	ForecastExpires = "expires" // some prepaid hours will not be used in time
	ForecastLong    = "long"    // prepaid hours last more than a year
)

// Forecast is where an agreement's hours are heading at the pace so far.
type Forecast struct {
	State   string          `json:"state"`
	From    *billing.Date   `json:"from,omitempty"` // when to look again, if it is too early
	Until   *billing.Date   `json:"until,omitempty"`
	Minutes billing.Minutes `json:"minutes"`                // over, to spare or not used in time
	Extra   billing.Minutes `json:"extraMinutes,omitempty"` // agreed on top, and in no other figure
	Already bool            `json:"already"`                // it is over now

	// What it rests on.
	Worked billing.Minutes `json:"workedMinutes"`
	Days   int             `json:"days"`

	// Cost is what the hours over come to. It is left out for anyone who may
	// not see money.
	Cost *billing.Pence `json:"costPence,omitempty"`
}

// Standing is how an agreement's hours stand, for staff. Clients only ever see
// the Balance: a forecast is a reason to talk to them.
type Standing struct {
	Balance
	Forecast *Forecast `json:"forecast"`             // null if there is nothing to add
	Projects []int64   `json:"projectIds,omitempty"` // of the user's own, behind these hours
}

// withDays adds the days that forecasts and alerts need. Prepaid hours have
// theirs already.
func (a *App) withDays(ctx context.Context, q *store.Queries, ledgers []*ledger) error {
	byID := map[int64]*ledger{}
	for _, l := range ledgers {
		if !slices.Contains([]string{PayAsYouGo, Retainer, Prepaid}, l.row.Kind) {
			byID[l.row.ID] = l
		}
	}
	if len(byID) == 0 {
		return nil
	}
	return loadDays(ctx, q, byID, a.today().In().Add(-12).First().Time()) // no window is longer
}

// standing is nil for agreements with nothing to run out of. It needs withDays.
func (l *ledger) standing(today billing.Date, money bool) (*Standing, error) {
	b, limited, err := l.balance(today)
	if err != nil || !limited {
		return nil, err
	}
	s := &Standing{Balance: b}
	switch {
	case !l.inForce(today) || l.row.Kind == Fixed:
	case l.row.Kind == Prepaid:
		s.Forecast = l.lasting(b, today)
	default:
		s.Forecast, err = l.forecast(b, today, money)
	}
	return s, err
}

func (l *ledger) forecast(b Balance, today billing.Date, money bool) (*Forecast, error) {
	p, err := billing.Project(l.agreement(), l.used, l.days, today)
	if err != nil {
		return nil, err
	}
	f := &Forecast{Until: &p.Until, Worked: p.Worked, Days: p.Days, Already: b.Used > b.Allowed+b.Extra}
	over, past := billing.RoundHours(p.Window.Balance), billing.RoundHours(p.Window.Balance-b.Extra)
	switch {
	case p.Basis != billing.Enough && f.Already:
		return nil, nil // the bar says all there is to say
	case p.Basis == billing.TooEarly:
		f.State, f.From = ForecastEarly, &p.From
	case p.Basis == billing.TooLittle:
		f.State = ForecastLittle
	case over > 0:
		// What the client agreed to is not over: that is only past both.
		f.State, f.Minutes, f.Extra = ForecastOver, past, b.Extra
		if past <= 0 {
			f.State, f.Minutes = ForecastAgreed, min(over, b.Extra)
		}
		if money && p.Window.Amount > 0 {
			f.Cost = &p.Window.Amount
		}
	case over < 0:
		f.State, f.Minutes = ForecastSpare, -over
	default:
		f.State = ForecastTarget
	}
	return f, nil
}

func (l *ledger) lasting(b Balance, today billing.Date) *Forecast {
	if b.Used >= b.Allowed {
		return nil
	}
	blocks, used := l.purchase()
	p := billing.Last(blocks, billing.DateOf(l.row.StartDate), datePtr(l.row.EndDate), used, today)
	f := &Forecast{State: ForecastLong, Worked: p.Worked, Days: p.Days}
	switch {
	case p.Basis == billing.TooEarly:
		f.State, f.From = ForecastEarly, &p.From
	case p.Basis == billing.TooLittle:
		f.State = ForecastLittle
	case p.UnusedOn != nil:
		f.State, f.Until, f.Minutes = ForecastExpires, p.UnusedOn, p.Unused
	case p.Until != nil:
		f.State, f.Until = ForecastLasts, p.Until
	}
	return f
}
