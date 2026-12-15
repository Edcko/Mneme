package rules

import (
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/Edcko/Mneme/v2/internal/extract"
	"github.com/Edcko/Mneme/v2/internal/graph"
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

// The test below pins a defect found by running the ported rules on a large
// real corpus.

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

func TestVersion_IsRulesTwo(t *testing.T) {
	if Version != "rules-2" {
		t.Errorf("Version = %q, want %q", Version, "rules-2")
	}
	if got := New().Version(); got != "rules-2" {
		t.Errorf("Version() = %q, want %q", got, "rules-2")
	}
}

func TestExtract_CoOccurrence(t *testing.T) {
	tests := []struct {
		name string
		text string
		want int
	}{
		{"two tools", "Deploy with Docker and Kubernetes", 1},
		{"tools in the other order", "Kubernetes and Docker", 1},
		{"language and tool", "We use Go with SQLite for persistence", 1},
		{"two languages", "Port the script from Python to Rust", 0},
		{"one tool", "Only Redis here", 0},
		{"concept and tool", "We use microservices with Docker", 0},
		{"three tools", "Docker, Kubernetes and Terraform", 3},
		// Curated names are never noise, however much they look like code.
		{"a camel-case language and a tool", "Written in TypeScript and shipped with Docker", 1},
		{"a camel-case tool and a tool", "OpenTelemetry next to Docker", 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := New().Extract(tt.text).Relations
			if len(got) != tt.want {
				t.Fatalf("relations = %+v, want %d", got, tt.want)
			}
			for _, r := range got {
				if r.Predicate != graph.Associated {
					t.Errorf("predicate = %q, want %q", r.Predicate, graph.Associated)
				}
				if r.Confidence != 0.45 {
					t.Errorf("confidence = %.2f, want 0.45", r.Confidence)
				}
			}
		})
	}
}

func TestExtract_CoOccurrenceIsOneRelationPerUnorderedPair(t *testing.T) {
	got := New().Extract("Docker next to Kubernetes, then Kubernetes next to Docker again").Relations
	if len(got) != 1 {
		t.Fatalf("relations = %+v, want exactly one", got)
	}
	pair := map[string]bool{got[0].Source: true, got[0].Target: true}
	if !pair["Docker"] || !pair["Kubernetes"] || len(pair) != 2 {
		t.Errorf("relation = %+v, want a pair of Docker and Kubernetes", got[0])
	}
}

func TestExtract_NeverEmitsTheOldUsaPredicate(t *testing.T) {
	ex := New()
	for _, text := range []string{allGazetteerText(ex), "Go with SQLite", "Docker and Kubernetes"} {
		for _, r := range ex.Extract(text).Relations {
			if r.Predicate == "usa" {
				t.Errorf("old predicate in %+v", r)
			}
		}
	}
}

// Sentences that the version-one relation rules matched give no relation now.
func TestExtract_SentencePatternsGiveNoRelation(t *testing.T) {
	tests := []struct {
		name string
		text string
	}{
		{"replaces", "Decided to use Memcached instead of Varnish"},
		{"replaced with", "Replaced Lodash with Ramda"},
		{"switched over", "Switched to Hugo over Jekyll"},
		{"depends on", "Billing depends on Ledger"},
		{"uses", "Backend uses Ledger for caching"},
		{"requires", "Service requires Ledger"},
		{"imports", "Module imports Ledger"},
		{"fixed in", "Fixed N+1 query in internal/store/store.go"},
		{"extends", "Worker extends Base"},
		{"implements", "Repository implements Shape"},
		{"is part of", "Auth is part of Platform"},
		{"is a type of", "Ledger is a type of database"},
		{"is a kind of", "Ledger is a kind of cache"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := New().Extract(tt.text).Relations; len(got) != 0 {
				t.Errorf("relations = %+v, want none", got)
			}
		})
	}
}

// Text that version one read as people gives no person now.
func TestExtract_ProducesNoPerson(t *testing.T) {
	tests := []struct {
		name string
		text string
	}{
		{"mention", "Thanks @octocat for the review"},
		{"mention at the start", "@octocat reviewed it"},
		{"by", "Reviewed by Ada Lovelace"},
		{"author", "Author: Grace Hopper"},
		{"credit", "credit: Bob Builder"},
		{"communication verb", "Jane Doe suggested using Redis"},
		{"according to", "According to Alan Turing it halts"},
		{"per", "Kept as is per Alice Park"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, e := range New().Extract(tt.text).Entities {
				if e.Type == graph.TypePerson {
					t.Errorf("person entity: %+v", e)
				}
			}
		})
	}
}

// The backtick and the "X is a ..." patterns are gone: no concept comes from
// them, not even a term that would have passed every noise filter.
func TestExtract_BacktickAndDefinitionGiveNoConcept(t *testing.T) {
	tests := []struct {
		name string
		text string
	}{
		{"backtick word", "Using `ledger` in the pipeline"},
		{"backtick phrase", "Using `write ahead` for state changes"},
		{"definition", "Memcached is a distributed caching system"},
		{"definition with an article", "Ledger is the source of truth"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for _, e := range New().Extract(tt.text).Entities {
				if e.Type == graph.TypeConcept {
					t.Errorf("concept entity: %+v", e)
				}
			}
		})
	}
}

func TestExtract_KeepsSuffixConcept(t *testing.T) {
	got := New().Extract("We follow hexagonal architecture and the Saga pattern")
	for _, name := range []string{"hexagonal architecture", "Saga"} {
		if !hasEntity(got.Entities, name, graph.TypeConcept) {
			t.Errorf("concept %q missing: %v", name, entityNames(got.Entities))
		}
	}
}
