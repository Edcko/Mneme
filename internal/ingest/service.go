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

	"github.com/Edcko/Mneme/v2/internal/extract"
	"github.com/Edcko/Mneme/v2/internal/graph"
)

var (
	// ErrEmptySnapshot reports that the source returned nothing while the
	// graph still holds ingested memories. Retiring everything on what may be
	// a failed read would be destructive, so it needs Options.AllowEmpty.
	ErrEmptySnapshot = errors.New("ingest: the source returned no memories; refusing to retire the ingested ones")

	// ErrPartial reports that the run finished but some memories failed. The
	// Report returned with it holds the counts and the first failures.
	ErrPartial = errors.New("ingest: some memories could not be ingested")

	// ErrSourceUnavailable reports that the source could not be read at all,
	// as when its program is not installed. Nothing was changed. A caller that
	// has another source may go on with that one.
	ErrSourceUnavailable = errors.New("ingest: the memory source is not available")
)

// Unavailable marks err as ErrSourceUnavailable. The message and the cause of
// err stay as they are. Unavailable(nil) is nil.
func Unavailable(err error) error {
	if err == nil {
		return nil
	}
	return unavailable{err}
}

type unavailable struct{ error }

func (u unavailable) Unwrap() error { return u.error }

func (u unavailable) Is(target error) bool { return target == ErrSourceUnavailable }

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
	// Superseded counts the memories written as replaced by another one.
	Superseded int
	// Retired counts the memories the source no longer holds.
	Retired int
	// Failed counts the memories that could not be written.
	Failed               int
	RelationsAdded       int
	RelationsInvalidated int
	// Links counts the links between memories that the graph keeps.
	Links int
	// LinksChanged counts the links added, changed or removed by the run.
	LinksChanged int
	// Failures holds the first failure messages.
	Failures []string
	// Warnings repeats what the source held and could not read.
	Warnings []string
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
// A memory whose fingerprint is already recorded is skipped, so a run with no
// source change writes nothing. A memory that another one replaced stops
// contributing facts and stays stored; a memory that is deleted or absent from
// the snapshot is retired. The links between memories are mirrored, and the
// end of the run is recorded. One failing memory does not stop the run: the
// others are still processed and Run returns ErrPartial.
func (s *Service) Run(ctx context.Context, o Options) (Report, error) {
	start := s.Now()
	var r Report

	snapshot, err := s.src.Snapshot(ctx, o.Project)
	if err != nil {
		return r, fmt.Errorf("ingest: read snapshot: %w", err)
	}
	r.Warnings = snapshot.Warnings
	known, err := s.g.Fingerprints(ctx, o.Project)
	if err != nil {
		return r, fmt.Errorf("ingest: read fingerprints: %w", err)
	}
	if len(snapshot.Memories) == 0 && len(known) > 0 && !o.AllowEmpty {
		return r, ErrEmptySnapshot
	}
	// The snapshot of one project holds only the links inside it. What a
	// memory of another project replaced was settled by a run over every
	// project, and it stays as that run left it.
	var outside []graph.Link
	if o.Project != "" {
		if outside, err = s.g.OutsideReplacements(ctx, o.Project); err != nil {
			return r, fmt.Errorf("ingest: read the replacements from other projects: %w", err)
		}
	}
	mems, links := reconcile(snapshot, outside)

	version := s.ex.Version()
	stored := make(map[string]bool, len(mems))
	for _, m := range mems {
		if err := ctx.Err(); err != nil {
			return r, err
		}
		r.Scanned++
		if m.Deleted {
			continue
		}
		if m.ID == "" {
			r.fail("(no id)", errors.New("the memory has no stable identity"))
			continue
		}
		stored[m.ID] = true
		fingerprint := Fingerprint(version, m)
		if known[m.ID] == fingerprint {
			r.Unchanged++
			continue
		}
		applied, err := s.write(ctx, m, fingerprint)
		if err != nil {
			r.fail(m.ID, err)
			continue
		}
		if applied.Unchanged {
			r.Unchanged++
			continue
		}
		if m.SupersededBy != "" {
			r.Superseded++
		} else {
			r.Applied++
		}
		r.count(applied)
	}

	var gone []string
	for id := range known {
		if !stored[id] {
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

	if err := ctx.Err(); err != nil {
		return r, err
	}
	r.Links = len(links)
	if r.LinksChanged, err = s.g.SetLinks(ctx, o.Project, links); err != nil {
		return r, fmt.Errorf("ingest: store links: %w", err)
	}

	finished := s.Now()
	if err := s.g.MarkIngested(ctx, o.Project, finished); err != nil {
		return r, fmt.Errorf("ingest: record the run: %w", err)
	}
	r.Duration = finished.Sub(start)
	if r.Failed > 0 {
		return r, ErrPartial
	}
	return r, nil
}

// write stores one memory: as a replaced one when another memory superseded
// it, with the facts derived from its text otherwise.
func (s *Service) write(ctx context.Context, m Memory, fingerprint string) (Applied, error) {
	if m.SupersededBy == "" {
		return s.g.Apply(ctx, m, fingerprint, Derive(s.ex.Extract(m.Title+" "+m.Content)))
	}
	at := m.SupersededAt
	if at.IsZero() {
		at = s.Now()
	}
	return s.g.Supersede(ctx, m, fingerprint, at)
}

// Fingerprint identifies the version of a memory as far as the graph is
// concerned. It changes with the extractor version, with the fields that
// decide which facts are derived, with the type the store keeps for recall,
// with the memory that replaced it and with whether it is private, and with
// nothing else.
func Fingerprint(extractorVersion string, m Memory) string {
	parts := []string{extractorVersion, m.Project, m.Type, m.Title, m.Content, m.SupersededBy}
	if m.Private {
		// Only a private memory adds a part, so the fingerprint of every
		// other memory stays what it was before memories could be private.
		parts = append(parts, "private")
	}
	h := sha256.New()
	for _, part := range parts {
		// The length prefix keeps field boundaries from colliding.
		fmt.Fprintf(h, "%d:", len(part))
		io.WriteString(h, part)
	}
	return hex.EncodeToString(h.Sum(nil))
}
