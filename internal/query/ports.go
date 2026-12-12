// Package query answers questions about the graph: finding entities, walking
// their neighborhood, reading their history and grouping them.
package query

import (
	"context"

	"github.com/Edcko/Mneme/internal/graph"
)

// EntityFilter narrows an entity listing.
type EntityFilter struct {
	// Project restricts to one project; empty means every project.
	Project string
	// Type restricts to one entity type; empty means any type.
	Type graph.EntityType
	// Text restricts to full-text matches on name and summary; empty means no
	// text filter.
	Text string
	// Limit caps the number of results.
	Limit int
}

// Reader is the read side of the graph store.
//
// An entity is live while at least one live memory mentions it. Listings
// return live entities only; lookups by id also return entities that survive
// only as part of history.
type Reader interface {
	// Entity returns the entity with the given id, or graph.ErrNotFound.
	Entity(ctx context.Context, id int64) (graph.Entity, error)

	// EntitiesByID returns the entities with the given ids, in no particular
	// order. Unknown ids are skipped.
	EntitiesByID(ctx context.Context, ids []int64) ([]graph.Entity, error)

	// EntitiesByKey returns the live entities whose canonical name equals
	// key, in project or in every project when project is empty.
	EntitiesByKey(ctx context.Context, project, key string) ([]graph.Entity, error)

	// FindEntities returns live entities that match f, ordered by mentions
	// descending and then by name. f.Limit is always positive.
	FindEntities(ctx context.Context, f EntityFilter) ([]graph.Entity, error)

	// RelationsOf returns the relations that touch any of ids as source or
	// target, most recent ValidFrom first. Invalidated relations are included
	// only when includeInvalid is true.
	RelationsOf(ctx context.Context, ids []int64, includeInvalid bool) ([]graph.Relation, error)

	// Evidence returns up to limit live memories that mention the entity,
	// most recently updated first.
	Evidence(ctx context.Context, entityID int64, limit int) ([]graph.MemoryRef, error)

	// ActiveEdges returns one edge per active relation in project, or in
	// every project when project is empty.
	ActiveEdges(ctx context.Context, project string) ([]graph.Edge, error)

	// Stats counts live entities, relations and ingested memories in project,
	// or everywhere when project is empty.
	Stats(ctx context.Context, project string) (graph.Stats, error)
}
