package cluster

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestChunk(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name  string
		slice []int
		size  int
		want  [][]int
	}{
		{name: "splits into full chunks", slice: []int{1, 2, 3, 4}, size: 2, want: [][]int{{1, 2}, {3, 4}}},
		{name: "puts the remainder in a last short chunk", slice: []int{1, 2, 3, 4, 5}, size: 2, want: [][]int{{1, 2}, {3, 4}, {5}}},
		{name: "returns one chunk when size exceeds the slice", slice: []int{1, 2}, size: 10, want: [][]int{{1, 2}}},
		{name: "returns no chunks for an empty slice", slice: []int{}, size: 2, want: nil},
		{name: "returns the whole slice for a size of zero", slice: []int{1, 2, 3}, size: 0, want: [][]int{{1, 2, 3}}},
		{name: "returns the whole slice for a negative size", slice: []int{1, 2, 3}, size: -1, want: [][]int{{1, 2, 3}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, chunk(tc.slice, tc.size))
		})
	}
}
