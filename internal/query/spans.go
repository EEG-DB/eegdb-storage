package query

import "github.com/eegdb/eegdb-storage/internal/domain"

// MergeChunkSpans overlays chunks oldest-to-newest and returns clipped,
// contiguous runs. A later value at the same sample index wins.
func MergeChunkSpans[T any](chunks []domain.ColumnChunk, startIndex, endIndex uint64, values func(domain.ColumnChunk) []T) []domain.SampleSpan[T] {
	return coalesceSampleSpans(overlayChunks(chunks, startIndex, endIndex, values))
}

// MergeChunkValues copies the overlaid samples into an owned flat result.
// Skip the intermediate coalescing copy when callers do not need gap indices.
func MergeChunkValues[T any](chunks []domain.ColumnChunk, startIndex, endIndex uint64, values func(domain.ColumnChunk) []T) []T {
	out, _ := mergeIndexed(chunks, startIndex, endIndex, values, false)
	return out
}

// MergeIndexed preserves span positions without copying the values twice.
func MergeIndexed[T any](chunks []domain.ColumnChunk, startIndex, endIndex uint64, values func(domain.ColumnChunk) []T) ([]T, []domain.IndexRange) {
	return mergeIndexed(chunks, startIndex, endIndex, values, true)
}

func mergeIndexed[T any](chunks []domain.ColumnChunk, startIndex, endIndex uint64, values func(domain.ColumnChunk) []T, indexed bool) ([]T, []domain.IndexRange) {
	var ranges []domain.IndexRange
	spans := overlayChunks(chunks, startIndex, endIndex, values)
	var count int
	for _, span := range spans {
		count += len(span.Values)
		if indexed {
			end := span.StartIndex + uint64(len(span.Values))
			if n := len(ranges); n > 0 && ranges[n-1].End == span.StartIndex {
				ranges[n-1].End = end
			} else {
				ranges = append(ranges, domain.IndexRange{Start: span.StartIndex, End: end})
			}
		}
	}
	out := make([]T, 0, count)
	for _, span := range spans {
		out = append(out, span.Values...)
	}
	return out, ranges
}

func overlayChunks[T any](chunks []domain.ColumnChunk, startIndex, endIndex uint64, values func(domain.ColumnChunk) []T) []domain.SampleSpan[T] {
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
	return spans
}

// overlaySampleSpan applies one newer span over sorted, non-overlapping older
// spans. Work is proportional to the number of chunk boundaries, not samples.
func overlaySampleSpan[T any](spans []domain.SampleSpan[T], newer domain.SampleSpan[T]) []domain.SampleSpan[T] {
	if len(newer.Values) == 0 {
		return spans
	}
	newStart := newer.StartIndex
	newEnd := newStart + uint64(len(newer.Values))
	if len(spans) == 0 || spans[len(spans)-1].StartIndex+uint64(len(spans[len(spans)-1].Values)) <= newStart {
		return append(spans, newer)
	}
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
