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

func TestWelchHannEndpoints(t *testing.T) {
	_, err := WelchPSD([]float64{1, 1}, 2, 1, 0, 0, 0)
	require.Error(t, err)
	for _, n := range []int{3, 4, 5, 8, 255, 256} {
		x := make([]float64, n)
		for i := range x {
			x[i] = 1
		}
		got, err := WelchPSD(x, float64(n), 1, 0, 0, 0)
		require.NoError(t, err)
		var sum float64
		for _, p := range got.Power {
			sum += p
		}
		require.InDelta(t, 1., sum, 1e-10)
		if n == 3 {
			require.InDelta(t, 2./3, got.Power[1], 1e-10)
		}
	}
}
