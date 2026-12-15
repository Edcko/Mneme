package query

import (
	"sort"

	"github.com/Edcko/Mneme/v2/internal/graph"
)

// facts turns stored assertions into what a reader wants to see.
//
// Every memory that states a relation stores its own assertion, so that it can
// be invalidated when that memory changes. The same fact can therefore be
// stored several times. facts gives each fact once per period in which at
// least one memory asserted it: assertions that overlap or touch merge into
// one period, and a gap between them starts a new one.
//
// A period carries the id and the memory of the assertion that opened it, and
// as its weight the number of assertions behind it: the ones still valid while
// the fact holds, all of them once it ended. Periods come most recent first.
func facts(assertions []graph.Relation) []graph.Relation {
	if len(assertions) == 0 {
		return nil
	}

	type fact struct {
		source    int64
		predicate string
		target    int64
	}
	groups := map[fact][]graph.Relation{}
	var order []fact
	for _, a := range assertions {
		f := fact{a.SourceID, a.Predicate, a.TargetID}
		if _, seen := groups[f]; !seen {
			order = append(order, f)
		}
		groups[f] = append(groups[f], a)
	}

	periods := make([]graph.Relation, 0, len(order))
	for _, f := range order {
		group := groups[f]
		sort.SliceStable(group, func(i, j int) bool {
			if !group[i].ValidFrom.Equal(group[j].ValidFrom) {
				return group[i].ValidFrom.Before(group[j].ValidFrom)
			}
			return group[i].ID < group[j].ID
		})

		current, total, valid := group[0], 0, 0
		closePeriod := func() {
			current.Weight = total
			if current.InvalidAt == nil {
				current.Weight = valid
			}
			periods = append(periods, current)
		}
		count := func(a graph.Relation) {
			total++
			if a.InvalidAt == nil {
				valid++
			}
		}
		count(current)
		for _, a := range group[1:] {
			if current.InvalidAt != nil && a.ValidFrom.After(*current.InvalidAt) {
				closePeriod()
				current, total, valid = a, 0, 0
				count(a)
				continue
			}
			count(a)
			// A period that is still valid stays so; an ended one reaches as
			// far as the assertion that lasted longest.
			if current.InvalidAt != nil && (a.InvalidAt == nil || a.InvalidAt.After(*current.InvalidAt)) {
				current.InvalidAt = a.InvalidAt
			}
		}
		closePeriod()
	}

	sort.SliceStable(periods, func(i, j int) bool {
		a, b := periods[i], periods[j]
		if !a.ValidFrom.Equal(b.ValidFrom) {
			return a.ValidFrom.After(b.ValidFrom)
		}
		if a.SourceName != b.SourceName {
			return a.SourceName < b.SourceName
		}
		if a.Predicate != b.Predicate {
			return a.Predicate < b.Predicate
		}
		if a.TargetName != b.TargetName {
			return a.TargetName < b.TargetName
		}
		return a.ID < b.ID
	})
	return periods
}
