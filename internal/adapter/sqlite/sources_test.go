package sqlite

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Edcko/Mneme/v2/internal/graph"
	"github.com/Edcko/Mneme/v2/internal/ingest"
	"github.com/Edcko/Mneme/v2/internal/recall"
)

// journalNote is a memory of the journal: no project, no number.
func journalNote(id, title, content string, when time.Time, private bool) ingest.Memory {
	return ingest.Memory{ID: id, Title: title, Content: content, Type: "action", UpdatedAt: when, Private: private}
}

func applyAs(t *testing.T, g ingest.Graph, m ingest.Memory, fp string) ingest.Applied {
	t.Helper()
	a, err := g.Apply(ctx, m, fp, ingest.Derived{})
	if err != nil {
		t.Fatalf("Apply(%s): %v", m.ID, err)
	}
	return a
}

func TestEachSourceListsOnlyItsOwnMemories(t *testing.T) {
	s, _ := open(t)
	journal := s.ForSource(graph.SourceJournal)
	applyAs(t, s, note("e1", 1, "p", "decision", "engram one", "alpha", 0), "fe")
	applyAs(t, journal, journalNote("journal:turn:1", "heard", "alpha", at(1), false), "fj")

	for name, g := range map[string]ingest.Graph{"store": s, "engram view": s.ForSource(graph.SourceEngram)} {
		fp, err := g.Fingerprints(ctx, "")
		if err != nil || !reflect.DeepEqual(fp, map[string]string{"e1": "fe"}) {
			t.Errorf("%s: fingerprints = %v, %v", name, fp, err)
		}
	}
	fp, err := journal.Fingerprints(ctx, "")
	if err != nil || !reflect.DeepEqual(fp, map[string]string{"journal:turn:1": "fj"}) {
		t.Errorf("journal: fingerprints = %v, %v", fp, err)
	}
	if fp, _ := journal.Fingerprints(ctx, "p"); len(fp) != 0 {
		t.Errorf("journal fingerprints of a project = %v", fp)
	}
}

func TestAStoredMemoryCarriesItsSourceAndPrivacy(t *testing.T) {
	s, _ := open(t)
	applyAs(t, s, note("e1", 1, "p", "decision", "engram one", "alpha", 0), "fe")
	journal := s.ForSource(graph.SourceJournal)
	applyAs(t, journal, journalNote("j1", "safe line", "secret", at(1), true), "fj")
	// A replaced journal memory keeps both marks.
	m := journalNote("j2", "old", "x", at(2), true)
	m.SupersededBy = "j1"
	if _, err := journal.Supersede(ctx, m, "fs", at(3)); err != nil {
		t.Fatal(err)
	}
	docs, err := s.Documents(ctx, []string{"e1", "j1", "j2"})
	if err != nil || len(docs) != 3 {
		t.Fatalf("documents = %+v, %v", docs, err)
	}
	for _, d := range docs {
		wantSource, wantPrivate := graph.SourceJournal, true
		if d.ID == "e1" {
			wantSource, wantPrivate = graph.SourceEngram, false
		}
		if d.Source != wantSource || d.Private != wantPrivate {
			t.Errorf("%s: source %q private %v", d.ID, d.Source, d.Private)
		}
	}
	replaced, err := s.Replaced(ctx, []string{"j1"})
	if err != nil || len(replaced) != 1 || replaced[0].Source != graph.SourceJournal || !replaced[0].Private {
		t.Fatalf("replaced = %+v, %v", replaced, err)
	}
}

func TestOneSourceNeverRewritesNorRetiresTheOther(t *testing.T) {
	s, _ := open(t)
	journal := s.ForSource(graph.SourceJournal)
	applyAs(t, s, note("e1", 1, "p", "decision", "engram one", "alpha", 0), "fe")
	applyAs(t, journal, journalNote("j1", "heard", "beta", at(1), false), "fj")

	if a, err := s.Retire(ctx, "j1", at(5)); err != nil || a != (ingest.Applied{}) {
		t.Fatalf("engram retiring a journal memory: %+v, %v", a, err)
	}
	if a, err := journal.Retire(ctx, "e1", at(5)); err != nil || a != (ingest.Applied{}) {
		t.Fatalf("journal retiring an engram memory: %+v, %v", a, err)
	}
	st, _ := s.Stats(ctx, "")
	if st.Memories != 2 {
		t.Fatalf("memories = %d, want both kept", st.Memories)
	}
	if _, err := journal.Retire(ctx, "j1", at(6)); err != nil {
		t.Fatal(err)
	}
	if st, _ := s.Stats(ctx, ""); st.Memories != 1 {
		t.Fatalf("memories = %d after the journal retired its own", st.Memories)
	}
}

func TestAMemoryIDStoredUnderAnotherSourceIsAnError(t *testing.T) {
	s, _ := open(t)
	journal := s.ForSource(graph.SourceJournal)
	applyAs(t, s, note("clash", 1, "p", "decision", "engram text", "alpha", 0), "fe")

	check := func(what string, err error) {
		t.Helper()
		if err == nil {
			t.Fatalf("%s: want an error", what)
		}
		for _, want := range []string{"clash", "engram", "journal"} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s: error %q does not name %q", what, err, want)
			}
		}
	}
	_, err := journal.Apply(ctx, journalNote("clash", "t", "new", at(1), true), "fj", ingest.Derived{})
	check("Apply", err)
	m := journalNote("clash", "t", "new", at(1), true)
	m.SupersededBy = "other"
	_, err = journal.Supersede(ctx, m, "fj", at(2))
	check("Supersede", err)
	// The same fingerprint must not hide the collision.
	_, err = journal.Apply(ctx, journalNote("clash", "t", "new", at(1), true), "fe", ingest.Derived{})
	check("Apply with the stored fingerprint", err)

	docs, _ := s.Documents(ctx, []string{"clash"})
	if len(docs) != 1 || docs[0].Source != graph.SourceEngram || docs[0].Private || docs[0].Content != "alpha" {
		t.Fatalf("the stored memory changed: %+v", docs)
	}
}

func TestLinksReplacementsAndRunMarksBelongToEngramOnly(t *testing.T) {
	s, _ := open(t)
	journal := s.ForSource(graph.SourceJournal)
	applyAs(t, s, note("e1", 1, "p", "decision", "engram one", "alpha", 0), "fe")
	link := graph.Link{ID: "l1", Kind: graph.LinkRelated, Source: "e1", Target: "e1", Project: "p", Confidence: 0.5, JudgedAt: at(0)}
	if n, err := s.SetLinks(ctx, "", []graph.Link{link}); err != nil || n != 1 {
		t.Fatalf("engram SetLinks = %d, %v", n, err)
	}
	before, _ := s.Stats(ctx, "")

	if n, err := journal.SetLinks(ctx, "", nil); err != nil || n != 0 {
		t.Errorf("journal SetLinks without links = %d, %v", n, err)
	}
	if n, err := journal.SetLinks(ctx, "", []graph.Link{link}); err == nil || n != 0 {
		t.Errorf("journal SetLinks with links = %d, %v; want an error", n, err)
	}
	if got, err := journal.OutsideReplacements(ctx, "p"); err != nil || len(got) != 0 {
		t.Errorf("journal OutsideReplacements = %+v, %v", got, err)
	}
	if err := journal.MarkIngested(ctx, "", at(30)); err != nil {
		t.Fatal(err)
	}
	if err := journal.MarkIngested(ctx, "p", at(31)); err != nil {
		t.Fatal(err)
	}
	after, _ := s.Stats(ctx, "")
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("stats changed: %+v -> %+v", before, after)
	}
	if before.IngestedAt != nil {
		t.Fatalf("a journal run left a mark: %v", before.IngestedAt)
	}
	// The engram view records its run as it did.
	if err := s.ForSource(graph.SourceEngram).MarkIngested(ctx, "", at(40)); err != nil {
		t.Fatal(err)
	}
	if st, _ := s.Stats(ctx, ""); st.IngestedAt == nil || !st.IngestedAt.Equal(at(40)) {
		t.Fatalf("engram mark = %v", st.IngestedAt)
	}
}

func TestStatsCountTheMemoriesOfEverySource(t *testing.T) {
	s, _ := open(t)
	applyAs(t, s, note("e1", 1, "p", "", "t", "alpha", 0), "fe")
	applyAs(t, s.ForSource(graph.SourceJournal), journalNote("j1", "t", "beta", at(1), false), "fj")
	if st, _ := s.Stats(ctx, ""); st.Memories != 2 {
		t.Fatalf("memories = %d", st.Memories)
	}
}

// seedWindow stores memories of both sources at known minutes.
func seedWindow(t *testing.T) *Store {
	t.Helper()
	s, _ := open(t)
	journal := s.ForSource(graph.SourceJournal)
	applyAs(t, s, note("e0", 1, "p", "", "t", "sardine", 0), "f")
	applyAs(t, s, note("e5", 2, "p", "", "t", "sardine", 5), "f")
	applyAs(t, journal, journalNote("j5", "t", "sardine", at(5), false), "f")
	applyAs(t, journal, journalNote("j9", "t", "sardine", at(9), true), "f")
	applyAs(t, s, note("e2", 3, "q", "", "t", "other", 2), "f")
	// A replaced memory is listed too.
	old := note("e1", 4, "p", "", "t", "sardine", 1)
	old.SupersededBy = "e5"
	mustSupersede(t, s, old, "f", at(6))
	return s
}

func TestSearchBySource(t *testing.T) {
	s := seedWindow(t)
	if got := search(t, s, recall.DocumentQuery{Words: []string{"sardine"}, Source: graph.SourceJournal}); docIDs(got) != "j9,j5" && docIDs(got) != "j5,j9" {
		t.Errorf("journal = %s", docIDs(got))
	}
	for _, d := range search(t, s, recall.DocumentQuery{Words: []string{"sardine"}, Source: graph.SourceEngram}) {
		if d.Source != graph.SourceEngram {
			t.Errorf("engram search returned %s of %s", d.ID, d.Source)
		}
	}
	if got := search(t, s, recall.DocumentQuery{Words: []string{"sardine"}}); len(got) != 5 {
		t.Errorf("every source = %s", docIDs(got))
	}
}

func TestSearchByType(t *testing.T) {
	s, _ := open(t)
	journal := s.ForSource(graph.SourceJournal)
	applyAs(t, journal, journalNote("j1", "sardine", "a turn", at(1), false), "f")
	n := journalNote("n1", "sardine", "a note", at(2), false)
	n.Type = graph.TypeNote
	applyAs(t, journal, n, "f")
	applyAs(t, s, note("e1", 1, "p", "decision", "sardine", "a memory of engram", 3), "f")

	if got := search(t, s, recall.DocumentQuery{Words: []string{"sardine"}, Type: graph.TypeNote}); docIDs(got) != "n1" {
		t.Errorf("notes by word = %s, want n1", docIDs(got))
	}
	if got := search(t, s, recall.DocumentQuery{Newest: true, Type: graph.TypeNote}); docIDs(got) != "n1" {
		t.Errorf("newest notes = %s, want n1", docIDs(got))
	}
	if got := search(t, s, recall.DocumentQuery{Words: []string{"sardine"}}); len(got) != 3 {
		t.Errorf("every type = %s, want the three", docIDs(got))
	}
	if got := search(t, s, recall.DocumentQuery{Newest: true}); len(got) != 3 {
		t.Errorf("newest of every type = %s, want the three", docIDs(got))
	}
}

func TestSearchByWindowIsInclusiveOnBothEdges(t *testing.T) {
	s := seedWindow(t)
	words := []string{"sardine"}
	cases := []struct {
		name         string
		since, until time.Time
		want         string
	}{
		{"since is inclusive", at(5), time.Time{}, "e5,j5,j9"},
		{"until is inclusive", time.Time{}, at(5), "e0,e1,e5,j5"},
		{"both", at(1), at(5), "e1,e5,j5"},
		{"open window", time.Time{}, time.Time{}, "e0,e1,e5,j5,j9"},
		{"empty window", at(6), at(8), ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := search(t, s, recall.DocumentQuery{Words: words, Since: c.since, Until: c.until})
			if ids := sortedIDs(got); ids != c.want {
				t.Errorf("got %s, want %s", ids, c.want)
			}
		})
	}
}

func sortedIDs(ds []graph.Document) string {
	ids := strings.Split(docIDs(ds), ",")
	for i := range ids {
		for j := i + 1; j < len(ids); j++ {
			if ids[j] < ids[i] {
				ids[i], ids[j] = ids[j], ids[i]
			}
		}
	}
	return strings.Join(ids, ",")
}

func TestWindowEdgesWithFractionsAndOtherZones(t *testing.T) {
	s, _ := open(t)
	base := time.Date(2026, 3, 4, 12, 0, 0, 0, time.UTC)
	journal := s.ForSource(graph.SourceJournal)
	applyAs(t, journal, journalNote("a", "t", "w", base, false), "f")
	applyAs(t, journal, journalNote("b", "t", "w", base.Add(500*time.Millisecond), false), "f")
	applyAs(t, journal, journalNote("c", "t", "w", base.Add(time.Second), false), "f")
	zone := time.FixedZone("x", -6*3600)
	q := func(since, until time.Time) string {
		return sortedIDs(search(t, s, recall.DocumentQuery{Words: []string{"w"}, Since: since, Until: until}))
	}
	if got := q(base.Add(250*time.Millisecond), time.Time{}); got != "b,c" {
		t.Errorf("since 12:00:00.25 = %s", got)
	}
	if got := q(time.Time{}, base.Add(500*time.Millisecond)); got != "a,b" {
		t.Errorf("until 12:00:00.5 = %s", got)
	}
	if got := q(time.Time{}, base.Add(499*time.Millisecond)); got != "a" {
		t.Errorf("until 12:00:00.499 = %s", got)
	}
	// 06:00:00.5 at -06:00 is 12:00:00.5 UTC.
	if got := q(base.In(zone).Add(500*time.Millisecond), base.In(zone).Add(500*time.Millisecond)); got != "b" {
		t.Errorf("exactly 06:00:00.5-06:00 = %s", got)
	}
	if got := q(time.Date(2026, 3, 4, 6, 0, 1, 0, zone), time.Time{}); got != "c" {
		t.Errorf("since 06:00:01-06:00 = %s", got)
	}
}

func TestNewestListsByUpdateTimeThenID(t *testing.T) {
	s := seedWindow(t)
	list := func(q recall.DocumentQuery) string {
		q.Newest = true
		return docIDs(search(t, s, q))
	}
	// e5 and j5 share a time: the lower ID comes first. Words are ignored.
	if got := list(recall.DocumentQuery{Words: []string{"nothing-matches"}}); got != "j9,e5,j5,e2,e1,e0" {
		t.Errorf("newest = %s", got)
	}
	if got := list(recall.DocumentQuery{Limit: 3}); got != "j9,e5,j5" {
		t.Errorf("limit = %s", got)
	}
	if got := list(recall.DocumentQuery{Source: graph.SourceEngram}); got != "e5,e2,e1,e0" {
		t.Errorf("engram = %s", got)
	}
	if got := list(recall.DocumentQuery{Since: at(2), Until: at(5)}); got != "e5,j5,e2" {
		t.Errorf("window = %s", got)
	}
	if got := list(recall.DocumentQuery{Projects: []string{"p"}, Source: graph.SourceEngram, Since: at(1), Limit: 2}); got != "e5,e1" {
		t.Errorf("project, source, window, limit = %s", got)
	}
}

func TestProjectsLeaveOutMemoriesWithoutAProject(t *testing.T) {
	s := seedWindow(t)
	if got := sortedIDs(search(t, s, recall.DocumentQuery{Words: []string{"sardine"}, Projects: []string{"p"}})); got != "e0,e1,e5" {
		t.Errorf("search = %s", got)
	}
	if got := sortedIDs(search(t, s, recall.DocumentQuery{Newest: true, Projects: []string{"p", "q"}})); got != "e0,e1,e2,e5" {
		t.Errorf("newest = %s", got)
	}
}

func TestAJournalMemoryIsFoundByItsTitleAndContent(t *testing.T) {
	s, _ := open(t)
	journal := s.ForSource(graph.SourceJournal)
	applyAs(t, journal, journalNote("j1", "volume", "raise it", at(0), false), "f")
	for _, w := range []string{"volume", "raise"} {
		if got := search(t, s, recall.DocumentQuery{Words: []string{w}}); docIDs(got) != "j1" {
			t.Errorf("%s: %s", w, docIDs(got))
		}
	}
	got := search(t, s, recall.DocumentQuery{Words: []string{"volume"}})
	if got[0].Source != graph.SourceJournal || got[0].Private || got[0].Project != "" || got[0].Ref != 0 {
		t.Errorf("document = %+v", got[0])
	}
}
