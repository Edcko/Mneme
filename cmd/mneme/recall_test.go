package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/Edcko/Mneme/v2/internal/graph"
	"github.com/Edcko/Mneme/v2/internal/recall"
)

// recall runs `mneme recall --json` and decodes the document it prints.
func (h *harness) recall(args ...string) recall.Answer {
	h.t.Helper()
	out := h.mustRun(append([]string{"recall", "--json"}, args...)...)
	var a recall.Answer
	dec := json.NewDecoder(strings.NewReader(out))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&a); err != nil {
		h.t.Fatalf("recall --json printed something that is not the document: %v\n%s", err, out)
	}
	if !strings.HasSuffix(out, "}\n") || strings.Count(out, "\n") != 1 {
		h.t.Errorf("recall --json must print one line with the document, got:\n%q", out)
	}
	return a
}

func memoryIDs(a recall.Answer) []string {
	ids := []string{}
	for _, m := range a.Memories {
		ids = append(ids, m.ID)
	}
	return ids
}

func TestRecallAnswersWithCurrentMemoriesTheirLinksAndTheEntities(t *testing.T) {
	h := newHarness(t)
	h.exportNotes()
	h.mustRun("ingest")

	a := h.recall("--no-refresh", "--project", "demo", "--", "¿Por qué Kafka for the job queue ordering?")

	if a.Question != "¿Por qué Kafka for the job queue ordering?" || a.Project != "demo" {
		t.Errorf("question = %q, project = %q", a.Question, a.Project)
	}
	if want := []string{"kafka", "job", "queue", "ordering"}; fmt.Sprint(a.Terms) != fmt.Sprint(want) {
		t.Errorf("terms = %v, want %v", a.Terms, want)
	}
	// The first choice matches too, but it was superseded: the revised one
	// answers for it, once.
	if got, want := memoryIDs(a), []string{"obs-2", "obs-3"}; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("memories = %v, want %v", got, want)
	}
	revised := a.Memories[0]
	if revised.Ref != 2 || revised.Title != "Queue choice, revised" || revised.Type != "decision" || revised.Project != "demo" {
		t.Errorf("first memory = %+v", revised)
	}
	if got := revised.UpdatedAt.Format("2006-01-02T15:04:05Z07:00"); got != "2026-11-10T10:00:00Z" {
		t.Errorf("updated_at = %s, want 2026-11-10T10:00:00Z", got)
	}
	if !strings.Contains(revised.Excerpt, "ordering matters") {
		t.Errorf("excerpt = %q, want the sentence about ordering", revised.Excerpt)
	}
	if want := []recall.Reference{{Ref: 1, Title: "Queue choice"}}; fmt.Sprint(revised.Replaces) != fmt.Sprint(want) {
		t.Errorf("replaces = %+v, want %+v", revised.Replaces, want)
	}
	wantLinks := []recall.Link{{Kind: graph.LinkRelated, Ref: 3, Title: "Docker networking fix", Confidence: 0.8, Reason: "Same queue migration."}}
	if fmt.Sprint(revised.Links) != fmt.Sprint(wantLinks) {
		t.Errorf("links = %+v, want %+v", revised.Links, wantLinks)
	}

	// Kafka is named in the question: two current memories mention it, both
	// next to Docker and one next to Redis.
	if len(a.Entities) != 1 {
		t.Fatalf("entities = %+v, want only Kafka", a.Entities)
	}
	kafka := a.Entities[0]
	wantAssociated := []recall.Associate{
		{Name: "Docker", Type: graph.TypeTool, Weight: 2},
		{Name: "Redis", Type: graph.TypeTool, Weight: 1},
	}
	if kafka.Name != "Kafka" || kafka.Type != graph.TypeTool || kafka.Mentions != 2 || len(kafka.Projects) != 0 ||
		fmt.Sprint(kafka.Associated) != fmt.Sprint(wantAssociated) {
		t.Errorf("entity = %+v, want Kafka with 2 mentions and %+v", kafka, wantAssociated)
	}

	if a.Graph.Memories != 3 || a.Graph.IngestedAt == nil {
		t.Errorf("graph = %+v, want 3 stored memories and the time of the run", a.Graph)
	}
	if len(a.Warnings) != 0 {
		t.Errorf("warnings = %v, want none", a.Warnings)
	}
}

func TestRecallAcrossProjectsGroupsAnEntityAndListsItsProjects(t *testing.T) {
	h := newHarness(t)
	h.exportNotes()
	h.mustRun("ingest")

	a := h.recall("--no-refresh", "redis eviction")

	if got := memoryIDs(a); len(got) == 0 || got[0] != "obs-4" {
		t.Errorf("memories = %v, want the cache notes first", got)
	}
	if len(a.Entities) != 1 || a.Entities[0].Name != "Redis" || a.Entities[0].Mentions != 2 ||
		fmt.Sprint(a.Entities[0].Projects) != "[demo other]" {
		t.Errorf("entities = %+v, want Redis with 2 mentions in demo and other", a.Entities)
	}
}

// The project comes from a voice or from a model, so its spelling is loose.
func TestRecallProjectIgnoresCaseAndAccents(t *testing.T) {
	h := newHarness(t)
	h.exportNotes()
	h.mustRun("ingest")

	a := h.recall("--no-refresh", "--project", "DÉMO", "redis")

	if got := memoryIDs(a); fmt.Sprint(got) != "[obs-2]" {
		t.Errorf("memories = %v, want the revised queue choice of project demo only", got)
	}
	if a.Project != "DÉMO" || a.Graph.Memories != 3 || len(a.Warnings) != 0 {
		t.Errorf("project = %q, graph = %+v, warnings = %v; want the 3 memories of demo and no warning", a.Project, a.Graph, a.Warnings)
	}
}

func TestRecallOfAnUnknownProjectSearchesEveryProjectAndWarns(t *testing.T) {
	h := newHarness(t)
	h.exportNotes()
	h.mustRun("ingest")

	code, stdout, stderr := h.run("recall", "--no-refresh", "--project", "nowhere", "redis", "eviction")

	if code != 0 || !strings.Contains(stdout, "Cache notes") {
		t.Errorf("exit %d, stdout:\n%s\nwant the cache notes of another project", code, stdout)
	}
	if want := `mneme: warning: no project is named "nowhere", so every project was searched`; !strings.Contains(stderr, want) {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

func TestRecallRefreshesAGraphThatWasNeverIngested(t *testing.T) {
	h := newHarness(t)
	h.exportNotes()

	a := h.recall("advertised listeners")

	if got := memoryIDs(a); fmt.Sprint(got) != "[obs-3]" {
		t.Errorf("memories = %v, want the networking fix", got)
	}
	if a.Graph.Memories != 4 || a.Graph.IngestedAt == nil || len(a.Warnings) != 0 {
		t.Errorf("graph = %+v, warnings = %v, want 4 memories ingested and no warning", a.Graph, a.Warnings)
	}
}

func TestRecallWithoutRefreshOnAnEmptyGraphSaysSo(t *testing.T) {
	h := newHarness(t)
	h.exportNotes()

	out := h.mustRun("recall", "--json", "--no-refresh", "advertised listeners")

	for _, want := range []string{`"terms":["advertised","listeners"]`, `"entities":[]`, `"memories":[]`, `"graph":{"memories":0}`, `"warnings":["`} {
		if !strings.Contains(out, want) {
			t.Errorf("document misses %s:\n%s", want, out)
		}
	}
}

func TestRecallWarnsWhenTheRefreshFailsAndStillAnswers(t *testing.T) {
	h := newHarness(t)
	h.exportNotes()
	h.mustRun("ingest")
	if err := os.Remove(h.fixture); err != nil { // the fake engram now fails
		t.Fatal(err)
	}

	a := h.recall("--max-age", "0", "advertised listeners")

	if got := memoryIDs(a); fmt.Sprint(got) != "[obs-3]" {
		t.Errorf("memories = %v, want the stored networking fix", got)
	}
	if len(a.Warnings) != 1 || !strings.Contains(a.Warnings[0], "could not be refreshed") {
		t.Errorf("warnings = %v, want one about the refresh", a.Warnings)
	}
}

func TestRecallTextForPeople(t *testing.T) {
	h := newHarness(t)
	h.exportNotes()
	h.mustRun("ingest")

	out := h.mustRun("recall", "--no-refresh", "--project", "demo", "kafka", "ordering")

	mustMatch(t, out, `Kafka \(tool\) 2 mentions`)
	mustMatch(t, out, `#2\s+decision\s+demo\s+2026-11-10\s+Queue choice, revised`)
	mustMatch(t, out, `replaces #1 Queue choice`)
	mustMatch(t, out, `related #3 Docker networking fix \(0\.80\): Same queue migration\.`)
}

func TestRecallUsageErrorsCreateNothing(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"no question", []string{"recall"}, "missing question"},
		{"only stop words", []string{"recall", "--", "de", "la", "the"}, "no words to search for"},
		{"a bad option", []string{"recall", "--max-age", "soon", "kafka"}, "--max-age"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			code, stdout, stderr := h.run(tt.args...)
			if code != 2 || stdout != "" || !strings.Contains(stderr, tt.want) {
				t.Errorf("exit %d, stdout %q, stderr %q; want exit 2, nothing on stdout and %q on stderr", code, stdout, stderr, tt.want)
			}
			if _, err := os.Stat(h.env[envDataDir]); !os.IsNotExist(err) {
				t.Errorf("a usage error created the data directory (err = %v)", err)
			}
		})
	}
}
