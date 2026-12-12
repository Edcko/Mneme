package query

import (
	"context"
	"errors"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Edcko/Mneme/internal/graph"
)

// fakeReader is an in-memory graph that follows the Reader contract.
type fakeReader struct {
	entities  map[int64]graph.Entity
	relations []graph.Relation
	evidence  map[int64][]graph.MemoryRef
	lastLimit int
}

func newFakeReader() *fakeReader {
	return &fakeReader{entities: map[int64]graph.Entity{}, evidence: map[int64][]graph.MemoryRef{}}
}

func (f *fakeReader) add(id int64, typ graph.EntityType, name string, mentions int) {
	f.entities[id] = graph.Entity{ID: id, Name: name, Type: typ, Project: "demo", Mentions: mentions}
}

func (f *fakeReader) relate(id, source, target int64, predicate string) {
	f.relations = append(f.relations, graph.Relation{
		ID: id, SourceID: source, TargetID: target, Predicate: predicate,
		SourceName: f.entities[source].Name, TargetName: f.entities[target].Name,
	})
}

func (f *fakeReader) invalidate(id int64) {
	at := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	for i := range f.relations {
		if f.relations[i].ID == id {
			f.relations[i].InvalidAt = &at
		}
	}
}

func (f *fakeReader) Entity(_ context.Context, id int64) (graph.Entity, error) {
	e, ok := f.entities[id]
	if !ok {
		return graph.Entity{}, graph.ErrNotFound
	}
	return e, nil
}

func (f *fakeReader) EntitiesByID(_ context.Context, ids []int64) ([]graph.Entity, error) {
	var out []graph.Entity
	for _, id := range ids {
		if e, ok := f.entities[id]; ok {
			out = append(out, e)
		}
	}
	return out, nil
}

func (f *fakeReader) EntitiesByKey(_ context.Context, project, key string) ([]graph.Entity, error) {
	var out []graph.Entity
	for _, e := range f.entities {
		if e.Mentions > 0 && graph.CanonicalName(e.Type, e.Name) == key && (project == "" || e.Project == project) {
			out = append(out, e)
		}
	}
	return out, nil
}

func (f *fakeReader) FindEntities(_ context.Context, flt EntityFilter) ([]graph.Entity, error) {
	f.lastLimit = flt.Limit
	var out []graph.Entity
	for _, e := range f.entities {
		if e.Mentions == 0 || (flt.Type != "" && e.Type != flt.Type) {
			continue
		}
		if flt.Text != "" && !strings.Contains(strings.ToLower(e.Name), strings.ToLower(flt.Text)) {
			continue
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Mentions != out[j].Mentions {
			return out[i].Mentions > out[j].Mentions
		}
		return out[i].Name < out[j].Name
	})
	if len(out) > flt.Limit {
		out = out[:flt.Limit]
	}
	return out, nil
}

func (f *fakeReader) RelationsOf(_ context.Context, ids []int64, includeInvalid bool) ([]graph.Relation, error) {
	wanted := map[int64]bool{}
	for _, id := range ids {
		wanted[id] = true
	}
	var out []graph.Relation
	for _, r := range f.relations {
		if !includeInvalid && !r.Active() {
			continue
		}
		if wanted[r.SourceID] || wanted[r.TargetID] {
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *fakeReader) Evidence(_ context.Context, id int64, limit int) ([]graph.MemoryRef, error) {
	refs := f.evidence[id]
	if len(refs) > limit {
		refs = refs[:limit]
	}
	return refs, nil
}

func (f *fakeReader) ActiveEdges(context.Context, string) ([]graph.Edge, error) {
	var out []graph.Edge
	for _, r := range f.relations {
		if r.Active() {
			out = append(out, graph.Edge{Source: r.SourceID, Target: r.TargetID})
		}
	}
	return out, nil
}

func (f *fakeReader) Stats(context.Context, string) (graph.Stats, error) {
	return graph.Stats{Entities: len(f.entities)}, nil
}

func nodeDepths(n graph.Neighborhood) map[int64]int {
	out := map[int64]int{}
	for _, node := range n.Nodes {
		out[node.ID] = node.Depth
	}
	return out
}

func relationIDs(rels []graph.Relation) []int64 {
	var out []int64
	for _, r := range rels {
		out = append(out, r.ID)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// chain builds 5 -> 1 -> 2 -> 3 -> 4, so node 1 has an incoming and an
// outgoing relation.
func chain() *fakeReader {
	f := newFakeReader()
	for id := int64(1); id <= 5; id++ {
		f.add(id, graph.TypeTool, string(rune('a'+id-1)), 1)
	}
	f.relate(10, 1, 2, "usa")
	f.relate(11, 2, 3, "usa")
	f.relate(12, 3, 4, "usa")
	f.relate(13, 5, 1, "usa")
	return f
}

func TestTraverseFollowsBothDirectionsUpToTheDepth(t *testing.T) {
	n, err := NewService(chain()).Traverse(context.Background(), 1, 2, 0)
	if err != nil {
		t.Fatalf("Traverse() error = %v", err)
	}
	if n.Seed.ID != 1 {
		t.Errorf("seed = %d, want 1", n.Seed.ID)
	}
	if want := map[int64]int{2: 1, 5: 1, 3: 2}; !reflect.DeepEqual(nodeDepths(n), want) {
		t.Errorf("node depths = %v, want %v", nodeDepths(n), want)
	}
	// Relation 12 reaches node 4, which is outside the traversal.
	if want := []int64{10, 11, 13}; !reflect.DeepEqual(relationIDs(n.Relations), want) {
		t.Errorf("relations = %v, want %v", relationIDs(n.Relations), want)
	}
	if n.Truncated {
		t.Error("Truncated = true, want false")
	}
	for i := 1; i < len(n.Nodes); i++ {
		if n.Nodes[i-1].Depth > n.Nodes[i].Depth {
			t.Errorf("nodes are not ordered by depth: %+v", n.Nodes)
		}
	}
}

func TestTraverseIgnoresInvalidatedRelations(t *testing.T) {
	f := chain()
	f.invalidate(10)

	n, err := NewService(f).Traverse(context.Background(), 1, 3, 0)
	if err != nil {
		t.Fatalf("Traverse() error = %v", err)
	}
	if want := map[int64]int{5: 1}; !reflect.DeepEqual(nodeDepths(n), want) {
		t.Errorf("node depths = %v, want %v", nodeDepths(n), want)
	}
}

func TestTraverseClampsTheDepth(t *testing.T) {
	tests := []struct {
		name  string
		depth int
		want  map[int64]int
	}{
		{"zero uses the default depth", 0, map[int64]int{2: 1, 5: 1, 3: 2}},
		{"a huge depth is capped but still walks the whole chain", 99, map[int64]int{2: 1, 5: 1, 3: 2, 4: 3}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n, err := NewService(chain()).Traverse(context.Background(), 1, tt.depth, 0)
			if err != nil {
				t.Fatalf("Traverse() error = %v", err)
			}
			if !reflect.DeepEqual(nodeDepths(n), tt.want) {
				t.Errorf("node depths = %v, want %v", nodeDepths(n), tt.want)
			}
		})
	}
}

func TestTraverseStopsAtTheNodeLimit(t *testing.T) {
	f := newFakeReader()
	f.add(1, graph.TypeProject, "hub", 1)
	for id := int64(2); id <= 6; id++ {
		f.add(id, graph.TypeTool, string(rune('a'+id)), 1)
		f.relate(id+10, 1, id, "usa")
	}

	n, err := NewService(f).Traverse(context.Background(), 1, 1, 3)
	if err != nil {
		t.Fatalf("Traverse() error = %v", err)
	}
	if len(n.Nodes) != 3 || !n.Truncated {
		t.Errorf("got %d nodes, truncated = %v; want 3 nodes and truncated", len(n.Nodes), n.Truncated)
	}
	reached := nodeDepths(n)
	for _, r := range n.Relations {
		if _, ok := reached[r.TargetID]; !ok {
			t.Errorf("relation %d points to a node outside the result", r.ID)
		}
	}
}

func TestTraverseUnknownSeed(t *testing.T) {
	_, err := NewService(chain()).Traverse(context.Background(), 404, 1, 0)
	if !errors.Is(err, graph.ErrNotFound) {
		t.Errorf("Traverse() error = %v, want graph.ErrNotFound", err)
	}
}

func TestResolve(t *testing.T) {
	f := newFakeReader()
	f.add(1, graph.TypeTool, "React.js", 3)
	f.add(2, graph.TypeLanguage, "Go", 5)
	f.add(3, graph.TypeTool, "go", 1)
	f.add(4, graph.TypeFile, "internal/store/Graph.go", 1)
	f.add(5, graph.TypeTool, "42", 1)
	svc := NewService(f)

	tests := []struct {
		name   string
		ref    string
		wantID int64
	}{
		{"a numeric reference is an id", "1", 1},
		{"a name matches ignoring spelling details", "reactjs", 1},
		{"a file path matches exactly", "./internal/store/Graph.go", 4},
		{"a number that is not an id falls back to the name", "42", 5},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, err := svc.Resolve(context.Background(), "", tt.ref)
			if err != nil {
				t.Fatalf("Resolve(%q) error = %v", tt.ref, err)
			}
			if e.ID != tt.wantID {
				t.Errorf("Resolve(%q) = entity %d, want %d", tt.ref, e.ID, tt.wantID)
			}
		})
	}

	t.Run("a name shared by two entities is ambiguous", func(t *testing.T) {
		_, err := svc.Resolve(context.Background(), "", "GO")
		var amb *AmbiguousError
		if !errors.As(err, &amb) {
			t.Fatalf("Resolve() error = %v, want *AmbiguousError", err)
		}
		// Candidates are ordered by mentions so the likeliest comes first.
		if len(amb.Candidates) != 2 || amb.Candidates[0].ID != 2 || amb.Candidates[1].ID != 3 {
			t.Errorf("candidates = %+v, want entities 2 then 3", amb.Candidates)
		}
		if !strings.Contains(err.Error(), "GO") {
			t.Errorf("error %q does not name the reference", err)
		}
	})

	t.Run("an unknown name is not found", func(t *testing.T) {
		_, err := svc.Resolve(context.Background(), "", "nope")
		if !errors.Is(err, graph.ErrNotFound) {
			t.Errorf("Resolve() error = %v, want graph.ErrNotFound", err)
		}
	})

	t.Run("a blank reference is not found", func(t *testing.T) {
		_, err := svc.Resolve(context.Background(), "", "  ")
		if !errors.Is(err, graph.ErrNotFound) {
			t.Errorf("Resolve() error = %v, want graph.ErrNotFound", err)
		}
	})
}

func TestSearch(t *testing.T) {
	f := newFakeReader()
	f.add(1, graph.TypeTool, "Redis", 2)
	f.add(2, graph.TypeTool, "React.js", 7)
	f.add(3, graph.TypeLanguage, "Rust", 9)
	svc := NewService(f)

	t.Run("filters by type and keeps the reader's order", func(t *testing.T) {
		got, err := svc.Search(context.Background(), EntityFilter{Type: graph.TypeTool, Text: "re"})
		if err != nil {
			t.Fatalf("Search() error = %v", err)
		}
		if len(got) != 2 || got[0].ID != 2 || got[1].ID != 1 {
			t.Errorf("Search() = %+v, want React.js then Redis", got)
		}
	})

	limits := []struct {
		name string
		in   int
		want int
	}{
		{"no limit uses the default", 0, DefaultLimit},
		{"a negative limit uses the default", -5, DefaultLimit},
		{"a huge limit is capped", 10_000, MaxLimit},
		{"a valid limit is kept", 7, 7},
	}
	for _, tt := range limits {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := svc.Search(context.Background(), EntityFilter{Limit: tt.in}); err != nil {
				t.Fatalf("Search() error = %v", err)
			}
			if f.lastLimit != tt.want {
				t.Errorf("reader received limit %d, want %d", f.lastLimit, tt.want)
			}
		})
	}

	t.Run("an unknown type is rejected", func(t *testing.T) {
		_, err := svc.Search(context.Background(), EntityFilter{Type: "gadget"})
		if err == nil || !strings.Contains(err.Error(), "gadget") {
			t.Errorf("Search() error = %v, want one naming the type", err)
		}
	})
}

func TestEntityDetailShowsActiveRelationsAndEvidence(t *testing.T) {
	f := chain()
	f.invalidate(13)
	f.evidence[1] = []graph.MemoryRef{{ID: "obs-1", Ref: 7, Title: "note"}}

	d, err := NewService(f).Entity(context.Background(), 1)
	if err != nil {
		t.Fatalf("Entity() error = %v", err)
	}
	if d.Entity.ID != 1 {
		t.Errorf("entity = %d, want 1", d.Entity.ID)
	}
	if want := []int64{10}; !reflect.DeepEqual(relationIDs(d.Relations), want) {
		t.Errorf("relations = %v, want %v", relationIDs(d.Relations), want)
	}
	if len(d.Evidence) != 1 || d.Evidence[0].Ref != 7 {
		t.Errorf("evidence = %+v, want the memory with ref 7", d.Evidence)
	}
}

func TestHistoryIncludesInvalidatedRelations(t *testing.T) {
	f := chain()
	f.invalidate(13)

	got, err := NewService(f).History(context.Background(), 1)
	if err != nil {
		t.Fatalf("History() error = %v", err)
	}
	if want := []int64{10, 13}; !reflect.DeepEqual(relationIDs(got), want) {
		t.Errorf("history = %v, want %v", relationIDs(got), want)
	}

	if _, err := NewService(f).History(context.Background(), 404); !errors.Is(err, graph.ErrNotFound) {
		t.Errorf("History() of an unknown entity error = %v, want graph.ErrNotFound", err)
	}
}

func TestCommunities(t *testing.T) {
	f := newFakeReader()
	f.add(1, graph.TypeTool, "a", 1)
	f.add(2, graph.TypeTool, "b", 9)
	f.add(3, graph.TypeTool, "c", 4)
	f.add(4, graph.TypeTool, "d", 1)
	f.add(5, graph.TypeTool, "e", 1)
	f.add(6, graph.TypeTool, "lonely", 1)
	f.relate(10, 1, 2, "usa")
	f.relate(11, 2, 3, "usa")
	f.relate(12, 4, 5, "usa")
	f.relate(13, 6, 1, "usa")
	f.invalidate(13)
	svc := NewService(f)

	got, err := svc.Communities(context.Background(), "", 0)
	if err != nil {
		t.Fatalf("Communities() error = %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("got %d communities, want 2", len(got))
	}
	var first []int64
	for _, e := range got[0].Members {
		first = append(first, e.ID)
	}
	// Largest community first; members by mentions, so the hub leads.
	if want := []int64{2, 3, 1}; !reflect.DeepEqual(first, want) {
		t.Errorf("first community = %v, want %v", first, want)
	}

	limited, err := svc.Communities(context.Background(), "", 1)
	if err != nil {
		t.Fatalf("Communities() error = %v", err)
	}
	if len(limited) != 1 {
		t.Errorf("got %d communities with limit 1, want 1", len(limited))
	}
}
