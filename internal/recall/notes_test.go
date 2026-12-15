package recall

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/Edcko/Mneme/v2/internal/graph"
)

// note is a current note of the journal about topic.
func note(id, topic, text string) graph.Document {
	d := doc(id, 0, topic, text, time.Hour)
	d.Type, d.Source = graph.TypeNote, graph.SourceJournal
	return d
}

// privateNote is a private note about topic: a safe line as its title and the
// topic at the beginning of its text.
func privateNote(id, topic, text string) graph.Document {
	d := note(id, "Nota guardada con un cerebro local", graph.PrivateNoteContent(topic, text))
	d.Private = true
	return d
}

// workNotes stores n memories of engram, w1 to wn, as the matches of every
// search, best match first, and returns their ids.
func workNotes(s *fakeStore, n int) []string {
	var out []string
	for i := 1; i <= n; i++ {
		d := doc(fmt.Sprintf("w%d", i), int64(i), "Browser cache", "The browser of the user kept a stale bundle.", time.Duration(i)*time.Hour)
		s.add(d)
		s.search = append(s.search, d)
		out = append(out, d.ID)
	}
	return out
}

// noteQueries returns the queries that were narrowed to notes.
func noteQueries(s *fakeStore) []DocumentQuery {
	var out []DocumentQuery
	for _, q := range s.queries {
		if q.Type != "" {
			out = append(out, q)
		}
	}
	return out
}

// The case found live: the note is short, so longer memories that hold the
// same words came before it and it fell out of the answer.
func TestANoteTheQuestionNamesLeadsTheAnswer(t *testing.T) {
	s := newStore()
	work := workNotes(s, 6)
	n := note("n1", "navegador", "El navegador del usuario es Zen.")
	s.add(n)
	s.notes = []graph.Document{n}

	a := mustRecall(t, newService(t, s, nil), Request{Question: "¿Cuál es el navegador del usuario? browser"})

	if got, want := ids(a.Memories), append([]string{"n1"}, work[:4]...); !reflect.DeepEqual(got, want) {
		t.Errorf("memories = %v, want %v: the note, then the best matches", got, want)
	}
	want := DocumentQuery{
		Prefixes: []string{"navegador", "usuario", "browser"}, Limit: noteCandidates,
		Source: graph.SourceJournal, Type: graph.TypeNote,
	}
	if got := noteQueries(s); len(got) != 1 || !reflect.DeepEqual(got[0], want) {
		t.Errorf("queries for notes = %+v, want [%+v]", got, want)
	}
}

func TestALeadingNoteIsAnsweredOnce(t *testing.T) {
	s := newStore()
	work := workNotes(s, 3)
	n := note("n1", "navegador", "Zen.")
	s.add(n)
	s.search = append(s.search, n) // a match of the whole search too, after the others
	s.notes = []graph.Document{n}

	a := mustRecall(t, newService(t, s, nil), Request{Question: "navegador"})

	if got, want := ids(a.Memories), append([]string{"n1"}, work...); !reflect.DeepEqual(got, want) {
		t.Errorf("memories = %v, want %v", got, want)
	}
}

func TestANoteLeadsOnlyWhenTheQuestionNamesItsTopic(t *testing.T) {
	s := newStore()
	work := workNotes(s, 2)
	// Its text holds the word; its topic does not.
	n := note("n1", "preferencias", "El navegador del usuario es Zen.")
	s.add(n)
	s.search = append(s.search, n)
	s.notes = []graph.Document{n}

	a := mustRecall(t, newService(t, s, nil), Request{Question: "navegador del usuario"})

	if got, want := ids(a.Memories), append(work, "n1"); !reflect.DeepEqual(got, want) {
		t.Errorf("memories = %v, want %v: the note where its match put it", got, want)
	}
}

func TestAPrivateNoteLeadsByTheTopicThatOpensItsText(t *testing.T) {
	tests := []struct {
		name     string
		question string
		want     []string
	}{
		{"the question names its topic", "navegador", []string{"n1", "w1", "w2"}},
		{"the question holds words of the safe line only", "nota local", []string{"w1", "w2"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newStore()
			workNotes(s, 2)
			named := privateNote("n1", "navegador", "Zen")
			// The word is in its text; its topic is another.
			other := privateNote("n2", "perro", "duerme junto al navegador")
			s.add(named, other)
			s.notes = []graph.Document{other, named}

			a := mustRecall(t, newService(t, s, nil), Request{Question: tt.question})

			if got := ids(a.Memories); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("memories = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestNotesLeadAtMostHalfOfTheAnswer(t *testing.T) {
	tests := []struct {
		limit int
		want  []string
	}{
		{5, []string{"n1", "n2", "n3", "w1", "w2"}},
		{4, []string{"n1", "n2", "w1", "w2"}},
		{2, []string{"n1", "w1"}},
		{1, []string{"n1"}},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("limit %d", tt.limit), func(t *testing.T) {
			s := newStore()
			workNotes(s, 6)
			for i := 1; i <= 4; i++ {
				n := note(fmt.Sprintf("n%d", i), "servidor", fmt.Sprintf("El servidor %d.", i))
				s.add(n)
				s.notes = append(s.notes, n)
			}

			a := mustRecall(t, newService(t, s, nil), Request{Question: "servidor", Limit: tt.limit})

			if got := ids(a.Memories); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("memories = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestAReplacedNoteLeadsAsTheNoteThatReplacedIt(t *testing.T) {
	s := newStore()
	work := workNotes(s, 2)
	old := note("n1", "navegador", "Firefox.")
	old.SupersededBy = "n2"
	current := note("n2", "navegador", "Zen.")
	s.add(old, current)
	s.notes = []graph.Document{old, current}

	a := mustRecall(t, newService(t, s, nil), Request{Question: "navegador"})

	if got, want := ids(a.Memories), append([]string{"n2"}, work...); !reflect.DeepEqual(got, want) {
		t.Fatalf("memories = %v, want %v", got, want)
	}
	if r := a.Memories[0].Replaces; len(r) != 1 || r[0].Title != "navegador" {
		t.Errorf("replaces = %+v, want the note it replaced", r)
	}
}

func TestNotesAreAskedForOnlyWhereTheJournalCanAnswer(t *testing.T) {
	since := t0.Add(-2 * time.Hour)
	tests := []struct {
		name string
		req  Request
		want int
	}{
		{"a question", Request{Question: "navegador"}, 1},
		{"a question to the journal", Request{Question: "navegador", Source: graph.SourceJournal}, 1},
		{"a question to engram", Request{Question: "navegador", Source: graph.SourceEngram}, 0},
		{"a question about one project", Request{Question: "navegador", Project: "p"}, 0},
		{"a listing", Request{Since: since}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := newStore()
			mustRecall(t, newService(t, s, nil), tt.req)
			if got := noteQueries(s); len(got) != tt.want {
				t.Errorf("queries for notes = %+v, want %d", got, tt.want)
			}
		})
	}
}

func TestTheNotesAreAskedForInsideTheWindow(t *testing.T) {
	since, until := t0.Add(-2*time.Hour), t0.Add(-time.Hour)
	s := newStore()
	mustRecall(t, newService(t, s, nil), Request{Question: "navegador", Since: since, Until: until})
	got := noteQueries(s)
	if len(got) != 1 || !got[0].Since.Equal(since) || !got[0].Until.Equal(until) {
		t.Errorf("queries for notes = %+v, want one inside the window", got)
	}
}
