// Package rules is the rule-based extract.Extractor: a gazetteer lookup plus
// compiled regex patterns, with no external dependencies.
//
// Architecture (layered, composable):
//
//	Layer 1: Gazetteer  - lookup of known tools, languages, frameworks
//	Layer 2: Regex      - file paths, project URLs, suffix concepts
//
// An LLM-backed extractor is a separate adapter implementing the same
// extract.Extractor interface.
package rules

import (
	"regexp"
	"sort"
	"strings"

	"github.com/Edcko/Mneme/v2/internal/extract"
	"github.com/Edcko/Mneme/v2/internal/graph"
)

// Version identifies this extractor's behavior. It must be bumped whenever the
// gazetteer, the patterns, the co-occurrence rule or the filters change, because
// ingestion re-derives every memory when the version changes.
const Version = "rules-2"

var _ extract.Extractor = (*Extractor)(nil)

// ─── Rule-Based Extractor ─────────────────────────────────────────────────────

// Extractor is the default zero-dependency extractor.
// It combines a gazetteer lookup with compiled regex patterns.
type Extractor struct {
	gazetteers map[graph.EntityType]map[string]bool
	patterns   []entityPattern
}

type entityPattern struct {
	re         *regexp.Regexp
	entityType graph.EntityType
	group      int // capture group index that contains the entity name
}

// New returns a ready-to-use Extractor seeded with common
// developer tools, languages, and regex patterns.
func New() *Extractor {
	r := &Extractor{
		gazetteers: buildGazetteers(),
		patterns:   buildPatterns(),
	}
	return r
}

// Version returns the extraction behavior identifier (see the Version constant).
func (r *Extractor) Version() string { return Version }

// Extract runs the gazetteer lookup and the regex patterns on text, then links
// the tools and languages that appear together.
func (r *Extractor) Extract(text string) extract.Result {
	entities := r.extractEntities(text)
	relations := r.extractRelations(entities)
	// Concepts captured by patterns are noise-checked where they are produced.
	// Gazetteer terms are curated, so they are kept as they are, and relations
	// only ever join gazetteer terms.
	return extract.Result{
		Entities:  dedupEntities(entities),
		Relations: dedupRelations(relations),
	}
}

// conceptStopWords prevents common English words from being extracted as
// concepts. Covers articles, conjunctions, prepositions, pronouns, verbs,
// and other high-frequency/low-information words that pollute communities.
var conceptStopWords = map[string]bool{
	// Articles
	"a": true, "an": true, "the": true,
	// Conjunctions
	"and": true, "but": true, "or": true, "nor": true, "so": true, "yet": true,
	// Prepositions
	"for": true, "to": true, "of": true, "in": true, "on": true, "at": true,
	"by": true, "with": true, "from": true, "as": true, "into": true,
	"through": true, "during": true, "before": true, "after": true,
	"above": true, "below": true, "between": true, "under": true,
	"over": true, "up": true, "down": true, "out": true, "off": true,
	"about": true, "against": true, "without": true, "within": true,
	"along": true, "across": true, "behind": true, "beyond": true,
	// Pronouns
	"it": true, "its": true, "he": true, "him": true, "his": true,
	"she": true, "her": true, "we": true, "us": true, "our": true,
	"they": true, "them": true, "their": true, "you": true, "your": true,
	"my": true, "me": true, "this": true, "that": true, "these": true,
	"those": true, "who": true, "whom": true, "which": true, "what": true,
	// Common verbs (auxiliary / high-frequency)
	"is": true, "are": true, "was": true, "were": true, "be": true,
	"been": true, "being": true, "have": true, "has": true, "had": true,
	"do": true, "does": true, "did": true, "will": true, "would": true,
	"could": true, "should": true, "may": true, "might": true, "can": true,
	"shall": true, "must": true,
	// Adverbs / temporal
	"not": true, "no": true, "now": true, "then": true, "than": true,
	"too": true, "very": true, "just": true, "also": true, "only": true,
	"here": true, "there": true, "when": true, "where": true, "why": true,
	"how": true, "once": true, "still": true, "even": true, "well": true,
	// Determiners / quantifiers
	"every": true, "some": true, "any": true, "each": true, "both": true,
	"another": true, "other": true, "such": true, "same": true,
	"all": true, "most": true, "more": true, "much": true, "many": true,
	"few": true, "own": true,
	// Generic low-value terms — vague/common words that pollute communities
	// when extracted as isolated concept tokens by regex or backfill.
	// Excludes terms that are also gazetteer entries (e.g. "Make", "Go", "R").
	"start": true, "result": true, "step": true,
	"package": true, "project": true,
	"thing": true, "example": true, "point": true,
	"way": true, "end": true, "work": true, "back": true,
	"use": true, "need": true, "try": true,
	"set": true, "get": true, "run": true, "add": true, "put": true,
	"new": true, "old": true,
	"first": true, "next": true, "last": true,
	// Round 2 — user-reported generic concepts still leaking after cleanup-noise.
	// Each is too vague to carry domain meaning as an isolated token.
	// Kept out: "env" (environment variable — valid dev concept).
	"formula": true, "placeholder": true, "understanding": true,
	"nobody": true, "real": true, "engine": true,
	// Round 3 — technical generic terms and code-adjacent descriptors.
	"implementation": true, "double-quoted": true,
}

// isCodeIdentifier detects camelCase or PascalCase code identifiers that
// should not be extracted as domain concepts.
//
// A word is classified as a code identifier when it contains at least one
// lowercase→uppercase→lowercase transition (a three-character window where
// positions i, i+1, i+2 are lower, upper, lower respectively).
//
// This catches identifiers like "cmdGraphReindex", "visibleItems",
// "RebuildCommunities", "UserService" while preserving legitimate entities
// like "gRPC" (lower→upper→upper — no match), "GraphQL", "MongoDB", "macOS".
//
// Multi-word phrases (containing spaces or hyphens) are excluded —
// they're handled by other filters.
func isCodeIdentifier(name string) bool {
	if strings.ContainsAny(name, " \t-") {
		return false
	}
	runes := []rune(name)
	for i := 0; i < len(runes)-2; i++ {
		if isLowerRune(runes[i]) && isUpperRune(runes[i+1]) && isLowerRune(runes[i+2]) {
			return true
		}
	}
	return false
}

func isLowerRune(r rune) bool { return r >= 'a' && r <= 'z' }
func isUpperRune(r rune) bool { return r >= 'A' && r <= 'Z' }

// isNoiseConcept reports whether name is too generic or low-value to be
// stored as a concept entity or used as a relation endpoint. Extract applies
// it to its own output so callers need not filter again.
//
// Checks: empty, pure punctuation/symbols, exact stopword match.
// Does NOT reject short names like "Go", "R", "C#" — those are legitimate
// gazetteer entities that appear in relation endpoints.
func isNoiseConcept(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))

	// Empty or whitespace-only.
	if lower == "" {
		return true
	}

	// Pure punctuation / symbols (e.g. "-", "_", "--", "==", "+").
	allPunct := true
	for _, r := range lower {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			allPunct = false
			break
		}
	}
	if allPunct {
		return true
	}

	// Pure numeric tokens (e.g. "5", "7", "42") — never useful as concepts.
	if isPureDigits(lower) {
		return true
	}

	// CLI flags/options (e.g. "-V", "-h", "--verbose", "--foo").
	if strings.HasPrefix(name, "-") {
		return true
	}

	// Single placeholder letters (x, y, z) — math/code variable placeholders.
	// Does NOT filter legitimate short entities like "Go", "R", "C".
	if len(lower) == 1 && (lower == "x" || lower == "y" || lower == "z") {
		return true
	}

	// Exact stopword match.
	if conceptStopWords[lower] {
		return true
	}

	// Code identifiers: camelCase/PascalCase with lowercase→upper→lower transitions.
	// These are code artifacts (function/variable/class names), not domain concepts.
	// Gazetteer entries (GraphQL, OpenAI, MongoDB, etc.) are extracted as
	// tools/languages before reaching this check — they're never affected.
	if isCodeIdentifier(name) {
		return true
	}

	return false
}

// isNoiseConceptStrict adds a short-token guard on top of isNoiseConcept.
// Used only inside regex concept extraction — single-char or two-char
// tokens from the suffix pattern are almost never useful
// concepts (exceptions like "Go" are handled by the gazetteer layer).
func isNoiseConceptStrict(name string) bool {
	if isNoiseConcept(name) {
		return true
	}
	if len(strings.TrimSpace(name)) < 3 {
		return true
	}
	return false
}

// isPureDigits reports whether s consists entirely of ASCII digits.
func isPureDigits(s string) bool {
	if len(s) == 0 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func (r *Extractor) extractEntities(text string) []extract.Entity {
	var results []extract.Entity

	// Layer 1: Gazetteer — highest confidence, O(n) string scan.
	// Map iteration order is random; walk types and terms in a fixed order so
	// the output (and the co-occurrence relations derived from it) is stable.
	for _, entityType := range sortedTypes(r.gazetteers) {
		gazette := r.gazetteers[entityType]
		for _, term := range sortedTerms(gazette) {
			if containsWord(text, term) {
				results = append(results, extract.Entity{
					Name:       term,
					Type:       entityType,
					Confidence: 0.95,
				})
			}
		}
	}

	// Layer 2: Regex patterns.
	for _, p := range r.patterns {
		matches := p.re.FindAllStringSubmatch(text, -1)
		for _, m := range matches {
			if p.group < len(m) && m[p.group] != "" {
				name := strings.TrimSpace(m[p.group])
				if name == "" {
					continue
				}

				// Filter: noise concepts (stopwords, punctuation, short tokens).
				if p.entityType == graph.TypeConcept {
					if isNoiseConceptStrict(name) {
						continue
					}
				}

				results = append(results, extract.Entity{
					Name:       name,
					Type:       p.entityType,
					Confidence: 0.80,
				})
			}
		}
	}

	return results
}

// extractRelations links the tools and languages that appear together. A pair
// is one undirected association, so it is emitted once, whichever end comes
// first. At least one end must be a tool; two languages are not linked.
func (r *Extractor) extractRelations(entities []extract.Entity) []extract.Relation {
	var results []extract.Relation
	for i, e1 := range entities {
		if !isCoOccurring(e1.Type) {
			continue
		}
		for _, e2 := range entities[i+1:] {
			if !isCoOccurring(e2.Type) {
				continue
			}
			if e1.Type != graph.TypeTool && e2.Type != graph.TypeTool {
				continue
			}
			results = append(results, extract.Relation{
				Source:     e1.Name,
				Predicate:  graph.Associated,
				Target:     e2.Name,
				Confidence: 0.45,
			})
		}
	}
	return results
}

// isCoOccurring reports whether entities of type t take part in co-occurrence.
func isCoOccurring(t graph.EntityType) bool {
	return t == graph.TypeLanguage || t == graph.TypeTool
}

// ─── Gazetteer ────────────────────────────────────────────────────────────────

func buildGazetteers() map[graph.EntityType]map[string]bool {
	tools := []string{
		// Databases
		"SQLite", "PostgreSQL", "MySQL", "MongoDB", "Redis", "DynamoDB",
		"CockroachDB", "Cassandra", "Elasticsearch", "ClickHouse",
		// Cloud & infra
		"Docker", "Kubernetes", "Terraform", "Ansible", "Helm",
		"AWS", "GCP", "Azure", "Vercel", "Railway", "Fly.io",
		// CI/CD
		"GitHub Actions", "CircleCI", "Jenkins", "GitLab CI",
		// Web / API
		"GraphQL", "REST", "gRPC", "WebSocket", "HTTP",
		"nginx", "Caddy", "Traefik",
		// Observability
		"Prometheus", "Grafana", "Datadog", "Sentry", "OpenTelemetry",
		// Message queues
		"Kafka", "RabbitMQ", "NATS", "SQS",
		// Auth
		"OAuth", "JWT", "Keycloak", "Auth0",
		// Build / tooling
		"Make", "Bazel", "Nx", "Turborepo", "Webpack", "Vite", "esbuild",
		// SQLite extensions
		"FTS5", "sqlite-vec", "WAL",
		// Misc
		"MCP", "OpenAI", "Anthropic", "LangChain", "LlamaIndex",
	}

	languages := []string{
		"Go", "Golang", "Python", "JavaScript", "TypeScript",
		"Rust", "Java", "Kotlin", "C++", "C#", "Swift",
		"Ruby", "PHP", "Bash", "Shell", "SQL", "HCL",
		"Elixir", "Haskell", "Scala", "R",
	}

	frameworks := []string{
		// Go
		"Gin", "Echo", "Fiber", "Chi", "net/http",
		// JS/TS
		"React", "Next.js", "Vue", "Nuxt", "Svelte", "Angular",
		"Express", "Fastify", "NestJS", "Hono",
		// Python
		"FastAPI", "Django", "Flask", "SQLAlchemy",
		// Mobile
		"React Native", "Flutter",
		// Testing
		"Jest", "Vitest", "Playwright", "Cypress", "testify",
		// ORM / query
		"Prisma", "Drizzle", "GORM", "sqlx", "pgx",
	}

	concepts := []string{
		// Architecture & Design
		"microservices", "monolith", "CQRS", "event sourcing",
		"clean architecture", "hexagonal architecture",
		"domain-driven design", "SOA",
		// Design Principles
		"SOLID", "DRY", "KISS", "YAGNI",
		// Design Patterns
		"singleton", "factory", "observer", "strategy", "adapter",
		"decorator", "proxy", "facade", "mediator", "repository",
		"unit of work",
		// Methods & Practices
		"TDD", "BDD", "CI/CD", "DevOps", "GitOps",
		// Distributed Systems
		"idempotency", "eventual consistency", "CAP theorem",
		"ACID", "consensus",
		// General CS
		"concurrency", "parallelism", "memoization", "polymorphism",
		"encapsulation", "abstraction", "composition", "immutability",
		"recursion", "backpressure", "circuit breaker",
		"rate limiting", "deadlock",
	}

	gazette := map[graph.EntityType]map[string]bool{
		graph.TypeTool:     {},
		graph.TypeLanguage: {},
		graph.TypeConcept:  {},
	}

	for _, t := range tools {
		gazette[graph.TypeTool][t] = true
	}
	for _, t := range frameworks {
		gazette[graph.TypeTool][t] = true
	}
	for _, l := range languages {
		gazette[graph.TypeLanguage][l] = true
	}
	for _, c := range concepts {
		gazette[graph.TypeConcept][c] = true
	}

	return gazette
}

// ─── Regex Patterns ───────────────────────────────────────────────────────────

func buildPatterns() []entityPattern {
	return []entityPattern{
		// File paths: internal/store/store.go, src/components/Button.tsx
		// The extension ends at a word boundary, so squid.conf is not squid.c.
		{
			re: regexp.MustCompile(
				`(?:[a-zA-Z0-9_.-]+/)*[a-zA-Z0-9_.-]+\.(?:go|tsx|ts|jsx|json|js|py|rs|java|cpp|c|h|rb|php|swift|kt|cs|sh|yaml|yml|toml|sql|md)\b`,
			),
			entityType: graph.TypeFile,
			group:      0,
		},
		// Package/module paths in Go: github.com/org/repo, modernc.org/sqlite
		{
			re: regexp.MustCompile(
				`(?:github|gitlab|bitbucket)\.com/[a-zA-Z0-9_.-]+/[a-zA-Z0-9_.-]+`,
			),
			entityType: graph.TypeProject,
			group:      0,
		},

		// ─── Concept patterns ──────────────────────────────────────

		// Concept: suffix — "the X pattern/principle/algorithm/..."
		// Single-word capture for precision; multi-word concepts are in gazetteer.
		// Uses inline (?i:...) for keyword matching, keeping [A-Z] case-sensitive.
		{
			re: regexp.MustCompile(
				`\b([A-Z][a-zA-Z]+)\s+(?i:pattern|principle|algorithm|architecture|paradigm|methodology)\b`,
			),
			entityType: graph.TypeConcept,
			group:      1,
		},
	}
}

// ─── Deduplication Helpers ────────────────────────────────────────────────────

func dedupEntities(entities []extract.Entity) []extract.Entity {
	seen := make(map[string]bool)
	result := entities[:0]
	for _, e := range entities {
		key := strings.ToLower(e.Name) + ":" + string(e.Type)
		if !seen[key] {
			seen[key] = true
			result = append(result, e)
		}
	}
	return result
}

func dedupRelations(relations []extract.Relation) []extract.Relation {
	seen := make(map[string]bool)
	result := relations[:0]
	for _, r := range relations {
		key := strings.ToLower(r.Source) + "|" + r.Predicate + "|" + strings.ToLower(r.Target)
		if !seen[key] {
			seen[key] = true
			result = append(result, r)
		}
	}
	return result
}

// containsWord checks if text contains term as a whole word (case-sensitive match).
// Uses a simple boundary check to avoid false positives (e.g. "Go" inside "Golang").
func containsWord(text, term string) bool {
	idx := strings.Index(strings.ToLower(text), strings.ToLower(term))
	if idx < 0 {
		return false
	}
	// Check left boundary.
	if idx > 0 {
		prev := text[idx-1]
		if isWordChar(prev) {
			return false
		}
	}
	// Check right boundary.
	end := idx + len(term)
	if end < len(text) {
		next := text[end]
		if isWordChar(next) {
			return false
		}
	}
	return true
}

func isWordChar(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') ||
		(b >= '0' && b <= '9') || b == '_'
}

func sortedTypes(g map[graph.EntityType]map[string]bool) []graph.EntityType {
	types := make([]graph.EntityType, 0, len(g))
	for t := range g {
		types = append(types, t)
	}
	sort.Slice(types, func(i, j int) bool { return types[i] < types[j] })
	return types
}

func sortedTerms(gazette map[string]bool) []string {
	terms := make([]string, 0, len(gazette))
	for t := range gazette {
		terms = append(terms, t)
	}
	sort.Strings(terms)
	return terms
}
