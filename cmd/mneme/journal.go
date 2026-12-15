package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/Edcko/Mneme/v2/internal/adapter/cli"
	"github.com/Edcko/Mneme/v2/internal/extract"
	"github.com/Edcko/Mneme/v2/internal/graph"
	"github.com/Edcko/Mneme/v2/internal/ingest"
)

// journalExtractorVersion names what is derived from a journal memory. It is
// part of every journal fingerprint, so changing it derives them all again.
const journalExtractorVersion = "journal-none-1"

// journalDir returns the directory of the assistant's journal, empty when the
// environment names none, and whether that directory exists.
//
// The directory is MNEME_JOURNAL_DIR when set; otherwise the one the assistant
// was told to use, AKROA_MEMORY_DIR, which reaches Mneme because the assistant
// starts it with its own environment; otherwise the assistant's default,
// ~/.local/share/akroa/memory.
func journalDir(getenv func(string) string) (string, bool) {
	dir := expandHome(strings.TrimSpace(getenv(envJournalDir)), getenv)
	if dir == "" {
		dir = expandHome(strings.TrimSpace(getenv(envAkroaMemoryDir)), getenv)
	}
	if dir == "" {
		home := homeDir(getenv)
		if home == "" {
			return "", false
		}
		dir = filepath.Join(home, ".local", "share", "akroa", "memory")
	}
	info, err := os.Stat(dir)
	return dir, err == nil && info.IsDir()
}

// homeDir returns the home directory named by the environment, or nothing. It
// reads the variables os.UserHomeDir reads, through getenv, so that the
// environment a caller passes is the only one that counts.
func homeDir(getenv func(string) string) string {
	switch runtime.GOOS {
	case "windows":
		return getenv("USERPROFILE")
	case "plan9":
		return getenv("home")
	}
	return getenv("HOME")
}

// expandHome replaces a leading ~ by the home directory, as the assistant does
// with the directory it is given. Without a home the path stays as written.
func expandHome(path string, getenv func(string) string) string {
	if path != "~" && !strings.HasPrefix(path, "~/") && !strings.HasPrefix(path, `~\`) {
		return path
	}
	home := homeDir(getenv)
	if home == "" {
		return path
	}
	return filepath.Join(home, path[1:])
}

// noFacts derives nothing from a memory. The journal has no entities yet: its
// memories are found by their words and by their time.
type noFacts struct{}

var _ extract.Extractor = noFacts{}

func (noFacts) Version() string { return journalExtractorVersion }

func (noFacts) Extract(string) extract.Result { return extract.Result{} }

// lazyJournal is the journal's ingestion as the command line sees it: a call
// opens the graph first when nothing has yet.
type lazyJournal struct{ g *lazyGraph }

var _ cli.Ingester = lazyJournal{}

func (l lazyJournal) Run(ctx context.Context, o ingest.Options) (ingest.Report, error) {
	if _, _, err := l.g.services(); err != nil {
		return ingest.Report{}, err
	}
	return l.g.journal.Run(ctx, o)
}

// Active reports whether the journal takes part in an ingestion. It does when
// its directory exists. It also does while the graph still holds memories of a
// journal whose directory is gone: the owner deleted it, and a run is what
// removes them from the graph. A directory that never existed leaves the
// ingestion as it was before there was a journal.
func (l lazyJournal) Active(ctx context.Context) (bool, error) {
	if l.g.journalExists {
		return true, nil
	}
	if _, _, err := l.g.services(); err != nil {
		return false, err
	}
	kept, err := l.g.store.ForSource(graph.SourceJournal).Fingerprints(ctx, "")
	return len(kept) > 0, err
}
