// Package tui is a terminal UI for browsing the knowledge graph. It is a
// driving adapter over the query use case.
package tui

import (
	"context"
	"errors"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/Edcko/Mneme/v2/internal/graph"
	"github.com/Edcko/Mneme/v2/internal/query"
)

// Queries is the part of the query use case the TUI needs. *query.Service
// satisfies it.
type Queries interface {
	Search(ctx context.Context, f query.EntityFilter) ([]graph.Entity, error)
	Entity(ctx context.Context, id int64) (query.EntityDetail, error)
	History(ctx context.Context, id int64) ([]graph.Relation, error)
	Stats(ctx context.Context, project string) (graph.Stats, error)
}

// Options configures the TUI.
type Options struct {
	// Project scopes every query; empty means every project.
	Project string
	// Version is shown in the header.
	Version string
}

const (
	queryTimeout = 5 * time.Second
	listLimit    = query.MaxLimit
)

type screen int

const (
	screenList screen = iota
	screenDetail
	screenHistory
)

// Model is the Bubble Tea model of the graph browser.
type Model struct {
	q   Queries
	opt Options

	width, height int
	screen        screen

	// List state.
	entities   []graph.Entity
	selected   int
	listOffset int
	typeIdx    int // 0 is "all", i>0 is graph.EntityTypes()[i-1]
	searchText string
	searching  bool
	input      textinput.Model
	stats      *graph.Stats

	// Detail and history state.
	detailID int64
	detail   *query.EntityDetail
	history  []graph.Relation
	histLoad bool
	scroll   int

	err string

	// Epochs tag every request. A response whose epoch no longer matches was
	// issued for a screen or query the user already left, and is dropped.
	listEpoch, detailEpoch, histEpoch int
}

// New builds the model. Init loads the stats and the first page of entities.
func New(q Queries, o Options) Model {
	in := textinput.New()
	in.Prompt = "/ "
	in.Placeholder = "search entities"
	in.CharLimit = 200
	return Model{q: q, opt: o, input: in}
}

// Run shows the TUI on the alternate screen until the user quits or ctx is
// cancelled.
func Run(ctx context.Context, q Queries, o Options) error {
	p := tea.NewProgram(New(q, o), tea.WithAltScreen(), tea.WithContext(ctx))
	_, err := p.Run()
	if err != nil && ctx.Err() != nil && errors.Is(err, tea.ErrProgramKilled) {
		return nil
	}
	return err
}

// ─── Messages ────────────────────────────────────────────────────────────────

type statsMsg struct {
	stats graph.Stats
	err   error
}

type listMsg struct {
	epoch    int
	entities []graph.Entity
	err      error
}

type detailMsg struct {
	epoch  int
	detail query.EntityDetail
	err    error
}

type historyMsg struct {
	epoch     int
	relations []graph.Relation
	err       error
}

// ─── Commands ────────────────────────────────────────────────────────────────

func queryCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), queryTimeout)
}

func (m Model) loadStats() tea.Cmd {
	q, project := m.q, m.opt.Project
	return func() tea.Msg {
		ctx, cancel := queryCtx()
		defer cancel()
		s, err := q.Stats(ctx, project)
		return statsMsg{stats: s, err: err}
	}
}

func (m Model) loadList() tea.Cmd {
	q, epoch := m.q, m.listEpoch
	f := query.EntityFilter{Project: m.opt.Project, Type: m.typeFilter(), Text: m.searchText, Limit: listLimit}
	return func() tea.Msg {
		ctx, cancel := queryCtx()
		defer cancel()
		es, err := q.Search(ctx, f)
		return listMsg{epoch: epoch, entities: es, err: err}
	}
}

func (m Model) loadDetail() tea.Cmd {
	q, epoch, id := m.q, m.detailEpoch, m.detailID
	return func() tea.Msg {
		ctx, cancel := queryCtx()
		defer cancel()
		d, err := q.Entity(ctx, id)
		return detailMsg{epoch: epoch, detail: d, err: err}
	}
}

func (m Model) loadHistory() tea.Cmd {
	q, epoch, id := m.q, m.histEpoch, m.detailID
	return func() tea.Msg {
		ctx, cancel := queryCtx()
		defer cancel()
		r, err := q.History(ctx, id)
		return historyMsg{epoch: epoch, relations: r, err: err}
	}
}

func (m Model) typeFilter() graph.EntityType {
	if m.typeIdx == 0 {
		return ""
	}
	return graph.EntityTypes()[m.typeIdx-1]
}

// Init implements tea.Model.
func (m Model) Init() tea.Cmd {
	return tea.Batch(m.loadStats(), m.loadList())
}
