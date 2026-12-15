package mcp

import (
	"fmt"
	"strings"
	"time"

	"github.com/Edcko/Mneme/v2/internal/graph"
	"github.com/Edcko/Mneme/v2/internal/query"
)

const dateLayout = "2006-01-02"

func entityLine(e graph.Entity) string {
	project := e.Project
	if project == "" {
		project = "no project"
	}
	return fmt.Sprintf("#%d %s (%s, %s, %s)", e.ID, e.Name, e.Type, project, mentionCount(e.Mentions))
}

func relationLine(r graph.Relation) string {
	line := fmt.Sprintf("%s -[%s]-> %s", r.SourceName, r.Predicate, r.TargetName)
	if r.InvalidAt != nil {
		line += fmt.Sprintf(" (valid %s to %s)", r.ValidFrom.UTC().Format(dateLayout), r.InvalidAt.UTC().Format(dateLayout))
	}
	return line
}

func evidenceLine(m graph.MemoryRef) string {
	return fmt.Sprintf("engram #%d %q", m.Ref, m.Title)
}

func formatSearch(entities []graph.Entity) string {
	if len(entities) == 0 {
		return "No entities found."
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d entities:", len(entities))
	for _, e := range entities {
		b.WriteString("\n" + entityLine(e))
	}
	return b.String()
}

func formatEntity(d query.EntityDetail) string {
	var b strings.Builder
	b.WriteString(entityLine(d.Entity))
	if d.Entity.Summary != "" {
		b.WriteString("\n" + d.Entity.Summary)
	}
	b.WriteString("\n\nRelations:")
	if len(d.Relations) == 0 {
		b.WriteString("\nNo active relations.")
	}
	for _, r := range d.Relations {
		b.WriteString("\n" + relationLine(r))
	}
	b.WriteString("\n\nEvidence (fetch with engram's mem_get_observation):")
	if len(d.Evidence) == 0 {
		b.WriteString("\nNo evidence.")
	}
	for _, m := range d.Evidence {
		b.WriteString("\n" + evidenceLine(m))
	}
	return b.String()
}

func formatNeighborhood(n graph.Neighborhood) string {
	var b strings.Builder
	b.WriteString("Seed: " + entityLine(n.Seed))
	b.WriteString("\n\nNodes:")
	if len(n.Nodes) == 0 {
		b.WriteString("\nNo connected entities.")
	}
	for _, node := range n.Nodes {
		fmt.Fprintf(&b, "\ndepth %d: %s", node.Depth, entityLine(node.Entity))
	}
	if len(n.Relations) > 0 {
		b.WriteString("\n\nRelations:")
		for _, r := range n.Relations {
			b.WriteString("\n" + relationLine(r))
		}
	}
	if n.Truncated {
		b.WriteString("\n\nResult truncated by the node limit; raise max_nodes or lower depth to see the rest.")
	}
	return b.String()
}

func formatHistory(e graph.Entity, relations []graph.Relation) string {
	if len(relations) == 0 {
		return fmt.Sprintf("No relations, active or invalidated, for %s.", entityLine(e))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "History of %s:", entityLine(e))
	for _, r := range relations {
		b.WriteString("\n" + relationLine(r))
	}
	return b.String()
}

func formatAmbiguous(e *query.AmbiguousError) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%q matches %d entities. Repeat the call with an id (for example #%d) or with a project:", e.Ref, len(e.Candidates), firstID(e.Candidates))
	for _, c := range e.Candidates {
		b.WriteString("\n" + entityLine(c))
	}
	return b.String()
}

func firstID(entities []graph.Entity) int64 {
	if len(entities) == 0 {
		return 0
	}
	return entities[0].ID
}

func formatStatus(s graph.Stats, a attempt, ran, enabled bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d entities, %d active relations, %d retired relations, %d memories", s.Entities, s.ActiveRelations, s.RetiredRelations, s.Memories)
	switch {
	case ran:
		fmt.Fprintf(&b, "\nLast refresh: %s", a.at.UTC().Format(time.DateTime)+" UTC")
		if a.err == nil {
			fmt.Fprintf(&b, "\nLast refresh outcome: succeeded (%d scanned, %d applied, %d unchanged, %d retired)", a.rep.Scanned, a.rep.Applied, a.rep.Unchanged, a.rep.Retired)
		} else if strings.HasPrefix(a.warn, "Note: the graph refresh was incomplete") {
			fmt.Fprintf(&b, "\nLast refresh outcome: incomplete (%d memories failed)", a.rep.Failed)
		} else {
			fmt.Fprintf(&b, "\nLast refresh outcome: failed: %v", a.err)
		}
	case enabled:
		b.WriteString("\nLast refresh: never in this server session")
	default:
		b.WriteString("\nLast refresh: never (automatic refresh is disabled)")
	}
	return b.String()
}

// mentionCount words how many memories mention an entity.
func mentionCount(n int) string {
	if n == 1 {
		return "1 mention"
	}
	return fmt.Sprintf("%d mentions", n)
}
