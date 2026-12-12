package cli

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Edcko/Mneme/internal/recall"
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
		"mneme recall [--project P] [--limit N] [--json] [--max-age DURATION] [--no-refresh] [--] <question...>")

	h, r := recallHarness()
	if code := h.run("recall", "--help"); code != 0 {
		t.Errorf("code = %d", code)
	}
	contains(t, "recall --help", h.stdout.String(), "recall [--project P]")
	if r.called {
		t.Error("recaller was called")
	}
}
