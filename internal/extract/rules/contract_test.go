package rules

import (
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/Edcko/Mneme/internal/extract"
	"github.com/Edcko/Mneme/internal/graph"
)

// allGazetteerText joins every gazetteer term so one Extract call exercises
// the whole gazetteer.
func allGazetteerText(ex *Extractor) string {
	var terms []string
	for _, gazette := range ex.gazetteers {
		for term := range gazette {
			terms = append(terms, term)
		}
	}
	sort.Strings(terms)
	return strings.Join(terms, " , ")
}

func TestVersion_NonEmptyAndStable(t *testing.T) {
	ex := New()
	first := ex.Version()
	if first == "" {
		t.Fatal("Version() must not be empty")
	}
	if first != Version {
		t.Errorf("Version() = %q, want constant %q", first, Version)
	}
	for i := 0; i < 3; i++ {
		if got := New().Version(); got != first {
			t.Fatalf("Version() changed between calls: %q vs %q", got, first)
		}
	}
}

func TestExtract_NoRelationHasNoiseEndpoint(t *testing.T) {
	tests := []struct {
		name string
		text string
	}{
		{"digits", "5 depends on 7"},
		{"placeholders", "Decided to use X instead of Y"},
		{"stopword source", "the depends on Redis"},
		{"cli flag target", "Auth depends on --verbose"},
		{"mixed with valid relation", "API depends on Redis. 5 depends on 7."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := New().Extract(tt.text)
			for _, r := range got.Relations {
				if isNoiseConcept(r.Source) || isNoiseConcept(r.Target) {
					t.Errorf("relation with noise endpoint returned: %+v", r)
				}
			}
		})
	}

	t.Run("valid relation survives", func(t *testing.T) {
		got := New().Extract("API depends on Redis. 5 depends on 7.")
		if !hasRelation(got.Relations, "depende_de", "API", "Redis") {
			t.Errorf("depende_de(API, Redis) missing: %+v", got.Relations)
		}
	})
}

func TestExtract_NoNoiseConceptEntitiesFromPatterns(t *testing.T) {
	ex := New()
	texts := []string{
		"`the` `foo` `new` is a `x`",
		"Decided to use X instead of Y, 5 depends on 7",
	}
	for i, text := range texts {
		got := ex.Extract(text)
		for _, e := range got.Entities {
			if e.Type == graph.TypeConcept && isNoiseConcept(e.Name) {
				t.Errorf("text %d: noise concept entity returned: %+v", i, e)
			}
		}
	}
}

// Gazetteer terms are curated, so they are valid by definition: the noise
// heuristics apply only to names captured by patterns. The fork behaved the
// same way at extraction time.
func TestExtract_KeepsGazetteerConceptsTheNoiseHeuristicWouldFlag(t *testing.T) {
	got := New().Extract("We adopted GitOps and DevOps practices")

	for _, name := range []string{"GitOps", "DevOps"} {
		if !isNoiseConcept(name) {
			t.Fatalf("%q is no longer flagged by the noise heuristic; pick another term for this test", name)
		}
		found := false
		for _, e := range got.Entities {
			if e.Type == graph.TypeConcept && e.Name == name {
				found = true
			}
		}
		if !found {
			t.Errorf("gazetteer concept %q was dropped: %+v", name, got.Entities)
		}
	}
}

func TestExtract_Deterministic(t *testing.T) {
	ex := New()
	texts := []string{
		allGazetteerText(ex),
		"Go uses Docker and Redis; React depends on Vite. See internal/store/graph.go and @alice",
	}
	for i, text := range texts {
		want := ex.Extract(text)
		if len(want.Entities) == 0 {
			t.Fatalf("text %d: expected some entities", i)
		}
		for run := 0; run < 30; run++ {
			// A fresh extractor also rebuilds the gazetteer maps.
			got := New().Extract(text)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("text %d run %d: result differs\n got: %+v\nwant: %+v", i, run, got, want)
			}
		}
	}
}

func TestExtractor_SatisfiesContract(t *testing.T) {
	var ex extract.Extractor = New()
	if ex.Version() == "" {
		t.Error("empty version")
	}
}

func TestExtract_DropsRelationsBetweenCodeIdentifiers(t *testing.T) {
	tests := []struct {
		name string
		text string
	}{
		{"camelCase pair", "UserService extends BaseService"},
		{"stopword target", "Auth is part of the main service"},
		{"language names are camelCase", "Decided to use TypeScript instead of JavaScript"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, r := range New().Extract(tt.text).Relations {
				if r.Predicate != "usa" { // co-occurrence relations are unrelated here
					t.Errorf("unexpected relation: %+v", r)
				}
			}
		})
	}
}

// The three tests below pin defects found by running the ported rules on a
// large real corpus.

func TestExtract_FileExtensionEndsAtAWordBoundary(t *testing.T) {
	got := New().Extract("Edit squid.conf, open index.html and style.css, see example.com/docs, then run cmd/app/main.go.")

	for _, name := range []string{"squid.c", "index.h", "style.c", "style.cs", "example.c"} {
		if hasEntity(got.Entities, name, graph.TypeFile) {
			t.Errorf("a longer extension was truncated into the file %q: %v", name, entityNames(got.Entities))
		}
	}
	if !hasEntity(got.Entities, "cmd/app/main.go", graph.TypeFile) {
		t.Errorf("cmd/app/main.go missing: %v", entityNames(got.Entities))
	}
}

func TestExtract_MentionIsNotPartOfAnAddress(t *testing.T) {
	tests := []struct {
		name string
		text string
		want []string
	}{
		{"email address", "Mail it to ana@example.com today", nil},
		{"user at host", "Connect with ssh deploy@10.0.0.7 first", nil},
		{"mention after a space", "Thanks @octocat for the review", []string{"octocat"}},
		{"mention at the start", "@octocat reviewed it", []string{"octocat"}},
		{"mention in parentheses", "Reviewed (@octocat) yesterday", []string{"octocat"}},
		{"mention before a full stop", "Ask @octocat. Then merge", []string{"octocat"}},
		{"scoped package", "Installed @types/node and @acme/sdk", nil},
		{"decorator", "Add @app.route('/x') and @retry(3) above it", nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var people []string
			for _, e := range New().Extract(tt.text).Entities {
				if e.Type == graph.TypePerson {
					people = append(people, e.Name)
				}
			}
			if strings.Join(people, ",") != strings.Join(tt.want, ",") {
				t.Errorf("people = %v, want %v", people, tt.want)
			}
		})
	}
}

func TestExtract_AttributedPersonNeedsCapitalizedNames(t *testing.T) {
	tests := []struct {
		name string
		text string
		want []string
	}{
		{"lowercase words after by", "It was approved by the user yesterday", nil},
		{"lowercase words after per", "Kept as is per the parent request", nil},
		{"lowercase words after according to", "According to the owner it is fine", nil},
		{"name after by", "Reviewed by Ada Lovelace", []string{"Ada Lovelace"}},
		{"name after a capitalized keyword", "Author: Grace Hopper", []string{"Grace Hopper"}},
		{"name after according to", "According to Alan Turing it halts", []string{"Alan Turing"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var people []string
			for _, e := range New().Extract(tt.text).Entities {
				if e.Type == graph.TypePerson {
					people = append(people, e.Name)
				}
			}
			if strings.Join(people, ",") != strings.Join(tt.want, ",") {
				t.Errorf("people = %v, want %v", people, tt.want)
			}
		})
	}
}
