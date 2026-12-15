package cli

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Edcko/Mneme/v2/internal/recall"
)

type fakeRecaller struct {
	req    recall.Request
	called bool
	out    recall.Answer
	err    error
}

func (f *fakeRecaller) Recall(_ context.Context, req recall.Request) (recall.Answer, error) {
	f.called = true
	f.req = req
	return f.out, f.err
}

func recallHarness() (*harness, *fakeRecaller) {
	h := newHarness()
	r := &fakeRecaller{}
	h.app.Recaller = r
	return h, r
}

func TestRecallBuildsRequestFromDefaults(t *testing.T) {
	h, r := recallHarness()
	if code := h.run("recall", "what", "about", "redis"); code != 0 {
		t.Fatalf("code = %d, stderr %q", code, h.stderr.String())
	}
	want := recall.Request{
		Question: "what about redis", Limit: recall.DefaultLimit,
		Refresh: true, MaxAge: recall.DefaultMaxAge,
	}
	if r.req != want {
		t.Errorf("request = %+v, want %+v", r.req, want)
	}
	if h.stderr.Len() != 0 {
		t.Errorf("stderr = %q", h.stderr.String())
	}
}

func TestRecallBuildsRequestFromOptions(t *testing.T) {
	h, r := recallHarness()
	code := h.run("recall", "--project", "akroa", "--limit", "9", "--max-age", "90s", "--no-refresh", "mcp", "server")
	if code != 0 {
		t.Fatalf("code = %d, stderr %q", code, h.stderr.String())
	}
	want := recall.Request{Question: "mcp server", Project: "akroa", Limit: 9, Refresh: false, MaxAge: 90 * time.Second}
	if r.req != want {
		t.Errorf("request = %+v, want %+v", r.req, want)
	}
}

func TestRecallZeroMaxAgeIsValid(t *testing.T) {
	h, r := recallHarness()
	if code := h.run("recall", "--max-age=0", "redis"); code != 0 {
		t.Fatalf("code = %d, stderr %q", code, h.stderr.String())
	}
	if !r.called || r.req.MaxAge != 0 || !r.req.Refresh {
		t.Errorf("request = %+v", r.req)
	}
}

func TestRecallPassesOutOfRangeLimitThrough(t *testing.T) {
	h, r := recallHarness()
	if code := h.run("recall", "--limit", "-3", "redis"); code != 0 {
		t.Fatalf("code = %d", code)
	}
	if r.req.Limit != -3 {
		t.Errorf("limit = %d, want it passed to the use case unchanged", r.req.Limit)
	}
}

func TestRecallTextAfterDoubleDashIsTheQuestion(t *testing.T) {
	h, r := recallHarness()
	if code := h.run("recall", "--", "--json"); code != 0 {
		t.Fatalf("code = %d, stderr %q", code, h.stderr.String())
	}
	if r.req.Question != "--json" {
		t.Errorf("question = %q", r.req.Question)
	}
	if strings.HasPrefix(h.stdout.String(), "{") {
		t.Errorf("--json after -- was read as an option: %q", h.stdout.String())
	}

	h, r = recallHarness()
	h.run("recall", "--limit", "2", "what", "is", "--", "--no-refresh", "-x")
	want := recall.Request{Question: "what is --no-refresh -x", Limit: 2, Refresh: true, MaxAge: recall.DefaultMaxAge}
	if r.req != want {
		t.Errorf("request = %+v, want %+v", r.req, want)
	}
}

func TestRecallUsageErrors(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"no question", []string{"recall"}, "question"},
		{"blank question", []string{"recall", "  ", ""}, "question"},
		{"only options", []string{"recall", "--json"}, "question"},
		{"nothing after dashes", []string{"recall", "--"}, "question"},
		{"negative max-age", []string{"recall", "--max-age", "-5m", "x"}, "max-age"},
		{"unparsable max-age", []string{"recall", "--max-age", "soon", "x"}, "max-age"},
		{"unknown option", []string{"recall", "--nope", "x"}, "nope"},
		{"bad limit", []string{"recall", "--limit", "many", "x"}, "limit"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, r := recallHarness()
			if code := h.run(tt.args...); code != 2 {
				t.Errorf("code = %d, want 2", code)
			}
			if h.stdout.Len() != 0 {
				t.Errorf("stdout = %q", h.stdout.String())
			}
			contains(t, "stderr", h.stderr.String(), tt.want, "mneme help")
			if r.called {
				t.Error("recaller was called")
			}
		})
	}
}

func TestRecallNoTermsIsAUsageError(t *testing.T) {
	h, r := recallHarness()
	r.err = recall.ErrNoTerms
	if code := h.run("recall", "the", "and"); code != 2 {
		t.Errorf("code = %d, want 2", code)
	}
	if h.stdout.Len() != 0 {
		t.Errorf("stdout = %q", h.stdout.String())
	}
	contains(t, "stderr", h.stderr.String(), "no words to search for", "mneme help")
}

func TestRecallRuntimeErrorExitsOne(t *testing.T) {
	h, r := recallHarness()
	r.err = errors.New("database is locked")
	if code := h.run("recall", "--json", "redis"); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	if h.stdout.Len() != 0 {
		t.Errorf("stdout = %q", h.stdout.String())
	}
	contains(t, "stderr", h.stderr.String(), "database is locked")
}

func TestRecallWithoutRecallerFails(t *testing.T) {
	h := newHarness()
	if code := h.run("recall", "redis"); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	if h.stdout.Len() != 0 {
		t.Errorf("stdout = %q", h.stdout.String())
	}
	contains(t, "stderr", h.stderr.String(), "not available")
}

func TestRecallJSONPrintsExactlyTheDocument(t *testing.T) {
	ingested := time.Date(2026, 12, 12, 10, 2, 0, 0, time.UTC)
	want := recall.Answer{
		Question: "what <changed> & why",
		Project:  "akroa",
		Terms:    []string{"changed", "why"},
		Entities: []recall.Entity{{
			Name: "MCP", Type: "tool", Mentions: 3, Projects: []string{"akroa"},
			Associated: []recall.Associate{{Name: "Go", Type: "language", Weight: 2}},
		}},
		Memories: []recall.Memory{{
			ID: "obs-1", Ref: 7, Title: "A <b> & c", Type: "decision", Project: "akroa",
			UpdatedAt: day(2026, 12, 12), Excerpt: "x > y",
			Replaces: []recall.Reference{{Ref: 3, Title: "old"}},
			Links:    []recall.Link{{Kind: "related", Ref: 5, Title: "other", Confidence: 0.9, Reason: "same"}},
		}},
		Graph:    recall.Graph{Memories: 12, IngestedAt: &ingested},
		Warnings: []string{"refresh failed"},
	}
	h, r := recallHarness()
	r.out = want
	if code := h.run("recall", "--json", "x"); code != 0 {
		t.Fatalf("code = %d, stderr %q", code, h.stderr.String())
	}
	out := h.stdout.String()
	if !strings.HasSuffix(out, "}\n") || strings.Count(out, "\n") != 1 {
		t.Errorf("stdout is not one document and a newline: %q", out)
	}
	if strings.Contains(out, `\u003c`) || strings.Contains(out, `\u0026`) || strings.Contains(out, `\u003e`) {
		t.Errorf("HTML characters were escaped: %q", out)
	}
	contains(t, "stdout", out, `"A <b> & c"`, `"x > y"`)
	var got recall.Answer
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("decoded = %+v, want %+v", got, want)
	}
	if h.stderr.Len() != 0 {
		t.Errorf("stderr = %q: warnings must stay inside the document", h.stderr.String())
	}
}

func TestRecallJSONKeepsEmptySlicesAsArrays(t *testing.T) {
	h, r := recallHarness()
	r.out = recall.Answer{
		Question: "q", Terms: []string{}, Entities: []recall.Entity{}, Memories: []recall.Memory{},
	}
	if code := h.run("recall", "--json", "q"); code != 0 {
		t.Fatalf("code = %d", code)
	}
	want := `{"question":"q","terms":[],"entities":[],"memories":[],"graph":{"memories":0}}` + "\n"
	if h.stdout.String() != want {
		t.Errorf("stdout = %q, want %q", h.stdout.String(), want)
	}
}

func TestRecallTextPrintsEntitiesAndMemories(t *testing.T) {
	h, r := recallHarness()
	r.out = recall.Answer{
		Question: "mcp",
		Terms:    []string{"mcp"},
		Entities: []recall.Entity{
			{Name: "MCP", Type: "tool", Mentions: 212, Projects: []string{"akroa", "mneme"},
				Associated: []recall.Associate{{Name: "Go", Type: "language", Weight: 41}}},
			{Name: "Redis", Type: "tool", Mentions: 1},
		},
		Memories: []recall.Memory{
			{ID: "obs-1", Ref: 4895, Title: "Decided the MCP server", Type: "decision", Project: "mneme",
				UpdatedAt: day(2026, 12, 12), Excerpt: "…we serve MCP over stdio…",
				Replaces: []recall.Reference{{Ref: 4046, Title: "Old plan"}},
				Links:    []recall.Link{{Kind: "related", Ref: 4894, Title: "Transport", Confidence: 0.9, Reason: "same topic"}}},
			{ID: "obs-2", Ref: 2, Title: "Bare", UpdatedAt: day(2026, 1, 2)},
		},
		Graph: recall.Graph{Memories: 2},
	}
	if code := h.run("recall", "mcp"); code != 0 {
		t.Fatalf("code = %d", code)
	}
	out := h.stdout.String()
	contains(t, "stdout", out,
		"MCP (tool) 212 mentions; projects: akroa, mneme",
		"associated with: Go (language, 41)",
		"Redis (tool) 1 mention\n",
		"#4895  decision  mneme  2026-12-12  Decided the MCP server",
		"…we serve MCP over stdio…",
		"replaces #4046 Old plan",
		"related #4894 Transport (0.90): same topic",
		"#2  2026-01-02  Bare",
	)
	if strings.Index(out, "entities:") > strings.Index(out, "memories:") {
		t.Errorf("entities must come before memories:\n%s", out)
	}
	if h.stderr.Len() != 0 {
		t.Errorf("stderr = %q", h.stderr.String())
	}
}

func TestRecallTextSaysWhenNothingMatched(t *testing.T) {
	h, r := recallHarness()
	r.out = recall.Answer{Question: "q", Terms: []string{}, Entities: []recall.Entity{}, Memories: []recall.Memory{}}
	if code := h.run("recall", "q"); code != 0 {
		t.Fatalf("code = %d", code)
	}
	if h.stdout.String() != "nothing found\n" {
		t.Errorf("stdout = %q", h.stdout.String())
	}
	if h.stderr.Len() != 0 {
		t.Errorf("stderr = %q", h.stderr.String())
	}
}

func TestRecallTextSendsWarningsToStderr(t *testing.T) {
	h, r := recallHarness()
	r.out = recall.Answer{
		Question: "q", Warnings: []string{"refresh failed: boom", "never ingested"},
		Memories: []recall.Memory{{Ref: 1, Title: "T", UpdatedAt: day(2026, 1, 1)}},
	}
	if code := h.run("recall", "q"); code != 0 {
		t.Fatalf("code = %d", code)
	}
	contains(t, "stderr", h.stderr.String(), "refresh failed: boom", "never ingested")
	if strings.Contains(h.stdout.String(), "boom") {
		t.Errorf("warning leaked to stdout: %q", h.stdout.String())
	}
}

func TestHelpListsRecall(t *testing.T) {
	h := newHarness()
	h.run("help")
	contains(t, "help", h.stdout.String(),
		"Answer a question from the graph and the memories",
		"mneme recall [--project P] [--since T] [--until T] [--source S] [--limit N] [--json] [--max-age DURATION] [--no-refresh] [--] [question...]")

	h, r := recallHarness()
	if code := h.run("recall", "--help"); code != 0 {
		t.Errorf("code = %d", code)
	}
	contains(t, "recall --help", h.stdout.String(), "recall [--project P]")
	if r.called {
		t.Error("recaller was called")
	}
}

// The window and the source of recall.

var fixedNow = time.Date(2026, 12, 12, 15, 0, 0, 0, time.FixedZone("CST", -6*3600))

func windowHarness() (*harness, *fakeRecaller) {
	h, r := recallHarness()
	h.app.Now = func() time.Time { return fixedNow }
	return h, r
}

func TestRecallReadsTheWindowAndTheSource(t *testing.T) {
	tests := []struct {
		name         string
		args         []string
		since, until time.Time
		source       string
	}{
		{"span", []string{"--since", "2h", "x"}, fixedNow.Add(-2 * time.Hour), time.Time{}, ""},
		{"date since is the first instant", []string{"--since", "2026-12-11", "x"},
			time.Date(2026, 12, 11, 0, 0, 0, 0, fixedNow.Location()), time.Time{}, ""},
		{"date until is the last instant", []string{"--until=2026-12-11", "x"}, time.Time{},
			time.Date(2026, 12, 11, 23, 59, 59, 999999999, fixedNow.Location()), ""},
		{"rfc 3339", []string{"--since", "2026-12-11T08:30:00-06:00", "--until", "2026-12-12T08:30:00-06:00", "x"},
			time.Date(2026, 12, 11, 14, 30, 0, 0, time.UTC), time.Date(2026, 12, 12, 14, 30, 0, 0, time.UTC), ""},
		{"source", []string{"--source", "journal", "x"}, time.Time{}, time.Time{}, "journal"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, r := windowHarness()
			if code := h.run(append([]string{"recall"}, tt.args...)...); code != 0 {
				t.Fatalf("code = %d, stderr %q", code, h.stderr.String())
			}
			if !r.req.Since.Equal(tt.since) || !r.req.Until.Equal(tt.until) || r.req.Source != tt.source {
				t.Errorf("request = %+v, want since %v until %v source %q", r.req, tt.since, tt.until, tt.source)
			}
		})
	}
}

func TestRecallWindowErrorsNameTheOption(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"bad since", []string{"--since", "soon", "x"}, "--since"},
		{"bad until", []string{"--until", "2026-13-40", "x"}, "--until"},
		{"since after until", []string{"--since", "2026-12-11", "--until", "2026-12-10", "x"}, "--since"},
		{"unknown source", []string{"--source", "email", "x"}, "--source"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, r := windowHarness()
			if code := h.run(append([]string{"recall"}, tt.args...)...); code != 2 {
				t.Errorf("code = %d, want 2", code)
			}
			if h.stdout.Len() != 0 {
				t.Errorf("stdout = %q", h.stdout.String())
			}
			contains(t, "stderr", h.stderr.String(), tt.want, "mneme help")
			if r.called {
				t.Error("recaller was called")
			}
		})
	}
	h, _ := windowHarness()
	h.run("recall", "--since", "soon", "x")
	contains(t, "stderr", h.stderr.String(), "2h", "2026-12-11", "T")
}

func TestRecallQuestionMayBeMissingWithTheNewOptions(t *testing.T) {
	for _, args := range [][]string{{"--since", "2h"}, {"--until", "2026-12-11"}, {"--source", "engram"}} {
		h, r := windowHarness()
		if code := h.run(append([]string{"recall"}, args...)...); code != 0 {
			t.Fatalf("%v: code = %d, stderr %q", args, code, h.stderr.String())
		}
		if !r.called || r.req.Question != "" {
			t.Errorf("%v: request = %+v", args, r.req)
		}
	}
	// Without them the question is still required.
	h, r := windowHarness()
	if code := h.run("recall", "--limit", "3"); code != 2 {
		t.Errorf("code = %d, want 2", code)
	}
	contains(t, "stderr", h.stderr.String(), "missing question")
	if r.called {
		t.Error("recaller was called")
	}
}

func TestRecallUsesTheClockWhenNowIsNil(t *testing.T) {
	h, r := recallHarness()
	before := time.Now()
	if code := h.run("recall", "--since", "1h"); code != 0 {
		t.Fatalf("code = %d", code)
	}
	if r.req.Since.Before(before.Add(-time.Hour)) || r.req.Since.After(time.Now().Add(-time.Hour)) {
		t.Errorf("since = %v", r.req.Since)
	}
}

// An option that was given without a value is not an option that was left
// out: a script that passes an empty variable must not get everything back.
func TestRecallAnOptionGivenEmptyIsAUsageError(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{"since", []string{"--since=", "x"}, "--since"},
		{"until", []string{"--until=", "x"}, "--until"},
		{"source", []string{"--source=", "x"}, "--source"},
		{"since as two arguments", []string{"--since", "", "x"}, "--since"},
		{"blank since", []string{"--since=  ", "x"}, "--since"},
		{"blank source", []string{"--source= ", "x"}, "--source"},
		{"since alone", []string{"--since="}, "--since"},
		{"empty since next to a source", []string{"--since=", "--source", "journal"}, "--since"},
		{"empty source next to a window", []string{"--source=", "--since", "2h"}, "--source"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, r := windowHarness()
			if code := h.run(append([]string{"recall"}, tt.args...)...); code != 2 {
				t.Errorf("code = %d, want 2", code)
			}
			if h.stdout.Len() != 0 {
				t.Errorf("stdout = %q", h.stdout.String())
			}
			contains(t, "stderr", h.stderr.String(), "invalid "+tt.want, "mneme help")
			if r.called {
				t.Error("recaller was called")
			}
		})
	}
}

// An option that was left out is still no option at all.
func TestRecallWithoutTheNewOptionsAsksForEverything(t *testing.T) {
	h, r := windowHarness()
	if code := h.run("recall", "x"); code != 0 {
		t.Fatalf("code = %d, stderr %q", code, h.stderr.String())
	}
	if !r.req.Since.IsZero() || !r.req.Until.IsZero() || r.req.Source != "" {
		t.Errorf("request = %+v, want no window and no source", r.req)
	}
}

func TestRecallJSONCarriesTheNewFields(t *testing.T) {
	since := fixedNow.Add(-2 * time.Hour).UTC()
	h, r := windowHarness()
	r.out = recall.Answer{
		Question: "", Since: &since, Source: "journal",
		Memories: []recall.Memory{{ID: "journal:turn:a", Title: "safe", Source: "journal", Private: true, UpdatedAt: day(2026, 12, 12)}},
	}
	if code := h.run("recall", "--json", "--since", "2h", "--source", "journal"); code != 0 {
		t.Fatalf("code = %d, stderr %q", code, h.stderr.String())
	}
	contains(t, "stdout", h.stdout.String(), `"since":"2026-12-12T19:00:00Z"`, `"source":"journal"`, `"private":true`)
}

func TestRecallTextPrintsMemoriesBySource(t *testing.T) {
	h, r := windowHarness()
	r.out = recall.Answer{
		Memories: []recall.Memory{
			{ID: "obs-1", Ref: 7, Title: "From engram", Type: "decision", Project: "mneme", Source: "engram",
				UpdatedAt: day(2026, 12, 12), Excerpt: "text"},
			{ID: "journal:turn:a", Title: "sube el volumen", Type: "action", Source: "journal",
				UpdatedAt: day(2026, 12, 12), Excerpt: "heard: sube el volumen"},
			{ID: "journal:turn:b", Title: "Mensaje enviado a una sesión", Type: "action", Source: "journal", Private: true,
				UpdatedAt: day(2026, 12, 12), Excerpt: "heard: secret"},
		},
	}
	if code := h.run("recall", "--source", "journal"); code != 0 {
		t.Fatalf("code = %d, stderr %q", code, h.stderr.String())
	}
	want := "\nmemories:\n" +
		"  #7  decision  mneme  2026-12-12  From engram\n    text\n" +
		"  action  2026-12-12  sube el volumen\n    heard: sube el volumen\n" +
		"  action  2026-12-12  Mensaje enviado a una sesión (private)\n    heard: secret\n"
	if h.stdout.String() != want {
		t.Errorf("stdout = %q, want %q", h.stdout.String(), want)
	}
}

// A journal memory has no number, and neither has the note it replaced.
func TestRecallTextPrintsAReplacedNoteWithoutANumber(t *testing.T) {
	h, r := windowHarness()
	r.out = recall.Answer{
		Memories: []recall.Memory{
			{ID: "journal:note:b", Title: "navegador", Type: "note", Source: "journal",
				UpdatedAt: day(2026, 12, 12), Excerpt: "Ahora uso Firefox",
				Replaces: []recall.Reference{{Title: "navegador"}}},
			{ID: "obs-8", Ref: 8, Title: "New plan", Type: "decision", Source: "engram",
				UpdatedAt: day(2026, 12, 12), Replaces: []recall.Reference{{Ref: 3, Title: "Old plan"}}},
		},
	}
	if code := h.run("recall", "navegador"); code != 0 {
		t.Fatalf("code = %d, stderr %q", code, h.stderr.String())
	}
	want := "\nmemories:\n" +
		"  note  2026-12-12  navegador\n    Ahora uso Firefox\n    replaces navegador\n" +
		"  #8  decision  2026-12-12  New plan\n    replaces #3 Old plan\n"
	if h.stdout.String() != want {
		t.Errorf("stdout = %q, want %q", h.stdout.String(), want)
	}
}

func TestRecallHelpNamesTheNewOptions(t *testing.T) {
	h := newHarness()
	h.run("help")
	contains(t, "help", h.stdout.String(),
		"--since", "--until", "--source",
		"--since 2h", "--until 2026-12-11", "--source journal",
		"question may be left out",
		"private",
		"The journal is reachable only through 'mneme recall' on this machine.")
}
