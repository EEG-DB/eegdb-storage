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

// Direct DFT oracle for the FFT implementation.
func referencePSD(samples, window []float64, sampleRate, windowEnergy float64, accum []float64) {
	n := len(samples)
	for k := range accum {
		var real, imag float64
		for t, sample := range samples {
			angle := -2 * math.Pi * float64(k*t) / float64(n)
			v := sample * window[t]
			real += v * math.Cos(angle)
			imag += v * math.Sin(angle)
		}
		p := (real*real + imag*imag) / (sampleRate * windowEnergy)
		if k > 0 && 2*k < n {
			p *= 2
		}
		accum[k] += p
	}
}

func TestFFTMatchesDirectWelch(t *testing.T) {
	for _, n := range []int{7, 8, 125, 250, 256, 513} {
		x := make([]float64, 2*n)
		for i := range x {
			x[i] = math.Sin(float64(i)*0.31) + float64(i%11)
		}
		got, err := WelchPSD(x, float64(n), 1, 0.5, 0, 0)
		require.NoError(t, err)
		window := hann(n)
		var energy float64
		for _, w := range window {
			energy += w * w
		}
		want := make([]float64, n/2+1)
		segments := 0
		for i := 0; i+n <= len(x); i += (n + 1) / 2 {
			referencePSD(x[i:i+n], window, float64(n), energy, want)
			segments++
		}
		for i := range want {
			want[i] /= float64(segments)
		}
		require.InDeltaSlice(t, want, got.Power, 1e-10)
	}
	_, err := WelchPSD([]float64{0, math.NaN(), 0}, 3, 1, 0, 0, 0)
	require.Error(t, err)
}
