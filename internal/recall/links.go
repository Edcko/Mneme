package recall

import (
	"sort"

	"github.com/Edcko/Mneme/v2/internal/graph"
)

// linkRank orders the kinds of link that an answer lists; a kind that is not
// here is never listed (`supersedes` is told through Replaces).
var linkRank = map[graph.LinkKind]int{
	graph.LinkConflicts:  0,
	graph.LinkRelated:    1,
	graph.LinkCompatible: 2,
	graph.LinkScoped:     3,
}

// otherEnd returns the memory at the end of l that is not id.
func otherEnd(l graph.Link, id string) string {
	if l.Source == id {
		return l.Target
	}
	return l.Source
}

// sortLinks puts links in listing order: by kind, then highest confidence,
// then most recently judged, then lower id.
func sortLinks(links []graph.Link) {
	sort.SliceStable(links, func(i, j int) bool {
		a, b := links[i], links[j]
		switch {
		case linkRank[a.Kind] != linkRank[b.Kind]:
			return linkRank[a.Kind] < linkRank[b.Kind]
		case a.Confidence != b.Confidence:
			return a.Confidence > b.Confidence
		case !a.JudgedAt.Equal(b.JudgedAt):
			return a.JudgedAt.After(b.JudgedAt)
		}
		return a.ID < b.ID
	})
}

// linksOfMemory lists the links of memory id that an answer shows: kinds
// that are listed, whose other end is in titles (the stored memories), in
// listing order, at most MaxLinks.
func linksOfMemory(id string, all []graph.Link, titles map[string]graph.MemoryRef) []Link {
	var mine []graph.Link
	for _, l := range all {
		if _, listed := linkRank[l.Kind]; !listed || (l.Source != id && l.Target != id) || l.Source == l.Target {
			continue
		}
		if _, stored := titles[otherEnd(l, id)]; stored {
			mine = append(mine, l)
		}
	}
	sortLinks(mine)

	var out []Link
	for _, l := range mine {
		other := titles[otherEnd(l, id)]
		out = append(out, Link{
			Kind: l.Kind, Ref: other.Ref, Title: other.Title,
			Confidence: l.Confidence, Reason: l.Reason,
		})
		if len(out) == MaxLinks {
			break
		}
	}
	return out
}
