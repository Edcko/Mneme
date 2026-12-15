// Command mneme turns engram memories into a temporal knowledge graph and
// serves it through a CLI, an MCP server and a terminal UI. It also reads the
// journal of the assistant Akroa, and recalls over both.
package main

import (
	"context"
	"io"
	"os"
	"os/signal"
	"runtime/debug"
	"syscall"
	"time"

	"github.com/Edcko/Mneme/v2/internal/adapter/cli"
	"github.com/Edcko/Mneme/v2/internal/adapter/mcp"
	"github.com/Edcko/Mneme/v2/internal/adapter/tui"
)

// version is set at build time with -ldflags "-X main.version=<value>". Left
// empty, the program reports the version the Go toolchain recorded in it.
var version string

// readBuildInfo reads what the Go toolchain recorded in the program. Tests
// replace it.
var readBuildInfo = debug.ReadBuildInfo

// reportedVersion is the version every interface shows. One set at build time
// wins. Otherwise it is the module version the toolchain recorded: the release
// for a program installed with "go install ...@<version>", and a version
// derived from the commit for a build from a checkout. A program that carries
// no such record, as a test binary does, reports "dev".
func reportedVersion() string {
	if version != "" {
		return version
	}
	if info, ok := readBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return "dev"
}

// mcpFreshness is how old the graph may be before the MCP server refreshes it
// from engram ahead of answering.
const mcpFreshness = time.Minute

const (
	envDataDir    = "MNEME_DATA_DIR"
	envEngramBin  = "MNEME_ENGRAM_BIN"
	envJournalDir = "MNEME_JOURNAL_DIR"
	// envAkroaMemoryDir is the assistant's own variable: when it was told
	// where to keep its memory, Mneme reads it from there.
	envAkroaMemoryDir = "AKROA_MEMORY_DIR"
	databaseFile      = "mneme.db"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr, os.Getenv)
	stop()
	os.Exit(code)
}

// run wires the adapters around the core and executes one command. It returns
// the process exit code.
func run(ctx context.Context, args []string, stdout, stderr io.Writer, getenv func(string) string) int {
	g := &lazyGraph{getenv: getenv}
	defer g.close()
	// The journal is a directory that may not be there: the assistant creates
	// it with its first event, and the owner may delete it.
	var journal cli.Ingester
	var journalActive func(context.Context) (bool, error)
	if dir, exists := journalDir(getenv); dir != "" {
		g.journalDir, g.journalExists = dir, exists
		journal, journalActive = lazyJournal{g}, lazyJournal{g}.Active
	}

	// The command line, the MCP server and the terminal UI show one version.
	shown := reportedVersion()
	app := &cli.App{
		Queries:       lazyQueries{g},
		Ingester:      lazyIngester{g},
		Journal:       journal,
		JournalActive: journalActive,
		Recaller:      lazyRecaller{g},
		Version:       shown,
		Stdout:        stdout,
		Stderr:        stderr,
		Environment: []cli.Setting{
			{Name: envDataDir, Meaning: "Directory of the graph database (default ~/.mneme)"},
			{Name: envEngramBin, Meaning: "The engram executable to read from (default engram)"},
			{Name: envJournalDir, Meaning: "Directory of the assistant's journal (default $AKROA_MEMORY_DIR, then ~/.local/share/akroa/memory)"},
		},
	}
	// Both servers open the graph before they start, so a store that cannot be
	// opened is reported at once instead of on the first query.
	app.ServeMCP = func(context.Context) error {
		queries, ingester, err := g.services()
		if err != nil {
			return err
		}
		return mcp.ServeStdio(mcp.Config{
			Queries:   queries,
			Ingester:  ingester,
			Freshness: mcpFreshness,
			Version:   shown,
		})
	}
	app.RunTUI = func(ctx context.Context, project string) error {
		queries, _, err := g.services()
		if err != nil {
			return err
		}
		return tui.Run(ctx, queries, tui.Options{Project: project, Version: shown})
	}
	return app.Run(ctx, args)
}
