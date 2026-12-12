package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// exportNotes sets what the fake engram exports: three memories of project
// "demo", one of project "other", and the links between them. A judge settled
// that the revised queue choice supersedes the first one and that the
// networking fix is related to it; a third link is still pending.
func (h *harness) exportNotes() {
	h.t.Helper()
	doc := `{
  "version": "0.2.0",
  "exported_at": "2026-12-12 10:00:00",
  "sessions": [{"id": "s1", "project": "demo"}, {"id": "s2", "project": "other"}],
  "observations": [
    {"id": 1, "sync_id": "obs-1", "session_id": "s1", "type": "decision", "title": "Queue choice",
     "content": "We chose Redis with Docker for the job queue because it was already deployed.",
     "created_at": "2026-11-01 10:00:00", "updated_at": "2026-11-01 10:00:00"},
    {"id": 2, "sync_id": "obs-2", "session_id": "s1", "type": "decision", "title": "Queue choice, revised",
     "content": "Kafka replaces Redis for the job queue: ordering matters. It runs on Docker.",
     "created_at": "2026-11-10 10:00:00", "updated_at": "2026-11-10 10:00:00"},
    {"id": 3, "sync_id": "obs-3", "session_id": "s1", "type": "bugfix", "title": "Docker networking fix",
     "content": "Kafka brokers were unreachable from Docker until the advertised listeners were set.",
     "created_at": "2026-11-12 10:00:00", "updated_at": "2026-11-12 10:00:00"},
    {"id": 4, "sync_id": "obs-4", "session_id": "s2", "type": "discovery", "title": "Cache notes",
     "content": "The Redis eviction policy must be allkeys-lru for the cache.",
     "created_at": "2026-11-05 10:00:00", "updated_at": "2026-11-05 10:00:00"}
  ],
  "relations": [
    {"sync_id": "rel-1", "source_id": "obs-2", "target_id": "obs-1", "relation": "supersedes",
     "judgment_status": "judged", "confidence": 0.95, "reason": "The revision replaces the first choice.",
     "created_at": "2026-11-10 11:00:00", "updated_at": "2026-11-10 12:00:00"},
    {"sync_id": "rel-2", "source_id": "obs-3", "target_id": "obs-2", "relation": "related",
     "judgment_status": "judged", "confidence": 0.8, "reason": "Same queue migration.",
     "created_at": "2026-11-12 11:00:00", "updated_at": "2026-11-12 12:00:00"},
    {"sync_id": "rel-3", "source_id": "obs-3", "target_id": "obs-4", "relation": "pending",
     "judgment_status": "pending", "confidence": null, "reason": null,
     "created_at": "2026-11-12 11:00:00", "updated_at": "2026-11-12 11:00:00"}
  ],
  "prompts": null
}`
	if err := os.WriteFile(h.fixture, []byte(doc), 0o600); err != nil {
		h.t.Fatal(err)
	}
}

func TestIngestSupersedesTheOlderMemoryOfAJudgedLink(t *testing.T) {
	h := newHarness(t)
	h.exportNotes()

	report := h.mustRun("ingest")

	mustMatch(t, report, `applied\s+3`)
	mustMatch(t, report, `superseded\s+1`)
	mustMatch(t, report, `links\s+2\n`) // the pending one is not kept
	mustMatch(t, report, `links changed\s+2`)

	// The superseded memory no longer contributes facts: in "demo" only the
	// revised choice still mentions Redis.
	detail := h.mustRun("entity", "Redis", "--project", "demo")
	mustMatch(t, detail, `engram #2 2026-11-10 Queue choice, revised`)
	if strings.Contains(detail, "engram #1 ") {
		t.Errorf("the superseded memory is still evidence:\n%s", detail)
	}

	again := h.mustRun("ingest")
	mustMatch(t, again, `applied\s+0`)
	mustMatch(t, again, `superseded\s+0`)
	mustMatch(t, again, `unchanged\s+4`)
	mustMatch(t, again, `links changed\s+0`)
}

// exportByProject makes the fake engram answer the way engram does: an export
// of every project gets all, and an export of one project gets that project's
// document, which holds neither the memories of other projects nor the links
// that reach them.
func (h *harness) exportByProject(all string, projects map[string]string) {
	h.t.Helper()
	dir := filepath.Dir(h.fixture)
	write := func(name, doc string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(doc), 0o600); err != nil {
			h.t.Fatal(err)
		}
	}
	write("all.json", all)
	for project, doc := range projects {
		write("project-"+project+".json", doc)
	}
	script := fmt.Sprintf("#!/bin/sh\n"+
		"[ \"$1\" = export ] || { echo \"unexpected engram command: $1\" >&2; exit 64; }\n"+
		"if [ \"$3\" = --project ]; then cp '%s/project-'\"$4\"'.json' \"$2\"; else cp '%s/all.json' \"$2\"; fi\n", dir, dir)
	if err := os.WriteFile(h.env[envEngramBin], []byte(script), 0o700); err != nil {
		h.t.Fatal(err)
	}
}

// twoProjects is engram's content when two projects are joined by links. In
// demo: the first queue choice (obs-1) and a note (obs-3), related to each
// other. In other: the revised choice (obs-2), which replaced obs-1 and which
// obs-3 is related to, and a note of its own (obs-4).
type twoProjects struct {
	// all is the export of every project; demo and other, the export of each.
	all, demo, other string
	// otherWithoutTheRevision is the export of other once obs-2 was deleted.
	otherWithoutTheRevision string
}

func newTwoProjects() twoProjects {
	const (
		old      = `{"id": 1, "sync_id": "obs-1", "session_id": "s1", "type": "decision", "title": "Queue choice", "content": "We chose Redis with Docker for the job queue.", "created_at": "2026-11-01 10:00:00", "updated_at": "2026-11-01 10:00:00"}`
		note     = `{"id": 3, "sync_id": "obs-3", "session_id": "s1", "type": "discovery", "title": "Docker notes", "content": "Docker networking needs care.", "created_at": "2026-11-03 10:00:00", "updated_at": "2026-11-03 10:00:00"}`
		revision = `{"id": 2, "sync_id": "obs-2", "session_id": "s2", "type": "decision", "title": "Queue choice, revised", "content": "Kafka replaces Redis for the job queue.", "created_at": "2026-11-10 10:00:00", "updated_at": "2026-11-10 10:00:00"}`
		own      = `{"id": 4, "sync_id": "obs-4", "session_id": "s2", "type": "discovery", "title": "Kafka retention", "content": "Kafka keeps seven days of events.", "created_at": "2026-11-11 10:00:00", "updated_at": "2026-11-11 10:00:00"}`
		link     = `{"sync_id": "rel-%s", "source_id": "%s", "target_id": "%s", "relation": "%s", "judgment_status": "judged", "confidence": 0.9, "reason": "Because.", "created_at": "2026-11-10 11:00:00", "updated_at": "2026-11-10 12:00:00"}`
		doc      = `{"version": "0.2.0", "exported_at": "2026-12-12 10:00:00", "sessions": [%s], "observations": [%s], "relations": [%s], "prompts": null}`
		demo     = `{"id": "s1", "project": "demo"}`
		other    = `{"id": "s2", "project": "other"}`
	)
	replaces := fmt.Sprintf(link, "replaces", "obs-2", "obs-1", "supersedes") // other -> demo
	across := fmt.Sprintf(link, "across", "obs-3", "obs-2", "related")        // demo -> other
	inDemo := fmt.Sprintf(link, "in-demo", "obs-3", "obs-1", "related")
	inOther := fmt.Sprintf(link, "in-other", "obs-4", "obs-2", "related")
	return twoProjects{
		all:                     fmt.Sprintf(doc, demo+", "+other, old+", "+note+", "+revision+", "+own, replaces+", "+across+", "+inDemo+", "+inOther),
		demo:                    fmt.Sprintf(doc, demo, old+", "+note, inDemo),
		other:                   fmt.Sprintf(doc, other, revision+", "+own, inOther),
		otherWithoutTheRevision: fmt.Sprintf(doc, other, own, ""),
	}
}

// queueAnswer is what recall answers about the queue, without refreshing: one
// line per memory, with what it replaces and the memories it is linked to.
func (h *harness) queueAnswer() string {
	h.t.Helper()
	var lines []string
	for _, m := range h.recall("--no-refresh", "redis", "job", "queue").Memories {
		line := fmt.Sprintf("#%d", m.Ref)
		for _, r := range m.Replaces {
			line += fmt.Sprintf(" replaces #%d", r.Ref)
		}
		for _, l := range m.Links {
			line += fmt.Sprintf(" %s #%d", l.Kind, l.Ref)
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

// engram's export of one project holds neither the memories of the others nor
// the links that reach them, so a run of one project must leave alone what a
// run of every project settled between two of them.
func TestIngestOfOneProjectKeepsWhatCrossesIntoAnother(t *testing.T) {
	e := newTwoProjects()
	h := newHarness(t)
	h.exportByProject(e.all, map[string]string{"demo": e.demo, "other": e.other})

	first := h.mustRun("ingest")
	mustMatch(t, first, `superseded\s+1`)
	mustMatch(t, first, `links\s+4\n`)
	const want = "#2 replaces #1 related #3 related #4"
	before := h.queueAnswer()
	if before != want {
		t.Fatalf("answer after the run of every project:\n%s\nwant:\n%s", before, want)
	}

	for _, project := range []string{"demo", "other"} {
		report := h.mustRun("ingest", "--project", project)
		for _, line := range []string{`applied\s+0`, `superseded\s+0`, `unchanged\s+2`, `retired\s+0`, `relations invalidated\s+0`, `links\s+1\n`, `links changed\s+0`} {
			if !regexp.MustCompile(line).MatchString(report) {
				t.Errorf("run of %s: report does not match %q:\n%s", project, line, report)
			}
		}
		if after := h.queueAnswer(); after != before {
			t.Errorf("the answer changed with the run of %s:\nbefore:\n%s\nafter:\n%s", project, before, after)
		}
	}
	// The replaced memory still contributes no facts.
	if out := h.mustRun("search", "redis", "--project", "demo"); strings.Contains(out, "Redis") {
		t.Errorf("the replaced memory contributes facts again:\n%s", out)
	}
	if again := h.mustRun("ingest"); !regexp.MustCompile(`unchanged\s+4`).MatchString(again) || !regexp.MustCompile(`links changed\s+0`).MatchString(again) {
		t.Errorf("a run of every project after the runs of one changed something:\n%s", again)
	}
}

// What a run of one project cannot see stays as it was until a run that can
// see it. When the memory that replaced another goes away in the meantime, the
// answers stay coherent and the next run of the replaced memory's project
// makes it current again.
func TestIngestOfOneProjectRecoversAMemoryWhoseReplacementWentAway(t *testing.T) {
	e := newTwoProjects()
	h := newHarness(t)
	h.exportByProject(e.all, map[string]string{"demo": e.demo, "other": e.other})
	h.mustRun("ingest")

	// obs-2 is deleted in engram; only its own project is ingested.
	h.exportByProject(e.all, map[string]string{"demo": e.demo, "other": e.otherWithoutTheRevision})
	gone := h.mustRun("ingest", "--project", "other")
	mustMatch(t, gone, `retired\s+1`)
	mustMatch(t, gone, `unchanged\s+1`)

	// The older memory answers by itself, and no link names the deleted one.
	if got, want := h.queueAnswer(), "#1 related #3"; got != want {
		t.Errorf("answer once the replacement went away:\n%s\nwant:\n%s", got, want)
	}

	back := h.mustRun("ingest", "--project", "demo")
	mustMatch(t, back, `applied\s+1`)
	mustMatch(t, back, `superseded\s+0`)
	mustMatch(t, back, `unchanged\s+1`)
	if out := h.mustRun("search", "redis", "--project", "demo"); !strings.Contains(out, "Redis") {
		t.Errorf("the memory that is current again contributes no facts:\n%s", out)
	}
	if got, want := h.queueAnswer(), "#1 related #3"; got != want {
		t.Errorf("answer after the run of its project:\n%s\nwant:\n%s", got, want)
	}
}
