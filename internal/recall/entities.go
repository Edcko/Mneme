package recall

import (
	"sort"

	"github.com/Edcko/Mneme/v2/internal/graph"
)

// groupKey identifies an entity across projects.
type groupKey struct {
	typ   graph.EntityType
	canon string
}

func keyOf(typ graph.EntityType, name string) groupKey {
	return groupKey{typ, graph.CanonicalName(typ, name)}
}

// entityGroup is the entities of several projects that are the same thing.
type entityGroup struct {
	key      groupKey
	name     string
	weight   int // mentions of the heaviest member, which names the group
	total    int
	ids      []int64
	projects map[string]bool
}

// groupBy groups items by type and canonical name. The group takes the name
// of its heaviest item (the lower name on a tie) and adds the weights up.
func groupBy[T any](items []T, describe func(T) (id int64, typ graph.EntityType, name, project string, weight int)) []*entityGroup {
	byKey := map[groupKey]*entityGroup{}
	var order []*entityGroup
	for _, it := range items {
		id, typ, name, project, weight := describe(it)
		k := keyOf(typ, name)
		g := byKey[k]
		if g == nil {
			g = &entityGroup{key: k, name: name, weight: weight, projects: map[string]bool{}}
			byKey[k] = g
			order = append(order, g)
		} else if weight > g.weight || (weight == g.weight && name < g.name) {
			g.name, g.weight = name, weight
		}
		g.total += weight
		g.ids = append(g.ids, id)
		if project != "" {
			g.projects[project] = true
		}
	}
	return order
}

// groupEntities merges entities by type and canonical name, drops those that
// no memory mentions and orders them: most mentioned first, then by name,
// then by type.
func groupEntities(entities []graph.Entity) []*entityGroup {
	groups := groupBy(entities, func(e graph.Entity) (int64, graph.EntityType, string, string, int) {
		return e.ID, e.Type, e.Name, e.Project, e.Mentions
	})
	kept := groups[:0]
	for _, g := range groups {
		if g.total > 0 {
			kept = append(kept, g)
		}
	}
	sortGroups(kept)
	return kept
}

// sortGroups orders groups by total weight, then name, then type.
func sortGroups(groups []*entityGroup) {
	sort.Slice(groups, func(i, j int) bool {
		a, b := groups[i], groups[j]
		switch {
		case a.total != b.total:
			return a.total > b.total
		case a.name != b.name:
			return a.name < b.name
		}
		return a.key.typ < b.key.typ
	})
}

// entityOf is the answer's view of a group; the projects are listed only when
// withProjects is set.
func entityOf(g *entityGroup, withProjects bool) Entity {
	e := Entity{Name: g.name, Type: g.key.typ, Mentions: g.total}
	if withProjects {
		for p := range g.projects {
			e.Projects = append(e.Projects, p)
		}
		sort.Strings(e.Projects)
	}
	return e
}

// neighbour is an entity that goes with another one, and how many memories
// say so.
type neighbour struct {
	entity graph.Entity
	weight int
}

// associatesOf merges neighbours by type and canonical name, adding their
// weights, and returns at most MaxAssociated: heaviest first, then by name,
// then by type.
func associatesOf(neighbours []neighbour) []Associate {
	groups := groupBy(neighbours, func(n neighbour) (int64, graph.EntityType, string, string, int) {
		return n.entity.ID, n.entity.Type, n.entity.Name, "", n.weight
	})
	sortGroups(groups)
	var out []Associate
	for _, g := range groups {
		out = append(out, Associate{Name: g.name, Type: g.key.typ, Weight: g.total})
		if len(out) == MaxAssociated {
			break
		}
	}
	return out
}
