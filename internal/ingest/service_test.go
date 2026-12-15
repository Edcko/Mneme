package ingest

import (
	"context"
	"errors"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/Edcko/Mneme/v2/internal/extract"
	"github.com/Edcko/Mneme/v2/internal/graph"
)

type fakeSource struct {
	mems     []Memory
	links    []Link
	warnings []string
	err      error
}

func (f *fakeSource) Snapshot(context.Context, string) (Snapshot, error) {
	return Snapshot{Memories: f.mems, Links: f.links, Warnings: f.warnings}, f.err
}

// fakeExtractor reports the whole text as a single tool entity.
type fakeExtractor struct{ version string }

func (f fakeExtractor) Version() string { return f.version }

func (f fakeExtractor) Extract(text string) extract.Result {
	return extract.Result{Entities: []extract.Entity{{Name: text, Type: graph.TypeTool}}}
}

// fakeGraph records the writes it receives and honors Apply's idempotency.
type fakeGraph struct {
	fingerprints map[string]string
	applied      []string
	retired      []string
	retiredAt    []time.Time
	// superseded holds "older<-newer" for every memory written as replaced.
	superseded   []string
	supersededAt []time.Time
	links        []graph.Link
	linkScope    string
	marks        []mark
	failOn       string
	// outside is what OutsideReplacements answers; outsideAsked records the
	// projects it was asked for.
	outside      []graph.Link
	outsideAsked []string
	outsideErr   error
}

// mark is one recorded end of a run.
type mark struct {
	project string
	at      time.Time
}

func newFakeGraph() *fakeGraph { return &fakeGraph{fingerprints: map[string]string{}} }

func (g *fakeGraph) Fingerprints(context.Context, string) (map[string]string, error) {
	out := make(map[string]string, len(g.fingerprints))
	for id, fp := range g.fingerprints {
		out[id] = fp
	}
	return out, nil
}

func (g *fakeGraph) Apply(_ context.Context, m Memory, fingerprint string, d Derived) (Applied, error) {
	if m.ID == g.failOn {
		return Applied{}, errors.New("disk full")
	}
	if g.fingerprints[m.ID] == fingerprint {
		return Applied{Unchanged: true}, nil
	}
	g.fingerprints[m.ID] = fingerprint
	g.applied = append(g.applied, m.ID)
	return Applied{RelationsAdded: len(d.Entities)}, nil
}

func (g *fakeGraph) Retire(_ context.Context, memoryID string, at time.Time) (Applied, error) {
	delete(g.fingerprints, memoryID)
	g.retired = append(g.retired, memoryID)
	g.retiredAt = append(g.retiredAt, at)
	return Applied{RelationsInvalidated: 1}, nil
}

func (g *fakeGraph) Supersede(_ context.Context, m Memory, fingerprint string, at time.Time) (Applied, error) {
	if m.ID == g.failOn {
		return Applied{}, errors.New("disk full")
	}
	if g.fingerprints[m.ID] == fingerprint {
		return Applied{Unchanged: true}, nil
	}
	g.fingerprints[m.ID] = fingerprint
	g.superseded = append(g.superseded, m.ID+"<-"+m.SupersededBy)
	g.supersededAt = append(g.supersededAt, at)
	return Applied{RelationsInvalidated: 1}, nil
}

// SetLinks replaces the stored links and counts the ones added, changed or
// removed.
func (g *fakeGraph) SetLinks(_ context.Context, project string, links []graph.Link) (int, error) {
	before := map[string]graph.Link{}
	for _, l := range g.links {
		before[l.ID] = l
	}
	changed := 0
	for _, l := range links {
		if old, ok := before[l.ID]; !ok || old != l {
			changed++
		}
		delete(before, l.ID)
	}
	changed += len(before)
	g.links = links
	g.linkScope = project
	return changed, nil
}

func (g *fakeGraph) OutsideReplacements(_ context.Context, project string) ([]graph.Link, error) {
	g.outsideAsked = append(g.outsideAsked, project)
	return g.outside, g.outsideErr
}

func (g *fakeGraph) MarkIngested(_ context.Context, project string, at time.Time) error {
	g.marks = append(g.marks, mark{project, at})
	return nil
}

func mem(id, content string) Memory {
	return Memory{ID: id, Project: "demo", Title: "note " + id, Content: content}
}

func run(t *testing.T, svc *Service, o Options) Report {
	t.Helper()
	r, err := svc.Run(context.Background(), o)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	return r
}

func TestRunTwiceWithoutSourceChangesModifiesNothing(t *testing.T) {
	src := &fakeSource{mems: []Memory{mem("a", "one"), mem("b", "two")}}
	g := newFakeGraph()
	svc := NewService(src, fakeExtractor{"v1"}, g)

	first := run(t, svc, Options{})
	if first.Scanned != 2 || first.Applied != 2 || first.Unchanged != 0 {
		t.Fatalf("first run = %+v, want 2 scanned and 2 applied", first)
	}

	second := run(t, svc, Options{})
	if second.Applied != 0 || second.Unchanged != 2 || second.Retired != 0 {
		t.Errorf("second run = %+v, want 2 unchanged and nothing else", second)
	}
	if want := []string{"a", "b"}; !reflect.DeepEqual(g.applied, want) {
		t.Errorf("applied memories = %v, want %v", g.applied, want)
	}
}

func TestRunDerivesAChangedMemoryAgain(t *testing.T) {
	src := &fakeSource{mems: []Memory{mem("a", "one"), mem("b", "two")}}
	g := newFakeGraph()
	svc := NewService(src, fakeExtractor{"v1"}, g)
	run(t, svc, Options{})

	src.mems[1].Content = "two, revised"
	r := run(t, svc, Options{})

	if r.Applied != 1 || r.Unchanged != 1 {
		t.Errorf("report = %+v, want 1 applied and 1 unchanged", r)
	}
	if want := []string{"a", "b", "b"}; !reflect.DeepEqual(g.applied, want) {
		t.Errorf("applied memories = %v, want %v", g.applied, want)
	}
}

func TestRunDerivesEverythingAgainWhenTheExtractorChanges(t *testing.T) {
	src := &fakeSource{mems: []Memory{mem("a", "one"), mem("b", "two")}}
	g := newFakeGraph()
	run(t, NewService(src, fakeExtractor{"v1"}, g), Options{})

	r := run(t, NewService(src, fakeExtractor{"v2"}, g), Options{})

	if r.Applied != 2 || r.Unchanged != 0 {
		t.Errorf("report = %+v, want 2 applied", r)
	}
}

func TestRunRetiresMemoriesThatStoppedBeingLive(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	tests := []struct {
		name   string
		change func(src *fakeSource)
	}{
		{"soft-deleted in the source", func(src *fakeSource) { src.mems[1].Deleted = true }},
		{"absent from the snapshot", func(src *fakeSource) { src.mems = src.mems[:1] }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := &fakeSource{mems: []Memory{mem("a", "one"), mem("b", "two")}}
			g := newFakeGraph()
			svc := NewService(src, fakeExtractor{"v1"}, g)
			svc.Now = func() time.Time { return now }
			run(t, svc, Options{})

			tt.change(src)
			r := run(t, svc, Options{})

			if r.Retired != 1 || r.Applied != 0 || r.RelationsInvalidated != 1 {
				t.Errorf("report = %+v, want exactly 1 retired", r)
			}
			if want := []string{"b"}; !reflect.DeepEqual(g.retired, want) {
				t.Errorf("retired = %v, want %v", g.retired, want)
			}
			if !g.retiredAt[0].Equal(now) {
				t.Errorf("retired at %v, want %v", g.retiredAt[0], now)
			}
			if _, still := g.fingerprints["b"]; still {
				t.Error("the retired memory still has a fingerprint")
			}
		})
	}
}

func TestRunNeverRetiresOnAnEmptySnapshotUnlessAllowed(t *testing.T) {
	src := &fakeSource{mems: []Memory{mem("a", "one"), mem("b", "two")}}
	g := newFakeGraph()
	svc := NewService(src, fakeExtractor{"v1"}, g)
	run(t, svc, Options{})

	src.mems = nil
	_, err := svc.Run(context.Background(), Options{})
	if !errors.Is(err, ErrEmptySnapshot) {
		t.Fatalf("Run() error = %v, want ErrEmptySnapshot", err)
	}
	if len(g.retired) != 0 || len(g.fingerprints) != 2 {
		t.Fatalf("an empty snapshot retired %v", g.retired)
	}

	r := run(t, svc, Options{AllowEmpty: true})
	sort.Strings(g.retired)
	if r.Retired != 2 || !reflect.DeepEqual(g.retired, []string{"a", "b"}) {
		t.Errorf("report = %+v, retired = %v, want both retired", r, g.retired)
	}
}

func TestRunOnAnEmptySourceAndEmptyGraphIsNotAnError(t *testing.T) {
	r := run(t, NewService(&fakeSource{}, fakeExtractor{"v1"}, newFakeGraph()), Options{})
	if r.Scanned+r.Applied+r.Unchanged+r.Retired+r.Failed != 0 {
		t.Errorf("report = %+v, want zero counts", r)
	}
}

func TestRunContinuesAfterOneMemoryFails(t *testing.T) {
	src := &fakeSource{mems: []Memory{mem("a", "one"), mem("b", "two"), mem("c", "three")}}
	g := newFakeGraph()
	g.failOn = "b"

	r, err := NewService(src, fakeExtractor{"v1"}, g).Run(context.Background(), Options{})

	if !errors.Is(err, ErrPartial) {
		t.Fatalf("Run() error = %v, want ErrPartial", err)
	}
	if r.Applied != 2 || r.Failed != 1 {
		t.Errorf("report = %+v, want 2 applied and 1 failed", r)
	}
	if len(r.Failures) != 1 || r.Failures[0] == "" {
		t.Errorf("failures = %v, want one message", r.Failures)
	}
	if want := []string{"a", "c"}; !reflect.DeepEqual(g.applied, want) {
		t.Errorf("applied memories = %v, want %v", g.applied, want)
	}
}

func TestRunReturnsTheSourceErrorWithoutWriting(t *testing.T) {
	boom := errors.New("engram not found")
	g := newFakeGraph()
	g.fingerprints["a"] = "x"

	_, err := NewService(&fakeSource{err: boom}, fakeExtractor{"v1"}, g).Run(context.Background(), Options{})

	if !errors.Is(err, boom) {
		t.Fatalf("Run() error = %v, want the source error", err)
	}
	if len(g.applied) != 0 || len(g.retired) != 0 {
		t.Errorf("writes happened after a source failure: applied %v, retired %v", g.applied, g.retired)
	}
}

func TestRunStopsWhenTheContextIsCancelled(t *testing.T) {
	src := &fakeSource{mems: []Memory{mem("a", "one"), mem("b", "two")}}
	g := newFakeGraph()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := NewService(src, fakeExtractor{"v1"}, g).Run(ctx, Options{})

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Run() error = %v, want context.Canceled", err)
	}
	if len(g.applied) != 0 {
		t.Errorf("applied %v after cancellation", g.applied)
	}
}

func TestFingerprintChangesWithWhatDrivesExtraction(t *testing.T) {
	base := Memory{ID: "a", Project: "demo", Title: "title", Content: "content"}
	fp := Fingerprint("v1", base)

	same := base
	same.UpdatedAt = time.Now()
	same.Ref = 99
	if Fingerprint("v1", same) != fp {
		t.Error("fields that do not affect extraction changed the fingerprint")
	}

	changes := map[string]func(m *Memory){
		"title":       func(m *Memory) { m.Title = "other" },
		"content":     func(m *Memory) { m.Content = "other" },
		"project":     func(m *Memory) { m.Project = "other" },
		"type":        func(m *Memory) { m.Type = "decision" },
		"replacement": func(m *Memory) { m.SupersededBy = "b" },
	}
	for name, change := range changes {
		m := base
		change(&m)
		if Fingerprint("v1", m) == fp {
			t.Errorf("changing the %s kept the fingerprint", name)
		}
	}
	if Fingerprint("v2", base) == fp {
		t.Error("changing the extractor version kept the fingerprint")
	}
	// Field boundaries matter: moving text between fields must not collide.
	a := Memory{Title: "ab", Content: "c"}
	b := Memory{Title: "a", Content: "bc"}
	if Fingerprint("v1", a) == Fingerprint("v1", b) {
		t.Error("memories with shifted field boundaries share a fingerprint")
	}
}
