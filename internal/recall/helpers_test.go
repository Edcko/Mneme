package recall

import (
	"reflect"
	"strings"
	"testing"
)

func TestTerms(t *testing.T) {
	var many []string
	for _, c := range "abcdefghijklmnopqrstu" {
		many = append(many, "t"+string(c)+"x")
	}
	tests := []struct {
		name, in string
		want     []string
	}{
		{"example", "que decidimos sobre el servidor mcp", []string{"decidimos", "servidor", "mcp"}},
		{"accents and enye fold", "¿Qué decisión sobre la contraseña?", []string{"decision", "contrasena"}},
		{"upper case", "Servidor MCP", []string{"servidor", "mcp"}},
		{"split on everything else", "go-lang/redis,v2", []string{"go", "lang", "redis", "v2"}},
		{"one-character tokens dropped", "x y go", []string{"go"}},
		{"repeats dropped in order", "redis go redis go", []string{"redis", "go"}},
		{"english stop words", "what is the plan for the server", []string{"plan", "server"}},
		{"only stop words", "que es lo de la", []string{}},
		{"empty", "  ", []string{}},
		{"capped at 16", strings.Join(many, " "), many[:MaxTerms]},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := terms(tt.in)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("terms(%q) = %#v, want %#v", tt.in, got, tt.want)
			}
		})
	}
}

func TestFoldKeepsLength(t *testing.T) {
	in := "ÁÉÍÓÚ áéíóú ÑñÇç ÜüÖö"
	got := fold(in)
	if got != "aeiou aeiou nncc uuoo" {
		t.Errorf("fold(%q) = %q", in, got)
	}
	if len([]rune(got)) != len([]rune(in)) {
		t.Errorf("fold changed the number of characters")
	}
}

func TestEntityWords(t *testing.T) {
	got := entityWords("Que usa C con Redis y Redis")
	want := []string{"usa", "c", "redis"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("entityWords() = %v, want %v", got, want)
	}
	if got := entityWords("Qué canción"); !reflect.DeepEqual(got, []string{"canción"}) {
		t.Errorf("entityWords keeps accents: %v", got)
	}
}

func TestSearchForms(t *testing.T) {
	tests := []struct {
		name     string
		terms    []string
		prefixes []string
		words    []string
	}{
		{"short term is a word", []string{"mcp"}, nil, []string{"mcp"}},
		{"four characters is a prefix", []string{"redi"}, []string{"redi"}, nil},
		{"es plural", []string{"decisiones"}, []string{"decisiones"}, []string{"decision"}},
		{"s plural", []string{"memorias"}, []string{"memorias"}, []string{"memoria"}},
		{"redis adds redi as a word only", []string{"redis"}, []string{"redis"}, []string{"redi"}},
		{"ss is not a plural", []string{"class", "access"}, []string{"class", "access"}, nil},
		{"fewer than 4 remain", []string{"mes", "gas", "bus"}, nil, []string{"mes", "gas", "bus"}},
		{"es needs 4 left, else s does", []string{"fases"}, []string{"fases"}, []string{"fase"}},
		{"repeats dropped", []string{"redes", "red", "redes"}, []string{"redes"}, []string{"rede", "red"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p, w := searchForms(tt.terms)
			if !reflect.DeepEqual(p, tt.prefixes) || !reflect.DeepEqual(w, tt.words) {
				t.Errorf("searchForms(%v) = %v, %v; want %v, %v", tt.terms, p, w, tt.prefixes, tt.words)
			}
		})
	}
}

func TestSearchable(t *testing.T) {
	tests := []struct {
		question string
		want     bool
	}{
		{"", false},
		{"   ", false},
		{"¿de la the?", false},
		{"a", false},
		{"¿qué decidimos sobre Kafka?", true},
	}
	for _, tt := range tests {
		if got := Searchable(tt.question); got != tt.want {
			t.Errorf("Searchable(%q) = %v, want %v", tt.question, got, tt.want)
		}
	}
}
