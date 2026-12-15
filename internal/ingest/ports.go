// Package ingest keeps the graph in step with a memory source: it reads a
// snapshot of memories, derives facts from the ones that changed and retires
// the ones that are gone.
package ingest

import (
	"context"
	"time"

	"github.com/Edcko/Mneme/v2/internal/graph"
)

// Memory is one record read from a memory source.
type Memory struct {
	// ID is the memory's stable identity in its source (engram's sync_id).
	ID string
	// Ref is the source-local numeric id, used to look the memory up there.
	Ref       int64
	Project   string
	Type      string
	Title     string
	Content   string
	UpdatedAt time.Time
	// Deleted marks a memory the source soft-deleted.
	Deleted bool
	// SupersededBy is the ID of the memory that replaced this one, if any. A
	// source may leave it empty and report the replacement as a link instead.
	SupersededBy string
	// SupersededAt is when the replacement was established; zero when unknown.
	SupersededAt time.Time
	// Private marks a memory whose text must not leave the machine. Its Title
	// is then a safe line that holds none of that text.
	Private bool
}

// Live reports whether the memory still contributes facts to the graph.
func (m Memory) Live() bool { return !m.Deleted && m.SupersededBy == "" }

// StatusJudged is the Status of a link that a judge settled.
const StatusJudged = "judged"

// Link is a relation between two memories as the source reports it, settled
// or not. Source and Target are memory IDs; in a supersedes link Source is the
// newer memory.
type Link struct {
	// ID is the link's stable identity in the source.
	ID string
	// Kind is the source's word for the relation, such as related or
	// supersedes.
	Kind string
	// Status is the source's word for how settled the link is.
	Status     string
	Source     string
	Target     string
	Confidence float64
	Reason     string
	// UpdatedAt is when the link last changed, which for a judged link is when
	// it was judged.
	UpdatedAt time.Time
}

// Snapshot is everything a source holds for a scope at one moment.
type Snapshot struct {
	Memories []Memory
	// Links holds every link between memories of the scope, of any kind and
	// status. The ingestion decides which ones to keep.
	Links []Link
	// Warnings say what the source held and could not read, such as a
	// malformed record. What they name is not in Memories.
	Warnings []string
}

// Source reads memories from an external memory system.
type Source interface {
	// Snapshot returns every memory of project and the links between them, or
	// of all projects when project is empty. The result must be complete: a
	// memory or link missing from it is treated as removed from the source.
	//
	// A source that cannot be read at all, such as a program that is not
	// installed, reports it with Unavailable.
	Snapshot(ctx context.Context, project string) (Snapshot, error)
}

// EntityKey identifies an entity inside one project.
type EntityKey struct {
	Type graph.EntityType
	// Key is graph.CanonicalName(Type, name).
	Key string
}

// DerivedEntity is an entity a memory mentions.
type DerivedEntity struct {
	EntityKey
	Name    string
	Summary string
}

// DerivedRelation is a relation a memory asserts between two of its entities.
type DerivedRelation struct {
	Source    EntityKey
	Predicate string
	Target    EntityKey
}

// Derived is everything one memory contributes to the graph. Every relation
// endpoint also appears in Entities.
type Derived struct {
	Entities  []DerivedEntity
	Relations []DerivedRelation
}

// Applied reports what a write changed.
type Applied struct {
	// Unchanged is true when the graph already reflected the memory.
	Unchanged            bool
	RelationsAdded       int
	RelationsInvalidated int
}

// Graph is the write side of the graph store.
//
// The store keeps one record per memory that the source still holds: its
// reference (ID, Ref, Type, Title, Project, UpdatedAt), its text (Title and
// Content, searchable by word), the ID of the memory that replaced it, if any,
// and its fingerprint. A memory is either current, and then it contributes
// facts, or superseded, and then it contributes none.
//
// A Graph is the store as one source sees it: every method reads and writes
// the memories of that source alone, so a run never retires or replaces what
// another source stored.
type Graph interface {
	// Fingerprints returns memory ID to fingerprint for every stored memory of
	// project, current or superseded, or of all projects when project is empty.
	Fingerprints(ctx context.Context, project string) (map[string]string, error)

	// Apply stores m as a current memory and makes the graph reflect exactly
	// the facts d derived from it, in one atomic step:
	//   - the record of m is written, with no replacement;
	//   - entities are upserted by (m.Project, Type, Key); a non-empty Summary
	//     replaces the stored one;
	//   - the mentions of m are replaced by d.Entities;
	//   - active relations of m that d no longer asserts get InvalidAt =
	//     m.UpdatedAt;
	//   - relations of m that d still asserts are left untouched;
	//   - new relations are inserted active with ValidFrom = m.UpdatedAt;
	//   - fingerprint is recorded for m.ID.
	// Two relations of m are the same when source entity, predicate and target
	// entity match.
	//
	// Apply is idempotent: when the stored fingerprint of m.ID already equals
	// fingerprint it changes nothing and reports Unchanged.
	Apply(ctx context.Context, m Memory, fingerprint string, d Derived) (Applied, error)

	// Supersede stores m as a memory that m.SupersededBy replaced, in one
	// atomic step: the record of m is written with that replacement, every
	// active relation of m gets InvalidAt = at, the mentions of m are removed
	// and fingerprint is recorded for m.ID. The text stays searchable.
	//
	// Supersede is idempotent in the same way as Apply.
	Supersede(ctx context.Context, m Memory, fingerprint string, at time.Time) (Applied, error)

	// Retire forgets a memory the source no longer holds, in one atomic step:
	// every active relation of the memory gets InvalidAt = at, and its
	// mentions, its record with its text and its fingerprint are removed.
	// Retiring an unknown memory changes nothing.
	Retire(ctx context.Context, memoryID string, at time.Time) (Applied, error)

	// SetLinks makes the stored links of a scope equal to links, in one atomic
	// step, and reports how many were added, changed or removed. The scope is
	// every stored link whose Project equals project, or every stored link
	// when project is empty. Storing the same links again changes nothing and
	// reports zero.
	SetLinks(ctx context.Context, project string, links []graph.Link) (int, error)

	// OutsideReplacements returns the links by which a memory stored under
	// another project replaced a memory of project: for each memory of project
	// whose recorded replacement is stored elsewhere, the supersedes links
	// between the two, ordered by ID. A run limited to one project cannot see
	// them, because the snapshot of a project holds only the links inside it.
	OutsideReplacements(ctx context.Context, project string) ([]graph.Link, error)

	// MarkIngested records that a run covering project, or every project when
	// it is empty, finished at the given time.
	MarkIngested(ctx context.Context, project string, at time.Time) error
}
