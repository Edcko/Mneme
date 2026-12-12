package recall

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestExcerpt(t *testing.T) {
	filler := strings.Repeat("lorem ipsum dolor ", 100) // 1800 characters
	tests := []struct {
		name, content string
		prefixes      []string
		words         []string
		want          string
	}{
		{"short content is whole", "uno dos tres", []string{"dos"}, nil, "uno dos tres"},
		{"empty content", "", []string{"dos"}, nil, ""},
		{"one line", "uno\n\n dos\t\ttres\r\n cuatro", nil, nil, "uno dos tres cuatro"},
		{"no match starts at the beginning", "alfa beta gamma", []string{"zzz"}, nil, "alfa beta gamma"},
		{"accents and case fold", "El Servidor está CAÑÓN", []string{"canon"}, nil, "El Servidor está CAÑÓN"},
		{"prefix matches the beginning of a word only", "xserver server", []string{"serve"}, nil, "xserver server"},
		{"word form is whole word", "mcps mcp", nil, []string{"mcp"}, "mcps mcp"},
		{"content that fits is never cut", "alfa " + strings.Repeat("x ", 100) + "redis", []string{"redis"}, nil, "alfa " + strings.Repeat("x ", 100) + "redis"},
		{"window starts at the match", filler + "redis aqui", []string{"redis"}, nil, "…redis aqui"},
		{"cut at the end", "redis " + filler, []string{"redis"}, nil, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := excerpt(tt.content, tt.prefixes, tt.words)
			if tt.name == "cut at the end" {
				checkCutEnd(t, got)
				return
			}
			if got != tt.want {
				t.Errorf("excerpt() = %q, want %q", got, tt.want)
			}
		})
	}
}

func checkCutEnd(t *testing.T, got string) {
	t.Helper()
	body, ok := strings.CutSuffix(got, ellipsis)
	if !ok || strings.HasPrefix(got, ellipsis) {
		t.Fatalf("want an ellipsis only at the end, got %q...", got[:20])
	}
	if n := utf8.RuneCountInString(body); n > ExcerptLength {
		t.Errorf("excerpt body has %d characters, want at most %d", n, ExcerptLength)
	}
	if strings.HasSuffix(body, " ") || !strings.HasSuffix(body, "dolor") && !strings.HasSuffix(body, "ipsum") && !strings.HasSuffix(body, "lorem") {
		t.Errorf("excerpt is cut inside a word: ...%q", body[len(body)-12:])
	}
}

func TestExcerptCutsAtWordBoundariesBothEnds(t *testing.T) {
	content := strings.Repeat("aaaa ", 200) + "needle " + strings.Repeat("bbbb ", 200)
	got := excerpt(content, []string{"needle"}, nil)
	if !strings.HasPrefix(got, ellipsis+"needle ") || !strings.HasSuffix(got, "bbbb"+ellipsis) {
		t.Errorf("excerpt = %q", got)
	}
	if n := utf8.RuneCountInString(strings.Trim(got, ellipsis)); n > ExcerptLength {
		t.Errorf("excerpt has %d characters", n)
	}
}

func TestExcerptPicksTheWindowWithMostForms(t *testing.T) {
	gap := strings.Repeat("x ", 400) // 800 characters
	content := "alfa " + gap + "alfa beta " + gap + "tail"
	got := excerpt(content, []string{"alfa", "beta"}, nil)
	if !strings.HasPrefix(got, ellipsis+"alfa beta ") {
		t.Errorf("want the window with both forms, got %q", got[:30])
	}
}

func TestExcerptEarliestWindowWinsATie(t *testing.T) {
	gap := strings.Repeat("x ", 400)
	content := "alfa " + gap + "alfa " + gap
	got := excerpt(content, []string{"alfa"}, nil)
	if !strings.HasPrefix(got, "alfa x") {
		t.Errorf("want the first window, got %q", got[:12])
	}
}

func TestExcerptMatchesFoldedPositions(t *testing.T) {
	// Folding must not move positions: the cut text keeps its accents.
	content := strings.Repeat("ñandú ", 150) + "decisión final"
	got := excerpt(content, []string{"decision"}, nil)
	if got != "…decisión final" {
		t.Errorf("excerpt = %q", got)
	}
}
