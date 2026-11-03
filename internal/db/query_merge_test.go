package db

import (
	"context"
	"testing"

	"github.com/eegdb/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/assert"
)

type stubChunkReader struct {
	chunks []domain.ColumnChunk
}

func (r stubChunkReader) ReadChannelChunksByIndex(uint16, uint64, uint64) ([]domain.ColumnChunk, error) {
	return r.chunks, nil
}

func (stubChunkReader) Close() error { return nil }

func TestSignalReadEngineComposesNarrowStorageCapabilities(t *testing.T) {
	readers := map[string]channelChunkReader{
		"old": stubChunkReader{chunks: []domain.ColumnChunk{{StartIndex: 0, Samples: []int16{1, 2, 3, 4}}}},
		"new": stubChunkReader{chunks: []domain.ColumnChunk{{StartIndex: 1, Samples: []int16{20, 21}}}},
	}
	engine := signalReadEngine{
		snapshotMemory: func(string, uint16) []domain.ColumnChunk {
			return []domain.ColumnChunk{{StartIndex: 2, Samples: []int16{30}}}
		},
		loadSSTableRefs: func(context.Context, string) ([]domain.SSTableRef, error) {
			return []domain.SSTableRef{
				{FilePath: "new", MaxWriteSequence: 2},
				{FilePath: "old", MaxWriteSequence: 1},
			}, nil
		},
		openSSTableReader: func(_ context.Context, ref domain.SSTableRef) (channelChunkReader, error) {
			return readers[ref.FilePath], nil
		},
	}

	got, err := engine.queryMergedInt16(context.Background(), "study", 0, 0, 4)

	assert.NoError(t, err)
	assert.Equal(t, []int16{1, 20, 30, 4}, got)
}

func TestMergeChunkSpansOverlaysRangesWithoutFillingGaps(t *testing.T) {
	chunks := []domain.ColumnChunk{
		{StartIndex: 0, Samples: []int16{0, 1, 2, 3, 4, 5}},
		{StartIndex: 10, Samples: []int16{10, 11}},
		{StartIndex: 2, Samples: []int16{20, 30}},
		{StartIndex: 4, Samples: []int16{40, 50, 60}},
	}

	got := mergeChunkSpans(chunks, 1, 12, func(chunk domain.ColumnChunk) []int16 { return chunk.Samples })

	assert.Equal(t, []domain.SampleSpan[int16]{
		{StartIndex: 1, Values: []int16{1, 20, 30, 40, 50, 60}},
		{StartIndex: 10, Values: []int16{10, 11}},
	}, got)
}

func TestMergeChunkSpansHandlesSparseLargeIndices(t *testing.T) {
	const far = uint64(1) << 50
	chunks := []domain.ColumnChunk{
		{StartIndex: 1, Float64: []float64{1, 2}},
		{StartIndex: far, Float64: []float64{3, 4}},
	}

	got := mergeChunkSpans(chunks, 0, ^uint64(0), func(chunk domain.ColumnChunk) []float64 { return chunk.Float64 })

	assert.Equal(t, []domain.SampleSpan[float64]{
		{StartIndex: 1, Values: []float64{1, 2}},
		{StartIndex: far, Values: []float64{3, 4}},
	}, got)
}
