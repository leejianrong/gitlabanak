package db

import (
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func version(t *testing.T, path string) int {
	t.Helper()
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close() }()
	var v int
	if err := d.QueryRowContext(t.Context(), "PRAGMA user_version").Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestOpenCreatesSchemaAndReopens(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.db")
	first := version(t, path)
	if first < 1 {
		t.Fatalf("schema version %d after first open", first)
	}
	if again := version(t, path); again != first {
		t.Fatalf("reopen changed version %d -> %d", first, again)
	}
}

func TestMigrateUpgradesAnOldDatabaseKeepingItsRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.db")
	d, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close() }()
	if _, err := d.ExecContext(t.Context(), "INSERT INTO settings VALUES ('k','v')"); err != nil {
		t.Fatal(err)
	}
	next := fstest.MapFS{
		"migrations/001_a.sql": {Data: []byte("CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);")},
		"migrations/002_b.sql": {Data: []byte("CREATE TABLE extra (id INTEGER PRIMARY KEY);")},
	}
	d.ExecContext(t.Context(), "PRAGMA user_version = 1") //nolint:errcheck // set up "an old database at version 1"
	if err := migrate(d, next); err != nil {
		t.Fatal(err)
	}
	var v string
	if err := d.QueryRowContext(t.Context(), "SELECT value FROM settings WHERE key='k'").Scan(&v); err != nil || v != "v" {
		t.Fatalf("row lost: %q %v", v, err)
	}
	if _, err := d.ExecContext(t.Context(), "INSERT INTO extra DEFAULT VALUES"); err != nil {
		t.Fatalf("migration 2 not applied: %v", err)
	}
}

func TestMigrateRefusesANewerDatabaseAndGaps(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close() }()
	if _, err := d.ExecContext(t.Context(), "PRAGMA user_version = 99"); err != nil {
		t.Fatal(err)
	}
	if err := migrate(d, files); err == nil || !strings.Contains(err.Error(), "refusing") {
		t.Fatalf("want refusal, got %v", err)
	}
	gap := fstest.MapFS{"migrations/002_x.sql": {Data: []byte("SELECT 1;")}}
	d2, _ := Open(filepath.Join(t.TempDir(), "y.db"))
	defer func() { _ = d2.Close() }()
	d2.ExecContext(t.Context(), "PRAGMA user_version = 0") //nolint:errcheck
	if err := migrate(d2, gap); err == nil || !strings.Contains(err.Error(), "numbered") {
		t.Fatalf("want gap error, got %v", err)
	}
}

// kill -9 cannot tell journal modes apart (the OS still has the written pages), so check the mode
// directly: WAL keeps a committed write safe from a torn page and lets readers run during a write.
func TestOpenUsesWAL(t *testing.T) {
	d, err := Open(filepath.Join(t.TempDir(), "x.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = d.Close() }()
	var mode string
	if err := d.QueryRowContext(t.Context(), "PRAGMA journal_mode").Scan(&mode); err != nil || mode != "wal" {
		t.Fatalf("journal_mode = %q, %v; want wal", mode, err)
	}
}
