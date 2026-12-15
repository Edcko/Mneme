package cli

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Edcko/Mneme/v2/internal/ingest"
)

// scripted is an Ingester that answers what it was given and notes its turn.
type scripted struct {
	name   string
	order  *[]string
	report ingest.Report
	err    error
	opts   ingest.Options
	called bool
}

func (s *scripted) Run(_ context.Context, o ingest.Options) (ingest.Report, error) {
	s.called = true
	s.opts = o
	*s.order = append(*s.order, s.name)
	return s.report, s.err
}

type journalHarness struct {
	*harness
	engram, journal *scripted
	order           []string
}

func newJournalHarness() *journalHarness {
	j := &journalHarness{harness: newHarness()}
	j.engram = &scripted{name: "engram", order: &j.order, report: ingest.Report{Scanned: 3}}
	j.journal = &scripted{name: "journal", order: &j.order, report: ingest.Report{Scanned: 8}}
	j.app.Ingester = j.engram
	j.app.Journal = j.journal
	return j
}

// headings returns the lines of out that end with a colon: the report headings.
func headings(out string) []string {
	var found []string
	for _, l := range strings.Split(out, "\n") {
		if strings.HasSuffix(l, ":") {
			found = append(found, l)
		}
	}
	return found
}

func TestIngestWithoutJournalPrintsAsBefore(t *testing.T) {
	for _, args := range [][]string{{"ingest"}, {"ingest", "--project", "p"}} {
		j := newJournalHarness()
		if len(args) == 1 {
			j.app.Journal = nil
		}
		before := newHarness()
		before.i.report = j.engram.report
		before.run(args...)
		if code := j.run(args...); code != 0 {
			t.Fatalf("%v: code = %d, stderr %q", args, code, j.stderr.String())
		}
		if j.stdout.String() != before.stdout.String() || j.stderr.Len() != 0 {
			t.Errorf("%v: stdout %q, want %q; stderr %q", args, j.stdout.String(), before.stdout.String(), j.stderr.String())
		}
		if j.journal.called {
			t.Errorf("%v: the journal ran", args)
		}
	}
}

func TestIngestRunsEngramThenTheJournal(t *testing.T) {
	j := newJournalHarness()
	if code := j.run("ingest"); code != 0 {
		t.Fatalf("code = %d, stderr %q", code, j.stderr.String())
	}
	if strings.Join(j.order, ",") != "engram,journal" {
		t.Errorf("order = %v", j.order)
	}
	if want := (ingest.Options{AllowEmpty: true}); j.journal.opts != want {
		t.Errorf("journal options = %+v, want %+v", j.journal.opts, want)
	}
	if got := headings(j.stdout.String()); strings.Join(got, ",") != "engram:,journal:" {
		t.Errorf("headings = %v in:\n%s", got, j.stdout.String())
	}
	out := j.stdout.String()
	if i := strings.Index(out, "engram:\nscanned"); i != 0 || !strings.Contains(out, "journal:\nscanned") {
		t.Errorf("a heading does not lead its report:\n%s", out)
	}
	if j.stderr.Len() != 0 {
		t.Errorf("stderr = %q", j.stderr.String())
	}
}

func TestIngestAllowEmptyReachesEngramOnly(t *testing.T) {
	j := newJournalHarness()
	j.run("ingest", "--allow-empty")
	if !j.engram.opts.AllowEmpty || !j.journal.opts.AllowEmpty {
		t.Errorf("options: engram %+v journal %+v", j.engram.opts, j.journal.opts)
	}
	j = newJournalHarness()
	j.run("ingest")
	if j.engram.opts.AllowEmpty {
		t.Errorf("engram options = %+v", j.engram.opts)
	}
}

func TestIngestWarningsFollowTheirReport(t *testing.T) {
	j := newJournalHarness()
	j.journal.report.Warnings = []string{"journal/2026-12-11.jsonl:4: not a JSON object", "notes.jsonl:2: unknown kind"}
	if code := j.run("ingest"); code != 0 {
		t.Fatalf("code = %d", code)
	}
	want := "mneme: warning: journal/2026-12-11.jsonl:4: not a JSON object\nmneme: warning: notes.jsonl:2: unknown kind\n"
	if j.stderr.String() != want {
		t.Errorf("stderr = %q, want %q", j.stderr.String(), want)
	}
	if strings.Contains(j.stdout.String(), "warning") {
		t.Errorf("a warning reached stdout: %q", j.stdout.String())
	}
}

func TestIngestMissingEngramIsAWarningWhenTheJournalIsActive(t *testing.T) {
	j := newJournalHarness()
	j.engram.err = ingest.Unavailable(errors.New("engram not found"))
	if code := j.run("ingest"); code != 0 {
		t.Fatalf("code = %d, stderr %q", code, j.stderr.String())
	}
	contains(t, "stderr", j.stderr.String(), "warning: ", "engram not found")
	if got := headings(j.stdout.String()); strings.Join(got, ",") != "journal:" {
		t.Errorf("headings = %v", got)
	}
	if !j.journal.called {
		t.Error("the journal did not run")
	}
}

func TestIngestMissingEngramWithoutJournalIsTheErrorOfToday(t *testing.T) {
	h := newHarness()
	h.i.err = ingest.Unavailable(errors.New("engram not found"))
	if code := h.run("ingest"); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	if h.stdout.Len() != 0 || !strings.HasPrefix(h.stderr.String(), "mneme: ") || strings.Contains(h.stderr.String(), "warning") {
		t.Errorf("stdout %q stderr %q", h.stdout.String(), h.stderr.String())
	}
}

func TestIngestMissingEngramExitStatusIsTheJournals(t *testing.T) {
	j := newJournalHarness()
	j.engram.err = ingest.Unavailable(errors.New("engram not found"))
	j.journal.err = errors.New("cannot read journal")
	if code := j.run("ingest"); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	contains(t, "stderr", j.stderr.String(), "warning: ", "mneme: cannot read journal")
}

func TestIngestEngramFailuresKeepTheirMessageAndStillRunTheJournal(t *testing.T) {
	tests := []struct {
		name   string
		err    error
		report ingest.Report
		want   []string
	}{
		{"other failure", errors.New("database is locked"), ingest.Report{}, []string{"mneme: database is locked"}},
		{"empty snapshot", ingest.ErrEmptySnapshot, ingest.Report{}, []string{"the source returned nothing", "--allow-empty"}},
		{"partial", ingest.ErrPartial, ingest.Report{Failed: 1, Failures: []string{"obs 4: bad"}},
			[]string{"1 memories could not be ingested", "obs 4: bad"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			j := newJournalHarness()
			j.engram.err, j.engram.report = tt.err, tt.report
			if code := j.run("ingest"); code != 1 {
				t.Errorf("code = %d, want 1", code)
			}
			contains(t, "stderr", j.stderr.String(), tt.want...)
			if !j.journal.called {
				t.Error("the journal did not run")
			}
			contains(t, "stdout", j.stdout.String(), "journal:", "scanned")
		})
	}
}

func TestIngestEngramFailureStaysEvenWhenTheJournalSucceeds(t *testing.T) {
	j := newJournalHarness()
	j.engram.err = errors.New("database is locked")
	if code := j.run("ingest"); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
}

func TestIngestJournalFailures(t *testing.T) {
	j := newJournalHarness()
	j.journal.err = errors.New("cannot read journal")
	if code := j.run("ingest"); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	contains(t, "stderr", j.stderr.String(), "mneme: cannot read journal")
	contains(t, "stdout", j.stdout.String(), "engram:")

	j = newJournalHarness()
	j.journal.err, j.journal.report = ingest.ErrPartial, ingest.Report{Scanned: 8, Failed: 2, Failures: []string{"a", "b"}}
	j.journal.report.Warnings = []string{"w1"}
	if code := j.run("ingest"); code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	contains(t, "stdout", j.stdout.String(), "journal:", "scanned", "8")
	contains(t, "stderr", j.stderr.String(), "warning: w1", "2 memories could not be ingested", "  a\n", "  b\n")
}

func TestIngestLeavesOutAJournalThatIsNotActive(t *testing.T) {
	j := newJournalHarness()
	j.app.JournalActive = func(context.Context) (bool, error) { return false, nil }
	before := newHarness()
	before.i.report = j.engram.report
	before.run("ingest")

	if code := j.run("ingest"); code != 0 {
		t.Fatalf("code = %d, stderr %q", code, j.stderr.String())
	}
	if j.stdout.String() != before.stdout.String() || j.stderr.Len() != 0 {
		t.Errorf("stdout %q, want %q; stderr %q", j.stdout.String(), before.stdout.String(), j.stderr.String())
	}
	if j.journal.called {
		t.Error("a journal that is not active ran")
	}
}

func TestIngestRunsAJournalThatIsActive(t *testing.T) {
	j := newJournalHarness()
	j.app.JournalActive = func(context.Context) (bool, error) { return true, nil }

	if code := j.run("ingest"); code != 0 {
		t.Fatalf("code = %d, stderr %q", code, j.stderr.String())
	}
	if got := headings(j.stdout.String()); len(got) != 2 || got[0] != "engram:" || got[1] != "journal:" {
		t.Errorf("headings = %v, want engram: then journal:", got)
	}
}

func TestIngestOfOneProjectDoesNotAskAboutTheJournal(t *testing.T) {
	j := newJournalHarness()
	asked := false
	j.app.JournalActive = func(context.Context) (bool, error) { asked = true; return true, nil }

	j.run("ingest", "--project", "p")

	if asked || j.journal.called {
		t.Errorf("asked = %v, journal ran = %v; want neither: the journal has no projects", asked, j.journal.called)
	}
}

func TestIngestFailsWhenItCannotTellWhetherThereIsAJournal(t *testing.T) {
	j := newJournalHarness()
	j.app.JournalActive = func(context.Context) (bool, error) { return false, errors.New("cannot open the graph") }

	code := j.run("ingest")

	if code != 1 || j.stdout.Len() != 0 || !strings.Contains(j.stderr.String(), "mneme: cannot open the graph") {
		t.Errorf("code = %d, stdout %q, stderr %q", code, j.stdout.String(), j.stderr.String())
	}
	if j.engram.called || j.journal.called {
		t.Error("a source ran after the failure")
	}
}
