package recall

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Edcko/Mneme/v2/internal/graph"
	"github.com/Edcko/Mneme/v2/internal/ingest"
)

// journalDoc is a journal memory: no project, no number.
func journalDoc(id, title, content string, age time.Duration) graph.Document {
	d := doc(id, 0, title, content, age)
	d.Source = graph.SourceJournal
	return d
}

func TestRecallListsNewestWithoutQuestion(t *testing.T) {
	s := newStore()
	a1 := journalDoc("journal:turn:a", "sube el volumen", "heard: sube el volumen", time.Hour)
	a2 := journalDoc("journal:turn:b", "otra cosa", "heard: otra cosa", 2*time.Hour)
	s.add(a1, a2)
	s.search = []graph.Document{a1, a2}
	svc := newService(t, s, nil)

	since := t0.Add(-3 * time.Hour)
	until := t0
	a := mustRecall(t, svc, Request{Since: since, Until: until, Source: graph.SourceJournal, Project: "mneme", Limit: 2})

	if len(s.queries) != 1 {
		t.Fatalf("queries = %d, want 1", len(s.queries))
	}
	want := DocumentQuery{
		Projects: []string{"mneme"}, Source: graph.SourceJournal, Since: since, Until: until,
		Newest: true, Limit: 2 * searchFactor,
	}
	if q := s.queries[0]; !reflect.DeepEqual(q, want) {
		t.Errorf("query = %+v, want %+v", q, want)
	}
	if got := ids(a.Memories); !reflect.DeepEqual(got, []string{"journal:turn:a", "journal:turn:b"}) {
		t.Errorf("memories = %v", got)
	}
	if a.Terms == nil || len(a.Terms) != 0 || a.Entities == nil || len(a.Entities) != 0 {
		t.Errorf("terms = %#v, entities = %#v; want empty, not nil", a.Terms, a.Entities)
	}
	if a.Memories[0].Excerpt != "heard: sube el volumen" {
		t.Errorf("excerpt = %q", a.Memories[0].Excerpt)
	}
}

func TestRecallListingExcerptIsTheBeginning(t *testing.T) {
	s := newStore()
	long := journalDoc("journal:turn:a", "t", strings.Repeat("palabra\n", 200), 0)
	s.search = []graph.Document{long}
	a := mustRecall(t, newService(t, s, nil), Request{Source: graph.SourceJournal})
	e := a.Memories[0].Excerpt
	if strings.Contains(e, "\n") || !strings.HasPrefix(e, "palabra palabra") || !strings.HasSuffix(e, ellipsis) {
		t.Errorf("excerpt = %q", e)
	}
}

func TestRecallListingAddsNothingThroughEntities(t *testing.T) {
	s := newStore()
	s.addEntity("plan", graph.Entity{ID: 1, Name: "plan", Type: graph.TypeConcept, Project: "mneme"})
	s.evidence[1] = []graph.MemoryRef{{ID: "x", Ref: 1, UpdatedAt: t0}}
	s.add(doc("x", 1, "X", "x", 0))
	a := mustRecall(t, newService(t, s, nil), Request{Question: "que es lo de la", Since: t0.Add(-time.Hour)})
	if len(a.Entities) != 0 || len(a.Memories) != 0 || len(s.keys) != 0 {
		t.Errorf("listing used entities: %+v %v keys %v", a.Entities, ids(a.Memories), s.keys)
	}
	if !reflect.DeepEqual(a.Terms, []string{}) {
		t.Errorf("terms = %#v", a.Terms)
	}
}

func TestRecallWithoutTermsNeedsAListing(t *testing.T) {
	s := newStore()
	_, err := newService(t, s, nil).Recall(context.Background(), Request{Question: "que es lo de la"})
	if !errors.Is(err, ErrNoTerms) || s.calls != 0 {
		t.Errorf("error = %v, calls = %d; want ErrNoTerms and no reads", err, s.calls)
	}
}

func TestRecallWindowAndSourceReachTheQuery(t *testing.T) {
	s := newStore()
	since, until := t0.Add(-time.Hour), t0
	mustRecall(t, newService(t, s, nil), Request{Question: "plan", Since: since, Until: until, Source: graph.SourceEngram})
	q := s.queries[0]
	if q.Source != graph.SourceEngram || !q.Since.Equal(since) || !q.Until.Equal(until) || q.Newest {
		t.Errorf("query = %+v", q)
	}
	if !reflect.DeepEqual(q.Prefixes, []string{"plan"}) {
		t.Errorf("prefixes = %v", q.Prefixes)
	}
}

func TestRecallDropsWhatLiesOutsideTheWindowOrSource(t *testing.T) {
	since, until := t0.Add(-2*time.Hour), t0.Add(-time.Hour)
	inside := doc("in", 1, "In", "x", 90*time.Minute)

	t.Run("a replacement outside the window", func(t *testing.T) {
		s := newStore()
		old := doc("old", 2, "Old", "x", 100*time.Minute)
		old.SupersededBy = "new"
		s.add(old, doc("new", 3, "New", "x", 0))
		s.search = []graph.Document{old, inside}
		a := mustRecall(t, newService(t, s, nil), Request{Question: "plan", Since: since, Until: until})
		if got := ids(a.Memories); !reflect.DeepEqual(got, []string{"in"}) {
			t.Errorf("memories = %v", got)
		}
	})

	t.Run("a replacement of another source", func(t *testing.T) {
		s := newStore()
		old := doc("old", 2, "Old", "x", 100*time.Minute)
		old.SupersededBy = "new"
		s.add(old, journalDoc("new", "New", "x", 90*time.Minute))
		s.search = []graph.Document{old}
		a := mustRecall(t, newService(t, s, nil), Request{Question: "plan", Source: graph.SourceEngram})
		if len(a.Memories) != 0 {
			t.Errorf("memories = %v", ids(a.Memories))
		}
	})

	t.Run("a memory added through entities", func(t *testing.T) {
		s := newStore()
		s.addEntity("plan", graph.Entity{ID: 1, Name: "plan", Type: graph.TypeConcept, Project: "mneme"})
		late := doc("late", 4, "Late", "x", 0)
		other := journalDoc("other", "Other", "x", 90*time.Minute)
		s.add(late, other, inside)
		s.evidence[1] = []graph.MemoryRef{late.MemoryRef, other.MemoryRef, inside.MemoryRef}
		a := mustRecall(t, newService(t, s, nil), Request{Question: "plan", Since: since, Until: until, Source: graph.SourceEngram, Limit: 3})
		if got := ids(a.Memories); !reflect.DeepEqual(got, []string{"in"}) {
			t.Errorf("memories = %v", got)
		}
	})

	t.Run("the limit applies to what is left", func(t *testing.T) {
		s := newStore()
		s.search = []graph.Document{doc("late", 4, "Late", "x", 0), inside, doc("in2", 5, "In2", "x", 100*time.Minute)}
		a := mustRecall(t, newService(t, s, nil), Request{Question: "plan", Since: since, Until: until, Limit: 2})
		if got := ids(a.Memories); !reflect.DeepEqual(got, []string{"in", "in2"}) {
			t.Errorf("memories = %v", got)
		}
	})

	t.Run("since later than until is empty, not an error", func(t *testing.T) {
		s := newStore()
		s.search = []graph.Document{inside}
		a := mustRecall(t, newService(t, s, nil), Request{Question: "plan", Since: until, Until: since})
		if len(a.Memories) != 0 {
			t.Errorf("memories = %v", ids(a.Memories))
		}
	})
}

func TestRecallJournalSourceHasNoEntities(t *testing.T) {
	s := newStore()
	s.addEntity("plan", graph.Entity{ID: 1, Name: "plan", Type: graph.TypeConcept, Project: "mneme"})
	s.evidence[1] = []graph.MemoryRef{{ID: "x", Ref: 1, UpdatedAt: t0}}
	s.add(journalDoc("x", "X", "x", 0))
	a := mustRecall(t, newService(t, s, nil), Request{Question: "plan", Source: graph.SourceJournal})
	if len(a.Entities) != 0 || len(a.Memories) != 0 || len(s.keys) != 0 {
		t.Errorf("entities = %+v, memories = %v, keys = %v", a.Entities, ids(a.Memories), s.keys)
	}
}

func TestRecallMemoriesCarrySourceAndPrivate(t *testing.T) {
	s := newStore()
	plain := doc("e", 1, "Engram one", "x", 0)
	private := journalDoc("j", "Mensaje enviado a una sesión", "sent to s: secret", time.Minute)
	private.Private = true
	s.search = []graph.Document{plain, private}
	a := mustRecall(t, newService(t, s, nil), Request{Question: "secret"})
	if m := a.Memories[0]; m.Source != graph.SourceEngram || m.Private {
		t.Errorf("default source: %+v", m)
	}
	m := a.Memories[1]
	if m.Source != graph.SourceJournal || !m.Private || m.Title != "Mensaje enviado a una sesión" || m.Excerpt != "sent to s: secret" {
		t.Errorf("private memory: %+v", m)
	}
}

func TestRecallEchoesWindowAndSource(t *testing.T) {
	s := newStore()
	svc := newService(t, s, nil)
	since := time.Date(2026, 12, 12, 8, 0, 0, 900, time.FixedZone("x", -6*3600))
	a := mustRecall(t, svc, Request{Question: "plan", Since: since, Source: graph.SourceJournal})
	if a.Since == nil || !a.Since.Equal(time.Date(2026, 12, 12, 14, 0, 0, 0, time.UTC)) || a.Since.Location() != time.UTC {
		t.Errorf("since = %v", a.Since)
	}
	if a.Until != nil || a.Source != graph.SourceJournal {
		t.Errorf("until = %v, source = %q", a.Until, a.Source)
	}
	a = mustRecall(t, svc, Request{Question: "plan"})
	if a.Since != nil || a.Until != nil || a.Source != "" {
		t.Errorf("open request echoed %v %v %q", a.Since, a.Until, a.Source)
	}
}

func TestRecallListingJSON(t *testing.T) {
	s := newStore()
	d := journalDoc("journal:turn:a", "Mensaje enviado a una sesión", "sent to s: hola", 0)
	d.Private = true
	s.search = []graph.Document{d}
	a := mustRecall(t, newService(t, s, nil), Request{Since: t0.Add(-time.Hour), Source: graph.SourceJournal})
	got, _ := json.Marshal(a)
	want := `{"question":"","since":"2026-12-12T09:00:00Z","source":"journal","terms":[],"entities":[],` +
		`"memories":[{"id":"journal:turn:a","ref":0,"title":"Mensaje enviado a una sesión","updated_at":"2026-12-12T10:00:00Z","source":"journal","private":true,"excerpt":"sent to s: hola"}],` +
		`"graph":{"memories":7,"ingested_at":"2026-12-12T10:00:00Z"}}`
	if string(got) != want {
		t.Errorf("JSON = %s\nwant   %s", got, want)
	}
}

// Freshness of the two sources.

func TestRecallFreshnessBySource(t *testing.T) {
	old := t0.Add(-time.Hour)
	tests := []struct {
		name        string
		req         Request
		noJournal   bool
		engramRuns  int
		journalRuns int
	}{
		{"both sources", Request{Question: "plan", Refresh: true}, false, 1, 1},
		{"engram only asked", Request{Question: "plan", Refresh: true, Source: graph.SourceEngram}, false, 1, 0},
		{"journal only asked", Request{Question: "plan", Refresh: true, Source: graph.SourceJournal}, false, 0, 1},
		{"a project", Request{Question: "plan", Refresh: true, Project: "mneme"}, false, 1, 0},
		{"no refresh", Request{Question: "plan"}, false, 0, 0},
		{"no journal", Request{Question: "plan", Refresh: true}, true, 1, 0},
		{"journal runs whatever the max age", Request{Question: "plan", Refresh: true, MaxAge: 24 * time.Hour}, false, 0, 1},
		{"listing refreshes too", Request{Refresh: true, Since: old}, false, 1, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newStore()
			s.stats = []graph.Stats{{Memories: 1, IngestedAt: &t0}}
			if tt.req.MaxAge == 0 {
				s.stats = []graph.Stats{{Memories: 1, IngestedAt: &old}}
			}
			var order []string
			engram := &fakeRefresher{onRun: func() { order = append(order, "engram") }}
			journal := &fakeRefresher{onRun: func() { order = append(order, "journal") }}
			svc := newService(t, s, engram)
			if !tt.noJournal {
				svc.Journal = journal
			}
			mustRecall(t, svc, tt.req)
			if len(engram.runs) != tt.engramRuns || len(journal.runs) != tt.journalRuns {
				t.Fatalf("runs engram %d journal %d, want %d and %d", len(engram.runs), len(journal.runs), tt.engramRuns, tt.journalRuns)
			}
			if tt.journalRuns == 1 && journal.runs[0] != (ingest.Options{AllowEmpty: true}) {
				t.Errorf("journal options = %+v", journal.runs[0])
			}
			if tt.engramRuns+tt.journalRuns == 2 && !reflect.DeepEqual(order, []string{"engram", "journal"}) {
				t.Errorf("order = %v", order)
			}
		})
	}
}

func TestRecallJournalFailures(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want string
	}{
		{"partial", ingest.ErrPartial, "the journal was read but some of it could not be stored: " + ingest.ErrPartial.Error()},
		{"other", errors.New("disk gone"), "the journal could not be read, so the answer comes from what was stored: disk gone"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc := newService(t, newStore(), nil)
			svc.Journal = &fakeRefresher{err: tt.err}
			a := mustRecall(t, svc, Request{Question: "plan", Refresh: true})
			if !reflect.DeepEqual(a.Warnings, []string{tt.want}) {
				t.Errorf("warnings = %q, want %q", a.Warnings, tt.want)
			}
		})
	}

	t.Run("a cancelled context is an error", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		s := newStore()
		svc := newService(t, s, nil)
		svc.Journal = &fakeRefresher{err: context.Canceled, onRun: cancel}
		_, err := svc.Recall(ctx, Request{Question: "plan", Refresh: true})
		if !errors.Is(err, context.Canceled) || len(s.queries) != 0 {
			t.Errorf("error = %v, queries = %d", err, len(s.queries))
		}
	})

	t.Run("the report's own warnings are not copied", func(t *testing.T) {
		svc := newService(t, newStore(), nil)
		svc.Journal = reportingRefresher{ingest.Report{Warnings: []string{"journal/x.jsonl line 3: bad"}}}
		a := mustRecall(t, svc, Request{Question: "plan", Refresh: true})
		if len(a.Warnings) != 0 {
			t.Errorf("warnings = %q", a.Warnings)
		}
	})
}

type reportingRefresher struct{ report ingest.Report }

func (r reportingRefresher) Run(context.Context, ingest.Options) (ingest.Report, error) {
	return r.report, nil
}

func TestRecallMissingRunWarningIsAboutEngram(t *testing.T) {
	const missing = "the graph has no finished ingestion run yet"
	for _, tt := range []struct {
		source string
		want   bool
	}{{"", true}, {graph.SourceEngram, true}, {graph.SourceJournal, false}} {
		s := newStore()
		s.stats = []graph.Stats{{}}
		a := mustRecall(t, newService(t, s, nil), Request{Question: "plan", Source: tt.source})
		if got := strings.Contains(strings.Join(a.Warnings, "|"), missing); got != tt.want {
			t.Errorf("source %q: warnings = %v", tt.source, a.Warnings)
		}
	}
}
