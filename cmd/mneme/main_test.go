package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// harness runs the real binary logic against a fake engram executable and a
// private data directory, so no test touches the user's memories or graph.
type harness struct {
	t       *testing.T
	env     map[string]string
	fixture string
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake engram is a shell script")
	}
	dir := t.TempDir()
	h := &harness{
		t:       t,
		fixture: filepath.Join(dir, "export.json"),
		env: map[string]string{
			envDataDir:   filepath.Join(dir, "data"),
			envEngramBin: filepath.Join(dir, "engram"),
		},
	}
	// The fake accepts only `engram export <file> ...` and writes the fixture
	// to <file>, which is all Mneme is ever allowed to ask engram for.
	script := fmt.Sprintf("#!/bin/sh\n"+
		"[ \"$1\" = export ] || { echo \"unexpected engram command: $1\" >&2; exit 64; }\n"+
		"cp '%s' \"$2\"\n", h.fixture)
	if err := os.WriteFile(h.env[envEngramBin], []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return h
}

// export sets what the fake engram exports: one memory in project "demo".
func (h *harness) export(content, updatedAt string) {
	h.t.Helper()
	doc := fmt.Sprintf(`{
  "version": "0.2.0",
  "exported_at": "2026-12-12 10:00:00",
  "sessions": [{"id": "s1", "project": "demo"}],
  "observations": [{
    "id": 7, "sync_id": "obs-7", "session_id": "s1", "type": "decision",
    "title": "Queue choice", "content": %q, "scope": "project",
    "revision_count": 1, "created_at": "2026-11-01 10:00:00", "updated_at": %q
  }],
  "prompts": null
}`, content, updatedAt)
	if err := os.WriteFile(h.fixture, []byte(doc), 0o600); err != nil {
		h.t.Fatal(err)
	}
}

func (h *harness) run(args ...string) (code int, stdout, stderr string) {
	h.t.Helper()
	var out, errOut bytes.Buffer
	code = run(context.Background(), args, &out, &errOut, func(k string) string { return h.env[k] })
	return code, out.String(), errOut.String()
}

func (h *harness) mustRun(args ...string) string {
	h.t.Helper()
	code, stdout, stderr := h.run(args...)
	if code != 0 {
		h.t.Fatalf("mneme %s exited %d\nstdout: %s\nstderr: %s", strings.Join(args, " "), code, stdout, stderr)
	}
	return stdout
}

func mustMatch(t *testing.T, text, pattern string) {
	t.Helper()
	if !regexp.MustCompile(pattern).MatchString(text) {
		t.Errorf("output does not match %q:\n%s", pattern, text)
	}
}

func TestIngestThenQueryThroughEveryAdapter(t *testing.T) {
	h := newHarness(t)
	h.export("API depends on Redis.", "2026-11-01 10:00:00")

	report := h.mustRun("ingest")
	mustMatch(t, report, `applied\s+1`)

	detail := h.mustRun("entity", "Redis", "--project", "demo")
	mustMatch(t, detail, `API -\[depende_de\]-> Redis`)
	// The evidence points back to the engram observation by its local id.
	mustMatch(t, detail, `engram #7 2026-11-01 Queue choice`)

	stats := h.mustRun("stats")
	mustMatch(t, stats, `memories\s+1`)
	mustMatch(t, stats, `active relations\s+1`)
}

func TestIngestTwiceWithoutChangesWritesNothing(t *testing.T) {
	h := newHarness(t)
	h.export("API depends on Redis.", "2026-11-01 10:00:00")
	h.mustRun("ingest")

	report := h.mustRun("ingest")

	mustMatch(t, report, `applied\s+0`)
	mustMatch(t, report, `unchanged\s+1`)
	mustMatch(t, report, `relations added\s+0`)
}

func TestARevisedMemoryInvalidatesItsOldRelationsAndKeepsThemAsHistory(t *testing.T) {
	h := newHarness(t)
	h.export("API depends on Redis.", "2026-11-01 10:00:00")
	h.mustRun("ingest")

	h.export("API depends on Kafka.", "2026-11-05 09:00:00")
	report := h.mustRun("ingest")
	mustMatch(t, report, `relations added\s+1`)
	mustMatch(t, report, `relations invalidated\s+1`)

	history := h.mustRun("history", "API", "--project", "demo")
	mustMatch(t, history, `API -\[depende_de\]-> Kafka\s+valid_from 2026-11-05\s+active`)
	mustMatch(t, history, `API -\[depende_de\]-> Redis\s+valid_from 2026-11-01\s+invalid_at 2026-11-05`)

	// Only the current relation is part of the live graph.
	detail := h.mustRun("entity", "API", "--project", "demo")
	mustMatch(t, detail, `API -\[depende_de\]-> Kafka`)
	if strings.Contains(detail, "Redis") {
		t.Errorf("the entity still shows its invalidated relation:\n%s", detail)
	}
}

func TestAFailingEngramLeavesTheGraphUntouched(t *testing.T) {
	h := newHarness(t)
	h.export("API depends on Redis.", "2026-11-01 10:00:00")
	h.mustRun("ingest")

	h.env[envEngramBin] = filepath.Join(t.TempDir(), "missing-engram")
	code, stdout, stderr := h.run("ingest")

	if code != 1 {
		t.Errorf("exit code = %d, want 1", code)
	}
	if !strings.Contains(stderr, "missing-engram") {
		t.Errorf("stderr does not name the executable: %q", stderr)
	}
	if strings.Contains(stdout, "missing-engram") {
		t.Errorf("the problem was printed to stdout: %q", stdout)
	}
	mustMatch(t, h.mustRun("stats"), `active relations\s+1`)
}

func TestTheDataDirectoryIsPrivate(t *testing.T) {
	h := newHarness(t)
	h.export("API depends on Redis.", "2026-11-01 10:00:00")
	h.mustRun("ingest")

	info, err := os.Stat(h.env[envDataDir])
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o700 {
		t.Errorf("data directory mode = %o, want 700", perm)
	}
	if _, err := os.Stat(filepath.Join(h.env[envDataDir], databaseFile)); err != nil {
		t.Errorf("the database was not created in the data directory: %v", err)
	}
}

func TestCommandsThatDoNotNeedTheGraphCreateNothing(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		wantCode int
	}{
		{"no arguments", nil, 0},
		{"help", []string{"help"}, 0},
		{"version", []string{"version"}, 0},
		{"unknown command", []string{"frobnicate"}, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := newHarness(t)
			code, _, _ := h.run(tt.args...)
			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			if _, err := os.Stat(h.env[envDataDir]); !os.IsNotExist(err) {
				t.Errorf("the data directory was created (stat error: %v)", err)
			}
		})
	}
}

func TestDataDirDefaultsToTheHomeDirectory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	got, err := dataDir(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, ".mneme"); got != want {
		t.Errorf("dataDir() = %q, want %q", got, want)
	}

	got, err = dataDir(func(k string) string {
		if k == envDataDir {
			return " /custom/place "
		}
		return ""
	})
	if err != nil {
		t.Fatal(err)
	}
	if got != "/custom/place" {
		t.Errorf("dataDir() = %q, want the trimmed override", got)
	}
}

// The directory may already exist with open permissions, for example when
// MNEME_DATA_DIR points at a shared place. The graph still holds private
// memories, so its files are created for the owner only.
func TestTheDatabaseIsPrivateEvenInAnOpenDirectory(t *testing.T) {
	h := newHarness(t)
	if err := os.Mkdir(h.env[envDataDir], 0o755); err != nil {
		t.Fatal(err)
	}
	h.export("API depends on Redis.", "2026-11-01 10:00:00")
	h.mustRun("ingest")

	entries, err := os.ReadDir(h.env[envDataDir])
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) == 0 {
		t.Fatal("no database file was created")
	}
	for _, entry := range entries {
		info, err := entry.Info()
		if err != nil {
			t.Fatal(err)
		}
		if perm := info.Mode().Perm(); perm&0o077 != 0 {
			t.Errorf("%s has mode %o, want no access for group and others", entry.Name(), perm)
		}
	}
}

func TestHelpDocumentsTheEnvironmentVariables(t *testing.T) {
	h := newHarness(t)
	help := h.mustRun("help")
	for _, name := range []string{envDataDir, envEngramBin} {
		if !strings.Contains(help, name) {
			t.Errorf("the help does not mention %s:\n%s", name, help)
		}
	}
}
