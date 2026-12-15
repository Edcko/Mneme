package sqlite

import (
	"context"
	"database/sql"
	"time"

	"github.com/Edcko/Mneme/v2/internal/graph"
	"github.com/Edcko/Mneme/v2/internal/ingest"
)

// view is the store as one source sees it: the write side of ingest.Graph,
// limited to the memories that source owns. A run of one source never lists,
// rewrites or retires what another source stored.
type view struct {
	db     *sql.DB
	source string
}

var _ ingest.Graph = (*view)(nil)

// ForSource returns the store as the given source sees it. The engram view is
// what the Store itself is.
func (s *Store) ForSource(source string) ingest.Graph {
	return &view{db: s.db, source: source}
}

func (v *view) isEngram() bool { return v.source == graph.SourceEngram }

// engram is the view the Store's own write methods go through.
func (s *Store) engram() *view { return &view{db: s.db, source: graph.SourceEngram} }

// Fingerprints implements ingest.Graph for the engram view.
func (s *Store) Fingerprints(ctx context.Context, project string) (map[string]string, error) {
	return s.engram().Fingerprints(ctx, project)
}

// Apply implements ingest.Graph for the engram view.
func (s *Store) Apply(ctx context.Context, m ingest.Memory, fingerprint string, d ingest.Derived) (ingest.Applied, error) {
	return s.engram().Apply(ctx, m, fingerprint, d)
}

// Retire implements ingest.Graph for the engram view.
func (s *Store) Retire(ctx context.Context, memoryID string, at time.Time) (ingest.Applied, error) {
	return s.engram().Retire(ctx, memoryID, at)
}

// Supersede implements ingest.Graph for the engram view.
func (s *Store) Supersede(ctx context.Context, m ingest.Memory, fingerprint string, at time.Time) (ingest.Applied, error) {
	return s.engram().Supersede(ctx, m, fingerprint, at)
}

// SetLinks implements ingest.Graph for the engram view.
func (s *Store) SetLinks(ctx context.Context, project string, links []graph.Link) (int, error) {
	return s.engram().SetLinks(ctx, project, links)
}

// MarkIngested implements ingest.Graph for the engram view.
func (s *Store) MarkIngested(ctx context.Context, project string, at time.Time) error {
	return s.engram().MarkIngested(ctx, project, at)
}

// OutsideReplacements implements ingest.Graph for the engram view.
func (s *Store) OutsideReplacements(ctx context.Context, project string) ([]graph.Link, error) {
	return s.engram().OutsideReplacements(ctx, project)
}
