package query

import (
	"testing"

	"github.com/eegdb/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestMergeChunkValuesOwnedResult(t *testing.T) {
	chunks := []domain.ColumnChunk{
		{StartIndex: 2, Samples: []int16{2, 3, 4, 5, 6}},
		{StartIndex: 7, Samples: []int16{7, 8}},
		{StartIndex: 11, Samples: []int16{11, 12}},
		{StartIndex: 4, Samples: []int16{40, 50}},
	}
	values := func(c domain.ColumnChunk) []int16 { return c.Samples }
	for _, tc := range []struct {
		start, end uint64
		want       []int16
	}{
		{3, 12, []int16{3, 40, 50, 6, 7, 8, 11}},
		{4, 6, []int16{40, 50}},
		{9, 11, []int16{}},
	} {
		got := MergeChunkValues(chunks, tc.start, tc.end, values)
		require.Equal(t, tc.want, got)
		clear(got)
		require.Equal(t, tc.want, MergeChunkValues(chunks, tc.start, tc.end, values))
	}
}
