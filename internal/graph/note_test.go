package graph

import "testing"

func TestNoteTopic(t *testing.T) {
	const safe = "Nota guardada con un cerebro local"
	tests := []struct {
		name string
		note Document
		want string
	}{
		{"an open note is about its title", Document{MemoryRef: MemoryRef{Title: "navegador"}, Content: "raro: Zen"}, "navegador"},
		{"a private note is about what opens its text", Document{MemoryRef: MemoryRef{Title: safe}, Content: PrivateNoteContent("navegador", "Zen"), Private: true}, "navegador"},
		{"a topic of several words", Document{MemoryRef: MemoryRef{Title: safe}, Content: PrivateNoteContent("servidor de casa", "192.168.1.9: el NAS"), Private: true}, "servidor de casa"},
		{"a private text that opens with no topic", Document{MemoryRef: MemoryRef{Title: safe}, Content: "Zen", Private: true}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := NoteTopic(tt.note); got != tt.want {
				t.Errorf("NoteTopic() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPrivateNoteContentOpensWithTheTopic(t *testing.T) {
	if got, want := PrivateNoteContent("navegador", "Zen"), "navegador: Zen"; got != want {
		t.Errorf("PrivateNoteContent() = %q, want %q", got, want)
	}
}
