package sqlite

// schema is applied on every Open; every statement is idempotent.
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

CREATE TABLE IF NOT EXISTS memories (
	id          TEXT PRIMARY KEY,
	ref         INTEGER NOT NULL,
	project     TEXT NOT NULL DEFAULT '',
	title       TEXT NOT NULL,
	updated_at  TEXT NOT NULL,
	fingerprint TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_memories_project ON memories(project);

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
