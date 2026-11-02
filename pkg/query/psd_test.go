package query

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWelchPSDBandPower(t *testing.T) {
	const sampleRate = 100.0
	samples := make([]float64, 200)
	for i := range samples {
		tsec := float64(i) / sampleRate
		samples[i] = math.Sin(2 * math.Pi * 10 * tsec)
	}

	got, err := WelchPSD(samples, sampleRate, 1, 0.5, 0, 50)
	require.NoError(t, err)
	require.NotEmpty(t, got.Frequencies)
	require.NotEmpty(t, got.Power)
	assert.Greater(t, got.Bands["alpha"].Power, got.Bands["theta"].Power)
	assert.Greater(t, got.Bands["alpha"].Power, got.Bands["beta"].Power)
}
