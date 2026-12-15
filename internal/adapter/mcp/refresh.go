package mcp

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/Edcko/Mneme/v2/internal/ingest"
)

// attempt is the outcome of one refresh.
type attempt struct {
	at   time.Time
	err  error
	rep  ingest.Report
	warn string
}

// refresher keeps the graph fresh. One mutex serializes refreshes, so calls
// that arrive while one runs wait for it and then find the scope fresh.
type refresher struct {
	ingester  Ingester
	freshness time.Duration
	now       func() time.Time

	mu       sync.Mutex
	attempts map[string]attempt // keyed by project; "" is every project
}

func newRefresher(cfg Config) *refresher {
	now := cfg.Now
	if now == nil {
		now = time.Now
	}
	return &refresher{ingester: cfg.Ingester, freshness: cfg.Freshness, now: now, attempts: map[string]attempt{}}
}

// ensure refreshes project when it is stale and returns a warning line when
// the latest attempt for it failed. Failed attempts count as attempts: the
// next one waits for the freshness window. An attempt that failed because its
// own caller gave up is the exception: it says nothing about the source, so
// the next call tries again.
func (r *refresher) ensure(ctx context.Context, project string) string {
	if r.ingester == nil || r.freshness <= 0 {
		return ""
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	if a, ok := r.latest(project); ok && r.now().Sub(a.at) < r.freshness {
		return a.warn
	}
	rep, err := r.ingester.Run(ctx, ingest.Options{Project: project})
	a := attempt{at: r.now(), err: err, rep: rep, warn: warning(rep, err)}
	if err != nil && ctx.Err() != nil {
		return a.warn
	}
	r.attempts[project] = a
	return a.warn
}

// last returns the most recent refresh that covers project.
func (r *refresher) last(project string) (attempt, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.latest(project)
}

// latest picks the newer of the project's own attempt and the full one, which
// also covers every project. The caller holds mu.
func (r *refresher) latest(project string) (attempt, bool) {
	own, okOwn := r.attempts[project]
	all, okAll := r.attempts[""]
	switch {
	case okOwn && okAll:
		if all.at.After(own.at) {
			return all, true
		}
		return own, true
	case okAll:
		return all, true
	}
	return own, okOwn
}

func warning(rep ingest.Report, err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ingest.ErrPartial):
		return fmt.Sprintf("Note: the graph refresh was incomplete (%d memories failed); results may be stale.", rep.Failed)
	default:
		return fmt.Sprintf("Note: the graph refresh failed (%v); results may be stale.", err)
	}
}

// enabled reports whether automatic refresh is configured.
func (r *refresher) enabled() bool { return r.ingester != nil && r.freshness > 0 }
