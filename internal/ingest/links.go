package ingest

import (
	"sort"

	"github.com/Edcko/Mneme/v2/internal/graph"
)

// reconcile applies the links of a snapshot to its memories. It returns the
// memories with the replaced ones marked, and the links worth keeping, ordered
// by ID.
//
// A link is kept when a judge settled it, its kind is one the graph keeps, it
// has an identity, its two ends differ and both are memories of the snapshot
// that the source did not delete. It belongs to the project its two memories
// share, and to none when they live in different projects.
//
// A kept supersedes link marks its target as replaced by its source, unless
// the source already says who replaced that memory. When several memories
// replace the same one the latest judgment wins, and among judgments of the
// same instant the link whose ID sorts first. Memories that replace each other
// in a loop replace nobody, because none of them is the current one.
//
// outside holds supersedes links that the snapshot cannot hold, from memories
// that are not part of it: they mark their targets in the same way, and they
// are not among the links returned. A loop that passes through such a memory
// goes unseen: only a snapshot of every project shows it.
func reconcile(s Snapshot, outside []graph.Link) ([]Memory, []graph.Link) {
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
		target, hasTarget := position[l.Target]
		if !hasSource || !hasTarget {
			continue
		}
		project := ""
		if p := s.Memories[source].Project; p == s.Memories[target].Project {
			project = p
		}
		kept[l.ID] = graph.Link{
			ID: l.ID, Kind: kind, Source: l.Source, Target: l.Target,
			Project:    project,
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
	consider := func(l graph.Link) {
		target, ok := position[l.Target]
		if l.Kind != graph.LinkSupersedes || !ok || s.Memories[target].SupersededBy != "" {
			return
		}
		if current, ok := replacement[l.Target]; !ok || prevails(l, current) {
			replacement[l.Target] = l
		}
	}
	for _, l := range links {
		consider(l)
	}
	for _, l := range outside {
		// The snapshot's own links speak for the memories it holds.
		if _, inside := position[l.Source]; !inside {
			consider(l)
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

// prevails reports whether l, rather than current, says who replaced the
// memory both point at. The order does not depend on which link is seen first,
// so a run of one project and a run of every project agree.
func prevails(l, current graph.Link) bool {
	if !l.JudgedAt.Equal(current.JudgedAt) {
		return l.JudgedAt.After(current.JudgedAt)
	}
	return l.ID < current.ID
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
