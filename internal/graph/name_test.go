package graph

import "testing"

func TestCanonicalName(t *testing.T) {
	tests := []struct {
		name string
		typ  EntityType
		in   string
		want string
	}{
		{"punctuation is ignored", TypeTool, "React.js", "reactjs"},
		{"spacing and case are ignored", TypeTool, "Node JS", "nodejs"},
		{"plus signs distinguish languages", TypeLanguage, "C++", "c++"},
		{"hash distinguishes languages", TypeLanguage, "C#", "c#"},
		{"plain letter language", TypeLanguage, "C", "c"},
		{"accented letters are kept", TypePerson, "José Pérez", "josépérez"},
		{"blank name is unusable", TypeTool, "   ", ""},
		{"punctuation-only name is unusable", TypeConcept, "--", ""},
		{"file path drops the leading dot segment", TypeFile, "./internal/store/graph.go", "internal/store/graph.go"},
		{"file path keeps its case", TypeFile, "Internal/Store.go", "Internal/Store.go"},
		{"file path uses forward slashes", TypeFile, `internal\store.go`, "internal/store.go"},
		{"file path collapses repeated separators", TypeFile, "internal//store.go", "internal/store.go"},
		{"blank file path is unusable", TypeFile, " ", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := CanonicalName(tt.typ, tt.in); got != tt.want {
				t.Errorf("CanonicalName(%s, %q) = %q, want %q", tt.typ, tt.in, got, tt.want)
			}
		})
	}
}

// Each pair was merged by the character-frequency similarity the fork used.
func TestCanonicalNameKeepsDistinctNamesApart(t *testing.T) {
	pairs := [][2]string{{"node", "deno"}, {"React", "Preact"}, {"Vite", "Vitest"}}
	for _, p := range pairs {
		a, b := CanonicalName(TypeTool, p[0]), CanonicalName(TypeTool, p[1])
		if a == b {
			t.Errorf("%q and %q share the canonical name %q", p[0], p[1], a)
		}
	}
}
