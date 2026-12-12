package graph

import (
	"reflect"
	"testing"
)

func TestComponents(t *testing.T) {
	tests := []struct {
		name    string
		edges   []Edge
		minSize int
		want    [][]int64
	}{
		{"no edges", nil, 2, nil},
		{
			"groups connected nodes regardless of direction",
			[]Edge{{1, 2}, {3, 2}, {7, 8}}, 2,
			[][]int64{{1, 2, 3}, {7, 8}},
		},
		{
			"larger component first, then smallest member",
			[]Edge{{9, 8}, {1, 2}, {5, 4}, {4, 3}}, 2,
			[][]int64{{3, 4, 5}, {1, 2}, {8, 9}},
		},
		{
			"drops components below the minimum size",
			[]Edge{{1, 2}, {3, 4}, {4, 5}}, 3,
			[][]int64{{3, 4, 5}},
		},
		{"self loop alone is a single node", []Edge{{1, 1}}, 2, nil},
		{
			"duplicate edges do not duplicate members",
			[]Edge{{1, 2}, {2, 1}, {1, 2}}, 2,
			[][]int64{{1, 2}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Components(tt.edges, tt.minSize)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Components() = %v, want %v", got, tt.want)
			}
		})
	}
}
