package ingest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"reflect"
	"testing"
)

// fingerprintBeforePrivate is the fingerprint as it was computed before a
// memory could be private.
func fingerprintBeforePrivate(extractorVersion string, m Memory) string {
	h := sha256.New()
	for _, part := range []string{extractorVersion, m.Project, m.Type, m.Title, m.Content, m.SupersededBy} {
		fmt.Fprintf(h, "%d:", len(part))
		io.WriteString(h, part)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// A stored fingerprint that still matches means the memory is skipped. If the
// fingerprint of the memories already stored changed, the next run would
// derive every one of them again.
func TestFingerprintOfAMemoryThatIsNotPrivateIsWhatItWas(t *testing.T) {
	for _, m := range []Memory{
		{ID: "a", Project: "demo", Type: "decision", Title: "title", Content: "content"},
		{ID: "b", Project: "demo", Title: "title", Content: "content", SupersededBy: "a"},
		{ID: "c"},
	} {
		if got, want := Fingerprint("v1", m), fingerprintBeforePrivate("v1", m); got != want {
			t.Errorf("Fingerprint(%+v) = %s, want %s as before", m, got, want)
		}
	}
}

func TestFingerprintChangesWhenAMemoryBecomesPrivate(t *testing.T) {
	open := Memory{ID: "a", Title: "title", Content: "content"}
	private := open
	private.Private = true
	if Fingerprint("v1", private) == Fingerprint("v1", open) {
		t.Error("making the memory private kept the fingerprint")
	}
	// The mark is not text: no content can stand for it.
	disguised := open
	disguised.SupersededBy = "7:private"
	if Fingerprint("v1", private) == Fingerprint("v1", disguised) {
		t.Error("a private memory shares its fingerprint with one whose text spells the mark")
	}
}

func TestRunReportsTheWarningsOfTheSnapshot(t *testing.T) {
	warnings := []string{"journal/2026-12-12.jsonl:3: not a JSON object", "journal/2026-12-12.jsonl:9: unknown kind"}
	src := &fakeSource{mems: []Memory{mem("a", "x")}, warnings: warnings}
	svc := NewService(src, fakeExtractor{version: "v1"}, newFakeGraph())

	r := run(t, svc, Options{})

	if !reflect.DeepEqual(r.Warnings, warnings) {
		t.Errorf("Report.Warnings = %q, want %q", r.Warnings, warnings)
	}
	if r.Applied != 1 || r.Failed != 0 {
		t.Errorf("a warning changed the run: applied %d, failed %d", r.Applied, r.Failed)
	}
}

func TestRunWithoutWarningsReportsNone(t *testing.T) {
	svc := NewService(&fakeSource{mems: []Memory{mem("a", "x")}}, fakeExtractor{version: "v1"}, newFakeGraph())
	if r := run(t, svc, Options{}); len(r.Warnings) != 0 {
		t.Errorf("Report.Warnings = %q, want none", r.Warnings)
	}
}

func TestUnavailableMarksAnErrorAndKeepsItsMessageAndItsCause(t *testing.T) {
	cause := errors.New("no such program")
	plain := fmt.Errorf("engram: executable %q not found: %w", "engram", cause)

	err := Unavailable(plain)

	if !errors.Is(err, ErrSourceUnavailable) {
		t.Error("the error does not say the source is unavailable")
	}
	if !errors.Is(err, cause) {
		t.Error("the error lost its cause")
	}
	if got, want := err.Error(), plain.Error(); got != want {
		t.Errorf("message = %q, want %q", got, want)
	}
	if errors.Is(plain, ErrSourceUnavailable) {
		t.Error("an error that was not marked says the source is unavailable")
	}
	if Unavailable(nil) != nil {
		t.Error("Unavailable(nil) is not nil")
	}
}

func TestRunSaysWhenTheSourceIsUnavailable(t *testing.T) {
	g := newFakeGraph()
	g.fingerprints["a"] = "stored"
	src := &fakeSource{err: Unavailable(errors.New("engram: executable \"engram\" not found"))}
	svc := NewService(src, fakeExtractor{version: "v1"}, g)

	_, err := svc.Run(context.Background(), Options{})

	if !errors.Is(err, ErrSourceUnavailable) {
		t.Fatalf("Run() error = %v, want it to say the source is unavailable", err)
	}
	if len(g.fingerprints) != 1 {
		t.Error("an unavailable source changed what the graph holds")
	}
}
