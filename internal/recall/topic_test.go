package recall

import (
	"reflect"
	"testing"
	"unicode"
)

func TestWords(t *testing.T) {
	got := Words("¿Cuál es Mi NAVEGADOR? El de 2026, set_volume.")
	want := []string{"cual", "es", "mi", "navegador", "el", "de", "2026", "set", "volume"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Words() = %q, want %q", got, want)
	}
}

// Words folds the whole text and then cuts it. That is the same as cutting it
// and folding each word only while folding never turns a letter into something
// that is not one, or the other way round.
func TestFoldingKeepsWhatIsALetter(t *testing.T) {
	for from, to := range accents {
		if !isWordRune(from) || !isWordRune(to) {
			t.Errorf("accents maps %q to %q: both must be letters", from, to)
		}
	}
	text := "ÁRBOL de Ñandú, el PINGÜINO-azul: 3 CAFÉS; ¿Y el sueño?"
	var each []string
	for _, w := range tokens(text) {
		each = append(each, fold(w))
	}
	if got := Words(text); !reflect.DeepEqual(got, each) {
		t.Errorf("Words() = %q, want each word folded apart: %q", got, each)
	}
}

// foldRune answers ASCII without the table. It must answer what the table and
// unicode.ToLower would.
func TestFoldRuneOverASCIIIsLowerCaseAlone(t *testing.T) {
	for r := rune(0); r < 0x80; r++ {
		if got, want := foldRune(r), unicode.ToLower(r); got != want {
			t.Errorf("foldRune(%q) = %q, want %q", r, got, want)
		}
		if _, accented := accents[r]; accented {
			t.Errorf("accents holds the ASCII character %q, which foldRune never looks up", r)
		}
	}
}

func TestTopicMentionedIn(t *testing.T) {
	tests := []struct {
		name  string
		topic string
		text  string
		want  bool
	}{
		{"the word itself", "navegador", "recuerda que mi navegador es Zen", true},
		{"case and accents aside", "Música", "pon MUSICA tranquila", true},
		{"a longer word that begins with it", "navegador", "cierra los navegadores", true},
		{"its singular", "navegadores", "abre el navegador", true},
		{"a short term inside a longer word", "red", "la redada de ayer", false},
		{"a short term as a whole word", "red", "la red de casa", true},
		{"every term of the topic", "clave del wifi", "la clave del wifi es 1234", true},
		{"one term missing", "clave del wifi", "la clave de la puerta", false},
		{"the function words of the topic aside", "el servidor de casa", "mi servidor en casa", true},
		{"another word", "navegador", "abre el editor", false},
		{"a topic of function words alone", "lo de mi", "lo de mi navegador", false},
		{"an empty topic", "", "cualquier cosa", false},
		{"an empty text", "navegador", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := NewTopic(tt.topic).MentionedIn(Words(tt.text)); got != tt.want {
				t.Errorf("NewTopic(%q).MentionedIn(%q) = %v, want %v", tt.topic, tt.text, got, tt.want)
			}
		})
	}
}

func TestATopicWithoutTermsIsEmpty(t *testing.T) {
	for topic, want := range map[string]bool{"": true, "lo de mi": true, "a": true, "navegador": false, "el wifi": false} {
		if got := NewTopic(topic).Empty(); got != want {
			t.Errorf("NewTopic(%q).Empty() = %v, want %v", topic, got, want)
		}
	}
}
