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

// Associated is the predicate of a symmetric fact: the same memory mentions
// both entities. It says that they go together, not how they relate.
const Associated = "asociado_con"

// Symmetric reports whether a predicate holds in both directions. A symmetric
// fact is stored once, with its two ends in a fixed order.
func Symmetric(predicate string) bool { return predicate == Associated }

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
	// Weight is the number of memories that state the fact: the ones that
	// still do while it holds, all the ones that did once it ended. Queries
	// set it; a stored assertion has none.
	Weight int `json:"weight,omitempty"`
}

// Active reports whether the relation is still asserted.
func (r Relation) Active() bool { return r.InvalidAt == nil }

// MemoryRef points back to the source memory that supports a fact.
type MemoryRef struct {
	// ID is the memory's stable identity in its source.
	ID string `json:"id"`
	// Ref is the source-local numeric id, used to look the memory up there.
	Ref   int64  `json:"ref"`
	Title string `json:"title"`
	// Type is the kind of memory in its source, such as decision or bugfix.
	Type      string    `json:"type,omitempty"`
	Project   string    `json:"project,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
}

// The sources a stored memory can come from.
const (
	// SourceEngram is engram, the memory of the coding agents.
	SourceEngram = "engram"
	// SourceJournal is the journal the assistant keeps of what it heard, what
	// it did and what it was asked to remember.
	SourceJournal = "journal"
)

// TypeNote is the type of a note: what the owner asked the assistant to keep
// in mind about a topic. Every other type belongs to its source.
const TypeNote = "note"

// Document is a stored memory with its text.
type Document struct {
	MemoryRef
	Content string `json:"content"`
	// SupersededBy is the ID of the memory that replaced this one. It is empty
	// for a current memory.
	SupersededBy string `json:"superseded_by,omitempty"`
	// Source is the source the memory came from, such as SourceEngram.
	Source string `json:"source,omitempty"`
	// Private marks a memory whose text must not leave the machine. Its Title
	// is then a safe line that holds none of that text; its Content does hold
	// it.
	Private bool `json:"private,omitempty"`
}

// LinkKind says how two memories relate, in the words of the memory source.
type LinkKind string

const (
	// LinkRelated joins two memories about the same thing.
	LinkRelated LinkKind = "related"
	// LinkCompatible joins two memories that hold together.
	LinkCompatible LinkKind = "compatible"
	// LinkScoped joins two memories that both hold, each in its own scope.
	LinkScoped LinkKind = "scoped"
	// LinkSupersedes says that the source memory replaces the target.
	LinkSupersedes LinkKind = "supersedes"
	// LinkConflicts joins two memories that contradict each other.
	LinkConflicts LinkKind = "conflicts_with"
)

// Valid reports whether k is a kind of link the graph keeps.
func (k LinkKind) Valid() bool {
	switch k {
	case LinkRelated, LinkCompatible, LinkScoped, LinkSupersedes, LinkConflicts:
		return true
	}
	return false
}

// Link is a judged relation between two memories, mirrored from the memory
// source. Source and Target are memory IDs.
type Link struct {
	// ID is the link's stable identity in the memory source.
	ID     string   `json:"id"`
	Kind   LinkKind `json:"kind"`
	Source string   `json:"source"`
	Target string   `json:"target"`
	// Project is the project both memories belong to. It is empty when they
	// belong to different projects: such a link is no project's own.
	Project    string    `json:"project,omitempty"`
	Confidence float64   `json:"confidence"`
	Reason     string    `json:"reason,omitempty"`
	JudgedAt   time.Time `json:"judged_at"`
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
	// Memories counts the stored memories, current and superseded.
	Memories int `json:"memories"`
	// Links counts the stored links between memories. For one project it
	// counts the links between two of its memories.
	Links int `json:"links"`
	// IngestedAt is when the last ingestion run that covered the scope
	// finished; nil when there was none.
	IngestedAt *time.Time `json:"ingested_at,omitempty"`
}
