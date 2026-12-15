package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/Edcko/Mneme/v2/internal/graph"
)

// journal gives the harness a journal root, as the assistant would have
// created it, and returns it. Without it the harness has no journal: its
// environment names no directory and no home.
func (h *harness) journal() string {
	h.t.Helper()
	root := filepath.Join(h.t.TempDir(), "memory")
	if err := os.MkdirAll(filepath.Join(root, "journal"), 0o700); err != nil {
		h.t.Fatal(err)
	}
	h.env[envJournalDir] = root
	return root
}

// appendLines adds lines to a journal file, each ended by a line break, the
// way the assistant appends them.
func appendLines(t *testing.T, path string, lines ...string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, line := range lines {
		if _, err := f.WriteString(line + "\n"); err != nil {
			t.Fatal(err)
		}
	}
}

// volumeTurn is one turn the assistant handled with a cloud brain, as three
// events: what it heard, the tool it ran and what it said.
func volumeTurn(turn, at string) []string {
	return []string{
		fmt.Sprintf(`{"v":1,"id":"%s-1","at":%q,"kind":"heard","turn":%q,"text":"sube el volumen"}`, turn, at, turn),
		fmt.Sprintf(`{"v":1,"id":"%s-2","at":%q,"kind":"tool","turn":%q,"name":"set_volume","args":{"action":"raise"},"status":"ok","text":"Volumen al 60%%"}`, turn, at, turn),
		fmt.Sprintf(`{"v":1,"id":"%s-3","at":%q,"kind":"reply","turn":%q,"text":"Listo, subí el volumen."}`, turn, at, turn),
	}
}

const dayFile = "journal/2026-12-12.jsonl"

func TestRecallListsTheJournalAndNeverRunsEngramForIt(t *testing.T) {
	h := newHarness(t)
	root := h.journal()
	appendLines(t, filepath.Join(root, dayFile), volumeTurn("t1", "2026-12-12T11:35:27-06:00")...)
	// An engram that leaves a mark when it runs.
	mark := filepath.Join(t.TempDir(), "engram-ran")
	script := fmt.Sprintf("#!/bin/sh\ntouch '%s'\nexit 1\n", mark)
	if err := os.WriteFile(h.env[envEngramBin], []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	a := h.recall("--source", "journal")

	if len(a.Memories) != 1 {
		t.Fatalf("memories = %+v, want the one turn", a.Memories)
	}
	m := a.Memories[0]
	if m.ID != "journal:turn:t1" || m.Source != graph.SourceJournal || m.Type != "action" || m.Ref != 0 || m.Project != "" || m.Private {
		t.Errorf("memory = %+v, want the turn as an action of the journal, with no number and no project", m)
	}
	if m.Title != "sube el volumen" {
		t.Errorf("title = %q, want the phrase that was heard", m.Title)
	}
	if want := time.Date(2026, 12, 12, 17, 35, 27, 0, time.UTC); !m.UpdatedAt.Equal(want) {
		t.Errorf("time = %s, want %s, the time of its last event", m.UpdatedAt, want)
	}
	for _, want := range []string{"heard: sube el volumen", `tool set_volume {"action":"raise"} -> ok: Volumen al 60%`, "reply: Listo, subí el volumen."} {
		if !strings.Contains(m.Excerpt, want) {
			t.Errorf("excerpt = %q, want it to hold %q", m.Excerpt, want)
		}
	}
	if a.Source != graph.SourceJournal || len(a.Terms) != 0 || len(a.Entities) != 0 || len(a.Warnings) != 0 {
		t.Errorf("answer = %+v, want the journal alone, no terms, no entities and no warning", a)
	}
	if _, err := os.Stat(mark); err == nil {
		t.Error("a recall of the journal alone ran engram")
	}
}

func TestRecallAnswersAQuestionFromBothSources(t *testing.T) {
	h := newHarness(t)
	h.export("We use Redis as the queue for jobs.", "2026-11-01 10:00:00")
	root := h.journal()
	appendLines(t, filepath.Join(root, dayFile),
		`{"v":1,"id":"a1","at":"2026-12-12T11:35:27-06:00","kind":"heard","turn":"t1","text":"pon la queue en pausa"}`)

	sources := map[string]string{}
	for _, m := range h.recall("queue").Memories {
		sources[m.ID] = m.Source
	}
	if want := map[string]string{"obs-7": graph.SourceEngram, "journal:turn:t1": graph.SourceJournal}; fmt.Sprint(sources) != fmt.Sprint(want) {
		t.Errorf("memories by source = %v, want %v", sources, want)
	}

	if got := memoryIDs(h.recall("--source", "engram", "queue")); fmt.Sprint(got) != "[obs-7]" {
		t.Errorf("--source engram = %v, want engram's memory alone", got)
	}
	// A project holds engram's memories only: the journal has no projects.
	if got := memoryIDs(h.recall("--project", "demo", "queue")); fmt.Sprint(got) != "[obs-7]" {
		t.Errorf("--project demo = %v, want the memory of that project alone", got)
	}
}

func TestARunOfOneSourceLeavesTheMemoriesOfTheOther(t *testing.T) {
	h := newHarness(t)
	h.export("We use Redis as the queue for jobs.", "2026-11-01 10:00:00")
	root := h.journal()
	appendLines(t, filepath.Join(root, dayFile), volumeTurn("t1", "2026-12-12T11:35:27-06:00")...)
	h.mustRun("ingest")
	mustMatch(t, h.mustRun("stats"), `memories\s+2`)

	listed := func(source string) string {
		return fmt.Sprint(memoryIDs(h.recall("--no-refresh", "--source", source)))
	}

	// Engram no longer has its memory and has another one instead.
	h.exportMany(1)
	h.mustRun("ingest")
	if got := listed("engram"); got != "[obs-1]" {
		t.Errorf("engram's memories = %s, want the new one alone", got)
	}
	if got := listed("journal"); got != "[journal:turn:t1]" {
		t.Errorf("journal's memories = %s after a run that retired a memory of engram, want them kept", got)
	}

	// The journal loses every file: its memories go, with no --allow-empty.
	if err := os.Remove(filepath.Join(root, dayFile)); err != nil {
		t.Fatal(err)
	}
	h.mustRun("ingest")
	if got := listed("journal"); got != "[]" {
		t.Errorf("journal's memories = %s after its files were deleted, want none", got)
	}
	if got := listed("engram"); got != "[obs-1]" {
		t.Errorf("engram's memories = %s after a run that retired the journal's, want them kept", got)
	}
}

func TestIngestReportsEachSourceUnderItsName(t *testing.T) {
	h := newHarness(t)
	h.export("We use Redis as the queue for jobs.", "2026-11-01 10:00:00")
	root := h.journal()
	appendLines(t, filepath.Join(root, dayFile), volumeTurn("t1", "2026-12-12T11:35:27-06:00")...)
	appendLines(t, filepath.Join(root, dayFile), "this line is not an event")

	code, stdout, stderr := h.run("ingest")

	if code != 0 {
		t.Fatalf("exit %d\nstderr: %s", code, stderr)
	}
	mustMatch(t, stdout, `(?s)^engram:\n.*scanned\s+1\n.*\njournal:\n.*scanned\s+1\n`)
	if want := "mneme: warning: journal/2026-12-12.jsonl:4: not a JSON object\n"; stderr != want {
		t.Errorf("stderr = %q, want %q", stderr, want)
	}
}

func TestIngestWithoutAJournalPrintsNoSourceNames(t *testing.T) {
	h := newHarness(t)
	h.export("We use Redis as the queue for jobs.", "2026-11-01 10:00:00")

	code, stdout, stderr := h.run("ingest")

	if code != 0 || stderr != "" {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	if !strings.HasPrefix(stdout, "scanned") || strings.Contains(stdout, "engram:") || strings.Contains(stdout, "journal:") {
		t.Errorf("stdout = %q, want the report alone, as before the journal existed", stdout)
	}
}

func TestAMissingEngramIsOnlyAWarningWhenTheJournalIsActive(t *testing.T) {
	h := newHarness(t)
	h.env[envEngramBin] = filepath.Join(t.TempDir(), "no-such-engram")

	code, stdout, stderr := h.run("ingest")
	if code != 1 || stdout != "" || !strings.Contains(stderr, "not found") || strings.Contains(stderr, "warning") {
		t.Fatalf("without a journal: exit %d, stdout %q, stderr %q; want the failure it always was", code, stdout, stderr)
	}

	root := h.journal()
	appendLines(t, filepath.Join(root, dayFile), volumeTurn("t1", "2026-12-12T11:35:27-06:00")...)
	code, stdout, stderr = h.run("ingest")
	if code != 0 {
		t.Fatalf("with a journal: exit %d\nstderr: %s", code, stderr)
	}
	if !strings.HasPrefix(stderr, "mneme: warning: ") || !strings.Contains(stderr, "not found") || strings.Count(stderr, "\n") != 1 {
		t.Errorf("stderr = %q, want one warning that engram was not found", stderr)
	}
	mustMatch(t, stdout, `(?s)^journal:\n.*scanned\s+1\n`)
	if got := memoryIDs(h.recall("--no-refresh", "--source", "journal")); fmt.Sprint(got) != "[journal:turn:t1]" {
		t.Errorf("journal's memories = %v, want the turn ingested", got)
	}
}

func TestIngestOfOneProjectLeavesTheJournalOut(t *testing.T) {
	h := newHarness(t)
	h.export("We use Redis as the queue for jobs.", "2026-11-01 10:00:00")
	root := h.journal()
	appendLines(t, filepath.Join(root, dayFile), volumeTurn("t1", "2026-12-12T11:35:27-06:00")...)

	out := h.mustRun("ingest", "--project", "demo")

	if strings.Contains(out, "journal:") || strings.Contains(out, "engram:") {
		t.Errorf("stdout = %q, want engram's report alone", out)
	}
	if got := memoryIDs(h.recall("--no-refresh", "--source", "journal")); len(got) != 0 {
		t.Errorf("journal's memories = %v, want none: the run was for one project", got)
	}
}

func TestANoteIsReplacedByTheNextOneOfItsTopicAndCanBeForgotten(t *testing.T) {
	h := newHarness(t)
	notes := filepath.Join(h.journal(), "notes.jsonl")
	appendLines(t, notes,
		`{"v":1,"id":"n1","at":"2026-12-12T12:01:10-06:00","kind":"remember","topic":"navegador","text":"Mi navegador es Zen"}`,
		`{"v":1,"id":"n2","at":"2026-12-12T13:00:00-06:00","kind":"remember","topic":" Navegador ","text":"Ahora uso Firefox"}`)

	a := h.recall("--source", "journal", "navegador")
	if got := memoryIDs(a); fmt.Sprint(got) != "[journal:note:n2]" {
		t.Fatalf("memories = %v, want the newer note alone", got)
	}
	m := a.Memories[0]
	if m.Type != "note" || m.Title != "Navegador" || !strings.Contains(m.Excerpt, "Ahora uso Firefox") || m.Private {
		t.Errorf("memory = %+v, want the note with its topic as title and its text", m)
	}
	if len(m.Replaces) != 1 || m.Replaces[0].Title != "navegador" {
		t.Errorf("replaces = %+v, want the older note of the same topic", m.Replaces)
	}

	appendLines(t, notes, `{"v":1,"id":"n3","at":"2026-12-12T14:00:00-06:00","kind":"forget","topic":"NAVEGADOR"}`)
	if got := memoryIDs(h.recall("--source", "journal")); len(got) != 0 {
		t.Errorf("memories = %v after forgetting the topic, want none", got)
	}

	appendLines(t, notes, `{"v":1,"id":"n4","at":"2026-12-12T15:00:00-06:00","kind":"remember","topic":"navegador","text":"Zen otra vez"}`)
	a = h.recall("--source", "journal")
	if got := memoryIDs(a); fmt.Sprint(got) != "[journal:note:n4]" || len(a.Memories[0].Replaces) != 0 {
		t.Errorf("memories = %+v, want the note written after the forgetting, replacing nothing", a.Memories)
	}
}

// exportBrowserNotes sets what the fake engram exports: n work memories of
// project "demo" whose title and text hold navegador, usuario and browser
// several times.
func (h *harness) exportBrowserNotes(n int) {
	h.t.Helper()
	var observations []string
	for i := 1; i <= n; i++ {
		observations = append(observations, fmt.Sprintf(
			`{"id": %d, "sync_id": "obs-%d", "session_id": "s1", "type": "bugfix", `+
				`"title": "Navegador del usuario: browser cache %d", `+
				`"content": "El navegador del usuario (browser) sirvió un bundle viejo. Browser cache del navegador del usuario.", `+
				`"scope": "project", "revision_count": 1, "created_at": "2026-11-01 10:00:00", "updated_at": "2026-11-01 10:00:00"}`,
			i, i, i))
	}
	doc := fmt.Sprintf(`{"version": "0.2.0", "exported_at": "2026-12-12 10:00:00", `+
		`"sessions": [{"id": "s1", "project": "demo"}], "observations": [%s], "prompts": null}`,
		strings.Join(observations, ",\n"))
	if err := os.WriteFile(h.fixture, []byte(doc), 0o600); err != nil {
		h.t.Fatal(err)
	}
}

// The case found live. The note that answers the question is short, so the
// work memories that hold its words many times, and the turns in which the
// question was asked before, came before it and it fell out of the answer.
func TestANoteTheQuestionNamesIsAnsweredFirst(t *testing.T) {
	h := newHarness(t)
	h.exportBrowserNotes(4)
	root := h.journal()
	var asked []string
	for i := 1; i <= 3; i++ {
		at := fmt.Sprintf("2026-12-12T11:%02d:00-06:00", 30+i)
		asked = append(asked,
			fmt.Sprintf(`{"v":1,"id":"q%d-1","at":%q,"kind":"heard","turn":"q%d","text":"¿cuál es mi navegador?"}`, i, at, i),
			fmt.Sprintf(`{"v":1,"id":"q%d-2","at":%q,"kind":"reply","turn":"q%d","text":"No lo tengo anotado."}`, i, at, i))
	}
	appendLines(t, filepath.Join(root, dayFile), asked...)
	notes := filepath.Join(root, "notes.jsonl")
	appendLines(t, notes, `{"v":1,"id":"n1","at":"2026-12-12T11:00:00-06:00","kind":"remember","topic":"navegador","text":"El navegador del usuario es Zen."}`)
	question := []string{"¿cuál", "es", "el", "navegador", "del", "usuario?", "browser"}

	for _, scope := range [][]string{nil, {"--source", "journal"}} {
		a := h.recall(append(append([]string{"--limit", "2"}, scope...), question...)...)
		if len(a.Memories) != 2 || a.Memories[0].ID != "journal:note:n1" {
			t.Errorf("recall %v = %v, want the note first of two", scope, memoryIDs(a))
		}
	}

	// A forgotten note leads nothing.
	appendLines(t, notes, `{"v":1,"id":"n2","at":"2026-12-12T12:00:00-06:00","kind":"forget","topic":"navegador"}`)
	for _, m := range h.recall(append([]string{"--limit", "20"}, question...)...).Memories {
		if m.Type == graph.TypeNote {
			t.Errorf("after the forget the answer still holds the note %+v", m)
		}
	}
}

// The case found live. After "olvida lo de mi navegador" the note was gone,
// but the turns in which it was dictated and answered still held it, and the
// assistant answered from them.
func TestAForgetAlsoRetiresTheEarlierTurnsThatMentionItsTopic(t *testing.T) {
	h := newHarness(t)
	root := h.journal()
	day, notes := filepath.Join(root, dayFile), filepath.Join(root, "notes.jsonl")
	appendLines(t, day, volumeTurn("volume", "2026-12-12T09:00:00-06:00")...)
	appendLines(t, day,
		`{"v":1,"id":"a1","at":"2026-12-12T10:00:00-06:00","kind":"heard","turn":"dictated","text":"recuerda que mi navegador es Zen"}`,
		`{"v":1,"id":"a2","at":"2026-12-12T10:00:02-06:00","kind":"tool","turn":"dictated","name":"remember","args":{"topic":"navegador","text":"El navegador del usuario es Zen."},"status":"ok","text":"Anotado: navegador."}`,
		`{"v":1,"id":"a3","at":"2026-12-12T10:00:03-06:00","kind":"reply","turn":"dictated","text":"Listo, lo anoté."}`,
		`{"v":1,"id":"b1","at":"2026-12-12T10:05:00-06:00","kind":"heard","turn":"answered","text":"¿cuál es mi navegador?"}`,
		`{"v":1,"id":"b2","at":"2026-12-12T10:05:02-06:00","kind":"reply","turn":"answered","text":"Tu navegador es Zen."}`)
	remember := `{"v":1,"id":"n1","at":"2026-12-12T10:00:02-06:00","kind":"remember","topic":"navegador","text":"El navegador del usuario es Zen."}`
	appendLines(t, notes, remember)

	before := []string{"journal:note:n1", "journal:turn:answered", "journal:turn:dictated"}
	if got := memoryIDs(h.recall("--source", "journal", "navegador")); fmt.Sprint(sorted(got)) != fmt.Sprint(before) {
		t.Fatalf("before the forget = %v, want %v", sorted(got), before)
	}

	appendLines(t, day,
		`{"v":1,"id":"c1","at":"2026-12-12T10:10:00-06:00","kind":"heard","turn":"asked","text":"olvida lo de mi navegador"}`,
		`{"v":1,"id":"c2","at":"2026-12-12T10:10:04-06:00","kind":"tool","turn":"asked","name":"forget","args":{"topic":"navegador"},"status":"ok","text":"Olvidado: navegador."}`,
		`{"v":1,"id":"c3","at":"2026-12-12T10:10:05-06:00","kind":"reply","turn":"asked","text":"Listo, ya olvidé lo de tu navegador."}`,
		`{"v":1,"id":"d1","at":"2026-12-12T10:20:00-06:00","kind":"heard","turn":"later","text":"¿cuál es mi navegador?"}`,
		`{"v":1,"id":"d2","at":"2026-12-12T10:20:02-06:00","kind":"reply","turn":"later","text":"No lo tengo anotado."}`)
	appendLines(t, notes, `{"v":1,"id":"n2","at":"2026-12-12T10:10:03-06:00","kind":"forget","topic":"navegador"}`)

	// Asked by its words, and listed by time: only what came after it and what
	// never mentioned it.
	if got := memoryIDs(h.recall("--source", "journal", "navegador")); fmt.Sprint(got) != "[journal:turn:later]" {
		t.Errorf("by the word, after the forget = %v, want the later turn alone", got)
	}
	if got := memoryIDs(h.recall("--limit", "20", "navegador", "Zen", "usuario")); fmt.Sprint(got) != "[journal:turn:later]" {
		t.Errorf("by every word of it, from every source = %v, want the later turn alone", got)
	}
	if got := memoryIDs(h.recall("--source", "journal", "--since", "2026-12-01")); fmt.Sprint(got) != "[journal:turn:later journal:turn:volume]" {
		t.Errorf("listed, after the forget = %v, want the later turn and the one about the volume", got)
	}
	if out := h.mustRun("recall", "--source", "journal", "--since", "2026-12-01"); strings.Contains(out, "Zen") {
		t.Errorf("the listing still holds what was forgotten:\n%s", out)
	}

	// The files keep every line: without the forget line everything answers again.
	if err := os.WriteFile(notes, []byte(remember+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	after := []string{"journal:note:n1", "journal:turn:answered", "journal:turn:asked", "journal:turn:dictated", "journal:turn:later"}
	if got := memoryIDs(h.recall("--source", "journal", "--limit", "20", "navegador")); fmt.Sprint(sorted(got)) != fmt.Sprint(after) {
		t.Errorf("without the forget line = %v, want %v", sorted(got), after)
	}
}

// sorted returns a sorted copy of ids.
func sorted(ids []string) []string {
	out := append([]string{}, ids...)
	sort.Strings(out)
	return out
}

func TestAPrivateTurnIsAnsweredWithItsSafeLineAsTitle(t *testing.T) {
	h := newHarness(t)
	root := h.journal()
	appendLines(t, filepath.Join(root, dayFile),
		`{"v":1,"id":"p1","at":"2026-12-12T11:40:01-06:00","kind":"heard","turn":"t9","text":"corre las pruebas","private":true,"summary":"Frase dictada a una sesión"}`,
		`{"v":1,"id":"p2","at":"2026-12-12T11:40:02-06:00","kind":"sent","turn":"t9","session":"mi-proyecto","text":"corre las pruebas","private":true,"summary":"Mensaje enviado a una sesión"}`)

	a := h.recall("--source", "journal")

	if len(a.Memories) != 1 {
		t.Fatalf("memories = %+v, want the one turn", a.Memories)
	}
	m := a.Memories[0]
	if !m.Private || m.Title != "Frase dictada a una sesión" {
		t.Errorf("memory = %+v, want it private and titled by the safe line of its first private event", m)
	}
	if strings.Contains(m.Title, "corre") || strings.Contains(m.Title, "mi-proyecto") {
		t.Errorf("title = %q holds private text", m.Title)
	}
	if !strings.Contains(m.Excerpt, "sent to mi-proyecto: corre las pruebas") {
		t.Errorf("excerpt = %q, want the private text: it is what recall shows on this machine", m.Excerpt)
	}

	out := h.mustRun("recall", "--no-refresh", "--source", "journal")
	mustMatch(t, out, `\n  action  2026-12-12  Frase dictada a una sesión \(private\)\n`)
	if strings.Contains(out, "#0") {
		t.Errorf("a journal memory printed a number:\n%s", out)
	}
}

// A note written without a cloud model is private: the safe line is its title
// and its topic opens its text, so a question about the topic still finds it.
// Being private changes neither what replaces a note nor what retires it.
func TestAPrivateNoteIsFoundByItsTopicAndReplacedAndForgottenLikeAnyOther(t *testing.T) {
	const safe = "Nota guardada con un cerebro local"
	h := newHarness(t)
	h.export("We use Redis as the queue for jobs.", "2026-11-01 10:00:00")
	notes := filepath.Join(h.journal(), "notes.jsonl")
	appendLines(t, notes,
		`{"v":1,"id":"n0","at":"2026-12-12T11:40:00-06:00","kind":"remember","topic":"wifi","text":"la clave es abc","private":true,"summary":"`+safe+`"}`,
		`{"v":1,"id":"n1","at":"2026-12-12T11:41:00-06:00","kind":"remember","topic":"editor","text":"Uso Neovim"}`,
		`{"v":1,"id":"n2","at":"2026-12-12T11:42:00-06:00","kind":"remember","topic":"Editor","text":"Ahora uso Helix","private":true,"summary":"`+safe+`"}`)

	// The topic of a private note is in no title: it is found in the text.
	a := h.recall("--source", "journal", "wifi")
	if got := memoryIDs(a); fmt.Sprint(got) != "[journal:note:n0]" {
		t.Fatalf("recall wifi: memories = %v, want the private note of that topic", got)
	}
	if m := a.Memories[0]; !m.Private || m.Title != safe || !strings.Contains(m.Excerpt, "wifi: la clave es abc") {
		t.Errorf("recall wifi: memory = %+v, want it private, titled by its safe line, its topic opening its text", m)
	}

	// A private note replaces an open one of its topic.
	for _, question := range []string{"editor", "helix"} {
		a := h.recall("--source", "journal", question)
		if got := memoryIDs(a); fmt.Sprint(got) != "[journal:note:n2]" {
			t.Fatalf("recall %s: memories = %v, want the private note alone", question, got)
		}
		m := a.Memories[0]
		if !m.Private || m.Title != safe || !strings.Contains(m.Excerpt, "Editor: Ahora uso Helix") {
			t.Errorf("recall %s: memory = %+v, want the private note with its text", question, m)
		}
		if len(m.Replaces) != 1 || m.Replaces[0].Title != "editor" {
			t.Errorf("recall %s: replaces = %+v, want the open note of the same topic", question, m.Replaces)
		}
	}
	out := h.mustRun("recall", "--no-refresh", "--source", "journal", "editor")
	mustMatch(t, out, `\n  note  2026-12-12  `+safe+` \(private\)\n    Editor: Ahora uso Helix\n    replaces editor\n`)

	// An open note replaces the private one, and names it by its safe line only.
	appendLines(t, notes, `{"v":1,"id":"n3","at":"2026-12-12T11:43:00-06:00","kind":"remember","topic":"editor","text":"Volví a Neovim"}`)
	a = h.recall("--source", "journal", "editor")
	if got := memoryIDs(a); fmt.Sprint(got) != "[journal:note:n3]" || a.Memories[0].Private {
		t.Fatalf("memories = %+v, want the newest note alone, not private", a.Memories)
	}
	named := false
	for _, r := range a.Memories[0].Replaces {
		named = named || r.Title == safe
		if r.Title != safe && r.Title != "editor" {
			t.Errorf("replaces %q, want only the safe line of the private note and the topic of the open one", r.Title)
		}
	}
	if !named {
		t.Errorf("replaces = %+v, want the private note under its safe line", a.Memories[0].Replaces)
	}
	if raw := h.mustRun("recall", "--no-refresh", "--json", "--source", "journal", "editor"); strings.Contains(raw, "Helix") {
		t.Errorf("the answer holds the text of the private note that was replaced:\n%s", raw)
	}

	// A forget marked private is read without a warning and retires the topic.
	appendLines(t, notes, `{"v":1,"id":"n4","at":"2026-12-12T11:44:00-06:00","kind":"forget","topic":"EDITOR","private":true,"summary":"Tema olvidado con un cerebro local"}`)
	if code, _, stderr := h.run("ingest"); code != 0 || stderr != "" {
		t.Fatalf("ingest exited %d with stderr %q, want no warning for a forget marked private", code, stderr)
	}
	if got := memoryIDs(h.recall("--source", "journal")); fmt.Sprint(got) != "[journal:note:n0]" {
		t.Errorf("memories = %v after forgetting the topic, want only the note of the other topic", got)
	}
}

func TestTheJournalIsReadOnEveryRecallThatMayAnswerFromIt(t *testing.T) {
	h := newHarness(t)
	h.export("We use Redis as the queue for jobs.", "2026-11-01 10:00:00")
	h.mustRun("ingest") // engram is fresh from here on
	root := h.journal()
	day := filepath.Join(root, dayFile)

	appendLines(t, day, volumeTurn("t1", "2026-12-12T11:35:27-06:00")...)
	if got := memoryIDs(h.recall("--source", "journal")); fmt.Sprint(got) != "[journal:turn:t1]" {
		t.Fatalf("memories = %v, want the turn without any ingest", got)
	}

	appendLines(t, day, volumeTurn("t2", "2026-12-12T12:00:00-06:00")...)
	a := h.recall("--since", "2026-12-01T00:00:00Z")
	if got := memoryIDs(a); fmt.Sprint(got) != "[journal:turn:t2 journal:turn:t1]" {
		t.Errorf("memories = %v, want both turns, the newer first, and nothing older than the window", got)
	}

	appendLines(t, day, volumeTurn("t3", "2026-12-12T12:30:00-06:00")...)
	if got := memoryIDs(h.recall("--no-refresh", "--source", "journal")); len(got) != 2 {
		t.Errorf("memories = %v, want the two already stored: --no-refresh reads nothing", got)
	}
}

func TestRecallByTimeKeepsOnlyWhatLiesInTheWindow(t *testing.T) {
	h := newHarness(t)
	root := h.journal()
	appendLines(t, filepath.Join(root, "journal/2026-12-08.jsonl"), volumeTurn("old", "2026-12-08T09:00:00-06:00")...)
	appendLines(t, filepath.Join(root, dayFile), volumeTurn("new", "2026-12-12T11:35:27-06:00")...)

	// The dates are days apart from both turns, so the zone of the machine
	// that runs the test cannot move a turn across them.
	for _, tt := range []struct {
		args []string
		want string
	}{
		{[]string{"--since", "2026-12-10"}, "[journal:turn:new]"},
		{[]string{"--until", "2026-12-10"}, "[journal:turn:old]"},
		{[]string{"--since", "2026-12-12T11:35:27-06:00"}, "[journal:turn:new]"},
		{[]string{"--until", "2026-12-12T11:35:26-06:00"}, "[journal:turn:old]"},
		{[]string{"--since", "2026-12-07", "--until", "2026-12-13"}, "[journal:turn:new journal:turn:old]"},
		{[]string{"--since", "2026-12-09", "--until", "2026-12-11"}, "[]"},
		{[]string{"--since", "2026-12-10", "volumen"}, "[journal:turn:new]"},
	} {
		if got := fmt.Sprint(memoryIDs(h.recall(tt.args...))); got != tt.want {
			t.Errorf("recall %v = %s, want %s", tt.args, got, tt.want)
		}
	}

	a := h.recall("--since", "2026-12-12T11:35:27-06:00", "--source", "journal")
	if want := time.Date(2026, 12, 12, 17, 35, 27, 0, time.UTC); a.Since == nil || !a.Since.Equal(want) || a.Until != nil {
		t.Errorf("since = %v, until = %v; want the window echoed in UTC, open at its end", a.Since, a.Until)
	}
}

func TestRecallUsageErrorsOfTheWindowCreateNothing(t *testing.T) {
	for _, args := range [][]string{
		{"recall", "--since", "soon"},
		{"recall", "--until", "2026-13-40"},
		{"recall", "--since", "2026-12-12", "--until", "2026-12-11"},
		{"recall", "--source", "diary"},
		{"recall", "--since", "", "redis"},
		{"recall", "--until", "", "redis"},
		{"recall", "--source", "", "redis"},
	} {
		h := newHarness(t)
		h.journal()

		code, stdout, stderr := h.run(args...)

		if code != 2 || stdout != "" || !strings.Contains(stderr, args[1]) {
			t.Errorf("mneme %v: exit %d, stdout %q, stderr %q; want a usage error that names the option", args, code, stdout, stderr)
		}
		if _, err := os.Stat(h.env[envDataDir]); !os.IsNotExist(err) {
			t.Errorf("mneme %v created the data directory", args)
		}
	}
}

func TestTheJournalDirectoryComesFromTheEnvironment(t *testing.T) {
	home := t.TempDir()
	chosen, akroa := t.TempDir(), t.TempDir()
	byDefault := filepath.Join(home, ".local", "share", "akroa", "memory")
	inHome := filepath.Join(home, "notes")
	for _, dir := range []string{byDefault, inHome} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	missing := filepath.Join(home, "nowhere")
	// The names os.UserHomeDir reads: the directory must come from the
	// environment the command was given, never from the process.
	t.Setenv("HOME", missing)
	t.Setenv("USERPROFILE", missing)

	for _, tt := range []struct {
		name   string
		env    map[string]string
		dir    string
		active bool
	}{
		{"its own variable comes first", map[string]string{envJournalDir: chosen, envAkroaMemoryDir: akroa, "HOME": home, "USERPROFILE": home}, chosen, true},
		{"then the assistant's variable", map[string]string{envAkroaMemoryDir: akroa, "HOME": home, "USERPROFILE": home}, akroa, true},
		{"then the assistant's default", map[string]string{"HOME": home, "USERPROFILE": home}, byDefault, true},
		{"blank values do not count", map[string]string{envJournalDir: "  ", envAkroaMemoryDir: " ", "HOME": home, "USERPROFILE": home}, byDefault, true},
		{"a tilde is the home, as the assistant reads it", map[string]string{envAkroaMemoryDir: "~/notes", "HOME": home, "USERPROFILE": home}, inHome, true},
		{"a directory that is not there is not active", map[string]string{envJournalDir: missing}, missing, false},
		{"a file is not a journal", map[string]string{envJournalDir: os.Args[0]}, os.Args[0], false},
		{"without a home there is no default", map[string]string{}, "", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir, active := journalDir(func(k string) string { return tt.env[k] })
			if dir != tt.dir || active != tt.active {
				t.Errorf("journalDir() = %q, %v; want %q, %v", dir, active, tt.dir, tt.active)
			}
		})
	}
}

// The owner may delete the whole directory, not only the files in it: what
// the graph kept of the journal must go all the same.
func TestRecallForgetsAJournalWhoseDirectoryWasDeleted(t *testing.T) {
	h := newHarness(t)
	h.export("We use Redis as the queue for jobs.", "2026-11-01 10:00:00")
	root := h.journal()
	appendLines(t, filepath.Join(root, dayFile), volumeTurn("t1", "2026-12-12T11:35:27-06:00")...)
	h.mustRun("ingest")
	if err := os.RemoveAll(root); err != nil {
		t.Fatal(err)
	}

	a := h.recall("volumen")

	if len(a.Memories) != 0 || len(a.Warnings) != 0 {
		t.Errorf("memories = %v, warnings = %v; want nothing of the deleted journal and no warning", memoryIDs(a), a.Warnings)
	}
	if got := memoryIDs(h.recall("--no-refresh", "--source", "journal")); len(got) != 0 {
		t.Errorf("the graph still holds %v of a journal that was deleted", got)
	}
	if got := memoryIDs(h.recall("--no-refresh", "--source", "engram")); fmt.Sprint(got) != "[obs-7]" {
		t.Errorf("engram's memories = %v, want them kept", got)
	}
}

func TestIngestForgetsAJournalWhoseDirectoryWasDeletedAndSaysSo(t *testing.T) {
	h := newHarness(t)
	h.export("We use Redis as the queue for jobs.", "2026-11-01 10:00:00")
	root := h.journal()
	appendLines(t, filepath.Join(root, dayFile), volumeTurn("t1", "2026-12-12T11:35:27-06:00")...)
	h.mustRun("ingest")
	if err := os.RemoveAll(root); err != nil {
		t.Fatal(err)
	}

	code, stdout, stderr := h.run("ingest")

	if code != 0 || stderr != "" {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	mustMatch(t, stdout, `(?s)^engram:\n.*\njournal:\n.*scanned\s+0\n.*retired\s+1\n`)
	mustMatch(t, h.mustRun("stats"), `memories\s+1`)

	// Nothing of the journal is left, so the next run is engram's alone and
	// prints as it did before the journal existed.
	out := h.mustRun("ingest")
	if !strings.HasPrefix(out, "scanned") || strings.Contains(out, "journal:") || strings.Contains(out, "engram:") {
		t.Errorf("stdout = %q, want engram's report alone", out)
	}
}

func TestAJournalDirectoryThatNeverExistedChangesNothing(t *testing.T) {
	h := newHarness(t)
	h.export("We use Redis as the queue for jobs.", "2026-11-01 10:00:00")
	h.env[envJournalDir] = filepath.Join(t.TempDir(), "never-created")

	out := h.mustRun("ingest")
	if !strings.HasPrefix(out, "scanned") || strings.Contains(out, "journal:") {
		t.Errorf("stdout = %q, want engram's report alone", out)
	}
	if a := h.recall("queue"); fmt.Sprint(memoryIDs(a)) != "[obs-7]" || len(a.Warnings) != 0 {
		t.Errorf("memories = %v, warnings = %v; want engram's memory and no warning", memoryIDs(a), a.Warnings)
	}

	// Without a journal, a missing engram is the failure it always was.
	h.env[envEngramBin] = filepath.Join(t.TempDir(), "no-such-engram")
	code, stdout, stderr := h.run("ingest")
	if code != 1 || stdout != "" || !strings.Contains(stderr, "not found") || strings.Contains(stderr, "warning") {
		t.Errorf("exit %d, stdout %q, stderr %q; want the failure of a missing engram", code, stdout, stderr)
	}
}
