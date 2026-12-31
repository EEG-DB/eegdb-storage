package db

import (
	"context"
	"testing"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/query"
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
		snapshotMemory: func(string, uint16, uint64, uint64) []domain.ColumnChunk {
			return []domain.ColumnChunk{{StartIndex: 2, Samples: []int16{30}}}
		},
		loadSSTableRefs: func(context.Context, string) ([]domain.SSTableRef, bool, error) {
			return []domain.SSTableRef{
				{FilePath: "new", MaxWriteSequence: 2},
				{FilePath: "old", MaxWriteSequence: 1},
			}, false, nil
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

	got := query.MergeChunkSpans(chunks, 1, 12, func(chunk domain.ColumnChunk) []int16 { return chunk.Samples })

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

	got := query.MergeChunkSpans(chunks, 0, ^uint64(0), func(chunk domain.ColumnChunk) []float64 { return chunk.Float64 })

	assert.Equal(t, []domain.SampleSpan[float64]{
		{StartIndex: 1, Values: []float64{1, 2}},
		{StartIndex: far, Values: []float64{3, 4}},
	}, got)
}

func TestReadMixedRatesPrunesOnlyAggregateFileRanges(t *testing.T) {
	var opened []string
	engine := signalReadEngine{
		snapshotMemory: func(string, uint16, uint64, uint64) []domain.ColumnChunk { return nil },
		loadSSTableRefs: func(context.Context, string) ([]domain.SSTableRef, bool, error) {
			shortRange := domain.IndexRange{End: 100}
			return []domain.SSTableRef{
				{FilePath: "checkpoint", IndexRange: shortRange},
				{FilePath: "flush", MaxWriteSequence: 1, IndexRange: shortRange},
				{FilePath: "compact", Level: 1, IndexRange: shortRange},
			}, true, nil
		},
		openSSTableReader: func(_ context.Context, ref domain.SSTableRef) (channelChunkReader, error) {
			opened = append(opened, ref.FilePath)
			return stubChunkReader{chunks: []domain.ColumnChunk{{StartIndex: 200, Samples: []int16{71}}}}, nil
		},
	}
	got, err := engine.queryMergedInt16(context.Background(), "study", 1, 200, 201)
	assert.NoError(t, err)
	assert.Equal(t, []int16{71}, got)
	assert.Equal(t, []string{"checkpoint"}, opened)
}

type batchTestReader struct {
	stubChunkReader
	calls int
}

func (r *batchTestReader) ReadChannelsByIndex(_ map[uint16]domain.IndexRange) ([]domain.ColumnChunk, error) {
	r.calls++
	return r.chunks, nil
}

func TestQueryChannelsByIndexMixedClocksAndGenerations(t *testing.T) {
	reader := &batchTestReader{stubChunkReader: stubChunkReader{chunks: []domain.ColumnChunk{
		{ChannelID: 7, DataType: domain.DataTypeADC_RAW_INT16, StartIndex: 1, Samples: []int16{10, 20, 30, 40}},
		{ChannelID: 8, DataType: domain.DataTypeADC_RAW_INT24, StartIndex: 101, Samples24: []int32{70000, 80000, 90000}},
	}}}
	d := Database{signalReads: &signalReadEngine{
		snapshotMemory: func(_ string, id uint16, _, _ uint64) []domain.ColumnChunk {
			if id != 7 {
				return nil
			}
			return []domain.ColumnChunk{{ChannelID: 7, DataType: domain.DataTypeADC_RAW_INT16, StartIndex: 3, Samples: []int16{-1}}}
		},
		loadSSTableRefs: func(context.Context, string) ([]domain.SSTableRef, bool, error) {
			return []domain.SSTableRef{{FilePath: "mixed"}}, true, nil
		},
		openSSTableReader: func(context.Context, domain.SSTableRef) (channelChunkReader, error) { return reader, nil },
	}}
	ranges := map[uint16]domain.IndexRange{7: {Start: 2, End: 5}, 8: {Start: 101, End: 103}, 9: {Start: 1, End: 1}}
	got, err := d.QueryChannelsByIndex(context.Background(), "study", ranges)
	assert.NoError(t, err)
	assert.Equal(t, 1, reader.calls)
	assert.Len(t, got, 2)
	assert.Equal(t, []int16{20, -1, 40}, got[7].Int16)
	assert.Equal(t, []int32{70000, 80000}, got[8].Int24)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = d.QueryChannelsByIndex(ctx, "study", ranges)
	assert.ErrorIs(t, err, context.Canceled)
}

type countingWindowSource struct{ calls int }

func (s *countingWindowSource) GetStudyMetadata(_ context.Context, id string) (*domain.StudyMetadata, error) {
	s.calls++
	return &domain.StudyMetadata{StudyID: id, Channels: []domain.ChannelDef{{ChannelID: 1, SampleRate: 512, DataType: domain.DataTypeADC_RAW_INT16}}}, nil
}
func (s *countingWindowSource) QueryChannelsByIndex(context.Context, string, map[uint16]domain.IndexRange) (map[uint16]domain.SampleBatch, error) {
	return map[uint16]domain.SampleBatch{1: {DataType: domain.DataTypeADC_RAW_INT16, Int16: []int16{1}}}, nil
}

func TestWindowMetadataReuse(t *testing.T) {
	src := new(countingWindowSource)
	lo, hi := uint64(0), uint64(1)
	w := SignalWindow{StudyID: "test", Channels: []uint16{1}, IndexStart: &lo, IndexEnd: &hi}
	svc := NewMultiSignalQueryService(src, src)
	for range 2 {
		got, err := QueryWindows(t.Context(), src, svc, []SignalWindow{w, w, w}, 3, 3)
		assert.NoError(t, err)
		assert.Len(t, got, 3)
	}
	assert.Equal(t, 2, src.calls)
	other := new(countingWindowSource)
	_, err := QueryWindows(t.Context(), other, svc, []SignalWindow{w}, 1, 1)
	assert.NoError(t, err)
	assert.Equal(t, 3, src.calls)
	assert.Equal(t, 1, other.calls)
}
