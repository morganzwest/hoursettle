package demo

import (
	"context"
	"net"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/morganzwest/hoursettle/internal/app"
	"github.com/morganzwest/hoursettle/internal/billing"
	"github.com/morganzwest/hoursettle/internal/fakestripe"
	"github.com/morganzwest/hoursettle/internal/smtptest"
	"github.com/morganzwest/hoursettle/internal/testdb"
)

// The sample data is built around today, so check awkward days.
func TestLoad(t *testing.T) {
	server := smtptest.New(t, "")
	mail := net.JoinHostPort(server.Host, strconv.Itoa(server.Port))
	for _, day := range []string{"2026-04-01", "2026-03-31", "2026-05-31", "2028-02-29", "2027-01-03"} {
		t.Run(day, func(t *testing.T) {
			t.Parallel()
			now, err := time.Parse(time.DateOnly, day)
			if err != nil {
				t.Fatal(err)
			}
			ctx, pool := context.Background(), testdb.New(t)
			clock := func() time.Time { return now }
			options := app.Options{SecretKey: strings.Repeat("k", 32), Now: clock, Stripe: fakestripe.New(clock)}
			for range 2 { // the second time must change nothing
				if err := Load(ctx, pool, now, options, mail); err != nil {
					t.Fatal(err)
				}
			}
			a, err := app.New(pool, options)
			if err != nil {
				t.Fatal(err)
			}
			if on, reminders, err := a.EmailOn(ctx); err != nil || !on || !reminders {
				t.Errorf("email %t, reminders %t, %v", on, reminders, err)
			}
			if s, err := a.StripePanel(ctx); err != nil || !s.Enabled || !s.Live {
				t.Errorf("online payment %+v, %v", s, err)
			}
			// One request is waiting for the client, who can be signed in as.
			if requests, err := a.RecentRequests(ctx); err != nil || !slices.ContainsFunc(requests, func(r app.ClientRequest) bool {
				return r.Status == app.ExtraWaiting && r.ClientName == "Northfold"
			}) {
				t.Errorf("requests %+v, %v", requests, err)
			}
			list, err := a.MonthEnd(ctx)
			if err != nil {
				t.Fatal(err)
			}
			open := 0
			for _, item := range list.Items {
				if item.Month != list.Month {
					t.Errorf("%s: month %s", item.Agreement.ClientName, item.Month)
				}
				if !item.Closed {
					open++
				}
				if item.Agreement.ClientName == "Harbour" && item.Window.Billed != billing.Hours(2) {
					t.Errorf("Harbour is billed %d minutes, want 120", item.Window.Billed)
				}
			}
			if open != 3 {
				t.Errorf("got %d agreements to close, want 3", open)
			}

			// Each kind of attention a client can need is there to be seen.
			clients, err := a.ClientList(ctx, app.User{Scopes: []app.Scope{app.ScopeBilling}})
			if err != nil {
				t.Fatal(err)
			}
			flags := map[string]string{}
			for _, c := range clients {
				flags[c.Name] = strings.Join(c.Flags, " ")
			}
			for name, want := range map[string]string{"Alder and Finch": "near", "Brightwater": "ending quiet", "Kestrel Foods": "nothing", "Larkhill Studio": ""} {
				if flags[name] != want {
					t.Errorf("%s is flagged %q, want %q", name, flags[name], want)
				}
			}
		})
	}
}
