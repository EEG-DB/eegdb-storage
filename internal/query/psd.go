package query

import (
	"fmt"
	"math"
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

// WelchPSD computes a one-sided Welch PSD using a Hann window. It intentionally
// avoids external FFT dependencies; callers should keep windows modest.
func WelchPSD(samples []float64, sampleRate, windowSec, overlap, fmin, fmax float64) (PSDResult, error) {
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
	segments := 0
	for start := 0; start+windowSize <= len(samples); start += step {
		segmentPSD(samples[start:start+windowSize], window, sampleRate, windowEnergy, power)
		segments++
	}
	if segments == 0 {
		return PSDResult{}, fmt.Errorf("no PSD segments")
	}
	for i := range power {
		power[i] /= float64(segments)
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

func segmentPSD(samples, window []float64, sampleRate, windowEnergy float64, accum []float64) {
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
