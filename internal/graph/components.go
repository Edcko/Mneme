package graph

import "sort"

// Components groups node ids into the connected components of the undirected
// graph formed by edges, dropping components with fewer than minSize members.
//
// The result is deterministic: members are sorted ascending, and components
// are ordered by size descending and then by their smallest member.
func Components(edges []Edge, minSize int) [][]int64 {
	parent := map[int64]int64{}
	find := func(x int64) int64 {
		if _, ok := parent[x]; !ok {
			parent[x] = x
		}
		root := x
		for parent[root] != root {
			root = parent[root]
		}
		for parent[x] != root {
			parent[x], x = root, parent[x]
		}
		return root
	}
	for _, e := range edges {
		if a, b := find(e.Source), find(e.Target); a != b {
			parent[a] = b
		}
	}

	groups := map[int64][]int64{}
	for node := range parent {
		root := find(node)
		groups[root] = append(groups[root], node)
	}

	var out [][]int64
	for _, members := range groups {
		if len(members) < minSize {
			continue
		}
		sort.Slice(members, func(i, j int) bool { return members[i] < members[j] })
		out = append(out, members)
	}
	sort.Slice(out, func(i, j int) bool {
		if len(out[i]) != len(out[j]) {
			return len(out[i]) > len(out[j])
		}
		return out[i][0] < out[j][0]
	})
	return out
}
