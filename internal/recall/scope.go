package recall

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Edcko/Mneme/v2/internal/graph"
	"github.com/Edcko/Mneme/v2/internal/ingest"
)

// everyProject is the project name that stands for all of them.
const everyProject = ""

// scope is the stored projects an answer covers, by name. An empty scope
// covers every project.
type scope []string

// single reports whether the scope is exactly one project.
func (sc scope) single() bool { return len(sc) == 1 }

// targets returns the project names to read and to refresh the scope by.
func (sc scope) targets() []string {
	if len(sc) == 0 {
		return []string{everyProject}
	}
	return sc
}

// findScope returns the stored projects that name means: the ones whose name
// equals it without regard to case and accents. known is false when the name
// is not empty and means none; the scope then covers every project.
func (s *Service) findScope(ctx context.Context, name string) (sc scope, known bool, err error) {
	want := fold(strings.TrimSpace(name))
	if want == "" {
		return nil, true, nil
	}
	stored, err := s.store.Projects(ctx)
	if err != nil {
		return nil, false, fmt.Errorf("recall: list projects: %w", err)
	}
	for _, p := range stored {
		if fold(strings.TrimSpace(p)) == want {
			sc = append(sc, p)
		}
	}
	return sc, len(sc) > 0, nil
}

// prepare settles what the answer covers: it resolves the request's project
// and refreshes the graph first when the request allows it. A failed refresh
// and a project nobody knows are warnings; a cancelled context is an error.
func (s *Service) prepare(ctx context.Context, req Request) (scope, []string, error) {
	sc, known, err := s.findScope(ctx, req.Project)
	if err != nil {
		return nil, nil, err
	}
	var warnings []string
	// The journal has no engram behind it, so a request for it alone never
	// wakes engram.
	if req.Refresh && s.refresher != nil && req.Source != graph.SourceJournal {
		if warnings, err = s.refresh(ctx, sc, req.MaxAge); err != nil {
			return nil, nil, err
		}
		if !known {
			// The refresh covered every project, so it may have brought the
			// one the request names.
			if sc, known, err = s.findScope(ctx, req.Project); err != nil {
				return nil, nil, err
			}
		}
	}
	if req.Refresh && s.Journal != nil && strings.TrimSpace(req.Project) == "" && req.Source != graph.SourceEngram {
		w, err := s.refreshJournal(ctx)
		if err != nil {
			return nil, nil, err
		}
		warnings = append(warnings, w...)
	}
	if !known {
		warnings = append(warnings, fmt.Sprintf("no project is named %q, so every project was searched", req.Project))
	}
	return sc, warnings, nil
}

// refresh runs the refresher over each project of the scope whose last run is
// missing or older than maxAge, by its stored name. It returns one warning
// for each run that failed.
func (s *Service) refresh(ctx context.Context, sc scope, maxAge time.Duration) ([]string, error) {
	var warnings []string
	for _, project := range sc.targets() {
		stats, err := s.store.Stats(ctx, project)
		if err != nil {
			return nil, fmt.Errorf("recall: read stats: %w", err)
		}
		if !s.stale(stats, maxAge) {
			continue
		}
		_, runErr := s.refresher.Run(ctx, ingest.Options{Project: project})
		switch {
		case runErr == nil:
		case ctx.Err() != nil:
			return nil, fmt.Errorf("recall: refresh: %w", runErr)
		case errors.Is(runErr, ingest.ErrPartial):
			warnings = append(warnings, "the graph was refreshed but some memories could not be ingested: "+runErr.Error())
		default:
			// The source failed, and it would fail for the next project too.
			return append(warnings, "the graph could not be refreshed, so the answer comes from what was stored: "+runErr.Error()), nil
		}
	}
	return warnings, nil
}

// refreshJournal reads the journal. It has no maximum age: reading it is
// cheap, and an empty journal is a valid state that retires what it held. The
// warnings inside its report are not repeated; `mneme ingest` shows them.
func (s *Service) refreshJournal(ctx context.Context) ([]string, error) {
	_, err := s.Journal.Run(ctx, ingest.Options{AllowEmpty: true})
	switch {
	case err == nil:
		return nil, nil
	case ctx.Err() != nil:
		return nil, fmt.Errorf("recall: read journal: %w", err)
	case errors.Is(err, ingest.ErrPartial):
		return []string{"the journal was read but some of it could not be stored: " + err.Error()}, nil
	}
	return []string{"the journal could not be read, so the answer comes from what was stored: " + err.Error()}, nil
}

// stale reports whether the last run is missing or older than maxAge.
func (s *Service) stale(stats graph.Stats, maxAge time.Duration) bool {
	if stats.IngestedAt == nil || maxAge <= 0 {
		return true
	}
	return s.Now().Sub(*stats.IngestedAt) > maxAge
}

// graphOf describes the part of the graph the scope covers. The scope is as
// fresh as its oldest project: IngestedAt is the earliest of the projects'
// last runs, and nil when one of them has none.
func (s *Service) graphOf(ctx context.Context, sc scope) (Graph, error) {
	var g Graph
	var oldest *time.Time
	for i, project := range sc.targets() {
		stats, err := s.store.Stats(ctx, project)
		if err != nil {
			return Graph{}, fmt.Errorf("recall: read stats: %w", err)
		}
		g.Memories += stats.Memories
		switch {
		case i == 0:
			oldest = stats.IngestedAt
		case oldest == nil || stats.IngestedAt == nil:
			oldest = nil
		case stats.IngestedAt.Before(*oldest):
			oldest = stats.IngestedAt
		}
	}
	g.IngestedAt = utc(oldest)
	return g, nil
}
