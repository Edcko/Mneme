package recall

import (
	"reflect"
	"testing"
	"time"

	"github.com/Edcko/Mneme/v2/internal/graph"
)

func TestLinksOfMemory(t *testing.T) {
	titles := map[string]graph.MemoryRef{
		"b": {ID: "b", Ref: 2, Title: "B"}, "c": {ID: "c", Ref: 3, Title: "C"},
		"d": {ID: "d", Ref: 4, Title: "D"}, "e": {ID: "e", Ref: 5, Title: "E"},
		"f": {ID: "f", Ref: 6, Title: "F"}, "a": {ID: "a", Ref: 1, Title: "A"},
	}
	link := func(id string, kind graph.LinkKind, other string, conf float64, judged int) graph.Link {
		return graph.Link{ID: id, Kind: kind, Source: "a", Target: other, Confidence: conf, JudgedAt: t0.Add(time.Duration(judged) * time.Hour)}
	}
	reverse := link("l9", graph.LinkRelated, "b", 0.5, 0)
	reverse.Source, reverse.Target = "b", "a"

	tests := []struct {
		name  string
		links []graph.Link
		want  []string // titles in order
	}{
		{"kind order", []graph.Link{
			link("1", graph.LinkScoped, "b", 0.9, 0), link("2", graph.LinkCompatible, "c", 0.9, 0),
			link("3", graph.LinkRelated, "d", 0.9, 0),
		}, []string{"D", "C", "B"}},
		{"conflicts first", []graph.Link{
			link("1", graph.LinkRelated, "b", 1, 0), link("2", graph.LinkConflicts, "c", 0.1, 0),
		}, []string{"C", "B"}},
		{"confidence then recency then id", []graph.Link{
			link("3", graph.LinkRelated, "b", 0.8, 5), link("2", graph.LinkRelated, "c", 0.9, 0),
			link("1", graph.LinkRelated, "d", 0.8, 5), link("4", graph.LinkRelated, "e", 0.8, 9),
		}, []string{"C", "E", "D"}},
		{"supersedes is not listed", []graph.Link{
			link("1", graph.LinkSupersedes, "b", 1, 0), link("2", graph.LinkRelated, "c", 0.2, 0),
		}, []string{"C"}},
		{"unstored other end skipped", []graph.Link{
			link("1", graph.LinkRelated, "ghost", 1, 0), link("2", graph.LinkRelated, "b", 0.2, 0),
		}, []string{"B"}},
		{"either end", []graph.Link{reverse}, []string{"B"}},
		{"capped at three", []graph.Link{
			link("1", graph.LinkRelated, "b", 0.9, 0), link("2", graph.LinkRelated, "c", 0.8, 0),
			link("3", graph.LinkRelated, "d", 0.7, 0), link("4", graph.LinkRelated, "e", 0.6, 0),
		}, []string{"B", "C", "D"}},
		{"others' links ignored", []graph.Link{{ID: "x", Kind: graph.LinkRelated, Source: "b", Target: "c"}}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []string
			for _, l := range linksOfMemory("a", tt.links, titles) {
				got = append(got, l.Title)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("titles = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestLinksOfMemoryFields(t *testing.T) {
	titles := map[string]graph.MemoryRef{"b": {ID: "b", Ref: 22, Title: "B"}}
	got := linksOfMemory("a", []graph.Link{{ID: "1", Kind: graph.LinkConflicts, Source: "a", Target: "b", Confidence: 0.7, Reason: "why"}}, titles)
	want := []Link{{Kind: graph.LinkConflicts, Ref: 22, Title: "B", Confidence: 0.7, Reason: "why"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("links = %+v, want %+v", got, want)
	}
}
