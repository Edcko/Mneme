// Package extract defines how text becomes graph facts. Strategies (rules,
// LLM, hybrid) implement Extractor; callers never depend on a concrete one.
package extract

import "github.com/Edcko/Mneme/v2/internal/graph"

// Entity is a single entity found in text.
type Entity struct {
	Name string
	Type graph.EntityType
	// Summary is an optional sentence giving the entity some context.
	Summary string
	// Confidence ranges from 0 to 1.
	Confidence float64
}

// Relation is a directed triplet between two named entities.
type Relation struct {
	Source     string
	Predicate  string
	Target     string
	Confidence float64
}

// Result bundles the facts extracted from one text.
type Result struct {
	Entities  []Entity
	Relations []Relation
}

// Extractor turns text into entities and relations.
//
// Implementations return only facts they consider valid: callers do not
// filter noise again.
type Extractor interface {
	// Version identifies the extraction behavior. When it changes, every
	// memory is derived again on the next ingestion.
	Version() string
	Extract(text string) Result
}
