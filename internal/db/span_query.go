package db

import (
	"context"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/query"
)

// QueryChannelSpansByIndex reads int16 samples while preserving gaps as
// separate contiguous spans. Use QueryChannelByIndex when only flattened
// values are needed.
func (db *Database) QueryChannelSpansByIndex(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]domain.SampleSpan[int16], error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	chunks, err := db.signalReads.collectChannelChunks(ctx, studyID, channelID, startIndex, endIndex)
	if err != nil {
		return nil, err
	}
	return query.MergeChunkSpans(chunks, startIndex, endIndex, func(c domain.ColumnChunk) []int16 { return c.Samples }), nil
}

func (db *Database) QueryChannelInt24SpansByIndex(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]domain.SampleSpan[int32], error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	chunks, err := db.signalReads.collectChannelChunks(ctx, studyID, channelID, startIndex, endIndex)
	if err != nil {
		return nil, err
	}
	return query.MergeChunkSpans(chunks, startIndex, endIndex, func(c domain.ColumnChunk) []int32 { return c.Samples24 }), nil
}

func (db *Database) QueryChannelFloat32SpansByIndex(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]domain.SampleSpan[float32], error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	chunks, err := db.signalReads.collectChannelChunks(ctx, studyID, channelID, startIndex, endIndex)
	if err != nil {
		return nil, err
	}
	return query.MergeChunkSpans(chunks, startIndex, endIndex, func(c domain.ColumnChunk) []float32 { return c.Float32 }), nil
}

func (db *Database) QueryChannelFloat64SpansByIndex(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]domain.SampleSpan[float64], error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	chunks, err := db.signalReads.collectChannelChunks(ctx, studyID, channelID, startIndex, endIndex)
	if err != nil {
		return nil, err
	}
	return query.MergeChunkSpans(chunks, startIndex, endIndex, func(c domain.ColumnChunk) []float64 { return c.Float64 }), nil
}

func (db *Database) QueryChannelInt64SpansByIndex(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]domain.SampleSpan[int64], error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	chunks, err := db.signalReads.collectChannelChunks(ctx, studyID, channelID, startIndex, endIndex)
	if err != nil {
		return nil, err
	}
	return query.MergeChunkSpans(chunks, startIndex, endIndex, func(c domain.ColumnChunk) []int64 { return c.Int64 }), nil
}
