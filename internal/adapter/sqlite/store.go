// Package sqlite is Mneme's own graph store, backed by a SQLite file that
// Mneme owns. It never opens any other database.
package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode"

	driver "modernc.org/sqlite" // also registers the "sqlite" driver

	"github.com/Edcko/Mneme/v2/internal/graph"
	"github.com/Edcko/Mneme/v2/internal/ingest"
	"github.com/Edcko/Mneme/v2/internal/query"
	"github.com/Edcko/Mneme/v2/internal/recall"
)

var (
	_ ingest.Graph = (*Store)(nil)
	_ query.Reader = (*Store)(nil)
	_ recall.Store = (*Store)(nil)
)

// timeLayout is fixed-width UTC so that text order equals time order.
const timeLayout = "2006-01-02T15:04:05.000000000Z"

func fmtTime(t time.Time) string { return t.UTC().Format(timeLayout) }

func parseTime(s string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}, fmt.Errorf("sqlite: bad stored time %q: %w", s, err)
	}
	return t.UTC(), nil
}

// Store is a SQLite-backed graph store.
type Store struct {
	db *sql.DB
}

// Open opens or creates the database file at path and applies the schema,
// upgrading a file made by an older version in place. It does not create parent
// directories. The file holds the full text of the memories, so a file Open
// creates is private to its owner (mode 0600), and so is an older file that
// the upgrade makes start holding text.
func Open(path string) (*Store, error) {
	if err := createPrivate(path); err != nil {
		return nil, fmt.Errorf("sqlite: open %s: %w", path, err)
	}
	q := url.Values{}
	// _txlock=immediate takes the write lock at BEGIN, so concurrent writers
	// queue on the busy timeout instead of deadlocking on lock upgrade.
	q.Set("_txlock", "immediate")
	q.Add("_pragma", "busy_timeout(5000)")
	q.Add("_pragma", "journal_mode(WAL)")
	q.Add("_pragma", "foreign_keys(1)")
	u := (&url.URL{Path: path}).EscapedPath()
	db, err := sql.Open("sqlite", "file:"+u+"?"+q.Encode())
	if err != nil {
		return nil, fmt.Errorf("sqlite: open %s: %w", path, err)
	}
	migrated, err := initialize(db)
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("sqlite: prepare %s: %w", path, err)
	}
	if migrated {
		// The journal files were created with the mode the file had, and hold
		// the same pages.
		for _, file := range []string{path, path + "-wal", path + "-shm"} {
			if err := tighten(file); err != nil {
				db.Close()
				return nil, fmt.Errorf("sqlite: protect %s: %w", file, err)
			}
		}
	}
	return &Store{db: db}, nil
}

// createPrivate creates an empty database file with mode 0600 when there is
// none. SQLite gives the -wal and -shm files the mode of the database file.
func createPrivate(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return f.Close()
}

// tighten removes every permission of group and others from a file. A file
// that does not exist needs nothing.
func tighten(path string) error {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode().Perm()&0o077 == 0 {
		return nil
	}
	return os.Chmod(path, info.Mode().Perm()&^0o077)
}

// openPatience is how long Open keeps trying while another program holds the
// database: what the busy timeout gives every later statement.
const openPatience = 5 * time.Second

// sqliteBusy is SQLite's primary result code for "the database is locked".
const sqliteBusy = 5

// initialize connects, which switches a new database to WAL, and creates what
// is missing.
//
// The busy timeout does not cover the first switch to WAL: when several
// programs open a new database at the same moment, SQLite refuses the losers
// at once instead of making them wait. Retrying while the database is busy
// makes opening as patient as everything that follows.
//
// It reports whether this call upgraded a version-one file.
func initialize(db *sql.DB) (bool, error) {
	deadline := time.Now().Add(openPatience)
	for wait := 5 * time.Millisecond; ; wait = min(2*wait, 100*time.Millisecond) {
		migrated, err := applySchema(db)
		if err == nil || !isBusy(err) || time.Now().After(deadline) {
			return migrated, err
		}
		time.Sleep(wait)
	}
}

func isBusy(err error) bool {
	var failure *driver.Error
	return errors.As(err, &failure) && failure.Code()&0xff == sqliteBusy
}

// applySchema creates what is missing and upgrades an older file. It runs in
// one transaction, which takes the write lock at BEGIN: programs that open a
// new database at the same time wait for each other, and the one that comes
// second finds the work done. Outside a transaction each statement would start
// as a reader and fail at once when it had to upgrade its lock.
//
// PRAGMA user_version tells the shape of the file: zero with a memories table
// is version one, zero without one is a new file.
func applySchema(db *sql.DB) (migrated bool, err error) {
	tx, err := db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback()

	var version int
	if err := tx.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return false, err
	}
	if version > schemaVersion {
		return false, fmt.Errorf("the file has version %d of the schema, newer than the %d this program knows", version, schemaVersion)
	}
	if version == schemaVersion {
		return false, tx.Commit()
	}
	if version == 0 {
		var tables int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'memories'`).Scan(&tables); err != nil {
			return false, err
		}
		migrated = tables > 0
	}
	if migrated {
		if _, err := tx.Exec(migrateV1Prepare); err != nil {
			return false, err
		}
	}
	if version == 2 {
		if _, err := tx.Exec(migrateV2); err != nil {
			return false, err
		}
	}
	if _, err := tx.Exec(schema); err != nil {
		return false, err
	}
	if migrated {
		if _, err := tx.Exec(migrateV1Copy); err != nil {
			return false, err
		}
	}
	if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version = %d`, schemaVersion)); err != nil {
		return false, err
	}
	return migrated, tx.Commit()
}

// Close releases the database.
func (s *Store) Close() error { return s.db.Close() }

// ---- write side ----

// Fingerprints implements ingest.Graph.
func (v *view) Fingerprints(ctx context.Context, project string) (map[string]string, error) {
	rows, err := v.db.QueryContext(ctx,
		`SELECT id, fingerprint FROM memories WHERE source = ?2 AND (?1 = '' OR project = ?1)`, project, v.source)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, fp string
		if err := rows.Scan(&id, &fp); err != nil {
			return nil, err
		}
		out[id] = fp
	}
	return out, rows.Err()
}

type relKey struct {
	source, target int64
	predicate      string
}

// alreadyStored reports whether the memory is stored with this fingerprint. A
// memory that another source stored under the same ID is an error: it is never
// overwritten.
func alreadyStored(ctx context.Context, tx *sql.Tx, id, source, fingerprint string) (bool, error) {
	var stored, owner string
	err := tx.QueryRowContext(ctx, `SELECT fingerprint, source FROM memories WHERE id = ?`, id).Scan(&stored, &owner)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if owner != source {
		return false, fmt.Errorf("sqlite: memory %s belongs to source %q, not to %q", id, owner, source)
	}
	return stored == fingerprint, nil
}

// putMemory writes the record of m: its reference, its text and the memory
// that replaced it, if any.
func putMemory(ctx context.Context, tx *sql.Tx, source string, m ingest.Memory, fingerprint, supersededBy string) error {
	_, err := tx.ExecContext(ctx, `
		INSERT INTO memories(id, ref, project, type, title, content, updated_at, fingerprint, superseded_by, source, private)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET ref = excluded.ref, project = excluded.project, type = excluded.type,
			title = excluded.title, content = excluded.content, updated_at = excluded.updated_at,
			fingerprint = excluded.fingerprint, superseded_by = excluded.superseded_by, private = excluded.private`,
		m.ID, m.Ref, m.Project, m.Type, m.Title, m.Content, fmtTime(m.UpdatedAt), fingerprint, supersededBy, source, m.Private)
	return err
}

// invalidateRelations ends every active relation the memory asserts at the
// given time and returns how many it ended.
func invalidateRelations(ctx context.Context, tx *sql.Tx, memoryID string, at time.Time) (int, error) {
	r, err := tx.ExecContext(ctx,
		`UPDATE relations SET invalid_at = ? WHERE memory_id = ? AND invalid_at IS NULL`, fmtTime(at), memoryID)
	if err != nil {
		return 0, err
	}
	n, err := r.RowsAffected()
	return int(n), err
}

// Apply implements ingest.Graph.
func (v *view) Apply(ctx context.Context, m ingest.Memory, fingerprint string, d ingest.Derived) (ingest.Applied, error) {
	var res ingest.Applied
	tx, err := v.db.BeginTx(ctx, nil)
	if err != nil {
		return res, err
	}
	defer tx.Rollback()

	if same, err := alreadyStored(ctx, tx, m.ID, v.source, fingerprint); err != nil {
		return res, err
	} else if same {
		return ingest.Applied{Unchanged: true}, nil
	}

	ids := map[ingest.EntityKey]int64{}
	for _, e := range d.Entities {
		var id int64
		err := tx.QueryRowContext(ctx, `
			INSERT INTO entities(project, type, key, name, summary) VALUES (?, ?, ?, ?, ?)
			ON CONFLICT(project, type, key) DO UPDATE SET
				summary = CASE WHEN excluded.summary <> '' THEN excluded.summary ELSE entities.summary END
			RETURNING id`,
			m.Project, string(e.Type), e.Key, e.Name, e.Summary).Scan(&id)
		if err != nil {
			return res, fmt.Errorf("sqlite: upsert entity %q: %w", e.Name, err)
		}
		ids[e.EntityKey] = id
	}

	if err := putMemory(ctx, tx, v.source, m, fingerprint, ""); err != nil {
		return res, err
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM mentions WHERE memory_id = ?`, m.ID); err != nil {
		return res, err
	}
	for _, id := range ids {
		if _, err := tx.ExecContext(ctx,
			`INSERT OR IGNORE INTO mentions(memory_id, entity_id) VALUES (?, ?)`, m.ID, id); err != nil {
			return res, err
		}
	}

	want := map[relKey]bool{}
	for _, r := range d.Relations {
		src, ok1 := ids[r.Source]
		dst, ok2 := ids[r.Target]
		if !ok1 || !ok2 {
			return res, fmt.Errorf("sqlite: relation %q has an endpoint missing from Entities", r.Predicate)
		}
		want[relKey{src, dst, r.Predicate}] = true
	}

	rows, err := tx.QueryContext(ctx,
		`SELECT id, source_id, predicate, target_id FROM relations WHERE memory_id = ? AND invalid_at IS NULL`, m.ID)
	if err != nil {
		return res, err
	}
	have := map[relKey]bool{}
	var stale []int64
	for rows.Next() {
		var id int64
		var k relKey
		if err := rows.Scan(&id, &k.source, &k.predicate, &k.target); err != nil {
			rows.Close()
			return res, err
		}
		if want[k] && !have[k] {
			have[k] = true
		} else {
			stale = append(stale, id)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return res, err
	}
	rows.Close()

	at := fmtTime(m.UpdatedAt)
	for _, id := range stale {
		if _, err := tx.ExecContext(ctx, `UPDATE relations SET invalid_at = ? WHERE id = ?`, at, id); err != nil {
			return res, err
		}
		res.RelationsInvalidated++
	}
	// Insert in the order d asserts them so row ids are deterministic.
	for _, r := range d.Relations {
		k := relKey{ids[r.Source], ids[r.Target], r.Predicate}
		if have[k] {
			continue
		}
		have[k] = true
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO relations(source_id, predicate, target_id, memory_id, valid_from) VALUES (?, ?, ?, ?, ?)`,
			k.source, k.predicate, k.target, m.ID, at); err != nil {
			return res, err
		}
		res.RelationsAdded++
	}
	if err := tx.Commit(); err != nil {
		return ingest.Applied{}, err
	}
	return res, nil
}

// Retire implements ingest.Graph.
func (v *view) Retire(ctx context.Context, memoryID string, at time.Time) (ingest.Applied, error) {
	tx, err := v.db.BeginTx(ctx, nil)
	if err != nil {
		return ingest.Applied{}, err
	}
	defer tx.Rollback()

	var one int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM memories WHERE id = ? AND source = ?`, memoryID, v.source).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return ingest.Applied{}, nil
	}
	if err != nil {
		return ingest.Applied{}, err
	}
	n, err := invalidateRelations(ctx, tx, memoryID, at)
	if err != nil {
		return ingest.Applied{}, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM mentions WHERE memory_id = ?`, memoryID); err != nil {
		return ingest.Applied{}, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM memories WHERE id = ?`, memoryID); err != nil {
		return ingest.Applied{}, err
	}
	if err := tx.Commit(); err != nil {
		return ingest.Applied{}, err
	}
	return ingest.Applied{RelationsInvalidated: n}, nil
}

// Supersede implements ingest.Graph.
func (v *view) Supersede(ctx context.Context, m ingest.Memory, fingerprint string, at time.Time) (ingest.Applied, error) {
	if m.SupersededBy == "" {
		return ingest.Applied{}, fmt.Errorf("sqlite: supersede %s: no replacement given", m.ID)
	}
	tx, err := v.db.BeginTx(ctx, nil)
	if err != nil {
		return ingest.Applied{}, err
	}
	defer tx.Rollback()

	if same, err := alreadyStored(ctx, tx, m.ID, v.source, fingerprint); err != nil {
		return ingest.Applied{}, err
	} else if same {
		return ingest.Applied{Unchanged: true}, nil
	}
	if err := putMemory(ctx, tx, v.source, m, fingerprint, m.SupersededBy); err != nil {
		return ingest.Applied{}, err
	}
	n, err := invalidateRelations(ctx, tx, m.ID, at)
	if err != nil {
		return ingest.Applied{}, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM mentions WHERE memory_id = ?`, m.ID); err != nil {
		return ingest.Applied{}, err
	}
	if err := tx.Commit(); err != nil {
		return ingest.Applied{}, err
	}
	return ingest.Applied{RelationsInvalidated: n}, nil
}

// SetLinks implements ingest.Graph.
func (v *view) SetLinks(ctx context.Context, project string, links []graph.Link) (int, error) {
	if !v.isEngram() {
		if len(links) > 0 {
			return 0, fmt.Errorf("sqlite: the %s source has no links to store", v.source)
		}
		return 0, nil
	}
	tx, err := v.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()

	stored, err := storedLinks(ctx, tx)
	if err != nil {
		return 0, err
	}
	inScope := func(l storedLink) bool { return project == "" || l.Project == project }

	changed := 0
	kept := map[string]bool{}
	for _, l := range links {
		row := newStoredLink(l)
		kept[l.ID] = true
		old, found := stored[l.ID]
		if found && old == row {
			continue
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO links(id, kind, source, target, project, confidence, reason, judged_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(id) DO UPDATE SET kind = excluded.kind, source = excluded.source,
				target = excluded.target, project = excluded.project, confidence = excluded.confidence,
				reason = excluded.reason, judged_at = excluded.judged_at`,
			row.ID, row.Kind, row.Source, row.Target, row.Project, row.Confidence, row.Reason, row.JudgedAt); err != nil {
			return 0, err
		}
		stored[l.ID] = row
		changed++
	}
	for id, l := range stored {
		if kept[id] || !inScope(l) {
			continue
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM links WHERE id = ?`, id); err != nil {
			return 0, err
		}
		changed++
	}
	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return changed, nil
}

// storedLink is a link as the table holds it, comparable field by field.
type storedLink struct {
	ID, Kind, Source, Target, Project string
	Confidence                        float64
	Reason, JudgedAt                  string
}

func newStoredLink(l graph.Link) storedLink {
	return storedLink{l.ID, string(l.Kind), l.Source, l.Target, l.Project, l.Confidence, l.Reason, fmtTime(l.JudgedAt)}
}

func storedLinks(ctx context.Context, tx *sql.Tx) (map[string]storedLink, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id, kind, source, target, project, confidence, reason, judged_at FROM links`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]storedLink{}
	for rows.Next() {
		var l storedLink
		if err := rows.Scan(&l.ID, &l.Kind, &l.Source, &l.Target, &l.Project, &l.Confidence, &l.Reason, &l.JudgedAt); err != nil {
			return nil, err
		}
		out[l.ID] = l
	}
	return out, rows.Err()
}

// MarkIngested implements ingest.Graph.
func (v *view) MarkIngested(ctx context.Context, project string, at time.Time) error {
	if !v.isEngram() {
		// Only engram has a freshness mark; the journal is read on every recall.
		return nil
	}
	_, err := v.db.ExecContext(ctx, `
		INSERT INTO runs(project, finished_at) VALUES (?, ?)
		ON CONFLICT(project) DO UPDATE SET finished_at = excluded.finished_at`, project, fmtTime(at))
	return err
}

// ---- read side ----

const entityCols = `e.id, e.project, e.type, e.name, e.summary,
	(SELECT COUNT(*) FROM mentions mn WHERE mn.entity_id = e.id)`

func scanEntities(rows *sql.Rows) ([]graph.Entity, error) {
	defer rows.Close()
	out := []graph.Entity{}
	for rows.Next() {
		var e graph.Entity
		var typ string
		if err := rows.Scan(&e.ID, &e.Project, &typ, &e.Name, &e.Summary, &e.Mentions); err != nil {
			return nil, err
		}
		e.Type = graph.EntityType(typ)
		out = append(out, e)
	}
	return out, rows.Err()
}

func jsonIDs(ids []int64) string {
	b, _ := json.Marshal(ids)
	return string(b)
}

// Entity implements query.Reader.
func (s *Store) Entity(ctx context.Context, id int64) (graph.Entity, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+entityCols+` FROM entities e WHERE e.id = ?`, id)
	if err != nil {
		return graph.Entity{}, err
	}
	es, err := scanEntities(rows)
	if err != nil {
		return graph.Entity{}, err
	}
	if len(es) == 0 {
		return graph.Entity{}, fmt.Errorf("entity %d: %w", id, graph.ErrNotFound)
	}
	return es[0], nil
}

// EntitiesByID implements query.Reader.
func (s *Store) EntitiesByID(ctx context.Context, ids []int64) ([]graph.Entity, error) {
	if len(ids) == 0 {
		return []graph.Entity{}, nil
	}
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+entityCols+` FROM entities e WHERE e.id IN (SELECT value FROM json_each(?)) ORDER BY e.id`, jsonIDs(ids))
	if err != nil {
		return nil, err
	}
	return scanEntities(rows)
}

// EntitiesByKey implements query.Reader.
func (s *Store) EntitiesByKey(ctx context.Context, project, key string) ([]graph.Entity, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+entityCols+` FROM entities e
		WHERE e.key = ?1 AND (?2 = '' OR e.project = ?2)
		  AND EXISTS (SELECT 1 FROM mentions mn WHERE mn.entity_id = e.id)
		ORDER BY e.project, e.type, e.id`, key, project)
	if err != nil {
		return nil, err
	}
	return scanEntities(rows)
}

// ftsQuery turns free text into a safe FTS5 expression: every alphanumeric
// term becomes a quoted prefix match, so operators and punctuation in the
// input are never interpreted. It returns "" when no term remains.
func ftsQuery(text string) string {
	terms := strings.FieldsFunc(text, func(r rune) bool {
		return !(r == '+' || r == '#' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r > 127)
	})
	for i, t := range terms {
		terms[i] = `"` + strings.ReplaceAll(t, `"`, `""`) + `"*`
	}
	return strings.Join(terms, " ")
}

// FindEntities implements query.Reader.
func (s *Store) FindEntities(ctx context.Context, f query.EntityFilter) ([]graph.Entity, error) {
	where := []string{
		`(?1 = '' OR e.project = ?1)`,
		`(?2 = '' OR e.type = ?2)`,
		`EXISTS (SELECT 1 FROM mentions mn WHERE mn.entity_id = e.id)`,
	}
	args := []any{f.Project, string(f.Type)}
	if strings.TrimSpace(f.Text) != "" {
		var alts []string
		if fts := ftsQuery(f.Text); fts != "" {
			args = append(args, fts)
			alts = append(alts, fmt.Sprintf(`e.id IN (SELECT rowid FROM entities_fts WHERE entities_fts MATCH ?%d)`, len(args)))
		}
		if canon := graph.CanonicalName(graph.TypeConcept, f.Text); canon != "" {
			args = append(args, canon)
			alts = append(alts, fmt.Sprintf(`instr(e.key, ?%d) > 0`, len(args)))
		}
		if len(alts) == 0 {
			return []graph.Entity{}, nil
		}
		where = append(where, "("+strings.Join(alts, " OR ")+")")
	}
	limit := f.Limit
	if limit <= 0 {
		limit = -1
	}
	args = append(args, limit)
	q := fmt.Sprintf(`SELECT %s FROM entities e WHERE %s ORDER BY 6 DESC, e.name, e.id LIMIT ?%d`,
		entityCols, strings.Join(where, " AND "), len(args))
	rows, err := s.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	return scanEntities(rows)
}

// RelationsOf implements query.Reader.
func (s *Store) RelationsOf(ctx context.Context, ids []int64, includeInvalid bool) ([]graph.Relation, error) {
	if len(ids) == 0 {
		return []graph.Relation{}, nil
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT r.id, r.source_id, es.name, r.predicate, r.target_id, et.name, r.memory_id, r.valid_from, r.invalid_at
		FROM relations r
		JOIN entities es ON es.id = r.source_id
		JOIN entities et ON et.id = r.target_id
		WHERE (r.source_id IN (SELECT value FROM json_each(?1)) OR r.target_id IN (SELECT value FROM json_each(?1)))
		  AND (?2 OR r.invalid_at IS NULL)
		ORDER BY r.valid_from DESC, r.id DESC`, jsonIDs(ids), includeInvalid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []graph.Relation{}
	for rows.Next() {
		var r graph.Relation
		var from string
		var inv sql.NullString
		if err := rows.Scan(&r.ID, &r.SourceID, &r.SourceName, &r.Predicate, &r.TargetID, &r.TargetName, &r.MemoryID, &from, &inv); err != nil {
			return nil, err
		}
		if r.ValidFrom, err = parseTime(from); err != nil {
			return nil, err
		}
		if inv.Valid {
			t, err := parseTime(inv.String)
			if err != nil {
				return nil, err
			}
			r.InvalidAt = &t
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Evidence implements query.Reader.
func (s *Store) Evidence(ctx context.Context, entityID int64, limit int) ([]graph.MemoryRef, error) {
	if limit <= 0 {
		limit = -1
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT m.id, m.ref, m.title, m.type, m.project, m.updated_at
		FROM mentions mn JOIN memories m ON m.id = mn.memory_id
		WHERE mn.entity_id = ? AND m.superseded_by = ''
		ORDER BY m.updated_at DESC, m.id LIMIT ?`, entityID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []graph.MemoryRef{}
	for rows.Next() {
		var r graph.MemoryRef
		var at string
		if err := rows.Scan(&r.ID, &r.Ref, &r.Title, &r.Type, &r.Project, &at); err != nil {
			return nil, err
		}
		if r.UpdatedAt, err = parseTime(at); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ActiveEdges implements query.Reader.
func (s *Store) ActiveEdges(ctx context.Context, project string) ([]graph.Edge, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT r.source_id, r.target_id FROM relations r
		JOIN entities es ON es.id = r.source_id
		WHERE r.invalid_at IS NULL AND (?1 = '' OR es.project = ?1)
		ORDER BY r.id`, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []graph.Edge{}
	for rows.Next() {
		var e graph.Edge
		if err := rows.Scan(&e.Source, &e.Target); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// Stats implements query.Reader.
func (s *Store) Stats(ctx context.Context, project string) (graph.Stats, error) {
	var st graph.Stats
	var ingested sql.NullString
	err := s.db.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM entities e WHERE (?1 = '' OR e.project = ?1)
			AND EXISTS (SELECT 1 FROM mentions mn WHERE mn.entity_id = e.id)),
		(SELECT COUNT(*) FROM relations r JOIN entities es ON es.id = r.source_id
			WHERE r.invalid_at IS NULL AND (?1 = '' OR es.project = ?1)),
		(SELECT COUNT(*) FROM relations r JOIN entities es ON es.id = r.source_id
			WHERE r.invalid_at IS NOT NULL AND (?1 = '' OR es.project = ?1)),
		(SELECT COUNT(*) FROM memories m WHERE (?1 = '' OR m.project = ?1)),
		(SELECT COUNT(*) FROM links l WHERE (?1 = '' OR l.project = ?1)),
		(SELECT MAX(finished_at) FROM runs WHERE project = '' OR project = ?1)`, project).
		Scan(&st.Entities, &st.ActiveRelations, &st.RetiredRelations, &st.Memories, &st.Links, &ingested)
	if err != nil {
		return st, err
	}
	if ingested.Valid {
		t, err := parseTime(ingested.String)
		if err != nil {
			return st, err
		}
		st.IngestedAt = &t
	}
	return st, nil
}

// ---- recall side ----

const documentCols = `m.id, m.ref, m.title, m.type, m.project, m.updated_at, m.content, m.superseded_by, m.source, m.private`

func scanDocuments(rows *sql.Rows) ([]graph.Document, error) {
	defer rows.Close()
	out := []graph.Document{}
	for rows.Next() {
		var d graph.Document
		var at string
		if err := rows.Scan(&d.ID, &d.Ref, &d.Title, &d.Type, &d.Project, &at, &d.Content, &d.SupersededBy, &d.Source, &d.Private); err != nil {
			return nil, err
		}
		t, err := parseTime(at)
		if err != nil {
			return nil, err
		}
		d.UpdatedAt = t
		out = append(out, d)
	}
	return out, rows.Err()
}

func jsonStrings(ids []string) string {
	b, _ := json.Marshal(ids)
	return string(b)
}

// matchTerm quotes text as one FTS5 string, so that whatever it holds is data.
// It reports false for text with no letter or digit, which no word can match.
func matchTerm(text string) (string, bool) {
	if !strings.ContainsFunc(text, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
		return "", false
	}
	return `"` + strings.ReplaceAll(text, `"`, `""`) + `"`, true
}

// scopeFilter narrows documents by project, source, time window and type. Its
// parameters are ?1 to ?6, bound by scopeArgs. Times compare as text, which is
// exact because fmtTime is fixed-width UTC; a zero time leaves its side open.
const scopeFilter = `(?1 = 0 OR (m.project <> '' AND m.project IN (SELECT value FROM json_each(?2))))
	AND (?3 = '' OR m.source = ?3)
	AND (?4 = '' OR m.updated_at >= ?4)
	AND (?5 = '' OR m.updated_at <= ?5)
	AND (?6 = '' OR m.type = ?6)`

func scopeArgs(q recall.DocumentQuery) []any {
	projects := q.Projects
	if projects == nil {
		projects = []string{}
	}
	var since, until string
	if !q.Since.IsZero() {
		since = fmtTime(q.Since)
	}
	if !q.Until.IsZero() {
		until = fmtTime(q.Until)
	}
	return []any{len(projects), jsonStrings(projects), q.Source, since, until, q.Type}
}

// SearchDocuments implements recall.Store.
func (s *Store) SearchDocuments(ctx context.Context, q recall.DocumentQuery) ([]graph.Document, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = -1
	}
	if q.Newest {
		rows, err := s.db.QueryContext(ctx, `
			SELECT `+documentCols+` FROM memories m
			WHERE `+scopeFilter+`
			ORDER BY m.updated_at DESC, m.id
			LIMIT ?7`, append(scopeArgs(q), limit)...)
		if err != nil {
			return nil, err
		}
		return scanDocuments(rows)
	}
	var terms []string
	for _, w := range q.Words {
		if t, ok := matchTerm(w); ok {
			terms = append(terms, t)
		}
	}
	for _, p := range q.Prefixes {
		if t, ok := matchTerm(p); ok {
			terms = append(terms, t+"*")
		}
	}
	if len(terms) == 0 {
		return []graph.Document{}, nil
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+documentCols+`
		FROM memories_fts f JOIN memories m ON m.seq = f.rowid
		WHERE memories_fts MATCH ?7 AND `+scopeFilter+`
		ORDER BY bm25(memories_fts, 10.0, 1.0), m.updated_at DESC, m.id
		LIMIT ?8`, append(scopeArgs(q), strings.Join(terms, " OR "), limit)...)
	if err != nil {
		return nil, err
	}
	return scanDocuments(rows)
}

// Projects implements recall.Store.
func (s *Store) Projects(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT project FROM memories WHERE project <> '' ORDER BY project`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	projects := []string{}
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		projects = append(projects, p)
	}
	return projects, rows.Err()
}

// Documents implements recall.Store.
func (s *Store) Documents(ctx context.Context, ids []string) ([]graph.Document, error) {
	if len(ids) == 0 {
		return []graph.Document{}, nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+documentCols+` FROM memories m
		WHERE m.id IN (SELECT value FROM json_each(?)) ORDER BY m.id`, jsonStrings(ids))
	if err != nil {
		return nil, err
	}
	return scanDocuments(rows)
}

// Replaced implements recall.Store.
func (s *Store) Replaced(ctx context.Context, ids []string) ([]graph.Document, error) {
	if len(ids) == 0 {
		return []graph.Document{}, nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+documentCols+` FROM memories m
		WHERE m.superseded_by <> '' AND m.superseded_by IN (SELECT value FROM json_each(?)) ORDER BY m.id`, jsonStrings(ids))
	if err != nil {
		return nil, err
	}
	return scanDocuments(rows)
}

// LinksOf implements recall.Store.
func (s *Store) LinksOf(ctx context.Context, memoryIDs []string) ([]graph.Link, error) {
	out := []graph.Link{}
	if len(memoryIDs) == 0 {
		return out, nil
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT `+linkCols+` FROM links l
		WHERE l.source IN (SELECT value FROM json_each(?1)) OR l.target IN (SELECT value FROM json_each(?1))
		ORDER BY l.id`, jsonStrings(memoryIDs))
	if err != nil {
		return nil, err
	}
	return scanLinks(rows)
}

// linkCols are the columns scanLinks reads, of a links table named l.
const linkCols = `l.id, l.kind, l.source, l.target, l.project, l.confidence, l.reason, l.judged_at`

// scanLinks reads rows of linkCols and closes them.
func scanLinks(rows *sql.Rows) ([]graph.Link, error) {
	defer rows.Close()
	out := []graph.Link{}
	for rows.Next() {
		var l graph.Link
		var kind, judged string
		if err := rows.Scan(&l.ID, &kind, &l.Source, &l.Target, &l.Project, &l.Confidence, &l.Reason, &judged); err != nil {
			return nil, err
		}
		l.Kind = graph.LinkKind(kind)
		var err error
		if l.JudgedAt, err = parseTime(judged); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// OutsideReplacements implements ingest.Graph. Only a link between a memory
// and the replacement recorded for it counts: a run over every project chose
// that replacement among every link it saw.
func (v *view) OutsideReplacements(ctx context.Context, project string) ([]graph.Link, error) {
	if !v.isEngram() {
		return []graph.Link{}, nil
	}
	rows, err := v.db.QueryContext(ctx, `
		SELECT `+linkCols+`
		FROM memories m
		JOIN links l ON l.target = m.id AND l.source = m.superseded_by AND l.kind = ?2
		JOIN memories r ON r.id = l.source
		WHERE m.project = ?1 AND r.project <> ?1
		ORDER BY l.id`, project, string(graph.LinkSupersedes))
	if err != nil {
		return nil, err
	}
	return scanLinks(rows)
}
