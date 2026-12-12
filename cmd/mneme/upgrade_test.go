package main

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite" // to write a database of the previous version by hand
)

// A database written by the previous version holds no text and may be open to
// everybody. The first command that opens it upgrades it and closes it.
func TestADatabaseOfThePreviousVersionIsUpgradedOnFirstUse(t *testing.T) {
	h := newHarness(t)
	h.export("Built with Docker and Redis.", "2026-11-01 10:00:00")
	dir := h.env[envDataDir]
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "mneme.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`CREATE TABLE memories (id TEXT PRIMARY KEY, ref INTEGER NOT NULL, project TEXT NOT NULL DEFAULT '', title TEXT NOT NULL, updated_at TEXT NOT NULL, fingerprint TEXT NOT NULL)`,
		`INSERT INTO memories VALUES ('obs-7', 7, 'demo', 'Queue choice', '2026-11-01T10:00:00Z', 'abc')`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}

	// The memory is there before any ingestion, found by its title.
	mustMatch(t, h.mustRun("recall", "--no-refresh", "queue"), `#7\s+demo\s+2026-11-01\s+Queue choice`)
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("upgraded database mode = %v, want 0600", perm)
	}

	// The next ingestion rewrites it and brings its text.
	mustMatch(t, h.mustRun("ingest"), `applied\s+1`)
	mustMatch(t, h.mustRun("recall", "--no-refresh", "queue"), `Built with Docker and Redis\.`)
	mustMatch(t, h.mustRun("ingest"), `unchanged\s+1`)
}
