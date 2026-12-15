// Package journal reads the journal files the assistant Akroa writes: daily
// files of events, grouped into one memory per turn, and a file of notes, one
// memory per note. It only ever reads, so it can never change the journal.
package journal

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Edcko/Mneme/v2/internal/graph"
	"github.com/Edcko/Mneme/v2/internal/ingest"
	"github.com/Edcko/Mneme/v2/internal/recall"
)

var _ ingest.Source = (*Source)(nil)

const (
	// maxLine is the longest line read. The writer caps a line at 65,536
	// bytes, so a longer one was not written by it; it is skipped, not read
	// into memory.
	maxLine = 1 << 20
	// titleLimit is the longest title, in characters.
	titleLimit = 120
	// privateTurnTitle and privateNoteTitle are the titles of a private memory
	// whose events carry no safe line: private fails closed.
	privateTurnTitle = "private turn"
	privateNoteTitle = "private note"

	notesFile  = "notes.jsonl"
	journalDir = "journal"
)

// Options configures a Source.
type Options struct {
	// Dir is the root that holds the directory journal/ and the file
	// notes.jsonl. A root that does not exist holds no memories.
	Dir string
}

// Source reads the journal.
type Source struct{ dir string }

// New returns a Source over o.Dir.
func New(o Options) *Source { return &Source{dir: o.Dir} }

// event is one valid line of a journal or notes file.
type event struct {
	id, kind, turn  string
	at              time.Time
	text, summary   string
	name, status    string
	session         string
	decision, topic string
	args            map[string]any
	private         bool
}

// turn is the events that share a turn id, in the order they were read.
type turn struct {
	id     string
	events []event
}

// Snapshot returns the memories of the journal. A journal memory has no
// project, so a project asks for nothing. A file that cannot be read fails the
// whole snapshot: a memory must never look removed because a file could not be
// read. A line that cannot be read is a warning that names the file and the
// line and never holds a word of the record, because the records are private.
func (s *Source) Snapshot(ctx context.Context, project string) (ingest.Snapshot, error) {
	if project != "" || s.dir == "" {
		return ingest.Snapshot{}, nil
	}
	files, err := s.files()
	if err != nil {
		return ingest.Snapshot{}, err
	}

	var (
		snap    ingest.Snapshot
		turns   []*turn
		byTurn  = map[string]*turn{}
		notes   []event
		isNotes bool
	)
	for _, rel := range files {
		if err := ctx.Err(); err != nil {
			return ingest.Snapshot{}, err
		}
		isNotes = rel == notesFile
		err := s.readFile(rel, func(n int, line []byte, tooLong bool) {
			warn := func(reason string) {
				snap.Warnings = append(snap.Warnings, fmt.Sprintf("%s:%d: %s", rel, n, reason))
			}
			if tooLong {
				warn("line longer than 1 MiB")
				return
			}
			ev, reason := parseEvent(line, isNotes)
			if reason != "" {
				warn(reason)
				return
			}
			if isNotes {
				notes = append(notes, ev)
				return
			}
			t := byTurn[ev.turn]
			if t == nil {
				t = &turn{id: ev.turn}
				byTurn[ev.turn] = t
				turns = append(turns, t)
			}
			t.events = append(t.events, ev)
		})
		if err != nil {
			return ingest.Snapshot{}, err
		}
	}

	asked := forgets(notes)
	for _, t := range turns {
		m := turnMemory(t)
		m.Deleted = forgotten(t, asked)
		snap.Memories = append(snap.Memories, m)
	}
	snap.Memories = append(snap.Memories, noteMemories(notes)...)
	return snap, nil
}

// files lists the files to read, relative to the root with forward slashes:
// the daily files in name order, then the notes.
func (s *Source) files() ([]string, error) {
	var out []string
	entries, err := os.ReadDir(filepath.Join(s.dir, journalDir))
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return nil, fmt.Errorf("read journal directory: %w", err)
	default:
		// os.ReadDir sorts by name.
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".jsonl") {
				out = append(out, journalDir+"/"+e.Name())
			}
		}
	}
	if _, err := os.Stat(filepath.Join(s.dir, notesFile)); err == nil {
		out = append(out, notesFile)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("read %s: %w", notesFile, err)
	}
	return out, nil
}

// readFile calls fn for every complete line of the file, with its number. A
// line longer than maxLine is reported as tooLong with no content.
func (s *Source) readFile(rel string, fn func(n int, line []byte, tooLong bool)) error {
	f, err := os.Open(filepath.Join(s.dir, filepath.FromSlash(rel)))
	if err != nil {
		return fmt.Errorf("read %s: %w", rel, err)
	}
	defer f.Close()

	r := bufio.NewReaderSize(f, 64<<10)
	var (
		buf  []byte
		over bool
		n    int
	)
	for {
		chunk, err := r.ReadSlice('\n')
		if !over {
			buf = append(buf, chunk...)
			if len(buf) > maxLine+1 {
				over, buf = true, nil
			}
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if err == io.EOF {
			// What is left has no line break: the writer may be in the middle
			// of an append, so it is not a line yet.
			return nil
		}
		if err != nil {
			return fmt.Errorf("read %s: %w", rel, err)
		}
		n++
		if over {
			fn(n, nil, true)
		} else {
			fn(n, bytes.TrimSuffix(buf, []byte("\n")), false)
		}
		buf, over = buf[:0], false
	}
}

// parseEvent reads one line. It returns a reason, which never quotes the
// record, when the line is not a valid event of the file it was found in.
func parseEvent(line []byte, inNotes bool) (event, string) {
	dec := json.NewDecoder(bytes.NewReader(line))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return event{}, "not a JSON object"
	}
	if _, err := dec.Token(); err != io.EOF {
		return event{}, "not a JSON object"
	}
	obj, ok := v.(map[string]any)
	if !ok {
		return event{}, "not a JSON object"
	}

	f := fields{obj: obj}
	if ver, present := obj["v"]; !present {
		return event{}, "missing field v"
	} else if n, isNum := ver.(json.Number); !isNum || n.String() != "1" {
		return event{}, "unsupported format version"
	}
	var ev event
	ev.id = f.str("id", false)
	atText := f.str("at", false)
	ev.kind = f.str("kind", false)
	if f.reason != "" {
		return event{}, f.reason
	}
	at, err := time.Parse(time.RFC3339, atText)
	if err != nil {
		return event{}, "at is not RFC 3339"
	}
	ev.at = at.UTC()

	switch ev.kind {
	case "heard", "tool", "reply", "sent", "permission":
		if inNotes {
			return event{}, "journal kind in a notes file"
		}
		ev.turn = f.str("turn", false)
	case "remember", "forget":
		if !inNotes {
			return event{}, "notes kind in a journal file"
		}
	default:
		return event{}, "unknown kind"
	}

	// What identifies an event must hold something: its id, its turn, its
	// topic. Any other string may be empty: a session without a name is still
	// a session a phrase was sent to, and the event stays in its turn.
	switch ev.kind {
	case "heard", "reply":
		ev.text = f.str("text", true)
	case "tool":
		ev.name = f.str("name", true)
		ev.status = f.str("status", true)
		ev.text = f.str("text", true)
		ev.args = f.object("args")
	case "sent":
		ev.session = f.str("session", true)
		ev.text = f.str("text", true)
	case "permission":
		ev.session = f.str("session", true)
		ev.decision = f.str("decision", true)
		ev.text = f.str("text", true)
	case "remember":
		ev.topic = f.topic()
		ev.text = f.str("text", true)
	case "forget":
		ev.topic = f.topic()
	}
	ev.private = f.boolean("private")
	ev.summary = f.optionalStr("summary")
	if f.reason != "" {
		return event{}, f.reason
	}
	return ev, ""
}

// fields reads typed members of one record and keeps the first problem.
type fields struct {
	obj    map[string]any
	reason string
}

func (f *fields) fail(reason string) {
	if f.reason == "" {
		f.reason = reason
	}
}

// str returns a string member; it must be there, and non-empty unless
// mayBeEmpty.
func (f *fields) str(key string, mayBeEmpty bool) string {
	v, present := f.obj[key]
	if !present {
		f.fail("missing field " + key)
		return ""
	}
	s, ok := v.(string)
	if !ok {
		f.fail("field " + key + " has the wrong type")
		return ""
	}
	if s == "" && !mayBeEmpty {
		f.fail("empty field " + key)
	}
	return s
}

// topic returns the topic, which must not be blank.
func (f *fields) topic() string {
	s := f.str("topic", true)
	if f.reason == "" && strings.TrimSpace(s) == "" {
		f.fail("empty field topic")
	}
	return s
}

// optionalStr returns a string member that may be absent.
func (f *fields) optionalStr(key string) string {
	if _, present := f.obj[key]; !present {
		return ""
	}
	return f.str(key, true)
}

// boolean returns a boolean member that may be absent.
func (f *fields) boolean(key string) bool {
	v, present := f.obj[key]
	if !present {
		return false
	}
	b, ok := v.(bool)
	if !ok {
		f.fail("field " + key + " has the wrong type")
	}
	return b
}

// object returns an object member that may be absent.
func (f *fields) object(key string) map[string]any {
	v, present := f.obj[key]
	if !present {
		return nil
	}
	m, ok := v.(map[string]any)
	if !ok {
		f.fail("field " + key + " has the wrong type")
	}
	return m
}

// forgetting is one request to forget a topic.
type forgetting struct {
	topic recall.Topic
	at    time.Time
}

// forgets lists the requests to forget that can retire a turn: the ones whose
// topic has a term to look for.
func forgets(notes []event) []forgetting {
	var out []forgetting
	for _, ev := range notes {
		if ev.kind != "forget" {
			continue
		}
		if topic := recall.NewTopic(ev.topic); !topic.Empty() {
			out = append(out, forgetting{topic: topic, at: ev.at})
		}
	}
	return out
}

// forgotten reports whether a request to forget retires the turn: the turn
// began at or before the time of the request and mentions its topic. The turn
// that asks to forget is one of them. Times carry whole seconds, so a turn
// that began in the second of the request counts as earlier.
func forgotten(t *turn, asked []forgetting) bool {
	began := t.events[0].at
	var words []string
	read := false
	for _, f := range asked {
		if began.After(f.at) {
			continue
		}
		if !read {
			words, read = recall.Words(said(t)), true
		}
		if f.topic.MentionedIn(words) {
			return true
		}
	}
	return false
}

// said returns what a turn can mention a topic with: what was heard, said,
// sent, asked for and returned, and the values its tools ran with. What the
// journal adds around them is left out: its labels, the names of tools and of
// their arguments, the names of sessions and the safe line of a private
// event.
func said(t *turn) string {
	var b strings.Builder
	for _, ev := range t.events {
		b.WriteString(ev.text)
		b.WriteByte('\n')
		writeValues(&b, ev.args)
	}
	return b.String()
}

// writeValues writes the values v holds at any depth, one per line, without
// the names they are filed under.
func writeValues(b *strings.Builder, v any) {
	switch v := v.(type) {
	case map[string]any:
		for _, inner := range v {
			writeValues(b, inner)
		}
	case []any:
		for _, inner := range v {
			writeValues(b, inner)
		}
	case string:
		b.WriteString(v)
		b.WriteByte('\n')
	case json.Number: // how a line is decoded: a number keeps the digits it was written with
		b.WriteString(v.String())
		b.WriteByte('\n')
	case bool:
		b.WriteString(strconv.FormatBool(v))
		b.WriteByte('\n')
	}
}

// turnMemory renders one turn as one memory of type action.
func turnMemory(t *turn) ingest.Memory {
	m := ingest.Memory{
		ID:        "journal:turn:" + t.id,
		Type:      "action",
		UpdatedAt: t.events[len(t.events)-1].at,
	}
	var lines []string
	for _, ev := range t.events {
		lines = append(lines, eventLine(ev))
	}
	m.Content = strings.Join(lines, "\n")

	// The title is the first heard phrase; without one, the first event says
	// what the turn was.
	m.Title = turnTitle(t.events)
	for _, ev := range t.events {
		if ev.private {
			m.Private = true
			m.Title = cut(oneLine(ev.summary))
			if ev.summary == "" {
				m.Title = privateTurnTitle
			}
			break
		}
	}
	return m
}

func turnTitle(events []event) string {
	for _, ev := range events {
		if ev.kind == "heard" {
			return cut(oneLine(ev.text))
		}
	}
	first := events[0]
	switch first.kind {
	case "tool":
		return cut(oneLine("tool " + first.name))
	case "permission":
		return cut(oneLine("permission " + first.decision))
	}
	return cut(oneLine(first.text))
}

// eventLine renders one event as one line.
func eventLine(ev event) string {
	text := oneLine(ev.text)
	switch ev.kind {
	case "heard":
		return "heard: " + text
	case "tool":
		return "tool " + oneLine(ev.name) + " " + argsJSON(ev.args) + " -> " + oneLine(ev.status) + ": " + text
	case "reply":
		return "reply: " + text
	case "sent":
		return "sent to " + oneLine(ev.session) + ": " + text
	default: // permission
		return "permission " + oneLine(ev.decision) + " for " + oneLine(ev.session) + ": " + text
	}
}

// argsJSON prints args as compact JSON. encoding/json writes the keys of a
// map in sorted order, so the same args always print the same.
func argsJSON(args map[string]any) string {
	if args == nil {
		return "{}"
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(args); err != nil {
		return "{}"
	}
	return strings.TrimSuffix(b.String(), "\n")
}

var lineBreaks = strings.NewReplacer("\r\n", " ", "\n", " ", "\r", " ")

// oneLine turns every line break of s into a space, so that one event stays
// one line.
func oneLine(s string) string { return lineBreaks.Replace(s) }

// cut keeps the first titleLimit characters of s.
func cut(s string) string {
	r := []rune(s)
	if len(r) <= titleLimit {
		return s
	}
	return string(r[:titleLimit])
}

// noteMemories turns the events of notes.jsonl into memories. A remember is
// superseded by the next remember of its topic; a forget retires every note of
// its topic written before it, and a remember after it starts anew.
func noteMemories(events []event) []ingest.Memory {
	var memories []ingest.Memory
	// current is the index in memories of the note a new remember of the topic
	// supersedes; all lists every note of the topic so far.
	current := map[string]int{}
	all := map[string][]int{}
	for _, ev := range events {
		key := foldTopic(ev.topic)
		switch ev.kind {
		case "remember":
			m := ingest.Memory{
				ID:        "journal:note:" + ev.id,
				Type:      graph.TypeNote,
				Title:     cut(oneLine(strings.TrimSpace(ev.topic))),
				Content:   ev.text,
				UpdatedAt: ev.at,
				Private:   ev.private,
			}
			if ev.private {
				// The safe line takes the title's place, so the topic opens the
				// text: a private note is still found by its topic.
				m.Content = graph.PrivateNoteContent(m.Title, ev.text)
				m.Title = cut(oneLine(ev.summary))
				if ev.summary == "" {
					m.Title = privateNoteTitle
				}
			}
			if i, ok := current[key]; ok {
				memories[i].SupersededBy = m.ID
				memories[i].SupersededAt = ev.at
			}
			memories = append(memories, m)
			current[key] = len(memories) - 1
			all[key] = append(all[key], len(memories)-1)
		case "forget":
			for _, i := range all[key] {
				memories[i].Deleted = true
			}
			delete(current, key)
		}
	}
	return memories
}

// accents mirrors the table of internal/recall/terms.go: the accented letters
// of Spanish and the usual Latin alphabets, each mapped to its plain letter.
var accents = map[rune]rune{
	'á': 'a', 'à': 'a', 'â': 'a', 'ä': 'a', 'ã': 'a', 'å': 'a',
	'é': 'e', 'è': 'e', 'ê': 'e', 'ë': 'e',
	'í': 'i', 'ì': 'i', 'î': 'i', 'ï': 'i',
	'ó': 'o', 'ò': 'o', 'ô': 'o', 'ö': 'o', 'õ': 'o',
	'ú': 'u', 'ù': 'u', 'û': 'u', 'ü': 'u',
	'ñ': 'n', 'ç': 'c', 'ý': 'y', 'ÿ': 'y',
}

// foldTopic is the rule that makes two topics the same: surrounding space
// removed, lower-case, accents removed. It mirrors the folding of the recall
// package (internal/recall/terms.go), which is private there; an adapter does
// not import the use case that consumes it.
func foldTopic(s string) string {
	r := []rune(strings.TrimSpace(s))
	for i, c := range r {
		c = unicode.ToLower(c)
		if plain, ok := accents[c]; ok {
			c = plain
		}
		r[i] = c
	}
	return string(r)
}
