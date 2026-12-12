package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Edcko/Mneme/internal/graph"
	"github.com/Edcko/Mneme/internal/ingest"
	"github.com/Edcko/Mneme/internal/query"
)

var (
	_ Queries  = (*query.Service)(nil)
	_ Ingester = (*ingest.Service)(nil)
)

type fakeQueries struct {
	calls []string

	searchFilter query.EntityFilter
	searchOut    []graph.Entity
	searchErr    error

	resolveProject, resolveRef string
	resolveOut                 graph.Entity
	resolveErr                 error

	detail    query.EntityDetail
	detailErr error

	traverseArgs [3]int64
	hood         graph.Neighborhood
	hoodErr      error

	historyID  int64
	historyOut []graph.Relation
	historyErr error

	commProject string
	commLimit   int
	commOut     []graph.Community
	commErr     error

	statsProject string
	statsOut     graph.Stats
	statsErr     error
}

func (f *fakeQueries) Search(_ context.Context, q query.EntityFilter) ([]graph.Entity, error) {
	f.calls = append(f.calls, "Search")
	f.searchFilter = q
	return f.searchOut, f.searchErr
}

func (f *fakeQueries) Resolve(_ context.Context, project, ref string) (graph.Entity, error) {
	f.calls = append(f.calls, "Resolve")
	f.resolveProject, f.resolveRef = project, ref
	return f.resolveOut, f.resolveErr
}

func (f *fakeQueries) Entity(_ context.Context, id int64) (query.EntityDetail, error) {
	f.calls = append(f.calls, fmt.Sprintf("Entity:%d", id))
	return f.detail, f.detailErr
}

func (f *fakeQueries) Traverse(_ context.Context, seed int64, depth, maxNodes int) (graph.Neighborhood, error) {
	f.calls = append(f.calls, "Traverse")
	f.traverseArgs = [3]int64{seed, int64(depth), int64(maxNodes)}
	return f.hood, f.hoodErr
}

func (f *fakeQueries) History(_ context.Context, id int64) ([]graph.Relation, error) {
	f.calls = append(f.calls, "History")
	f.historyID = id
	return f.historyOut, f.historyErr
}

func (f *fakeQueries) Communities(_ context.Context, project string, limit int) ([]graph.Community, error) {
	f.calls = append(f.calls, "Communities")
	f.commProject, f.commLimit = project, limit
	return f.commOut, f.commErr
}

func (f *fakeQueries) Stats(_ context.Context, project string) (graph.Stats, error) {
	f.calls = append(f.calls, "Stats")
	f.statsProject = project
	return f.statsOut, f.statsErr
}

type fakeIngester struct {
	opts   ingest.Options
	called bool
	report ingest.Report
	err    error
}

func (f *fakeIngester) Run(_ context.Context, o ingest.Options) (ingest.Report, error) {
	f.called = true
	f.opts = o
	return f.report, f.err
}

type harness struct {
	q      *fakeQueries
	i      *fakeIngester
	app    *App
	stdout bytes.Buffer
	stderr bytes.Buffer
}

func newHarness() *harness {
	h := &harness{q: &fakeQueries{}, i: &fakeIngester{}}
	h.app = &App{Queries: h.q, Ingester: h.i, Version: "1.2.3", Stdout: &h.stdout, Stderr: &h.stderr}
	return h
}

func (h *harness) run(args ...string) int {
	return h.app.Run(context.Background(), args)
}

func day(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 10, 30, 0, 0, time.UTC)
}

func contains(t *testing.T, name, got string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(got, w) {
			t.Errorf("%s missing %q in:\n%s", name, w, got)
		}
	}
}

// Rule 1: each command calls the use case with its arguments and prints the result.

func TestIngestCallsServiceAndPrintsReport(t *testing.T) {
	h := newHarness()
	h.i.report = ingest.Report{Scanned: 10, Applied: 4, Unchanged: 5, Retired: 1, Failed: 0,
		RelationsAdded: 7, RelationsInvalidated: 2, Duration: 1500 * time.Millisecond}
	code := h.run("ingest", "--project", "p", "--allow-empty")
	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, h.stderr.String())
	}
	if want := (ingest.Options{Project: "p", AllowEmpty: true}); h.i.opts != want {
		t.Errorf("options = %+v, want %+v", h.i.opts, want)
	}
	contains(t, "stdout", h.stdout.String(), "scanned", "10", "applied", "4", "unchanged", "5",
		"retired", "1", "failed", "0", "relations added", "7", "relations invalidated", "2", "1.5s")
	if h.stderr.Len() != 0 {
		t.Errorf("stderr = %q, want empty", h.stderr.String())
	}
}

func TestSearchCallsServiceAndListsEntities(t *testing.T) {
	h := newHarness()
	h.q.searchOut = []graph.Entity{
		{ID: 1, Name: "React", Type: graph.TypeTool, Project: "web", Mentions: 12},
		{ID: 20, Name: "Go", Type: graph.TypeLanguage, Project: "web", Mentions: 3},
	}
	code := h.run("search", "react", "hooks", "--project", "web", "--type", "tool", "--limit", "5")
	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, h.stderr.String())
	}
	want := query.EntityFilter{Project: "web", Type: graph.TypeTool, Text: "react hooks", Limit: 5}
	if h.q.searchFilter != want {
		t.Errorf("filter = %+v, want %+v", h.q.searchFilter, want)
	}
	out := h.stdout.String()
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("lines = %q", lines)
	}
	contains(t, "line 1", lines[0], "#1", "React", "tool", "web", "12")
	contains(t, "line 2", lines[1], "#20", "Go", "language", "web", "3")
	if strings.Index(lines[0], "tool") != strings.Index(lines[1], "language") {
		t.Errorf("type column not aligned:\n%s", out)
	}
}

func TestSearchWithoutTextListsMostMentioned(t *testing.T) {
	h := newHarness()
	h.q.searchOut = []graph.Entity{{ID: 1, Name: "A", Type: graph.TypeTool, Mentions: 1}}
	if code := h.run("search"); code != 0 {
		t.Fatalf("code = %d", code)
	}
	if h.q.searchFilter != (query.EntityFilter{}) {
		t.Errorf("filter = %+v, want zero", h.q.searchFilter)
	}
}

func TestEntityResolvesThenPrintsDetail(t *testing.T) {
	h := newHarness()
	h.q.resolveOut = graph.Entity{ID: 12, Name: "React", Type: graph.TypeTool}
	h.q.detail = query.EntityDetail{
		Entity: graph.Entity{ID: 12, Name: "React", Type: graph.TypeTool, Project: "web", Summary: "UI library", Mentions: 4},
		Relations: []graph.Relation{
			{SourceName: "web", Predicate: "uses", TargetName: "React"},
		},
		Evidence: []graph.MemoryRef{
			{Ref: 77, Title: "Chose React", UpdatedAt: day(2026, 3, 9)},
		},
	}
	code := h.run("entity", "React", "--project", "web")
	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, h.stderr.String())
	}
	if h.q.resolveProject != "web" || h.q.resolveRef != "React" {
		t.Errorf("resolve(%q, %q)", h.q.resolveProject, h.q.resolveRef)
	}
	if want := []string{"Resolve", "Entity:12"}; !reflect.DeepEqual(h.q.calls, want) {
		t.Errorf("calls = %v, want %v", h.q.calls, want)
	}
	contains(t, "stdout", h.stdout.String(), "#12", "React", "tool", "web", "UI library",
		"web -[uses]-> React", "engram #77 2026-03-09 Chose React")
}

func TestTraversePrintsNodesByDepthRelationsAndTruncation(t *testing.T) {
	h := newHarness()
	h.q.resolveOut = graph.Entity{ID: 3, Name: "React"}
	h.q.hood = graph.Neighborhood{
		Seed: graph.Entity{ID: 3, Name: "React", Type: graph.TypeTool},
		Nodes: []graph.Node{
			{Entity: graph.Entity{ID: 4, Name: "Vite", Type: graph.TypeTool, Mentions: 2}, Depth: 1},
			{Entity: graph.Entity{ID: 5, Name: "Node", Type: graph.TypeTool, Mentions: 1}, Depth: 2},
		},
		Relations: []graph.Relation{{SourceName: "React", Predicate: "built_with", TargetName: "Vite"}},
		Truncated: true,
	}
	code := h.run("traverse", "React", "--depth", "2", "--max-nodes", "9")
	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, h.stderr.String())
	}
	if h.q.traverseArgs != [3]int64{3, 2, 9} {
		t.Errorf("traverse args = %v", h.q.traverseArgs)
	}
	out := h.stdout.String()
	contains(t, "stdout", out, "#3 React", "depth 1", "#4", "Vite", "depth 2", "#5", "Node",
		"React -[built_with]-> Vite", "truncated")
	if strings.Index(out, "depth 1") > strings.Index(out, "depth 2") {
		t.Errorf("depths out of order:\n%s", out)
	}
}

func TestTraverseNotTruncatedSaysNothingAboutIt(t *testing.T) {
	h := newHarness()
	h.q.resolveOut = graph.Entity{ID: 3}
	h.q.hood = graph.Neighborhood{Seed: graph.Entity{ID: 3, Name: "React"}}
	if code := h.run("traverse", "3"); code != 0 {
		t.Fatalf("code = %d", code)
	}
	if strings.Contains(h.stdout.String(), "truncated") {
		t.Errorf("unexpected truncation notice:\n%s", h.stdout.String())
	}
	if h.q.traverseArgs != [3]int64{3, 0, 0} {
		t.Errorf("traverse args = %v, want defaults 0", h.q.traverseArgs)
	}
}

func TestHistoryPrintsEveryRelationWithValidity(t *testing.T) {
	h := newHarness()
	h.q.resolveOut = graph.Entity{ID: 8, Name: "React"}
	end := day(2026, 5, 6)
	h.q.historyOut = []graph.Relation{
		{SourceName: "web", Predicate: "uses", TargetName: "React", ValidFrom: day(2026, 4, 1)},
		{SourceName: "web", Predicate: "uses", TargetName: "Vue", ValidFrom: day(2026, 1, 2), InvalidAt: &end},
	}
	code := h.run("history", "--project", "web", "React")
	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, h.stderr.String())
	}
	if h.q.historyID != 8 || h.q.resolveProject != "web" {
		t.Errorf("history id %d, project %q", h.q.historyID, h.q.resolveProject)
	}
	lines := strings.Split(strings.TrimRight(h.stdout.String(), "\n"), "\n")
	if len(lines) != 2 {
		t.Fatalf("lines = %q", lines)
	}
	contains(t, "line 1", lines[0], "web -[uses]-> React", "2026-04-01", "active")
	contains(t, "line 2", lines[1], "web -[uses]-> Vue", "2026-01-02", "2026-05-06")
	if strings.Contains(lines[1], "active") || strings.Contains(lines[0], "2026-05-06") {
		t.Errorf("wrong status:\n%s", h.stdout.String())
	}
}

func TestCommunitiesPrintsSizeAndMembers(t *testing.T) {
	h := newHarness()
	h.q.commOut = []graph.Community{
		{Members: []graph.Entity{{Name: "React"}, {Name: "Vite"}, {Name: "Node"}}},
		{Members: []graph.Entity{{Name: "Go"}, {Name: "SQLite"}}},
	}
	code := h.run("communities", "--project", "web", "--limit", "4")
	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, h.stderr.String())
	}
	if h.q.commProject != "web" || h.q.commLimit != 4 {
		t.Errorf("communities(%q, %d)", h.q.commProject, h.q.commLimit)
	}
	contains(t, "stdout", h.stdout.String(), "3", "React, Vite, Node", "2", "Go, SQLite")
}

func TestStatsPrintsFourCounts(t *testing.T) {
	h := newHarness()
	h.q.statsOut = graph.Stats{Entities: 11, ActiveRelations: 22, RetiredRelations: 33, Memories: 44}
	code := h.run("stats", "--project", "web")
	if code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, h.stderr.String())
	}
	if h.q.statsProject != "web" {
		t.Errorf("project = %q", h.q.statsProject)
	}
	contains(t, "stdout", h.stdout.String(), "entities", "11", "active relations", "22",
		"retired relations", "33", "memories", "44")
}

func TestMCPAndTUICallInjectedFunctions(t *testing.T) {
	h := newHarness()
	var mcpCalled bool
	var tuiProject string
	h.app.ServeMCP = func(context.Context) error { mcpCalled = true; return nil }
	h.app.RunTUI = func(_ context.Context, p string) error { tuiProject = p; return nil }
	if code := h.run("mcp"); code != 0 || !mcpCalled {
		t.Errorf("mcp code = %d called = %v", code, mcpCalled)
	}
	if code := h.run("tui", "--project", "web"); code != 0 || tuiProject != "web" {
		t.Errorf("tui code = %d project = %q", code, tuiProject)
	}
}

func TestVersionPrintsVersion(t *testing.T) {
	h := newHarness()
	if code := h.run("version"); code != 0 {
		t.Fatalf("code = %d", code)
	}
	if got := h.stdout.String(); got != "mneme 1.2.3\n" {
		t.Errorf("stdout = %q", got)
	}
}

// Rule 2: flags before and after positional arguments behave the same.

func TestFlagsMayPrecedeOrFollowPositionals(t *testing.T) {
	var results []string
	for _, args := range [][]string{
		{"entity", "--project", "p", "React"},
		{"entity", "React", "--project", "p"},
	} {
		h := newHarness()
		h.q.resolveOut = graph.Entity{ID: 1, Name: "React"}
		h.q.detail = query.EntityDetail{Entity: graph.Entity{ID: 1, Name: "React"}}
		if code := h.run(args...); code != 0 {
			t.Fatalf("%v: code = %d, stderr = %q", args, code, h.stderr.String())
		}
		if h.q.resolveProject != "p" || h.q.resolveRef != "React" {
			t.Errorf("%v: resolve(%q, %q)", args, h.q.resolveProject, h.q.resolveRef)
		}
		results = append(results, h.stdout.String())
	}
	if results[0] != results[1] {
		t.Errorf("outputs differ:\n%s\n---\n%s", results[0], results[1])
	}
}

// Rule 3: exit codes and usage errors.

func TestUsageErrors(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"unknown command", []string{"frobnicate"}, "frobnicate"},
		{"unknown flag", []string{"stats", "--nope"}, "nope"},
		{"missing positional", []string{"entity"}, "entity"},
		{"extra positional", []string{"entity", "a", "b"}, "entity"},
		{"unexpected positional", []string{"stats", "extra"}, "stats"},
		{"bad int", []string{"search", "--limit", "many"}, "limit"},
		{"bad bool", []string{"ingest", "--allow-empty=maybe"}, "allow-empty"},
		{"missing flag value", []string{"search", "--limit"}, "limit"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness()
			if code := h.run(tt.args...); code != 2 {
				t.Errorf("code = %d, want 2", code)
			}
			if h.stdout.Len() != 0 {
				t.Errorf("stdout = %q, want empty", h.stdout.String())
			}
			contains(t, "stderr", h.stderr.String(), tt.want, "mneme help")
			if len(h.q.calls) != 0 || h.i.called {
				t.Errorf("use cases were called: %v %v", h.q.calls, h.i.called)
			}
		})
	}
}

func TestCommandFailureExitsOne(t *testing.T) {
	h := newHarness()
	h.q.statsErr = errors.New("disk on fire")
	if code := h.run("stats"); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	contains(t, "stderr", h.stderr.String(), "disk on fire")
	if h.stdout.Len() != 0 {
		t.Errorf("stdout = %q", h.stdout.String())
	}
}

// Rule 4: results to stdout, problems to stderr (covered above); an error in
// every query command reaches stderr only.

func TestQueryErrorsGoToStderrOnly(t *testing.T) {
	boom := errors.New("boom")
	cmds := map[string]func(*fakeQueries){
		"search":      func(q *fakeQueries) { q.searchErr = boom },
		"communities": func(q *fakeQueries) { q.commErr = boom },
		"entity x":    func(q *fakeQueries) { q.resolveErr = boom },
		"traverse x":  func(q *fakeQueries) { q.hoodErr = boom },
		"history x":   func(q *fakeQueries) { q.historyErr = boom },
	}
	for line, arrange := range cmds {
		t.Run(line, func(t *testing.T) {
			h := newHarness()
			h.q.resolveOut = graph.Entity{ID: 1}
			arrange(h.q)
			if code := h.run(strings.Fields(line)...); code != 1 {
				t.Errorf("code = %d, want 1", code)
			}
			contains(t, "stderr", h.stderr.String(), "boom")
			if h.stdout.Len() != 0 {
				t.Errorf("stdout = %q", h.stdout.String())
			}
		})
	}
}

// Rule 5: not found and ambiguous references.

func TestEntityNotFoundNamesReference(t *testing.T) {
	h := newHarness()
	h.q.resolveErr = fmt.Errorf("query: %w", graph.ErrNotFound)
	if code := h.run("entity", "Ghost"); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	contains(t, "stderr", h.stderr.String(), "Ghost")
	if h.stdout.Len() != 0 {
		t.Errorf("stdout = %q", h.stdout.String())
	}
}

func TestAmbiguousReferenceListsCandidates(t *testing.T) {
	h := newHarness()
	h.q.resolveErr = &query.AmbiguousError{Ref: "React", Candidates: []graph.Entity{
		{ID: 4, Name: "React", Type: graph.TypeTool, Project: "web"},
		{ID: 9, Name: "React", Type: graph.TypeConcept, Project: "blog"},
	}}
	if code := h.run("history", "React"); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	contains(t, "stderr", h.stderr.String(), "#4", "tool", "web", "#9", "concept", "blog", "--project", "id")
	if h.stdout.Len() != 0 {
		t.Errorf("stdout = %q", h.stdout.String())
	}
}

// Rule 6: --type accepts only known types.

func TestTypeFlagValidation(t *testing.T) {
	h := newHarness()
	if code := h.run("search", "--type", "gizmo"); code != 2 {
		t.Errorf("code = %d, want 2", code)
	}
	for _, typ := range graph.EntityTypes() {
		contains(t, "stderr", h.stderr.String(), string(typ))
	}
	contains(t, "stderr", h.stderr.String(), "gizmo")
	if h.stdout.Len() != 0 || len(h.q.calls) != 0 {
		t.Errorf("stdout = %q calls = %v", h.stdout.String(), h.q.calls)
	}
}

// Rule 7: ingest failures.

func TestIngestPartialPrintsReportThenFailures(t *testing.T) {
	h := newHarness()
	h.i.report = ingest.Report{Scanned: 3, Applied: 1, Failed: 2, Failures: []string{"m1: bad", "m2: worse"}}
	h.i.err = ingest.ErrPartial
	if code := h.run("ingest"); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	contains(t, "stdout", h.stdout.String(), "scanned", "3", "failed", "2")
	contains(t, "stderr", h.stderr.String(), "m1: bad", "m2: worse")
	if strings.Contains(h.stdout.String(), "m1: bad") {
		t.Errorf("failure messages leaked to stdout")
	}
}

func TestIngestEmptySnapshotExplains(t *testing.T) {
	h := newHarness()
	h.i.err = fmt.Errorf("run: %w", ingest.ErrEmptySnapshot)
	if code := h.run("ingest"); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	contains(t, "stderr", h.stderr.String(), "nothing", "--allow-empty")
	if h.stdout.Len() != 0 {
		t.Errorf("stdout = %q", h.stdout.String())
	}
}

func TestIngestOtherErrorExitsOne(t *testing.T) {
	h := newHarness()
	h.i.err = errors.New("engram not found")
	if code := h.run("ingest"); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	contains(t, "stderr", h.stderr.String(), "engram not found")
	if h.stdout.Len() != 0 {
		t.Errorf("stdout = %q", h.stdout.String())
	}
}

// Rule 8: empty results say what is empty.

func TestEmptyResultsSayWhatIsEmpty(t *testing.T) {
	tests := []struct {
		name  string
		args  []string
		wants []string
	}{
		{"search", []string{"search"}, []string{"no entities"}},
		{"entity", []string{"entity", "x"}, []string{"no relations", "no evidence"}},
		{"traverse", []string{"traverse", "x"}, []string{"no relations"}},
		{"history", []string{"history", "x"}, []string{"no history"}},
		{"communities", []string{"communities"}, []string{"no communities"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness()
			h.q.resolveOut = graph.Entity{ID: 1, Name: "x"}
			h.q.detail = query.EntityDetail{Entity: graph.Entity{ID: 1, Name: "x"}}
			if code := h.run(tt.args...); code != 0 {
				t.Fatalf("code = %d", code)
			}
			contains(t, "stdout", h.stdout.String(), tt.wants...)
		})
	}
}

// Rule 9: deterministic output.

func TestOutputIsDeterministic(t *testing.T) {
	render := func() string {
		h := newHarness()
		h.q.searchOut = []graph.Entity{{ID: 1, Name: "A", Type: graph.TypeTool, Mentions: 1}, {ID: 2, Name: "Bb", Type: graph.TypeFile, Mentions: 2}}
		h.run("search")
		return h.stdout.String()
	}
	if a, b := render(), render(); a != b {
		t.Errorf("outputs differ:\n%s\n%s", a, b)
	}
}

// Rule 10: mcp and tui.

func TestMCPAndTUIErrorsAndAvailability(t *testing.T) {
	t.Run("mcp error", func(t *testing.T) {
		h := newHarness()
		h.app.ServeMCP = func(context.Context) error { return errors.New("pipe closed") }
		if code := h.run("mcp"); code != 1 {
			t.Errorf("code = %d", code)
		}
		contains(t, "stderr", h.stderr.String(), "pipe closed")
	})
	t.Run("tui error", func(t *testing.T) {
		h := newHarness()
		h.app.RunTUI = func(context.Context, string) error { return errors.New("no tty") }
		if code := h.run("tui"); code != 1 {
			t.Errorf("code = %d", code)
		}
		contains(t, "stderr", h.stderr.String(), "no tty")
	})
	for _, cmd := range []string{"mcp", "tui"} {
		t.Run(cmd+" unavailable", func(t *testing.T) {
			h := newHarness()
			if code := h.run(cmd); code != 1 {
				t.Errorf("code = %d", code)
			}
			contains(t, "stderr", h.stderr.String(), "not available")
			if h.stdout.Len() != 0 {
				t.Errorf("stdout = %q", h.stdout.String())
			}
		})
	}
}

// Rule 11: usage.

func TestHelpPrintsUsageToStdout(t *testing.T) {
	for _, args := range [][]string{nil, {"help"}, {"-h"}, {"--help"}} {
		h := newHarness()
		if code := h.run(args...); code != 0 {
			t.Errorf("%v: code = %d", args, code)
		}
		if h.stderr.Len() != 0 {
			t.Errorf("%v: stderr = %q", args, h.stderr.String())
		}
		contains(t, fmt.Sprint(args), h.stdout.String(),
			"ingest", "search", "entity", "traverse", "history", "communities",
			"stats", "mcp", "tui", "version", "help")
	}
}

func TestUsageMentionsEveryCommand(t *testing.T) {
	h := newHarness()
	h.run("help")
	usage := h.stdout.String()
	for _, c := range commands {
		if c.summary == "" {
			t.Errorf("command %q has no summary", c.name)
		}
		if !strings.Contains(usage, c.name) || !strings.Contains(usage, c.summary) {
			t.Errorf("usage does not mention command %q:\n%s", c.name, usage)
		}
	}
}

func TestNeedsGraph(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want bool
	}{
		{"no arguments print the help", nil, false},
		{"help", []string{"help"}, false},
		{"help flag", []string{"--help"}, false},
		{"version", []string{"version"}, false},
		{"an unknown command is a usage error", []string{"frobnicate"}, false},
		{"ingest writes the graph", []string{"ingest", "--project", "p"}, true},
		{"search reads the graph", []string{"search", "react"}, true},
		{"mcp serves the graph", []string{"mcp"}, true},
		{"tui browses the graph", []string{"tui"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := NeedsGraph(tt.args); got != tt.want {
				t.Errorf("NeedsGraph(%v) = %v, want %v", tt.args, got, tt.want)
			}
		})
	}
}

// Every command except help and version works on the graph, so a new command
// is covered without touching NeedsGraph.
func TestNeedsGraphCoversEveryCommand(t *testing.T) {
	for _, c := range commands {
		want := c.name != "help" && c.name != "version"
		if got := NeedsGraph([]string{c.name}); got != want {
			t.Errorf("NeedsGraph(%q) = %v, want %v", c.name, got, want)
		}
	}
}

func TestEntityWordsASingleMention(t *testing.T) {
	h := newHarness()
	h.q.resolveOut = graph.Entity{ID: 12, Name: "React", Type: graph.TypeTool}
	h.q.detail = query.EntityDetail{
		Entity: graph.Entity{ID: 12, Name: "React", Type: graph.TypeTool, Project: "web", Mentions: 1},
	}
	if code := h.run("entity", "React"); code != 0 {
		t.Fatalf("code = %d, stderr = %q", code, h.stderr.String())
	}
	out := h.stdout.String()
	if !strings.Contains(out, ") 1 mention\n") {
		t.Errorf("want the header to end with \"1 mention\":\n%s", out)
	}
}

func TestHelpListsTheEnvironmentItIsGiven(t *testing.T) {
	h := newHarness()
	h.app.Environment = []Setting{
		{Name: "APP_HOME", Meaning: "Where data lives"},
		{Name: "APP_BIN", Meaning: "Which program to run"},
	}
	if code := h.run("help"); code != 0 {
		t.Fatalf("code = %d", code)
	}
	out := h.stdout.String()
	contains(t, "help", out, "Environment:", "APP_HOME  Where data lives", "APP_BIN   Which program to run")
	if strings.Index(out, "Environment:") < strings.Index(out, "Syntax:") {
		t.Errorf("the environment comes before the syntax:\n%s", out)
	}
}

func TestHelpHasNoEnvironmentSectionWithoutSettings(t *testing.T) {
	h := newHarness()
	h.run("help")
	if strings.Contains(h.stdout.String(), "Environment") {
		t.Errorf("unexpected environment section:\n%s", h.stdout.String())
	}
}
