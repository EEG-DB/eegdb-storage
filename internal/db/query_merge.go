package db

import (
	"context"
	"fmt"
	"sort"
	"sync"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/query"
)

type channelChunkReader interface {
	ReadChannelChunksByIndex(channelID uint16, startIndex, endIndex uint64) ([]domain.ColumnChunk, error)
	Close() error
}

type signalReadEngine struct {
	sstableReadMu     *sync.RWMutex
	snapshotMemory    func(studyID string, channelID uint16, lo, hi uint64) []domain.ColumnChunk
	loadRangeRefs     func(context.Context, string, uint64, uint64) ([]domain.SSTableRef, bool, error)
	loadSSTableRefs   func(context.Context, string) ([]domain.SSTableRef, bool, error)
	openSSTableReader func(context.Context, domain.SSTableRef) (channelChunkReader, error)
}

// collectChannelChunks returns storage generations oldest-to-newest. Applying
// them in this order gives retries in newer SSTables/MemTables last-write-wins
// behavior while retaining each chunk's real sample indices.
func (r *signalReadEngine) collectChannelChunks(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]domain.ColumnChunk, error) {
	return r.collectChunks(ctx, studyID, channelID, startIndex, endIndex, nil)
}

func (r *signalReadEngine) collectChunks(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64, ranges map[uint16]domain.IndexRange) ([]domain.ColumnChunk, error) {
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
	var memoryChunks []domain.ColumnChunk
	if ranges == nil {
		memoryChunks = r.snapshotMemory(studyID, channelID, startIndex, endIndex)
	} else {
		for id := range ranges {
			memoryChunks = append(memoryChunks, r.snapshotMemory(studyID, id, ranges[id].Start, ranges[id].End)...)
		}
	}
	var refs []domain.SSTableRef
	var mixedRates bool
	var err error
	if r.loadRangeRefs != nil {
		refs, mixedRates, err = r.loadRangeRefs(ctx, studyID, startIndex, endIndex)
	} else {
		refs, mixedRates, err = r.loadSSTableRefs(ctx, studyID)
	}
	if err != nil {
		return nil, err
	}
	if len(refs) > 1 {
		sort.SliceStable(refs, func(i, j int) bool { return domain.SSTableRefLess(refs[i], refs[j]) })
	}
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
		var decoded []domain.ColumnChunk
		var readErr error
		if ranges == nil {
			decoded, readErr = reader.ReadChannelChunksByIndex(channelID, startIndex, endIndex)
		} else {
			decoded, readErr = readBatch(reader, ranges)
		}
		reader.Close()
		if readErr != nil {
			if ranges != nil {
				return nil, fmt.Errorf("read SSTable %s: %w", ref.FilePath, readErr)
			}
			return nil, fmt.Errorf("read SSTable %s channel %d: %w", ref.FilePath, channelID, readErr)
		}
		chunks = append(chunks, decoded...)
	}
	chunks = append(chunks, memoryChunks...)
	return chunks, nil
}

func (r *signalReadEngine) queryMergedInt16(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]int16, error) {
	chunks, err := r.collectChannelChunks(ctx, studyID, channelID, startIndex, endIndex)
	if err != nil {
		return nil, err
	}
	return takeValues(chunks, startIndex, endIndex, func(c domain.ColumnChunk) []int16 { return c.Samples }), nil
}

func (r *signalReadEngine) queryMergedInt24(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]int32, error) {
	chunks, err := r.collectChannelChunks(ctx, studyID, channelID, startIndex, endIndex)
	if err != nil {
		return nil, err
	}
	return takeValues(chunks, startIndex, endIndex, func(c domain.ColumnChunk) []int32 { return c.Samples24 }), nil
}

func (r *signalReadEngine) queryMergedFloat32(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]float32, error) {
	chunks, err := r.collectChannelChunks(ctx, studyID, channelID, startIndex, endIndex)
	if err != nil {
		return nil, err
	}
	return takeValues(chunks, startIndex, endIndex, func(c domain.ColumnChunk) []float32 { return c.Float32 }), nil
}

func (r *signalReadEngine) queryMergedFloat64(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]float64, error) {
	chunks, err := r.collectChannelChunks(ctx, studyID, channelID, startIndex, endIndex)
	if err != nil {
		return nil, err
	}
	return takeValues(chunks, startIndex, endIndex, func(c domain.ColumnChunk) []float64 { return c.Float64 }), nil
}

func (r *signalReadEngine) queryMergedInt64(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]int64, error) {
	chunks, err := r.collectChannelChunks(ctx, studyID, channelID, startIndex, endIndex)
	if err != nil {
		return nil, err
	}
	return takeValues(chunks, startIndex, endIndex, func(c domain.ColumnChunk) []int64 { return c.Int64 }), nil
}

func readBatch(reader channelChunkReader, ranges map[uint16]domain.IndexRange) ([]domain.ColumnChunk, error) {
	if batch, ok := reader.(interface {
		ReadChannelsByIndex(map[uint16]domain.IndexRange) ([]domain.ColumnChunk, error)
	}); ok {
		return batch.ReadChannelsByIndex(ranges)
	}
	var out []domain.ColumnChunk
	for id, span := range ranges {
		v, err := reader.ReadChannelChunksByIndex(id, span.Start, span.End)
		if err != nil {
			return nil, err
		}
		out = append(out, v...)
	}
	return out, nil
}

// QueryChannelsByIndex reads each requested [Start,End) on its own sample
// clock. As with QueryChannelByIndex gaps are omitted from the packed values and preserved in Spans. Channels with no
// matching samples are absent from the result.
func (db *Database) QueryChannelsByIndex(ctx context.Context, studyID string, ranges map[uint16]domain.IndexRange) (map[uint16]domain.SampleBatch, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	lo, hi := ^uint64(0), uint64(0)
	for _, span := range ranges {
		if span.Start < span.End {
			lo = min(lo, span.Start)
			hi = max(hi, span.End)
		}
	}
	chunks, err := db.signalReads.collectChunks(ctx, studyID, 0, lo, hi, ranges)
	if err != nil {
		return nil, err
	}
	return mergeBatches(ctx, chunks, ranges)
}
func mergeBatches(ctx context.Context, chunks []domain.ColumnChunk, ranges map[uint16]domain.IndexRange) (map[uint16]domain.SampleBatch, error) {
	grouped := make(map[uint16][]domain.ColumnChunk, len(ranges))
	for _, c := range chunks {
		grouped[c.ChannelID] = append(grouped[c.ChannelID], c)
	}
	out := make(map[uint16]domain.SampleBatch, len(grouped))
	for id, group := range grouped {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		span := ranges[id]
		if span.Start >= span.End {
			continue
		}
		v := domain.SampleBatch{DataType: group[0].DataType}
		switch v.DataType {
		case domain.DataTypeADC_RAW_INT16:
			v.Int16, v.Spans = takeIndexed(group, span.Start, span.End, func(c domain.ColumnChunk) []int16 { return c.Samples })
		case domain.DataTypeADC_RAW_INT24:
			v.Int24, v.Spans = takeIndexed(group, span.Start, span.End, func(c domain.ColumnChunk) []int32 { return c.Samples24 })
		case domain.DataTypeFLOAT32:
			v.Float32, v.Spans = takeIndexed(group, span.Start, span.End, func(c domain.ColumnChunk) []float32 { return c.Float32 })
		case domain.DataTypeFLOAT64:
			v.Float64, v.Spans = takeIndexed(group, span.Start, span.End, func(c domain.ColumnChunk) []float64 { return c.Float64 })
		case domain.DataTypeINT64:
			v.Int64, v.Spans = takeIndexed(group, span.Start, span.End, func(c domain.ColumnChunk) []int64 { return c.Int64 })
		default:
			return nil, fmt.Errorf("channel %d: unsupported data type %d", id, v.DataType)
		}
		if v.Count() > 0 {
			out[id] = v
		}
	}
	return out, nil
}

// Only use this path for owned decoder output and private MemTable snapshots.
// Keep the general merge helpers copy-preserving for borrowed inputs.
func takeSingle[T any](chunks []domain.ColumnChunk, lo, hi uint64, values func(domain.ColumnChunk) []T) []T {
	if len(chunks) != 1 || chunks[0].StartIndex < lo || chunks[0].StartIndex >= hi {
		return nil
	}
	v := values(chunks[0])
	if uint64(len(v)) > hi-chunks[0].StartIndex {
		return nil
	}
	return v[:len(v):len(v)]
}

func takeValues[T any](chunks []domain.ColumnChunk, lo, hi uint64, values func(domain.ColumnChunk) []T) []T {
	if v := takeSingle(chunks, lo, hi, values); len(v) > 0 {
		return v
	}
	return query.MergeChunkValues(chunks, lo, hi, values)
}

func takeIndexed[T any](chunks []domain.ColumnChunk, lo, hi uint64, values func(domain.ColumnChunk) []T) ([]T, []domain.IndexRange) {
	if v := takeSingle(chunks, lo, hi, values); len(v) > 0 {
		start := chunks[0].StartIndex
		return v, []domain.IndexRange{{Start: start, End: start + uint64(len(v))}}
	}
	return query.MergeIndexed(chunks, lo, hi, values)
}
