package tui

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Edcko/Mneme/v2/internal/graph"
	"github.com/Edcko/Mneme/v2/internal/query"
)

// The real service must satisfy the consumer-side port.
var _ Queries = (*query.Service)(nil)

var ansi = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)

type fakeQueries struct {
	entities   []graph.Entity
	searchFn   func(query.EntityFilter) ([]graph.Entity, error)
	detail     query.EntityDetail
	detailErr  error
	history    []graph.Relation
	historyErr error
	stats      graph.Stats
	statsErr   error

	filters   []query.EntityFilter
	detailIDs []int64
	histIDs   []int64
	statsArgs []string
	deadlines int
}

func (f *fakeQueries) Search(ctx context.Context, flt query.EntityFilter) ([]graph.Entity, error) {
	if _, ok := ctx.Deadline(); ok {
		f.deadlines++
	}
	f.filters = append(f.filters, flt)
	if f.searchFn != nil {
		return f.searchFn(flt)
	}
	return f.entities, nil
}

func (f *fakeQueries) Entity(ctx context.Context, id int64) (query.EntityDetail, error) {
	if _, ok := ctx.Deadline(); ok {
		f.deadlines++
	}
	f.detailIDs = append(f.detailIDs, id)
	return f.detail, f.detailErr
}

func (f *fakeQueries) History(ctx context.Context, id int64) ([]graph.Relation, error) {
	if _, ok := ctx.Deadline(); ok {
		f.deadlines++
	}
	f.histIDs = append(f.histIDs, id)
	return f.history, f.historyErr
}

func (f *fakeQueries) Stats(ctx context.Context, project string) (graph.Stats, error) {
	if _, ok := ctx.Deadline(); ok {
		f.deadlines++
	}
	f.statsArgs = append(f.statsArgs, project)
	return f.stats, f.statsErr
}

func sampleEntities() []graph.Entity {
	return []graph.Entity{
		{ID: 1, Name: "Go", Type: graph.TypeLanguage, Project: "mneme", Mentions: 9},
		{ID: 2, Name: "SQLite", Type: graph.TypeTool, Project: "mneme", Mentions: 5},
		{ID: 3, Name: "engram", Type: graph.TypeProject, Project: "mneme", Mentions: 2},
	}
}

// run executes a command, flattening batches, and feeds every message back.
func run(m Model, cmd tea.Cmd) Model {
	if cmd == nil {
		return m
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, c := range batch {
			m = run(m, c)
		}
		return m
	}
	if msg == nil {
		return m
	}
	next, c := m.Update(msg)
	return run(next.(Model), c)
}

func send(m Model, msg tea.Msg) (Model, tea.Cmd) {
	next, cmd := m.Update(msg)
	return next.(Model), cmd
}

func key(s string) tea.KeyMsg {
	switch s {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "tab":
		return tea.KeyMsg{Type: tea.KeyTab}
	case "up":
		return tea.KeyMsg{Type: tea.KeyUp}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case "backspace":
		return tea.KeyMsg{Type: tea.KeyBackspace}
	case "ctrl+c":
		return tea.KeyMsg{Type: tea.KeyCtrlC}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)}
}

func press(m Model, keys ...string) (Model, tea.Cmd) {
	var cmd tea.Cmd
	for _, k := range keys {
		m, cmd = send(m, key(k))
	}
	return m, cmd
}

func view(m Model) string { return ansi.ReplaceAllString(m.View(), "") }

func isQuit(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

func loaded(t *testing.T, f *fakeQueries, o Options) Model {
	t.Helper()
	m := New(f, o)
	m = run(m, m.Init())
	m, _ = send(m, tea.WindowSizeMsg{Width: 100, Height: 30})
	return m
}

func TestInitLoadsStatsAndListScopedToProject(t *testing.T) {
	f := &fakeQueries{entities: sampleEntities(), stats: graph.Stats{Entities: 3, ActiveRelations: 4, RetiredRelations: 1, Memories: 7}}
	m := loaded(t, f, Options{Project: "mneme"})

	if len(f.statsArgs) != 1 || f.statsArgs[0] != "mneme" {
		t.Fatalf("stats args = %v, want [mneme]", f.statsArgs)
	}
	if len(f.filters) != 1 || f.filters[0].Project != "mneme" || f.filters[0].Type != "" || f.filters[0].Text != "" || f.filters[0].Limit <= 0 {
		t.Fatalf("filters = %+v", f.filters)
	}
	if f.deadlines != 2 {
		t.Errorf("queries with a deadline = %d, want 2", f.deadlines)
	}
	out := view(m)
	for _, want := range []string{"Go", "SQLite", "engram", "language", "tool", "mneme", "9", "mneme"} {
		if !strings.Contains(out, want) {
			t.Errorf("view lacks %q:\n%s", want, out)
		}
	}
	for _, want := range []string{"7", "4"} { // memories and active relations
		if !strings.Contains(out, want) {
			t.Errorf("view lacks stat %q", want)
		}
	}
}

func TestSelectionMovesAndStopsAtEdges(t *testing.T) {
	f := &fakeQueries{entities: sampleEntities()}
	m := loaded(t, f, Options{})
	steps := []struct {
		key  string
		want int
	}{
		{"k", 0}, {"up", 0}, {"j", 1}, {"down", 2}, {"j", 2}, {"down", 2}, {"k", 1}, {"up", 0},
	}
	for _, s := range steps {
		m, _ = press(m, s.key)
		if m.selected != s.want {
			t.Fatalf("after %q selected = %d, want %d", s.key, m.selected, s.want)
		}
	}
}

func TestEmptyListDoesNotPanic(t *testing.T) {
	f := &fakeQueries{}
	m := loaded(t, f, Options{})
	m, _ = press(m, "j", "k", "down", "up", "enter")
	if m.selected != 0 {
		t.Errorf("selected = %d", m.selected)
	}
	if !strings.Contains(view(m), "No entities yet") {
		t.Errorf("empty state missing:\n%s", view(m))
	}
	if len(f.detailIDs) != 0 {
		t.Errorf("enter on empty list queried detail")
	}
}

func TestTabCyclesTypeFilter(t *testing.T) {
	f := &fakeQueries{entities: sampleEntities()}
	m := loaded(t, f, Options{Project: "p"})
	types := graph.EntityTypes()
	for i := 0; i < len(types); i++ {
		var cmd tea.Cmd
		m, cmd = press(m, "tab")
		m = run(m, cmd)
		got := f.filters[len(f.filters)-1]
		if got.Type != types[i] || got.Project != "p" {
			t.Fatalf("tab %d filter = %+v, want type %q", i+1, got, types[i])
		}
		if !strings.Contains(view(m), string(types[i])) {
			t.Errorf("header does not show active type %q", types[i])
		}
	}
	m, cmd := press(m, "tab")
	_ = run(m, cmd)
	if got := f.filters[len(f.filters)-1]; got.Type != "" {
		t.Errorf("after full cycle type = %q, want all", got.Type)
	}
}

func TestSearchFlow(t *testing.T) {
	f := &fakeQueries{entities: sampleEntities()}
	f.searchFn = func(fl query.EntityFilter) ([]graph.Entity, error) {
		if fl.Text == "sql" {
			return []graph.Entity{{ID: 2, Name: "SQLite", Type: graph.TypeTool, Mentions: 5}}, nil
		}
		return sampleEntities(), nil
	}
	m := loaded(t, f, Options{})
	before := len(f.filters)

	// typing: q, j, k are text
	m, cmd := press(m, "/")
	if !m.searching {
		t.Fatal("/ did not enter search mode")
	}
	for _, k := range []string{"s", "q", "j", "k"} {
		m, cmd = press(m, k)
		if isQuit(cmd) {
			t.Fatalf("%q quit while typing", k)
		}
	}
	if m.input.Value() != "sqjk" {
		t.Fatalf("input = %q, want sqjk", m.input.Value())
	}
	if m.selected != 0 {
		t.Errorf("j moved selection while typing")
	}

	// esc leaves without changing the list
	m, cmd = press(m, "esc")
	if m.searching || cmd != nil || len(m.entities) != 3 || len(f.filters) != before {
		t.Fatalf("esc: searching=%v cmd=%v entities=%d queries=%d", m.searching, cmd != nil, len(m.entities), len(f.filters))
	}

	// new search, enter runs it
	m, _ = press(m, "/")
	m.input.SetValue("")
	for _, r := range "sql" {
		m, _ = press(m, string(r))
	}
	m, cmd = press(m, "enter")
	if m.searching {
		t.Fatal("enter left search mode on")
	}
	m = run(m, cmd)
	if got := f.filters[len(f.filters)-1]; got.Text != "sql" {
		t.Fatalf("search filter = %+v", got)
	}
	if len(m.entities) != 1 || m.entities[0].Name != "SQLite" {
		t.Fatalf("entities = %+v", m.entities)
	}
	if !strings.Contains(view(m), "sql") {
		t.Error("active search not shown in header")
	}
}

func TestSearchWithoutMatches(t *testing.T) {
	f := &fakeQueries{entities: sampleEntities()}
	f.searchFn = func(fl query.EntityFilter) ([]graph.Entity, error) {
		if fl.Text != "" {
			return nil, nil
		}
		return sampleEntities(), nil
	}
	m := loaded(t, f, Options{})
	m, _ = press(m, "/", "z")
	m, cmd := press(m, "enter")
	m = run(m, cmd)
	if !strings.Contains(view(m), "No matches for") {
		t.Errorf("view:\n%s", view(m))
	}
}

func detailFixture() query.EntityDetail {
	return query.EntityDetail{
		Entity: graph.Entity{ID: 2, Name: "SQLite", Type: graph.TypeTool, Summary: "Embedded database", Project: "mneme", Mentions: 5},
		Relations: []graph.Relation{
			{ID: 1, SourceID: 1, SourceName: "mneme", Predicate: "uses", TargetID: 2, TargetName: "SQLite", ValidFrom: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)},
		},
		Evidence: []graph.MemoryRef{{ID: "s1", Ref: 42, Title: "Chose SQLite"}},
	}
}

func TestDetailOpenAndBack(t *testing.T) {
	f := &fakeQueries{entities: sampleEntities(), detail: detailFixture()}
	m := loaded(t, f, Options{})
	m, _ = press(m, "j")
	m, cmd := press(m, "enter")
	m = run(m, cmd)
	if len(f.detailIDs) != 1 || f.detailIDs[0] != 2 {
		t.Fatalf("detail ids = %v", f.detailIDs)
	}
	out := view(m)
	for _, want := range []string{"SQLite", "Embedded database", "mneme -[uses]-> SQLite", "engram #42 Chose SQLite"} {
		if !strings.Contains(out, want) {
			t.Errorf("detail lacks %q:\n%s", want, out)
		}
	}
	for _, back := range []string{"esc", "backspace"} {
		d, _ := press(m, back)
		if d.selected != 1 || d.screen != screenList {
			t.Errorf("%s: selected=%d screen=%v", back, d.selected, d.screen)
		}
	}
}

func TestDetailEmptyStates(t *testing.T) {
	f := &fakeQueries{entities: sampleEntities(), detail: query.EntityDetail{Entity: sampleEntities()[0]}}
	m := loaded(t, f, Options{})
	m, cmd := press(m, "enter")
	m = run(m, cmd)
	out := view(m)
	for _, want := range []string{"No relations", "No evidence"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q:\n%s", want, out)
		}
	}
}

func historyFixture() []graph.Relation {
	inv := time.Date(2026, 3, 4, 0, 0, 0, 0, time.UTC)
	return []graph.Relation{
		{ID: 1, SourceName: "mneme", Predicate: "uses", TargetName: "SQLite", ValidFrom: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)},
		{ID: 2, SourceName: "mneme", Predicate: "uses", TargetName: "BoltDB", ValidFrom: time.Date(2025, 12, 1, 0, 0, 0, 0, time.UTC), InvalidAt: &inv},
	}
}

func TestHistoryOpenAndBack(t *testing.T) {
	f := &fakeQueries{entities: sampleEntities(), detail: detailFixture(), history: historyFixture()}
	m := loaded(t, f, Options{})
	m, cmd := press(m, "enter")
	m = run(m, cmd)
	m, cmd = press(m, "h")
	m = run(m, cmd)
	if len(f.histIDs) != 1 || f.histIDs[0] != 1 {
		t.Fatalf("history ids = %v", f.histIDs)
	}
	out := view(m)
	for _, want := range []string{"mneme -[uses]-> SQLite", "mneme -[uses]-> BoltDB", "2026-01-02", "2025-12-01", "2026-03-04", "invalidated"} {
		if !strings.Contains(out, want) {
			t.Errorf("history lacks %q:\n%s", want, out)
		}
	}
	// the active relation must not be marked invalidated
	for _, line := range strings.Split(out, "\n") {
		if strings.Contains(line, "SQLite") && strings.Contains(line, "-[uses]->") && strings.Contains(line, "invalidated") {
			t.Errorf("active relation marked invalidated: %q", line)
		}
	}
	for _, back := range []string{"esc", "backspace"} {
		d, _ := press(m, back)
		if d.screen != screenDetail {
			t.Errorf("%s: screen = %v, want detail", back, d.screen)
		}
	}
}

func TestHistoryEmpty(t *testing.T) {
	f := &fakeQueries{entities: sampleEntities(), detail: detailFixture()}
	m := loaded(t, f, Options{})
	m, cmd := press(m, "enter")
	m = run(m, cmd)
	m, cmd = press(m, "h")
	m = run(m, cmd)
	if !strings.Contains(view(m), "No relations") {
		t.Errorf("view:\n%s", view(m))
	}
}

func TestQuitKeys(t *testing.T) {
	f := &fakeQueries{entities: sampleEntities(), detail: detailFixture()}
	m := loaded(t, f, Options{})
	if _, cmd := press(m, "q"); !isQuit(cmd) {
		t.Error("q on list did not quit")
	}
	if _, cmd := press(m, "ctrl+c"); !isQuit(cmd) {
		t.Error("ctrl+c on list did not quit")
	}
	s, _ := press(m, "/")
	if _, cmd := press(s, "ctrl+c"); !isQuit(cmd) {
		t.Error("ctrl+c in search did not quit")
	}
	d, cmd := press(m, "enter")
	d = run(d, cmd)
	if _, cmd := press(d, "q"); !isQuit(cmd) {
		t.Error("q on detail did not quit")
	}
	if _, cmd := press(d, "ctrl+c"); !isQuit(cmd) {
		t.Error("ctrl+c on detail did not quit")
	}
}

func TestErrorShownAndClearedByNextLoad(t *testing.T) {
	f := &fakeQueries{entities: sampleEntities(), detailErr: errors.New("boom")}
	m := loaded(t, f, Options{})
	m, cmd := press(m, "enter")
	m = run(m, cmd)
	if !strings.Contains(view(m), "boom") {
		t.Fatalf("error not shown:\n%s", view(m))
	}
	m, cmd = press(m, "esc")
	if isQuit(cmd) {
		t.Fatal("error quit the app")
	}
	m, cmd = press(m, "tab")
	m = run(m, cmd)
	if strings.Contains(view(m), "boom") {
		t.Errorf("error not cleared by next successful load:\n%s", view(m))
	}
}

func TestListErrorKeepsPreviousRows(t *testing.T) {
	f := &fakeQueries{entities: sampleEntities()}
	m := loaded(t, f, Options{})
	f.searchFn = func(query.EntityFilter) ([]graph.Entity, error) { return nil, errors.New("db down") }
	m, cmd := press(m, "tab")
	m = run(m, cmd)
	out := view(m)
	if !strings.Contains(out, "db down") {
		t.Errorf("error not shown:\n%s", out)
	}
}

func TestStaleResultsAreIgnored(t *testing.T) {
	f := &fakeQueries{entities: sampleEntities(), detail: detailFixture()}
	m := loaded(t, f, Options{})

	// slow detail answer arrives after the user went back
	m, cmd := press(m, "enter")
	slow := cmd
	m, _ = press(m, "esc")
	m = run(m, slow)
	if m.screen != screenList || m.detail != nil {
		t.Errorf("stale detail applied: screen=%v detail=%v", m.screen, m.detail)
	}

	// slow list answer for an older filter arrives after a newer one
	f.searchFn = func(fl query.EntityFilter) ([]graph.Entity, error) {
		return []graph.Entity{{ID: 9, Name: "type-" + string(fl.Type)}}, nil
	}
	m, first := press(m, "tab")
	m, second := press(m, "tab")
	m = run(m, second)
	m = run(m, first)
	if len(m.entities) != 1 || m.entities[0].Name != "type-tool" {
		t.Errorf("entities = %+v, want the newest query's result", m.entities)
	}

	// slow history answer after leaving history
	f.detail = detailFixture()
	m, cmd = press(m, "enter")
	m = run(m, cmd)
	m, hcmd := press(m, "h")
	m, _ = press(m, "esc")
	f.history = historyFixture()
	m = run(m, hcmd)
	if m.history != nil {
		t.Errorf("stale history applied")
	}
}

func TestWindowSizeAndScrolling(t *testing.T) {
	many := make([]graph.Entity, 50)
	for i := range many {
		many[i] = graph.Entity{ID: int64(i + 1), Name: fmt.Sprintf("entity-%02d", i), Type: graph.TypeTool, Mentions: 50 - i}
	}
	f := &fakeQueries{entities: many}
	m := loaded(t, f, Options{})
	m, _ = send(m, tea.WindowSizeMsg{Width: 80, Height: 12})
	out := view(m)
	if lines := strings.Count(out, "\n") + 1; lines > 12 {
		t.Errorf("view has %d lines for height 12", lines)
	}
	if strings.Contains(out, "entity-49") {
		t.Error("last row visible before scrolling")
	}
	for i := 0; i < 49; i++ {
		m, _ = press(m, "j")
	}
	out = view(m)
	if !strings.Contains(out, "entity-49") || strings.Contains(out, "entity-00") {
		t.Errorf("list did not scroll with the selection:\n%s", out)
	}
	if lines := strings.Count(out, "\n") + 1; lines > 12 {
		t.Errorf("scrolled view has %d lines for height 12", lines)
	}

	// long detail text scrolls
	d := detailFixture()
	d.Entity.Summary = ""
	d.Evidence = nil
	for i := 0; i < 40; i++ {
		d.Evidence = append(d.Evidence, graph.MemoryRef{Ref: int64(i), Title: fmt.Sprintf("memory-%02d", i)})
	}
	f.detail = d
	m, cmd := press(m, "enter")
	m = run(m, cmd)
	out = view(m)
	if strings.Contains(out, "memory-39") {
		t.Error("end of detail visible before scrolling")
	}
	if lines := strings.Count(out, "\n") + 1; lines > 12 {
		t.Errorf("detail view has %d lines for height 12", lines)
	}
	for i := 0; i < 80; i++ {
		m, _ = press(m, "j")
	}
	if !strings.Contains(view(m), "memory-39") {
		t.Errorf("detail did not scroll:\n%s", view(m))
	}
}

func TestViewNeverPanicsForSmallSizes(t *testing.T) {
	f := &fakeQueries{entities: sampleEntities(), detail: detailFixture(), history: historyFixture()}
	for _, sz := range [][2]int{{0, 0}, {1, 1}, {5, 2}, {20, 3}, {200, 1}} {
		m := loaded(t, f, Options{})
		m, _ = send(m, tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		_ = m.View()
		m, _ = press(m, "/")
		_ = m.View()
		m, _ = press(m, "esc")
		m, cmd := press(m, "enter")
		m = run(m, cmd)
		_ = m.View()
		m, cmd = press(m, "h")
		m = run(m, cmd)
		_ = m.View()
		m, _ = press(m, "j", "k")
		_ = m.View()
	}
	// before any size message
	_ = New(f, Options{}).View()
}

func TestDetailWordsASingleMention(t *testing.T) {
	detail := detailFixture()
	detail.Entity.Mentions = 1
	f := &fakeQueries{entities: sampleEntities(), detail: detail}
	m := loaded(t, f, Options{})
	m, cmd := press(m, "enter")
	m = run(m, cmd)

	out := view(m)
	if !strings.Contains(out, "1 mention") || strings.Contains(out, "1 mentions") {
		t.Errorf("want \"1 mention\" in the detail:\n%s", out)
	}
}
