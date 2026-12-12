package ingest

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/Edcko/Mneme/internal/graph"
)

var judgedAt = time.Date(2026, 12, 11, 8, 0, 0, 0, time.UTC)

// judged is a link a judge settled, as the source reports it.
func judged(id, kind, source, target string) Link {
	return Link{
		ID: id, Kind: kind, Status: StatusJudged, Source: source, Target: target,
		Confidence: 0.9, Reason: "because", UpdatedAt: judgedAt,
	}
}

func linkIDs(links []graph.Link) []string {
	ids := []string{}
	for _, l := range links {
		ids = append(ids, l.ID)
	}
	return ids
}

func TestRunKeepsOnlyJudgedLinksBetweenStoredMemories(t *testing.T) {
	deleted := mem("gone", "four")
	deleted.Deleted = true
	nameless := mem("", "five")

	pending := judged("pending", "related", "a", "b")
	pending.Status = "pending"

	src := &fakeSource{
		mems: []Memory{mem("a", "one"), mem("b", "two"), mem("c", "three"), deleted, nameless},
		links: []Link{
			judged("related", "related", "a", "b"),
			judged("compatible", "compatible", "b", "c"),
			judged("scoped", "scoped", "a", "c"),
			judged("conflict", "conflicts_with", "c", "a"),
			judged("supersedes", "supersedes", "c", "b"),
			pending,
			judged("unrelated", "not_conflict", "a", "b"),
			judged("unknown", "resembles", "a", "b"),
			judged("", "related", "a", "c"),
			judged("self", "related", "a", "a"),
			judged("dangling", "related", "a", "nowhere"),
			judged("to-deleted", "related", "a", "gone"),
			judged("from-deleted", "supersedes", "gone", "a"),
			judged("no-end", "related", "a", ""),
		},
	}
	g := newFakeGraph()

	// The memory without an identity fails, as before; the links do not.
	r, err := NewService(src, fakeExtractor{"v1"}, g).Run(context.Background(), Options{})
	if !errors.Is(err, ErrPartial) {
		t.Fatalf("Run() error = %v, want ErrPartial for the memory without an id", err)
	}

	want := []string{"compatible", "conflict", "related", "scoped", "supersedes"}
	if got := linkIDs(g.links); !reflect.DeepEqual(got, want) {
		t.Fatalf("kept links = %v\nwant         %v", got, want)
	}
	if r.Links != 5 || r.LinksChanged != 5 {
		t.Errorf("report = %+v, want 5 links and 5 changed", r)
	}
	// A deleted memory supersedes nobody.
	for _, s := range g.superseded {
		if s == "a<-gone" {
			t.Error("a deleted memory superseded a live one")
		}
	}
}

func TestRunMirrorsTheKeptLinks(t *testing.T) {
	src := &fakeSource{
		mems:  []Memory{mem("a", "one"), mem("b", "two"), mem("c", "three")},
		links: []Link{judged("l2", "related", "b", "c"), judged("l1", "compatible", "a", "b")},
	}
	g := newFakeGraph()
	svc := NewService(src, fakeExtractor{"v1"}, g)

	first := run(t, svc, Options{Project: "demo"})

	want := []graph.Link{
		{ID: "l1", Kind: graph.LinkCompatible, Source: "a", Target: "b", Project: "demo", Confidence: 0.9, Reason: "because", JudgedAt: judgedAt},
		{ID: "l2", Kind: graph.LinkRelated, Source: "b", Target: "c", Project: "demo", Confidence: 0.9, Reason: "because", JudgedAt: judgedAt},
	}
	if !reflect.DeepEqual(g.links, want) {
		t.Fatalf("stored links = %+v\nwant           %+v", g.links, want)
	}
	if g.linkScope != "demo" {
		t.Errorf("links stored for scope %q, want demo", g.linkScope)
	}
	if first.Links != 2 || first.LinksChanged != 2 {
		t.Errorf("first run = %+v, want 2 links, 2 changed", first)
	}

	if again := run(t, svc, Options{Project: "demo"}); again.Links != 2 || again.LinksChanged != 0 {
		t.Errorf("unchanged run = %+v, want 2 links and none changed", again)
	}

	src.links = src.links[:1]
	third := run(t, svc, Options{Project: "demo"})
	if got := linkIDs(g.links); !reflect.DeepEqual(got, []string{"l2"}) || third.LinksChanged != 1 {
		t.Errorf("after a link left the source: links = %v, report = %+v, want only l2 and 1 changed", got, third)
	}
}

func TestRunSupersedesTheOlderMemoryOfAJudgedLink(t *testing.T) {
	src := &fakeSource{mems: []Memory{mem("old", "one"), mem("new", "two")}}
	g := newFakeGraph()
	svc := NewService(src, fakeExtractor{"v1"}, g)
	run(t, svc, Options{})

	src.links = []Link{judged("l1", "supersedes", "new", "old")}
	r := run(t, svc, Options{})

	if r.Superseded != 1 || r.Applied != 0 || r.Unchanged != 1 || r.Retired != 0 || r.RelationsInvalidated != 1 {
		t.Errorf("report = %+v, want 1 superseded, 1 unchanged, 1 relation invalidated", r)
	}
	if want := []string{"old<-new"}; !reflect.DeepEqual(g.superseded, want) {
		t.Fatalf("superseded = %v, want %v", g.superseded, want)
	}
	if !g.supersededAt[0].Equal(judgedAt) {
		t.Errorf("superseded at %v, want the time of the judgment %v", g.supersededAt[0], judgedAt)
	}
	if len(g.retired) != 0 {
		t.Errorf("retired %v: a superseded memory must stay stored for recall", g.retired)
	}

	if again := run(t, svc, Options{}); again.Superseded != 0 || again.Applied != 0 || again.Unchanged != 2 {
		t.Errorf("unchanged run = %+v, want 2 unchanged and nothing written", again)
	}

	// Without the link the memory contributes facts again.
	src.links = nil
	back := run(t, svc, Options{})
	if back.Applied != 1 || back.Superseded != 0 {
		t.Errorf("after the link left: report = %+v, want 1 applied", back)
	}
	if want := []string{"old", "new", "old"}; !reflect.DeepEqual(g.applied, want) {
		t.Errorf("applied memories = %v, want %v", g.applied, want)
	}
}

func TestRunDatesASupersessionWithoutATimeAtTheRun(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	src := &fakeSource{mems: []Memory{mem("a", "one"), mem("b", "two")}}
	// The source itself says b was replaced, and gives no time.
	src.mems[1].SupersededBy = "a"
	g := newFakeGraph()
	svc := NewService(src, fakeExtractor{"v1"}, g)
	svc.Now = func() time.Time { return now }

	r := run(t, svc, Options{})

	if r.Applied != 1 || r.Superseded != 1 {
		t.Errorf("report = %+v, want 1 applied and 1 superseded", r)
	}
	if want := []string{"b<-a"}; !reflect.DeepEqual(g.superseded, want) || !g.supersededAt[0].Equal(now) {
		t.Errorf("superseded = %v at %v, want %v at %v", g.superseded, g.supersededAt, want, now)
	}
}

func TestRunChoosesWhoSupersedesWhom(t *testing.T) {
	later := judgedAt.Add(time.Hour)
	at := func(l Link, when time.Time) Link { l.UpdatedAt = when; return l }

	tests := []struct {
		name  string
		links []Link
		want  []string
	}{
		{
			name:  "a chain supersedes every older memory",
			links: []Link{judged("l1", "supersedes", "c", "b"), judged("l2", "supersedes", "b", "a")},
			want:  []string{"a<-b", "b<-c"},
		},
		{
			name:  "the latest judgment wins when two memories replace the same one",
			links: []Link{at(judged("l1", "supersedes", "c", "a"), later), judged("l2", "supersedes", "b", "a")},
			want:  []string{"a<-c"},
		},
		{
			name:  "two memories that supersede each other supersede nobody",
			links: []Link{judged("l1", "supersedes", "a", "b"), judged("l2", "supersedes", "b", "a")},
			want:  nil,
		},
		{
			name: "a longer loop supersedes nobody",
			links: []Link{
				judged("l1", "supersedes", "a", "b"), judged("l2", "supersedes", "b", "c"), judged("l3", "supersedes", "c", "a"),
			},
			want: nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := &fakeSource{mems: []Memory{mem("a", "one"), mem("b", "two"), mem("c", "three")}, links: tt.links}
			g := newFakeGraph()

			run(t, NewService(src, fakeExtractor{"v1"}, g), Options{})

			if !reflect.DeepEqual(g.superseded, tt.want) {
				t.Errorf("superseded = %v, want %v", g.superseded, tt.want)
			}
			if got := len(g.links); got != len(tt.links) {
				t.Errorf("stored %d links, want all %d kept as links", got, len(tt.links))
			}
		})
	}
}

func TestRunRecordsWhenItFinished(t *testing.T) {
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	newService := func(src *fakeSource, g *fakeGraph) *Service {
		svc := NewService(src, fakeExtractor{"v1"}, g)
		svc.Now = func() time.Time { return now }
		return svc
	}

	t.Run("a finished run is recorded for its scope", func(t *testing.T) {
		g := newFakeGraph()
		run(t, newService(&fakeSource{mems: []Memory{mem("a", "one")}}, g), Options{Project: "demo"})
		if want := []mark{{"demo", now}}; !reflect.DeepEqual(g.marks, want) {
			t.Errorf("marks = %+v, want %+v", g.marks, want)
		}
	})

	t.Run("a run that finished with failing memories is recorded too", func(t *testing.T) {
		g := newFakeGraph()
		g.failOn = "a"
		_, err := newService(&fakeSource{mems: []Memory{mem("a", "one"), mem("b", "two")}}, g).Run(context.Background(), Options{})
		if !errors.Is(err, ErrPartial) {
			t.Fatalf("Run() error = %v, want ErrPartial", err)
		}
		if len(g.marks) != 1 {
			t.Errorf("marks = %+v, want one", g.marks)
		}
	})

	t.Run("a run that could not read the source is not recorded", func(t *testing.T) {
		g := newFakeGraph()
		if _, err := newService(&fakeSource{err: errors.New("engram not found")}, g).Run(context.Background(), Options{}); err == nil {
			t.Fatal("Run() error = nil, want the source error")
		}
		if len(g.marks) != 0 || g.links != nil {
			t.Errorf("a failed read wrote marks %+v and links %+v", g.marks, g.links)
		}
	})

	t.Run("a refused empty snapshot is not recorded and keeps the links", func(t *testing.T) {
		g := newFakeGraph()
		src := &fakeSource{
			mems:  []Memory{mem("a", "one"), mem("b", "two")},
			links: []Link{judged("l1", "related", "a", "b")},
		}
		svc := newService(src, g)
		run(t, svc, Options{})

		src.mems, src.links = nil, nil
		if _, err := svc.Run(context.Background(), Options{}); !errors.Is(err, ErrEmptySnapshot) {
			t.Fatalf("Run() error = %v, want ErrEmptySnapshot", err)
		}
		if len(g.marks) != 1 || len(g.links) != 1 {
			t.Errorf("after a refused empty snapshot: marks = %+v, links = %+v, want the ones of the first run", g.marks, g.links)
		}
	})
}
