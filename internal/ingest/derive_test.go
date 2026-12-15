package ingest

import (
	"reflect"
	"testing"

	"github.com/Edcko/Mneme/v2/internal/extract"
	"github.com/Edcko/Mneme/v2/internal/graph"
)

func key(t graph.EntityType, k string) EntityKey { return EntityKey{Type: t, Key: k} }

func TestDeriveEntities(t *testing.T) {
	tests := []struct {
		name string
		in   []extract.Entity
		want []DerivedEntity
	}{
		{
			name: "two spellings of one entity collapse and keep the first name",
			in: []extract.Entity{
				{Name: "React.js", Type: graph.TypeTool},
				{Name: "ReactJS", Type: graph.TypeTool},
			},
			want: []DerivedEntity{{EntityKey: key(graph.TypeTool, "reactjs"), Name: "React.js"}},
		},
		{
			name: "the first non-empty summary wins",
			in: []extract.Entity{
				{Name: "Redis", Type: graph.TypeTool},
				{Name: "redis", Type: graph.TypeTool, Summary: "cache layer"},
				{Name: "REDIS", Type: graph.TypeTool, Summary: "ignored"},
			},
			want: []DerivedEntity{{EntityKey: key(graph.TypeTool, "redis"), Name: "Redis", Summary: "cache layer"}},
		},
		{
			name: "the same name under two types stays as two entities",
			in: []extract.Entity{
				{Name: "Go", Type: graph.TypeLanguage},
				{Name: "go", Type: graph.TypeTool},
			},
			want: []DerivedEntity{
				{EntityKey: key(graph.TypeLanguage, "go"), Name: "Go"},
				{EntityKey: key(graph.TypeTool, "go"), Name: "go"},
			},
		},
		{
			name: "unknown types and unusable names are dropped",
			in: []extract.Entity{
				{Name: "Thing", Type: graph.EntityType("gadget")},
				{Name: "--", Type: graph.TypeConcept},
				{Name: "SQLite", Type: graph.TypeTool},
			},
			want: []DerivedEntity{{EntityKey: key(graph.TypeTool, "sqlite"), Name: "SQLite"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Derive(extract.Result{Entities: tt.in})
			if !reflect.DeepEqual(got.Entities, tt.want) {
				t.Errorf("entities = %+v, want %+v", got.Entities, tt.want)
			}
			if len(got.Relations) != 0 {
				t.Errorf("relations = %+v, want none", got.Relations)
			}
		})
	}
}

func TestDeriveRelations(t *testing.T) {
	entities := []extract.Entity{
		{Name: "Mneme", Type: graph.TypeProject},
		{Name: "React.js", Type: graph.TypeTool},
	}
	mneme, react := key(graph.TypeProject, "mneme"), key(graph.TypeTool, "reactjs")

	tests := []struct {
		name          string
		in            []extract.Relation
		wantRelations []DerivedRelation
		wantConcepts  []string
	}{
		{
			name:          "endpoints resolve to extracted entities by name, ignoring case",
			in:            []extract.Relation{{Source: "mneme", Predicate: "usa", Target: "REACT.JS"}},
			wantRelations: []DerivedRelation{{Source: mneme, Predicate: "usa", Target: react}},
		},
		{
			name:          "endpoints resolve by canonical name when the spelling differs",
			in:            []extract.Relation{{Source: "Mneme", Predicate: "usa", Target: "ReactJS"}},
			wantRelations: []DerivedRelation{{Source: mneme, Predicate: "usa", Target: react}},
		},
		{
			name: "an unknown endpoint becomes a concept entity",
			in:   []extract.Relation{{Source: "Mneme", Predicate: "depende_de", Target: "Export JSON"}},
			wantRelations: []DerivedRelation{
				{Source: mneme, Predicate: "depende_de", Target: key(graph.TypeConcept, "exportjson")},
			},
			wantConcepts: []string{"Export JSON"},
		},
		{
			name:          "the predicate is trimmed and lower-cased",
			in:            []extract.Relation{{Source: "Mneme", Predicate: "  USA ", Target: "React.js"}},
			wantRelations: []DerivedRelation{{Source: mneme, Predicate: "usa", Target: react}},
		},
		{
			name: "duplicates collapse",
			in: []extract.Relation{
				{Source: "Mneme", Predicate: "usa", Target: "React.js"},
				{Source: "mneme", Predicate: "Usa", Target: "ReactJS"},
			},
			wantRelations: []DerivedRelation{{Source: mneme, Predicate: "usa", Target: react}},
		},
		{
			name: "self relations, blank predicates and unusable endpoints are dropped",
			in: []extract.Relation{
				{Source: "Mneme", Predicate: "usa", Target: "mneme"},
				{Source: "Mneme", Predicate: "  ", Target: "React.js"},
				{Source: "Mneme", Predicate: "usa", Target: "--"},
				{Source: "", Predicate: "usa", Target: "React.js"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Derive(extract.Result{Entities: entities, Relations: tt.in})
			if !reflect.DeepEqual(got.Relations, tt.wantRelations) {
				t.Errorf("relations = %+v, want %+v", got.Relations, tt.wantRelations)
			}
			var concepts []string
			for _, e := range got.Entities {
				if e.Type == graph.TypeConcept {
					concepts = append(concepts, e.Name)
				}
			}
			if !reflect.DeepEqual(concepts, tt.wantConcepts) {
				t.Errorf("concept entities = %v, want %v", concepts, tt.wantConcepts)
			}
			// Every endpoint must also be an entity, so a store can resolve it.
			known := map[EntityKey]bool{}
			for _, e := range got.Entities {
				known[e.EntityKey] = true
			}
			for _, r := range got.Relations {
				if !known[r.Source] || !known[r.Target] {
					t.Errorf("relation %+v has an endpoint missing from entities", r)
				}
			}
		})
	}
}

// A symmetric fact has no direction, so the same pair must be the same fact
// whichever way a memory happens to state it.
func TestDeriveStoresASymmetricFactInOneDirection(t *testing.T) {
	res := extract.Result{
		Entities: []extract.Entity{
			{Name: "SQLite", Type: graph.TypeTool},
			{Name: "Go", Type: graph.TypeLanguage},
			{Name: "Docker", Type: graph.TypeTool},
		},
		Relations: []extract.Relation{
			{Source: "SQLite", Predicate: graph.Associated, Target: "Go"},
			{Source: "Go", Predicate: graph.Associated, Target: "SQLite"},
			{Source: "SQLite", Predicate: graph.Associated, Target: "Docker"},
			// A directed predicate keeps both directions as two facts.
			{Source: "SQLite", Predicate: "usa", Target: "Docker"},
			{Source: "Docker", Predicate: "usa", Target: "SQLite"},
		},
	}

	got := Derive(res).Relations

	sqlite, docker, golang := key(graph.TypeTool, "sqlite"), key(graph.TypeTool, "docker"), key(graph.TypeLanguage, "go")
	want := []DerivedRelation{
		{Source: golang, Predicate: graph.Associated, Target: sqlite},
		{Source: docker, Predicate: graph.Associated, Target: sqlite},
		{Source: sqlite, Predicate: "usa", Target: docker},
		{Source: docker, Predicate: "usa", Target: sqlite},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("relations = %+v\nwant        %+v", got, want)
	}
}
