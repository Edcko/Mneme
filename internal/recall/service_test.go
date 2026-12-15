package recall

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Edcko/Mneme/v2/internal/extract"
	"github.com/Edcko/Mneme/v2/internal/graph"
	"github.com/Edcko/Mneme/v2/internal/ingest"
)

func TestRecallNoTermsReadsNothing(t *testing.T) {
	s := newStore()
	r := &fakeRefresher{}
	svc := newService(t, s, r)
	_, err := svc.Recall(context.Background(), Request{Question: "que es lo de la", Refresh: true})
	if !errors.Is(err, ErrNoTerms) {
		t.Fatalf("error = %v, want ErrNoTerms", err)
	}
	if s.calls != 0 || len(r.runs) != 0 {
		t.Errorf("store calls = %d, refresh runs = %d; want none", s.calls, len(r.runs))
	}
}

func TestRecallNothingFoundJSON(t *testing.T) {
	s := newStore()
	svc := newService(t, s, nil)
	a := mustRecall(t, svc, Request{Question: "servidor mcp"})
	got, _ := json.Marshal(a)
	want := `{"question":"servidor mcp","terms":["servidor","mcp"],"entities":[],"memories":[],"graph":{"memories":7,"ingested_at":"2026-12-12T10:00:00Z"}}`
	if string(got) != want {
		t.Errorf("JSON = %s\nwant   %s", got, want)
	}
}

func TestRecallFullJSON(t *testing.T) {
	s := newStore()
	old := doc("obs-old", 4046, "Old rule", "x", time.Hour)
	old.SupersededBy = "obs-1"
	cur := doc("obs-1", 4895, "Use MCP", "we use the mcp server", 0)
	cur.Type, cur.Project = "decision", "mneme"
	cur.UpdatedAt = time.Date(2026, 12, 12, 9, 13, 35, 900, time.FixedZone("x", 3600))
	other := doc("obs-2", 4894, "Other", "x", 0)
	s.add(old, cur, other)
	s.search = []graph.Document{cur}
	s.links = []graph.Link{{ID: "l", Kind: graph.LinkRelated, Source: "obs-1", Target: "obs-2", Confidence: 0.9, Reason: "same topic", JudgedAt: t0}}
	s.addEntity("mcp", graph.Entity{ID: 1, Name: "MCP", Type: graph.TypeTool, Project: "akroa", Mentions: 212})
	s.addEntity("mcp", graph.Entity{ID: 2, Name: "MCP", Type: graph.TypeTool, Project: "mneme", Mentions: 1})
	s.addEntity("go", graph.Entity{ID: 3, Name: "Go", Type: graph.TypeLanguage, Project: "akroa", Mentions: 9})
	s.relations = []graph.Relation{{SourceID: 1, TargetID: 3, Predicate: graph.Associated, MemoryID: "m"}}

	svc := newService(t, s, nil)
	a := mustRecall(t, svc, Request{Question: "mcp"})
	got, _ := json.Marshal(a)
	want := `{"question":"mcp","terms":["mcp"],` +
		`"entities":[{"name":"MCP","type":"tool","mentions":213,"projects":["akroa","mneme"],"associated":[{"name":"Go","type":"language","weight":1}]}],` +
		`"memories":[{"id":"obs-1","ref":4895,"title":"Use MCP","type":"decision","project":"mneme","updated_at":"2026-12-12T08:13:35Z","source":"engram","excerpt":"we use the mcp server",` +
		`"replaces":[{"ref":4046,"title":"Old rule"}],` +
		`"links":[{"kind":"related","ref":4894,"title":"Other","confidence":0.9,"reason":"same topic"}]}],` +
		`"graph":{"memories":7,"ingested_at":"2026-12-12T10:00:00Z"}}`
	if string(got) != want {
		t.Errorf("JSON = %s\nwant   %s", got, want)
	}
}

func TestRecallQueryAndLimit(t *testing.T) {
	tests := []struct {
		name      string
		limit     int
		wantLimit int
	}{
		{"default", 0, DefaultLimit * searchFactor},
		{"negative", -3, DefaultLimit * searchFactor},
		{"given", 2, 2 * searchFactor},
		{"clamped", 500, MaxLimit * searchFactor},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newStore()
			mustRecall(t, newService(t, s, nil), Request{Question: "Decisiones sobre redis y MCP", Project: "p", Limit: tt.limit})
			want := DocumentQuery{
				Prefixes: []string{"decisiones", "redis"}, Words: []string{"decision", "redi", "mcp"},
				Projects: []string{"p"}, Limit: tt.wantLimit,
			}
			if len(s.queries) != 1 || !reflect.DeepEqual(s.queries[0], want) {
				t.Errorf("queries = %+v, want [%+v]", s.queries, want)
			}
		})
	}
}

func TestRecallLimitCapsMemories(t *testing.T) {
	s := newStore()
	for _, id := range []string{"a", "b", "c", "d"} {
		d := doc(id, 1, id, "x", 0)
		s.add(d)
		s.search = append(s.search, d)
	}
	a := mustRecall(t, newService(t, s, nil), Request{Question: "plan", Limit: 3})
	if got := ids(a.Memories); !reflect.DeepEqual(got, []string{"a", "b", "c"}) {
		t.Errorf("memories = %v", got)
	}
}

func TestRecallAnswersWithReplacement(t *testing.T) {
	old := doc("old", 1, "Old", "x", 3*time.Hour)
	old.SupersededBy = "mid"
	mid := doc("mid", 2, "Mid", "x", 2*time.Hour)
	mid.SupersededBy = "new"
	cur := doc("new", 3, "New", "x", time.Hour)
	loopA := doc("la", 4, "LA", "x", 0)
	loopA.SupersededBy = "lb"
	loopB := doc("lb", 5, "LB", "x", 0)
	loopB.SupersededBy = "la"
	orphan := doc("orphan", 6, "Orphan", "x", 0)
	orphan.SupersededBy = "gone"
	self := doc("self", 7, "Self", "x", 0)
	self.SupersededBy = "self"

	tests := []struct {
		name  string
		match []graph.Document
		want  []string
	}{
		{"one step", []graph.Document{mid}, []string{"new"}},
		{"chain of two", []graph.Document{old}, []string{"new"}},
		{"current stays", []graph.Document{cur}, []string{"new"}},
		{"loop answers the match", []graph.Document{loopA}, []string{"la"}},
		{"missing replacement answers the match", []graph.Document{orphan}, []string{"orphan"}},
		{"self loop answers the match", []graph.Document{self}, []string{"self"}},
		{"two matches reach one memory once, best position", []graph.Document{old, orphan, mid, cur}, []string{"new", "orphan"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newStore()
			s.add(old, mid, cur, loopA, loopB, orphan, self)
			s.search = tt.match
			a := mustRecall(t, newService(t, s, nil), Request{Question: "plan"})
			if got := ids(a.Memories); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("memories = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestRecallReplaces(t *testing.T) {
	cur := doc("cur", 10, "Current", "x", 0)
	led := doc("led", 11, "Led", "x", 5*time.Hour)
	led.SupersededBy = "cur"
	mk := func(id string, ref int64, age time.Duration) graph.Document {
		d := doc(id, ref, id, "x", age)
		d.SupersededBy = "cur"
		return d
	}
	r1, r2, r3, r4 := mk("r1", 21, time.Hour), mk("r2", 22, 2*time.Hour), mk("r3", 23, 3*time.Hour), mk("r4", 24, 4*time.Hour)

	s := newStore()
	s.add(cur, led, r1, r2, r3, r4)
	s.search = []graph.Document{led}
	a := mustRecall(t, newService(t, s, nil), Request{Question: "plan"})
	// The matched one first, then the most recent others, at most three.
	want := []Reference{{Ref: 11, Title: "Led"}, {Ref: 21, Title: "r1"}, {Ref: 22, Title: "r2"}}
	if got := a.Memories[0].Replaces; !reflect.DeepEqual(got, want) {
		t.Errorf("replaces = %+v, want %+v", got, want)
	}
}

func TestRecallReplacesOrdersLeadingMatchesByMatchOrder(t *testing.T) {
	cur := doc("cur", 10, "Current", "x", 0)
	a1 := doc("a1", 1, "A1", "x", 9*time.Hour)
	a1.SupersededBy = "cur"
	a2 := doc("a2", 2, "A2", "x", 0)
	a2.SupersededBy = "cur"
	s := newStore()
	s.add(cur, a1, a2)
	s.search = []graph.Document{a1, a2}
	a := mustRecall(t, newService(t, s, nil), Request{Question: "plan"})
	want := []Reference{{Ref: 1, Title: "A1"}, {Ref: 2, Title: "A2"}}
	if got := a.Memories[0].Replaces; !reflect.DeepEqual(got, want) {
		t.Errorf("replaces = %+v, want %+v", got, want)
	}
}

func TestRecallLinks(t *testing.T) {
	m := doc("m", 1, "M", "x", 0)
	s := newStore()
	s.add(m)
	for i, id := range []string{"b", "c", "d", "e"} {
		s.add(doc(id, int64(10+i), strings.ToUpper(id), "x", 0))
		s.links = append(s.links, graph.Link{ID: "l" + id, Kind: graph.LinkRelated, Source: "m", Target: id, Confidence: 0.9 - float64(i)/10})
	}
	s.links = append(s.links,
		graph.Link{ID: "lx", Kind: graph.LinkConflicts, Source: "ghost", Target: "m", Confidence: 1},
		graph.Link{ID: "ls", Kind: graph.LinkSupersedes, Source: "m", Target: "b", Confidence: 1},
		graph.Link{ID: "lk", Kind: graph.LinkConflicts, Source: "e", Target: "m", Confidence: 0.1},
	)
	s.search = []graph.Document{m}
	a := mustRecall(t, newService(t, s, nil), Request{Question: "plan"})
	var got []string
	for _, l := range a.Memories[0].Links {
		got = append(got, string(l.Kind)+":"+l.Title)
	}
	want := []string{"conflicts_with:E", "related:B", "related:C"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("links = %v, want %v", got, want)
	}
}

func TestRecallFillsFromEntities(t *testing.T) {
	hit := doc("hit", 1, "Hit", "x", 10*time.Hour)
	older := doc("older", 2, "Older", "x", 5*time.Hour)
	newer := doc("newer", 3, "Newer", "x", time.Hour)
	newest := doc("newest", 4, "Newest", "x", 0)
	s := newStore()
	s.add(hit, older, newer, newest)
	s.search = []graph.Document{hit}
	s.addEntity("redis", graph.Entity{ID: 1, Name: "Redis", Type: graph.TypeTool, Mentions: 4})
	s.addEntity("go", graph.Entity{ID: 2, Name: "Go", Type: graph.TypeLanguage, Mentions: 2})
	s.evidence[1] = []graph.MemoryRef{newer.MemoryRef, hit.MemoryRef, older.MemoryRef}
	s.evidence[2] = []graph.MemoryRef{newest.MemoryRef, newer.MemoryRef}

	a := mustRecall(t, newService(t, s, nil), Request{Question: "redis go", Limit: 3})
	if got := ids(a.Memories); !reflect.DeepEqual(got, []string{"hit", "newest", "newer"}) {
		t.Errorf("memories = %v, want text match first, then most recent", got)
	}

	s.search = nil
	a = mustRecall(t, newService(t, s, nil), Request{Question: "redis go", Limit: 5})
	if got := ids(a.Memories); !reflect.DeepEqual(got, []string{"newest", "newer", "older", "hit"}) {
		t.Errorf("memories without text matches = %v", got)
	}
}

func TestRecallDoesNotFillWhenFull(t *testing.T) {
	m := doc("m", 1, "M", "x", 0)
	s := newStore()
	s.add(m)
	s.search = []graph.Document{m}
	s.addEntity("redis", graph.Entity{ID: 1, Name: "Redis", Type: graph.TypeTool, Mentions: 4})
	s.evidence[1] = []graph.MemoryRef{doc("z", 9, "Z", "x", 0).MemoryRef}
	if got := ids(mustRecall(t, newService(t, s, nil), Request{Question: "redis", Limit: 1}).Memories); !reflect.DeepEqual(got, []string{"m"}) {
		t.Errorf("memories = %v", got)
	}
}

func TestRecallExcerptUsesTerms(t *testing.T) {
	m := doc("m", 1, "M", strings.Repeat("relleno ", 200)+"Decisión final sobre redis", 0)
	s := newStore()
	s.add(m)
	s.search = []graph.Document{m}
	a := mustRecall(t, newService(t, s, nil), Request{Question: "decisiones"})
	if got := a.Memories[0].Excerpt; got != "…Decisión final sobre redis" {
		t.Errorf("excerpt = %q", got)
	}
}

func TestRecallTimesAreUTCSeconds(t *testing.T) {
	loc := time.FixedZone("x", -5*3600)
	ing := time.Date(2026, 12, 12, 5, 0, 0, 999, loc)
	s := newStore()
	s.stats = []graph.Stats{{Memories: 1, IngestedAt: &ing}}
	m := doc("m", 1, "M", "x", 0)
	m.UpdatedAt = time.Date(2026, 12, 12, 5, 0, 1, 5, loc)
	s.add(m)
	s.search = []graph.Document{m}
	a := mustRecall(t, newService(t, s, nil), Request{Question: "plan"})
	if got := a.Memories[0].UpdatedAt; !got.Equal(time.Date(2026, 12, 12, 10, 0, 1, 0, time.UTC)) || got.Location() != time.UTC || got.Nanosecond() != 0 {
		t.Errorf("updated_at = %v", got)
	}
	if got := *a.Graph.IngestedAt; !got.Equal(time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)) || got.Location() != time.UTC {
		t.Errorf("ingested_at = %v", got)
	}
}

func TestRecallGraphWarningWithoutRun(t *testing.T) {
	s := newStore()
	s.stats = []graph.Stats{{Memories: 0}}
	a := mustRecall(t, newService(t, s, nil), Request{Question: "plan"})
	if a.Graph.IngestedAt != nil || len(a.Warnings) != 1 || !strings.Contains(a.Warnings[0], "no finished ingestion run") {
		t.Errorf("graph = %+v, warnings = %v", a.Graph, a.Warnings)
	}
	got, _ := json.Marshal(a.Graph)
	if string(got) != `{"memories":0}` {
		t.Errorf("graph JSON = %s", got)
	}
}

func TestRecallProjectIsEchoed(t *testing.T) {
	a := mustRecall(t, newService(t, newStore(), nil), Request{Question: "plan", Project: "mneme"})
	if a.Project != "mneme" {
		t.Errorf("project = %q", a.Project)
	}
}

func TestRecallIsDeterministic(t *testing.T) {
	build := func() *fakeStore {
		s := newStore()
		for i, name := range []string{"Alpha", "Beta", "Gamma", "Delta", "Eps", "Zeta", "Eta"} {
			key := strings.ToLower(name)
			for p, proj := range []string{"p3", "p1", "p2"} {
				s.addEntity(key, graph.Entity{ID: int64(i*10 + p + 1), Name: name, Type: graph.TypeConcept, Project: proj, Mentions: 3})
			}
		}
		return s
	}
	q := Request{Question: "alpha beta gamma delta eps zeta eta"}
	first := mustRecall(t, newService(t, build(), nil), q)
	for i := 0; i < 20; i++ {
		if got := mustRecall(t, newService(t, build(), nil), q); !reflect.DeepEqual(got, first) {
			t.Fatalf("run %d differs:\n%+v\n%+v", i, got, first)
		}
	}
	if len(first.Entities) != MaxEntities || first.Entities[0].Name != "Alpha" {
		t.Errorf("entities = %+v", first.Entities)
	}
}

// Freshness.

func TestRecallRefresh(t *testing.T) {
	old := t0.Add(-time.Hour)
	young := t0.Add(-time.Minute)
	tests := []struct {
		name     string
		ingested *time.Time
		req      Request
		refresh  bool
		runErr   error
		wantRuns int
		warning  string
	}{
		{"fresh graph is not refreshed", &young, Request{Refresh: true, MaxAge: 10 * time.Minute}, true, nil, 0, ""},
		{"exactly max age is fresh", &old, Request{Refresh: true, MaxAge: time.Hour}, true, nil, 0, ""},
		{"old graph is refreshed", &old, Request{Refresh: true, MaxAge: 10 * time.Minute}, true, nil, 1, ""},
		{"no run yet is refreshed", nil, Request{Refresh: true, MaxAge: time.Hour}, true, nil, 1, ""},
		{"zero max age refreshes every time", &young, Request{Refresh: true}, true, nil, 1, ""},
		{"refresh not allowed", &old, Request{MaxAge: time.Minute}, true, nil, 0, ""},
		{"no refresher", &old, Request{Refresh: true}, false, nil, 0, ""},
		{"failed refresh is a warning", &old, Request{Refresh: true, MaxAge: time.Minute}, true, errors.New("engram is down"), 1, "could not be refreshed"},
		{"partial refresh says so", &old, Request{Refresh: true, MaxAge: time.Minute}, true, ingest.ErrPartial, 1, "some memories could not be ingested"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newStore()
			s.stats = []graph.Stats{{Memories: 1, IngestedAt: tt.ingested}}
			r := &fakeRefresher{err: tt.runErr}
			var ref Refresher
			if tt.refresh {
				ref = r
			}
			tt.req.Question, tt.req.Project = "plan", "mneme"
			a := mustRecall(t, newService(t, s, ref), tt.req)
			if len(r.runs) != tt.wantRuns {
				t.Fatalf("runs = %d, want %d", len(r.runs), tt.wantRuns)
			}
			if tt.wantRuns == 1 && r.runs[0] != (ingest.Options{Project: "mneme"}) {
				t.Errorf("run options = %+v", r.runs[0])
			}
			var hasMissingRun bool
			for _, w := range a.Warnings {
				hasMissingRun = hasMissingRun || strings.Contains(w, "no finished ingestion run")
			}
			wantWarnings := 0
			if tt.warning != "" {
				wantWarnings++
				if !strings.Contains(strings.Join(a.Warnings, "|"), tt.warning) {
					t.Errorf("warnings = %v, want one containing %q", a.Warnings, tt.warning)
				}
			}
			if tt.ingested == nil && !hasMissingRun {
				t.Errorf("warnings = %v, want the missing-run warning", a.Warnings)
			}
			if tt.ingested == nil {
				wantWarnings++
			}
			if len(a.Warnings) != wantWarnings {
				t.Errorf("warnings = %v, want %d", a.Warnings, wantWarnings)
			}
		})
	}
}

func TestRecallReadsStatsAgainAfterRefresh(t *testing.T) {
	old := t0.Add(-time.Hour)
	s := newStore()
	s.stats = []graph.Stats{{Memories: 1, IngestedAt: &old}, {Memories: 9, IngestedAt: &t0}}
	a := mustRecall(t, newService(t, s, &fakeRefresher{}), Request{Question: "plan", Refresh: true, MaxAge: time.Minute})
	if a.Graph.Memories != 9 || !a.Graph.IngestedAt.Equal(t0) || len(a.Warnings) != 0 {
		t.Errorf("graph = %+v, warnings = %v", a.Graph, a.Warnings)
	}
}

func TestRecallFailedRefreshThatLeavesNoRunWarnsTwice(t *testing.T) {
	s := newStore()
	s.stats = []graph.Stats{{}}
	a := mustRecall(t, newService(t, s, &fakeRefresher{err: errors.New("boom")}), Request{Question: "plan", Refresh: true})
	if len(a.Warnings) != 2 {
		t.Errorf("warnings = %v", a.Warnings)
	}
}

func TestRecallCancelledContextIsAnError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	old := t0.Add(-time.Hour)
	s := newStore()
	s.stats = []graph.Stats{{IngestedAt: &old}}
	r := &fakeRefresher{err: context.Canceled, onRun: cancel}
	_, err := newService(t, s, r).Recall(ctx, Request{Question: "plan", Refresh: true, MaxAge: time.Minute})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v, want context.Canceled", err)
	}
	if len(s.queries) != 0 {
		t.Errorf("searched after cancellation")
	}
}

// Entities.

func TestRecallEntitiesLookups(t *testing.T) {
	s := newStore()
	svc := NewService(s, fakeExtractor{known: []extract.Entity{{Name: "C++", Type: graph.TypeLanguage}, {Name: "src/main.go", Type: graph.TypeFile}}}, nil)
	svc.Now = func() time.Time { return t0 }
	mustRecall(t, svc, Request{Question: "Qué hace C++ en src/main.go con Canción y MCP"})
	has := map[string]bool{}
	for _, k := range s.keys {
		has[k] = true
	}
	for _, k := range []string{"c++", "src/main.go", "hace", "c", "src", "main", "go", "canción", "cancion", "mcp"} {
		if !has[k] {
			t.Errorf("key %q was not looked up; keys = %v", k, s.keys)
		}
	}
	for _, k := range []string{"que", "qué", "con", "en", "y"} {
		if has[k] {
			t.Errorf("stop word %q was looked up", k)
		}
	}
}

func TestRecallEntitiesGroupAcrossProjects(t *testing.T) {
	s := newStore()
	s.addEntity("redis", graph.Entity{ID: 1, Name: "Redis", Type: graph.TypeTool, Project: "b", Mentions: 5})
	s.addEntity("redis", graph.Entity{ID: 2, Name: "redis", Type: graph.TypeTool, Project: "a", Mentions: 9})
	s.addEntity("redis", graph.Entity{ID: 3, Name: "Redis", Type: graph.TypeConcept, Project: "a", Mentions: 1})
	s.addEntity("redis", graph.Entity{ID: 4, Name: "Redis", Type: graph.TypeTool, Project: "c", Mentions: 0})
	s.addEntity("ghost", graph.Entity{ID: 5, Name: "Ghost", Type: graph.TypeTool, Project: "a"})

	a := mustRecall(t, newService(t, s, nil), Request{Question: "redis ghost"})
	want := []Entity{
		{Name: "redis", Type: graph.TypeTool, Mentions: 14, Projects: []string{"a", "b", "c"}},
		{Name: "Redis", Type: graph.TypeConcept, Mentions: 1, Projects: []string{"a"}},
	}
	if !reflect.DeepEqual(a.Entities, want) {
		t.Errorf("entities = %+v\nwant %+v", a.Entities, want)
	}

	a = mustRecall(t, newService(t, s, nil), Request{Question: "redis ghost", Project: "a"})
	want = []Entity{
		{Name: "redis", Type: graph.TypeTool, Mentions: 9},
		{Name: "Redis", Type: graph.TypeConcept, Mentions: 1},
	}
	if !reflect.DeepEqual(a.Entities, want) {
		t.Errorf("entities with project = %+v\nwant %+v", a.Entities, want)
	}
}

func TestRecallEntitiesOrderAndCap(t *testing.T) {
	s := newStore()
	for i, name := range []string{"aa", "bb", "cc", "dd", "ee", "ff"} {
		s.addEntity(name, graph.Entity{ID: int64(i + 1), Name: name, Type: graph.TypeConcept, Mentions: 5})
	}
	s.addEntity("zz", graph.Entity{ID: 9, Name: "zz", Type: graph.TypeConcept, Mentions: 6})
	a := mustRecall(t, newService(t, s, nil), Request{Question: "ff ee dd cc bb aa zz"})
	var names []string
	for _, e := range a.Entities {
		names = append(names, e.Name)
	}
	if want := []string{"zz", "aa", "bb", "cc", "dd"}; !reflect.DeepEqual(names, want) {
		t.Errorf("entities = %v, want %v", names, want)
	}
}

func TestRecallAssociations(t *testing.T) {
	s := newStore()
	s.addEntity("mcp", graph.Entity{ID: 1, Name: "MCP", Type: graph.TypeTool, Project: "a", Mentions: 3})
	s.addEntity("mcp", graph.Entity{ID: 2, Name: "MCP", Type: graph.TypeTool, Project: "b", Mentions: 2})
	nb := []graph.Entity{
		{ID: 10, Name: "Go", Type: graph.TypeLanguage, Project: "a"},
		{ID: 11, Name: "go", Type: graph.TypeLanguage, Project: "b"},
		{ID: 12, Name: "Redis", Type: graph.TypeTool, Project: "a"},
		{ID: 13, Name: "Zed", Type: graph.TypeTool, Project: "a"},
		{ID: 14, Name: "Bun", Type: graph.TypeTool, Project: "a"},
		{ID: 15, Name: "Deno", Type: graph.TypeTool, Project: "a"},
		{ID: 16, Name: "Vite", Type: graph.TypeTool, Project: "a"},
		{ID: 17, Name: "Other", Type: graph.TypeTool, Project: "a"},
	}
	for _, e := range nb {
		s.byID[e.ID] = e
	}
	rel := func(src, dst int64, pred, mem string) graph.Relation {
		return graph.Relation{SourceID: src, TargetID: dst, Predicate: pred, MemoryID: mem}
	}
	s.relations = []graph.Relation{
		rel(1, 10, graph.Associated, "m1"), rel(1, 10, graph.Associated, "m2"),
		rel(11, 2, graph.Associated, "m3"),
		rel(1, 12, graph.Associated, "m1"), rel(1, 12, graph.Associated, "m2"),
		rel(1, 13, graph.Associated, "m1"), rel(2, 14, graph.Associated, "m1"),
		rel(1, 15, graph.Associated, "m1"), rel(1, 16, graph.Associated, "m1"),
		rel(1, 17, "usa", "m1"),            // not an association
		rel(1, 2, graph.Associated, "x"),   // inside the group
		rel(1, 99, graph.Associated, "m1"), // unknown entity
	}
	a := mustRecall(t, newService(t, s, nil), Request{Question: "mcp"})
	want := []Associate{
		{Name: "Go", Type: graph.TypeLanguage, Weight: 3},
		{Name: "Redis", Type: graph.TypeTool, Weight: 2},
		{Name: "Bun", Type: graph.TypeTool, Weight: 1},
		{Name: "Deno", Type: graph.TypeTool, Weight: 1},
		{Name: "Vite", Type: graph.TypeTool, Weight: 1},
	}
	if got := a.Entities[0].Associated; !reflect.DeepEqual(got, want) {
		t.Errorf("associated = %+v\nwant %+v", got, want)
	}
}
