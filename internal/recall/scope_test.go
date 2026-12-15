package recall

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Edcko/Mneme/v2/internal/graph"
	"github.com/Edcko/Mneme/v2/internal/ingest"
)

// A project is named by voice or by a model: "Ákroa" must find the memories
// stored under "akroa" and under "ákroa".
func TestRecallProjectIgnoresCaseAndAccents(t *testing.T) {
	s := newStore()
	s.projects = []string{"akroa", "other", "ákroa"}
	s.addEntity("redis", graph.Entity{ID: 1, Name: "Redis", Type: graph.TypeTool, Project: "akroa", Mentions: 2})
	s.addEntity("redis", graph.Entity{ID: 2, Name: "Redis", Type: graph.TypeTool, Project: "ákroa", Mentions: 3})
	s.addEntity("redis", graph.Entity{ID: 3, Name: "Redis", Type: graph.TypeTool, Project: "other", Mentions: 50})
	s.statsBy = map[string]graph.Stats{
		"akroa": {Memories: 32, IngestedAt: &t0},
		"ákroa": {Memories: 81, IngestedAt: &t0},
	}

	a := mustRecall(t, newService(t, s, nil), Request{Question: "redis", Project: "Ákroa"})

	if got, want := s.queries[0].Projects, []string{"akroa", "ákroa"}; !reflect.DeepEqual(got, want) {
		t.Errorf("searched projects = %v, want %v", got, want)
	}
	want := []Entity{{Name: "Redis", Type: graph.TypeTool, Mentions: 5, Projects: []string{"akroa", "ákroa"}}}
	if !reflect.DeepEqual(a.Entities, want) {
		t.Errorf("entities = %+v\nwant       %+v", a.Entities, want)
	}
	if a.Project != "Ákroa" || len(a.Warnings) != 0 {
		t.Errorf("project = %q, warnings = %v; want the request's name and no warning", a.Project, a.Warnings)
	}
	if a.Graph.Memories != 113 {
		t.Errorf("graph memories = %d, want the 113 of both projects", a.Graph.Memories)
	}
}

func TestRecallUnknownProjectSearchesEveryProjectAndSaysSo(t *testing.T) {
	s := newStore()
	s.projects = []string{"mneme"}
	s.addEntity("redis", graph.Entity{ID: 1, Name: "Redis", Type: graph.TypeTool, Project: "mneme", Mentions: 2})
	s.statsBy = map[string]graph.Stats{"": {Memories: 40, IngestedAt: &t0}}

	a := mustRecall(t, newService(t, s, nil), Request{Question: "redis", Project: "nowhere"})

	if got := s.queries[0].Projects; len(got) != 0 {
		t.Errorf("searched projects = %v, want every project", got)
	}
	if len(a.Entities) != 1 || !reflect.DeepEqual(a.Entities[0].Projects, []string{"mneme"}) {
		t.Errorf("entities = %+v, want Redis with its project listed", a.Entities)
	}
	if len(a.Warnings) != 1 || !strings.Contains(a.Warnings[0], `no project is named "nowhere"`) {
		t.Errorf("warnings = %v, want one that names the unknown project", a.Warnings)
	}
	if a.Project != "nowhere" || a.Graph.Memories != 40 {
		t.Errorf("project = %q, graph = %+v; want the request's name and the whole graph", a.Project, a.Graph)
	}
}

func TestRecallRefreshesTheStaleProjectsTheNameMeans(t *testing.T) {
	old := t0.Add(-time.Hour)
	never := graph.Stats{Memories: 4}
	s := newStore()
	s.projects = []string{"akroa", "Akroa", "ákroa"}
	s.statsBy = map[string]graph.Stats{"akroa": {Memories: 1, IngestedAt: &t0}, "Akroa": never, "ákroa": {Memories: 2, IngestedAt: &old}}
	r := &fakeRefresher{}
	r.onRun = func() { s.statsBy["Akroa"] = graph.Stats{Memories: 4, IngestedAt: &t0} }

	a := mustRecall(t, newService(t, s, r), Request{Question: "redis", Project: "AKROA", Refresh: true, MaxAge: 10 * time.Minute})

	// The fresh one is left alone; each of the others is refreshed by its
	// stored name.
	want := []ingest.Options{{Project: "Akroa"}, {Project: "ákroa"}}
	if !reflect.DeepEqual(r.runs, want) {
		t.Errorf("runs = %+v, want %+v", r.runs, want)
	}
	if a.Graph.Memories != 7 {
		t.Errorf("graph memories = %d, want the 7 of the three projects", a.Graph.Memories)
	}
	// The answer is as fresh as its oldest project.
	if a.Graph.IngestedAt == nil || !a.Graph.IngestedAt.Equal(old) {
		t.Errorf("ingested at = %v, want the oldest run %v", a.Graph.IngestedAt, old)
	}
}

// A project that the graph has not seen yet may be stored by engram under
// another spelling, so only a refresh of every project can bring it. Then it
// restricts the answer.
func TestRecallFindsAProjectTheRefreshBrings(t *testing.T) {
	old := t0.Add(-time.Hour)
	s := newStore()
	s.projects = []string{"mneme"}
	s.statsBy = map[string]graph.Stats{"": {Memories: 5, IngestedAt: &old}}
	r := &fakeRefresher{}
	r.onRun = func() {
		s.projects = []string{"fresh", "mneme"}
		s.statsBy = map[string]graph.Stats{"fresh": {Memories: 3, IngestedAt: &t0}}
	}

	a := mustRecall(t, newService(t, s, r), Request{Question: "redis", Project: "Fresh", Refresh: true, MaxAge: time.Minute})

	if want := []ingest.Options{{}}; !reflect.DeepEqual(r.runs, want) {
		t.Errorf("runs = %+v, want one run over every project", r.runs)
	}
	if got, want := s.queries[0].Projects, []string{"fresh"}; !reflect.DeepEqual(got, want) {
		t.Errorf("searched projects = %v, want %v", got, want)
	}
	if len(a.Warnings) != 0 || a.Graph.Memories != 3 {
		t.Errorf("warnings = %v, graph = %+v; want no warning and the project's 3 memories", a.Warnings, a.Graph)
	}
}

func TestRecallDoesNotRefreshForAnUnknownProjectWhenEveryProjectIsFresh(t *testing.T) {
	s := newStore()
	s.projects = []string{"mneme"}
	s.statsBy = map[string]graph.Stats{"": {Memories: 5, IngestedAt: &t0}}
	r := &fakeRefresher{}

	a := mustRecall(t, newService(t, s, r), Request{Question: "redis", Project: "nowhere", Refresh: true, MaxAge: time.Minute})

	if len(r.runs) != 0 {
		t.Errorf("runs = %+v, want none", r.runs)
	}
	if len(a.Warnings) != 1 || !strings.Contains(a.Warnings[0], `no project is named "nowhere"`) {
		t.Errorf("warnings = %v, want one that names the unknown project", a.Warnings)
	}
}

func TestRecallStopsRefreshingWhenTheSourceFails(t *testing.T) {
	s := newStore()
	s.projects = []string{"akroa", "ákroa"}
	s.statsBy = map[string]graph.Stats{"akroa": {Memories: 1}, "ákroa": {Memories: 2}}
	r := &fakeRefresher{err: errors.New("engram is down")}

	a := mustRecall(t, newService(t, s, r), Request{Question: "redis", Project: "akroa", Refresh: true, MaxAge: time.Minute})

	if len(r.runs) != 1 {
		t.Errorf("runs = %+v, want one: the source would fail again", r.runs)
	}
	var refreshWarnings int
	for _, w := range a.Warnings {
		if strings.Contains(w, "could not be refreshed") {
			refreshWarnings++
		}
	}
	if refreshWarnings != 1 {
		t.Errorf("warnings = %v, want one about the refresh", a.Warnings)
	}
}

func TestRecallABlankProjectMeansEveryProject(t *testing.T) {
	s := newStore()
	a := mustRecall(t, newService(t, s, nil), Request{Question: "redis", Project: "  "})
	if got := s.queries[0].Projects; len(got) != 0 || len(a.Warnings) != 0 {
		t.Errorf("searched projects = %v, warnings = %v; want every project and no warning", got, a.Warnings)
	}
}

func TestRecallIsAsFreshAsItsOldestProject(t *testing.T) {
	old, older := t0.Add(-time.Hour), t0.Add(-2*time.Hour)
	tests := []struct {
		name          string
		first, second *time.Time // the last runs of the two projects
		want          *time.Time
	}{
		{"the earlier run comes first", &older, &old, &older},
		{"the earlier run comes second", &old, &older, &older},
		{"the first project has no run", nil, &old, nil},
		{"the second project has no run", &old, nil, nil},
		{"neither has a run", nil, nil, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newStore()
			s.projects = []string{"akroa", "ákroa"}
			s.statsBy = map[string]graph.Stats{"akroa": {Memories: 1, IngestedAt: tt.first}, "ákroa": {Memories: 2, IngestedAt: tt.second}}

			a := mustRecall(t, newService(t, s, nil), Request{Question: "redis", Project: "akroa"})

			got := a.Graph.IngestedAt
			if (got == nil) != (tt.want == nil) || (got != nil && !got.Equal(*tt.want)) {
				t.Errorf("ingested at = %v, want %v", got, tt.want)
			}
			var warned bool
			for _, w := range a.Warnings {
				warned = warned || strings.Contains(w, "no finished ingestion run")
			}
			if warned != (tt.want == nil) {
				t.Errorf("warnings = %v; a missing run must be said, and only then", a.Warnings)
			}
		})
	}
}
