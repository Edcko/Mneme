package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/Edcko/Mneme/v2/internal/graph"
)

const (
	defaultWidth  = 80
	defaultHeight = 24
	minWidth      = 10
	dateLayout    = "2006-01-02"

	// Lines taken by the frame around the scrolling body.
	listChrome   = 5 // title, stats, filters, search or error line, help
	detailChrome = 3 // title, error line, help
)

func (m Model) w() int {
	if m.width <= 0 {
		return defaultWidth
	}
	if m.width < minWidth {
		return minWidth
	}
	return m.width
}

func (m Model) h() int {
	if m.height <= 0 {
		return defaultHeight
	}
	return m.height
}

func (m Model) listRows() int { return atLeast(m.h()-listChrome, 1) }

func (m Model) bodyRows() int { return atLeast(m.h()-detailChrome, 1) }

func atLeast(v, min int) int {
	if v < min {
		return min
	}
	return v
}

// View implements tea.Model.
func (m Model) View() string {
	var lines []string
	switch m.screen {
	case screenDetail, screenHistory:
		lines = m.viewScroller()
	default:
		lines = m.viewList()
	}
	return strings.Join(lines, "\n")
}

func (m Model) title() string {
	t := "Mneme graph"
	if m.opt.Version != "" {
		t += " " + m.opt.Version
	}
	return titleStyle.Render(truncate(t, m.w()))
}

func (m Model) errorLine() string {
	if m.err == "" {
		return ""
	}
	return errorStyle.Render(truncate("Error: "+m.err, m.w()))
}

func (m Model) viewList() []string {
	w := m.w()
	typ := "all"
	if t := m.typeFilter(); t != "" {
		typ = string(t)
	}
	project := m.opt.Project
	if project == "" {
		project = "all"
	}
	filters := fmt.Sprintf("project: %s · type: %s", project, typ)
	if m.searchText != "" {
		filters += fmt.Sprintf(` · search: "%s"`, m.searchText)
	}
	stats := "stats: loading…"
	if m.stats != nil {
		stats = fmt.Sprintf("%d entities · %d relations (%d retired) · %d memories",
			m.stats.Entities, m.stats.ActiveRelations, m.stats.RetiredRelations, m.stats.Memories)
	}

	extra := m.errorLine()
	if m.searching {
		extra = m.input.View()
	}

	lines := []string{
		m.title(),
		subtleStyle.Render(truncate(stats, w)),
		subtleStyle.Render(truncate(filters, w)),
		extra,
	}

	body := m.listBody()
	rows := m.listRows()
	end := m.listOffset + rows
	if end > len(body) {
		end = len(body)
	}
	start := m.listOffset
	if start > end {
		start = end
	}
	lines = append(lines, body[start:end]...)
	lines = append(lines, helpStyle.Render(truncate(m.listHelp(), w)))
	return lines
}

func (m Model) listBody() []string {
	if len(m.entities) == 0 {
		switch {
		case m.searchText != "":
			return []string{subtleStyle.Render(fmt.Sprintf("No matches for %q.", m.searchText))}
		case m.typeFilter() != "":
			return []string{subtleStyle.Render(fmt.Sprintf("No %s entities yet.", m.typeFilter()))}
		}
		return []string{subtleStyle.Render("No entities yet. Run `mneme ingest` to build the graph.")}
	}
	w := m.w()
	out := make([]string, len(m.entities))
	for i, e := range m.entities {
		project := e.Project
		if project == "" {
			project = "-"
		}
		row := fmt.Sprintf("%s  [%s]  %s  ×%d", e.Name, e.Type, project, e.Mentions)
		if i == m.selected {
			out[i] = selectedStyle.Render(truncate("> "+row, w))
		} else {
			out[i] = rowStyle.Render(truncate("  "+row, w))
		}
	}
	return out
}

func (m Model) listHelp() string {
	if m.searching {
		return "enter search · esc cancel · ctrl+c quit"
	}
	return "j/k move · enter open · / search · tab type · q quit"
}

func (m Model) viewScroller() []string {
	w := m.w()
	content := m.contentLines()
	rows := m.bodyRows()
	start := m.scroll
	if start > len(content) {
		start = len(content)
	}
	end := start + rows
	if end > len(content) {
		end = len(content)
	}
	lines := []string{m.title(), m.errorLine()}
	lines = append(lines, content[start:end]...)
	help := "j/k scroll · h history · esc back · q quit"
	if m.screen == screenHistory {
		help = "j/k scroll · esc back · q quit"
	}
	return append(lines, helpStyle.Render(truncate(help, w)))
}

// contentLines is the full, wrapped text of the detail or history screen.
func (m Model) contentLines() []string {
	var b []string
	add := func(style lipgloss.Style, s string) {
		for _, l := range wrap(s, m.w()-2) {
			b = append(b, style.Render(l))
		}
	}
	if m.screen == screenList {
		return nil
	}
	if m.screen == screenHistory {
		add(sectionStyle, "History of "+m.entityName())
		if !m.histLoad {
			if m.err == "" {
				add(subtleStyle, "Loading…")
			}
			return b
		}
		if len(m.history) == 0 {
			add(subtleStyle, "No relations ever recorded.")
			return b
		}
		for _, r := range m.history {
			b = append(b, historyLines(r, m.w()-2)...)
		}
		return b
	}

	if m.detail == nil {
		if m.err == "" {
			add(subtleStyle, "Loading…")
		}
		return b
	}
	e := m.detail.Entity
	add(sectionStyle, fmt.Sprintf("%s [%s]", e.Name, e.Type))
	project := e.Project
	if project == "" {
		project = "all projects"
	}
	add(subtleStyle, fmt.Sprintf("project: %s · %s", project, mentionCount(e.Mentions)))
	b = append(b, "")
	if strings.TrimSpace(e.Summary) == "" {
		add(subtleStyle, "No summary.")
	} else {
		add(rowStyle, e.Summary)
	}
	b = append(b, "")
	add(sectionStyle, fmt.Sprintf("Relations (%d)", len(m.detail.Relations)))
	if len(m.detail.Relations) == 0 {
		add(subtleStyle, "No relations.")
	}
	for _, r := range m.detail.Relations {
		add(rowStyle, "  "+relationText(r))
	}
	b = append(b, "")
	add(sectionStyle, fmt.Sprintf("Evidence (%d)", len(m.detail.Evidence)))
	if len(m.detail.Evidence) == 0 {
		add(subtleStyle, "No evidence.")
	}
	for _, ev := range m.detail.Evidence {
		add(rowStyle, fmt.Sprintf("  engram #%d %s", ev.Ref, ev.Title))
	}
	return b
}

func (m Model) entityName() string {
	if m.detail != nil {
		return m.detail.Entity.Name
	}
	return fmt.Sprintf("entity %d", m.detailID)
}

func relationText(r graph.Relation) string {
	return fmt.Sprintf("%s -[%s]-> %s", r.SourceName, r.Predicate, r.TargetName)
}

// historyLines renders a relation with its validity window. An invalidated
// relation is struck through and marked, so it differs without color.
func historyLines(r graph.Relation, width int) []string {
	from := r.ValidFrom.Format(dateLayout)
	if r.Active() {
		return wrapStyled(rowStyle, "  "+relationText(r)+"  (valid from "+from+", active)", width)
	}
	text := fmt.Sprintf("x %s  (valid from %s, invalidated %s)", relationText(r), from, r.InvalidAt.Format(dateLayout))
	return wrapStyled(retiredStyle, text, width)
}

func wrapStyled(style lipgloss.Style, s string, width int) []string {
	parts := wrap(s, width)
	for i := range parts {
		parts[i] = style.Render(parts[i])
	}
	return parts
}

// ─── Text helpers ────────────────────────────────────────────────────────────

// truncate cuts s to at most w runes, marking the cut with an ellipsis.
func truncate(s string, w int) string {
	if w < 1 {
		return ""
	}
	r := []rune(s)
	if len(r) <= w {
		return s
	}
	if w == 1 {
		return "…"
	}
	return string(r[:w-1]) + "…"
}

// wrap breaks s into lines of at most w runes, on spaces when possible.
// Existing newlines are kept.
func wrap(s string, w int) []string {
	if w < 1 {
		w = 1
	}
	var out []string
	for _, para := range strings.Split(s, "\n") {
		indent := para[:len(para)-len(strings.TrimLeft(para, " "))]
		line := ""
		for _, word := range strings.Fields(para) {
			for len([]rune(word)) > w { // hard-split words longer than a line
				if line != "" {
					out = append(out, line)
					line = ""
				}
				r := []rune(word)
				out = append(out, string(r[:w]))
				word = string(r[w:])
			}
			switch {
			case line == "":
				line = indent + word
				if len([]rune(line)) > w {
					line = word
				}
			case len([]rune(line))+1+len([]rune(word)) <= w:
				line += " " + word
			default:
				out = append(out, line)
				line = word
			}
		}
		out = append(out, line)
	}
	return out
}

// mentionCount words how many memories mention an entity.
func mentionCount(n int) string {
	if n == 1 {
		return "1 mention"
	}
	return fmt.Sprintf("%d mentions", n)
}
