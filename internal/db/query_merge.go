package db

import (
	"context"
	"fmt"
	"sort"
	"sync"

	"github.com/eegdb/eegdb-storage/internal/domain"
)

type channelChunkReader interface {
	ReadChannelChunksByIndex(channelID uint16, startIndex, endIndex uint64) ([]domain.ColumnChunk, error)
	Close() error
}

type signalReadEngine struct {
	sstableReadMu     *sync.RWMutex
	snapshotMemory    func(studyID string, channelID uint16) []domain.ColumnChunk
	loadSSTableRefs   func(context.Context, string) ([]domain.SSTableRef, error)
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
	refs, err := r.loadSSTableRefs(ctx, studyID)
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
		if ref.IndexRange.End > 0 && (ref.IndexRange.End <= startIndex || ref.IndexRange.Start >= endIndex) {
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

func mergeChunkSpans[T any](chunks []domain.ColumnChunk, startIndex, endIndex uint64, values func(domain.ColumnChunk) []T) []domain.SampleSpan[T] {
	var spans []domain.SampleSpan[T]
	for _, chunk := range chunks {
		chunkValues := values(chunk)
		if len(chunkValues) == 0 {
			continue
		}
		chunkEnd := chunk.StartIndex + uint64(len(chunkValues))
		if chunkEnd < chunk.StartIndex {
			chunkEnd = ^uint64(0)
		}
		if chunkEnd <= startIndex || chunk.StartIndex >= endIndex {
			continue
		}
		clippedStart := chunk.StartIndex
		if clippedStart < startIndex {
			chunkValues = chunkValues[int(startIndex-clippedStart):]
			clippedStart = startIndex
		}
		if uint64(len(chunkValues)) > endIndex-clippedStart {
			chunkValues = chunkValues[:int(endIndex-clippedStart)]
		}
		spans = overlaySampleSpan(spans, domain.SampleSpan[T]{StartIndex: clippedStart, Values: chunkValues})
	}
	return coalesceSampleSpans(spans)
}

// overlaySampleSpan applies one newer span over sorted, non-overlapping older
// spans. Work is proportional to the number of chunk boundaries, not samples.
func overlaySampleSpan[T any](spans []domain.SampleSpan[T], newer domain.SampleSpan[T]) []domain.SampleSpan[T] {
	if len(newer.Values) == 0 {
		return spans
	}
	newStart := newer.StartIndex
	newEnd := newStart + uint64(len(newer.Values))
	out := make([]domain.SampleSpan[T], 0, len(spans)+1)
	inserted := false
	for _, current := range spans {
		currentEnd := current.StartIndex + uint64(len(current.Values))
		switch {
		case currentEnd <= newStart:
			out = append(out, current)
		case newEnd <= current.StartIndex:
			if !inserted {
				out = append(out, newer)
				inserted = true
			}
			out = append(out, current)
		default:
			if current.StartIndex < newStart {
				out = append(out, domain.SampleSpan[T]{
					StartIndex: current.StartIndex,
					Values:     current.Values[:int(newStart-current.StartIndex)],
				})
			}
			if !inserted {
				out = append(out, newer)
				inserted = true
			}
			if currentEnd > newEnd {
				out = append(out, domain.SampleSpan[T]{
					StartIndex: newEnd,
					Values:     current.Values[int(newEnd-current.StartIndex):],
				})
			}
		}
	}
	if !inserted {
		out = append(out, newer)
	}
	return out
}

func coalesceSampleSpans[T any](spans []domain.SampleSpan[T]) []domain.SampleSpan[T] {
	if len(spans) < 2 {
		return spans
	}
	out := make([]domain.SampleSpan[T], 0, len(spans))
	for start := 0; start < len(spans); {
		end := start + 1
		total := len(spans[start].Values)
		nextIndex := spans[start].StartIndex + uint64(total)
		for end < len(spans) && spans[end].StartIndex == nextIndex {
			total += len(spans[end].Values)
			nextIndex += uint64(len(spans[end].Values))
			end++
		}
		if end == start+1 {
			out = append(out, spans[start])
		} else {
			values := make([]T, 0, total)
			for i := start; i < end; i++ {
				values = append(values, spans[i].Values...)
			}
			out = append(out, domain.SampleSpan[T]{StartIndex: spans[start].StartIndex, Values: values})
		}
		start = end
	}
	return out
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
	return flattenSpans(mergeChunkSpans(chunks, startIndex, endIndex, func(c domain.ColumnChunk) []int16 { return c.Samples })), nil
}

func (r *signalReadEngine) queryMergedInt24(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]int32, error) {
	chunks, err := r.collectChannelChunks(ctx, studyID, channelID, startIndex, endIndex)
	if err != nil {
		return nil, err
	}
	return flattenSpans(mergeChunkSpans(chunks, startIndex, endIndex, func(c domain.ColumnChunk) []int32 { return c.Samples24 })), nil
}

func (r *signalReadEngine) queryMergedFloat32(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]float32, error) {
	chunks, err := r.collectChannelChunks(ctx, studyID, channelID, startIndex, endIndex)
	if err != nil {
		return nil, err
	}
	return flattenSpans(mergeChunkSpans(chunks, startIndex, endIndex, func(c domain.ColumnChunk) []float32 { return c.Float32 })), nil
}

func (r *signalReadEngine) queryMergedFloat64(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]float64, error) {
	chunks, err := r.collectChannelChunks(ctx, studyID, channelID, startIndex, endIndex)
	if err != nil {
		return nil, err
	}
	return flattenSpans(mergeChunkSpans(chunks, startIndex, endIndex, func(c domain.ColumnChunk) []float64 { return c.Float64 })), nil
}

func (r *signalReadEngine) queryMergedInt64(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]int64, error) {
	chunks, err := r.collectChannelChunks(ctx, studyID, channelID, startIndex, endIndex)
	if err != nil {
		return nil, err
	}
	return flattenSpans(mergeChunkSpans(chunks, startIndex, endIndex, func(c domain.ColumnChunk) []int64 { return c.Int64 })), nil
}
