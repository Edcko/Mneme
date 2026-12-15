// Package cli is the command-line driving adapter of the mneme binary: it
// parses arguments, calls the use cases and prints plain text.
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/Edcko/Mneme/v2/internal/graph"
	"github.com/Edcko/Mneme/v2/internal/ingest"
	"github.com/Edcko/Mneme/v2/internal/query"
	"github.com/Edcko/Mneme/v2/internal/recall"
)

// Queries is the read side of the graph the CLI needs. *query.Service
// satisfies it.
type Queries interface {
	Search(ctx context.Context, f query.EntityFilter) ([]graph.Entity, error)
	Resolve(ctx context.Context, project, ref string) (graph.Entity, error)
	Entity(ctx context.Context, id int64) (query.EntityDetail, error)
	Traverse(ctx context.Context, seed int64, depth, maxNodes int) (graph.Neighborhood, error)
	History(ctx context.Context, id int64) ([]graph.Relation, error)
	Communities(ctx context.Context, project string, limit int) ([]graph.Community, error)
	Stats(ctx context.Context, project string) (graph.Stats, error)
}

// Ingester refreshes the graph from the memory source. *ingest.Service
// satisfies it.
type Ingester interface {
	Run(ctx context.Context, o ingest.Options) (ingest.Report, error)
}

// Recaller answers a question from the graph and the memories' text.
// *recall.Service satisfies it.
type Recaller interface {
	Recall(ctx context.Context, req recall.Request) (recall.Answer, error)
}

// Exit codes returned by App.Run.
const (
	exitOK    = 0
	exitFail  = 1
	exitUsage = 2
)

// App is the mneme command line. The composition root fills its fields.
type App struct {
	Queries  Queries
	Ingester Ingester
	// Journal ingests the journal, the second source; nil when there is none.
	Journal Ingester
	// JournalActive reports whether the journal takes part in an ingestion:
	// its directory exists, or the graph still holds memories of it, which a
	// run then retires. Nil means it always does.
	JournalActive func(ctx context.Context) (bool, error)
	Recaller      Recaller
	// ServeMCP runs the MCP server until ctx ends; nil means unavailable.
	ServeMCP func(ctx context.Context) error
	// RunTUI runs the terminal UI; nil means unavailable.
	RunTUI  func(ctx context.Context, project string) error
	Version string
	// Environment lists the variables the program reads, for the help.
	Environment []Setting
	// Now is the clock that spans and dates are read against; nil means
	// time.Now. Tests set it.
	Now    func() time.Time
	Stdout io.Writer
	Stderr io.Writer
}

// now reads the clock of the app.
func (a *App) now() time.Time {
	if a.Now == nil {
		return time.Now()
	}
	return a.Now()
}

// Setting documents one environment variable in the help.
type Setting struct {
	Name    string
	Meaning string
}

// command is one entry of the command table; usage text is generated from it.
type command struct {
	name    string
	syntax  string
	summary string
	run     func(a *App, ctx context.Context, args []string) int
}

// commands lists every command in usage order.
var commands []command

func init() {
	commands = []command{
		{"ingest", "ingest [--project P] [--allow-empty]", "Refresh the graph from the memory source", (*App).ingest},
		{"search", "search [text...] [--project P] [--type T] [--limit N]", "List entities, most mentioned first", (*App).search},
		{"recall", "recall [--project P] [--since T] [--until T] [--source S] [--limit N] [--json] [--max-age DURATION] [--no-refresh] [--] [question...]", "Answer a question from the graph and the memories, or list them by time and source", (*App).recall},
		{"entity", "entity <ref> [--project P]", "Show an entity, its relations and its evidence", (*App).entity},
		{"traverse", "traverse <ref> [--project P] [--depth N] [--max-nodes N]", "Walk the neighborhood of an entity", (*App).traverse},
		{"history", "history <ref> [--project P]", "Show every relation an entity ever had", (*App).history},
		{"communities", "communities [--project P] [--limit N]", "List groups of connected entities", (*App).communities},
		{"stats", "stats [--project P]", "Show how big the graph is", (*App).stats},
		{"mcp", "mcp", "Serve the graph to agents over MCP", (*App).mcp},
		{"tui", "tui [--project P]", "Browse the graph in a terminal UI", (*App).tui},
		{"version", "version", "Print the version", (*App).version},
		{"help", "help", "Print this help", (*App).help},
	}
}

// Run executes one command. args excludes the program name. It returns the
// process exit code: 0 on success, 1 when the command failed and 2 on a
// usage error.
func (a *App) Run(ctx context.Context, args []string) int {
	if len(args) == 0 {
		return a.help(ctx, nil)
	}
	name, rest := args[0], args[1:]
	switch name {
	case "-h", "--help":
		return a.help(ctx, nil)
	}
	for _, c := range commands {
		if c.name == name {
			return c.run(a, ctx, rest)
		}
	}
	return a.usageError("unknown command %q", name)
}

func (a *App) usageText() string {
	var b strings.Builder
	b.WriteString("mneme turns engram memories into a temporal knowledge graph.\n\nUsage: mneme <command> [arguments]\n\nCommands:\n")
	w := newTable(&b)
	for _, c := range commands {
		fmt.Fprintf(w, "  %s\t%s\n", c.name, c.summary)
	}
	w.Flush()
	b.WriteString("\nSyntax:\n")
	for _, c := range commands {
		fmt.Fprintf(&b, "  mneme %s\n", c.syntax)
	}
	b.WriteString(notesText)
	if len(a.Environment) > 0 {
		b.WriteString("\nEnvironment:\n")
		env := newTable(&b)
		for _, s := range a.Environment {
			fmt.Fprintf(env, "  %s\t%s\n", s.Name, s.Meaning)
		}
		env.Flush()
	}
	return b.String()
}

// notesText explains what the syntax lines cannot: how recall reads a moment,
// and what the journal is.
const notesText = `
Recall by time and by source:
  --since T   only memories from T on
  --until T   only memories up to T
  --source S  only memories of one source: engram or journal
  T is a span before now (30m, 2h, 3d, 1w), a date (2026-12-11; with --until, the end of
  that day) or an RFC 3339 time (2026-12-11T08:30:00-06:00).
  With any of the three the question may be left out: the memories in scope are listed,
  newest first, up to --limit.
  Examples: mneme recall --since 2h
            mneme recall --until 2026-12-11 deploy
            mneme recall --source journal --since 1d

Journal:
  The journal is the private record the assistant Akroa keeps of what it heard, what it
  did and what it was asked to remember. It is a second source next to engram: 'mneme
  ingest' and 'mneme recall' read it. 'mneme ingest --project P' leaves it out, because
  the journal has no projects. When engram is not installed and there is a journal, that
  is a warning and not an error.
  A private memory holds text that must not leave this machine: its title is a safe line,
  and its text is shown only by 'mneme recall'.
  The journal is reachable only through 'mneme recall' on this machine.
  The graph keeps a copy of the journal's text. Deleting journal files, or the whole
  directory, removes their memories from the graph the next time the journal is read.
`

func (a *App) help(_ context.Context, _ []string) int {
	fmt.Fprint(a.Stdout, a.usageText())
	return exitOK
}

func (a *App) version(_ context.Context, args []string) int {
	if _, code, ok := a.parse("version", args, 0, 0, nil); !ok {
		return code
	}
	fmt.Fprintf(a.Stdout, "mneme %s\n", a.Version)
	return exitOK
}

// usageError reports a problem with the arguments and returns exitUsage.
func (a *App) usageError(format string, v ...any) int {
	fmt.Fprintf(a.Stderr, "mneme: %s\nRun 'mneme help' for usage.\n", fmt.Sprintf(format, v...))
	return exitUsage
}

// fail reports a runtime failure and returns exitFail.
func (a *App) fail(format string, v ...any) int {
	fmt.Fprintf(a.Stderr, "mneme: %s\n", fmt.Sprintf(format, v...))
	return exitFail
}

// parse parses args for a command, accepting flags before and after the
// positional arguments. declare registers the command's flags. It returns the
// positional arguments; when ok is false the exit code to return is set.
func (a *App) parse(name string, args []string, minPos, maxPos int, declare func(fs *flag.FlagSet)) (pos []string, code int, ok bool) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	if declare != nil {
		declare(fs)
	}
	rest := args
	for {
		if err := fs.Parse(rest); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return nil, a.help(context.Background(), nil), false
			}
			return nil, a.usageError("%s: %s", name, err), false
		}
		rest = fs.Args()
		if len(rest) == 0 {
			break
		}
		pos = append(pos, rest[0])
		rest = rest[1:]
	}
	if len(pos) < minPos {
		return nil, a.usageError("%s: missing argument (usage: mneme %s)", name, syntaxOf(name)), false
	}
	if len(pos) > maxPos {
		return nil, a.usageError("%s: unexpected argument %q (usage: mneme %s)", name, pos[maxPos], syntaxOf(name)), false
	}
	return pos, exitOK, true
}

func syntaxOf(name string) string {
	for _, c := range commands {
		if c.name == name {
			return c.syntax
		}
	}
	return name
}

// typeFlag is a flag.Value that only accepts known entity types.
type typeFlag struct{ value graph.EntityType }

func (t *typeFlag) String() string { return string(t.value) }

func (t *typeFlag) Set(s string) error {
	typ := graph.EntityType(s)
	if !typ.Valid() {
		valid := make([]string, 0, len(graph.EntityTypes()))
		for _, v := range graph.EntityTypes() {
			valid = append(valid, string(v))
		}
		return fmt.Errorf("unknown type %q (valid types: %s)", s, strings.Join(valid, ", "))
	}
	t.value = typ
	return nil
}

// resolve turns a reference into an entity, reporting not-found and ambiguous
// references to the user. ok is false when the command must stop with code.
func (a *App) resolve(ctx context.Context, project, ref string) (e graph.Entity, code int, ok bool) {
	e, err := a.Queries.Resolve(ctx, project, ref)
	if err != nil {
		return graph.Entity{}, a.refError(ref, err), false
	}
	return e, exitOK, true
}

func (a *App) refError(ref string, err error) int {
	var amb *query.AmbiguousError
	switch {
	case errors.As(err, &amb):
		fmt.Fprintf(a.Stderr, "mneme: %q matches %d entities; pass an id (#N) or --project to choose one:\n", ref, len(amb.Candidates))
		w := newTable(a.Stderr)
		for _, c := range amb.Candidates {
			fmt.Fprintf(w, "  #%d\t%s\t%s\t%s\n", c.ID, c.Name, c.Type, c.Project)
		}
		w.Flush()
		return exitFail
	case errors.Is(err, graph.ErrNotFound):
		return a.fail("no entity matches %q", ref)
	default:
		return a.fail("%v", err)
	}
}

func (a *App) ingest(ctx context.Context, args []string) int {
	var o ingest.Options
	_, code, ok := a.parse("ingest", args, 0, 0, func(fs *flag.FlagSet) {
		fs.StringVar(&o.Project, "project", "", "")
		fs.BoolVar(&o.AllowEmpty, "allow-empty", false, "")
	})
	if !ok {
		return code
	}
	// The journal has no projects, so a project leaves it out.
	journal := a.Journal != nil && o.Project == ""
	if journal && a.JournalActive != nil {
		active, err := a.JournalActive(ctx)
		if err != nil {
			return a.fail("%v", err)
		}
		journal = active
	}
	if !journal {
		r, err := a.Ingester.Run(ctx, o)
		return a.finishIngest(r, err, "")
	}
	var engram int
	r, err := a.Ingester.Run(ctx, o)
	if errors.Is(err, ingest.ErrSourceUnavailable) {
		// Another source exists, so a missing engram is not a failure.
		fmt.Fprintf(a.Stderr, "mneme: warning: %v\n", err)
	} else {
		engram = a.finishIngest(r, err, "engram:")
	}
	// The journal runs whatever engram's outcome was; it has no snapshot that
	// could be taken for an empty one by mistake.
	jr, jerr := a.Journal.Run(ctx, ingest.Options{AllowEmpty: true})
	second := a.finishIngest(jr, jerr, "journal:")
	if engram != exitOK {
		return engram
	}
	return second
}

// finishIngest prints the outcome of one run, under heading when it is not
// empty: its report, the warnings after it and any failure. It returns the
// exit status of that run.
func (a *App) finishIngest(r ingest.Report, err error, heading string) int {
	report := func() {
		if heading != "" {
			fmt.Fprintln(a.Stdout, heading)
		}
		a.printReport(r)
		for _, w := range r.Warnings {
			fmt.Fprintf(a.Stderr, "mneme: warning: %s\n", w)
		}
	}
	switch {
	case err == nil:
		report()
		return exitOK
	case errors.Is(err, ingest.ErrPartial):
		report()
		fmt.Fprintf(a.Stderr, "mneme: %d memories could not be ingested:\n", r.Failed)
		for _, f := range r.Failures {
			fmt.Fprintf(a.Stderr, "  %s\n", f)
		}
		return exitFail
	case errors.Is(err, ingest.ErrEmptySnapshot):
		fmt.Fprintln(a.Stderr, "mneme: the source returned nothing, so nothing was changed.")
		fmt.Fprintln(a.Stderr, "If the source really is empty, run 'mneme ingest --allow-empty' to retire the ingested memories.")
		return exitFail
	default:
		return a.fail("%v", err)
	}
}

func (a *App) printReport(r ingest.Report) {
	w := newTable(a.Stdout)
	fmt.Fprintf(w, "scanned\t%d\n", r.Scanned)
	fmt.Fprintf(w, "applied\t%d\n", r.Applied)
	fmt.Fprintf(w, "unchanged\t%d\n", r.Unchanged)
	fmt.Fprintf(w, "superseded\t%d\n", r.Superseded)
	fmt.Fprintf(w, "retired\t%d\n", r.Retired)
	fmt.Fprintf(w, "failed\t%d\n", r.Failed)
	fmt.Fprintf(w, "relations added\t%d\n", r.RelationsAdded)
	fmt.Fprintf(w, "relations invalidated\t%d\n", r.RelationsInvalidated)
	fmt.Fprintf(w, "links\t%d\n", r.Links)
	fmt.Fprintf(w, "links changed\t%d\n", r.LinksChanged)
	fmt.Fprintf(w, "duration\t%s\n", r.Duration)
	w.Flush()
}

func (a *App) search(ctx context.Context, args []string) int {
	var project string
	var typ typeFlag
	var limit int
	words, code, ok := a.parse("search", args, 0, len(args), func(fs *flag.FlagSet) {
		fs.StringVar(&project, "project", "", "")
		fs.Var(&typ, "type", "")
		fs.IntVar(&limit, "limit", 0, "")
	})
	if !ok {
		return code
	}
	list, err := a.Queries.Search(ctx, query.EntityFilter{
		Project: project, Type: typ.value, Text: strings.Join(words, " "), Limit: limit,
	})
	if err != nil {
		return a.fail("%v", err)
	}
	if len(list) == 0 {
		fmt.Fprintln(a.Stdout, "no entities found")
		return exitOK
	}
	w := newTable(a.Stdout)
	for _, e := range list {
		fmt.Fprintf(w, "#%d\t%s\t%s\t%s\t%d\n", e.ID, e.Name, e.Type, e.Project, e.Mentions)
	}
	w.Flush()
	return exitOK
}

func (a *App) entity(ctx context.Context, args []string) int {
	var project string
	pos, code, ok := a.parse("entity", args, 1, 1, func(fs *flag.FlagSet) {
		fs.StringVar(&project, "project", "", "")
	})
	if !ok {
		return code
	}
	e, code, ok := a.resolve(ctx, project, pos[0])
	if !ok {
		return code
	}
	d, err := a.Queries.Entity(ctx, e.ID)
	if err != nil {
		return a.refError(pos[0], err)
	}
	fmt.Fprintf(a.Stdout, "%s\n", entityLine(d.Entity))
	if d.Entity.Summary != "" {
		fmt.Fprintf(a.Stdout, "\n%s\n", d.Entity.Summary)
	}
	fmt.Fprintln(a.Stdout, "\nrelations:")
	a.printRelations(d.Relations, "no relations")
	fmt.Fprintln(a.Stdout, "\nevidence:")
	if len(d.Evidence) == 0 {
		fmt.Fprintln(a.Stdout, "  no evidence")
	}
	for _, m := range d.Evidence {
		fmt.Fprintf(a.Stdout, "  engram #%d %s %s\n", m.Ref, date(m.UpdatedAt), m.Title)
	}
	return exitOK
}

func entityLine(e graph.Entity) string {
	s := fmt.Sprintf("#%d %s (%s", e.ID, e.Name, e.Type)
	if e.Project != "" {
		s += ", " + e.Project
	}
	return fmt.Sprintf("%s) %s", s, mentionCount(e.Mentions))
}

func (a *App) printRelations(rs []graph.Relation, empty string) {
	if len(rs) == 0 {
		fmt.Fprintf(a.Stdout, "  %s\n", empty)
		return
	}
	for _, r := range rs {
		fmt.Fprintf(a.Stdout, "  %s\n", relationText(r))
	}
}

func relationText(r graph.Relation) string {
	return fmt.Sprintf("%s -[%s]-> %s", r.SourceName, r.Predicate, r.TargetName)
}

func (a *App) traverse(ctx context.Context, args []string) int {
	var project string
	var depth, maxNodes int
	pos, code, ok := a.parse("traverse", args, 1, 1, func(fs *flag.FlagSet) {
		fs.StringVar(&project, "project", "", "")
		fs.IntVar(&depth, "depth", 0, "")
		fs.IntVar(&maxNodes, "max-nodes", 0, "")
	})
	if !ok {
		return code
	}
	e, code, ok := a.resolve(ctx, project, pos[0])
	if !ok {
		return code
	}
	n, err := a.Queries.Traverse(ctx, e.ID, depth, maxNodes)
	if err != nil {
		return a.refError(pos[0], err)
	}
	fmt.Fprintf(a.Stdout, "seed: %s\n", entityLine(n.Seed))
	if len(n.Nodes) == 0 {
		fmt.Fprintln(a.Stdout, "\nno neighbors")
	}
	last := -1
	var w *tabwriter.Writer
	for _, node := range n.Nodes {
		if node.Depth != last {
			if w != nil {
				w.Flush()
			}
			fmt.Fprintf(a.Stdout, "\ndepth %d:\n", node.Depth)
			w = newTable(a.Stdout)
			last = node.Depth
		}
		fmt.Fprintf(w, "  #%d\t%s\t%s\t%s\t%d\n", node.ID, node.Name, node.Type, node.Project, node.Mentions)
	}
	if w != nil {
		w.Flush()
	}
	fmt.Fprintln(a.Stdout, "\nrelations:")
	a.printRelations(n.Relations, "no relations")
	if n.Truncated {
		fmt.Fprintln(a.Stdout, "\nresult truncated: the node limit was reached; raise --max-nodes to see more")
	}
	return exitOK
}

func (a *App) history(ctx context.Context, args []string) int {
	var project string
	pos, code, ok := a.parse("history", args, 1, 1, func(fs *flag.FlagSet) {
		fs.StringVar(&project, "project", "", "")
	})
	if !ok {
		return code
	}
	e, code, ok := a.resolve(ctx, project, pos[0])
	if !ok {
		return code
	}
	rs, err := a.Queries.History(ctx, e.ID)
	if err != nil {
		return a.refError(pos[0], err)
	}
	if len(rs) == 0 {
		fmt.Fprintf(a.Stdout, "no history for %s\n", e.Name)
		return exitOK
	}
	w := newTable(a.Stdout)
	for _, r := range rs {
		end := "active"
		if r.InvalidAt != nil {
			end = "invalid_at " + date(*r.InvalidAt)
		}
		fmt.Fprintf(w, "%s\tvalid_from %s\t%s\n", relationText(r), date(r.ValidFrom), end)
	}
	w.Flush()
	return exitOK
}

func (a *App) communities(ctx context.Context, args []string) int {
	var project string
	var limit int
	_, code, ok := a.parse("communities", args, 0, 0, func(fs *flag.FlagSet) {
		fs.StringVar(&project, "project", "", "")
		fs.IntVar(&limit, "limit", 0, "")
	})
	if !ok {
		return code
	}
	cs, err := a.Queries.Communities(ctx, project, limit)
	if err != nil {
		return a.fail("%v", err)
	}
	if len(cs) == 0 {
		fmt.Fprintln(a.Stdout, "no communities found")
		return exitOK
	}
	for i, c := range cs {
		names := make([]string, len(c.Members))
		for j, m := range c.Members {
			names[j] = m.Name
		}
		fmt.Fprintf(a.Stdout, "community %d (%d entities): %s\n", i+1, len(c.Members), strings.Join(names, ", "))
	}
	return exitOK
}

func (a *App) stats(ctx context.Context, args []string) int {
	var project string
	_, code, ok := a.parse("stats", args, 0, 0, func(fs *flag.FlagSet) {
		fs.StringVar(&project, "project", "", "")
	})
	if !ok {
		return code
	}
	s, err := a.Queries.Stats(ctx, project)
	if err != nil {
		return a.fail("%v", err)
	}
	w := newTable(a.Stdout)
	fmt.Fprintf(w, "entities\t%d\n", s.Entities)
	fmt.Fprintf(w, "active relations\t%d\n", s.ActiveRelations)
	fmt.Fprintf(w, "retired relations\t%d\n", s.RetiredRelations)
	fmt.Fprintf(w, "memories\t%d\n", s.Memories)
	w.Flush()
	return exitOK
}

func (a *App) mcp(ctx context.Context, args []string) int {
	if _, code, ok := a.parse("mcp", args, 0, 0, nil); !ok {
		return code
	}
	if a.ServeMCP == nil {
		return a.fail("the MCP server is not available in this build")
	}
	if err := a.ServeMCP(ctx); err != nil {
		return a.fail("%v", err)
	}
	return exitOK
}

func (a *App) tui(ctx context.Context, args []string) int {
	var project string
	if _, code, ok := a.parse("tui", args, 0, 0, func(fs *flag.FlagSet) {
		fs.StringVar(&project, "project", "", "")
	}); !ok {
		return code
	}
	if a.RunTUI == nil {
		return a.fail("the terminal UI is not available in this build")
	}
	if err := a.RunTUI(ctx, project); err != nil {
		return a.fail("%v", err)
	}
	return exitOK
}

// mentionCount words how many memories mention an entity.
func mentionCount(n int) string {
	if n == 1 {
		return "1 mention"
	}
	return fmt.Sprintf("%d mentions", n)
}
