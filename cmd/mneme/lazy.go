package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/Edcko/Mneme/internal/adapter/cli"
	"github.com/Edcko/Mneme/internal/adapter/engram"
	"github.com/Edcko/Mneme/internal/adapter/sqlite"
	"github.com/Edcko/Mneme/internal/extract/rules"
	"github.com/Edcko/Mneme/internal/graph"
	"github.com/Edcko/Mneme/internal/ingest"
	"github.com/Edcko/Mneme/internal/query"
)

// lazyGraph opens the graph store the first time a use case is needed. A
// command that stops earlier, such as the help or a usage error, therefore
// creates neither the data directory nor the database.
type lazyGraph struct {
	getenv func(string) string

	once     sync.Once
	store    *sqlite.Store
	queries  *query.Service
	ingester *ingest.Service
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
	// The graph is derived from private memories, so its directory is private.
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create the data directory: %w", err)
	}
	database := filepath.Join(dir, databaseFile)
	if err := createPrivate(database); err != nil {
		return fmt.Errorf("create the graph store: %w", err)
	}
	store, err := sqlite.Open(database)
	if err != nil {
		return fmt.Errorf("open the graph store: %w", err)
	}

	source := engram.New(engram.Options{Bin: strings.TrimSpace(g.getenv(envEngramBin))})
	g.store = store
	g.queries = query.NewService(store)
	g.ingester = ingest.NewService(source, rules.New(), store)
	return nil
}

// close releases the store when it was opened.
func (g *lazyGraph) close() {
	if g.store != nil {
		g.store.Close()
	}
}

// createPrivate creates path for its owner only when it does not exist yet. An
// existing file keeps the permissions its owner gave it. SQLite gives its
// journal files the mode of the database, so they are private as well.
func createPrivate(path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	return f.Close()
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

// lazyQueries and lazyIngester are the use cases as the command line sees
// them: each call opens the graph first when nothing has yet.
type (
	lazyQueries  struct{ g *lazyGraph }
	lazyIngester struct{ g *lazyGraph }
)

var (
	_ cli.Queries  = lazyQueries{}
	_ cli.Ingester = lazyIngester{}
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
