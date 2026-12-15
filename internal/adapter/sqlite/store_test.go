package sqlite

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Edcko/Mneme/v2/internal/graph"
	"github.com/Edcko/Mneme/v2/internal/ingest"
)

var ctx = context.Background()

func open(t *testing.T) (*Store, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "mneme.db")
	s, err := Open(path)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { s.Close() })
	return s, path
}

func at(min int) time.Time {
	return time.Date(2026, 1, 1, 10, min, 0, 0, time.UTC)
}

func mem(id string, ref int64, project string, min int) ingest.Memory {
	return ingest.Memory{ID: id, Ref: ref, Project: project, Title: "title " + id, UpdatedAt: at(min)}
}

func ent(t graph.EntityType, name, summary string) ingest.DerivedEntity {
	return ingest.DerivedEntity{
		EntityKey: ingest.EntityKey{Type: t, Key: graph.CanonicalName(t, name)},
		Name:      name,
		Summary:   summary,
	}
}

func rel(src ingest.DerivedEntity, pred string, dst ingest.DerivedEntity) ingest.DerivedRelation {
	return ingest.DerivedRelation{Source: src.EntityKey, Predicate: pred, Target: dst.EntityKey}
}

func derived(es []ingest.DerivedEntity, rs ...ingest.DerivedRelation) ingest.Derived {
	return ingest.Derived{Entities: es, Relations: rs}
}

func mustApply(t *testing.T, s *Store, m ingest.Memory, fp string, d ingest.Derived) ingest.Applied {
	t.Helper()
	a, err := s.Apply(ctx, m, fp, d)
	if err != nil {
		t.Fatalf("Apply(%s): %v", m.ID, err)
	}
	return a
}

func find(t *testing.T, s *Store, f graph.EntityType, text string) []graph.Entity {
	t.Helper()
	out, err := s.FindEntities(ctx, queryFilter(text, f))
	if err != nil {
		t.Fatalf("FindEntities(%q): %v", text, err)
	}
	return out
}

func names(es []graph.Entity) string {
	var n []string
	for _, e := range es {
		n = append(n, e.Name)
	}
	return strings.Join(n, ",")
}

func relsOf(t *testing.T, s *Store, ids []int64, inv bool) []graph.Relation {
	t.Helper()
	r, err := s.RelationsOf(ctx, ids, inv)
	if err != nil {
		t.Fatalf("RelationsOf: %v", err)
	}
	return r
}

func idOf(t *testing.T, s *Store, project string, e ingest.DerivedEntity) int64 {
	t.Helper()
	es, err := s.EntitiesByKey(ctx, project, e.Key)
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range es {
		if x.Type == e.Type {
			return x.ID
		}
	}
	t.Fatalf("entity %s not found", e.Name)
	return 0
}

var (
	react = ent(graph.TypeTool, "React.js", "ui library")
	vite  = ent(graph.TypeTool, "Vite", "")
	ts    = ent(graph.TypeLanguage, "TypeScript", "")
)

// Rule 1, 2, 3: atomic upsert, first name kept, summary replaced only when non-empty, mentions replaced.
func TestApplyUpsertsEntitiesAndMentions(t *testing.T) {
	s, _ := open(t)
	m := mem("a", 1, "p", 0)
	mustApply(t, s, m, "f1", derived([]ingest.DerivedEntity{react, vite}))

	r2 := react
	r2.Name = "Renamed"
	r2.Summary = ""
	m2 := mem("b", 2, "p", 1)
	mustApply(t, s, m2, "f2", derived([]ingest.DerivedEntity{r2}))

	got, _ := s.EntitiesByKey(ctx, "p", react.Key)
	if len(got) != 1 || got[0].Name != "React.js" || got[0].Summary != "ui library" || got[0].Mentions != 2 {
		t.Fatalf("react = %+v", got)
	}
	r2.Summary = "new summary"
	mustApply(t, s, mem("b", 2, "p", 2), "f3", derived([]ingest.DerivedEntity{r2}))
	got, _ = s.EntitiesByKey(ctx, "p", react.Key)
	if got[0].Summary != "new summary" || got[0].Name != "React.js" || got[0].Mentions != 2 {
		t.Fatalf("after summary update = %+v", got)
	}
	// memory b no longer mentions react after being rewritten without it.
	mustApply(t, s, mem("b", 2, "p", 3), "f4", derived([]ingest.DerivedEntity{vite}))
	got, _ = s.EntitiesByKey(ctx, "p", react.Key)
	if got[0].Mentions != 1 {
		t.Fatalf("react mentions = %d, want 1", got[0].Mentions)
	}
	ev, err := s.Evidence(ctx, got[0].ID, 10)
	if err != nil || len(ev) != 1 || ev[0].ID != "a" || ev[0].Ref != 1 || ev[0].Title != "title a" || ev[0].Project != "p" || !ev[0].UpdatedAt.Equal(at(0)) {
		t.Fatalf("evidence = %+v, %v", ev, err)
	}
}

// Rule 2: the key is stored as given.
func TestApplyStoresKeyAsGiven(t *testing.T) {
	s, _ := open(t)
	e := ingest.DerivedEntity{EntityKey: ingest.EntityKey{Type: graph.TypeConcept, Key: "Custom-Key"}, Name: "X"}
	mustApply(t, s, mem("a", 1, "p", 0), "f", derived([]ingest.DerivedEntity{e}))
	got, _ := s.EntitiesByKey(ctx, "p", "Custom-Key")
	if len(got) != 1 {
		t.Fatalf("got %+v", got)
	}
}

// Rules 4 and 6: reconciliation.
func TestApplyReconcilesRelations(t *testing.T) {
	s, _ := open(t)
	es := []ingest.DerivedEntity{react, vite, ts}
	a := mustApply(t, s, mem("a", 1, "p", 0), "f1", derived(es, rel(react, "uses", vite), rel(react, "uses", ts)))
	if a.Unchanged || a.RelationsAdded != 2 || a.RelationsInvalidated != 0 {
		t.Fatalf("first apply = %+v", a)
	}
	rid := idOf(t, s, "p", react)
	before := relsOf(t, s, []int64{rid}, false)
	if len(before) != 2 {
		t.Fatalf("before = %+v", before)
	}
	var kept graph.Relation
	for _, r := range before {
		if r.TargetName == "Vite" {
			kept = r
		}
	}

	// Revision 2 keeps react->vite, drops react->ts.
	a = mustApply(t, s, mem("a", 1, "p", 5), "f2", derived(es, rel(react, "uses", vite)))
	if a.RelationsAdded != 0 || a.RelationsInvalidated != 1 {
		t.Fatalf("second apply = %+v", a)
	}
	active := relsOf(t, s, []int64{rid}, false)
	if len(active) != 1 || active[0].ID != kept.ID || !active[0].ValidFrom.Equal(at(0)) || active[0].InvalidAt != nil {
		t.Fatalf("active = %+v, kept = %+v", active, kept)
	}
	all := relsOf(t, s, []int64{rid}, true)
	if len(all) != 2 {
		t.Fatalf("all = %+v", all)
	}
	for _, r := range all {
		if r.TargetName == "TypeScript" && (r.InvalidAt == nil || !r.InvalidAt.Equal(at(5)) || r.SourceName != "React.js" || r.MemoryID != "a" || r.Predicate != "uses") {
			t.Fatalf("invalidated = %+v", r)
		}
	}

	// Revision 3 asserts react->ts again: new active row, old one stays.
	a = mustApply(t, s, mem("a", 1, "p", 9), "f3", derived(es, rel(react, "uses", vite), rel(react, "uses", ts)))
	if a.RelationsAdded != 1 || a.RelationsInvalidated != 0 {
		t.Fatalf("third apply = %+v", a)
	}
	all = relsOf(t, s, []int64{rid}, true)
	if len(all) != 3 {
		t.Fatalf("all = %+v", all)
	}
	if all[0].TargetName != "TypeScript" || all[0].InvalidAt != nil || !all[0].ValidFrom.Equal(at(9)) {
		t.Fatalf("newest first expected, got %+v", all)
	}
}

// Rule 5.
func TestApplyIsIdempotent(t *testing.T) {
	s, _ := open(t)
	d := derived([]ingest.DerivedEntity{react, vite}, rel(react, "uses", vite))
	mustApply(t, s, mem("a", 1, "p", 0), "f1", d)
	a := mustApply(t, s, mem("a", 1, "p", 7), "f1", derived(nil))
	if !a.Unchanged || a.RelationsAdded != 0 || a.RelationsInvalidated != 0 {
		t.Fatalf("applied = %+v", a)
	}
	if st, _ := s.Stats(ctx, ""); st.Entities != 2 || st.ActiveRelations != 1 || st.RetiredRelations != 0 {
		t.Fatalf("stats = %+v", st)
	}
}

// Rule 7.
func TestRetire(t *testing.T) {
	s, _ := open(t)
	d := derived([]ingest.DerivedEntity{react, vite}, rel(react, "uses", vite))
	mustApply(t, s, mem("a", 1, "p", 0), "f1", d)
	rid := idOf(t, s, "p", react)

	a, err := s.Retire(ctx, "a", at(30))
	if err != nil || a.RelationsInvalidated != 1 || a.Unchanged || a.RelationsAdded != 0 {
		t.Fatalf("retire = %+v, %v", a, err)
	}
	rs := relsOf(t, s, []int64{rid}, true)
	if len(rs) != 1 || rs[0].InvalidAt == nil || !rs[0].InvalidAt.Equal(at(30)) {
		t.Fatalf("rels = %+v", rs)
	}
	if es, _ := s.EntitiesByKey(ctx, "p", react.Key); len(es) != 0 {
		t.Fatalf("react still live: %+v", es)
	}
	if e, err := s.Entity(ctx, rid); err != nil || e.Mentions != 0 {
		t.Fatalf("entity = %+v, %v", e, err)
	}
	if fps, _ := s.Fingerprints(ctx, ""); len(fps) != 0 {
		t.Fatalf("fingerprints = %v", fps)
	}
	if st, _ := s.Stats(ctx, ""); st.Memories != 0 || st.Entities != 0 || st.RetiredRelations != 1 {
		t.Fatalf("stats = %+v", st)
	}
	// Unknown memory and a second retire change nothing.
	for _, id := range []string{"nope", "a"} {
		a, err = s.Retire(ctx, id, at(40))
		if err != nil || a != (ingest.Applied{}) {
			t.Fatalf("retire %s = %+v, %v", id, a, err)
		}
	}
	rs = relsOf(t, s, []int64{rid}, true)
	if !rs[0].InvalidAt.Equal(at(30)) {
		t.Fatalf("invalid_at moved: %+v", rs[0])
	}
}

// Rules 8 and 9.
func TestFingerprintsAndProjects(t *testing.T) {
	s, _ := open(t)
	mustApply(t, s, mem("a", 1, "p1", 0), "fa", derived([]ingest.DerivedEntity{react}))
	mustApply(t, s, mem("b", 2, "p2", 0), "fb", derived([]ingest.DerivedEntity{react}))
	if fps, _ := s.Fingerprints(ctx, "p1"); len(fps) != 1 || fps["a"] != "fa" {
		t.Fatalf("p1 = %v", fps)
	}
	if fps, _ := s.Fingerprints(ctx, ""); len(fps) != 2 || fps["b"] != "fb" {
		t.Fatalf("all = %v", fps)
	}
	if es, _ := s.EntitiesByKey(ctx, "", react.Key); len(es) != 2 {
		t.Fatalf("two projects must give two entities: %+v", es)
	}
	if es, _ := s.EntitiesByKey(ctx, "p1", react.Key); len(es) != 1 || es[0].Project != "p1" {
		t.Fatalf("p1 = %+v", es)
	}
}

// Rules 10 and 12.
func TestEntityLookups(t *testing.T) {
	s, _ := open(t)
	mustApply(t, s, mem("a", 1, "p", 0), "f", derived([]ingest.DerivedEntity{react}))
	id := idOf(t, s, "p", react)
	e, err := s.Entity(ctx, id)
	if err != nil || e.Name != "React.js" || e.Type != graph.TypeTool || e.Summary != "ui library" || e.Project != "p" || e.Mentions != 1 {
		t.Fatalf("entity = %+v, %v", e, err)
	}
	if _, err := s.Entity(ctx, 9999); !errors.Is(err, graph.ErrNotFound) {
		t.Fatalf("err = %v", err)
	}
	if es, err := s.EntitiesByID(ctx, nil); err != nil || len(es) != 0 {
		t.Fatalf("empty = %+v, %v", es, err)
	}
	if es, err := s.EntitiesByID(ctx, []int64{id, 9999}); err != nil || len(es) != 1 {
		t.Fatalf("byID = %+v, %v", es, err)
	}
	s.Retire(ctx, "a", at(1))
	if es, _ := s.EntitiesByID(ctx, []int64{id}); len(es) != 1 || es[0].Mentions != 0 {
		t.Fatalf("history entity = %+v", es)
	}
	if es, _ := s.EntitiesByKey(ctx, "p", react.Key); len(es) != 0 {
		t.Fatalf("not live: %+v", es)
	}
	// Any type with the same key.
	c := ent(graph.TypeConcept, "vite", "")
	mustApply(t, s, mem("b", 2, "p", 0), "f", derived([]ingest.DerivedEntity{vite, c}))
	if es, _ := s.EntitiesByKey(ctx, "p", "vite"); len(es) != 2 {
		t.Fatalf("by key = %+v", es)
	}
}

// Rule 11.
func TestFindEntities(t *testing.T) {
	s, _ := open(t)
	cache := ent(graph.TypeConcept, "Caching", "cache layer")
	mustApply(t, s, mem("a", 1, "p", 0), "f", derived([]ingest.DerivedEntity{react, vite, cache, ts}))
	mustApply(t, s, mem("b", 2, "p", 1), "f", derived([]ingest.DerivedEntity{vite}))
	mustApply(t, s, mem("c", 3, "q", 1), "f", derived([]ingest.DerivedEntity{ent(graph.TypeTool, "Vim", "")}))

	cases := []struct {
		text string
		want string
	}{
		{"reac", "React.js"},
		{"reactjs", "React.js"},
		{"React.js", "React.js"},
		{"cache", "Caching"},
		{"ui", "React.js"},
		{"nothing-here", ""},
		{`"`, ""},
		{`-`, ""},
		{`:`, ""},
		{`*`, ""},
		{`(`, ""},
		{`)`, ""},
		{`AND`, ""},
		{`react AND "vite" -x:(y*)`, ""},
		{`NEAR(`, ""},
	}
	for _, c := range cases {
		got := names(find(t, s, "", c.text))
		if got != c.want {
			t.Errorf("text %q = %q, want %q", c.text, got, c.want)
		}
	}
	if got := names(find(t, s, "", "")); got != "Vite,Caching,React.js,TypeScript,Vim" {
		t.Errorf("order = %q", got)
	}
	if got := names(find(t, s, graph.TypeTool, "")); got != "Vite,React.js,Vim" {
		t.Errorf("type filter = %q", got)
	}
	got, err := s.FindEntities(ctx, queryFilterProject("q", 10))
	if err != nil || names(got) != "Vim" {
		t.Errorf("project filter = %q, %v", names(got), err)
	}
	got, _ = s.FindEntities(ctx, queryFilterLimit(2))
	if len(got) != 2 {
		t.Errorf("limit = %d", len(got))
	}
}

// Rule 13.
func TestRelationsOf(t *testing.T) {
	s, _ := open(t)
	es := []ingest.DerivedEntity{react, vite, ts}
	mustApply(t, s, mem("a", 1, "p", 0), "f", derived(es, rel(react, "uses", vite)))
	mustApply(t, s, mem("b", 2, "p", 5), "f", derived(es, rel(ts, "tests", react), rel(ts, "uses", vite)))
	mustApply(t, s, mem("b", 2, "p", 6), "g", derived(es, rel(ts, "tests", react)))
	rid, vid := idOf(t, s, "p", react), idOf(t, s, "p", vite)

	if r := relsOf(t, s, nil, true); len(r) != 0 {
		t.Fatalf("empty = %+v", r)
	}
	r := relsOf(t, s, []int64{rid}, false)
	if len(r) != 2 || r[0].Predicate != "tests" || r[0].SourceName != "TypeScript" || r[0].TargetName != "React.js" || r[1].Predicate != "uses" {
		t.Fatalf("react active = %+v", r)
	}
	r = relsOf(t, s, []int64{vid}, true)
	if len(r) != 2 || r[0].MemoryID != "b" || r[0].InvalidAt == nil || r[1].MemoryID != "a" {
		t.Fatalf("vite all = %+v", r)
	}
	r = relsOf(t, s, []int64{vid}, false)
	if len(r) != 1 || r[0].MemoryID != "a" {
		t.Fatalf("vite active = %+v", r)
	}
	ids := make([]int64, 0, 500)
	for i := int64(1000); i < 1500; i++ {
		ids = append(ids, i)
	}
	ids = append(ids, rid)
	if r := relsOf(t, s, ids, true); len(r) != 2 {
		t.Fatalf("many ids = %+v", r)
	}
}

// Rules 14, 15, 16.
func TestEvidenceEdgesStats(t *testing.T) {
	s, _ := open(t)
	es := []ingest.DerivedEntity{react, vite}
	mustApply(t, s, mem("a", 1, "p", 0), "f", derived(es, rel(react, "uses", vite)))
	mustApply(t, s, mem("b", 2, "p", 9), "f", derived(es))
	mustApply(t, s, mem("c", 3, "p", 4), "f", derived(es))
	mustApply(t, s, mem("d", 4, "q", 4), "f", derived([]ingest.DerivedEntity{ts, vite}, rel(ts, "uses", vite)))
	mustApply(t, s, mem("d", 4, "q", 5), "g", derived([]ingest.DerivedEntity{ts, vite}))
	rid := idOf(t, s, "p", react)

	ev, err := s.Evidence(ctx, rid, 2)
	if err != nil || len(ev) != 2 || ev[0].ID != "b" || ev[1].ID != "c" {
		t.Fatalf("evidence = %+v, %v", ev, err)
	}
	if ev, _ = s.Evidence(ctx, rid, 10); len(ev) != 3 {
		t.Fatalf("evidence = %+v", ev)
	}

	if e, err := s.ActiveEdges(ctx, "p"); err != nil || len(e) != 1 || e[0].Source != rid || e[0].Target != idOf(t, s, "p", vite) {
		t.Fatalf("edges p = %+v, %v", e, err)
	}
	if e, _ := s.ActiveEdges(ctx, "q"); len(e) != 0 {
		t.Fatalf("edges q = %+v", e)
	}
	if e, _ := s.ActiveEdges(ctx, ""); len(e) != 1 {
		t.Fatalf("edges all = %+v", e)
	}

	st, err := s.Stats(ctx, "p")
	if err != nil || st != (graph.Stats{Entities: 2, ActiveRelations: 1, RetiredRelations: 0, Memories: 3}) {
		t.Fatalf("stats p = %+v, %v", st, err)
	}
	st, _ = s.Stats(ctx, "q")
	if st != (graph.Stats{Entities: 2, ActiveRelations: 0, RetiredRelations: 1, Memories: 1}) {
		t.Fatalf("stats q = %+v", st)
	}
	st, _ = s.Stats(ctx, "")
	if st != (graph.Stats{Entities: 4, ActiveRelations: 1, RetiredRelations: 1, Memories: 4}) {
		t.Fatalf("stats all = %+v", st)
	}
}

// Rule 17.
func TestPersistsAcrossReopen(t *testing.T) {
	s, path := open(t)
	d := derived([]ingest.DerivedEntity{react, vite}, rel(react, "uses", vite))
	mustApply(t, s, mem("a", 1, "p", 0), "f1", d)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		s2, err := Open(path)
		if err != nil {
			t.Fatalf("reopen: %v", err)
		}
		st, _ := s2.Stats(ctx, "")
		if st != (graph.Stats{Entities: 2, ActiveRelations: 1, Memories: 1}) {
			t.Fatalf("stats = %+v", st)
		}
		if a := mustApply(t, s2, mem("a", 1, "p", 0), "f1", d); !a.Unchanged {
			t.Fatalf("applied = %+v", a)
		}
		if got := find(t, s2, "", "reac"); len(got) != 1 {
			t.Fatalf("fts after reopen = %+v", got)
		}
		s2.Close()
	}
}

// Rule 18.
func TestConcurrentApplyAcrossHandles(t *testing.T) {
	_, path := open(t)
	var stores []*Store
	for i := 0; i < 2; i++ {
		s, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer s.Close()
		stores = append(stores, s)
	}
	es := []ingest.DerivedEntity{react, vite}
	var wg sync.WaitGroup
	errs := make(chan error, 40)
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			// Ten distinct memories, each applied by four goroutines at once.
			id := fmt.Sprintf("m%d", i%10)
			_, err := stores[i%2].Apply(ctx, mem(id, int64(i%10), "p", i%10), "fp", derived(es, rel(react, "uses", vite)))
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent apply: %v", err)
		}
	}
	st, _ := stores[0].Stats(ctx, "")
	if st.Entities != 2 || st.ActiveRelations != 10 || st.Memories != 10 {
		t.Fatalf("stats = %+v", st)
	}
	if got := find(t, stores[1], "", ""); len(got) != 2 || got[0].Mentions != 10 {
		t.Fatalf("entities = %+v", got)
	}
}

// Rule 19 and API contract: Open does not create parent directories and
// honors a cancelled context.
func TestOpenAndContext(t *testing.T) {
	if _, err := Open(filepath.Join(t.TempDir(), "missing", "x.db")); err == nil {
		t.Fatal("Open must not create parent directories")
	}
	s, _ := open(t)
	c, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.Stats(c, ""); err == nil {
		t.Fatal("Stats must honor ctx")
	}
	if _, err := s.Apply(c, mem("a", 1, "p", 0), "f", derived(nil)); err == nil {
		t.Fatal("Apply must honor ctx")
	}
}

// Several programs can start on a new database at the same moment, for example
// two agent sessions that each launch the MCP server. All of them must open
// it: creating the schema waits for the others instead of failing.
func TestOpeningANewDatabaseFromSeveralHandlesAtOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new.db")
	const handles = 16

	var wg sync.WaitGroup
	errs := make(chan error, handles)
	start := make(chan struct{})
	for i := 0; i < handles; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			s, err := Open(path)
			if err != nil {
				errs <- err
				return
			}
			errs <- s.Close()
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("open: %v", err)
		}
	}
}
