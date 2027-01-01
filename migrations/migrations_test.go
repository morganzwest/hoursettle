package migrations_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"

	"github.com/morganzwest/hoursettle/internal/testdb"
	"github.com/morganzwest/hoursettle/migrations"
)

// Invoices made before they could have several parts keep everything, and the
// migration can be undone until there is one that needs it.
func TestInvoicesBecomeParts(t *testing.T) {
	ctx, db, p, run, is := begin(t)
	if _, err := p.DownTo(ctx, 6); err != nil {
		t.Fatal(err)
	}
	run(`INSERT INTO clients (name) VALUES ('Harbour');
		INSERT INTO users (email, name, password_hash, role) VALUES ('a@example.com', 'A', '', 'manager');
		INSERT INTO agreements (client_id, name, kind, start_date, window_months, bill_overage, carry_unused, fixed_fee_pence)
		VALUES (1, 'Support', 'retainer', '2026-01-01', 1, false, false, NULL), (1, 'Site', 'fixed', '2026-01-01', 1, false, false, 5000);
		INSERT INTO periods (agreement_id, month, fee_pence, allowed_minutes, used_minutes, balance_minutes, closed_by) VALUES (1, '2026-01-01', 1000, 0, 0, 0, 1);
		INSERT INTO invoices (client_id, agreement_id, month, status, number, seller_name, seller_address, payment_details, buyer_name, buyer_contact, buyer_address, tax_label, tax_rate_bp, statement)
		VALUES (1, 1, '2026-01-01', 'void', 1, '', '', '', 'Harbour', '', '', 'VAT', 0, NULL),
			(1, 1, '2026-01-01', 'issued', 2, '', '', '', 'Harbour', '', '', 'VAT', 0, '{"settled": true}'),
			(1, 2, NULL, 'draft', NULL, '', '', '', 'Harbour', '', '', 'VAT', 0, NULL);
		INSERT INTO invoice_lines VALUES (1, 0, 'Fee', 900), (2, 0, 'Fee', 1000), (2, 1, 'Extra', 200), (3, 0, 'Site', 5000)`)

	if err := migrations.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
	parts := `SELECT string_agg(concat_ws(' ', p.invoice_id, p.name, p.month, p.live, p.statement->>'settled', (SELECT sum(amount_pence) FROM invoice_lines WHERE part_id = p.id)), ', ' ORDER BY p.id) FROM invoice_parts p`
	is(parts, "1 Support 2026-01-01 f 900, 2 Support 2026-01-01 t true 1200, 3 Site t 5000")
	is(`SELECT bool_and(in_portal AND joins AND note = '' AND revision = 0) FROM invoices`, "true")
	is(`SELECT bool_and(p.drafted_at = i.created_at) FROM invoice_parts p JOIN invoices i ON i.id = p.invoice_id`, "true")

	// Back again, with what was added since.
	run(`INSERT INTO invoice_lines (invoice_id, position, kind, description, amount_pence, discount_pence) VALUES (2, 0, 'discount', 'Less', -50, 50)`)
	if _, err := p.DownTo(ctx, 6); err != nil {
		t.Fatal(err)
	}
	is(`SELECT string_agg(concat_ws(' ', invoice_id, position, description, amount_pence), ', ' ORDER BY invoice_id, position) FROM invoice_lines`,
		"1 0 Fee 900, 2 0 Fee 1000, 2 1 Extra 200, 2 2 Less -50, 3 0 Site 5000")
	is(`SELECT string_agg(concat_ws(' ', agreement_id, month, statement->>'settled'), ', ' ORDER BY id) FROM invoices`, "1 2026-01-01, 1 2026-01-01 true, 2")

	if err := migrations.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
	run(`UPDATE invoice_parts SET invoice_id = 2, position = 1 WHERE invoice_id = 3`)
	is(`SELECT sum(amount_pence) FROM invoice_lines WHERE invoice_id = 2`, "6150") // its lines went too
	if _, err := p.DownTo(ctx, 6); err == nil {
		t.Error("an invoice for two agreements was squeezed into one")
	}
}

// Clients and money adds to a database with data, after invoices, and changes
// nothing that is there.
func TestClientsAndMoneyIsAdded(t *testing.T) {
	ctx, db, p, run, is := begin(t)
	if _, err := p.DownTo(ctx, 7); err != nil {
		t.Fatal(err)
	}
	run(`INSERT INTO clients (name) VALUES ('Harbour');
		INSERT INTO users (email, name, password_hash, role) VALUES ('a@example.com', 'A', '', 'manager');
		INSERT INTO agreements (client_id, name, kind, start_date, window_months, bill_overage, carry_unused) VALUES (1, 'Support', 'retainer', '2026-01-01', 1, false, false);
		INSERT INTO invoices (client_id, status, number, seller_name, seller_address, payment_details, buyer_name, buyer_contact, buyer_address, tax_label, tax_rate_bp)
		VALUES (1, 'issued', 1, '', '', '', 'Harbour', '', '', 'VAT', 0);
		INSERT INTO invoice_parts (invoice_id, position, agreement_id, name, month) VALUES (1, 0, 1, 'Support', '2026-01-01');
		INSERT INTO emails (kind, recipient, invoice_id, next_at, first_at, created_at) VALUES ('invoice', 'b@example.com', 1, now(), now(), now())`)
	if err := migrations.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
	is(`SELECT concat_ws(' ', enabled, live, api_key IS NULL) FROM stripe_settings`, "f f t")
	is(`SELECT count(*) FROM emails WHERE invoice_id = 1 AND request_id IS NULL`, "1")
	run(`INSERT INTO extra_requests (agreement_id, first_month, last_month, minutes, included_minutes, rate_pence, message, asked_by, asked_by_name, asked_at)
		VALUES (1, '2026-01-01', '2026-01-01', 60, 60, 100, 'More', 1, 'A', now());
		INSERT INTO emails (kind, recipient, request_id, next_at, first_at, created_at) VALUES ('extra-hours', 'b@example.com', 1, now(), now(), now());
		INSERT INTO payments (id, invoice_id, status, amount_pence, created_at, expires_at, next_check_at) VALUES (gen_random_uuid(), 1, 'open', 100, now(), now(), now());
		INSERT INTO person_costs VALUES (1, '1900-01-01', 100)`)
	if _, err := p.DownTo(ctx, 7); err != nil {
		t.Fatal(err)
	}
	is(`SELECT count(*) FROM emails`, "1")
	is(`SELECT count(*) FROM invoice_parts`, "1")
	if err := migrations.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
}

// begin makes a database, and helps to run a statement or check a value in it.
func begin(t *testing.T) (ctx context.Context, db *sql.DB, p *goose.Provider, run func(string), is func(sql, want string)) {
	t.Helper()
	ctx = context.Background()
	pool := testdb.New(t)
	db = stdlib.OpenDBFromPool(pool)
	t.Cleanup(func() { db.Close() })
	p, err := goose.NewProvider(goose.DialectPostgres, db, os.DirFS("."), goose.WithAllowOutofOrder(true))
	if err != nil {
		t.Fatal(err)
	}
	run = func(sql string) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	is = func(sql, want string) {
		t.Helper()
		var got string
		if err := pool.QueryRow(ctx, "SELECT ("+sql+")::text").Scan(&got); err != nil {
			t.Fatal(err)
		} else if got != want {
			t.Errorf("%s = %s, want %s", sql, got, want)
		}
	}
	return ctx, db, p, run, is
}

// Connections come to a database that is in use, and go again.
func TestConnectionsArrive(t *testing.T) {
	ctx, db, p, run, is := begin(t)
	if _, err := p.DownTo(ctx, 10); err != nil {
		t.Fatal(err)
	}
	run(`INSERT INTO clients (name) VALUES ('Harbour');
		INSERT INTO users (email, name, password_hash, role) VALUES ('a@example.com', 'A', '', 'manager');
		INSERT INTO projects (name, client_id) VALUES ('Site', 1);
		INSERT INTO time_entries (user_id, project_id, worked_on, counts_in, minutes, description) VALUES (1, 1, '2026-01-05', '2026-01-01', 60, 'Work');
		INSERT INTO invoices (client_id, status, number, issued_on, due_on, seller_name, seller_address, payment_details, buyer_name, buyer_contact, buyer_address, tax_label, tax_rate_bp)
		VALUES (1, 'issued', 1, '2026-02-01', '2026-03-01', '', '', '', 'Harbour', '', '', 'VAT', 2000)`)
	if err := migrations.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
	is(`SELECT count(*) FROM time_entries WHERE import_id IS NULL AND import_key IS NULL`, "1")
	is(`SELECT concat_ws(' ', count(*), max(provider), count(book_id)) FROM accounting`, "1  0")
	is(`SELECT count(*) FROM book_invoices`, "0") // nothing is sent because it was there before

	run(`INSERT INTO imports (kind, file, added, by_name, created_at) VALUES ('time', 'time.csv', 1, 'A', now());
		INSERT INTO time_entries (user_id, project_id, worked_on, counts_in, minutes, description, import_id, import_key) VALUES (1, 1, '2026-01-06', '2026-01-01', 60, 'More', 1, 'x')`)
	if _, err := p.DownTo(ctx, 10); err != nil {
		t.Fatal(err)
	}
	is(`SELECT count(*) FROM time_entries`, "2")
	if err := migrations.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
}

// A database that a newer version has changed is refused and left alone, also
// when there is something to add to it.
func TestNewerDatabaseIsRefused(t *testing.T) {
	ctx, db, p, run, is := begin(t)
	versions := `SELECT string_agg(version_id::text, ' ' ORDER BY id) FROM goose_db_version`
	refused := func() {
		t.Helper()
		var before string
		if err := db.QueryRowContext(ctx, versions).Scan(&before); err != nil {
			t.Fatal(err)
		}
		err := migrations.Up(ctx, db)
		if newer, ok := errors.AsType[*migrations.NewerError](err); !ok {
			t.Fatalf("got %v, want a NewerError", err)
		} else if len(newer.Unknown) != 2 || newer.Unknown[0] != 98 || newer.Unknown[1] != 99 {
			t.Errorf("unknown migrations are %v, want 98 and 99", newer.Unknown)
		}
		if !strings.HasPrefix(err.Error(), "this database was last used by a newer version") || !strings.Contains(err.Error(), "migrations 98, 99,") {
			t.Errorf("the message is %q", err)
		}
		is(versions, before)
	}

	run(`INSERT INTO goose_db_version (version_id, is_applied) VALUES (99, true), (98, true)`)
	refused()
	if _, err := p.ApplyVersion(ctx, 5, false); err != nil {
		t.Fatal(err)
	}
	refused()
	is(`SELECT to_regclass('saved_reports') IS NULL`, "true")

	run(`DELETE FROM goose_db_version WHERE version_id > 90`)
	if err := migrations.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
	is(`SELECT to_regclass('saved_reports') IS NULL`, "false")
}

// A newer version can be changing the database while this one starts.
func TestNewerVersionStartsAtOnce(t *testing.T) {
	ctx, db, p, _, is := begin(t)
	if _, err := p.ApplyVersion(ctx, 5, false); err != nil {
		t.Fatal(err)
	}
	newer, err := db.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer newer.Close()
	if _, err := newer.ExecContext(ctx, `SELECT pg_advisory_lock($1)`, lock.DefaultLockID); err != nil {
		t.Fatal(err)
	}
	result := make(chan error, 1)
	go func() { result <- migrations.Up(ctx, db) }()

	// Once it waits for the lock, it has seen a database that is not newer.
	for waiting, tries := false, 0; !waiting; tries++ {
		if tries == 200 {
			t.Fatal("it does not wait for the newer version")
		}
		time.Sleep(50 * time.Millisecond)
		if err := newer.QueryRowContext(ctx, `SELECT EXISTS (SELECT FROM pg_stat_activity
			WHERE datname = current_database() AND query LIKE 'SELECT pg_try_advisory_lock%')`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := newer.ExecContext(ctx, `INSERT INTO goose_db_version (version_id, is_applied) VALUES (99, true)`); err != nil {
		t.Fatal(err)
	}
	if _, err := newer.ExecContext(ctx, `SELECT pg_advisory_unlock($1)`, lock.DefaultLockID); err != nil {
		t.Fatal(err)
	}
	if _, ok := errors.AsType[*migrations.NewerError](<-result); !ok {
		t.Error("it did not refuse the newer database")
	}
	is(`SELECT to_regclass('saved_reports') IS NULL`, "true")
	is(`SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`, "0")
}
