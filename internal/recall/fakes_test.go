package recall

import (
	"context"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Edcko/Mneme/v2/internal/extract"
	"github.com/Edcko/Mneme/v2/internal/graph"
	"github.com/Edcko/Mneme/v2/internal/ingest"
)

var t0 = time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)

// fakeStore is an in-memory Store that records what it was asked.
type fakeStore struct {
	search    []graph.Document // returned for every search of every type, in order
	notes     []graph.Document // returned for every search narrowed to one type, in order
	docs      map[string]graph.Document
	links     []graph.Link
	byKey     map[string][]graph.Entity
	byID      map[int64]graph.Entity
	relations []graph.Relation
	evidence  map[int64][]graph.MemoryRef
	stats     []graph.Stats // one per Stats call; the last repeats
	// statsBy, when set, answers Stats by project instead of by call.
	statsBy  map[string]graph.Stats
	projects []string

	queries       []DocumentQuery
	statsCalls    int
	statsProjects []string
	keys          []string
	calls         int
}

func newStore() *fakeStore {
	return &fakeStore{
		docs:     map[string]graph.Document{},
		byKey:    map[string][]graph.Entity{},
		byID:     map[int64]graph.Entity{},
		evidence: map[int64][]graph.MemoryRef{},
		stats:    []graph.Stats{{Memories: 7, IngestedAt: &t0}},
		// The projects the tests ask about, so that they count as stored.
		projects: []string{"a", "mneme", "p"},
	}
}

// add stores docs and makes them all searchable.
func (f *fakeStore) add(docs ...graph.Document) {
	for _, d := range docs {
		f.docs[d.ID] = d
	}
}

func (f *fakeStore) addEntity(key string, e graph.Entity) {
	f.byKey[key] = append(f.byKey[key], e)
	f.byID[e.ID] = e
}

func (f *fakeStore) SearchDocuments(_ context.Context, q DocumentQuery) ([]graph.Document, error) {
	f.calls++
	f.queries = append(f.queries, q)
	if q.Type != "" {
		return f.notes, nil
	}
	return f.search, nil
}

func (f *fakeStore) Documents(_ context.Context, ids []string) ([]graph.Document, error) {
	f.calls++
	var out []graph.Document
	for _, id := range ids {
		if d, ok := f.docs[id]; ok {
			out = append(out, d)
		}
	}
	return out, nil
}

func (f *fakeStore) Replaced(_ context.Context, ids []string) ([]graph.Document, error) {
	f.calls++
	var out []graph.Document
	for _, d := range f.docs {
		for _, id := range ids {
			if d.SupersededBy == id {
				out = append(out, d)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID }) // "no particular order"
	return out, nil
}

func (f *fakeStore) LinksOf(_ context.Context, ids []string) ([]graph.Link, error) {
	f.calls++
	var out []graph.Link
	for _, l := range f.links {
		for _, id := range ids {
			if l.Source == id || l.Target == id {
				out = append(out, l)
				break
			}
		}
	}
	return out, nil
}

func (f *fakeStore) EntitiesByKey(_ context.Context, project, key string) ([]graph.Entity, error) {
	f.calls++
	f.keys = append(f.keys, key)
	var out []graph.Entity
	for _, e := range f.byKey[key] {
		if project == "" || e.Project == project {
			out = append(out, e)
		}
	}
	return out, nil
}

func (f *fakeStore) EntitiesByID(_ context.Context, ids []int64) ([]graph.Entity, error) {
	f.calls++
	var out []graph.Entity
	for _, id := range ids {
		if e, ok := f.byID[id]; ok {
			out = append(out, e)
		}
	}
	return out, nil
}

func (f *fakeStore) RelationsOf(_ context.Context, ids []int64, _ bool) ([]graph.Relation, error) {
	f.calls++
	var out []graph.Relation
	for _, r := range f.relations {
		for _, id := range ids {
			if r.SourceID == id || r.TargetID == id {
				out = append(out, r)
				break
			}
		}
	}
	return out, nil
}

func (f *fakeStore) Evidence(_ context.Context, id int64, limit int) ([]graph.MemoryRef, error) {
	f.calls++
	refs := f.evidence[id]
	if len(refs) > limit {
		refs = refs[:limit]
	}
	return refs, nil
}

func (f *fakeStore) Projects(context.Context) ([]string, error) {
	f.calls++
	return f.projects, nil
}

func (f *fakeStore) Stats(_ context.Context, project string) (graph.Stats, error) {
	f.calls++
	f.statsProjects = append(f.statsProjects, project)
	if f.statsBy != nil {
		return f.statsBy[project], nil
	}
	i := f.statsCalls
	if i >= len(f.stats) {
		i = len(f.stats) - 1
	}
	f.statsCalls++
	return f.stats[i], nil
}

// fakeExtractor finds the entities whose lower-case name appears in the text.
type fakeExtractor struct{ known []extract.Entity }

func (fakeExtractor) Version() string { return "fake" }

func (f fakeExtractor) Extract(text string) extract.Result {
	var r extract.Result
	for _, e := range f.known {
		if strings.Contains(strings.ToLower(text), strings.ToLower(e.Name)) {
			r.Entities = append(r.Entities, e)
		}
	}
	return r
}

// fakeRefresher records its runs and fails with err.
type fakeRefresher struct {
	err  error
	runs []ingest.Options
	// onRun runs during Run, before it returns.
	onRun func()
}

func (f *fakeRefresher) Run(_ context.Context, o ingest.Options) (ingest.Report, error) {
	f.runs = append(f.runs, o)
	if f.onRun != nil {
		f.onRun()
	}
	return ingest.Report{}, f.err
}

func doc(id string, ref int64, title, content string, age time.Duration) graph.Document {
	return graph.Document{
		MemoryRef: graph.MemoryRef{ID: id, Ref: ref, Title: title, UpdatedAt: t0.Add(-age)},
		Content:   content,
	}
}

func newService(t *testing.T, s *fakeStore, r Refresher) *Service {
	t.Helper()
	svc := NewService(s, fakeExtractor{}, r)
	svc.Now = func() time.Time { return t0 }
	return svc
}

func mustRecall(t *testing.T, svc *Service, req Request) Answer {
	t.Helper()
	a, err := svc.Recall(context.Background(), req)
	if err != nil {
		t.Fatalf("Recall() error = %v", err)
	}
	return a
}

func ids(ms []Memory) []string {
	out := []string{}
	for _, m := range ms {
		out = append(out, m.ID)
	}
	return out
}
