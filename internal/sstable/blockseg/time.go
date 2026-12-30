package blockseg

import (
	"math"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
)

const microsPerSecond = 1_000_000

// TimedSpan is a contiguous sample range assigned to one wall-clock-relative
// block window. WindowStartUS is measured from the beginning of the Study.
type TimedSpan struct {
	Span
	WindowStartUS uint64
}

// FirstSampleAtOrAfterTime returns the first sample index whose nominal sample
// time is not earlier than timeUS.
func FirstSampleAtOrAfterTime(timeUS uint64, sampleRate float64) uint64 {
	if sampleRate <= 0 {
		sampleRate = 512
	}
	return uint64(math.Ceil(float64(timeUS)*sampleRate/microsPerSecond - 1e-12))
}

// SampleTimeUS returns the nominal time of a sample index relative to Study
// start. Flooring keeps every sample in exactly one half-open time window.
func SampleTimeUS(sampleIndex uint64, sampleRate float64) uint64 {
	if sampleRate <= 0 {
		sampleRate = 512
	}
	return uint64(math.Floor(float64(sampleIndex) * microsPerSecond / sampleRate))
}

// TimeSpansFromRange splits [start,start+total) at unified time-window
// boundaries while retaining per-channel sample indices.
func TimeSpansFromRange(start uint64, total int, windowDurationMs uint32, sampleRate float64) []TimedSpan {
	if total <= 0 {
		return nil
	}
	if windowDurationMs == 0 {
		windowDurationMs = domain.DefaultWindowDurationMs
	}
	windowUS := uint64(windowDurationMs) * 1000
	end := start + uint64(total)
	current := start
	var spans []TimedSpan
	for current < end {
		currentTime := SampleTimeUS(current, sampleRate)
		windowStart := currentTime / windowUS * windowUS
		nextWindow := windowStart + windowUS
		nextIndex := FirstSampleAtOrAfterTime(nextWindow, sampleRate)
		if nextIndex <= current {
			nextIndex = current + 1
		}
		if nextIndex > end {
			nextIndex = end
		}
		spans = append(spans, TimedSpan{
			Span:          Span{Start: current, Count: nextIndex - current},
			WindowStartUS: windowStart,
		})
		current = nextIndex
	}
	return spans
}
