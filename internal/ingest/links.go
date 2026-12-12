package ingest

import (
	"sort"

	"github.com/Edcko/Mneme/internal/graph"
)

// reconcile applies the links of a snapshot to its memories. It returns the
// memories with the replaced ones marked, and the links worth keeping, ordered
// by ID.
//
// A link is kept when a judge settled it, its kind is one the graph keeps, it
// has an identity, its two ends differ and both are memories of the snapshot
// that the source did not delete.
//
// A kept supersedes link marks its target as replaced by its source, unless
// the source already says who replaced that memory. When several memories
// replace the same one the latest judgment wins. Memories that replace each
// other in a loop replace nobody, because none of them is the current one.
func reconcile(s Snapshot) ([]Memory, []graph.Link) {
	position := make(map[string]int, len(s.Memories))
	for i, m := range s.Memories {
		if m.ID != "" && !m.Deleted {
			position[m.ID] = i
		}
	}

	kept := map[string]graph.Link{}
	for _, l := range s.Links {
		kind := graph.LinkKind(l.Kind)
		if l.ID == "" || l.Status != StatusJudged || !kind.Valid() || l.Source == l.Target {
			continue
		}
		source, hasSource := position[l.Source]
		_, hasTarget := position[l.Target]
		if !hasSource || !hasTarget {
			continue
		}
		kept[l.ID] = graph.Link{
			ID: l.ID, Kind: kind, Source: l.Source, Target: l.Target,
			Project:    s.Memories[source].Project,
			Confidence: l.Confidence, Reason: l.Reason, JudgedAt: l.UpdatedAt,
		}
	}
	links := make([]graph.Link, 0, len(kept))
	for _, l := range kept {
		links = append(links, l)
	}
	sort.Slice(links, func(i, j int) bool { return links[i].ID < links[j].ID })

	// replacement holds, for each replaced memory, the link that says so.
	replacement := map[string]graph.Link{}
	for _, l := range links {
		if l.Kind != graph.LinkSupersedes || s.Memories[position[l.Target]].SupersededBy != "" {
			continue
		}
		if current, ok := replacement[l.Target]; !ok || l.JudgedAt.After(current.JudgedAt) {
			replacement[l.Target] = l
		}
	}
	var looping []string
	for id := range replacement {
		if inLoop(replacement, id) {
			looping = append(looping, id)
		}
	}
	for _, id := range looping {
		delete(replacement, id)
	}

	mems := make([]Memory, len(s.Memories))
	copy(mems, s.Memories)
	for id, l := range replacement {
		m := &mems[position[id]]
		m.SupersededBy = l.Source
		m.SupersededAt = l.JudgedAt
	}
	return mems, links
}

// inLoop reports whether following the replacements from id leads back to it.
func inLoop(replacement map[string]graph.Link, id string) bool {
	current := id
	// A walk longer than the map has entered a loop that id is not part of.
	for range replacement {
		next, ok := replacement[current]
		if !ok {
			return false
		}
		current = next.Source
		if current == id {
			return true
		}
	}
	return false
}
