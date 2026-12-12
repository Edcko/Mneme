package ingest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"sort"
	"time"

	"github.com/Edcko/Mneme/internal/extract"
)

var (
	// ErrEmptySnapshot reports that the source returned nothing while the
	// graph still holds ingested memories. Retiring everything on what may be
	// a failed read would be destructive, so it needs Options.AllowEmpty.
	ErrEmptySnapshot = errors.New("ingest: the source returned no memories; refusing to retire the ingested ones")

	// ErrPartial reports that the run finished but some memories failed. The
	// Report returned with it holds the counts and the first failures.
	ErrPartial = errors.New("ingest: some memories could not be ingested")
)

// maxFailures caps how many failure messages a Report keeps.
const maxFailures = 5

// Options selects what a run covers.
type Options struct {
	// Project restricts the run to one project; empty means every project.
	Project string
	// AllowEmpty lets an empty snapshot retire the ingested memories.
	AllowEmpty bool
}

// Report summarizes a run.
type Report struct {
	// Scanned counts the memories read from the source.
	Scanned int
	// Applied counts the memories whose facts were written.
	Applied int
	// Unchanged counts the live memories the graph already reflected.
	Unchanged int
	// Retired counts the memories that stopped being live.
	Retired int
	// Failed counts the memories that could not be written.
	Failed               int
	RelationsAdded       int
	RelationsInvalidated int
	// Failures holds the first failure messages.
	Failures []string
	Duration time.Duration
}

func (r *Report) fail(memoryID string, err error) {
	r.Failed++
	if len(r.Failures) < maxFailures {
		r.Failures = append(r.Failures, fmt.Sprintf("%s: %v", memoryID, err))
	}
}

func (r *Report) count(a Applied) {
	r.RelationsAdded += a.RelationsAdded
	r.RelationsInvalidated += a.RelationsInvalidated
}

// Service ingests memories from a source into the graph.
type Service struct {
	src Source
	ex  extract.Extractor
	g   Graph
	// Now dates retirements and measures the run; tests replace it.
	Now func() time.Time
}

// NewService builds a Service.
func NewService(src Source, ex extract.Extractor, g Graph) *Service {
	return &Service{src: src, ex: ex, g: g, Now: time.Now}
}

// Run brings the graph in step with the source.
//
// A live memory whose fingerprint is already recorded is skipped, so a run
// with no source change writes nothing. A memory that is deleted, superseded
// or absent from the snapshot is retired. One failing memory does not stop
// the run: the others are still processed and Run returns ErrPartial.
func (s *Service) Run(ctx context.Context, o Options) (Report, error) {
	start := s.Now()
	var r Report

	mems, err := s.src.Snapshot(ctx, o.Project)
	if err != nil {
		return r, fmt.Errorf("ingest: read snapshot: %w", err)
	}
	known, err := s.g.Fingerprints(ctx, o.Project)
	if err != nil {
		return r, fmt.Errorf("ingest: read fingerprints: %w", err)
	}
	if len(mems) == 0 && len(known) > 0 && !o.AllowEmpty {
		return r, ErrEmptySnapshot
	}

	version := s.ex.Version()
	live := make(map[string]bool, len(mems))
	for _, m := range mems {
		if err := ctx.Err(); err != nil {
			return r, err
		}
		r.Scanned++
		if !m.Live() {
			continue
		}
		if m.ID == "" {
			r.fail("(no id)", errors.New("the memory has no stable identity"))
			continue
		}
		live[m.ID] = true
		fingerprint := Fingerprint(version, m)
		if known[m.ID] == fingerprint {
			r.Unchanged++
			continue
		}
		derived := Derive(s.ex.Extract(m.Title + " " + m.Content))
		applied, err := s.g.Apply(ctx, m, fingerprint, derived)
		if err != nil {
			r.fail(m.ID, err)
			continue
		}
		if applied.Unchanged {
			r.Unchanged++
			continue
		}
		r.Applied++
		r.count(applied)
	}

	var gone []string
	for id := range known {
		if !live[id] {
			gone = append(gone, id)
		}
	}
	sort.Strings(gone)
	for _, id := range gone {
		if err := ctx.Err(); err != nil {
			return r, err
		}
		retired, err := s.g.Retire(ctx, id, s.Now())
		if err != nil {
			r.fail(id, err)
			continue
		}
		r.Retired++
		r.count(retired)
	}

	r.Duration = s.Now().Sub(start)
	if r.Failed > 0 {
		return r, ErrPartial
	}
	return r, nil
}

// Fingerprint identifies the version of a memory as far as extraction is
// concerned: it changes with the extractor version and with the fields that
// decide which facts are derived, and with nothing else.
func Fingerprint(extractorVersion string, m Memory) string {
	h := sha256.New()
	for _, part := range []string{extractorVersion, m.Project, m.Title, m.Content} {
		// The length prefix keeps field boundaries from colliding.
		fmt.Fprintf(h, "%d:", len(part))
		io.WriteString(h, part)
	}
	return hex.EncodeToString(h.Sum(nil))
}
