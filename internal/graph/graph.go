// Package graph is Mneme's domain: a temporal knowledge graph of entities and
// relations derived from an agent's memories. It performs no I/O.
package graph

import (
	"errors"
	"time"
)

// ErrNotFound reports that an entity does not exist.
var ErrNotFound = errors.New("graph: not found")

// EntityType classifies what an entity represents.
type EntityType string

const (
	TypePerson   EntityType = "person"
	TypeProject  EntityType = "project"
	TypeFile     EntityType = "file"
	TypeTool     EntityType = "tool"
	TypeConcept  EntityType = "concept"
	TypeLanguage EntityType = "language"
)

// EntityTypes lists every valid type in display order.
func EntityTypes() []EntityType {
	return []EntityType{TypeProject, TypeTool, TypeLanguage, TypeFile, TypePerson, TypeConcept}
}

// Valid reports whether t is a known entity type.
func (t EntityType) Valid() bool {
	for _, known := range EntityTypes() {
		if t == known {
			return true
		}
	}
	return false
}

// Entity is a named node. Two names denote the same entity when they share
// project, type and canonical name (see CanonicalName).
type Entity struct {
	ID      int64      `json:"id"`
	Name    string     `json:"name"`
	Type    EntityType `json:"type"`
	Summary string     `json:"summary,omitempty"`
	Project string     `json:"project,omitempty"`
	// Mentions is the number of live memories that mention the entity. An
	// entity with no mentions is kept only so that history stays readable.
	Mentions int `json:"mentions"`
}

// Relation is a directed edge asserted by one memory. Relations are never
// deleted: when the memory stops asserting one, InvalidAt is set.
type Relation struct {
	ID         int64      `json:"id"`
	SourceID   int64      `json:"source_id"`
	SourceName string     `json:"source_name"`
	Predicate  string     `json:"predicate"`
	TargetID   int64      `json:"target_id"`
	TargetName string     `json:"target_name"`
	MemoryID   string     `json:"memory_id"`
	ValidFrom  time.Time  `json:"valid_from"`
	InvalidAt  *time.Time `json:"invalid_at,omitempty"`
}

// Active reports whether the relation is still asserted.
func (r Relation) Active() bool { return r.InvalidAt == nil }

// MemoryRef points back to the source memory that supports a fact.
type MemoryRef struct {
	// ID is the memory's stable identity in its source.
	ID string `json:"id"`
	// Ref is the source-local numeric id, used to look the memory up there.
	Ref       int64     `json:"ref"`
	Title     string    `json:"title"`
	Project   string    `json:"project,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// Node is an entity reached by a traversal, with its distance from the seed.
type Node struct {
	Entity
	Depth int `json:"depth"`
}

// Neighborhood is the result of a traversal around a seed entity.
type Neighborhood struct {
	Seed      Entity     `json:"seed"`
	Nodes     []Node     `json:"nodes"`
	Relations []Relation `json:"relations"`
	// Truncated reports that the node limit cut the traversal short.
	Truncated bool `json:"truncated"`
}

// Community is a group of entities connected through active relations.
type Community struct {
	Members []Entity `json:"members"`
}

// Edge is an undirected view of one active relation.
type Edge struct {
	Source int64
	Target int64
}

// Stats summarizes the size of a graph.
type Stats struct {
	Entities         int `json:"entities"`
	ActiveRelations  int `json:"active_relations"`
	RetiredRelations int `json:"retired_relations"`
	Memories         int `json:"memories"`
}
