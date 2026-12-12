package tui

import "github.com/charmbracelet/lipgloss"

// Palette shared with the fork's TUI so the two look alike.
var (
	colorText     = lipgloss.Color("#e0def4")
	colorSubtext  = lipgloss.Color("#908caa")
	colorOverlay  = lipgloss.Color("#6e6a86")
	colorLavender = lipgloss.Color("#c4a7e7")
	colorTeal     = lipgloss.Color("#9ccfd8")
	colorPeach    = lipgloss.Color("#f6c177")
	colorRed      = lipgloss.Color("#eb6f92")
)

var (
	titleStyle    = lipgloss.NewStyle().Bold(true).Foreground(colorLavender)
	subtleStyle   = lipgloss.NewStyle().Foreground(colorSubtext)
	sectionStyle  = lipgloss.NewStyle().Bold(true).Foreground(colorTeal)
	selectedStyle = lipgloss.NewStyle().Bold(true).Foreground(colorLavender)
	rowStyle      = lipgloss.NewStyle().Foreground(colorText)
	countStyle    = lipgloss.NewStyle().Foreground(colorPeach)
	errorStyle    = lipgloss.NewStyle().Bold(true).Foreground(colorRed)
	retiredStyle  = lipgloss.NewStyle().Foreground(colorOverlay).Strikethrough(true)
	helpStyle     = lipgloss.NewStyle().Foreground(colorSubtext)
)
