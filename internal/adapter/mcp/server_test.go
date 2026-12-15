package mcp

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Edcko/Mneme/v2/internal/graph"
	"github.com/Edcko/Mneme/v2/internal/ingest"
	"github.com/Edcko/Mneme/v2/internal/query"
	"github.com/mark3labs/mcp-go/mcp"
)

type fakeQueries struct {
	search   func(query.EntityFilter) ([]graph.Entity, error)
	resolve  func(project, ref string) (graph.Entity, error)
	entity   func(id int64) (query.EntityDetail, error)
	traverse func(seed int64, depth, maxNodes int) (graph.Neighborhood, error)
	history  func(id int64) ([]graph.Relation, error)
	stats    func(project string) (graph.Stats, error)

	mu       sync.Mutex
	filters  []query.EntityFilter
	resolved [][2]string
	depths   [][2]int
}

func (f *fakeQueries) Search(_ context.Context, q query.EntityFilter) ([]graph.Entity, error) {
	f.mu.Lock()
	f.filters = append(f.filters, q)
	f.mu.Unlock()
	if f.search == nil {
		return nil, nil
	}
	return f.search(q)
}

func (f *fakeQueries) Resolve(_ context.Context, project, ref string) (graph.Entity, error) {
	f.mu.Lock()
	f.resolved = append(f.resolved, [2]string{project, ref})
	f.mu.Unlock()
	if f.resolve == nil {
		return graph.Entity{ID: 1, Name: ref, Type: graph.TypeConcept}, nil
	}
	return f.resolve(project, ref)
}

func (f *fakeQueries) Entity(_ context.Context, id int64) (query.EntityDetail, error) {
	if f.entity == nil {
		return query.EntityDetail{Entity: graph.Entity{ID: id, Name: "x"}}, nil
	}
	return f.entity(id)
}

func (f *fakeQueries) Traverse(_ context.Context, seed int64, depth, maxNodes int) (graph.Neighborhood, error) {
	f.mu.Lock()
	f.depths = append(f.depths, [2]int{depth, maxNodes})
	f.mu.Unlock()
	if f.traverse == nil {
		return graph.Neighborhood{Seed: graph.Entity{ID: seed, Name: "x"}}, nil
	}
	return f.traverse(seed, depth, maxNodes)
}

func (f *fakeQueries) History(_ context.Context, id int64) ([]graph.Relation, error) {
	if f.history == nil {
		return nil, nil
	}
	return f.history(id)
}

func (f *fakeQueries) Stats(_ context.Context, project string) (graph.Stats, error) {
	if f.stats == nil {
		return graph.Stats{}, nil
	}
	return f.stats(project)
}

type fakeIngester struct {
	mu      sync.Mutex
	calls   []ingest.Options
	active  int
	maxAct  int
	started chan struct{}
	release chan struct{}
	report  ingest.Report
	err     error
}

func (f *fakeIngester) Run(_ context.Context, o ingest.Options) (ingest.Report, error) {
	f.mu.Lock()
	f.calls = append(f.calls, o)
	f.active++
	if f.active > f.maxAct {
		f.maxAct = f.active
	}
	f.mu.Unlock()
	if f.started != nil {
		f.started <- struct{}{}
	}
	if f.release != nil {
		<-f.release
	}
	f.mu.Lock()
	f.active--
	f.mu.Unlock()
	return f.report, f.err
}

func (f *fakeIngester) options() []ingest.Options {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]ingest.Options(nil), f.calls...)
}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func newClock() *clock { return &clock{t: time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)} }
func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}
func (c *clock) advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// call runs a tool handler directly.
func call(t *testing.T, cfg Config, tool string, args map[string]any) *mcp.CallToolResult {
	t.Helper()
	srv := New(cfg)
	st := srv.GetTool(tool)
	if st == nil {
		t.Fatalf("tool %q is not registered", tool)
	}
	req := mcp.CallToolRequest{}
	req.Params.Name = tool
	req.Params.Arguments = args
	res, err := st.Handler(context.Background(), req)
	if err != nil {
		t.Fatalf("%s returned a Go error: %v", tool, err)
	}
	if res == nil {
		t.Fatalf("%s returned a nil result", tool)
	}
	return res
}

func text(t *testing.T, res *mcp.CallToolResult) string {
	t.Helper()
	var b strings.Builder
	for _, c := range res.Content {
		tc, ok := c.(mcp.TextContent)
		if !ok {
			t.Fatalf("content %T is not text", c)
		}
		b.WriteString(tc.Text)
	}
	return b.String()
}

func TestRegistersExactlyTheGraphTools(t *testing.T) {
	srv := New(Config{Queries: &fakeQueries{}})
	var got []string
	for name := range srv.ListTools() {
		got = append(got, name)
	}
	sort.Strings(got)
	want := []string{"graph_entity", "graph_history", "graph_search", "graph_status", "graph_traverse"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("tools = %v, want %v", got, want)
	}
	for _, name := range got {
		if strings.HasPrefix(name, "mem_") {
			t.Errorf("tool %q collides with engram's mem_ namespace", name)
		}
	}
}

func TestLazyRefresh(t *testing.T) {
	const window = time.Minute
	t.Run("runs with the call's project when stale", func(t *testing.T) {
		ing := &fakeIngester{}
		cfg := Config{Queries: &fakeQueries{}, Ingester: ing, Freshness: window, Now: newClock().now}
		call(t, cfg, "graph_search", map[string]any{"project": "alpha"})
		got := ing.options()
		if len(got) != 1 || got[0] != (ingest.Options{Project: "alpha"}) {
			t.Fatalf("ingester calls = %+v, want one run for project alpha", got)
		}
	})
	t.Run("no project refreshes everything", func(t *testing.T) {
		ing := &fakeIngester{}
		cfg := Config{Queries: &fakeQueries{}, Ingester: ing, Freshness: window, Now: newClock().now}
		call(t, cfg, "graph_status", nil)
		got := ing.options()
		if len(got) != 1 || got[0] != (ingest.Options{}) {
			t.Fatalf("ingester calls = %+v, want one run with empty options", got)
		}
	})
	t.Run("every tool refreshes", func(t *testing.T) {
		for _, tool := range []string{"graph_search", "graph_entity", "graph_traverse", "graph_history", "graph_status"} {
			ing := &fakeIngester{}
			cfg := Config{Queries: &fakeQueries{}, Ingester: ing, Freshness: window, Now: newClock().now}
			call(t, cfg, tool, map[string]any{"entity": "x"})
			if n := len(ing.options()); n != 1 {
				t.Errorf("%s: ingester ran %d times, want 1", tool, n)
			}
		}
	})
}

func TestRefreshWindow(t *testing.T) {
	ing := &fakeIngester{}
	clk := newClock()
	cfg := Config{Queries: &fakeQueries{}, Ingester: ing, Freshness: time.Minute, Now: clk.now}
	args := map[string]any{"project": "alpha"}

	// The window state lives in the server, so keep one server across calls.
	srv := New(cfg)
	run := func() {
		req := mcp.CallToolRequest{}
		req.Params.Arguments = args
		if _, err := srv.GetTool("graph_search").Handler(context.Background(), req); err != nil {
			t.Fatal(err)
		}
	}
	run()
	clk.advance(59 * time.Second)
	run()
	if n := len(ing.options()); n != 1 {
		t.Fatalf("ingester ran %d times inside the window, want 1", n)
	}
	clk.advance(2 * time.Second)
	run()
	if n := len(ing.options()); n != 2 {
		t.Fatalf("ingester ran %d times after the window, want 2", n)
	}
}

func TestFullRefreshCountsForAProject(t *testing.T) {
	ing := &fakeIngester{}
	srv := New(Config{Queries: &fakeQueries{}, Ingester: ing, Freshness: time.Minute, Now: newClock().now})
	run := func(args map[string]any) {
		req := mcp.CallToolRequest{}
		req.Params.Arguments = args
		if _, err := srv.GetTool("graph_search").Handler(context.Background(), req); err != nil {
			t.Fatal(err)
		}
	}
	run(nil)
	run(map[string]any{"project": "alpha"})
	got := ing.options()
	if len(got) != 1 || got[0] != (ingest.Options{}) {
		t.Fatalf("ingester calls = %+v, want only the full refresh", got)
	}
	// A project refresh does not make other projects or the full scope fresh.
	srv2 := New(Config{Queries: &fakeQueries{}, Ingester: ing, Freshness: time.Minute, Now: newClock().now})
	ing.mu.Lock()
	ing.calls = nil
	ing.mu.Unlock()
	req := mcp.CallToolRequest{}
	req.Params.Arguments = map[string]any{"project": "alpha"}
	_, _ = srv2.GetTool("graph_search").Handler(context.Background(), req)
	req.Params.Arguments = nil
	_, _ = srv2.GetTool("graph_search").Handler(context.Background(), req)
	if n := len(ing.options()); n != 2 {
		t.Fatalf("ingester ran %d times, want 2 (project refresh must not cover the full scope)", n)
	}
}

func TestZeroFreshnessNeverRefreshes(t *testing.T) {
	ing := &fakeIngester{}
	cfg := Config{Queries: &fakeQueries{}, Ingester: ing, Now: newClock().now}
	for _, tool := range []string{"graph_search", "graph_status"} {
		call(t, cfg, tool, nil)
	}
	if n := len(ing.options()); n != 0 {
		t.Fatalf("ingester ran %d times with Freshness zero, want 0", n)
	}
}

func TestConcurrentCallsShareOneRefresh(t *testing.T) {
	ing := &fakeIngester{started: make(chan struct{}, 16), release: make(chan struct{})}
	srv := New(Config{Queries: &fakeQueries{}, Ingester: ing, Freshness: time.Minute, Now: newClock().now})
	var wg sync.WaitGroup
	launch := func(project string) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			req := mcp.CallToolRequest{}
			req.Params.Arguments = map[string]any{"project": project}
			if _, err := srv.GetTool("graph_search").Handler(context.Background(), req); err != nil {
				t.Error(err)
			}
		}()
	}
	for i := 0; i < 4; i++ {
		launch("alpha")
	}
	launch("beta")
	<-ing.started
	time.Sleep(20 * time.Millisecond)
	close(ing.release)
	wg.Wait()

	ing.mu.Lock()
	maxAct := ing.maxAct
	ing.mu.Unlock()
	if maxAct != 1 {
		t.Fatalf("%d refreshes ran at once, want 1", maxAct)
	}
	alpha := 0
	for _, o := range ing.options() {
		if o.Project == "alpha" {
			alpha++
		}
	}
	if alpha != 1 {
		t.Fatalf("alpha refreshed %d times, want 1", alpha)
	}
}

func TestFailedRefreshStillAnswers(t *testing.T) {
	entity := graph.Entity{ID: 3, Name: "React", Type: graph.TypeTool, Project: "alpha", Mentions: 4}
	qs := &fakeQueries{search: func(query.EntityFilter) ([]graph.Entity, error) { return []graph.Entity{entity}, nil }}
	clk := newClock()

	t.Run("generic failure", func(t *testing.T) {
		ing := &fakeIngester{err: errors.New("engram not found")}
		srv := New(Config{Queries: qs, Ingester: ing, Freshness: time.Minute, Now: clk.now})
		res := srv.GetTool("graph_search")
		out, err := res.Handler(context.Background(), mcp.CallToolRequest{})
		if err != nil || out.IsError {
			t.Fatalf("err=%v isError=%v, want a normal answer", err, out != nil && out.IsError)
		}
		got := text(t, out)
		if !strings.Contains(got, "#3 React") {
			t.Errorf("answer missing from %q", got)
		}
		if !strings.Contains(got, "refresh failed") || !strings.Contains(got, "stale") || !strings.Contains(got, "engram not found") {
			t.Errorf("no stale warning in %q", got)
		}
		if n := strings.Count(got, "refresh failed"); n != 1 {
			t.Errorf("warning appears %d times, want 1", n)
		}
		// Next attempts wait for the window.
		_, _ = res.Handler(context.Background(), mcp.CallToolRequest{})
		if n := len(ing.options()); n != 1 {
			t.Errorf("ingester ran %d times after a failure inside the window, want 1", n)
		}
		clk.advance(2 * time.Minute)
		_, _ = res.Handler(context.Background(), mcp.CallToolRequest{})
		if n := len(ing.options()); n != 2 {
			t.Errorf("ingester ran %d times after the window, want 2", n)
		}
	})
	t.Run("partial failure reports the count", func(t *testing.T) {
		ing := &fakeIngester{err: ingest.ErrPartial, report: ingest.Report{Failed: 7}}
		got := text(t, call(t, Config{Queries: qs, Ingester: ing, Freshness: time.Minute, Now: clk.now}, "graph_search", nil))
		if !strings.Contains(got, "7 memories failed") || !strings.Contains(got, "stale") || !strings.Contains(got, "#3 React") {
			t.Errorf("unexpected output %q", got)
		}
	})
}

func TestFormatting(t *testing.T) {
	d1 := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	d2 := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	active := graph.Relation{ID: 1, SourceID: 3, SourceName: "React", Predicate: "uses", TargetID: 4, TargetName: "Vite", ValidFrom: d1}
	dead := graph.Relation{ID: 2, SourceID: 3, SourceName: "React", Predicate: "replaced_by", TargetID: 5, TargetName: "Preact", ValidFrom: d1, InvalidAt: &d2}
	entity := graph.Entity{ID: 3, Name: "React", Type: graph.TypeTool, Project: "alpha", Mentions: 4}

	t.Run("search", func(t *testing.T) {
		qs := &fakeQueries{search: func(query.EntityFilter) ([]graph.Entity, error) { return []graph.Entity{entity}, nil }}
		got := text(t, call(t, Config{Queries: qs}, "graph_search", nil))
		for _, want := range []string{"#3", "React", "tool", "alpha", "4 mentions"} {
			if !strings.Contains(got, want) {
				t.Errorf("%q missing from %q", want, got)
			}
		}
	})
	t.Run("search is deterministic", func(t *testing.T) {
		qs := &fakeQueries{search: func(query.EntityFilter) ([]graph.Entity, error) { return []graph.Entity{entity}, nil }}
		a := text(t, call(t, Config{Queries: qs}, "graph_search", nil))
		b := text(t, call(t, Config{Queries: qs}, "graph_search", nil))
		if a != b {
			t.Errorf("outputs differ: %q vs %q", a, b)
		}
	})
	t.Run("empty search says so", func(t *testing.T) {
		got := text(t, call(t, Config{Queries: &fakeQueries{}}, "graph_search", map[string]any{"query": "zzz"}))
		if !strings.Contains(got, "No entities found") {
			t.Errorf("got %q", got)
		}
	})
	t.Run("entity", func(t *testing.T) {
		qs := &fakeQueries{
			resolve: func(string, string) (graph.Entity, error) { return entity, nil },
			entity: func(int64) (query.EntityDetail, error) {
				return query.EntityDetail{
					Entity:    entity,
					Relations: []graph.Relation{active},
					Evidence:  []graph.MemoryRef{{ID: "sync-1", Ref: 42, Title: "Chose Vite"}},
				}, nil
			},
		}
		got := text(t, call(t, Config{Queries: qs}, "graph_entity", map[string]any{"entity": "react"}))
		for _, want := range []string{"#3 React", "React -[uses]-> Vite", `engram #42 "Chose Vite"`} {
			if !strings.Contains(got, want) {
				t.Errorf("%q missing from %q", want, got)
			}
		}
	})
	t.Run("entity without relations or evidence says so", func(t *testing.T) {
		got := text(t, call(t, Config{Queries: &fakeQueries{}}, "graph_entity", map[string]any{"entity": "x"}))
		if !strings.Contains(got, "No active relations") || !strings.Contains(got, "No evidence") {
			t.Errorf("got %q", got)
		}
	})
	t.Run("history shows validity dates on invalidated relations", func(t *testing.T) {
		qs := &fakeQueries{history: func(int64) ([]graph.Relation, error) { return []graph.Relation{active, dead}, nil }}
		got := text(t, call(t, Config{Queries: qs}, "graph_history", map[string]any{"entity": "react"}))
		if !strings.Contains(got, "React -[replaced_by]-> Preact (valid 2026-01-02 to 2026-03-04)") {
			t.Errorf("invalidated relation not dated in %q", got)
		}
		if !strings.Contains(got, "React -[uses]-> Vite\n") && !strings.HasSuffix(got, "React -[uses]-> Vite") {
			t.Errorf("active relation should carry no dates in %q", got)
		}
	})
	t.Run("empty history says so", func(t *testing.T) {
		got := text(t, call(t, Config{Queries: &fakeQueries{}}, "graph_history", map[string]any{"entity": "x"}))
		if !strings.Contains(got, "No relations") {
			t.Errorf("got %q", got)
		}
	})
	t.Run("traverse", func(t *testing.T) {
		qs := &fakeQueries{traverse: func(int64, int, int) (graph.Neighborhood, error) {
			return graph.Neighborhood{
				Seed:      entity,
				Nodes:     []graph.Node{{Entity: graph.Entity{ID: 4, Name: "Vite", Type: graph.TypeTool, Mentions: 2}, Depth: 1}},
				Relations: []graph.Relation{active},
			}, nil
		}}
		got := text(t, call(t, Config{Queries: qs}, "graph_traverse", map[string]any{"entity": "react", "depth": float64(3), "max_nodes": "10"}))
		for _, want := range []string{"#3 React", "#4 Vite", "React -[uses]-> Vite"} {
			if !strings.Contains(got, want) {
				t.Errorf("%q missing from %q", want, got)
			}
		}
		if strings.Contains(got, "truncated") {
			t.Errorf("unexpected truncation notice in %q", got)
		}
		if qs.depths[0] != [2]int{3, 10} {
			t.Errorf("traverse got depth/max %v, want [3 10]", qs.depths[0])
		}
	})
	t.Run("traverse reports truncation", func(t *testing.T) {
		qs := &fakeQueries{traverse: func(int64, int, int) (graph.Neighborhood, error) {
			return graph.Neighborhood{Seed: entity, Truncated: true}, nil
		}}
		got := text(t, call(t, Config{Queries: qs}, "graph_traverse", map[string]any{"entity": "react"}))
		if !strings.Contains(got, "truncated") || !strings.Contains(got, "max_nodes") {
			t.Errorf("no truncation notice in %q", got)
		}
	})
	t.Run("search passes the filter", func(t *testing.T) {
		qs := &fakeQueries{}
		call(t, Config{Queries: qs}, "graph_search", map[string]any{"query": " vite ", "project": "alpha", "type": "tool", "limit": float64(5)})
		want := query.EntityFilter{Project: "alpha", Type: graph.TypeTool, Text: "vite", Limit: 5}
		if len(qs.filters) != 1 || qs.filters[0] != want {
			t.Errorf("filter = %+v, want %+v", qs.filters, want)
		}
	})
}

func TestResolveErrors(t *testing.T) {
	tools := []string{"graph_entity", "graph_traverse", "graph_history"}
	t.Run("ambiguous is not an error", func(t *testing.T) {
		qs := &fakeQueries{resolve: func(string, string) (graph.Entity, error) {
			return graph.Entity{}, &query.AmbiguousError{Ref: "api", Candidates: []graph.Entity{
				{ID: 7, Name: "api", Type: graph.TypeConcept, Project: "alpha", Mentions: 3},
				{ID: 9, Name: "api", Type: graph.TypeConcept, Project: "beta", Mentions: 1},
			}}
		}}
		for _, tool := range tools {
			res := call(t, Config{Queries: qs}, tool, map[string]any{"entity": "api"})
			got := text(t, res)
			if res.IsError {
				t.Errorf("%s: ambiguity must not be a tool error", tool)
			}
			for _, want := range []string{"#7", "#9", "alpha", "beta", "id", "project"} {
				if !strings.Contains(got, want) {
					t.Errorf("%s: %q missing from %q", tool, want, got)
				}
			}
		}
	})
	t.Run("not found is a tool error naming the entity", func(t *testing.T) {
		qs := &fakeQueries{resolve: func(_, ref string) (graph.Entity, error) {
			return graph.Entity{}, fmt.Errorf("query: entity %q: %w", ref, graph.ErrNotFound)
		}}
		for _, tool := range tools {
			res := call(t, Config{Queries: qs}, tool, map[string]any{"entity": "ghost"})
			if !res.IsError || !strings.Contains(text(t, res), "ghost") {
				t.Errorf("%s: got isError=%v %q", tool, res.IsError, text(t, res))
			}
		}
	})
	t.Run("project is forwarded to resolve", func(t *testing.T) {
		qs := &fakeQueries{}
		call(t, Config{Queries: qs}, "graph_entity", map[string]any{"entity": "#12", "project": "alpha"})
		if qs.resolved[0] != [2]string{"alpha", "#12"} {
			t.Errorf("resolve args = %v", qs.resolved[0])
		}
	})
}

func TestArgumentErrors(t *testing.T) {
	cases := []struct {
		name string
		tool string
		args map[string]any
		want string
	}{
		{"missing entity", "graph_entity", nil, "entity"},
		{"blank entity", "graph_traverse", map[string]any{"entity": "  "}, "entity"},
		{"missing entity history", "graph_history", map[string]any{}, "entity"},
		{"unknown type", "graph_search", map[string]any{"type": "banana"}, "banana"},
		{"non-numeric limit", "graph_search", map[string]any{"limit": "lots"}, "limit"},
		{"non-numeric depth", "graph_traverse", map[string]any{"entity": "x", "depth": "deep"}, "depth"},
		{"non-numeric max_nodes", "graph_traverse", map[string]any{"entity": "x", "max_nodes": true}, "max_nodes"},
		{"fractional limit", "graph_search", map[string]any{"limit": 2.5}, "limit"},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			ing := &fakeIngester{}
			res := call(t, Config{Queries: &fakeQueries{}, Ingester: ing, Freshness: time.Minute, Now: newClock().now}, tt.tool, tt.args)
			if !res.IsError || !strings.Contains(text(t, res), tt.want) {
				t.Errorf("isError=%v text=%q, want an error mentioning %q", res.IsError, text(t, res), tt.want)
			}
		})
	}
	t.Run("query failure is a tool error", func(t *testing.T) {
		qs := &fakeQueries{search: func(query.EntityFilter) ([]graph.Entity, error) { return nil, errors.New("disk on fire") }}
		res := call(t, Config{Queries: qs}, "graph_search", nil)
		if !res.IsError || !strings.Contains(text(t, res), "disk on fire") {
			t.Errorf("isError=%v text=%q", res.IsError, text(t, res))
		}
	})
}

func TestStatus(t *testing.T) {
	stats := graph.Stats{Entities: 11, ActiveRelations: 22, RetiredRelations: 33, Memories: 44}
	qs := &fakeQueries{stats: func(string) (graph.Stats, error) { return stats, nil }}
	clk := newClock()

	t.Run("after a successful refresh", func(t *testing.T) {
		ing := &fakeIngester{}
		got := text(t, call(t, Config{Queries: qs, Ingester: ing, Freshness: time.Minute, Now: clk.now}, "graph_status", nil))
		for _, want := range []string{"11 entities", "22 active relations", "33 retired relations", "44 memories", "2026-12-12 10:00:00 UTC", "succeeded"} {
			if !strings.Contains(got, want) {
				t.Errorf("%q missing from %q", want, got)
			}
		}
	})
	t.Run("after a failed refresh", func(t *testing.T) {
		ing := &fakeIngester{err: errors.New("boom")}
		got := text(t, call(t, Config{Queries: qs, Ingester: ing, Freshness: time.Minute, Now: clk.now}, "graph_status", nil))
		if !strings.Contains(got, "failed: boom") || !strings.Contains(got, "44 memories") {
			t.Errorf("got %q", got)
		}
	})
	t.Run("never ran", func(t *testing.T) {
		got := text(t, call(t, Config{Queries: qs, Now: clk.now}, "graph_status", map[string]any{"project": "alpha"}))
		if !strings.Contains(got, "never") || !strings.Contains(got, "11 entities") {
			t.Errorf("got %q", got)
		}
	})
}

func TestSearchWordsASingleMention(t *testing.T) {
	entity := graph.Entity{ID: 3, Name: "React", Type: graph.TypeTool, Project: "alpha", Mentions: 1}
	qs := &fakeQueries{search: func(query.EntityFilter) ([]graph.Entity, error) { return []graph.Entity{entity}, nil }}

	got := text(t, call(t, Config{Queries: qs}, "graph_search", nil))

	if !strings.Contains(got, ", 1 mention)") {
		t.Errorf("want \"1 mention\" in %q", got)
	}
}

type ingesterFunc func(context.Context, ingest.Options) (ingest.Report, error)

func (f ingesterFunc) Run(ctx context.Context, o ingest.Options) (ingest.Report, error) {
	return f(ctx, o)
}

// A caller that gives up says nothing about the source, so its attempt must
// not make the next callers wait for the freshness window with a stale graph.
func TestACancelledCallDoesNotCountAsARefresh(t *testing.T) {
	runs := 0
	ing := ingesterFunc(func(ctx context.Context, _ ingest.Options) (ingest.Report, error) {
		runs++
		return ingest.Report{}, ctx.Err()
	})
	r := newRefresher(Config{Ingester: ing, Freshness: time.Minute})

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if warn := r.ensure(cancelled, "alpha"); warn == "" {
		t.Error("the cancelled call got no warning although the graph was not refreshed")
	}
	if _, recorded := r.last("alpha"); recorded {
		t.Error("the cancelled attempt was recorded as a refresh")
	}

	if warn := r.ensure(context.Background(), "alpha"); warn != "" {
		t.Errorf("the next call got the warning %q", warn)
	}
	if runs != 2 {
		t.Errorf("the ingester ran %d times, want 2", runs)
	}
}
