//go:build tools

// Package deps pins third-party modules while the adapters are built in
// parallel, so no adapter task has to change go.mod. It is removed once every
// adapter imports its own dependencies.
package deps

import (
	_ "github.com/charmbracelet/bubbles/spinner"
	_ "github.com/charmbracelet/bubbles/textinput"
	_ "github.com/charmbracelet/bubbles/viewport"
	_ "github.com/charmbracelet/bubbletea"
	_ "github.com/charmbracelet/lipgloss"
	_ "github.com/mark3labs/mcp-go/mcp"
	_ "github.com/mark3labs/mcp-go/server"
	_ "modernc.org/sqlite"
)
