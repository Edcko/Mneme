package ingest

import (
	"strings"

	"github.com/Edcko/Mneme/v2/internal/extract"
	"github.com/Edcko/Mneme/v2/internal/graph"
)

// Derive maps an extraction result onto graph identities.
//
// Entities that share type and canonical name collapse into one: the first
// spelling and the first non-empty summary win. Entities with an unknown type
// or an unusable name are dropped.
//
// A relation endpoint resolves to an extracted entity by name (ignoring case),
// then by canonical name; an endpoint that matches nothing becomes a concept
// entity. Relations with a blank predicate, an unusable endpoint or the same
// entity on both sides are dropped, and duplicates collapse. The two ends of a
// symmetric relation (see graph.Symmetric) are put in a fixed order, so that
// both ways of stating it are one relation.
func Derive(res extract.Result) Derived {
	d := deriver{
		index:  map[EntityKey]int{},
		byName: map[string]EntityKey{},
		byKey:  map[keyClass]EntityKey{},
	}
	for _, e := range res.Entities {
		if !e.Type.Valid() {
			continue
		}
		k := graph.CanonicalName(e.Type, e.Name)
		if k == "" {
			continue
		}
		d.add(DerivedEntity{
			EntityKey: EntityKey{Type: e.Type, Key: k},
			Name:      strings.TrimSpace(e.Name),
			Summary:   strings.TrimSpace(e.Summary),
		})
	}

	type triple struct {
		source    EntityKey
		predicate string
		target    EntityKey
	}
	seen := map[triple]bool{}
	for _, r := range res.Relations {
		predicate := strings.ToLower(strings.TrimSpace(r.Predicate))
		if predicate == "" {
			continue
		}
		source, newSource := d.resolve(r.Source)
		target, newTarget := d.resolve(r.Target)
		if source.Key == "" || target.Key == "" || source == target {
			continue
		}
		// A symmetric fact is the same whichever way it is stated.
		if graph.Symmetric(predicate) && before(target, source) {
			source, target = target, source
		}
		t := triple{source, predicate, target}
		if seen[t] {
			continue
		}
		seen[t] = true
		// Concept entities are created only for relations that are kept.
		for _, e := range []*DerivedEntity{newSource, newTarget} {
			if e != nil {
				d.add(*e)
			}
		}
		d.out.Relations = append(d.out.Relations, DerivedRelation{Source: source, Predicate: predicate, Target: target})
	}
	return d.out
}

// before orders entity identities: by type, then by key.
func before(a, b EntityKey) bool {
	if a.Type != b.Type {
		return a.Type < b.Type
	}
	return a.Key < b.Key
}

// keyClass separates file keys from every other key: both are strings, but
// they are built by different rules and must not match each other.
type keyClass struct {
	file bool
	key  string
}

type deriver struct {
	out    Derived
	index  map[EntityKey]int    // position in out.Entities
	byName map[string]EntityKey // lower-cased name; the first type wins
	byKey  map[keyClass]EntityKey
}

func (d *deriver) add(e DerivedEntity) {
	if i, ok := d.index[e.EntityKey]; ok {
		if d.out.Entities[i].Summary == "" {
			d.out.Entities[i].Summary = e.Summary
		}
	} else {
		d.index[e.EntityKey] = len(d.out.Entities)
		d.out.Entities = append(d.out.Entities, e)
	}
	if name := strings.ToLower(e.Name); name != "" {
		if _, ok := d.byName[name]; !ok {
			d.byName[name] = e.EntityKey
		}
	}
	class := keyClass{file: e.Type == graph.TypeFile, key: e.Key}
	if _, ok := d.byKey[class]; !ok {
		d.byKey[class] = e.EntityKey
	}
}

// resolve finds the entity a relation endpoint names. When nothing matches it
// returns the concept entity that should be created for it; an empty key means
// the endpoint is unusable.
func (d *deriver) resolve(name string) (EntityKey, *DerivedEntity) {
	name = strings.TrimSpace(name)
	if k, ok := d.byName[strings.ToLower(name)]; ok {
		return k, nil
	}
	for _, t := range []graph.EntityType{graph.TypeConcept, graph.TypeFile} {
		class := keyClass{file: t == graph.TypeFile, key: graph.CanonicalName(t, name)}
		if k, ok := d.byKey[class]; ok {
			return k, nil
		}
	}
	key := graph.CanonicalName(graph.TypeConcept, name)
	if key == "" {
		return EntityKey{}, nil
	}
	k := EntityKey{Type: graph.TypeConcept, Key: key}
	return k, &DerivedEntity{EntityKey: k, Name: name}
}
