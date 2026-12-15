package query

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/Edcko/Mneme/v2/internal/graph"
)

// Bounds applied to every query, so a single call cannot flood an agent's
// context.
const (
	DefaultLimit    = 20
	MaxLimit        = 100
	DefaultDepth    = 2
	MaxDepth        = 5
	DefaultMaxNodes = 50
	MaxNodes        = 200
	// EvidenceLimit caps the memories listed for one entity.
	EvidenceLimit = 10

	minCommunitySize = 2
)

// EntityDetail is everything known about one entity right now.
type EntityDetail struct {
	Entity graph.Entity `json:"entity"`
	// Relations holds the active relations that touch the entity.
	Relations []graph.Relation `json:"relations"`
	// Evidence holds the most recent memories that mention the entity.
	Evidence []graph.MemoryRef `json:"evidence"`
}

// AmbiguousError reports that a name matches more than one entity.
type AmbiguousError struct {
	Ref string
	// Candidates are ordered by mentions descending.
	Candidates []graph.Entity
}

func (e *AmbiguousError) Error() string {
	parts := make([]string, len(e.Candidates))
	for i, c := range e.Candidates {
		parts[i] = fmt.Sprintf("#%d %s (%s", c.ID, c.Name, c.Type)
		if c.Project != "" {
			parts[i] += ", " + c.Project
		}
		parts[i] += ")"
	}
	return fmt.Sprintf("query: %q matches %d entities: %s", e.Ref, len(e.Candidates), strings.Join(parts, "; "))
}

// Service answers questions about the graph.
type Service struct {
	r Reader
}

// NewService builds a Service.
func NewService(r Reader) *Service { return &Service{r: r} }

// Search lists live entities that match f, most mentioned first. An empty
// f.Text lists the most mentioned entities.
func (s *Service) Search(ctx context.Context, f EntityFilter) ([]graph.Entity, error) {
	if f.Type != "" && !f.Type.Valid() {
		return nil, fmt.Errorf("query: unknown entity type %q", f.Type)
	}
	f.Text = strings.TrimSpace(f.Text)
	f.Limit = clamp(f.Limit, DefaultLimit, MaxLimit)
	return s.r.FindEntities(ctx, f)
}

// Resolve finds the entity a reference denotes. A number (optionally prefixed
// with '#') is an entity id; anything else, or a number that is not an id, is
// matched as a name inside project, or in every project when project is empty.
//
// It returns graph.ErrNotFound when nothing matches and *AmbiguousError when
// several entities do.
func (s *Service) Resolve(ctx context.Context, project, ref string) (graph.Entity, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return graph.Entity{}, fmt.Errorf("query: empty entity reference: %w", graph.ErrNotFound)
	}
	if id, err := strconv.ParseInt(strings.TrimPrefix(ref, "#"), 10, 64); err == nil && id > 0 {
		e, err := s.r.Entity(ctx, id)
		if err == nil {
			return e, nil
		}
		if !errors.Is(err, graph.ErrNotFound) {
			return graph.Entity{}, err
		}
	}

	var candidates []graph.Entity
	seen := map[int64]bool{}
	// File keys and other keys are built by different rules, so each lookup
	// only accepts entities of the matching kind.
	for _, t := range []graph.EntityType{graph.TypeConcept, graph.TypeFile} {
		key := graph.CanonicalName(t, ref)
		if key == "" {
			continue
		}
		found, err := s.r.EntitiesByKey(ctx, project, key)
		if err != nil {
			return graph.Entity{}, err
		}
		for _, e := range found {
			if (e.Type == graph.TypeFile) != (t == graph.TypeFile) || seen[e.ID] {
				continue
			}
			seen[e.ID] = true
			candidates = append(candidates, e)
		}
	}

	switch len(candidates) {
	case 0:
		return graph.Entity{}, fmt.Errorf("query: entity %q: %w", ref, graph.ErrNotFound)
	case 1:
		return candidates[0], nil
	}
	sortByMentions(candidates)
	return graph.Entity{}, &AmbiguousError{Ref: ref, Candidates: candidates}
}

// Entity returns an entity with the facts that hold about it now, each one
// once however many memories assert it, and its evidence.
func (s *Service) Entity(ctx context.Context, id int64) (EntityDetail, error) {
	e, err := s.r.Entity(ctx, id)
	if err != nil {
		return EntityDetail{}, err
	}
	relations, err := s.r.RelationsOf(ctx, []int64{id}, false)
	if err != nil {
		return EntityDetail{}, err
	}
	evidence, err := s.r.Evidence(ctx, id, EvidenceLimit)
	if err != nil {
		return EntityDetail{}, err
	}
	return EntityDetail{Entity: e, Relations: facts(relations), Evidence: evidence}, nil
}

// History returns every period in which a fact about the entity held,
// including the ones that ended, most recent first. A fact that stopped being
// asserted and was asserted again later has one period for each time.
func (s *Service) History(ctx context.Context, id int64) ([]graph.Relation, error) {
	if _, err := s.r.Entity(ctx, id); err != nil {
		return nil, err
	}
	assertions, err := s.r.RelationsOf(ctx, []int64{id}, true)
	if err != nil {
		return nil, err
	}
	return facts(assertions), nil
}

// Traverse walks the active relations around seed, in both directions, up to
// depth hops and maxNodes nodes. Non-positive values select the defaults and
// large ones are capped.
//
// Nodes come ordered by depth and then by mentions. Relations are the facts
// that hold now between two nodes of the result, each one once.
func (s *Service) Traverse(ctx context.Context, seed int64, depth, maxNodes int) (graph.Neighborhood, error) {
	depth = clamp(depth, DefaultDepth, MaxDepth)
	maxNodes = clamp(maxNodes, DefaultMaxNodes, MaxNodes)

	seedEntity, err := s.r.Entity(ctx, seed)
	if err != nil {
		return graph.Neighborhood{}, err
	}
	n := graph.Neighborhood{Seed: seedEntity}

	depthOf := map[int64]int{seed: 0}
	frontier := []int64{seed}
	for d := 1; d <= depth && len(frontier) > 0 && !n.Truncated; d++ {
		relations, err := s.r.RelationsOf(ctx, frontier, false)
		if err != nil {
			return graph.Neighborhood{}, err
		}
		var next []int64
		for _, rel := range relations {
			for _, id := range [2]int64{rel.SourceID, rel.TargetID} {
				if _, visited := depthOf[id]; visited {
					continue
				}
				if len(depthOf)-1 >= maxNodes {
					n.Truncated = true
					continue
				}
				depthOf[id] = d
				next = append(next, id)
			}
		}
		frontier = next
	}

	ids := make([]int64, 0, len(depthOf))
	for id := range depthOf {
		if id != seed {
			ids = append(ids, id)
		}
	}
	entities, err := s.r.EntitiesByID(ctx, ids)
	if err != nil {
		return graph.Neighborhood{}, err
	}
	for _, e := range entities {
		n.Nodes = append(n.Nodes, graph.Node{Entity: e, Depth: depthOf[e.ID]})
	}
	sort.Slice(n.Nodes, func(i, j int) bool {
		a, b := n.Nodes[i], n.Nodes[j]
		if a.Depth != b.Depth {
			return a.Depth < b.Depth
		}
		return moreMentioned(a.Entity, b.Entity)
	})

	relations, err := s.r.RelationsOf(ctx, append(ids, seed), false)
	if err != nil {
		return graph.Neighborhood{}, err
	}
	var inside []graph.Relation
	for _, rel := range relations {
		_, hasSource := depthOf[rel.SourceID]
		_, hasTarget := depthOf[rel.TargetID]
		if hasSource && hasTarget {
			inside = append(inside, rel)
		}
	}
	n.Relations = facts(inside)
	return n, nil
}

// Communities groups the entities of project (or of every project when it is
// empty) that are connected through active relations. The largest group comes
// first, and inside a group the most mentioned entity comes first.
func (s *Service) Communities(ctx context.Context, project string, limit int) ([]graph.Community, error) {
	limit = clamp(limit, DefaultLimit, MaxLimit)
	edges, err := s.r.ActiveEdges(ctx, project)
	if err != nil {
		return nil, err
	}
	groups := graph.Components(edges, minCommunitySize)
	if len(groups) > limit {
		groups = groups[:limit]
	}

	var ids []int64
	for _, g := range groups {
		ids = append(ids, g...)
	}
	entities, err := s.r.EntitiesByID(ctx, ids)
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]graph.Entity, len(entities))
	for _, e := range entities {
		byID[e.ID] = e
	}

	out := make([]graph.Community, 0, len(groups))
	for _, g := range groups {
		members := make([]graph.Entity, 0, len(g))
		for _, id := range g {
			if e, ok := byID[id]; ok {
				members = append(members, e)
			}
		}
		sortByMentions(members)
		out = append(out, graph.Community{Members: members})
	}
	return out, nil
}

// Stats counts what the graph holds for project, or for every project when it
// is empty.
func (s *Service) Stats(ctx context.Context, project string) (graph.Stats, error) {
	return s.r.Stats(ctx, project)
}

func clamp(v, def, max int) int {
	if v <= 0 {
		return def
	}
	if v > max {
		return max
	}
	return v
}

// moreMentioned orders entities by mentions descending, then name, then id.
func moreMentioned(a, b graph.Entity) bool {
	if a.Mentions != b.Mentions {
		return a.Mentions > b.Mentions
	}
	if a.Name != b.Name {
		return a.Name < b.Name
	}
	return a.ID < b.ID
}

func sortByMentions(entities []graph.Entity) {
	sort.Slice(entities, func(i, j int) bool { return moreMentioned(entities[i], entities[j]) })
}
