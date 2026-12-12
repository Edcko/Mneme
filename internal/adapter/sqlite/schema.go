package sqlite

// schemaVersion is the shape of the file, kept in PRAGMA user_version. A file
// made by version one has no version at all (zero) and has a memories table.
//
//	1: entities, memories (reference only), mentions, relations.
//	2: memories keep their text, type and replacement; a word index over the
//	   text; links between memories; the finished runs per scope.
//	3: every memory belongs to a source (engram or the journal) and may be
//	   private.
const schemaVersion = 3

// schema creates the current shape; every statement is idempotent.
const schema = `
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
	superseded_by TEXT NOT NULL DEFAULT '',
	source        TEXT NOT NULL DEFAULT 'engram',
	private       INTEGER NOT NULL DEFAULT 0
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

// migrateV1Prepare moves the version-one memories table out of the way so the
// current schema can create its own. The index name is taken by the old table,
// and would be lost with it, so it goes first.
const migrateV1Prepare = `
DROP INDEX IF EXISTS idx_memories_project;
ALTER TABLE memories RENAME TO memories_v1;
`

// migrateV1Copy keeps every memory row. The fingerprints become empty, so the
// next ingestion rewrites every memory (which fills the text) while Fingerprints
// still lists them, and a memory that has left the source is still retired.
const migrateV1Copy = `
INSERT INTO memories(id, ref, project, title, updated_at, fingerprint)
	SELECT id, ref, project, title, updated_at, '' FROM memories_v1 ORDER BY rowid;
DROP TABLE memories_v1;
`

// migrateV2 gives a version-two file the two columns of version three. Every
// memory it holds came from engram, which is what the defaults say.
const migrateV2 = `
ALTER TABLE memories ADD COLUMN source TEXT NOT NULL DEFAULT 'engram';
ALTER TABLE memories ADD COLUMN private INTEGER NOT NULL DEFAULT 0;
`
