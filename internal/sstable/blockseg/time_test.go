package blockseg

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTimeSpansAlignDifferentSampleRates(t *testing.T) {
	slow := TimeSpansFromRange(0, 500, 1000, 250)
	fast := TimeSpansFromRange(0, 2000, 1000, 1000)
	assert.Len(t, slow, 2)
	assert.Len(t, fast, 2)
	assert.Equal(t, uint64(0), slow[0].WindowStartUS)
	assert.Equal(t, uint64(1_000_000), slow[1].WindowStartUS)
	assert.Equal(t, slow[0].WindowStartUS, fast[0].WindowStartUS)
	assert.Equal(t, slow[1].WindowStartUS, fast[1].WindowStartUS)
	assert.Equal(t, uint64(250), slow[0].Count)
	assert.Equal(t, uint64(1000), fast[0].Count)
}

func TestTimeSpansHandleNonIntegralSampleRate(t *testing.T) {
	spans := TimeSpansFromRange(0, 501, 1000, 250.5)
	assert.Len(t, spans, 2)
	assert.Equal(t, uint64(251), spans[0].Count)
	assert.Equal(t, uint64(250), spans[1].Count)
	assert.Equal(t, uint64(1_000_000), spans[1].WindowStartUS)
}
