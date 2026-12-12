package main

import (
	"os"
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
