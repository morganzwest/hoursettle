// Package migrations holds the database schema and applies it.
package migrations

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/database"
	"github.com/pressly/goose/v3/lock"
)

//go:embed *.sql
var files embed.FS

// NewerError says that a newer version of Hoursettle has changed the database.
type NewerError struct {
	Unknown []int64 // migrations that the database has and this version does not
	Newest  int64   // the newest migration that this version has
}

func (e *NewerError) Error() string {
	noun := "migration"
	if len(e.Unknown) > 1 {
		noun = "migrations"
	}
	return fmt.Sprintf("this database was last used by a newer version of Hoursettle. "+
		"It has %s %s, which this version does not have (its newest is %d). "+
		"Use the version that last used it, or a later one, or restore the backup from before the update",
		noun, strings.ReplaceAll(strings.Trim(fmt.Sprint(e.Unknown), "[]"), " ", ", "), e.Newest)
}

// Up applies any migrations the database does not have yet. It is safe for
// several servers to start at once. If the database has migrations that this
// version does not know, it applies none and returns a [NewerError].
func Up(ctx context.Context, db *sql.DB) error {
	locker, err := lock.NewPostgresSessionLocker()
	if err != nil {
		return err
	}
	store, err := database.NewStore(goose.DialectPostgres, goose.DefaultTablename)
	if err != nil {
		return err
	}
	guard := &guard{SessionLocker: locker, store: store}
	// One that arrives after a later number was applied is still applied.
	provider, err := goose.NewProvider(goose.DialectPostgres, db, files, goose.WithSessionLocker(guard), goose.WithAllowOutofOrder(true))
	if err != nil {
		return err
	}
	for _, s := range provider.ListSources() {
		guard.known = append(guard.known, s.Version)
	}
	if _, err := provider.Up(ctx); err != nil {
		// Without what goose puts in front of it.
		if newer, ok := errors.AsType[*NewerError](err); ok {
			return newer
		}
		return err
	}
	// With nothing to apply, goose takes no lock and so has not checked.
	return guard.check(ctx, db)
}

// guard is a lock that is refused if the database is newer. Checking before
// taking it would miss a newer version that is starting at the same time.
type guard struct {
	lock.SessionLocker
	store database.Store
	known []int64 // in order
}

func (g *guard) SessionLock(ctx context.Context, conn *sql.Conn) error {
	if err := g.SessionLocker.SessionLock(ctx, conn); err != nil {
		return err
	}
	if err := g.check(ctx, conn); err != nil {
		return errors.Join(err, g.SessionUnlock(context.WithoutCancel(ctx), conn))
	}
	return nil
}

// check returns a NewerError if the database has migrations that are not known.
func (g *guard) check(ctx context.Context, db database.DBTxConn) error {
	applied, err := g.store.ListMigrations(ctx, db)
	if err != nil {
		return err
	}
	var unknown []int64
	for _, m := range applied {
		// Goose itself adds 0.
		if m.Version != 0 && !slices.Contains(g.known, m.Version) {
			unknown = append(unknown, m.Version)
		}
	}
	if len(unknown) == 0 {
		return nil
	}
	slices.Sort(unknown)
	return &NewerError{Unknown: unknown, Newest: g.known[len(g.known)-1]}
}
