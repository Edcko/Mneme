package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Edcko/Mneme/v2/internal/graph"
	"github.com/Edcko/Mneme/v2/internal/ingest"
	"github.com/Edcko/Mneme/v2/internal/recall"
)

// note builds a memory with text.
func note(id string, ref int64, project, typ, title, content string, min int) ingest.Memory {
	return ingest.Memory{ID: id, Ref: ref, Project: project, Type: typ, Title: title, Content: content, UpdatedAt: at(min)}
}

func mustSupersede(t *testing.T, s *Store, m ingest.Memory, fp string, when time.Time) ingest.Applied {
	t.Helper()
	a, err := s.Supersede(ctx, m, fp, when)
	if err != nil {
		t.Fatalf("Supersede(%s): %v", m.ID, err)
	}
	return a
}

func search(t *testing.T, s *Store, q recall.DocumentQuery) []graph.Document {
	t.Helper()
	if q.Limit == 0 {
		q.Limit = 50
	}
	out, err := s.SearchDocuments(ctx, q)
	if err != nil {
		t.Fatalf("SearchDocuments(%+v): %v", q, err)
	}
	if out == nil {
		t.Fatalf("SearchDocuments(%+v) returned nil", q)
	}
	return out
}

func docIDs(ds []graph.Document) string {
	var ids []string
	for _, d := range ds {
		ids = append(ids, d.ID)
	}
	return strings.Join(ids, ",")
}

func TestApplyStoresTheRecordAndItsText(t *testing.T) {
	s, _ := open(t)
	m := note("a", 7, "p", "decision", "Use journal", "We chose WAL mode.\nSecond line.", 3)
	mustApply(t, s, m, "f1", derived([]ingest.DerivedEntity{react}))

	got, err := s.Documents(ctx, []string{"a", "unknown"})
	if err != nil {
		t.Fatal(err)
	}
	want := []graph.Document{{
		MemoryRef: graph.MemoryRef{ID: "a", Ref: 7, Title: "Use journal", Type: "decision", Project: "p", UpdatedAt: at(3)},
		Content:   "We chose WAL mode.\nSecond line.",
		Source:    graph.SourceEngram,
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Documents = %+v, want %+v", got, want)
	}
	if got := search(t, s, recall.DocumentQuery{Words: []string{"wal"}}); docIDs(got) != "a" {
		t.Fatalf("search = %s", docIDs(got))
	}
	if got, _ := s.Documents(ctx, nil); got == nil || len(got) != 0 {
		t.Fatalf("Documents(nil) = %#v", got)
	}

	// Applying again with new text replaces the text in the index.
	m.Content = "Now it says journal."
	mustApply(t, s, m, "f2", derived([]ingest.DerivedEntity{react}))
	if got := search(t, s, recall.DocumentQuery{Words: []string{"wal"}}); len(got) != 0 {
		t.Fatalf("old text still found: %s", docIDs(got))
	}
	if got := search(t, s, recall.DocumentQuery{Words: []string{"journal"}}); docIDs(got) != "a" {
		t.Fatalf("new text not found: %s", docIDs(got))
	}
}

func TestSupersede(t *testing.T) {
	s, _ := open(t)
	d := derived([]ingest.DerivedEntity{react, vite}, rel(react, "uses", vite))
	old := note("old", 1, "p", "decision", "Old plan", "We use Webpack here.", 0)
	other := note("other", 2, "p", "note", "Other", "Vite only.", 1)
	mustApply(t, s, old, "f-old", d)
	mustApply(t, s, other, "f-other", derived([]ingest.DerivedEntity{vite}))

	old.SupersededBy = "new"
	a := mustSupersede(t, s, old, "s1", at(9))
	if a.Unchanged || a.RelationsInvalidated != 1 {
		t.Fatalf("applied = %+v", a)
	}

	// Relations invalidated at the given time; React lost its only mention.
	rs := relsOf(t, s, []int64{idOf(t, s, "p", vite)}, true)
	if len(rs) != 1 || rs[0].InvalidAt == nil || !rs[0].InvalidAt.Equal(at(9)) {
		t.Fatalf("relations = %+v", rs)
	}
	if got, _ := s.EntitiesByKey(ctx, "p", react.Key); len(got) != 0 {
		t.Fatalf("react must not be live: %+v", got)
	}
	if got := find(t, s, graph.TypeTool, ""); names(got) != "Vite" || got[0].Mentions != 1 {
		t.Fatalf("live entities = %+v", got)
	}

	// The text stays searchable and the record says who replaced it.
	got := search(t, s, recall.DocumentQuery{Words: []string{"webpack"}})
	if len(got) != 1 || got[0].ID != "old" || got[0].SupersededBy != "new" || got[0].Content != "We use Webpack here." {
		t.Fatalf("search = %+v", got)
	}
	st, _ := s.Stats(ctx, "")
	if st.Memories != 2 || st.Entities != 1 || st.ActiveRelations != 0 || st.RetiredRelations != 1 {
		t.Fatalf("stats = %+v", st)
	}
	fp, _ := s.Fingerprints(ctx, "")
	if fp["old"] != "s1" {
		t.Fatalf("fingerprints = %+v", fp)
	}
	if ev, _ := s.Evidence(ctx, idOf(t, s, "p", vite), 10); len(ev) != 1 || ev[0].ID != "other" || ev[0].Type != "note" {
		t.Fatalf("evidence = %+v", ev)
	}

	// Idempotent, and it changes nothing the second time.
	if a := mustSupersede(t, s, old, "s1", at(20)); !a.Unchanged {
		t.Fatalf("second supersede = %+v", a)
	}
	if rs := relsOf(t, s, []int64{idOf(t, s, "p", vite)}, true); !rs[0].InvalidAt.Equal(at(9)) {
		t.Fatalf("invalidation moved: %+v", rs)
	}
	if reps, _ := s.Replaced(ctx, []string{"new"}); len(reps) != 1 || reps[0].ID != "old" {
		t.Fatalf("replaced = %+v", reps)
	}

	// Applied again, the memory is current and contributes facts again.
	old.SupersededBy = ""
	if a := mustApply(t, s, old, "f-old-2", d); a.Unchanged || a.RelationsAdded != 1 {
		t.Fatalf("apply after supersede = %+v", a)
	}
	docs, _ := s.Documents(ctx, []string{"old"})
	if len(docs) != 1 || docs[0].SupersededBy != "" {
		t.Fatalf("documents = %+v", docs)
	}
	if got := find(t, s, graph.TypeTool, ""); len(got) != 2 {
		t.Fatalf("live entities = %+v", got)
	}
	if rs := relsOf(t, s, []int64{idOf(t, s, "p", vite)}, false); len(rs) != 1 {
		t.Fatalf("active relations = %+v", rs)
	}
	if reps, _ := s.Replaced(ctx, []string{"new"}); len(reps) != 0 {
		t.Fatalf("replaced = %+v", reps)
	}
}

func TestSupersedeNeedsAReplacement(t *testing.T) {
	s, _ := open(t)
	if _, err := s.Supersede(ctx, note("a", 1, "p", "", "t", "c", 0), "f", at(1)); err == nil {
		t.Fatal("Supersede without SupersededBy must fail")
	}
	if st, _ := s.Stats(ctx, ""); st.Memories != 0 {
		t.Fatalf("stats = %+v", st)
	}
}

func TestSupersedeStoresAMemoryNeverSeenBefore(t *testing.T) {
	s, _ := open(t)
	m := note("old", 1, "p", "bugfix", "Fix", "Some fix text", 0)
	m.SupersededBy = "new"
	if a := mustSupersede(t, s, m, "s", at(5)); a.Unchanged || a.RelationsInvalidated != 0 {
		t.Fatalf("applied = %+v", a)
	}
	if got := search(t, s, recall.DocumentQuery{Prefixes: []string{"fi"}}); docIDs(got) != "old" {
		t.Fatalf("search = %s", docIDs(got))
	}
}

func TestRetireRemovesTheRecordAndItsText(t *testing.T) {
	s, _ := open(t)
	d := derived([]ingest.DerivedEntity{react, vite}, rel(react, "uses", vite))
	m := note("a", 1, "p", "decision", "Gone soon", "unique zanzibar text", 0)
	mustApply(t, s, m, "f", d)
	if got := search(t, s, recall.DocumentQuery{Words: []string{"zanzibar"}}); len(got) != 1 {
		t.Fatalf("before: %s", docIDs(got))
	}
	vid := idOf(t, s, "p", vite)
	a, err := s.Retire(ctx, "a", at(8))
	if err != nil || a.RelationsInvalidated != 1 {
		t.Fatalf("Retire = %+v, %v", a, err)
	}
	if got := search(t, s, recall.DocumentQuery{Words: []string{"zanzibar"}, Prefixes: []string{"gon"}}); len(got) != 0 {
		t.Fatalf("after: %s", docIDs(got))
	}
	if docs, _ := s.Documents(ctx, []string{"a"}); len(docs) != 0 {
		t.Fatalf("documents = %+v", docs)
	}
	if fp, _ := s.Fingerprints(ctx, ""); len(fp) != 0 {
		t.Fatalf("fingerprints = %+v", fp)
	}
	// The relations stay as history.
	if rs := relsOf(t, s, []int64{vid}, true); len(rs) != 1 || rs[0].InvalidAt == nil {
		t.Fatalf("relations = %+v", rs)
	}
	// Retiring a superseded memory removes its text too.
	m.SupersededBy = "x"
	mustSupersede(t, s, m, "s", at(9))
	if _, err := s.Retire(ctx, "a", at(10)); err != nil {
		t.Fatal(err)
	}
	if got := search(t, s, recall.DocumentQuery{Words: []string{"zanzibar"}}); len(got) != 0 {
		t.Fatalf("superseded text survived retire: %s", docIDs(got))
	}
}

func TestReplacedAndLinksOf(t *testing.T) {
	s, _ := open(t)
	for _, id := range []string{"n1", "n2", "o1", "o2", "o3"} {
		m := note(id, 1, "p", "", "t "+id, "c", 0)
		if strings.HasPrefix(id, "o") {
			m.SupersededBy = map[string]string{"o1": "n1", "o2": "n1", "o3": "n2"}[id]
			mustSupersede(t, s, m, "s", at(1))
		} else {
			mustApply(t, s, m, "f", derived(nil))
		}
	}
	got, err := s.Replaced(ctx, []string{"n1", "nobody"})
	if err != nil {
		t.Fatal(err)
	}
	if ids := docIDs(got); ids != "o1,o2" {
		t.Fatalf("Replaced(n1) = %s", ids)
	}
	if got, _ := s.Replaced(ctx, []string{"n1", "n2"}); len(got) != 3 {
		t.Fatalf("Replaced(n1, n2) = %s", docIDs(got))
	}
	if got, _ := s.Replaced(ctx, []string{""}); len(got) != 0 {
		t.Fatalf("Replaced(empty id) = %s", docIDs(got))
	}
	if got, _ := s.Replaced(ctx, nil); got == nil || len(got) != 0 {
		t.Fatalf("Replaced(nil) = %#v", got)
	}

	links := []graph.Link{
		{ID: "l1", Kind: graph.LinkRelated, Source: "n1", Target: "n2", Project: "p", Confidence: 0.9, Reason: "r", JudgedAt: at(4)},
		{ID: "l2", Kind: graph.LinkConflicts, Source: "o1", Target: "n1", Project: "p", Confidence: 0.5, JudgedAt: at(5)},
		{ID: "l3", Kind: graph.LinkScoped, Source: "o2", Target: "o3", Project: "p", Confidence: 0.1, JudgedAt: at(6)},
	}
	if _, err := s.SetLinks(ctx, "", links); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		ids  []string
		want []graph.Link
	}{
		{"both ends, each link once", []string{"n1", "n2"}, links[:2]},
		{"as target", []string{"o1"}, links[1:2]},
		{"none", []string{"zzz"}, []graph.Link{}},
		{"empty", nil, []graph.Link{}},
		{"all", []string{"n1", "o2"}, links},
	}
	for _, tc := range tests {
		got, err := s.LinksOf(ctx, tc.ids)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		sort.Slice(got, func(i, j int) bool { return got[i].ID < got[j].ID })
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: LinksOf = %+v, want %+v", tc.name, got, tc.want)
		}
	}
}

func TestSetLinks(t *testing.T) {
	s, _ := open(t)
	link := func(id, project string, conf float64) graph.Link {
		return graph.Link{ID: id, Kind: graph.LinkRelated, Source: "s-" + id, Target: "t-" + id,
			Project: project, Confidence: conf, Reason: "why", JudgedAt: at(1)}
	}
	count := func(project string) int {
		st, err := s.Stats(ctx, project)
		if err != nil {
			t.Fatal(err)
		}
		return st.Links
	}
	set := func(project string, ls ...graph.Link) int {
		t.Helper()
		n, err := s.SetLinks(ctx, project, ls)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}

	a, b, c := link("a", "p", 0.5), link("b", "p", 0.5), link("c", "q", 0.5)
	if n := set("", a, b, c); n != 3 || count("") != 3 || count("p") != 2 || count("q") != 1 {
		t.Fatalf("add: n=%d total=%d", n, count(""))
	}
	if n := set("", a, b, c); n != 0 {
		t.Fatalf("same links again = %d", n)
	}
	if n := set("p", a, b); n != 0 {
		t.Fatalf("same links again by project = %d", n)
	}

	// Change: a field differs.
	a2 := a
	a2.Confidence = 0.8
	a2.Reason = "better"
	if n := set("p", a2, b); n != 1 {
		t.Fatalf("change = %d", n)
	}
	got, _ := s.LinksOf(ctx, []string{"s-a"})
	if len(got) != 1 || !reflect.DeepEqual(got[0], a2) {
		t.Fatalf("stored = %+v", got)
	}

	// Remove inside the scope only: c belongs to q and survives.
	if n := set("p", a2); n != 1 || count("p") != 1 || count("q") != 1 {
		t.Fatalf("remove: p=%d q=%d", count("p"), count("q"))
	}
	// An empty project mirrors everything.
	if n := set("", a2); n != 1 || count("") != 1 {
		t.Fatalf("remove across projects: total=%d", count(""))
	}
	// Removing everything in a scope.
	if n := set("p"); n != 1 || count("") != 0 {
		t.Fatalf("remove all: total=%d", count(""))
	}

	// An incoming link whose id is stored outside the scope replaces that row.
	set("", link("x", "q", 0.5))
	moved := link("x", "p", 0.5)
	if n := set("p", moved); n != 1 {
		t.Fatalf("replace outside scope = %d", n)
	}
	if count("q") != 0 || count("p") != 1 {
		t.Fatalf("after replace: p=%d q=%d", count("p"), count("q"))
	}
	if n := set("p", moved); n != 0 {
		t.Fatalf("again = %d", n)
	}

	// A link of no project, whose memories live in two, is in no project's
	// scope: only setting the links of every project replaces it.
	nobodys := link("n", "", 0.5)
	set("", moved, nobodys)
	if n := set("p", moved); n != 0 || count("") != 2 {
		t.Fatalf("a project's links replaced the link of no project: n=%d total=%d", n, count(""))
	}
	if n := set("q"); n != 0 || count("") != 2 {
		t.Fatalf("an empty project's links replaced the link of no project: n=%d total=%d", n, count(""))
	}
	if n := set("", moved); n != 1 || count("") != 1 || count("p") != 1 {
		t.Fatalf("setting every link kept the link of no project: n=%d total=%d", n, count(""))
	}
}

// OutsideReplacements answers a run of one project with what a run over every
// project settled between that project and the others.
func TestOutsideReplacements(t *testing.T) {
	s, _ := open(t)
	current := func(id string, ref int64, project string) {
		t.Helper()
		mustApply(t, s, note(id, ref, project, "", id, "x", 0), "f", derived(nil))
	}
	replaced := func(id string, ref int64, project, by string) {
		t.Helper()
		m := note(id, ref, project, "", id, "x", 0)
		m.SupersededBy = by
		mustSupersede(t, s, m, "s", at(1))
	}
	current("newer-q", 1, "q")
	current("newer-p", 2, "p")
	current("other-q", 3, "q")
	replaced("from-outside", 4, "p", "newer-q")   // replaced by a memory of another project
	replaced("from-inside", 5, "p", "newer-p")    // replaced inside the project
	replaced("in-q", 6, "q", "newer-p")           // a memory of q, replaced by one of p
	replaced("by-nobody-stored", 7, "p", "ghost") // its replacement is not stored
	if _, err := s.SetLinks(ctx, "", []graph.Link{
		{ID: "l1", Kind: graph.LinkSupersedes, Source: "newer-q", Target: "from-outside", Confidence: 0.9, Reason: "r", JudgedAt: at(2)},
		{ID: "l2", Kind: graph.LinkSupersedes, Source: "newer-p", Target: "from-inside", Project: "p", JudgedAt: at(2)},
		{ID: "l3", Kind: graph.LinkSupersedes, Source: "newer-p", Target: "in-q", JudgedAt: at(2)},
		{ID: "l4", Kind: graph.LinkSupersedes, Source: "ghost", Target: "by-nobody-stored", JudgedAt: at(2)},
		// The same pair under another kind, and a supersedes link that lost to l1.
		{ID: "l5", Kind: graph.LinkRelated, Source: "newer-q", Target: "from-outside", JudgedAt: at(2)},
		{ID: "l6", Kind: graph.LinkSupersedes, Source: "other-q", Target: "from-outside", JudgedAt: at(1)},
		// A second link that says the same as l1.
		{ID: "l0", Kind: graph.LinkSupersedes, Source: "newer-q", Target: "from-outside", JudgedAt: at(3)},
	}); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		project string
		want    []graph.Link
	}{
		{"p", []graph.Link{
			{ID: "l0", Kind: graph.LinkSupersedes, Source: "newer-q", Target: "from-outside", JudgedAt: at(3)},
			{ID: "l1", Kind: graph.LinkSupersedes, Source: "newer-q", Target: "from-outside", Confidence: 0.9, Reason: "r", JudgedAt: at(2)},
		}},
		{"q", []graph.Link{{ID: "l3", Kind: graph.LinkSupersedes, Source: "newer-p", Target: "in-q", JudgedAt: at(2)}}},
		{"nowhere", []graph.Link{}},
	}
	for _, tt := range tests {
		got, err := s.OutsideReplacements(ctx, tt.project)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("OutsideReplacements(%q) =\n  %+v\nwant\n  %+v", tt.project, got, tt.want)
		}
	}
}

func TestSetLinksCancelledContextChangesNothing(t *testing.T) {
	s, _ := open(t)
	c, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.SetLinks(c, "", []graph.Link{{ID: "a", Kind: graph.LinkRelated, JudgedAt: at(0)}}); err == nil {
		t.Fatal("SetLinks must honor ctx")
	}
	if st, _ := s.Stats(ctx, ""); st.Links != 0 {
		t.Fatalf("stats = %+v", st)
	}
}

func TestMarkIngestedAndStats(t *testing.T) {
	tests := []struct {
		name  string
		marks map[string]time.Time
		scope string
		want  *time.Time
	}{
		{"none", nil, "p", nil},
		{"none for all projects", nil, "", nil},
		{"project run seen by the project", map[string]time.Time{"p": at(5)}, "p", ptr(at(5))},
		{"all-projects run seen by a project", map[string]time.Time{"": at(6)}, "p", ptr(at(6))},
		{"project run not seen by all projects", map[string]time.Time{"p": at(7)}, "", nil},
		{"all-projects run seen by all projects", map[string]time.Time{"": at(8)}, "", ptr(at(8))},
		{"the later of the two", map[string]time.Time{"p": at(9), "": at(3)}, "p", ptr(at(9))},
		{"the later of the two, other way", map[string]time.Time{"p": at(3), "": at(9)}, "p", ptr(at(9))},
		{"another project's run is not seen", map[string]time.Time{"q": at(9)}, "p", nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s, _ := open(t)
			for p, when := range tc.marks {
				if err := s.MarkIngested(ctx, p, when); err != nil {
					t.Fatal(err)
				}
			}
			st, err := s.Stats(ctx, tc.scope)
			if err != nil {
				t.Fatal(err)
			}
			if (st.IngestedAt == nil) != (tc.want == nil) || (tc.want != nil && !st.IngestedAt.Equal(*tc.want)) {
				t.Fatalf("IngestedAt = %v, want %v", st.IngestedAt, tc.want)
			}
		})
	}

	s, path := open(t)
	s.MarkIngested(ctx, "p", at(1))
	s.MarkIngested(ctx, "p", at(2))
	if st, _ := s.Stats(ctx, "p"); st.IngestedAt == nil || !st.IngestedAt.Equal(at(2)) {
		t.Fatalf("second mark = %v", st.IngestedAt)
	}
	s.Close()
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s2.Close()
	if st, _ := s2.Stats(ctx, "p"); st.IngestedAt == nil || !st.IngestedAt.Equal(at(2)) {
		t.Fatalf("after reopen = %v", st.IngestedAt)
	}
}

func ptr(t time.Time) *time.Time { return &t }

func TestStatsCountsLinksAndMemories(t *testing.T) {
	s, _ := open(t)
	mustApply(t, s, note("a", 1, "p", "", "A", "x", 0), "f", derived(nil))
	old := note("b", 2, "p", "", "B", "x", 0)
	old.SupersededBy = "a"
	mustSupersede(t, s, old, "s", at(1))
	mustApply(t, s, note("c", 3, "q", "", "C", "x", 0), "f", derived(nil))
	s.SetLinks(ctx, "", []graph.Link{
		{ID: "l1", Kind: graph.LinkSupersedes, Source: "a", Target: "b", Project: "p", JudgedAt: at(1)},
		// Between two projects: it counts for neither of them.
		{ID: "l2", Kind: graph.LinkRelated, Source: "c", Target: "a", JudgedAt: at(1)},
	})
	for project, want := range map[string][2]int{"": {3, 2}, "p": {2, 1}, "q": {1, 0}, "none": {0, 0}} {
		st, err := s.Stats(ctx, project)
		if err != nil {
			t.Fatal(err)
		}
		if st.Memories != want[0] || st.Links != want[1] {
			t.Errorf("Stats(%q): memories=%d links=%d, want %v", project, st.Memories, st.Links, want)
		}
	}
}

func TestSearchDocumentsForms(t *testing.T) {
	s, _ := open(t)
	mustApply(t, s, note("a", 1, "p", "", "Plain", "We took the decisions late", 0), "f", derived(nil))
	mustApply(t, s, note("b", 2, "p", "", "Accents", "La DECISIÓN fue Café y más", 1), "f", derived(nil))
	mustApply(t, s, note("c", 3, "p", "", "Title only", "nothing here", 2), "f", derived(nil))

	tests := []struct {
		name string
		q    recall.DocumentQuery
		want string
	}{
		{"whole word is not a prefix of a longer word", recall.DocumentQuery{Words: []string{"decision"}}, "b"},
		{"whole word", recall.DocumentQuery{Words: []string{"decisions"}}, "a"},
		{"prefix finds longer word", recall.DocumentQuery{Prefixes: []string{"decision"}}, "a,b"},
		{"prefix is not a suffix", recall.DocumentQuery{Prefixes: []string{"ions"}}, ""},
		{"case ignored in the query", recall.DocumentQuery{Words: []string{"DECISIONS"}}, "a"},
		{"accents ignored in the text", recall.DocumentQuery{Words: []string{"decision"}, Prefixes: []string{"cafe"}}, "b"},
		{"accents ignored in the query", recall.DocumentQuery{Words: []string{"decisión", "CAFÉ"}}, "b"},
		{"accent in prefix", recall.DocumentQuery{Prefixes: []string{"más"}}, "b"},
		{"the title is searched", recall.DocumentQuery{Words: []string{"title"}}, "c"},
		{"words or prefixes", recall.DocumentQuery{Words: []string{"nothing"}, Prefixes: []string{"plai"}}, "a,c"},
		{"no terms", recall.DocumentQuery{}, ""},
		{"empty slices", recall.DocumentQuery{Words: []string{}, Prefixes: []string{}}, ""},
		{"project filter", recall.DocumentQuery{Prefixes: []string{"decision"}, Projects: []string{"other"}}, ""},
	}
	for _, tc := range tests {
		got := search(t, s, tc.q)
		ids := strings.FieldsFunc(docIDs(got), func(r rune) bool { return r == ',' })
		sort.Strings(ids)
		if strings.Join(ids, ",") != tc.want {
			t.Errorf("%s: got %v, want %q", tc.name, ids, tc.want)
		}
	}
}

func TestSearchDocumentsRanking(t *testing.T) {
	s, _ := open(t)
	// Same length, so only the weight of the column differs.
	mustApply(t, s, note("content", 1, "p", "", "other words", "zebra", 9), "f", derived(nil))
	mustApply(t, s, note("title", 2, "p", "", "zebra", "other words", 0), "f", derived(nil))
	if got := search(t, s, recall.DocumentQuery{Words: []string{"zebra"}}); docIDs(got) != "title,content" {
		t.Fatalf("title must outrank content: %s", docIDs(got))
	}

	// Equal matches: most recent first, then lower ID.
	s2, _ := open(t)
	mustApply(t, s2, note("b", 1, "p", "", "same", "mango", 5), "f", derived(nil))
	mustApply(t, s2, note("a", 2, "p", "", "same", "mango", 5), "f", derived(nil))
	mustApply(t, s2, note("z", 3, "p", "", "same", "mango", 7), "f", derived(nil))
	mustApply(t, s2, note("y", 4, "p", "", "same", "mango", 1), "f", derived(nil))
	if got := search(t, s2, recall.DocumentQuery{Words: []string{"mango"}}); docIDs(got) != "z,a,b,y" {
		t.Fatalf("tie order: %s", docIDs(got))
	}
	if got := search(t, s2, recall.DocumentQuery{Words: []string{"mango"}, Limit: 2}); docIDs(got) != "z,a" {
		t.Fatalf("limit: %s", docIDs(got))
	}
}

func TestSearchDocumentsProjectAndSuperseded(t *testing.T) {
	s, _ := open(t)
	mustApply(t, s, note("a", 1, "p", "", "kiwi", "x", 0), "f", derived(nil))
	mustApply(t, s, note("b", 2, "q", "", "kiwi", "x", 1), "f", derived(nil))
	old := note("c", 3, "p", "", "kiwi", "x", 2)
	old.SupersededBy = "a"
	mustSupersede(t, s, old, "s", at(3))

	if got := search(t, s, recall.DocumentQuery{Words: []string{"kiwi"}}); len(got) != 3 {
		t.Fatalf("all projects: %s", docIDs(got))
	}
	got := search(t, s, recall.DocumentQuery{Words: []string{"kiwi"}, Projects: []string{"p"}})
	if docIDs(got) != "c,a" || got[0].SupersededBy != "a" {
		t.Fatalf("project p: %+v", got)
	}
}

func TestSearchDocumentsInSeveralProjects(t *testing.T) {
	s, _ := open(t)
	mustApply(t, s, note("a", 1, "akroa", "", "kiwi", "x", 0), "f", derived(nil))
	mustApply(t, s, note("b", 2, "ákroa", "", "kiwi", "x", 1), "f", derived(nil))
	mustApply(t, s, note("c", 3, "other", "", "kiwi", "x", 2), "f", derived(nil))
	mustApply(t, s, note("d", 4, `it's "odd", really`, "", "kiwi", "x", 3), "f", derived(nil))

	tests := []struct {
		name     string
		projects []string
		want     string
	}{
		{"two projects", []string{"akroa", "ákroa"}, "b,a"},
		{"a project nobody has", []string{"nowhere"}, ""},
		{"a name is data, never syntax", []string{`it's "odd", really`}, "d"},
		{"names are exact", []string{"Akroa"}, ""},
		{"no projects means every project", nil, "d,c,b,a"},
		{"so does an empty list", []string{}, "d,c,b,a"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := search(t, s, recall.DocumentQuery{Words: []string{"kiwi"}, Projects: tt.projects})
			if docIDs(got) != tt.want {
				t.Errorf("got %q, want %q", docIDs(got), tt.want)
			}
		})
	}
}

func TestProjectsListsTheNamesWithStoredMemories(t *testing.T) {
	s, _ := open(t)
	if got, err := s.Projects(ctx); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("empty store: Projects() = %#v, %v; want an empty list", got, err)
	}
	mustApply(t, s, note("a", 1, "zeta", "", "t", "x", 0), "f", derived(nil))
	mustApply(t, s, note("b", 2, "alpha", "", "t", "x", 1), "f", derived(nil))
	mustApply(t, s, note("c", 3, "alpha", "", "t", "x", 2), "f", derived(nil))
	mustApply(t, s, note("d", 4, "", "", "t", "x", 3), "f", derived(nil))
	// A project whose only memory was superseded still has a stored memory.
	old := note("e", 5, "ákroa", "", "t", "x", 4)
	old.SupersededBy = "a"
	mustSupersede(t, s, old, "s", at(5))

	got, err := s.Projects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"alpha", "zeta", "ákroa"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Projects() = %v, want %v", got, want)
	}

	// Retiring the last memory of a project takes the project off the list.
	if _, err := s.Retire(ctx, "a", at(6)); err != nil {
		t.Fatal(err)
	}
	got, _ = s.Projects(ctx)
	if want := []string{"alpha", "ákroa"}; !reflect.DeepEqual(got, want) {
		t.Errorf("after retiring: Projects() = %v, want %v", got, want)
	}
}

func TestSearchDocumentsTreatsWordsAsData(t *testing.T) {
	s, _ := open(t)
	mustApply(t, s, note("a", 1, "p", "", "foo bar", "text with foo and bar, near or not", 0), "f", derived(nil))
	hostile := []string{
		`"`, `""`, `"""`, `*`, `**`, `OR`, `AND`, `NOT`, `NEAR(`, `NEAR(foo bar)`, `-`, `--`, `:`, `title:foo`,
		`foo OR bar`, `foo" OR "bar`, `(`, `)`, `^foo`, `foo*`, `{`, ` `, ``, "\x00", `'`, `;`, `"foo`, `foo"`,
	}
	for _, h := range hostile {
		for _, q := range []recall.DocumentQuery{{Words: []string{h}}, {Prefixes: []string{h}}, {Words: []string{h}, Prefixes: []string{h}}} {
			q.Limit = 10
			if _, err := s.SearchDocuments(ctx, q); err != nil {
				t.Errorf("%q: %v", h, err)
			}
		}
	}
	// Punctuation alone, and syntax words, never match what they would as syntax.
	for _, h := range []string{`"`, `*`, `-`, `:`, ``, ` `, `foo OR bar`, `foo" OR "bar`, `title:nothing`} {
		if got := search(t, s, recall.DocumentQuery{Words: []string{h}}); len(got) != 0 {
			t.Errorf("Words %q matched %s", h, docIDs(got))
		}
	}
	// A real word next to hostile ones still works.
	if got := search(t, s, recall.DocumentQuery{Words: []string{`"`, `*`, "foo"}}); docIDs(got) != "a" {
		t.Errorf("mixed query = %s", docIDs(got))
	}
	// OR, NOT and NEAR are ordinary words.
	for _, w := range []string{"or", "OR", "not", "near"} {
		if got := search(t, s, recall.DocumentQuery{Words: []string{w}}); docIDs(got) != "a" {
			t.Errorf("word %q = %s", w, docIDs(got))
		}
	}
}

func TestSearchDocumentsHonorsContext(t *testing.T) {
	s, _ := open(t)
	c, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := s.SearchDocuments(c, recall.DocumentQuery{Words: []string{"x"}, Limit: 1}); err == nil {
		t.Fatal("SearchDocuments must honor ctx")
	}
}

// The word index follows the table through a VACUUM, which renumbers rows that
// have no explicit integer key.
func TestSearchSurvivesVacuum(t *testing.T) {
	s, _ := open(t)
	for i, id := range []string{"a", "b", "c", "d"} {
		mustApply(t, s, note(id, int64(i), "p", "", "t", "pear "+id, i), "f", derived(nil))
	}
	s.Retire(ctx, "a", at(9))
	s.Retire(ctx, "b", at(9))
	if _, err := s.db.Exec(`VACUUM`); err != nil {
		t.Fatal(err)
	}
	if got := search(t, s, recall.DocumentQuery{Words: []string{"pear"}}); len(got) != 2 {
		t.Fatalf("after vacuum: %s", docIDs(got))
	}
	if got := search(t, s, recall.DocumentQuery{Words: []string{"c"}}); docIDs(got) != "c" {
		t.Fatalf("after vacuum: %s", docIDs(got))
	}
}

// A database made by version one of the store, written as it was then.
const versionOneDDL = `
CREATE TABLE entities (
	id      INTEGER PRIMARY KEY AUTOINCREMENT,
	project TEXT NOT NULL DEFAULT '',
	type    TEXT NOT NULL,
	key     TEXT NOT NULL,
	name    TEXT NOT NULL,
	summary TEXT NOT NULL DEFAULT '',
	UNIQUE(project, type, key)
);
CREATE INDEX idx_entities_key ON entities(key);
CREATE VIRTUAL TABLE entities_fts USING fts5(name, summary, content='entities', content_rowid='id');
CREATE TRIGGER entities_fts_insert AFTER INSERT ON entities BEGIN
	INSERT INTO entities_fts(rowid, name, summary) VALUES (new.id, new.name, new.summary);
END;
CREATE TRIGGER entities_fts_delete AFTER DELETE ON entities BEGIN
	INSERT INTO entities_fts(entities_fts, rowid, name, summary) VALUES ('delete', old.id, old.name, old.summary);
END;
CREATE TRIGGER entities_fts_update AFTER UPDATE ON entities BEGIN
	INSERT INTO entities_fts(entities_fts, rowid, name, summary) VALUES ('delete', old.id, old.name, old.summary);
	INSERT INTO entities_fts(rowid, name, summary) VALUES (new.id, new.name, new.summary);
END;
CREATE TABLE memories (
	id          TEXT PRIMARY KEY,
	ref         INTEGER NOT NULL,
	project     TEXT NOT NULL DEFAULT '',
	title       TEXT NOT NULL,
	updated_at  TEXT NOT NULL,
	fingerprint TEXT NOT NULL
);
CREATE INDEX idx_memories_project ON memories(project);
CREATE TABLE mentions (
	memory_id TEXT NOT NULL,
	entity_id INTEGER NOT NULL REFERENCES entities(id),
	PRIMARY KEY (memory_id, entity_id)
);
CREATE INDEX idx_mentions_entity ON mentions(entity_id);
CREATE TABLE relations (
	id         INTEGER PRIMARY KEY AUTOINCREMENT,
	source_id  INTEGER NOT NULL REFERENCES entities(id),
	predicate  TEXT NOT NULL,
	target_id  INTEGER NOT NULL REFERENCES entities(id),
	memory_id  TEXT NOT NULL,
	valid_from TEXT NOT NULL,
	invalid_at TEXT
);
CREATE INDEX idx_relations_source ON relations(source_id);
CREATE INDEX idx_relations_target ON relations(target_id);
CREATE INDEX idx_relations_memory ON relations(memory_id);

INSERT INTO entities(id, project, type, key, name, summary) VALUES
	(1, 'p', 'tool', 'react', 'React', 'ui library'),
	(2, 'p', 'tool', 'vite', 'Vite', '');
INSERT INTO memories(id, ref, project, title, updated_at, fingerprint) VALUES
	('a', 11, 'p', 'First note', '2026-01-01T10:00:00.000000000Z', 'fp-a'),
	('b', 12, 'p', 'Second note', '2026-01-01T10:01:00.000000000Z', 'fp-b');
INSERT INTO mentions(memory_id, entity_id) VALUES ('a', 1), ('a', 2), ('b', 2);
INSERT INTO relations(source_id, predicate, target_id, memory_id, valid_from, invalid_at) VALUES
	(1, 'uses', 2, 'a', '2026-01-01T10:00:00.000000000Z', NULL),
	(2, 'uses', 1, 'b', '2026-01-01T10:01:00.000000000Z', '2026-01-01T10:05:00.000000000Z');
`

func writeVersionOne(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "old.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(versionOneDDL); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func userVersion(t *testing.T, s *Store) int {
	t.Helper()
	var v int
	if err := s.db.QueryRow(`PRAGMA user_version`).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestMigratesAVersionOneFileInPlace(t *testing.T) {
	path := writeVersionOne(t)

	check := func(round string) *Store {
		t.Helper()
		s, err := Open(path)
		if err != nil {
			t.Fatalf("%s: Open: %v", round, err)
		}
		if v := userVersion(t, s); v != schemaVersion {
			t.Fatalf("%s: user_version = %d", round, v)
		}
		st, err := s.Stats(ctx, "")
		if err != nil {
			t.Fatal(err)
		}
		if st.Entities != 2 || st.ActiveRelations != 1 || st.RetiredRelations != 1 || st.Memories != 2 || st.Links != 0 || st.IngestedAt != nil {
			t.Fatalf("%s: stats = %+v", round, st)
		}
		fp, _ := s.Fingerprints(ctx, "")
		if !reflect.DeepEqual(fp, map[string]string{"a": "", "b": ""}) {
			t.Fatalf("%s: fingerprints = %+v", round, fp)
		}
		docs, _ := s.Documents(ctx, []string{"a", "b"})
		if len(docs) != 2 || docs[0].Ref != 11 || docs[0].Title != "First note" || docs[0].Project != "p" ||
			!docs[0].UpdatedAt.Equal(at(0)) || docs[0].Content != "" || docs[0].Type != "" || docs[1].Ref != 12 {
			t.Fatalf("%s: documents = %+v", round, docs)
		}
		if got := find(t, s, "", "reac"); len(got) != 1 || got[0].Mentions != 1 {
			t.Fatalf("%s: entity search = %+v", round, got)
		}
		if got := find(t, s, "", "vit"); len(got) != 1 || got[0].Mentions != 2 {
			t.Fatalf("%s: entity search = %+v", round, got)
		}
		if rs := relsOf(t, s, []int64{1, 2}, true); len(rs) != 2 {
			t.Fatalf("%s: relations = %+v", round, rs)
		}
		return s
	}

	s := check("first open")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("upgraded file mode = %v, want 0600", perm)
	}
	// SQLite created its journal files with the old, open mode before the
	// upgrade: they hold the same pages, so they are closed as well.
	journals := 0
	for _, suffix := range []string{"-wal", "-shm"} {
		info, err := os.Stat(path + suffix)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		journals++
		if perm := info.Mode().Perm(); perm&0o077 != 0 {
			t.Errorf("%s mode = %v after the upgrade, want nothing for group and others", suffix, perm)
		}
	}
	if journals == 0 {
		t.Fatal("no journal file next to the open database: the check above proved nothing")
	}
	// The next ingestion rewrites the memory and fills the text.
	m := note("a", 11, "p", "decision", "First note", "now with sardine text", 0)
	if a := mustApply(t, s, m, "fp-a", derived([]ingest.DerivedEntity{react})); a.Unchanged {
		t.Fatal("an upgraded memory must be rewritten even with the old fingerprint value")
	}
	if got := search(t, s, recall.DocumentQuery{Words: []string{"sardine"}}); docIDs(got) != "a" {
		t.Fatalf("search = %s", docIDs(got))
	}
	s.Close()

	// Opening again changes nothing.
	s2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if v := userVersion(t, s2); v != schemaVersion {
		t.Fatalf("user_version = %d", v)
	}
	if got := search(t, s2, recall.DocumentQuery{Words: []string{"sardine"}}); docIDs(got) != "a" {
		t.Fatalf("after second open: %s", docIDs(got))
	}
	if fp, _ := s2.Fingerprints(ctx, ""); fp["a"] != "fp-a" || fp["b"] != "" {
		t.Fatalf("fingerprints = %+v", fp)
	}
	s2.Close()
}

func TestSeveralHandlesMigrateOneVersionOneFile(t *testing.T) {
	path := writeVersionOne(t)
	const handles = 8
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
			st, err := s.Stats(ctx, "")
			if err == nil && (st.Memories != 2 || st.Entities != 2) {
				err = fmt.Errorf("stats = %+v", st)
			}
			s.Close()
			errs <- err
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

func TestOpenRefusesAFileFromTheFuture(t *testing.T) {
	path := filepath.Join(t.TempDir(), "future.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`PRAGMA user_version = 99`); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if s, err := Open(path); err == nil {
		s.Close()
		t.Fatal("Open must refuse a newer schema")
	}
}

// The file holds the full text of private notes.
func TestDatabaseFilesArePrivate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "mneme.db")
	s, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	mustApply(t, s, note("a", 1, "p", "", "t", "secret text", 0), "f", derived(nil))

	for _, name := range []string{path, path + "-wal", path + "-shm"} {
		info, err := os.Stat(name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if perm := info.Mode().Perm(); perm&0o077 != 0 {
			t.Errorf("%s has mode %v", filepath.Base(name), perm)
		}
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Errorf("database mode = %v, want 0600", info.Mode().Perm())
	}

	// A file that already exists keeps the mode its owner gave it.
	existing := filepath.Join(dir, "mine.db")
	if err := os.WriteFile(existing, nil, 0o640); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(existing)
	if err != nil {
		t.Fatal(err)
	}
	s2.Close()
	if info, _ := os.Stat(existing); info.Mode().Perm() != 0o640 {
		t.Errorf("existing empty file mode = %v, want it left alone", info.Mode().Perm())
	}
}
