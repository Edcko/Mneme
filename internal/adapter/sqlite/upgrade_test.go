package sqlite

import (
	"database/sql"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Edcko/Mneme/v2/internal/graph"
	"github.com/Edcko/Mneme/v2/internal/recall"
)

// versionTwoSchema is the shape version two created, kept as text so that the
// upgrade is tested against the file an earlier program left.
const versionTwoSchema = `
CREATE TABLE IF NOT EXISTS entities (
	id      INTEGER PRIMARY KEY AUTOINCREMENT,
	project TEXT NOT NULL DEFAULT '',
	type    TEXT NOT NULL,
	key     TEXT NOT NULL,
	name    TEXT NOT NULL,
	summary TEXT NOT NULL DEFAULT '',
	UNIQUE(project, type, key)
);
CREATE INDEX IF NOT EXISTS idx_entities_key ON entities(key);

CREATE VIRTUAL TABLE IF NOT EXISTS entities_fts USING fts5(
	name, summary, content='entities', content_rowid='id'
);

CREATE TRIGGER IF NOT EXISTS entities_fts_insert AFTER INSERT ON entities BEGIN
	INSERT INTO entities_fts(rowid, name, summary) VALUES (new.id, new.name, new.summary);
END;
CREATE TRIGGER IF NOT EXISTS entities_fts_delete AFTER DELETE ON entities BEGIN
	INSERT INTO entities_fts(entities_fts, rowid, name, summary) VALUES ('delete', old.id, old.name, old.summary);
END;
CREATE TRIGGER IF NOT EXISTS entities_fts_update AFTER UPDATE ON entities BEGIN
	INSERT INTO entities_fts(entities_fts, rowid, name, summary) VALUES ('delete', old.id, old.name, old.summary);
	INSERT INTO entities_fts(rowid, name, summary) VALUES (new.id, new.name, new.summary);
END;

-- seq is the key of the word index: an explicit INTEGER PRIMARY KEY, so that a
-- VACUUM never renumbers the rows the index points to.
CREATE TABLE IF NOT EXISTS memories (
	seq           INTEGER PRIMARY KEY AUTOINCREMENT,
	id            TEXT NOT NULL UNIQUE,
	ref           INTEGER NOT NULL,
	project       TEXT NOT NULL DEFAULT '',
	title         TEXT NOT NULL,
	updated_at    TEXT NOT NULL,
	fingerprint   TEXT NOT NULL,
	type          TEXT NOT NULL DEFAULT '',
	content       TEXT NOT NULL DEFAULT '',
	superseded_by TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_memories_project ON memories(project);
CREATE INDEX IF NOT EXISTS idx_memories_superseded_by ON memories(superseded_by) WHERE superseded_by <> '';

CREATE VIRTUAL TABLE IF NOT EXISTS memories_fts USING fts5(
	title, content, content='memories', content_rowid='seq',
	tokenize='unicode61 remove_diacritics 2'
);

CREATE TRIGGER IF NOT EXISTS memories_fts_insert AFTER INSERT ON memories BEGIN
	INSERT INTO memories_fts(rowid, title, content) VALUES (new.seq, new.title, new.content);
END;
CREATE TRIGGER IF NOT EXISTS memories_fts_delete AFTER DELETE ON memories BEGIN
	INSERT INTO memories_fts(memories_fts, rowid, title, content) VALUES ('delete', old.seq, old.title, old.content);
END;
CREATE TRIGGER IF NOT EXISTS memories_fts_update AFTER UPDATE OF title, content ON memories BEGIN
	INSERT INTO memories_fts(memories_fts, rowid, title, content) VALUES ('delete', old.seq, old.title, old.content);
	INSERT INTO memories_fts(rowid, title, content) VALUES (new.seq, new.title, new.content);
END;

CREATE TABLE IF NOT EXISTS links (
	id         TEXT PRIMARY KEY,
	kind       TEXT NOT NULL,
	source     TEXT NOT NULL,
	target     TEXT NOT NULL,
	project    TEXT NOT NULL DEFAULT '',
	confidence REAL NOT NULL,
	reason     TEXT NOT NULL DEFAULT '',
	judged_at  TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_links_source ON links(source);
CREATE INDEX IF NOT EXISTS idx_links_target ON links(target);
CREATE INDEX IF NOT EXISTS idx_links_project ON links(project);

-- runs holds when the last ingestion run of a scope finished; the scope is a
-- project name, or the empty string for every project.
CREATE TABLE IF NOT EXISTS runs (
	project     TEXT PRIMARY KEY,
	finished_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS mentions (
	memory_id TEXT NOT NULL,
	entity_id INTEGER NOT NULL REFERENCES entities(id),
	PRIMARY KEY (memory_id, entity_id)
);
CREATE INDEX IF NOT EXISTS idx_mentions_entity ON mentions(entity_id);

CREATE TABLE IF NOT EXISTS relations (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	source_id  INTEGER NOT NULL REFERENCES entities(id),
	predicate  TEXT NOT NULL,
	target_id  INTEGER NOT NULL REFERENCES entities(id),
	memory_id  TEXT NOT NULL,
	valid_from TEXT NOT NULL,
	invalid_at TEXT
);
CREATE INDEX IF NOT EXISTS idx_relations_source ON relations(source_id);
CREATE INDEX IF NOT EXISTS idx_relations_target ON relations(target_id);
CREATE INDEX IF NOT EXISTS idx_relations_memory ON relations(memory_id);
`

const versionTwoRows = `
INSERT INTO entities(id, project, type, key, name, summary) VALUES
	(1, 'p', 'tool', 'react', 'React', 'ui library'),
	(2, 'p', 'tool', 'vite', 'Vite', '');
INSERT INTO memories(id, ref, project, title, updated_at, fingerprint, type, content, superseded_by) VALUES
	('a', 11, 'p', 'First note', '2026-01-01T10:00:00.000000000Z', 'fp-a', 'decision', 'react sardine', 'b'),
	('b', 12, 'p', 'Second note', '2026-01-01T10:01:00.000000000Z', 'fp-b', 'decision', 'vite sardine', '');
INSERT INTO mentions(memory_id, entity_id) VALUES ('a', 1), ('a', 2), ('b', 2);
INSERT INTO relations(source_id, predicate, target_id, memory_id, valid_from, invalid_at) VALUES
	(1, 'uses', 2, 'a', '2026-01-01T10:00:00.000000000Z', NULL),
	(2, 'uses', 1, 'b', '2026-01-01T10:01:00.000000000Z', '2026-01-01T10:05:00.000000000Z');
INSERT INTO links(id, kind, source, target, project, confidence, reason, judged_at) VALUES
	('l1', 'supersedes', 'b', 'a', 'p', 0.9, 'newer', '2026-01-01T10:02:00.000000000Z');
INSERT INTO runs(project, finished_at) VALUES ('', '2026-01-01T10:03:00.000000000Z');
PRAGMA user_version = 2;
`

func writeVersionTwo(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "v2.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(versionTwoSchema + versionTwoRows); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestUpgradesAVersionTwoFileInPlace(t *testing.T) {
	path := writeVersionTwo(t)

	check := func(round string) {
		t.Helper()
		s, err := Open(path)
		if err != nil {
			t.Fatalf("%s: Open: %v", round, err)
		}
		defer s.Close()
		if v := userVersion(t, s); v != 3 {
			t.Fatalf("%s: user_version = %d, want 3", round, v)
		}
		st, err := s.Stats(ctx, "")
		if err != nil {
			t.Fatal(err)
		}
		if st.Entities != 2 || st.ActiveRelations != 1 || st.RetiredRelations != 1 || st.Memories != 2 || st.Links != 1 || st.IngestedAt == nil {
			t.Fatalf("%s: stats = %+v", round, st)
		}
		var mentions int
		if err := s.db.QueryRow(`SELECT COUNT(*) FROM mentions`).Scan(&mentions); err != nil || mentions != 3 {
			t.Fatalf("%s: mentions = %d, %v", round, mentions, err)
		}
		fp, _ := s.Fingerprints(ctx, "")
		if !reflect.DeepEqual(fp, map[string]string{"a": "fp-a", "b": "fp-b"}) {
			t.Fatalf("%s: fingerprints = %+v", round, fp)
		}
		docs, err := s.Documents(ctx, []string{"a", "b"})
		if err != nil || len(docs) != 2 {
			t.Fatalf("%s: documents = %+v, %v", round, docs, err)
		}
		for _, d := range docs {
			if d.Source != graph.SourceEngram || d.Private {
				t.Errorf("%s: %s has source %q private %v", round, d.ID, d.Source, d.Private)
			}
		}
		if docs[0].Content != "react sardine" || docs[0].SupersededBy != "b" {
			t.Errorf("%s: document a = %+v", round, docs[0])
		}
		if got := search(t, s, recall.DocumentQuery{Words: []string{"sardine"}}); docIDs(got) != "b,a" && docIDs(got) != "a,b" {
			t.Fatalf("%s: search = %s", round, docIDs(got))
		}
		links, _ := s.LinksOf(ctx, []string{"a"})
		if len(links) != 1 {
			t.Fatalf("%s: links = %+v", round, links)
		}
	}
	check("first open")
	check("second open")
}

// The earlier program may have been stopped without a clean close: the file
// then comes with a write-ahead log that holds its last writes.
func TestUpgradesAVersionTwoFileWhoseWritesAreStillInTheLog(t *testing.T) {
	origin := filepath.Join(t.TempDir(), "v2.db")
	db, err := sql.Open("sqlite", origin)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA journal_mode = WAL`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(versionTwoSchema + versionTwoRows); err != nil {
		t.Fatal(err)
	}
	// The connection is still open, so the rows are in the log and not in the
	// file. The copy is what a stopped program leaves behind.
	path := filepath.Join(t.TempDir(), "v2.db")
	for _, suffix := range []string{"", "-wal", "-shm"} {
		data, err := os.ReadFile(origin + suffix)
		if err != nil {
			t.Fatal(err)
		}
		if suffix == "-wal" && len(data) == 0 {
			t.Fatal("the log is empty: the test would not cover a pending log")
		}
		if err := os.WriteFile(path+suffix, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()
	if v := userVersion(t, s); v != 3 {
		t.Fatalf("user_version = %d, want 3", v)
	}
	st, err := s.Stats(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if st.Entities != 2 || st.ActiveRelations != 1 || st.RetiredRelations != 1 || st.Memories != 2 || st.Links != 1 || st.IngestedAt == nil {
		t.Fatalf("stats = %+v", st)
	}
	fp, _ := s.Fingerprints(ctx, "")
	if !reflect.DeepEqual(fp, map[string]string{"a": "fp-a", "b": "fp-b"}) {
		t.Fatalf("fingerprints = %+v", fp)
	}
	docs, err := s.Documents(ctx, []string{"a", "b"})
	if err != nil || len(docs) != 2 {
		t.Fatalf("documents = %+v, %v", docs, err)
	}
	for _, d := range docs {
		if d.Source != graph.SourceEngram || d.Private {
			t.Errorf("%s has source %q private %v", d.ID, d.Source, d.Private)
		}
	}
}

func TestAVersionOneFileUpgradesToVersionThree(t *testing.T) {
	s, err := Open(writeVersionOne(t))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if v := userVersion(t, s); v != 3 {
		t.Fatalf("user_version = %d, want 3", v)
	}
	docs, _ := s.Documents(ctx, []string{"a", "b"})
	if len(docs) != 2 || docs[0].Source != graph.SourceEngram || docs[0].Private || docs[1].Source != graph.SourceEngram {
		t.Fatalf("documents = %+v", docs)
	}
}

func TestANewFileIsCreatedAtVersionThree(t *testing.T) {
	s, _ := open(t)
	if v := userVersion(t, s); v != 3 {
		t.Fatalf("user_version = %d, want 3", v)
	}
}

func TestAVersionThreeFileIsLeftAlone(t *testing.T) {
	s, path := open(t)
	mustApply(t, s, note("a", 1, "p", "", "t", "words", 0), "f", derived(nil))
	s.Close()
	var before string
	read := func() string {
		db, err := sql.Open("sqlite", path)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		var sc string
		if err := db.QueryRow(`SELECT group_concat(sql, ';') FROM sqlite_master`).Scan(&sc); err != nil {
			t.Fatal(err)
		}
		return sc
	}
	before = read()
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	s2.Close()
	if after := read(); after != before {
		t.Fatal("opening a version three file changed its schema")
	}
}
