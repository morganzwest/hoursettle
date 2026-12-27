package demo

import (
	"context"
	"testing"
	"time"

	"github.com/morganzwest/hoursettle/internal/app"
	"github.com/morganzwest/hoursettle/internal/billing"
	"github.com/morganzwest/hoursettle/internal/testdb"
)

// The sample data is built around today, so check awkward days.
func TestLoad(t *testing.T) {
	for _, day := range []string{"2026-04-01", "2026-03-31", "2026-05-31", "2028-02-29", "2027-01-03"} {
		t.Run(day, func(t *testing.T) {
			t.Parallel()
			now, err := time.Parse(time.DateOnly, day)
			if err != nil {
				t.Fatal(err)
			}
			ctx, pool := context.Background(), testdb.New(t)
			for range 2 { // the second time must change nothing
				if err := Load(ctx, pool, now); err != nil {
					t.Fatal(err)
				}
			}
			a := app.New(pool, func() time.Time { return now })
			list, err := a.MonthEnd(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if len(list.Items) != 3 {
				t.Fatalf("got %d agreements to close, want 3", len(list.Items))
			}
			for _, item := range list.Items {
				if item.Closed || item.Month != list.Month {
					t.Errorf("%s: month %s, closed %v", item.Agreement.ClientName, item.Month, item.Closed)
				}
				if item.Agreement.ClientName == "Harbour" && item.Window.Billed != billing.Hours(2) {
					t.Errorf("Harbour is billed %d minutes, want 120", item.Window.Billed)
				}
			}
		})
	}
}
