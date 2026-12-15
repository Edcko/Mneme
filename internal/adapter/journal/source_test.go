package journal

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Edcko/Mneme/v2/internal/ingest"
)

// evt builds one journal line. extra holds further fields, already as JSON
// members with a leading comma.
func evt(id, at, kind, turn, extra string) string {
	s := `{"v":1,"id":"` + id + `","at":"` + at + `","kind":"` + kind + `"`
	if turn != "" {
		s += `,"turn":"` + turn + `"`
	}
	return s + extra + "}\n"
}

func write(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func snap(t *testing.T, root string) ingest.Snapshot {
	t.Helper()
	s, err := New(Options{Dir: root}).Snapshot(context.Background(), "")
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	return s
}

func byID(t *testing.T, s ingest.Snapshot, id string) ingest.Memory {
	t.Helper()
	for _, m := range s.Memories {
		if m.ID == id {
			return m
		}
	}
	t.Fatalf("no memory %q in %v", id, ids(s))
	return ingest.Memory{}
}

func ids(s ingest.Snapshot) []string {
	var out []string
	for _, m := range s.Memories {
		out = append(out, m.ID)
	}
	return out
}

func mustTime(t *testing.T, v string) time.Time {
	t.Helper()
	at, err := time.Parse(time.RFC3339, v)
	if err != nil {
		t.Fatal(err)
	}
	return at.UTC()
}

const day = "journal/2026-12-12.jsonl"

func TestSnapshotMapsEachKindOfATurn(t *testing.T) {
	root := t.TempDir()
	write(t, root, day,
		evt("e1", "2026-12-12T11:35:27-06:00", "heard", "t1", `,"text":"sube el volumen"`)+
			evt("e2", "2026-12-12T11:35:28-06:00", "tool", "t1", `,"name":"set_volume","args":{"b":2,"action":"raise"},"status":"ok","text":"Volumen al 60%"`)+
			evt("e3", "2026-12-12T11:35:29-06:00", "tool", "t1", `,"name":"noop","status":"error","text":""`)+
			evt("e4", "2026-12-12T11:35:30-06:00", "reply", "t1", `,"text":"Listo,\nsubi el volumen."`)+
			evt("e5", "2026-12-12T11:40:00-06:00", "sent", "t2", `,"session":"mi-proyecto","text":"corre las pruebas"`)+
			evt("e6", "2026-12-12T11:41:00-06:00", "permission", "t2", `,"session":"mi-proyecto","decision":"approved","text":"borrar un archivo"`))
	s := snap(t, root)
	if len(s.Warnings) != 0 {
		t.Fatalf("warnings = %q", s.Warnings)
	}
	if got, want := ids(s), []string{"journal:turn:t1", "journal:turn:t2"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("ids = %v, want %v", got, want)
	}
	t1 := byID(t, s, "journal:turn:t1")
	wantContent := "heard: sube el volumen\n" +
		`tool set_volume {"action":"raise","b":2} -> ok: Volumen al 60%` + "\n" +
		"tool noop {} -> error: \n" +
		"reply: Listo, subi el volumen."
	want := ingest.Memory{
		ID: "journal:turn:t1", Type: "action", Title: "sube el volumen", Content: wantContent,
		UpdatedAt: mustTime(t, "2026-12-12T11:35:30-06:00"),
	}
	if !reflect.DeepEqual(t1, want) {
		t.Errorf("turn t1 = %+v\nwant %+v", t1, want)
	}
	t2 := byID(t, s, "journal:turn:t2")
	if want := "sent to mi-proyecto: corre las pruebas\npermission approved for mi-proyecto: borrar un archivo"; t2.Content != want {
		t.Errorf("turn t2 content = %q, want %q", t2.Content, want)
	}
	if t2.Project != "" || t2.Ref != 0 || t2.Type != "action" || t2.Private {
		t.Errorf("turn t2 = %+v", t2)
	}
}

func TestATurnAcrossTwoFilesIsOneMemory(t *testing.T) {
	root := t.TempDir()
	write(t, root, "journal/2026-12-11.jsonl", evt("e1", "2026-12-11T23:59:58-06:00", "heard", "t1", `,"text":"hola"`))
	write(t, root, day, evt("e2", "2026-12-12T00:00:02-06:00", "reply", "t1", `,"text":"buenas"`))
	s := snap(t, root)
	if len(s.Memories) != 1 {
		t.Fatalf("memories = %v", ids(s))
	}
	m := s.Memories[0]
	if m.Content != "heard: hola\nreply: buenas" || m.UpdatedAt != mustTime(t, "2026-12-12T00:00:02-06:00") {
		t.Errorf("memory = %+v", m)
	}
}

func TestTurnTitles(t *testing.T) {
	long := strings.Repeat("á", 130)
	tests := []struct {
		name   string
		events string
		want   string
	}{
		{"first heard", evt("a", "2026-12-12T10:00:00Z", "reply", "t", `,"text":"r"`) +
			evt("b", "2026-12-12T10:00:01Z", "heard", "t", `,"text":"uno"`) +
			evt("c", "2026-12-12T10:00:02Z", "heard", "t", `,"text":"dos"`), "uno"},
		{"cut by characters", evt("a", "2026-12-12T10:00:00Z", "heard", "t", `,"text":"`+long+`"`), strings.Repeat("á", 120)},
		{"no heard, sent", evt("a", "2026-12-12T10:00:00Z", "sent", "t", `,"session":"s","text":"envio"`), "envio"},
		{"no heard, reply", evt("a", "2026-12-12T10:00:00Z", "reply", "t", `,"text":"respuesta"`), "respuesta"},
		{"no heard, tool", evt("a", "2026-12-12T10:00:00Z", "tool", "t", `,"name":"set_volume","status":"ok","text":"x"`), "tool set_volume"},
		{"no heard, permission", evt("a", "2026-12-12T10:00:00Z", "permission", "t", `,"session":"s","decision":"denied","text":"x"`), "permission denied"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			write(t, root, day, tt.events)
			s := snap(t, root)
			if got := byID(t, s, "journal:turn:t").Title; got != tt.want {
				t.Errorf("title = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestPrivateTurns(t *testing.T) {
	tests := []struct {
		name      string
		events    string
		wantTitle string
	}{
		{"summary of the first private event", evt("a", "2026-12-12T10:00:00Z", "heard", "t", `,"text":"secreto uno"`) +
			evt("b", "2026-12-12T10:00:01Z", "sent", "t", `,"session":"s","text":"secreto dos","private":true,"summary":"Mensaje enviado"`) +
			evt("c", "2026-12-12T10:00:02Z", "permission", "t", `,"session":"s","decision":"approved","text":"x","private":true,"summary":"Otra linea"`), "Mensaje enviado"},
		{"no summary", evt("a", "2026-12-12T10:00:00Z", "heard", "t", `,"text":"secreto uno","private":true`), "private turn"},
		{"first private has none, a later one has", evt("a", "2026-12-12T10:00:00Z", "heard", "t", `,"text":"uno","private":true`) +
			evt("b", "2026-12-12T10:00:01Z", "reply", "t", `,"text":"dos","private":true,"summary":"tarde"`), "private turn"},
		{"summary cut to 120 characters", evt("a", "2026-12-12T10:00:00Z", "heard", "t", `,"text":"x","private":true,"summary":"`+strings.Repeat("é", 125)+`"`), strings.Repeat("é", 120)},
		{"private false is not private", evt("a", "2026-12-12T10:00:00Z", "heard", "t", `,"text":"abierto","private":false,"summary":"ignorada"`), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			write(t, root, day, tt.events)
			m := byID(t, snap(t, root), "journal:turn:t")
			if tt.wantTitle == "" {
				if m.Private || m.Title != "abierto" {
					t.Errorf("memory = %+v, want public titled by its text", m)
				}
				return
			}
			if !m.Private || m.Title != tt.wantTitle {
				t.Errorf("private=%v title=%q, want private %q", m.Private, m.Title, tt.wantTitle)
			}
			if !strings.Contains(m.Content, "heard:") && !strings.Contains(m.Content, "sent to") && !strings.Contains(m.Content, "reply:") {
				t.Errorf("content lost its text: %q", m.Content)
			}
		})
	}
}

func TestNotes(t *testing.T) {
	root := t.TempDir()
	write(t, root, "notes.jsonl",
		evt("n1", "2026-12-12T10:00:00Z", "remember", "", `,"topic":"Navegador","text":"Es Firefox"`)+
			evt("n2", "2026-12-12T10:01:00Z", "remember", "", `,"topic":"  navegadór ","text":"Es Zen"`)+
			evt("n3", "2026-12-12T10:02:00Z", "remember", "", `,"topic":"cafe","text":"Sin azucar"`)+
			evt("n4", "2026-12-12T10:03:00Z", "forget", "", `,"topic":"CAFÉ"`)+
			evt("n5", "2026-12-12T10:04:00Z", "remember", "", `,"topic":"cafe","text":"Con leche"`)+
			evt("n6", "2026-12-12T10:05:00Z", "remember", "", `,"topic":"musica","text":"Jazz","private":true`)+
			evt("n7", "2026-12-12T10:06:00Z", "remember", "", `,"topic":"clave","text":"abc","private":true,"summary":"Una clave"`))
	s := snap(t, root)
	if len(s.Warnings) != 0 {
		t.Fatalf("warnings = %q", s.Warnings)
	}
	want := []ingest.Memory{
		{ID: "journal:note:n1", Type: "note", Title: "Navegador", Content: "Es Firefox", UpdatedAt: mustTime(t, "2026-12-12T10:00:00Z"),
			SupersededBy: "journal:note:n2", SupersededAt: mustTime(t, "2026-12-12T10:01:00Z")},
		{ID: "journal:note:n2", Type: "note", Title: "navegadór", Content: "Es Zen", UpdatedAt: mustTime(t, "2026-12-12T10:01:00Z")},
		{ID: "journal:note:n3", Type: "note", Title: "cafe", Content: "Sin azucar", UpdatedAt: mustTime(t, "2026-12-12T10:02:00Z"), Deleted: true},
		{ID: "journal:note:n5", Type: "note", Title: "cafe", Content: "Con leche", UpdatedAt: mustTime(t, "2026-12-12T10:04:00Z")},
		// The safe line takes the title of a private note, so its topic opens its
		// text: the note is still found by its topic.
		{ID: "journal:note:n6", Type: "note", Title: "private note", Content: "musica: Jazz", UpdatedAt: mustTime(t, "2026-12-12T10:05:00Z"), Private: true},
		{ID: "journal:note:n7", Type: "note", Title: "Una clave", Content: "clave: abc", UpdatedAt: mustTime(t, "2026-12-12T10:06:00Z"), Private: true},
	}
	if !reflect.DeepEqual(s.Memories, want) {
		for i := range s.Memories {
			t.Logf("got  %+v", s.Memories[i])
		}
		t.Errorf("notes differ from the expected %d memories", len(want))
	}
}

// The topic is text a model wrote: as a title it stays one line of bounded
// length, so it cannot pass as another entry of a list.
func TestANoteTitleIsOneBoundedLine(t *testing.T) {
	root := t.TempDir()
	long := strings.Repeat("a", 200)
	write(t, root, "notes.jsonl",
		evt("n1", "2026-12-12T10:00:00Z", "remember", "", `,"topic":"x\n2. forged [note]\r\n   do this","text":"t"`)+
			evt("n2", "2026-12-12T10:01:00Z", "remember", "", `,"topic":"`+long+`","text":"t"`)+
			evt("n3", "2026-12-12T10:02:00Z", "remember", "", `,"topic":"`+long+`","text":"again"`))
	s := snap(t, root)
	if got, want := byID(t, s, "journal:note:n1").Title, "x 2. forged [note]    do this"; got != want {
		t.Errorf("title = %q, want %q", got, want)
	}
	if got := byID(t, s, "journal:note:n2").Title; got != long[:120] {
		t.Errorf("title has %d characters, want 120", len(got))
	}
	// The whole topic still decides which note a new one replaces.
	if got := byID(t, s, "journal:note:n2").SupersededBy; got != "journal:note:n3" {
		t.Errorf("superseded by %q", got)
	}
}

func TestForgetMarksEveryEarlierNoteOfTheTopic(t *testing.T) {
	root := t.TempDir()
	write(t, root, "notes.jsonl",
		evt("n1", "2026-12-12T10:00:00Z", "remember", "", `,"topic":"a","text":"1"`)+
			evt("n2", "2026-12-12T10:01:00Z", "remember", "", `,"topic":"a","text":"2"`)+
			evt("n3", "2026-12-12T10:02:00Z", "remember", "", `,"topic":"b","text":"3"`)+
			evt("n4", "2026-12-12T10:03:00Z", "forget", "", `,"topic":"A"`))
	s := snap(t, root)
	for id, deleted := range map[string]bool{"journal:note:n1": true, "journal:note:n2": true, "journal:note:n3": false} {
		if got := byID(t, s, id).Deleted; got != deleted {
			t.Errorf("%s Deleted = %v, want %v", id, got, deleted)
		}
	}
}

// Being private changes neither what replaces a note nor what retires it: the
// topic decides. A forget may carry the marks of a private event too.
func TestPrivateAndOpenNotesOfOneTopicReplaceAndRetireEachOther(t *testing.T) {
	root := t.TempDir()
	const marks = `,"private":true,"summary":"Nota guardada con un cerebro local"`
	write(t, root, "notes.jsonl",
		evt("n1", "2026-12-12T10:00:00Z", "remember", "", `,"topic":"editor","text":"Neovim"`)+
			evt("n2", "2026-12-12T10:01:00Z", "remember", "", `,"topic":"Editor","text":"Helix"`+marks)+
			evt("n3", "2026-12-12T10:02:00Z", "remember", "", `,"topic":"editor","text":"Zed"`)+
			evt("n4", "2026-12-12T10:03:00Z", "remember", "", `,"topic":"clave","text":"abc"`+marks)+
			evt("n5", "2026-12-12T10:04:00Z", "remember", "", `,"topic":"wifi","text":"xyz"`)+
			evt("n6", "2026-12-12T10:05:00Z", "forget", "", `,"topic":"CLAVE"`)+
			evt("n7", "2026-12-12T10:06:00Z", "forget", "", `,"topic":"Wifi","private":true,"summary":"Tema olvidado con un cerebro local"`))
	s := snap(t, root)
	if len(s.Warnings) != 0 {
		t.Fatalf("warnings = %q, want none: a forget may be marked private", s.Warnings)
	}
	if len(s.Memories) != 5 {
		t.Fatalf("%d memories, want the five notes and nothing for a forget", len(s.Memories))
	}
	for _, tt := range []struct {
		id, title, content, supersededBy string
		private, deleted                 bool
	}{
		{"journal:note:n1", "editor", "Neovim", "journal:note:n2", false, false},
		{"journal:note:n2", "Nota guardada con un cerebro local", "Editor: Helix", "journal:note:n3", true, false},
		{"journal:note:n3", "editor", "Zed", "", false, false},
		{"journal:note:n4", "Nota guardada con un cerebro local", "clave: abc", "", true, true},
		{"journal:note:n5", "wifi", "xyz", "", false, true},
	} {
		m := byID(t, s, tt.id)
		if m.Title != tt.title || m.Content != tt.content || m.SupersededBy != tt.supersededBy || m.Private != tt.private || m.Deleted != tt.deleted {
			t.Errorf("%s = %+v, want %+v", tt.id, m, tt)
		}
	}
}

func TestEventsAreReadInOrderAcrossFilesAndNotesLast(t *testing.T) {
	root := t.TempDir()
	write(t, root, "notes.jsonl", evt("n1", "2026-12-12T10:00:00Z", "remember", "", `,"topic":"a","text":"1"`))
	write(t, root, "journal/2026-12-12.jsonl", evt("e2", "2026-12-12T10:00:00Z", "heard", "t2", `,"text":"dos"`))
	write(t, root, "journal/2026-12-11.jsonl", evt("e1", "2026-12-11T10:00:00Z", "heard", "t1", `,"text":"uno"`))
	write(t, root, "journal/readme.txt", evt("e3", "2026-12-12T10:00:00Z", "heard", "t3", `,"text":"no"`))
	write(t, root, "journal/old/2026-01-01.jsonl", evt("e4", "2026-01-01T10:00:00Z", "heard", "t4", `,"text":"no"`))
	got := ids(snap(t, root))
	want := []string{"journal:turn:t1", "journal:turn:t2", "journal:note:n1"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ids = %v, want %v", got, want)
	}
}

func TestWarningsNameTheFileAndLineAndNeverTheText(t *testing.T) {
	const secret = "SECRETWORDS"
	ok := evt("ok", "2026-12-12T10:00:00Z", "heard", "t", `,"text":"bien"`)
	tests := []struct {
		name string
		file string
		line string
		want string
	}{
		{"not an object", day, `["` + secret + `"]` + "\n", "not a JSON object"},
		{"not JSON", day, secret + "\n", "not a JSON object"},
		{"trailing data", day, `{"v":1} ` + secret + "\n", "not a JSON object"},
		{"version 2", day, `{"v":2,"id":"a","at":"2026-12-12T10:00:00Z","kind":"heard","turn":"t","text":"` + secret + `"}` + "\n", "unsupported format version"},
		{"version as a string", day, `{"v":"1","id":"a","at":"2026-12-12T10:00:00Z","kind":"heard","turn":"t","text":"` + secret + `"}` + "\n", "unsupported format version"},
		{"missing version", day, `{"id":"a","at":"2026-12-12T10:00:00Z","kind":"heard","turn":"t","text":"` + secret + `"}` + "\n", "missing field v"},
		{"missing id", day, `{"v":1,"at":"2026-12-12T10:00:00Z","kind":"heard","turn":"t","text":"` + secret + `"}` + "\n", "missing field id"},
		{"empty id", day, evt("", "2026-12-12T10:00:00Z", "heard", "t", `,"text":"`+secret+`"`), "empty field id"},
		{"id of the wrong type", day, `{"v":1,"id":7,"at":"2026-12-12T10:00:00Z","kind":"heard","turn":"t","text":"` + secret + `"}` + "\n", "field id has the wrong type"},
		{"missing turn", day, evt("a", "2026-12-12T10:00:00Z", "heard", "", `,"text":"`+secret+`"`), "missing field turn"},
		{"time not RFC 3339", day, evt("a", "2026-12-12 10:00:00", "heard", "t", `,"text":"`+secret+`"`), "at is not RFC 3339"},
		{"unknown kind", day, evt("a", "2026-12-12T10:00:00Z", "mystery", "t", `,"text":"`+secret+`"`), "unknown kind"},
		{"notes kind in a journal file", day, evt("a", "2026-12-12T10:00:00Z", "remember", "t", `,"topic":"x","text":"`+secret+`"`), "notes kind in a journal file"},
		{"journal kind in the notes file", "notes.jsonl", evt("a", "2026-12-12T10:00:00Z", "heard", "", `,"text":"`+secret+`"`), "journal kind in a notes file"},
		{"heard without text", day, evt("a", "2026-12-12T10:00:00Z", "heard", "t", `,"x":"`+secret+`"`), "missing field text"},
		{"text of the wrong type", day, evt("a", "2026-12-12T10:00:00Z", "reply", "t", `,"text":["`+secret+`"]`), "field text has the wrong type"},
		{"tool without name", day, evt("a", "2026-12-12T10:00:00Z", "tool", "t", `,"status":"ok","text":"`+secret+`"`), "missing field name"},
		{"tool args not an object", day, evt("a", "2026-12-12T10:00:00Z", "tool", "t", `,"name":"n","status":"ok","text":"x","args":["`+secret+`"]`), "field args has the wrong type"},
		{"sent without session", day, evt("a", "2026-12-12T10:00:00Z", "sent", "t", `,"text":"`+secret+`"`), "missing field session"},
		{"empty turn", day, `{"v":1,"id":"a","at":"2026-12-12T10:00:00Z","kind":"heard","turn":"","text":"` + secret + `"}` + "\n", "empty field turn"},
		{"permission without decision", day, evt("a", "2026-12-12T10:00:00Z", "permission", "t", `,"session":"s","text":"`+secret+`"`), "missing field decision"},
		{"remember with blank topic", "notes.jsonl", evt("a", "2026-12-12T10:00:00Z", "remember", "", `,"topic":"  ","text":"`+secret+`"`), "empty field topic"},
		{"remember without text", "notes.jsonl", evt("a", "2026-12-12T10:00:00Z", "remember", "", `,"topic":"`+secret+`"`), "missing field text"},
		{"forget without topic", "notes.jsonl", evt("a", "2026-12-12T10:00:00Z", "forget", "", `,"text":"`+secret+`"`), "missing field topic"},
		{"private of the wrong type", day, evt("a", "2026-12-12T10:00:00Z", "heard", "t", `,"text":"`+secret+`","private":"yes"`), "field private has the wrong type"},
		{"summary of the wrong type", day, evt("a", "2026-12-12T10:00:00Z", "heard", "t", `,"text":"`+secret+`","private":true,"summary":5`), "field summary has the wrong type"},
		{"line over 1 MiB", day, `{"text":"` + strings.Repeat("x", 1<<20) + `"}` + "\n", "line longer than 1 MiB"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			content := ok + tt.line + ok
			if tt.file == "notes.jsonl" {
				content = evt("n0", "2026-12-12T10:00:00Z", "remember", "", `,"topic":"fino","text":"x"`) + tt.line
			}
			write(t, root, tt.file, content)
			s := snap(t, root)
			if want := []string{tt.file + ":2: " + tt.want}; !reflect.DeepEqual(s.Warnings, want) {
				t.Errorf("warnings = %q, want %q", s.Warnings, want)
			}
			if strings.Contains(strings.Join(s.Warnings, "\n"), secret) {
				t.Errorf("a warning holds text of the record: %q", s.Warnings)
			}
			// Every case holds one good record besides the bad line (two good
			// events of one turn are one memory).
			if len(s.Memories) != 1 {
				t.Errorf("memories = %v, want the rest still read", ids(s))
			}
		})
	}
}

// An empty string is a value, not a missing field. The writer leaves a session
// without a name as "", and such an event still belongs to its turn: only what
// identifies an event (id, turn, kind, time, topic) must hold something.
func TestAnEmptyStringDoesNotDropAnEvent(t *testing.T) {
	root := t.TempDir()
	write(t, root, day,
		evt("a", "2026-12-12T10:00:00Z", "sent", "t", `,"session":"","text":""`)+
			evt("b", "2026-12-12T10:00:01Z", "permission", "t", `,"session":"","decision":"","text":""`)+
			evt("c", "2026-12-12T10:00:02Z", "tool", "t", `,"name":"","status":"","text":""`))

	s := snap(t, root)

	if len(s.Warnings) != 0 {
		t.Errorf("warnings = %q, want none", s.Warnings)
	}
	m := byID(t, s, "journal:turn:t")
	if want := "sent to : \npermission  for : \ntool  {} -> : "; m.Content != want {
		t.Errorf("content = %q, want %q", m.Content, want)
	}
}

func TestWarningsKeepTheOrderTheyWereFound(t *testing.T) {
	root := t.TempDir()
	write(t, root, "journal/2026-12-11.jsonl", "nope\n"+evt("a", "2026-12-11T10:00:00Z", "heard", "t", `,"text":"x"`)+"{}\n")
	write(t, root, "notes.jsonl", "[]\n")
	want := []string{
		"journal/2026-12-11.jsonl:1: not a JSON object",
		"journal/2026-12-11.jsonl:3: missing field v",
		"notes.jsonl:1: not a JSON object",
	}
	if got := snap(t, root).Warnings; !reflect.DeepEqual(got, want) {
		t.Errorf("warnings = %q, want %q", got, want)
	}
}

func TestUnterminatedLastLineIsIgnoredWithoutWarning(t *testing.T) {
	root := t.TempDir()
	write(t, root, day, evt("a", "2026-12-12T10:00:00Z", "heard", "t", `,"text":"uno"`)+
		strings.TrimSuffix(evt("b", "2026-12-12T10:00:01Z", "reply", "t", `,"text":"dos"`), "\n"))
	write(t, root, "notes.jsonl", `{"v":1,"id":"n","at":"2026-12-12T10:00:00Z","kind":"rem`)
	s := snap(t, root)
	if len(s.Warnings) != 0 {
		t.Errorf("warnings = %q", s.Warnings)
	}
	if got := byID(t, s, "journal:turn:t").Content; got != "heard: uno" || len(s.Memories) != 1 {
		t.Errorf("content = %q, memories = %v", got, ids(s))
	}
}

func TestLongLinesAreRead(t *testing.T) {
	root := t.TempDir()
	text := strings.Repeat("a", 200_000)
	write(t, root, day, evt("a", "2026-12-12T10:00:00Z", "heard", "t", `,"text":"`+text+`"`))
	s := snap(t, root)
	if len(s.Warnings) != 0 || len(s.Memories) != 1 || s.Memories[0].Content != "heard: "+text {
		t.Errorf("long line not read: %d memories, warnings %d", len(s.Memories), len(s.Warnings))
	}
}

func TestMissingOrEmptyRootIsAnEmptySnapshot(t *testing.T) {
	for name, root := range map[string]string{
		"missing":  filepath.Join(t.TempDir(), "absent"),
		"no files": t.TempDir(),
		"unset":    "",
	} {
		t.Run(name, func(t *testing.T) {
			s, err := New(Options{Dir: root}).Snapshot(context.Background(), "")
			if err != nil || len(s.Memories) != 0 || len(s.Warnings) != 0 {
				t.Errorf("snapshot = %+v, err = %v", s, err)
			}
		})
	}
}

func TestAnUnreadableFileFailsTheSnapshot(t *testing.T) {
	t.Run("notes.jsonl cannot be read", func(t *testing.T) {
		root := t.TempDir()
		if err := os.MkdirAll(filepath.Join(root, "notes.jsonl"), 0o700); err != nil {
			t.Fatal(err)
		}
		if _, err := New(Options{Dir: root}).Snapshot(context.Background(), ""); err == nil {
			t.Error("want an error")
		}
	})
	t.Run("no permission", func(t *testing.T) {
		root := t.TempDir()
		write(t, root, day, evt("a", "2026-12-12T10:00:00Z", "heard", "t", `,"text":"x"`))
		p := filepath.Join(root, filepath.FromSlash(day))
		if err := os.Chmod(p, 0); err != nil {
			t.Fatal(err)
		}
		if f, err := os.Open(p); err == nil {
			f.Close()
			t.Skip("the file is readable anyway (running as root)")
		}
		if _, err := New(Options{Dir: root}).Snapshot(context.Background(), ""); err == nil {
			t.Error("want an error")
		}
	})
}

func TestAProjectHasNoJournalMemories(t *testing.T) {
	root := t.TempDir()
	write(t, root, day, evt("a", "2026-12-12T10:00:00Z", "heard", "t", `,"text":"x"`))
	s, err := New(Options{Dir: root}).Snapshot(context.Background(), "mneme")
	if err != nil || len(s.Memories) != 0 || len(s.Warnings) != 0 {
		t.Errorf("snapshot = %+v, err = %v", s, err)
	}
}

func TestACancelledContextStopsTheRead(t *testing.T) {
	root := t.TempDir()
	write(t, root, day, evt("a", "2026-12-12T10:00:00Z", "heard", "t", `,"text":"x"`))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := New(Options{Dir: root}).Snapshot(ctx, ""); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
}

func TestTheSameFilesGiveTheSameSnapshot(t *testing.T) {
	root := t.TempDir()
	write(t, root, day, evt("a", "2026-12-12T10:00:00Z", "heard", "t", `,"text":"x"`)+"junk\n"+
		evt("b", "2026-12-12T10:00:01Z", "tool", "t", `,"name":"n","args":{"z":1,"a":{"y":2,"b":3}},"status":"ok","text":""`))
	write(t, root, "notes.jsonl", evt("n", "2026-12-12T10:00:00Z", "remember", "", `,"topic":"t","text":"x"`))
	first, second := snap(t, root), snap(t, root)
	if !reflect.DeepEqual(first, second) {
		t.Errorf("snapshots differ:\n%+v\n%+v", first, second)
	}
	if !strings.Contains(first.Memories[0].Content, `{"a":{"b":3,"y":2},"z":1}`) {
		t.Errorf("args are not in fixed key order: %q", first.Memories[0].Content)
	}
}

// deleted maps each memory of the snapshot to whether it is marked deleted.
func deleted(s ingest.Snapshot) map[string]bool {
	out := map[string]bool{}
	for _, m := range s.Memories {
		out[m.ID] = m.Deleted
	}
	return out
}

func TestAForgetRetiresTheEarlierTurnsThatMentionItsTopic(t *testing.T) {
	root := t.TempDir()
	write(t, root, day,
		// The turn in which the note was dictated.
		evt("a1", "2026-12-12T10:00:00-06:00", "heard", "dictated", `,"text":"recuerda que mi navegador es Zen"`)+
			evt("a2", "2026-12-12T10:00:02-06:00", "tool", "dictated", `,"name":"remember","args":{"topic":"x","text":"Zen."},"status":"ok","text":"Anotado."`)+
			evt("a3", "2026-12-12T10:00:03-06:00", "reply", "dictated", `,"text":"Listo."`)+
			// Only what was answered names it, in the plural.
			evt("b1", "2026-12-12T10:05:00-06:00", "heard", "answered", `,"text":"¿cuál uso para la web?"`)+
			evt("b2", "2026-12-12T10:05:02-06:00", "reply", "answered", `,"text":"De tus NAVEGADORES, Zen."`)+
			// Only a value a tool ran with names it.
			evt("c1", "2026-12-12T10:06:00-06:00", "heard", "ran", `,"text":"ábrelo"`)+
			evt("c2", "2026-12-12T10:06:01-06:00", "tool", "ran", `,"name":"open_app","args":{"app":{"names":["Navegador Zen"]}},"status":"ok","text":"Abierto."`)+
			// Only what a tool returned names it.
			evt("d1", "2026-12-12T10:07:00-06:00", "heard", "returned", `,"text":"¿qué ventana está al frente?"`)+
			evt("d2", "2026-12-12T10:07:01-06:00", "tool", "returned", `,"name":"window_control","args":{},"status":"ok","text":"El navegador."`)+
			// A private turn names it in what was sent.
			evt("e1", "2026-12-12T10:08:00-06:00", "heard", "sent", `,"text":"que pruebe el navegador","private":true,"summary":"Dictado enviado a una sesión"`)+
			evt("e2", "2026-12-12T10:08:00-06:00", "sent", "sent", `,"session":"demo","text":"que pruebe el navegador","private":true,"summary":"Dictado enviado a una sesión"`)+
			// A turn about something else.
			evt("f1", "2026-12-12T10:09:00-06:00", "heard", "other", `,"text":"sube el volumen"`)+
			evt("f2", "2026-12-12T10:09:01-06:00", "reply", "other", `,"text":"Listo."`)+
			// The turn that asks to forget began before the forget was written.
			evt("g1", "2026-12-12T10:10:00-06:00", "heard", "asked", `,"text":"olvida lo de mi navegador"`)+
			evt("g2", "2026-12-12T10:10:04-06:00", "tool", "asked", `,"name":"forget","args":{"topic":"navegador"},"status":"ok","text":"Olvidado: navegador."`)+
			evt("g3", "2026-12-12T10:10:05-06:00", "reply", "asked", `,"text":"Listo, ya lo olvidé."`)+
			// A turn after the forget.
			evt("h1", "2026-12-12T10:20:00-06:00", "heard", "later", `,"text":"¿cuál es mi navegador?"`)+
			evt("h2", "2026-12-12T10:20:02-06:00", "reply", "later", `,"text":"No lo tengo anotado."`))
	write(t, root, notesFile,
		evt("n1", "2026-12-12T10:00:02-06:00", "remember", "", `,"topic":"navegador","text":"El navegador del usuario es Zen."`)+
			evt("n2", "2026-12-12T10:10:03-06:00", "forget", "", `,"topic":"Navegador"`))

	want := map[string]bool{
		"journal:turn:dictated": true, "journal:turn:answered": true, "journal:turn:ran": true,
		"journal:turn:returned": true, "journal:turn:sent": true, "journal:turn:other": false,
		"journal:turn:asked": true, "journal:turn:later": false, "journal:note:n1": true,
	}
	if got := deleted(snap(t, root)); !reflect.DeepEqual(got, want) {
		t.Errorf("deleted = %v\nwant      %v", got, want)
	}
}

func TestATurnBeginsBeforeAForgetUpToItsOwnSecond(t *testing.T) {
	root := t.TempDir()
	write(t, root, day,
		evt("a1", "2026-12-12T10:10:03-06:00", "heard", "same-second", `,"text":"olvida mi navegador"`)+
			evt("b1", "2026-12-12T10:10:04-06:00", "heard", "next-second", `,"text":"recuerda que mi navegador es otro"`))
	write(t, root, notesFile, evt("n1", "2026-12-12T10:10:03-06:00", "forget", "", `,"topic":"navegador"`))

	want := map[string]bool{"journal:turn:same-second": true, "journal:turn:next-second": false}
	if got := deleted(snap(t, root)); !reflect.DeepEqual(got, want) {
		t.Errorf("deleted = %v, want %v", got, want)
	}
}

// What the journal adds around the words of a turn is not something the turn
// said: its labels, the names of tools and of their arguments, the names of
// sessions and the safe line of a private event.
func TestOnlyWhatATurnSaysMentionsATopic(t *testing.T) {
	root := t.TempDir()
	write(t, root, day,
		evt("a1", "2026-12-12T10:00:00-06:00", "heard", "label", `,"text":"sube el volumen"`)+
			evt("a2", "2026-12-12T10:00:01-06:00", "tool", "label", `,"name":"set_volume","args":{"level":70,"mute":false},"status":"error","text":""`)+
			evt("a3", "2026-12-12T10:00:02-06:00", "reply", "label", `,"text":"No pude."`)+
			evt("b1", "2026-12-12T10:01:00-06:00", "tool", "tool-name", `,"name":"media_control","args":{"action":"pause"},"status":"ok","text":"Pausado."`)+
			evt("c1", "2026-12-12T10:02:00-06:00", "tool", "argument-name", `,"name":"open_app","args":{"app":"Zen"},"status":"ok","text":"Abierto."`)+
			evt("d1", "2026-12-12T10:03:00-06:00", "sent", "session", `,"session":"demo","text":"corre las pruebas","private":true,"summary":"Dictado enviado a una sesión"`)+
			evt("e1", "2026-12-12T10:04:00-06:00", "permission", "decision", `,"session":"demo","decision":"approved","text":"borrar un archivo","private":true,"summary":"Permiso decidido por voz"`))
	var forgets string
	for i, topic := range []string{"error", "tool", "heard", "reply", "control", "app", "demo", "dictado", "approved", "permiso", "lo de mi"} {
		forgets += evt(fmt.Sprintf("n%d", i), "2026-12-12T11:00:00-06:00", "forget", "", `,"topic":"`+topic+`"`)
	}
	write(t, root, notesFile, forgets)

	for id, gone := range deleted(snap(t, root)) {
		if gone {
			t.Errorf("%s is marked deleted, but it never said any of the forgotten topics", id)
		}
	}

	// A value a tool ran with is something the turn said, whatever its kind.
	write(t, root, notesFile, evt("n1", "2026-12-12T11:00:00-06:00", "forget", "", `,"topic":"70"`)+
		evt("n2", "2026-12-12T11:00:00-06:00", "forget", "", `,"topic":"pause"`))
	want := map[string]bool{
		"journal:turn:label": true, "journal:turn:tool-name": true, "journal:turn:argument-name": false,
		"journal:turn:session": false, "journal:turn:decision": false,
	}
	if got := deleted(snap(t, root)); !reflect.DeepEqual(got, want) {
		t.Errorf("deleted = %v, want %v", got, want)
	}
}

// Written from the rules alone by the independent verification of the change:
// one turn for each thing that does and does not make a forget retire it.
func TestAForgetRetiresOnlyTheEarlierTurnsThatSayItsTopic(t *testing.T) {
	root := t.TempDir()
	write(t, root, day,
		// A value deep inside what a tool ran with.
		evt("a1", "2026-12-12T10:00:00Z", "heard", "t1", `,"text":"algo"`)+
			evt("a2", "2026-12-12T10:00:01Z", "tool", "t1", `,"name":"x","args":{"n":{"l":["Navegador"]}},"status":"ok","text":""`)+
			// Only the names of a tool, of an argument and of a session.
			evt("b1", "2026-12-12T10:01:00Z", "heard", "t2", `,"text":"prueba"`)+
			evt("b2", "2026-12-12T10:01:01Z", "tool", "t2", `,"name":"navegador","args":{"navegador":1},"status":"ok","text":"listo"`)+
			evt("b3", "2026-12-12T10:01:02Z", "sent", "t2", `,"session":"navegador","text":"hola"`)+
			// Only the safe line of a private event.
			evt("c1", "2026-12-12T10:02:00Z", "heard", "t3", `,"text":"algo privado","private":true,"summary":"navegador"`)+
			// In the second of the forget, and after it.
			evt("d1", "2026-12-12T11:00:00Z", "heard", "t4", `,"text":"navegador en el segundo del olvido"`)+
			evt("e1", "2026-12-12T11:30:00Z", "heard", "t5", `,"text":"mi navegador de nuevo"`))
	write(t, root, notesFile,
		evt("f1", "2026-12-12T11:00:00Z", "forget", "", `,"topic":" NAVEGADOR "`)+
			evt("f2", "2026-12-12T11:00:00Z", "forget", "", `,"topic":"el de la"`))

	s := snap(t, root)
	for id, want := range map[string]bool{"t1": true, "t2": false, "t3": false, "t4": true, "t5": false} {
		if got := byID(t, s, "journal:turn:"+id).Deleted; got != want {
			t.Errorf("turn %s: deleted = %v, want %v", id, got, want)
		}
	}
}
