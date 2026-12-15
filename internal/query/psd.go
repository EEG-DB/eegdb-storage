package query

import (
	"fmt"
	"math"

	"gonum.org/v1/gonum/dsp/fourier"
)

// PSDResult contains Welch PSD output and EEG band power summaries.
type PSDResult struct {
	Frequencies []float64       `json:"freqs"`
	Power       []float64       `json:"power"`
	Bands       map[string]Band `json:"bands"`
	WindowSize  int             `json:"window_size"`
	Overlap     float64         `json:"overlap"`
	SampleRate  float64         `json:"sample_rate"`
}

// Band summarizes power over a named frequency range.
type Band struct {
	FMin  float64 `json:"fmin"`
	FMax  float64 `json:"fmax"`
	Power float64 `json:"power"`
}

// WelchPSD computes a one-sided Welch PSD using a Hann window.
func WelchPSD(samples []float64, sampleRate, windowSec, overlap, fmin, fmax float64) (PSDResult, error) {
	for _, v := range []float64{sampleRate, windowSec, overlap, fmin, fmax} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return PSDResult{}, fmt.Errorf("non-finite PSD parameters")
		}
	}
	for _, v := range samples {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return PSDResult{}, fmt.Errorf("non-finite PSD samples")
		}
	}
	if sampleRate <= 0 {
		return PSDResult{}, fmt.Errorf("sample_rate must be > 0")
	}
	if len(samples) < 2 {
		return PSDResult{}, fmt.Errorf("at least two samples are required")
	}
	if windowSec <= 0 {
		windowSec = 2
	}
	if overlap < 0 || overlap >= 1 {
		return PSDResult{}, fmt.Errorf("overlap must be >= 0 and < 1")
	}
	windowSize := int(math.Round(windowSec * sampleRate))
	if windowSize < 2 {
		windowSize = len(samples)
	}
	if windowSize > len(samples) {
		windowSize = len(samples)
	}
	step := int(math.Round(float64(windowSize) * (1 - overlap)))
	if step < 1 {
		step = 1
	}
	bins := windowSize/2 + 1
	power := make([]float64, bins)
	freqs := make([]float64, bins)
	for k := range freqs {
		freqs[k] = float64(k) * sampleRate / float64(windowSize)
	}

	window := hann(windowSize)
	windowEnergy := 0.0
	for _, w := range window {
		windowEnergy += w * w
	}
	if windowEnergy <= 0 || math.IsNaN(windowEnergy) {
		return PSDResult{}, fmt.Errorf("Hann window has zero energy for %d samples", windowSize)
	}
	fft := fourier.NewFFT(windowSize)
	values := make([]float64, windowSize)
	spectrum := make([]complex128, bins)
	segments := 0
	for start := 0; start+windowSize <= len(samples); start += step {
		for i, w := range window {
			values[i] = samples[start+i] * w
		}
		fft.Coefficients(spectrum, values)
		for k, c := range spectrum {
			p := (real(c)*real(c) + imag(c)*imag(c)) / (sampleRate * windowEnergy)
			if k > 0 && 2*k < windowSize {
				p *= 2
			}
			power[k] += p
		}
		segments++
	}
	if segments == 0 {
		return PSDResult{}, fmt.Errorf("no PSD segments")
	}
	for i := range power {
		power[i] /= float64(segments)
		if math.IsNaN(power[i]) || math.IsInf(power[i], 0) {
			return PSDResult{}, fmt.Errorf("PSD overflow")
		}
	}

	freqs, power = filterFrequencyRange(freqs, power, fmin, fmax)
	return PSDResult{
		Frequencies: freqs,
		Power:       power,
		Bands:       bandPower(freqs, power),
		WindowSize:  windowSize,
		Overlap:     overlap,
		SampleRate:  sampleRate,
	}, nil
}

func hann(n int) []float64 {
	out := make([]float64, n)
	if n == 1 {
		out[0] = 1
		return out
	}
	for i := range out {
		out[i] = 0.5 * (1 - math.Cos(2*math.Pi*float64(i)/float64(n-1)))
	}
	return out
}

func filterFrequencyRange(freqs, power []float64, fmin, fmax float64) ([]float64, []float64) {
	if fmin <= 0 && fmax <= 0 {
		return freqs, power
	}
	outFreqs := make([]float64, 0, len(freqs))
	outPower := make([]float64, 0, len(power))
	for i, f := range freqs {
		if fmin > 0 && f < fmin {
			continue
		}
		if fmax > 0 && f > fmax {
			continue
		}
		outFreqs = append(outFreqs, f)
		outPower = append(outPower, power[i])
	}
	return outFreqs, outPower
}

func bandPower(freqs, power []float64) map[string]Band {
	ranges := map[string][2]float64{
		"delta": {0.5, 4},
		"theta": {4, 8},
		"alpha": {8, 13},
		"beta":  {13, 30},
		"gamma": {30, 80},
	}
	out := make(map[string]Band, len(ranges))
	for name, r := range ranges {
		out[name] = Band{FMin: r[0], FMax: r[1], Power: integrateBand(freqs, power, r[0], r[1])}
	}
	return out
}

func integrateBand(freqs, power []float64, fmin, fmax float64) float64 {
	total := 0.0
	for i, f := range freqs {
		if f < fmin || f >= fmax {
			continue
		}
		width := 1.0
		if len(freqs) > 1 {
			if i == 0 {
				width = freqs[1] - freqs[0]
			} else {
				width = freqs[i] - freqs[i-1]
			}
		}
		total += power[i] * width
	}
	return total
}
