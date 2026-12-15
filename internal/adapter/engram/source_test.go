package engram

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Edcko/Mneme/v2/internal/ingest"
)

type call struct {
	bin  string
	args []string
	env  []string
}

// fakeRunner copies a testdata file to the export path (args[1]) and records
// the call and the directory holding the export.
type fakeRunner struct {
	fixture string
	out     []byte
	err     error
	calls   []call
	dir     string
}

func (f *fakeRunner) run(ctx context.Context, bin string, args, env []string) ([]byte, error) {
	f.calls = append(f.calls, call{bin, append([]string(nil), args...), append([]string(nil), env...)})
	if len(args) > 1 {
		f.dir = filepath.Dir(args[1])
	}
	if f.fixture != "" {
		data, err := os.ReadFile(filepath.Join("testdata", f.fixture))
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(args[1], data, 0o600); err != nil {
			return nil, err
		}
	}
	return f.out, f.err
}

func newFake(t *testing.T, f *fakeRunner) *Source {
	t.Helper()
	return New(Options{Run: f.run})
}

func assertGone(t *testing.T, dir string) {
	t.Helper()
	if dir == "" {
		t.Fatal("runner never saw an export path")
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("temporary directory %s still exists (err=%v)", dir, err)
	}
}

// memories keeps only the memories of a snapshot, for the tests about them.
func memories(s ingest.Snapshot, err error) ([]ingest.Memory, error) { return s.Memories, err }

func byID(ms []ingest.Memory) map[string]ingest.Memory {
	m := map[string]ingest.Memory{}
	for _, x := range ms {
		m[x.ID] = x
	}
	return m
}

func TestSnapshotArguments(t *testing.T) {
	tests := []struct {
		name    string
		project string
		want    []string
	}{
		{"project", "alpha", []string{"--project", "alpha"}},
		{"all projects", "", []string{"--all"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := &fakeRunner{fixture: "empty.json"}
			s := New(Options{Run: f.run, Env: []string{"FOO=bar"}})
			if _, err := s.Snapshot(context.Background(), tt.project); err != nil {
				t.Fatal(err)
			}
			if len(f.calls) != 1 {
				t.Fatalf("calls = %d, want 1", len(f.calls))
			}
			c := f.calls[0]
			if c.bin != "engram" {
				t.Errorf("bin = %q, want engram", c.bin)
			}
			if len(c.args) != 2+len(tt.want) || c.args[0] != "export" {
				t.Fatalf("args = %v", c.args)
			}
			if !reflect.DeepEqual(c.args[2:], tt.want) {
				t.Errorf("flags = %v, want %v", c.args[2:], tt.want)
			}
			if !strings.HasPrefix(c.args[1], os.TempDir()) {
				t.Errorf("export file %q not in temp dir", c.args[1])
			}
			if !reflect.DeepEqual(c.env, []string{"FOO=bar"}) {
				t.Errorf("extra env = %v", c.env)
			}
		})
	}
}

func TestCustomBin(t *testing.T) {
	f := &fakeRunner{fixture: "empty.json"}
	s := New(Options{Bin: "/opt/engram", Run: f.run})
	if _, err := s.Snapshot(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	if f.calls[0].bin != "/opt/engram" {
		t.Errorf("bin = %q", f.calls[0].bin)
	}
}

func TestTempDirRemovedOnSuccessAndErrors(t *testing.T) {
	tests := []struct {
		name    string
		f       *fakeRunner
		wantErr bool
	}{
		{"success", &fakeRunner{fixture: "export.json"}, false},
		{"command failure", &fakeRunner{err: errors.New("exit status 2"), out: []byte("boom")}, true},
		{"no file written", &fakeRunner{}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := newFake(t, tt.f).Snapshot(context.Background(), "alpha")
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			assertGone(t, tt.f.dir)
		})
	}
}

func TestTempDirRemovedOnInvalidJSON(t *testing.T) {
	f := &fakeRunner{}
	s := New(Options{Run: func(ctx context.Context, bin string, args, env []string) ([]byte, error) {
		f.dir = filepath.Dir(args[1])
		return nil, os.WriteFile(args[1], []byte("{not json"), 0o600)
	}})
	_, err := s.Snapshot(context.Background(), "")
	if err == nil || !strings.Contains(err.Error(), "invalid") {
		t.Fatalf("err = %v, want invalid JSON error", err)
	}
	assertGone(t, f.dir)
}

func TestTempDirIsPrivate(t *testing.T) {
	var mode os.FileMode
	s := New(Options{Run: func(ctx context.Context, bin string, args, env []string) ([]byte, error) {
		st, err := os.Stat(filepath.Dir(args[1]))
		if err != nil {
			return nil, err
		}
		mode = st.Mode().Perm()
		return nil, os.WriteFile(args[1], []byte(`{"observations":[]}`), 0o600)
	}})
	if _, err := s.Snapshot(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	if mode&0o077 != 0 {
		t.Errorf("temp dir mode = %v, want private", mode)
	}
}

func TestObservationMapping(t *testing.T) {
	f := &fakeRunner{fixture: "export.json"}
	ms, err := memories(newFake(t, f).Snapshot(context.Background(), ""))
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 6 {
		t.Fatalf("got %d memories, want 6 (deleted and superseded are kept)", len(ms))
	}
	m := byID(ms)

	a := m["obs-aaa"]
	want := ingest.Memory{
		ID: "obs-aaa", Ref: 1, Project: "alpha", Type: "decision", Title: "Use SQLite",
		Content: "Chose SQLite for storage.", UpdatedAt: time.Date(2026, 12, 2, 11, 30, 15, 0, time.UTC),
	}
	if a != want {
		t.Errorf("obs-aaa = %+v\nwant %+v", a, want)
	}

	legacy, ok := m["local-2"]
	if !ok {
		t.Fatalf("missing local-2; ids = %v", ms)
	}
	if legacy.Ref != 2 || legacy.Type != "bugfix" || legacy.Title != "Legacy row" || legacy.Content != "No sync id." {
		t.Errorf("legacy = %+v", legacy)
	}
	if !legacy.Live() {
		t.Error("legacy row should be live")
	}

	del := m["obs-ccc"]
	if !del.Deleted || del.Live() {
		t.Errorf("obs-ccc should be deleted: %+v", del)
	}
	if m["obs-eee"].Deleted {
		t.Error("empty deleted_at must not mark the memory deleted")
	}

	sup := m["obs-ddd"]
	if sup.SupersededBy != "obs-aaa" || sup.Live() || sup.Deleted {
		t.Errorf("obs-ddd = %+v", sup)
	}
	if m["obs-aaa"].SupersededBy != "" {
		t.Error("obs-aaa should not be superseded")
	}
}

// The source passes on every link as engram stores it, settled or not: which
// ones the graph keeps is the ingestion's decision.
func TestRelationMapping(t *testing.T) {
	f := &fakeRunner{fixture: "export.json"}
	snap, err := newFake(t, f).Snapshot(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	want := []ingest.Link{
		{
			ID: "rel-1", Kind: "related", Status: "judged", Source: "obs-aaa", Target: "obs-eee",
			Confidence: 0.9, Reason: "Same storage decision.", UpdatedAt: time.Date(2026, 12, 8, 9, 15, 0, 0, time.UTC),
		},
		// An unparsable updated_at falls back to created_at; a null reason is empty.
		{
			ID: "rel-2", Kind: "supersedes", Status: "judged", Source: "obs-aaa", Target: "obs-ddd",
			Confidence: 1, UpdatedAt: time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC),
		},
		// A null confidence is zero.
		{
			ID: "rel-3", Kind: "pending", Status: "pending", Source: "obs-eee", Target: "obs-fff",
			UpdatedAt: time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC),
		},
		// No identity and no readable time: passed on as it is.
		{Kind: "compatible", Status: "judged", Source: "obs-aaa", Target: "obs-fff", Confidence: 0.7},
	}
	if !reflect.DeepEqual(snap.Links, want) {
		t.Errorf("links = %+v\nwant    %+v", snap.Links, want)
	}
	if len(snap.Memories) != 6 {
		t.Errorf("got %d memories next to the links, want 6", len(snap.Memories))
	}
}

func TestProjectFallsBackToSession(t *testing.T) {
	f := &fakeRunner{fixture: "export.json"}
	ms, err := memories(newFake(t, f).Snapshot(context.Background(), ""))
	if err != nil {
		t.Fatal(err)
	}
	m := byID(ms)
	tests := []struct{ id, want string }{
		{"obs-aaa", "alpha"}, // own project
		{"local-2", "beta"},  // missing project, session s2
		{"obs-ccc", "alpha"}, // empty project, session s1
		{"obs-eee", ""},      // session has empty project
		{"obs-fff", ""},      // unknown session
	}
	for _, tt := range tests {
		if got := m[tt.id].Project; got != tt.want {
			t.Errorf("%s project = %q, want %q", tt.id, got, tt.want)
		}
	}
}

func TestUpdatedAtParsing(t *testing.T) {
	f := &fakeRunner{fixture: "export.json"}
	ms, err := memories(newFake(t, f).Snapshot(context.Background(), ""))
	if err != nil {
		t.Fatalf("bad timestamps must not fail the snapshot: %v", err)
	}
	m := byID(ms)
	tests := []struct {
		id   string
		want time.Time
		why  string
	}{
		{"obs-aaa", time.Date(2026, 12, 2, 11, 30, 15, 0, time.UTC), "plain layout"},
		{"local-2", time.Date(2026, 12, 3, 8, 0, 0, 123456000, time.UTC), "fractional seconds"},
		{"obs-ccc", time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC), "RFC 3339"},
		{"obs-ddd", time.Date(2026, 12, 6, 8, 0, 0, 0, time.UTC), "unparsable updated_at falls back to created_at"},
		{"obs-eee", time.Date(2026, 12, 7, 8, 0, 0, 0, time.UTC), "missing updated_at falls back to created_at"},
		{"obs-fff", time.Time{}, "both unparsable gives zero time"},
	}
	for _, tt := range tests {
		got := m[tt.id].UpdatedAt
		if !got.Equal(tt.want) || got.Location() != time.UTC && !got.IsZero() {
			t.Errorf("%s (%s): UpdatedAt = %v, want %v", tt.id, tt.why, got, tt.want)
		}
	}
}

func TestEmptyExports(t *testing.T) {
	// Neither file has links: one has no relations key, the other a null one.
	for _, fx := range []string{"empty.json", "null_observations.json"} {
		t.Run(fx, func(t *testing.T) {
			f := &fakeRunner{fixture: fx}
			snap, err := newFake(t, f).Snapshot(context.Background(), "")
			if err != nil {
				t.Fatal(err)
			}
			if len(snap.Memories) != 0 || len(snap.Links) != 0 {
				t.Errorf("got %d memories and %d links, want none", len(snap.Memories), len(snap.Links))
			}
		})
	}
}

func TestUnknownProjectIsEmptySnapshot(t *testing.T) {
	f := &fakeRunner{err: errors.New("exit status 1"), out: []byte("engram: unknown project: nope\n")}
	ms, err := memories(newFake(t, f).Snapshot(context.Background(), "nope"))
	if err != nil {
		t.Fatalf("unknown project must not be an error: %v", err)
	}
	if len(ms) != 0 {
		t.Errorf("got %d memories, want 0", len(ms))
	}
	assertGone(t, f.dir)
}

func TestFailureIncludesOutputAndUnwraps(t *testing.T) {
	cause := errors.New("exit status 3")
	f := &fakeRunner{err: cause, out: []byte("  database locked \n")}
	_, err := newFake(t, f).Snapshot(context.Background(), "alpha")
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "database locked") {
		t.Errorf("error %q lacks engram output", err)
	}
	if strings.Contains(err.Error(), "  database locked ") {
		t.Errorf("output not trimmed in %q", err)
	}
	if !errors.Is(err, cause) {
		t.Error("error does not unwrap to the cause")
	}
}

func TestMissingExecutableNamesIt(t *testing.T) {
	name := filepath.Join(t.TempDir(), "no-such-engram")
	s := New(Options{Bin: name})
	_, err := s.Snapshot(context.Background(), "")
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), name) {
		t.Errorf("error %q does not name the executable", err)
	}
	if !errors.Is(err, exec.ErrNotFound) && !errors.Is(err, os.ErrNotExist) {
		t.Errorf("error does not unwrap to a not-found cause: %v", err)
	}
	// Another source can still be read when engram is not installed.
	if !errors.Is(err, ingest.ErrSourceUnavailable) {
		t.Errorf("a missing executable is not reported as an unavailable source: %v", err)
	}
}

func TestMissingFileSaysSo(t *testing.T) {
	f := &fakeRunner{}
	_, err := newFake(t, f).Snapshot(context.Background(), "")
	if err == nil || !strings.Contains(err.Error(), "export file") {
		t.Fatalf("err = %v, want mention of export file", err)
	}
	if !errors.Is(err, os.ErrNotExist) {
		t.Error("error does not unwrap to ErrNotExist")
	}
}

func TestCancelStopsCommandAndRemovesDir(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	var dir string
	started := make(chan struct{})
	s := New(Options{Run: func(ctx context.Context, bin string, args, env []string) ([]byte, error) {
		dir = filepath.Dir(args[1])
		_ = os.WriteFile(args[1], []byte(`{"observations":[]}`), 0o600)
		close(started)
		<-ctx.Done()
		return nil, ctx.Err()
	}})
	go func() { <-started; cancel() }()
	_, err := s.Snapshot(ctx, "")
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	assertGone(t, dir)
}

func TestDefaultRunnerCancelAndExit(t *testing.T) {
	if _, err := exec.LookPath("sh"); err != nil {
		t.Skip("sh not available")
	}
	script := func(body string) string {
		p := filepath.Join(t.TempDir(), "fake-engram")
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		return p
	}

	t.Run("non-zero exit with unknown project", func(t *testing.T) {
		s := New(Options{Bin: script(`echo "engram: unknown project: x" >&2; exit 1`)})
		ms, err := memories(s.Snapshot(context.Background(), "x"))
		if err != nil || len(ms) != 0 {
			t.Fatalf("ms=%v err=%v", ms, err)
		}
	})
	t.Run("unknown project text with exit zero is not tolerated", func(t *testing.T) {
		s := New(Options{Bin: script(`echo "unknown project"; exit 0`)})
		if _, err := s.Snapshot(context.Background(), "x"); err == nil {
			t.Fatal("expected missing file error")
		}
	})
	t.Run("cancel kills the process", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		s := New(Options{Bin: script(`sleep 30`)})
		start := time.Now()
		_, err := s.Snapshot(ctx, "")
		if err == nil {
			t.Fatal("expected error")
		}
		if time.Since(start) > 10*time.Second {
			t.Error("command was not stopped by cancellation")
		}
	})
	t.Run("env reaches the child", func(t *testing.T) {
		out := filepath.Join(t.TempDir(), "env.txt")
		s := New(Options{
			Bin: script(`printf '%s' "$MNEME_TEST_VAR" > "$MNEME_TEST_OUT"; printf '{"observations":[]}' > "$2"`),
			Env: []string{"MNEME_TEST_VAR=hello", "MNEME_TEST_OUT=" + out},
		})
		if _, err := s.Snapshot(context.Background(), ""); err != nil {
			t.Fatal(err)
		}
		got, _ := os.ReadFile(out)
		if string(got) != "hello" {
			t.Errorf("child saw %q", got)
		}
	})
}

// TestIntegrationRealBinary exports an empty, isolated engram store. SAFETY:
// ENGRAM_DATA_DIR points at a fresh temp dir and only `export` ever runs.
func TestIntegrationRealBinary(t *testing.T) {
	if testing.Short() {
		t.Skip("integration test skipped in -short mode")
	}
	bin, err := exec.LookPath("engram")
	if err != nil {
		t.Skip("engram not on PATH")
	}
	s := New(Options{Bin: bin, Env: []string{"ENGRAM_DATA_DIR=" + t.TempDir()}})
	ms, err := memories(s.Snapshot(context.Background(), ""))
	if err != nil {
		t.Fatal(err)
	}
	if len(ms) != 0 {
		t.Fatalf("isolated store exported %d memories, want 0", len(ms))
	}
}
