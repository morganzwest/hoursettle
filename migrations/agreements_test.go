package migrations_test

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/morganzwest/hoursettle/internal/testdb"
	"github.com/morganzwest/hoursettle/migrations"
)

// Prepaid hours can be added to an installation that has invoices, and taken
// away again without losing the invoices for them.
func TestPrepaidHoursAreAdded(t *testing.T) {
	ctx, pool := context.Background(), testdb.New(t)
	db := stdlib.OpenDBFromPool(pool)
	defer db.Close()
	p, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS("."), goose.WithAllowOutofOrder(true))
	if err != nil {
		t.Fatal(err)
	}
	run := func(sql string) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	is := func(sql, want string) {
		t.Helper()
		var got string
		if err := pool.QueryRow(ctx, "SELECT coalesce(("+sql+")::text, '')").Scan(&got); err != nil {
			t.Fatal(err)
		} else if got != want {
			t.Errorf("%s = %s, want %s", sql, got, want)
		}
	}
	if _, err := p.DownTo(ctx, 6); err != nil {
		t.Fatal(err)
	}
	run(`INSERT INTO clients (name) VALUES ('Harbour');
		INSERT INTO users (email, name, password_hash, role) VALUES ('a@example.com', 'A', '', 'manager');
		INSERT INTO agreements (client_id, name, kind, start_date, window_months, bill_overage, carry_unused)
		VALUES (1, 'Support', 'retainer', '2026-01-01', 1, false, false);
		INSERT INTO periods (agreement_id, month, fee_pence, allowed_minutes, used_minutes, balance_minutes, closed_by) VALUES (1, '2026-01-01', 1000, 600, 0, 0, 1);
		INSERT INTO invoices (client_id, agreement_id, month, status, number, seller_name, seller_address, payment_details, buyer_name, buyer_contact, buyer_address, tax_label, tax_rate_bp)
		VALUES (1, 1, '2026-01-01', 'issued', 1, '', '', '', 'Harbour', '', '', 'VAT', 0);
		INSERT INTO invoice_lines VALUES (1, 0, 'Fee', 1000)`)
	if err := migrations.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
	// Alerts begin with what is used from now on, and none go to clients.
	is(`SELECT bool_or(alerts_ready) FROM agreements`, "false")
	is(`SELECT bool_or(client_alerts) FROM email_settings`, "false")
	is(`SELECT bool_or(top_up) FROM invoice_parts`, "false")

	run(`INSERT INTO agreements (client_id, name, kind, start_date, window_months, bill_overage, carry_unused, replaces_id)
		VALUES (1, 'Block', 'prepaid', '2026-02-01', 1, false, false, 1);
		INSERT INTO invoices (client_id, status, number, seller_name, seller_address, payment_details, buyer_name, buyer_contact, buyer_address, tax_label, tax_rate_bp)
		SELECT 1, 'issued', n, '', '', '', 'Harbour', '', '', 'VAT', 0 FROM generate_series(2, 3) n;
		INSERT INTO invoice_parts (invoice_id, position, agreement_id, name, top_up, drafted_at, live)
		SELECT i.id, 0, 2, 'Block', true, now(), true FROM invoices i WHERE number > 1;
		INSERT INTO invoice_lines (invoice_id, part_id, position, description, amount_pence)
		SELECT p.invoice_id, p.id, 0, 'Prepaid hours', 5000 FROM invoice_parts p WHERE p.top_up;
		INSERT INTO hour_blocks (agreement_id, minutes, price_pence, starts_on, invoice_id, created_at)
		SELECT 2, 600, 5000, '2026-02-01', id, now() FROM invoices WHERE number > 1;
		INSERT INTO hour_alerts (agreement_id, period, audience, threshold, state, due_at, created_at) VALUES (1, 'x', 'staff', 75, 'sent', now(), now());
		INSERT INTO emails (kind, recipient, alert_id, next_at, created_at, first_at) VALUES ('hours', 'a@example.com', 1, now(), now(), now())`)
	again := `INSERT INTO invoice_parts (invoice_id, position, agreement_id, name, month, drafted_at, live) VALUES (2, 1, 1, 'Support', '2026-01-01', now(), true)`
	if _, err := pool.Exec(ctx, again); err == nil {
		t.Error("a month is on two invoices")
	}

	invoices := `SELECT string_agg(concat_ws(' ', i.number, p.agreement_id, p.top_up, p.live, (SELECT sum(amount_pence) FROM invoice_lines WHERE part_id = p.id)), ', ' ORDER BY i.number) FROM invoice_parts p JOIN invoices i ON i.id = p.invoice_id`
	all := "1 1 f t 1000, 2 2 t t 5000, 3 2 t t 5000"
	is(invoices, all)
	if _, err := p.DownTo(ctx, 7); err != nil {
		t.Fatal(err)
	}
	is(invoices, all)
	is(`SELECT string_agg(kind, ' ' ORDER BY id) FROM agreements`, "retainer payg")
	is(`SELECT count(*) FROM emails`, "0")
	if _, err := pool.Exec(ctx, again); err == nil {
		t.Error("a month is on two invoices after going back")
	}
	if err := migrations.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
	is(invoices, all)

	// Before that an agreement had one invoice for all time.
	if _, err := p.DownTo(ctx, 6); err == nil {
		t.Error("two top-ups were squeezed into one")
	}
	is(`SELECT count(*) FROM invoices`, "3")
}

// It can also arrive after later ones, on an installation that has them.
func TestAgreementsArriveLast(t *testing.T) {
	ctx, pool := context.Background(), testdb.New(t)
	db := stdlib.OpenDBFromPool(pool)
	defer db.Close()
	p, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS("."), goose.WithAllowOutofOrder(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.ApplyVersion(ctx, 8, false); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO clients (name) VALUES ('Harbour');
		INSERT INTO users (email, name, password_hash, role, created_at) VALUES ('a@example.com', 'A', '', 'manager', now());
		INSERT INTO agreements (client_id, name, kind, start_date, end_date, window_months, bill_overage, carry_unused)
		VALUES (1, 'Support', 'retainer', '2026-01-01', '2026-02-15', 1, false, false), (1, 'Closed', 'retainer', '2026-01-01', '2026-02-15', 1, false, false);
		INSERT INTO periods (agreement_id, month, fee_pence, allowed_minutes, used_minutes, balance_minutes, closed_by) VALUES (2, '2026-02-01', 1000, 600, 0, 0, 1);
		INSERT INTO projects (name, client_id, agreement_id) VALUES ('Site', 1, 1);
		INSERT INTO time_entries (user_id, project_id, agreement_id, worked_on, counts_in, minutes, description)
		VALUES (1, 1, 1, '2026-01-20', '2026-03-01', 60, 'Late'), (1, 1, 1, '2026-01-21', '2026-01-01', 60, 'Not'), (1, 1, 2, '2026-01-20', '2026-03-01', 60, 'Too late')`); err != nil {
		t.Fatal(err)
	}
	if err := migrations.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
	var got string
	if err := pool.QueryRow(ctx, `SELECT string_agg(to_char(counts_in, 'YYYY-MM'), ' ' ORDER BY id) FROM time_entries`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if want := "2026-02 2026-01 2026-03"; got != want {
		t.Errorf("counts in %s, want %s", got, want)
	}
}
