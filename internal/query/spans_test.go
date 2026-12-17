package query

import (
	"math/rand/v2"
	"testing"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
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

func TestOverlappingRunsMatchLastWritePerIndex(t *testing.T) {
	r := rand.New(rand.NewPCG(41, 23))
	for trial := 0; trial < 100; trial++ {
		var chunks []domain.ColumnChunk
		var want [128]int16
		for i := 1; i <= trial; i++ {
			start := r.IntN(120)
			data := make([]int16, r.IntN(9))
			for j := range data {
				data[j] = int16(i)
				want[start+j] = int16(i)
			}
			chunks = append(chunks, domain.ColumnChunk{StartIndex: uint64(start), Samples: data})
		}
		got := MergeChunkSpans(chunks, 7, 116, func(c domain.ColumnChunk) []int16 { return c.Samples })
		var actual [128]int16
		for _, span := range got {
			for j, v := range span.Values {
				k := int(span.StartIndex) + j
				if k < 7 || k >= 116 || actual[k] != 0 {
					t.Fatalf("invalid or duplicate index %d", k)
				}
				actual[k] = v
			}
		}
		require.Equal(t, want[7:116], actual[7:116])
	}
}

func BenchmarkOverlayGenerations(b *testing.B) {
	chunks := make([]domain.ColumnChunk, 4096)
	for i := range chunks {
		chunks[i] = domain.ColumnChunk{StartIndex: uint64(i%2048) * 10, Samples: make([]int16, 10)}
	}
	b.ReportAllocs()
	for b.Loop() {
		if got := MergeChunkValues(chunks, 0, 40960, func(c domain.ColumnChunk) []int16 { return c.Samples }); len(got) != 20480 {
			b.Fatal(len(got))
		}
	}
}
