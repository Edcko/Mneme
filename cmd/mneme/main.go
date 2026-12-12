// Command mneme turns engram memories into a temporal knowledge graph and
// serves it through a CLI, an MCP server and a terminal UI.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Edcko/Mneme/internal/adapter/cli"
	"github.com/Edcko/Mneme/internal/adapter/engram"
	"github.com/Edcko/Mneme/internal/adapter/mcp"
	"github.com/Edcko/Mneme/internal/adapter/sqlite"
	"github.com/Edcko/Mneme/internal/adapter/tui"
	"github.com/Edcko/Mneme/internal/extract/rules"
	"github.com/Edcko/Mneme/internal/ingest"
	"github.com/Edcko/Mneme/internal/query"
)

// version is set at build time with -ldflags "-X main.version=<value>".
var version = "dev"

// mcpFreshness is how old the graph may be before the MCP server refreshes it
// from engram ahead of answering.
const mcpFreshness = time.Minute

const (
	envDataDir   = "MNEME_DATA_DIR"
	envEngramBin = "MNEME_ENGRAM_BIN"
	databaseFile = "mneme.db"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr, os.Getenv)
	stop()
	os.Exit(code)
}

// run wires the adapters around the core and executes one command. It returns
// the process exit code.
//
// The store is opened only for commands that work on the graph, so asking for
// help never creates the data directory.
func run(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	app := &cli.App{
		Version: version,
		Stdout:  stdout,
		Stderr:  stderr,
		Environment: []cli.Setting{
			{Name: envDataDir, Meaning: "Directory of the graph database (default ~/.mneme)"},
			{Name: envEngramBin, Meaning: "The engram executable to read from (default engram)"},
		},
	}
	if !cli.NeedsGraph(args) {
		return app.Run(ctx, args)
	}

	dir, err := dataDir(getenv)
	if err != nil {
		fmt.Fprintf(stderr, "mneme: %v\n", err)
		return 1
	}
	// The graph is derived from private memories, so its directory is private.
	if err := os.MkdirAll(dir, 0o700); err != nil {
		fmt.Fprintf(stderr, "mneme: create the data directory: %v\n", err)
		return 1
	}
	database := filepath.Join(dir, databaseFile)
	if err := createPrivate(database); err != nil {
		fmt.Fprintf(stderr, "mneme: create the graph store: %v\n", err)
		return 1
	}
	store, err := sqlite.Open(database)
	if err != nil {
		fmt.Fprintf(stderr, "mneme: open the graph store: %v\n", err)
		return 1
	}
	defer store.Close()

	source := engram.New(engram.Options{Bin: strings.TrimSpace(getenv(envEngramBin))})
	queries := query.NewService(store)
	ingester := ingest.NewService(source, rules.New(), store)

	app.Queries = queries
	app.Ingester = ingester
	app.ServeMCP = func(context.Context) error {
		return mcp.ServeStdio(mcp.Config{
			Queries:   queries,
			Ingester:  ingester,
			Freshness: mcpFreshness,
			Version:   version,
		})
	}
	app.RunTUI = func(ctx context.Context, project string) error {
		return tui.Run(ctx, queries, tui.Options{Project: project, Version: version})
	}
	return app.Run(ctx, args)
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
