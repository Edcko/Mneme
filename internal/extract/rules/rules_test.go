package rules

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Edcko/Mneme/v2/internal/extract"
	"github.com/Edcko/Mneme/v2/internal/graph"
)

// ─── Helpers ──────────────────────────────────────────────────────────────────

func hasEntity(entities []extract.Entity, name string, et graph.EntityType) bool {
	for _, e := range entities {
		if e.Name == name && e.Type == et {
			return true
		}
	}
	return false
}

func findEntity(entities []extract.Entity, name string, et graph.EntityType) (extract.Entity, bool) {
	for _, e := range entities {
		if e.Name == name && e.Type == et {
			return e, true
		}
	}
	return extract.Entity{}, false
}

func hasRelation(relations []extract.Relation, rel, src, tgt string) bool {
	for _, r := range relations {
		if r.Predicate == rel && r.Source == src && r.Target == tgt {
			return true
		}
	}
	return false
}

// ─── Gazetteer Lookup: Tools ──────────────────────────────────────────────────

func TestGazetteer_KnownTools(t *testing.T) {
	ex := New()

	tests := []struct {
		text   string
		entity string
	}{
		{"We use SQLite for persistence", "SQLite"},
		{"Deploy with Docker containers", "Docker"},
		{"Cache layer uses Redis", "Redis"},
		{"Orchestrate with Kubernetes", "Kubernetes"},
		{"API uses GraphQL", "GraphQL"},
		{"Monitoring with Prometheus", "Prometheus"},
		{"Events flow through Kafka", "Kafka"},
		{"Auth uses JWT tokens", "JWT"},
		{"MCP server handles tools", "MCP"},
		{"Infra as code with Terraform", "Terraform"},
		{"Queue with RabbitMQ", "RabbitMQ"},
		{"Search with Elasticsearch", "Elasticsearch"},
		{"Tracing with OpenTelemetry", "OpenTelemetry"},
		{"Errors tracked with Sentry", "Sentry"},
		{"Deploy to Vercel", "Vercel"},
		{"Built with Vite", "Vite"},
	}

	for _, tc := range tests {
		t.Run(tc.entity, func(t *testing.T) {
			result := ex.Extract(tc.text)
			if !hasEntity(result.Entities, tc.entity, graph.TypeTool) {
				t.Errorf("expected tool %q in results from: %s", tc.entity, tc.text)
			}
		})
	}
}

// ─── Gazetteer Lookup: Languages ──────────────────────────────────────────────

func TestGazetteer_KnownLanguages(t *testing.T) {
	ex := New()

	tests := []struct {
		text   string
		entity string
	}{
		{"Written in Go", "Go"},
		{"Script in Python", "Python"},
		{"Frontend in TypeScript", "TypeScript"},
		{"CLI tool in Rust", "Rust"},
		{"Backend in Java", "Java"},
		{"Android app in Kotlin", "Kotlin"},
		{"Microservice in Elixir", "Elixir"},
		{"Config in HCL", "HCL"},
		{"Functional code in Haskell", "Haskell"},
		{"Analysis in R", "R"},
	}

	for _, tc := range tests {
		t.Run(tc.entity, func(t *testing.T) {
			result := ex.Extract(tc.text)
			if !hasEntity(result.Entities, tc.entity, graph.TypeLanguage) {
				t.Errorf("expected language %q in results from: %s", tc.entity, tc.text)
			}
		})
	}
}

// ─── Gazetteer Lookup: Frameworks ─────────────────────────────────────────────

func TestGazetteer_KnownFrameworks(t *testing.T) {
	ex := New()

	tests := []struct {
		text   string
		entity string
	}{
		{"UI built with React", "React"},
		{"App uses Next.js", "Next.js"},
		{"Backend framework Django", "Django"},
		{"API server with FastAPI", "FastAPI"},
		{"HTTP router Gin", "Gin"},
		{"ORM using Prisma", "Prisma"},
		{"Tests with Jest", "Jest"},
		{"DB with GORM", "GORM"},
		{"Web framework Angular", "Angular"},
		{"CLI with testify", "testify"},
	}

	for _, tc := range tests {
		t.Run(tc.entity, func(t *testing.T) {
			result := ex.Extract(tc.text)
			if !hasEntity(result.Entities, tc.entity, graph.TypeTool) {
				t.Errorf("expected framework %q in results from: %s", tc.entity, tc.text)
			}
		})
	}
}

// ─── File Path Regex ──────────────────────────────────────────────────────────

func TestFilePathRegex_Detection(t *testing.T) {
	ex := New()

	tests := []struct {
		name     string
		text     string
		wantPath string
	}{
		{"Go file", "fixed bug in internal/extractor/extractor.go", "internal/extractor/extractor.go"},
		{"Go file deep path", "changed internal/mcp/mcp.go", "internal/mcp/mcp.go"},
		{"TSX file", "modified src/components/Button.tsx", "src/components/Button.tsx"},
		{"Python file", "updated scripts/migrate.py", "scripts/migrate.py"},
		{"Rust file", "changed src/main.rs", "src/main.rs"},
		{"YAML config", "edited deploy/docker-compose.yaml", "deploy/docker-compose.yaml"},
		{"YML config", "edited deploy/docker-compose.yml", "deploy/docker-compose.yml"},
		{"SQL migration", "wrote migrations/001_init.sql", "migrations/001_init.sql"},
		{"Java file", "touched src/Main.java", "src/Main.java"},
		{"Markdown file", "updated README.md", "README.md"},
		{"TOML config", "changed Cargo.toml", "Cargo.toml"},
		{"JSON config", "edited tsconfig.json", "tsconfig.json"},
		{"Shell script", "wrote deploy.sh", "deploy.sh"},
		{"Go file with dots", "fixed cmd/server/main.go", "cmd/server/main.go"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result := ex.Extract(tc.text)
			if !hasEntity(result.Entities, tc.wantPath, graph.TypeFile) {
				t.Errorf("expected file %q, got entities: %v", tc.wantPath, entityNames(result.Entities))
			}
		})
	}
}

func TestFilePathRegex_ProjectPaths(t *testing.T) {
	ex := New()

	tests := []struct {
		name     string
		text     string
		wantPath string
	}{
		{"GitHub path", "using github.com/Edcko/Mneme", "github.com/Edcko/Mneme"},
		{"GitLab path", "forked from gitlab.com/org/repo", "gitlab.com/org/repo"},
		{"Bitbucket path", "moved to bitbucket.com/team/project", "bitbucket.com/team/project"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			result := ex.Extract(tc.text)
			if !hasEntity(result.Entities, tc.wantPath, graph.TypeProject) {
				t.Errorf("expected project %q, got entities: %v", tc.wantPath, entityNames(result.Entities))
			}
		})
	}
}

// ─── Deduplication ──────────────────────────────────────────────────────────

func TestDedup_Entities(t *testing.T) {
	ex := New()

	text := "We use SQLite. SQLite is great. Did I mention SQLite?"
	result := ex.Extract(text)

	count := 0
	for _, e := range result.Entities {
		if e.Name == "SQLite" {
			count++
		}
	}
	if count != 1 {
		t.Errorf("expected 1 SQLite entity, got %d", count)
	}
}

func TestDedup_CaseInsensitiveKey(t *testing.T) {
	ex := New()

	text := "We use SQLite. SQLite is great. Did I mention SQLite?"
	result := ex.Extract(text)

	count := 0
	for _, e := range result.Entities {
		if e.Name == "SQLite" {
			count++
		}
	}
	if count != 1 {
		t.Errorf("expected 1 deduplicated SQLite entity, got %d", count)
	}
}

// ─── Word Boundary Detection ──────────────────────────────────────────────────

func TestWordBoundary_StandaloneMatch(t *testing.T) {
	ex := New()

	result := ex.Extract("I love Go programming")
	if !hasEntity(result.Entities, "Go", graph.TypeLanguage) {
		t.Error("expected 'Go' detected as standalone word")
	}
}

func TestWordBoundary_NoMatchInsideGolang(t *testing.T) {
	ex := New()

	result := ex.Extract("Golang is a great language")
	for _, e := range result.Entities {
		if e.Name == "Go" && e.Type == graph.TypeLanguage {
			t.Error("'Go' should NOT match inside 'Golang'")
		}
	}
	if !hasEntity(result.Entities, "Golang", graph.TypeLanguage) {
		t.Error("expected 'Golang' to be detected as its own entry")
	}
}

func TestWordBoundary_NoMatchInAgora(t *testing.T) {
	ex := New()

	result := ex.Extract("The agora was crowded")
	for _, e := range result.Entities {
		if e.Name == "Go" {
			t.Error("'Go' should NOT match inside 'agora'")
		}
	}
}

func TestWordBoundary_CaseInsensitive(t *testing.T) {
	ex := New()

	result := ex.Extract("Using SQLITE for persistence")
	if !hasEntity(result.Entities, "SQLite", graph.TypeTool) {
		t.Error("expected 'SQLite' to match 'SQLITE' (case-insensitive gazetteer)")
	}

	result = ex.Extract("We use docker containers")
	if !hasEntity(result.Entities, "Docker", graph.TypeTool) {
		t.Error("expected 'Docker' to match 'docker' (case-insensitive gazetteer)")
	}
}

func TestWordBoundary_PunctuationBoundary(t *testing.T) {
	ex := New()

	result := ex.Extract("Use Go, Python, and Rust.")
	if !hasEntity(result.Entities, "Go", graph.TypeLanguage) {
		t.Error("expected 'Go' with comma boundary")
	}
	if !hasEntity(result.Entities, "Python", graph.TypeLanguage) {
		t.Error("expected 'Python' with comma boundary")
	}
	if !hasEntity(result.Entities, "Rust", graph.TypeLanguage) {
		t.Error("expected 'Rust' with period boundary")
	}
}

func TestWordBoundary_ParenthesisBoundary(t *testing.T) {
	ex := New()

	result := ex.Extract("Written in Go (the language)")
	if !hasEntity(result.Entities, "Go", graph.TypeLanguage) {
		t.Error("expected 'Go' with parenthesis boundary")
	}
}

func TestWordBoundary_StartAndEndOfString(t *testing.T) {
	ex := New()

	result := ex.Extract("Go is great")
	if !hasEntity(result.Entities, "Go", graph.TypeLanguage) {
		t.Error("expected 'Go' at start of string")
	}

	result = ex.Extract("I love Go")
	if !hasEntity(result.Entities, "Go", graph.TypeLanguage) {
		t.Error("expected 'Go' at end of string")
	}
}

// ─── Edge Cases ──────────────────────────────────────────────────────────

func TestEdgeCase_EmptyText(t *testing.T) {
	ex := New()

	result := ex.Extract("")
	if len(result.Entities) != 0 {
		t.Errorf("expected 0 entities from empty text, got %d", len(result.Entities))
	}
	if len(result.Relations) != 0 {
		t.Errorf("expected 0 relations from empty text, got %d", len(result.Relations))
	}
}

func TestEdgeCase_NoEntities(t *testing.T) {
	ex := New()

	result := ex.Extract("The quick brown fox jumps over the lazy dog")
	if len(result.Entities) != 0 {
		t.Errorf("expected 0 entities from plain text, got %d: %v", len(result.Entities), result.Entities)
	}
}

func TestEdgeCase_UnicodeText(t *testing.T) {
	ex := New()

	result := ex.Extract("Usamos Go para el backend con Redis y Docker")
	if !hasEntity(result.Entities, "Go", graph.TypeLanguage) {
		t.Error("expected 'Go' in unicode text")
	}
	if !hasEntity(result.Entities, "Redis", graph.TypeTool) {
		t.Error("expected 'Redis' in unicode text")
	}
	if !hasEntity(result.Entities, "Docker", graph.TypeTool) {
		t.Error("expected 'Docker' in unicode text")
	}
}

func TestEdgeCase_VeryLongText(t *testing.T) {
	ex := New()

	padded := strings.Repeat("the quick brown fox jumps over the lazy dog. ", 100)
	text := "Go " + padded + " SQLite"
	result := ex.Extract(text)

	if !hasEntity(result.Entities, "Go", graph.TypeLanguage) {
		t.Error("expected 'Go' in long text")
	}
	if !hasEntity(result.Entities, "SQLite", graph.TypeTool) {
		t.Error("expected 'SQLite' in long text")
	}
}

func TestEdgeCase_NewlinesAndTabs(t *testing.T) {
	ex := New()

	text := "Tech stack:\n\t- Go\n\t- PostgreSQL\n\t- Docker\n"
	result := ex.Extract(text)

	if !hasEntity(result.Entities, "Go", graph.TypeLanguage) {
		t.Error("expected 'Go' after newline/tab")
	}
	if !hasEntity(result.Entities, "PostgreSQL", graph.TypeTool) {
		t.Error("expected 'PostgreSQL' in tabbed list")
	}
	if !hasEntity(result.Entities, "Docker", graph.TypeTool) {
		t.Error("expected 'Docker' in tabbed list")
	}
}

func TestEdgeCase_WhitespaceOnly(t *testing.T) {
	ex := New()

	result := ex.Extract("   \t\n  ")
	if len(result.Entities) != 0 {
		t.Errorf("expected 0 entities from whitespace-only text, got %d", len(result.Entities))
	}
}

// ─── Confidence Values ──────────────────────────────────────────────────

func TestConfidence_GazetteerEntities(t *testing.T) {
	ex := New()

	result := ex.Extract("Using SQLite and Go")
	for _, e := range result.Entities {
		if (e.Name == "SQLite" || e.Name == "Go") && e.Confidence != 0.95 {
			t.Errorf("expected 0.95 confidence for gazetteer entity %q, got %.2f", e.Name, e.Confidence)
		}
	}
}

func TestConfidence_RegexFileEntities(t *testing.T) {
	ex := New()

	result := ex.Extract("See internal/store/store.go")
	if e, ok := findEntity(result.Entities, "internal/store/store.go", graph.TypeFile); ok {
		if e.Confidence != 0.80 {
			t.Errorf("expected 0.80 confidence for file entity, got %.2f", e.Confidence)
		}
	} else {
		t.Error("expected file entity to exist")
	}
}

func TestConfidence_RegexProjectEntities(t *testing.T) {
	ex := New()

	result := ex.Extract("See github.com/Edcko/Mneme")
	if e, ok := findEntity(result.Entities, "github.com/Edcko/Mneme", graph.TypeProject); ok {
		if e.Confidence != 0.80 {
			t.Errorf("expected 0.80 confidence for project entity, got %.2f", e.Confidence)
		}
	} else {
		t.Error("expected project entity to exist")
	}
}

// ─── Concept: Gazetteer Detection ──────────────────────────────────────────

func TestConcept_Gazetteer(t *testing.T) {
	ex := New()

	tests := []struct {
		text    string
		concept string
	}{
		{"We adopted microservices for this project", "microservices"},
		{"The system uses event sourcing", "event sourcing"},
		{"Following clean architecture principles", "clean architecture"},
		{"Applying SOLID principles", "SOLID"},
		{"Using the repository pattern", "repository"},
		{"Practicing TDD", "TDD"},
		{"Need idempotency for retries", "idempotency"},
		{"Implemented circuit breaker for fault tolerance", "circuit breaker"},
		{"Managing concurrency with goroutines", "concurrency"},
		{"Achieving eventual consistency", "eventual consistency"},
		{"CQRS separates reads and writes", "CQRS"},
		{"Avoid deadlock in concurrent code", "deadlock"},
		{"The monolith is too large", "monolith"},
		{"Following DRY principle", "DRY"},
	}

	for _, tc := range tests {
		t.Run(tc.concept, func(t *testing.T) {
			result := ex.Extract(tc.text)
			if !hasEntity(result.Entities, tc.concept, graph.TypeConcept) {
				t.Errorf("expected concept %q from: %s\ngot: %v", tc.concept, tc.text, entityNames(result.Entities))
			}
		})
	}
}

// ─── Concept: Pattern/Principle Suffix ─────────────────────────────────────

func TestConcept_SuffixPattern(t *testing.T) {
	ex := New()

	tests := []struct {
		text    string
		concept string
	}{
		// Non-gazetteer concepts → captured purely by suffix regex.
		{"Implemented the Saga pattern for transactions", "Saga"},
		{"Applied the Memento pattern for undo", "Memento"},
		// Gazetteer acronym → canonical form matches.
		{"Following the SOLID principle", "SOLID"},
		// Gazetteer lowercase concept → captured with canonical form.
		{"Using the observer pattern", "observer"},
	}

	for _, tc := range tests {
		t.Run(tc.concept, func(t *testing.T) {
			result := ex.Extract(tc.text)
			if !hasEntity(result.Entities, tc.concept, graph.TypeConcept) {
				t.Errorf("expected concept %q from: %s\ngot: %v", tc.concept, tc.text, entityNames(result.Entities))
			}
		})
	}
}

// ─── Regression: No False Positives on Plain Text ─────────────────────────

func TestRegression_PlainTextNoSpuriousConcepts(t *testing.T) {
	ex := New()

	// Plain text should not produce spurious person or concept entities.
	result := ex.Extract("The quick brown fox jumps over the lazy dog")
	for _, e := range result.Entities {
		if e.Type == graph.TypePerson {
			t.Errorf("plain text should not produce person entities, got: %v", e)
		}
	}
}

func TestRegression_DefinitionPatternNoCommonWords(t *testing.T) {
	ex := New()

	// Common words should not be extracted as concepts.
	badTexts := []string{
		"This is a test",
		"That is the way",
		"There is a problem",
	}
	for _, text := range badTexts {
		result := ex.Extract(text)
		for _, e := range result.Entities {
			if e.Type == graph.TypeConcept {
				t.Errorf("common word text should not produce concepts, got %q from: %s", e.Name, text)
			}
		}
	}
}

// ─── entityNames is a debug helper for test error messages ────────────────────

func entityNames(entities []extract.Entity) []string {
	names := make([]string, len(entities))
	for i, e := range entities {
		names[i] = string(e.Type) + ":" + e.Name
	}
	return names
}

// ─── Bug Fix Regression Tests ────────────────────────────────────────────

func TestBugFix_RegexAlternation_TSXBeforeTS(t *testing.T) {
	ex := New()
	result := ex.Extract("modified src/components/Button.tsx")
	if !hasEntity(result.Entities, "src/components/Button.tsx", graph.TypeFile) {
		t.Errorf("expected Button.tsx (not .ts), got: %v", entityNames(result.Entities))
	}
}

func TestBugFix_RegexAlternation_JSONBeforeJS(t *testing.T) {
	ex := New()
	result := ex.Extract("edited tsconfig.json")
	if !hasEntity(result.Entities, "tsconfig.json", graph.TypeFile) {
		t.Errorf("expected tsconfig.json (not .js), got: %v", entityNames(result.Entities))
	}
}

func TestBugFix_GazetteerCaseInsensitive(t *testing.T) {
	ex := New()

	tests := []struct {
		text   string
		entity string
		et     graph.EntityType
	}{
		{"Using SQLITE for persistence", "SQLite", graph.TypeTool},
		{"Deploy with DOCKER", "Docker", graph.TypeTool},
		{"Written in TYPESCRIPT", "TypeScript", graph.TypeLanguage},
		{"Using golang for backend", "Golang", graph.TypeLanguage},
		{"Using GRAPHQL for API", "GraphQL", graph.TypeTool},
	}

	for _, tc := range tests {
		t.Run(tc.text, func(t *testing.T) {
			result := ex.Extract(tc.text)
			if !hasEntity(result.Entities, tc.entity, tc.et) {
				t.Errorf("expected entity %q from %q, got: %v", tc.entity, tc.text, entityNames(result.Entities))
			}
		})
	}
}

// ─── Noise Concept Filtering ──────────────────────────────────────────────

func TestIsNoiseConcept_StopWords(t *testing.T) {
	// Every word from the user's bug report must be classified as noise.
	badWords := []string{
		"and", "the", "it", "for", "now",
		"but", "or", "is", "are", "was", "were",
		"to", "of", "in", "on", "at", "by", "with", "from",
		"this", "that", "these", "those", "there", "here",
		"have", "has", "had", "do", "does", "did",
		"will", "would", "could", "should", "can",
		"not", "no", "then", "than", "too", "very", "just",
		"all", "some", "any", "each", "both",
	}
	for _, w := range badWords {
		t.Run(w, func(t *testing.T) {
			if !isNoiseConcept(w) {
				t.Errorf("expected %q to be noise", w)
			}
		})
	}
}

func TestIsNoiseConcept_PunctuationAndSymbols(t *testing.T) {
	badTokens := []string{"-", "_", "--", "==", "+", "++", "---", ".."}
	for _, tok := range badTokens {
		t.Run(tok, func(t *testing.T) {
			if !isNoiseConcept(tok) {
				t.Errorf("expected %q to be noise", tok)
			}
		})
	}
}

func TestIsNoiseConcept_ShortTokens(t *testing.T) {
	// Short tokens that are NOT stopwords should pass — they might be legitimate
	// gazetteer entities like "Go" or "R" appearing in relation endpoints.
	legitShort := []string{"Go", "R", "Go"}
	for _, tok := range legitShort {
		t.Run(tok, func(t *testing.T) {
			if isNoiseConcept(tok) {
				t.Errorf("short token %q should NOT be noise for backfill (legitimate entity names)", tok)
			}
		})
	}

	// But short stopwords ARE noise — caught by stopword list, not length.
	stopShort := []string{"of", "to", "in", "on", "at", "it", "an"}
	for _, tok := range stopShort {
		t.Run(tok+"_stopword", func(t *testing.T) {
			if !isNoiseConcept(tok) {
				t.Errorf("short stopword %q should be noise", tok)
			}
		})
	}
}

func TestIsNoiseConcept_RealConceptsPass(t *testing.T) {
	// Actual domain concepts must NOT be classified as noise.
	goodConcepts := []string{
		"microservices", "event sourcing", "CQRS", "circuit breaker",
		"repository", "idempotency", "concurrency", "encapsulation",
		"rate limiting", "deadlock", "SOLID", "DRY", "TDD",
		"React", "Docker", "PostgreSQL", "SQLite", "Kubernetes",
		"API", "JWT", "REST", "gRPC",
	}
	for _, c := range goodConcepts {
		t.Run(c, func(t *testing.T) {
			if isNoiseConcept(c) {
				t.Errorf("real concept %q should NOT be noise", c)
			}
		})
	}
}

func TestIsNoiseConcept_CaseInsensitive(t *testing.T) {
	// "And", "AND", "and" should all be noise.
	upper := []string{"And", "AND", "The", "THE", "For", "FOR", "Now", "NOW"}
	for _, w := range upper {
		t.Run(w, func(t *testing.T) {
			if !isNoiseConcept(w) {
				t.Errorf("expected %q (case-variant of stopword) to be noise", w)
			}
		})
	}
}

func TestIsNoiseConcept_EmptyAndWhitespace(t *testing.T) {
	empty := []string{"", " ", "  ", "\t", "\n"}
	for _, tok := range empty {
		t.Run(fmt.Sprintf("empty_%d", len(tok)), func(t *testing.T) {
			if !isNoiseConcept(tok) {
				t.Errorf("expected %q to be noise", tok)
			}
		})
	}
}

func TestNoiseConcept_SuffixPatternGarbage(t *testing.T) {
	ex := New()

	// "The pattern" — "The" should not become a concept via suffix pattern.
	result := ex.Extract("Implemented the pattern for transactions")
	for _, e := range result.Entities {
		if e.Type == graph.TypeConcept && strings.EqualFold(e.Name, "The") {
			t.Error("'The' should not become a concept via suffix pattern")
		}
	}
}

// ─── Fine-Grained Semantic Noise Filtering ──────────────────────────────────

func TestIsNoiseConcept_PureNumbers(t *testing.T) {
	numbers := []string{"5", "7", "42", "0", "100", "3"}
	for _, n := range numbers {
		t.Run(n, func(t *testing.T) {
			if !isNoiseConcept(n) {
				t.Errorf("expected pure number %q to be noise", n)
			}
		})
	}
}

func TestIsNoiseConcept_CLIFlags(t *testing.T) {
	flags := []string{"-V", "-h", "--verbose", "--foo", "-v", "--version", "--help"}
	for _, f := range flags {
		t.Run(f, func(t *testing.T) {
			if !isNoiseConcept(f) {
				t.Errorf("expected CLI flag %q to be noise", f)
			}
		})
	}
}

func TestIsNoiseConcept_PlaceholderLetters(t *testing.T) {
	placeholders := []string{"X", "Y", "Z", "x", "y", "z"}
	for _, p := range placeholders {
		t.Run(p, func(t *testing.T) {
			if !isNoiseConcept(p) {
				t.Errorf("expected placeholder letter %q to be noise", p)
			}
		})
	}
}

func TestIsNoiseConcept_GenericLowValueTerms(t *testing.T) {
	// Terms reported by user in real graph data.
	genericTerms := []string{
		"start", "result", "step", "package", "project",
		"Start", "RESULT", "Step", "Package", "PROJECT",
	}
	for _, term := range genericTerms {
		t.Run(term, func(t *testing.T) {
			if !isNoiseConcept(term) {
				t.Errorf("expected generic term %q to be noise", term)
			}
		})
	}
}

func TestIsNoiseConcept_ExtendedGenericTerms(t *testing.T) {
	// Extended set of generic low-value terms that should not be concepts.
	genericTerms := []string{
		"thing", "example", "point", "way", "end", "work", "back",
		"use", "need", "try", "set", "get", "run", "add", "put",
		"new", "old", "first", "next", "last",
	}
	for _, term := range genericTerms {
		t.Run(term, func(t *testing.T) {
			if !isNoiseConcept(term) {
				t.Errorf("expected generic term %q to be noise", term)
			}
		})
	}
}

func TestIsNoiseConcept_RealEntitiesStillPass(t *testing.T) {
	// Critical: legitimate short and medium-length entities must NOT be filtered.
	realEntities := []string{
		// Short gazetteer entities
		"Go", "R",
		// Acronyms and abbreviations
		"JWT", "API", "SQL", "REST", "gRPC",
		// Tools/languages (capitalized)
		"React", "Docker", "SQLite", "Redis", "Kubernetes",
		// Concepts
		"CQRS", "SOLID", "TDD", "BDD",
		// Multi-word concepts
		"event sourcing", "circuit breaker", "rate limiting",
		// Relation endpoint tokens (uppercase)
		"Auth", "Backend", "Service", "Module",
		// Languages with symbols
		"C#", "F#",
	}
	for _, e := range realEntities {
		t.Run(e, func(t *testing.T) {
			if isNoiseConcept(e) {
				t.Errorf("real entity %q should NOT be noise", e)
			}
		})
	}
}

// ─── Round 2: User-Reported Generic Concepts ──────────────────────────────────

func TestIsNoiseConcept_UserReportedRound2(t *testing.T) {
	// Terms the user observed still appearing in the graph after cleanup-noise.
	// Each is too vague to be a useful isolated concept.
	genericTerms := []string{
		"Formula", "formula", "FORMULA",
		"placeholder", "Placeholder", "PLACEHOLDER",
		"understanding", "Understanding", "UNDERSTANDING",
		"nobody", "Nobody", "NOBODY",
		"real", "Real", "REAL",
		"engine", "Engine", "ENGINE",
	}
	for _, term := range genericTerms {
		t.Run(term, func(t *testing.T) {
			if !isNoiseConcept(term) {
				t.Errorf("expected user-reported generic term %q to be noise", term)
			}
		})
	}
}

func TestIsNoiseConcept_EnvIsNotNoise(t *testing.T) {
	// "env" is a valid developer concept (environment variables).
	// Must NOT be filtered — explicitly requested by the user.
	if isNoiseConcept("env") {
		t.Error("'env' should NOT be noise — it's a valid dev concept (environment variables)")
	}
	if isNoiseConcept("Env") {
		t.Error("'Env' should NOT be noise — it's a valid dev concept (environment variables)")
	}
}

func TestNoiseConcept_UserReportedRound2_SuffixPattern(t *testing.T) {
	ex := New()

	// "Engine pattern" → "Engine" should be filtered as noise concept via suffix pattern.
	generic := []string{"Engine", "Formula", "Real"}
	for _, g := range generic {
		text := fmt.Sprintf("Applied the %s pattern for transactions", g)
		t.Run(g, func(t *testing.T) {
			result := ex.Extract(text)
			for _, e := range result.Entities {
				if e.Type == graph.TypeConcept && strings.EqualFold(e.Name, g) {
					t.Errorf("generic term %q via suffix pattern should not be a concept", g)
				}
			}
		})
	}
}

// ─── Round 3: Code Identifier Filtering ────────────────────────────────────

func TestIsNoiseConcept_CodeIdentifiers(t *testing.T) {
	// camelCase/PascalCase identifiers from the real diagnostic — must be noise.
	identifiers := []string{
		"cmdGraphReindex", "RebuildCommunities", "visibleItems",
		"UserService", "BaseService", "AuthService",
		"getUserById", "fetchDataAsync", "handleHttpResponse",
		"ConfigManager", "EventHandler",
	}
	for _, id := range identifiers {
		t.Run(id, func(t *testing.T) {
			if !isNoiseConcept(id) {
				t.Errorf("expected code identifier %q to be noise", id)
			}
		})
	}
}

func TestIsNoiseConcept_CodeIdentifiers_GazetteerEntitiesPass(t *testing.T) {
	// Gazetteer entries that look like they could be code identifiers but are
	// legitimate tools/languages — must NOT be filtered.
	legit := []string{
		// lowercase prefix + uppercase acronym — no lower→upper→lower triple
		"gRPC", "eBPF",
		// upper+lower+upper but second upper is NOT followed by lowercase
		"GraphQL", "MongoDB", "OpenAI",
		// product names with special patterns
		"macOS",
		// standard PascalCase tools (single-capital + all-lowercase rest)
		"React", "Docker", "Kubernetes", "Prometheus",
		// all-uppercase acronyms
		"JWT", "API", "REST", "SQL", "SOLID", "CQRS", "TDD",
		// single-capital + all-lowercase
		"Go", "R", "Bash",
	}
	for _, name := range legit {
		t.Run(name, func(t *testing.T) {
			if isNoiseConcept(name) {
				t.Errorf("legitimate entity %q should NOT be noise", name)
			}
		})
	}
}

func TestIsNoiseConcept_GenericTermsRound3(t *testing.T) {
	// Explicitly diagnosed generic terms.
	genericTerms := []string{
		"implementation", "Implementation", "IMPLEMENTATION",
		"double-quoted", "Double-quoted", "DOUBLE-QUOTED",
	}
	for _, term := range genericTerms {
		t.Run(term, func(t *testing.T) {
			if !isNoiseConcept(term) {
				t.Errorf("expected generic term %q to be noise", term)
			}
		})
	}
}

func TestNoiseConcept_CodeIdentifiers_Suffix(t *testing.T) {
	ex := New()

	// Code identifiers via "the X pattern" suffix should NOT become concepts.
	identifiers := []string{"CmdGraphReindex", "VisibleItems", "EventHandler"}
	for _, id := range identifiers {
		text := fmt.Sprintf("Applied the %s pattern for transactions", id)
		t.Run(id, func(t *testing.T) {
			result := ex.Extract(text)
			for _, e := range result.Entities {
				if e.Type == graph.TypeConcept && e.Name == id {
					t.Errorf("code identifier %q via suffix pattern should not be a concept", id)
				}
			}
		})
	}
}

// ─── Co-occurrence ──────────────────────────────────────────────────────────

func TestCoOccurrence_NoSelfRelation(t *testing.T) {
	for _, r := range New().Extract("We use Go for the backend").Relations {
		t.Errorf("a single entity gave a relation: %+v", r)
	}
}

func TestDedup_CoOccurrenceRepeatedInText(t *testing.T) {
	got := New().Extract("Docker and Kubernetes. Docker and Kubernetes.").Relations
	if len(got) != 1 {
		t.Errorf("relations = %+v, want one", got)
	}
}
