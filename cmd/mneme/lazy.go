package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/Edcko/Mneme/v2/internal/adapter/cli"
	"github.com/Edcko/Mneme/v2/internal/adapter/engram"
	"github.com/Edcko/Mneme/v2/internal/adapter/journal"
	"github.com/Edcko/Mneme/v2/internal/adapter/sqlite"
	"github.com/Edcko/Mneme/v2/internal/extract/rules"
	"github.com/Edcko/Mneme/v2/internal/graph"
	"github.com/Edcko/Mneme/v2/internal/ingest"
	"github.com/Edcko/Mneme/v2/internal/query"
	"github.com/Edcko/Mneme/v2/internal/recall"
)

// lazyGraph opens the graph store the first time a use case is needed. A
// command that stops earlier, such as the help or a usage error, therefore
// creates neither the data directory nor the database.
type lazyGraph struct {
	getenv func(string) string
	// journalDir is the directory of the assistant's journal, empty when the
	// environment names none; journalExists tells whether it is there.
	journalDir    string
	journalExists bool

	once     sync.Once
	store    *sqlite.Store
	queries  *query.Service
	ingester *ingest.Service
	// journal ingests the journal; nil when the environment names none.
	journal  *ingest.Service
	recaller *recall.Service
	err      error
}

// services returns the use cases, opening the store on the first call. A
// failure is remembered: the store is not opened a second time.
func (g *lazyGraph) services() (*query.Service, *ingest.Service, error) {
	g.once.Do(func() { g.err = g.open() })
	return g.queries, g.ingester, g.err
}

func (g *lazyGraph) open() error {
	dir, err := dataDir(g.getenv)
	if err != nil {
		return err
	}
	// The graph holds the text of private memories, so its directory is
	// private. The store creates its file private as well.
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create the data directory: %w", err)
	}
	store, err := sqlite.Open(filepath.Join(dir, databaseFile))
	if err != nil {
		return fmt.Errorf("open the graph store: %w", err)
	}

	source := engram.New(engram.Options{Bin: strings.TrimSpace(g.getenv(envEngramBin))})
	extractor := rules.New()
	g.store = store
	g.queries = query.NewService(store)
	g.ingester = ingest.NewService(source, extractor, store)
	// A recall refreshes the graph through the same ingestion as `mneme ingest`.
	g.recaller = recall.NewService(store, extractor, g.ingester)
	if g.journalDir != "" {
		// Each source sees the store as its own: a run of the journal never
		// retires or replaces what engram stored, and the reverse. A directory
		// that is not there is an empty journal: a run then removes what the
		// graph kept of one that was deleted.
		g.journal = ingest.NewService(
			journal.New(journal.Options{Dir: g.journalDir}), noFacts{}, store.ForSource(graph.SourceJournal))
		g.recaller.Journal = g.journal
	}
	return nil
}

// close releases the store when it was opened.
func (g *lazyGraph) close() {
	if g.store != nil {
		g.store.Close()
	}
}

// dataDir returns the directory that holds Mneme's own database:
// MNEME_DATA_DIR when set, otherwise ~/.mneme.
func dataDir(getenv func(string) string) (string, error) {
	if dir := strings.TrimSpace(getenv(envDataDir)); dir != "" {
		return dir, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("locate the home directory (set %s to choose one): %w", envDataDir, err)
	}
	return filepath.Join(home, ".mneme"), nil
}

// lazyQueries, lazyIngester and lazyRecaller are the use cases as the command
// line sees them: each call opens the graph first when nothing has yet.
type (
	lazyQueries  struct{ g *lazyGraph }
	lazyIngester struct{ g *lazyGraph }
	lazyRecaller struct{ g *lazyGraph }
)

var (
	_ cli.Queries  = lazyQueries{}
	_ cli.Ingester = lazyIngester{}
	_ cli.Recaller = lazyRecaller{}
	_ cli.Recaller = (*recall.Service)(nil)
)

func (l lazyQueries) Search(ctx context.Context, f query.EntityFilter) ([]graph.Entity, error) {
	q, _, err := l.g.services()
	if err != nil {
		return nil, err
	}
	return q.Search(ctx, f)
}

func (l lazyQueries) Resolve(ctx context.Context, project, ref string) (graph.Entity, error) {
	q, _, err := l.g.services()
	if err != nil {
		return graph.Entity{}, err
	}
	return q.Resolve(ctx, project, ref)
}

func (l lazyQueries) Entity(ctx context.Context, id int64) (query.EntityDetail, error) {
	q, _, err := l.g.services()
	if err != nil {
		return query.EntityDetail{}, err
	}
	return q.Entity(ctx, id)
}

func (l lazyQueries) Traverse(ctx context.Context, seed int64, depth, maxNodes int) (graph.Neighborhood, error) {
	q, _, err := l.g.services()
	if err != nil {
		return graph.Neighborhood{}, err
	}
	return q.Traverse(ctx, seed, depth, maxNodes)
}

func (l lazyQueries) History(ctx context.Context, id int64) ([]graph.Relation, error) {
	q, _, err := l.g.services()
	if err != nil {
		return nil, err
	}
	return q.History(ctx, id)
}

func (l lazyQueries) Communities(ctx context.Context, project string, limit int) ([]graph.Community, error) {
	q, _, err := l.g.services()
	if err != nil {
		return nil, err
	}
	return q.Communities(ctx, project, limit)
}

func (l lazyQueries) Stats(ctx context.Context, project string) (graph.Stats, error) {
	q, _, err := l.g.services()
	if err != nil {
		return graph.Stats{}, err
	}
	return q.Stats(ctx, project)
}

func (l lazyIngester) Run(ctx context.Context, o ingest.Options) (ingest.Report, error) {
	_, i, err := l.g.services()
	if err != nil {
		return ingest.Report{}, err
	}
	return i.Run(ctx, o)
}

func (l lazyRecaller) Recall(ctx context.Context, req recall.Request) (recall.Answer, error) {
	// A question with nothing to search for is a usage error and, like every
	// other one, must not create the data directory. A request that lists by
	// time or by source needs no question.
	if !recall.Searchable(req.Question) && !req.Listing() {
		return recall.Answer{}, recall.ErrNoTerms
	}
	if _, _, err := l.g.services(); err != nil {
		return recall.Answer{}, err
	}
	return l.g.recaller.Recall(ctx, req)
}
