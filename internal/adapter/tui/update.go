package tui

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/Edcko/Mneme/v2/internal/graph"
)

// Update implements tea.Model.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.clampScroll()
		m.keepSelectionVisible()
		return m, nil

	case statsMsg:
		if msg.err != nil {
			m.err = msg.err.Error()
			return m, nil
		}
		s := msg.stats
		m.stats = &s
		m.err = ""
		return m, nil

	case listMsg:
		if msg.epoch != m.listEpoch {
			return m, nil
		}
		if msg.err != nil {
			m.err = msg.err.Error()
			return m, nil
		}
		m.err = ""
		m.entities = msg.entities
		m.selected, m.listOffset = 0, 0
		return m, nil

	case detailMsg:
		if msg.epoch != m.detailEpoch || m.screen == screenList {
			return m, nil
		}
		if msg.err != nil {
			m.err = msg.err.Error()
			return m, nil
		}
		m.err = ""
		d := msg.detail
		m.detail = &d
		m.scroll = 0
		return m, nil

	case historyMsg:
		if msg.epoch != m.histEpoch || m.screen != screenHistory {
			return m, nil
		}
		if msg.err != nil {
			m.err = msg.err.Error()
			return m, nil
		}
		m.err = ""
		m.history = msg.relations
		m.histLoad = true
		m.scroll = 0
		return m, nil

	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
		if m.searching {
			return m.updateSearch(msg)
		}
		switch m.screen {
		case screenDetail:
			return m.updateDetail(msg)
		case screenHistory:
			return m.updateHistory(msg)
		}
		return m.updateList(msg)
	}
	return m, nil
}

func (m Model) updateSearch(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.searching = false
		m.input.Blur()
		return m, nil
	case "enter":
		m.searching = false
		m.input.Blur()
		m.searchText = m.input.Value()
		return m, m.reloadList()
	}
	// Blink commands are dropped on purpose: the cursor is static.
	m.input, _ = m.input.Update(msg)
	return m, nil
}

func (m Model) updateList(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q":
		return m, tea.Quit
	case "j", "down":
		m.moveSelection(1)
	case "k", "up":
		m.moveSelection(-1)
	case "pgdown":
		m.moveSelection(m.listRows())
	case "pgup":
		m.moveSelection(-m.listRows())
	case "g", "home":
		m.moveSelection(-len(m.entities))
	case "G", "end":
		m.moveSelection(len(m.entities))
	case "tab":
		m.typeIdx = (m.typeIdx + 1) % (len(graph.EntityTypes()) + 1)
		return m, m.reloadList()
	case "/":
		m.searching = true
		m.input.SetValue(m.searchText)
		m.input.CursorEnd()
		m.input.Focus() // blink command dropped: static cursor
		return m, nil
	case "esc":
		if m.searchText != "" {
			m.searchText = ""
			return m, m.reloadList()
		}
	case "enter":
		if len(m.entities) == 0 {
			return m, nil
		}
		m.screen = screenDetail
		m.detailID = m.entities[m.selected].ID
		m.detail, m.history, m.histLoad = nil, nil, false
		m.scroll = 0
		m.detailEpoch++
		return m, m.loadDetail()
	}
	return m, nil
}

func (m Model) updateDetail(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q":
		return m, tea.Quit
	case "esc", "backspace":
		m.screen = screenList
		m.detail = nil
		m.detailEpoch++ // drop a detail answer still in flight
		return m, nil
	case "h":
		if m.detail == nil {
			return m, nil
		}
		m.screen = screenHistory
		m.history, m.histLoad = nil, false
		m.scroll = 0
		m.histEpoch++
		return m, m.loadHistory()
	}
	m.scrollKeys(msg.String())
	return m, nil
}

func (m Model) updateHistory(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q":
		return m, tea.Quit
	case "esc", "backspace":
		m.screen = screenDetail
		m.history, m.histLoad = nil, false
		m.histEpoch++
		m.scroll = 0
		return m, nil
	}
	m.scrollKeys(msg.String())
	return m, nil
}

// reloadList issues a fresh list query and invalidates any older one.
func (m *Model) reloadList() tea.Cmd {
	m.listEpoch++
	return m.loadList()
}

func (m *Model) moveSelection(delta int) {
	if len(m.entities) == 0 {
		m.selected = 0
		return
	}
	m.selected += delta
	if m.selected < 0 {
		m.selected = 0
	}
	if m.selected > len(m.entities)-1 {
		m.selected = len(m.entities) - 1
	}
	m.keepSelectionVisible()
}

func (m *Model) keepSelectionVisible() {
	rows := m.listRows()
	if m.selected < m.listOffset {
		m.listOffset = m.selected
	}
	if m.selected >= m.listOffset+rows {
		m.listOffset = m.selected - rows + 1
	}
	if m.listOffset < 0 {
		m.listOffset = 0
	}
}

func (m *Model) scrollKeys(k string) {
	page := m.bodyRows()
	switch k {
	case "j", "down":
		m.scroll++
	case "k", "up":
		m.scroll--
	case "pgdown":
		m.scroll += page
	case "pgup":
		m.scroll -= page
	case "g", "home":
		m.scroll = 0
	case "G", "end":
		m.scroll = 1 << 30
	}
	m.clampScroll()
}

func (m *Model) clampScroll() {
	max := len(m.contentLines()) - m.bodyRows()
	if max < 0 {
		max = 0
	}
	if m.scroll > max {
		m.scroll = max
	}
	if m.scroll < 0 {
		m.scroll = 0
	}
}
