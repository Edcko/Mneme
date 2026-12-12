package cli

import (
	"io"
	"text/tabwriter"
	"time"
)

// newTable returns a writer that aligns tab-separated columns.
func newTable(w io.Writer) *tabwriter.Writer {
	return tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
}

// date formats t as 2006-01-02.
func date(t time.Time) string { return t.Format("2006-01-02") }
