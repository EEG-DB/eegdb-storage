package blockseg

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSpansFromIndicesSingleRunUnderMax(t *testing.T) {
	indices := []uint64{0, 1, 2, 3, 4}
	spans := SpansFromIndices(indices, 10)
	assert.Equal(t, []Span{{Start: 0, Count: 5}}, spans)
}

func TestSpansFromIndicesSingleRunOverMax(t *testing.T) {
	indices := []uint64{0, 1, 2, 3, 4}
	spans := SpansFromIndices(indices, 3)
	assert.Equal(t, []Span{{Start: 0, Count: 3}, {Start: 3, Count: 2}}, spans)
}

func TestSpansFromIndicesGapStartsNewRun(t *testing.T) {
	indices := []uint64{0, 1, 2, 10, 11}
	spans := SpansFromIndices(indices, 100)
	assert.Equal(t, []Span{{Start: 0, Count: 3}, {Start: 10, Count: 2}}, spans)
}

func TestSpansFromRange(t *testing.T) {
	spans := SpansFromRange(100, 5, 2)
	assert.Equal(t, []Span{{Start: 100, Count: 2}, {Start: 102, Count: 2}, {Start: 104, Count: 1}}, spans)
}

func TestMaxSamples(t *testing.T) {
	assert.Equal(t, uint64(5120), MaxSamples(10000, 512))
	assert.Equal(t, uint64(512), MaxSamples(1000, 0))
}
