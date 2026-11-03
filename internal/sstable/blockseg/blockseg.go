package blockseg

import "math"

// Span is a contiguous sample index range [Start, Start+Count).
type Span struct {
	Start uint64
	Count uint64
}

// MaxSamples converts max block duration (ms) and sample rate (Hz) to a sample cap.
func MaxSamples(maxBlockMs uint32, sampleRate float64) uint64 {
	if maxBlockMs == 0 {
		return math.MaxUint64
	}
	if sampleRate <= 0 {
		sampleRate = 512
	}
	n := math.Ceil(float64(maxBlockMs) / 1000.0 * sampleRate)
	if n <= 0 {
		return 1
	}
	return uint64(n)
}

// SpansFromIndices groups sorted sample indices into contiguous runs. Each run is
// split into segments of at most maxCount samples. A gap (index[i+1] != index[i]+1)
// starts a new run.
func SpansFromIndices(sorted []uint64, maxCount uint64) []Span {
	if len(sorted) == 0 {
		return nil
	}
	if maxCount == 0 {
		maxCount = math.MaxUint64
	}

	var spans []Span
	runStart := sorted[0]
	runEnd := sorted[0]

	closeRun := func() {
		runLen := runEnd - runStart + 1
		for off := uint64(0); off < runLen; off += maxCount {
			n := maxCount
			if off+n > runLen {
				n = runLen - off
			}
			spans = append(spans, Span{Start: runStart + off, Count: n})
		}
	}

	for i := 1; i < len(sorted); i++ {
		if sorted[i] == runEnd+1 {
			runEnd = sorted[i]
			continue
		}
		closeRun()
		runStart = sorted[i]
		runEnd = sorted[i]
	}
	closeRun()
	return spans
}

// SpansFromRange splits a dense contiguous range [start, start+total) into segments
// of at most maxCount samples (no gap detection).
func SpansFromRange(start uint64, total int, maxCount uint64) []Span {
	if total <= 0 {
		return nil
	}
	if maxCount == 0 {
		maxCount = math.MaxUint64
	}
	var spans []Span
	remaining := uint64(total)
	off := uint64(0)
	for remaining > 0 {
		n := maxCount
		if n > remaining {
			n = remaining
		}
		spans = append(spans, Span{Start: start + off, Count: n})
		off += n
		remaining -= n
	}
	return spans
}
