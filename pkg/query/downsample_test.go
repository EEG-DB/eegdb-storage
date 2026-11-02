package query

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDownsampleInt16Mean(t *testing.T) {
	samples := []int16{0, 2, 4, 6, 8, 10, 12, 14}
	got, err := DownsampleInt16(samples, 4, "mean")
	require.NoError(t, err)
	assert.Equal(t, []int16{3, 11}, got)
}
