package recall

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/Edcko/Mneme/v2/internal/extract"
	"github.com/Edcko/Mneme/v2/internal/graph"
)

// searchFactor is how many more matches than the limit are asked for, because
// superseded matches collapse into their replacements.
const searchFactor = 3

// noteCandidates is how many matching notes are read to find the ones a
// question names. An owner keeps few notes; this bounds the read.
const noteCandidates = 100

// noteShare is how many notes may lead an answer of limit memories: half of
// it, rounded up, so that a question that names many notes leaves room for
// what else matches.
func noteShare(limit int) int { return (limit + 1) / 2 }

// Service answers questions from a store.
type Service struct {
	store     Store
	ex        extract.Extractor
	refresher Refresher
	// Journal brings the graph in step with the assistant's journal; nil when
	// there is none. Reading it is cheap, so it has no maximum age: it is run,
	// with ingest.Options{AllowEmpty: true}, before every answer that Refresh
	// allows and that can hold journal memories.
	Journal Refresher
	// Now dates freshness checks; tests replace it.
	Now func() time.Time
}

// NewService returns a Service. A nil refresher means the graph is never
// refreshed, whatever a request allows.
func NewService(store Store, ex extract.Extractor, refresher Refresher) *Service {
	return &Service{store: store, ex: ex, refresher: refresher, Now: time.Now}
}

// Recall answers req. It returns ErrNoTerms, before reading anything, when
// the question has nothing to search for and the request is not a listing. A
// refresh that fails becomes a warning in the answer; a cancelled context and
// a store that fails are errors.
func (s *Service) Recall(ctx context.Context, req Request) (Answer, error) {
	ts := terms(req.Question)
	if len(ts) == 0 && !req.Listing() {
		return Answer{}, ErrNoTerms
	}
	limit := clampLimit(req.Limit)
	a := Answer{
		Question: req.Question, Project: req.Project, Terms: ts,
		Since: utc(optional(req.Since)), Until: utc(optional(req.Until)), Source: req.Source,
		Entities: []Entity{}, Memories: []Memory{},
	}
	if a.Terms == nil {
		a.Terms = []string{}
	}

	sc, warnings, err := s.prepare(ctx, req)
	if err != nil {
		return Answer{}, err
	}
	a.Warnings = warnings
	if a.Graph, err = s.graphOf(ctx, sc); err != nil {
		return Answer{}, err
	}

	// Entities come from engram's memories, and a listing names none.
	withEntities := len(ts) > 0 && req.Source != graph.SourceJournal
	prefixes, words := searchForms(ts)
	matches, err := s.store.SearchDocuments(ctx, DocumentQuery{
		Words: words, Prefixes: prefixes, Projects: sc, Limit: limit * searchFactor,
		Source: req.Source, Since: req.Since, Until: req.Until, Newest: len(ts) == 0,
	})
	if err != nil {
		return Answer{}, fmt.Errorf("recall: search memories: %w", err)
	}
	answered, err := s.resolve(ctx, matches)
	if err != nil {
		return Answer{}, err
	}
	// A replacement can lie outside the window or the source that its
	// matches lay inside, so the request is checked again here.
	answered = keepInScope(answered, req)

	// The journal holds the notes, and its memories belong to no project.
	if len(ts) > 0 && len(sc) == 0 && req.Source != graph.SourceEngram {
		notes, err := s.namedNotes(ctx, DocumentQuery{
			Words: words, Prefixes: prefixes, Limit: noteCandidates,
			Source: graph.SourceJournal, Type: graph.TypeNote, Since: req.Since, Until: req.Until,
		}, req, noteShare(limit))
		if err != nil {
			return Answer{}, err
		}
		answered = leadWith(notes, answered)
	}

	var found []graph.Entity
	var groups []*entityGroup
	if withEntities {
		if found, err = s.findEntities(ctx, req.Question, sc); err != nil {
			return Answer{}, err
		}
		groups = groupEntities(found)
	}

	if len(answered) > limit {
		answered = answered[:limit]
	}
	if withEntities && len(answered) < limit {
		extra, err := s.fill(ctx, answered, found, limit-len(answered), req)
		if err != nil {
			return Answer{}, err
		}
		answered = append(answered, extra...)
	}

	a.Memories, err = s.memories(ctx, answered, prefixes, words)
	if err != nil {
		return Answer{}, err
	}
	a.Entities, err = s.entities(ctx, groups, !sc.single())
	if err != nil {
		return Answer{}, err
	}
	if a.Graph.IngestedAt == nil && req.Source != graph.SourceJournal {
		a.Warnings = append(a.Warnings, "the graph has no finished ingestion run yet, so the answer may be empty or incomplete")
	}
	return a, nil
}

// optional returns &t, or nil for the zero time that leaves a side open.
func optional(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}

// sourceOf is the source of a stored memory: one stored without a source is
// engram's.
func sourceOf(d graph.Document) string {
	if d.Source == "" {
		return graph.SourceEngram
	}
	return d.Source
}

// inScope reports whether d lies inside the request's window, by its own
// time, and belongs to the source it asked for.
func inScope(d graph.Document, req Request) bool {
	switch {
	case !req.Since.IsZero() && d.UpdatedAt.Before(req.Since):
		return false
	case !req.Until.IsZero() && d.UpdatedAt.After(req.Until):
		return false
	}
	return req.Source == "" || sourceOf(d) == req.Source
}

// keepInScope drops the answers whose memory is not inScope.
func keepInScope(list []answered, req Request) []answered {
	var out []answered
	for _, a := range list {
		if inScope(a.doc, req) {
			out = append(out, a)
		}
	}
	return out
}

// namedNotes returns the current notes whose topic the question names, best
// match first and at most n. A note is a few words, so in the order of the
// whole search it falls behind longer memories that hold the same words, and
// it is what the owner asked to be told: it leads the answer instead.
func (s *Service) namedNotes(ctx context.Context, q DocumentQuery, req Request, n int) ([]answered, error) {
	matches, err := s.store.SearchDocuments(ctx, q)
	if err != nil {
		return nil, fmt.Errorf("recall: search notes: %w", err)
	}
	var named []graph.Document
	for _, m := range matches {
		if m.Type == graph.TypeNote && sourceOf(m) == graph.SourceJournal && names(graph.NoteTopic(m), q.Prefixes, q.Words) {
			named = append(named, m)
		}
	}
	notes, err := s.resolve(ctx, named)
	if err != nil {
		return nil, err
	}
	notes = keepInScope(notes, req)
	if len(notes) > n {
		notes = notes[:n]
	}
	return notes, nil
}

// names reports whether a word of topic matches one of the search forms.
func names(topic string, prefixes, words []string) bool {
	for _, w := range tokens(topic) {
		if len(matchedForms(fold(w), prefixes, words)) > 0 {
			return true
		}
	}
	return false
}

// leadWith puts first at the head of rest, each memory once.
func leadWith(first, rest []answered) []answered {
	if len(first) == 0 {
		return rest
	}
	held := map[string]bool{}
	for _, a := range first {
		held[a.doc.ID] = true
	}
	out := append([]answered{}, first...)
	for _, a := range rest {
		if !held[a.doc.ID] {
			out = append(out, a)
		}
	}
	return out
}

// clampLimit applies the limits documented on Request.
func clampLimit(n int) int {
	switch {
	case n <= 0:
		return DefaultLimit
	case n > MaxLimit:
		return MaxLimit
	}
	return n
}

// utc returns t in UTC, truncated to the second; nil stays nil.
func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC().Truncate(time.Second)
	return &u
}

// answered is a memory of the answer and the superseded matches that led to
// it, in match order.
type answered struct {
	doc  graph.Document
	lead []graph.Document
}

// resolve answers every match with the current memory that replaced it, once
// per memory, at the position of its best match.
func (s *Service) resolve(ctx context.Context, matches []graph.Document) ([]answered, error) {
	known, err := s.loadChains(ctx, matches)
	if err != nil {
		return nil, err
	}
	var out []answered
	index := map[string]int{}
	for _, m := range matches {
		head := followChain(m, known)
		i, seen := index[head.ID]
		if !seen {
			i = len(out)
			index[head.ID] = i
			out = append(out, answered{doc: head})
		}
		if head.ID != m.ID {
			out[i].lead = append(out[i].lead, m)
		}
	}
	return out, nil
}

// loadChains reads the replacements of the matches, and theirs in turn, and
// returns every memory reached by id. A replacement that is not stored is
// absent.
func (s *Service) loadChains(ctx context.Context, matches []graph.Document) (map[string]graph.Document, error) {
	known := map[string]graph.Document{}
	asked := map[string]bool{}
	for _, m := range matches {
		known[m.ID] = m
		asked[m.ID] = true
	}
	pending := replacementsOf(matches, asked)
	for len(pending) > 0 {
		docs, err := s.store.Documents(ctx, pending)
		if err != nil {
			return nil, fmt.Errorf("recall: read replacements: %w", err)
		}
		for _, d := range docs {
			known[d.ID] = d
		}
		pending = replacementsOf(docs, asked)
	}
	return known, nil
}

// replacementsOf lists, sorted and without repeats, the replacements of docs
// that were not asked yet, and marks them as asked.
func replacementsOf(docs []graph.Document, asked map[string]bool) []string {
	var out []string
	for _, d := range docs {
		if d.SupersededBy != "" && !asked[d.SupersededBy] {
			asked[d.SupersededBy] = true
			out = append(out, d.SupersededBy)
		}
	}
	sort.Strings(out)
	return out
}

// followChain returns the current memory at the end of m's replacements. A
// chain that loops or reaches a memory that is not stored ends at m itself.
func followChain(m graph.Document, known map[string]graph.Document) graph.Document {
	seen := map[string]bool{m.ID: true}
	cur := m
	for cur.SupersededBy != "" {
		next, ok := known[cur.SupersededBy]
		if !ok || seen[next.ID] {
			return m
		}
		seen[next.ID] = true
		cur = next
	}
	return cur
}

// findEntities looks up, in the scope's projects, the entities that the
// question names: the ones the extractor finds, its words and its terms, by
// canonical name.
func (s *Service) findEntities(ctx context.Context, question string, sc scope) ([]graph.Entity, error) {
	var keys []string
	seen := map[string]bool{}
	add := func(key string) {
		if key != "" && !seen[key] {
			seen[key] = true
			keys = append(keys, key)
		}
	}
	for _, e := range s.ex.Extract(question).Entities {
		add(graph.CanonicalName(e.Type, e.Name))
	}
	for _, w := range entityWords(question) {
		add(graph.CanonicalName(graph.TypeConcept, w))
	}
	for _, t := range terms(question) {
		add(graph.CanonicalName(graph.TypeConcept, t))
	}

	var out []graph.Entity
	ids := map[int64]bool{}
	for _, key := range keys {
		for _, project := range sc.targets() {
			found, err := s.store.EntitiesByKey(ctx, project, key)
			if err != nil {
				return nil, fmt.Errorf("recall: look up entity %q: %w", key, err)
			}
			for _, e := range found {
				if !ids[e.ID] {
					ids[e.ID] = true
					out = append(out, e)
				}
			}
		}
	}
	return out, nil
}

// fill returns up to n of the most recent memories that mention one of the
// entities and are inScope of req, other than the ones already answered.
func (s *Service) fill(ctx context.Context, have []answered, entities []graph.Entity, n int, req Request) ([]answered, error) {
	taken := map[string]bool{}
	for _, a := range have {
		taken[a.doc.ID] = true
	}
	var refs []graph.MemoryRef
	for _, e := range entities {
		found, err := s.store.Evidence(ctx, e.ID, n+len(have))
		if err != nil {
			return nil, fmt.Errorf("recall: read evidence: %w", err)
		}
		for _, r := range found {
			if !taken[r.ID] {
				taken[r.ID] = true
				refs = append(refs, r)
			}
		}
	}
	sort.Slice(refs, func(i, j int) bool {
		if !refs[i].UpdatedAt.Equal(refs[j].UpdatedAt) {
			return refs[i].UpdatedAt.After(refs[j].UpdatedAt)
		}
		return refs[i].ID < refs[j].ID
	})
	ids := make([]string, len(refs))
	for i, r := range refs {
		ids[i] = r.ID
	}
	docs, err := s.documentsByID(ctx, ids)
	if err != nil {
		return nil, err
	}
	var out []answered
	for _, id := range ids {
		if d, ok := docs[id]; ok && inScope(d, req) {
			out = append(out, answered{doc: d})
		}
	}
	// The cut comes last: what the request rules out must not take a place.
	if len(out) > n {
		out = out[:n]
	}
	return out, nil
}

// documentsByID reads memories and indexes them by id.
func (s *Service) documentsByID(ctx context.Context, ids []string) (map[string]graph.Document, error) {
	out := map[string]graph.Document{}
	if len(ids) == 0 {
		return out, nil
	}
	docs, err := s.store.Documents(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("recall: read memories: %w", err)
	}
	for _, d := range docs {
		out[d.ID] = d
	}
	return out, nil
}

// memories builds the answer's memories, with what each replaced and how each
// is linked.
func (s *Service) memories(ctx context.Context, list []answered, prefixes, words []string) ([]Memory, error) {
	out := []Memory{}
	if len(list) == 0 {
		return out, nil
	}
	ids := make([]string, len(list))
	for i, a := range list {
		ids[i] = a.doc.ID
	}
	replaced, err := s.store.Replaced(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("recall: read replaced memories: %w", err)
	}
	links, err := s.store.LinksOf(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("recall: read links: %w", err)
	}
	titles, err := s.linkedMemories(ctx, ids, links)
	if err != nil {
		return nil, err
	}

	for _, a := range list {
		d := a.doc
		out = append(out, Memory{
			ID: d.ID, Ref: d.Ref, Title: d.Title, Type: d.Type, Project: d.Project,
			UpdatedAt: d.UpdatedAt.UTC().Truncate(time.Second),
			Source:    sourceOf(d), Private: d.Private,
			Excerpt:  excerpt(d.Content, prefixes, words),
			Replaces: replacesOf(a, replaced),
			Links:    linksOfMemory(d.ID, links, titles),
		})
	}
	return out, nil
}

// linkedMemories reads the memories at the other end of the links of ids.
func (s *Service) linkedMemories(ctx context.Context, ids []string, links []graph.Link) (map[string]graph.MemoryRef, error) {
	var others []string
	seen := map[string]bool{}
	for _, l := range links {
		for _, id := range []string{l.Source, l.Target} {
			if !seen[id] {
				seen[id] = true
				others = append(others, id)
			}
		}
	}
	sort.Strings(others)
	docs, err := s.documentsByID(ctx, others)
	if err != nil {
		return nil, err
	}
	refs := make(map[string]graph.MemoryRef, len(docs))
	for id, d := range docs {
		refs[id] = d.MemoryRef
	}
	return refs, nil
}

// replacesOf lists the memories that a replaced: the superseded matches that
// led to it, in match order, then the others whose replacement it is, most
// recent first; at most MaxReplaced.
func replacesOf(a answered, replaced []graph.Document) []Reference {
	var rest []graph.Document
	for _, r := range replaced {
		if r.SupersededBy == a.doc.ID && r.ID != a.doc.ID {
			rest = append(rest, r)
		}
	}
	sort.Slice(rest, func(i, j int) bool {
		if !rest[i].UpdatedAt.Equal(rest[j].UpdatedAt) {
			return rest[i].UpdatedAt.After(rest[j].UpdatedAt)
		}
		return rest[i].ID < rest[j].ID
	})

	var out []Reference
	seen := map[string]bool{}
	for _, d := range append(append([]graph.Document{}, a.lead...), rest...) {
		if seen[d.ID] {
			continue
		}
		seen[d.ID] = true
		out = append(out, Reference{Ref: d.Ref, Title: d.Title})
		if len(out) == MaxReplaced {
			break
		}
	}
	return out
}

// entities builds the answer's entities from the groups: the first
// MaxEntities, each with its associations.
func (s *Service) entities(ctx context.Context, groups []*entityGroup, withProjects bool) ([]Entity, error) {
	out := []Entity{}
	for _, g := range groups {
		if len(out) == MaxEntities {
			break
		}
		e := entityOf(g, withProjects)
		var err error
		if e.Associated, err = s.associates(ctx, g); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}

// associates lists the entities that go with the group's entities, weighted
// by the number of memories that say so.
func (s *Service) associates(ctx context.Context, g *entityGroup) ([]Associate, error) {
	members := map[int64]bool{}
	for _, id := range g.ids {
		members[id] = true
	}
	rels, err := s.store.RelationsOf(ctx, g.ids, false)
	if err != nil {
		return nil, fmt.Errorf("recall: read relations: %w", err)
	}
	weights := map[int64]int{}
	var order []int64
	for _, r := range rels {
		if r.Predicate != graph.Associated || !r.Active() {
			continue
		}
		other := r.TargetID
		if members[r.TargetID] && !members[r.SourceID] {
			other = r.SourceID
		} else if members[r.SourceID] && members[r.TargetID] {
			continue
		}
		if weights[other] == 0 {
			order = append(order, other)
		}
		weights[other]++
	}
	if len(order) == 0 {
		return nil, nil
	}
	found, err := s.store.EntitiesByID(ctx, order)
	if err != nil {
		return nil, fmt.Errorf("recall: read entities: %w", err)
	}
	neighbours := make([]neighbour, len(found))
	for i, e := range found {
		neighbours[i] = neighbour{entity: e, weight: weights[e.ID]}
	}
	return associatesOf(neighbours), nil
}
