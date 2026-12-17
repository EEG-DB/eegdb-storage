package query

import "github.com/EEG-DB/eegdb-storage/internal/domain"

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
	if startIndex >= endIndex {
		return nil
	}
	var runs [][]domain.SampleSpan[T]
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
		if n := len(spans); n > 0 && spanEnd(spans[n-1]) > clippedStart {
			runs = append(runs, spans)
			spans = nil
		}
		spans = append(spans, domain.SampleSpan[T]{StartIndex: clippedStart, Values: chunkValues})
	}
	if len(runs) == 0 {
		return spans
	}
	runs = append(runs, spans)
	// Merge neighboring generations in pairs. Each level processes at most
	// twice the input boundary count, even for reverse-ordered point writes.
	for len(runs) > 1 {
		next := runs[:0]
		for len(runs) >= 2 {
			next = append(next, overlayRuns(runs[0], runs[1]))
			runs = runs[2:]
		}
		runs = append(next, runs...)
	}
	return runs[0]
}

func spanEnd[T any](s domain.SampleSpan[T]) uint64 {
	return s.StartIndex + uint64(len(s.Values))
}

// Both inputs are sorted, non-overlapping runs. Keep the older fragments
// outside each newer interval, borrowing sample slices until final assembly.
func overlayRuns[T any](older, newer []domain.SampleSpan[T]) []domain.SampleSpan[T] {
	out := make([]domain.SampleSpan[T], 0, len(older)+len(newer))
	for _, n := range newer {
		for len(older) > 0 && spanEnd(older[0]) <= n.StartIndex {
			out = append(out, older[0])
			older = older[1:]
		}
		end := spanEnd(n)
		for len(older) > 0 && older[0].StartIndex < end {
			o := older[0]
			if o.StartIndex < n.StartIndex {
				out = append(out, domain.SampleSpan[T]{StartIndex: o.StartIndex, Values: o.Values[:n.StartIndex-o.StartIndex]})
			}
			if spanEnd(o) > end {
				older[0] = domain.SampleSpan[T]{StartIndex: end, Values: o.Values[end-o.StartIndex:]}
				break
			}
			older = older[1:]
		}
		out = append(out, n)
	}
	return append(out, older...)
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
