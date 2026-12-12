// Package ingest keeps the graph in step with a memory source: it reads a
// snapshot of memories, derives facts from the ones that changed and retires
// the ones that are gone.
package ingest

import (
	"context"
	"time"

	"github.com/Edcko/Mneme/internal/graph"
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
	// SupersededBy is the ID of the memory that replaced this one, if any.
	SupersededBy string
}

// Live reports whether the memory still contributes facts to the graph.
func (m Memory) Live() bool { return !m.Deleted && m.SupersededBy == "" }

// Source reads memories from an external memory system.
type Source interface {
	// Snapshot returns every memory of project, or of all projects when
	// project is empty. The result must be complete: a memory missing from it
	// is treated as removed from the source.
	Snapshot(ctx context.Context, project string) ([]Memory, error)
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
type Graph interface {
	// Fingerprints returns memory ID to fingerprint for every ingested memory
	// of project, or of all projects when project is empty.
	Fingerprints(ctx context.Context, project string) (map[string]string, error)

	// Apply makes the graph reflect exactly the facts d derived from m, in one
	// atomic step:
	//   - entities are upserted by (m.Project, Type, Key); a non-empty Summary
	//     replaces the stored one;
	//   - the mentions of m are replaced by d.Entities, and m is recorded as
	//     evidence (ID, Ref, Title, Project, UpdatedAt);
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

	// Retire invalidates, at time at, every active relation of the memory,
	// removes its mentions and forgets its fingerprint, in one atomic step.
	// Retiring an unknown memory changes nothing.
	Retire(ctx context.Context, memoryID string, at time.Time) (Applied, error)
}
