package db

import (
	"context"
	"fmt"
	"sort"
	"sync"

	"github.com/eegdb/eegdb-storage/internal/domain"
	"github.com/eegdb/eegdb-storage/internal/query"
)

type channelChunkReader interface {
	ReadChannelChunksByIndex(channelID uint16, startIndex, endIndex uint64) ([]domain.ColumnChunk, error)
	Close() error
}

type signalReadEngine struct {
	sstableReadMu     *sync.RWMutex
	snapshotMemory    func(studyID string, channelID uint16) []domain.ColumnChunk
	loadSSTableRefs   func(context.Context, string) ([]domain.SSTableRef, bool, error)
	openSSTableReader func(context.Context, domain.SSTableRef) (channelChunkReader, error)
}

// collectChannelChunks returns storage generations oldest-to-newest. Applying
// them in this order gives retries in newer SSTables/MemTables last-write-wins
// behavior while retaining each chunk's real sample indices.
func (r *signalReadEngine) collectChannelChunks(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]domain.ColumnChunk, error) {
	// Hold the read gate through the manifest lookup and every SSTable read so
	// GC cannot unlink a generation after it has been selected by this query.
	if r.sstableReadMu != nil {
		r.sstableReadMu.RLock()
		defer r.sstableReadMu.RUnlock()
	}
	if startIndex >= endIndex {
		return nil, nil
	}
	// Snapshot memory first. A flush publishes its SSTable before removing the
	// immutable generation, so reading the manifest afterwards guarantees the
	// query sees the generation in memory, on disk, or (briefly) both.
	memoryChunks := r.snapshotMemory(studyID, channelID)
	refs, mixedRates, err := r.loadSSTableRefs(ctx, studyID)
	if err != nil {
		return nil, err
	}
	refs = append([]domain.SSTableRef(nil), refs...)
	sort.SliceStable(refs, func(i, j int) bool { return domain.SSTableRefLess(refs[i], refs[j]) })
	var chunks []domain.ColumnChunk
	for _, ref := range refs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if ref.Tombstone {
			continue
		}
		// EDF import can report first-channel coordinates. Sequenced
		// flushes and compaction publish aggregate ranges from the writer.
		hasAggregateRange := !mixedRates || ref.Level > 0 || ref.MaxWriteSequence > 0
		if hasAggregateRange && ref.IndexRange.End > 0 && (ref.IndexRange.End <= startIndex || ref.IndexRange.Start >= endIndex) {
			continue
		}
		reader, err := r.openSSTableReader(ctx, ref)
		if err != nil {
			return nil, fmt.Errorf("open SSTable %s: %w", ref.FilePath, err)
		}
		decoded, readErr := reader.ReadChannelChunksByIndex(channelID, startIndex, endIndex)
		reader.Close()
		if readErr != nil {
			return nil, fmt.Errorf("read SSTable %s channel %d: %w", ref.FilePath, channelID, readErr)
		}
		chunks = append(chunks, decoded...)
	}
	chunks = append(chunks, memoryChunks...)
	return chunks, nil
}

func flattenSpans[T any](spans []domain.SampleSpan[T]) []T {
	var count int
	for _, span := range spans {
		count += len(span.Values)
	}
	out := make([]T, 0, count)
	for _, span := range spans {
		out = append(out, span.Values...)
	}
	return out
}

func (r *signalReadEngine) queryMergedInt16(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]int16, error) {
	chunks, err := r.collectChannelChunks(ctx, studyID, channelID, startIndex, endIndex)
	if err != nil {
		return nil, err
	}
	return flattenSpans(query.MergeChunkSpans(chunks, startIndex, endIndex, func(c domain.ColumnChunk) []int16 { return c.Samples })), nil
}

func (r *signalReadEngine) queryMergedInt24(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]int32, error) {
	chunks, err := r.collectChannelChunks(ctx, studyID, channelID, startIndex, endIndex)
	if err != nil {
		return nil, err
	}
	return flattenSpans(query.MergeChunkSpans(chunks, startIndex, endIndex, func(c domain.ColumnChunk) []int32 { return c.Samples24 })), nil
}

func (r *signalReadEngine) queryMergedFloat32(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]float32, error) {
	chunks, err := r.collectChannelChunks(ctx, studyID, channelID, startIndex, endIndex)
	if err != nil {
		return nil, err
	}
	return flattenSpans(query.MergeChunkSpans(chunks, startIndex, endIndex, func(c domain.ColumnChunk) []float32 { return c.Float32 })), nil
}

func (r *signalReadEngine) queryMergedFloat64(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]float64, error) {
	chunks, err := r.collectChannelChunks(ctx, studyID, channelID, startIndex, endIndex)
	if err != nil {
		return nil, err
	}
	return flattenSpans(query.MergeChunkSpans(chunks, startIndex, endIndex, func(c domain.ColumnChunk) []float64 { return c.Float64 })), nil
}

func (r *signalReadEngine) queryMergedInt64(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]int64, error) {
	chunks, err := r.collectChannelChunks(ctx, studyID, channelID, startIndex, endIndex)
	if err != nil {
		return nil, err
	}
	return flattenSpans(query.MergeChunkSpans(chunks, startIndex, endIndex, func(c domain.ColumnChunk) []int64 { return c.Int64 })), nil
}
