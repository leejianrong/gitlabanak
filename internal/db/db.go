// Package db opens the SQLite file that holds service-mode state (ADR-0007) and applies
// numbered, forward-only migrations. The test double never imports it.
package db

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"

	_ "modernc.org/sqlite" // the pure-Go driver; no cgo (ADR-0007)
)

//go:embed migrations/*.sql
var files embed.FS

// Open opens (creating if needed) the database at path and brings it to the latest schema.
func Open(path string) (*sql.DB, error) {
	d, err := sql.Open("sqlite", "file:"+path+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)")
	if err != nil {
		return nil, err
	}
	d.SetMaxOpenConns(1) // SQLite has one writer; this also keeps pragmas per connection simple
	if err := migrate(d, files); err != nil {
		_ = d.Close()
		return nil, err
	}
	return d, nil
}

// migrate applies every NNN_name.sql in dir order that is newer than PRAGMA user_version,
// each in its own transaction. A database from a newer build is refused, not guessed at.
func migrate(d *sql.DB, fsys fs.FS) error {
	ctx := context.Background()
	names, err := fs.Glob(fsys, "migrations/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(names)
	var have int
	if err := d.QueryRowContext(ctx, "PRAGMA user_version").Scan(&have); err != nil {
		return err
	}
	if have > len(names) {
		return fmt.Errorf("database schema is version %d but this build knows %d: refusing to start", have, len(names))
	}
	for i, name := range names {
		n, err := strconv.Atoi(strings.SplitN(name[len("migrations/"):], "_", 2)[0])
		if err != nil || n != i+1 {
			return fmt.Errorf("migration %s: files must be numbered 001, 002, ... without gaps", name)
		}
		if n <= have {
			continue
		}
		sqlText, err := fs.ReadFile(fsys, name)
		if err != nil {
			return err
		}
		tx, err := d.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, string(sqlText)); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("migration %s: %w", name, err)
		}
		if _, err := tx.ExecContext(ctx, "PRAGMA user_version = "+strconv.Itoa(n)); err != nil {
			_ = tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}
