package quality

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/query"
)

const (
	BasicDetectorAlgorithm = "basic_int16_quality"
	BasicDetectorVersion   = "v1"
)

// DetectorOptions controls the conservative rule-based quality detector.
type DetectorOptions struct {
	WindowSamples      int      `json:"window_samples"`
	FlatlineMinSamples int      `json:"flatline_min_samples"`
	FlatlineMaxDelta   int16    `json:"flatline_max_delta"`
	SaturationMargin   int16    `json:"saturation_margin"`
	SaturationRatio    float64  `json:"saturation_ratio"`
	HighAmplitudeAbs   int16    `json:"high_amplitude_abs"`
	SpikeDeltaAbs      int      `json:"spike_delta_abs"`
	BadChannelRatio    float64  `json:"bad_channel_ratio"`
	LineFrequency      float64  `json:"line_frequency"`
	LineNoiseWarnRatio float64  `json:"line_noise_warn_ratio"`
	LineNoiseBadRatio  float64  `json:"line_noise_bad_ratio"`
	LineNoiseBandHz    float64  `json:"line_noise_band_hz"`
	HighFreqMinHz      float64  `json:"high_freq_min_hz"`
	HighFreqMaxHz      float64  `json:"high_freq_max_hz"`
	HighFreqWarnRatio  float64  `json:"high_freq_warn_ratio"`
	HighFreqBadRatio   float64  `json:"high_freq_bad_ratio"`
	BlinkAmplitudeUV   float64  `json:"blink_amplitude_uv"`
	BlinkLowFreqRatio  float64  `json:"blink_low_freq_ratio"`
	BlinkChannels      []string `json:"blink_channels"`
}

// Normalize fills omitted options with defaults.
func (opts DetectorOptions) Normalize() DetectorOptions {
	defaults := DefaultDetectorOptions()
	if opts.WindowSamples == 0 {
		opts.WindowSamples = defaults.WindowSamples
	}
	if opts.FlatlineMinSamples == 0 {
		opts.FlatlineMinSamples = defaults.FlatlineMinSamples
	}
	if opts.FlatlineMaxDelta == 0 {
		opts.FlatlineMaxDelta = defaults.FlatlineMaxDelta
	}
	if opts.SaturationMargin == 0 {
		opts.SaturationMargin = defaults.SaturationMargin
	}
	if opts.SaturationRatio == 0 {
		opts.SaturationRatio = defaults.SaturationRatio
	}
	if opts.HighAmplitudeAbs == 0 {
		opts.HighAmplitudeAbs = defaults.HighAmplitudeAbs
	}
	if opts.SpikeDeltaAbs == 0 {
		opts.SpikeDeltaAbs = defaults.SpikeDeltaAbs
	}
	if opts.BadChannelRatio == 0 {
		opts.BadChannelRatio = defaults.BadChannelRatio
	}
	if opts.LineFrequency == 0 {
		opts.LineFrequency = defaults.LineFrequency
	}
	if opts.LineNoiseWarnRatio == 0 {
		opts.LineNoiseWarnRatio = defaults.LineNoiseWarnRatio
	}
	if opts.LineNoiseBadRatio == 0 {
		opts.LineNoiseBadRatio = defaults.LineNoiseBadRatio
	}
	if opts.LineNoiseBandHz == 0 {
		opts.LineNoiseBandHz = defaults.LineNoiseBandHz
	}
	if opts.HighFreqMinHz == 0 {
		opts.HighFreqMinHz = defaults.HighFreqMinHz
	}
	if opts.HighFreqMaxHz == 0 {
		opts.HighFreqMaxHz = defaults.HighFreqMaxHz
	}
	if opts.HighFreqWarnRatio == 0 {
		opts.HighFreqWarnRatio = defaults.HighFreqWarnRatio
	}
	if opts.HighFreqBadRatio == 0 {
		opts.HighFreqBadRatio = defaults.HighFreqBadRatio
	}
	if opts.BlinkAmplitudeUV == 0 {
		opts.BlinkAmplitudeUV = defaults.BlinkAmplitudeUV
	}
	if opts.BlinkLowFreqRatio == 0 {
		opts.BlinkLowFreqRatio = defaults.BlinkLowFreqRatio
	}
	if len(opts.BlinkChannels) == 0 {
		opts.BlinkChannels = append([]string(nil), defaults.BlinkChannels...)
	}
	return opts
}

// Validate rejects detector settings that would produce undefined or misleading output.
func (opts DetectorOptions) Validate() error {
	if opts.WindowSamples <= 0 {
		return fmt.Errorf("window_samples must be > 0")
	}
	if opts.FlatlineMinSamples <= 0 {
		return fmt.Errorf("flatline_min_samples must be > 0")
	}
	if opts.FlatlineMaxDelta < 0 {
		return fmt.Errorf("flatline_max_delta must be >= 0")
	}
	if opts.SaturationMargin < 0 {
		return fmt.Errorf("saturation_margin must be >= 0")
	}
	if opts.SaturationRatio < 0 || opts.SaturationRatio > 1 {
		return fmt.Errorf("saturation_ratio must be between 0 and 1")
	}
	if opts.HighAmplitudeAbs < 0 {
		return fmt.Errorf("high_amplitude_abs must be >= 0")
	}
	if opts.SpikeDeltaAbs < 0 {
		return fmt.Errorf("spike_delta_abs must be >= 0")
	}
	if opts.BadChannelRatio < 0 || opts.BadChannelRatio > 1 {
		return fmt.Errorf("bad_channel_ratio must be between 0 and 1")
	}
	if opts.LineFrequency < 0 {
		return fmt.Errorf("line_frequency must be >= 0")
	}
	if opts.LineNoiseWarnRatio < 0 || opts.LineNoiseBadRatio < 0 {
		return fmt.Errorf("line_noise ratios must be >= 0")
	}
	if opts.LineNoiseBadRatio > 0 && opts.LineNoiseWarnRatio > opts.LineNoiseBadRatio {
		return fmt.Errorf("line_noise_warn_ratio must be <= line_noise_bad_ratio")
	}
	if opts.LineNoiseBandHz < 0 {
		return fmt.Errorf("line_noise_band_hz must be >= 0")
	}
	if opts.HighFreqMinHz < 0 || opts.HighFreqMaxHz < 0 {
		return fmt.Errorf("high frequency bounds must be >= 0")
	}
	if opts.HighFreqMaxHz > 0 && opts.HighFreqMaxHz <= opts.HighFreqMinHz {
		return fmt.Errorf("high_freq_max_hz must be > high_freq_min_hz")
	}
	if opts.HighFreqWarnRatio < 0 || opts.HighFreqBadRatio < 0 {
		return fmt.Errorf("high frequency ratios must be >= 0")
	}
	if opts.HighFreqBadRatio > 0 && opts.HighFreqWarnRatio > opts.HighFreqBadRatio {
		return fmt.Errorf("high_freq_warn_ratio must be <= high_freq_bad_ratio")
	}
	if opts.BlinkAmplitudeUV < 0 {
		return fmt.Errorf("blink_amplitude_uv must be >= 0")
	}
	if opts.BlinkLowFreqRatio < 0 {
		return fmt.Errorf("blink_low_freq_ratio must be >= 0")
	}
	return nil
}

// DefaultDetectorOptions returns conservative defaults for raw int16 EEG.
func DefaultDetectorOptions() DetectorOptions {
	return DetectorOptions{
		WindowSamples:      512,
		FlatlineMinSamples: 128,
		FlatlineMaxDelta:   1,
		SaturationMargin:   128,
		SaturationRatio:    0.05,
		HighAmplitudeAbs:   30000,
		SpikeDeltaAbs:      20000,
		BadChannelRatio:    0.30,
		LineFrequency:      50,
		LineNoiseWarnRatio: 3,
		LineNoiseBadRatio:  6,
		LineNoiseBandHz:    1,
		HighFreqMinHz:      30,
		HighFreqMaxHz:      100,
		HighFreqWarnRatio:  0.5,
		HighFreqBadRatio:   1.0,
		BlinkAmplitudeUV:   150,
		BlinkLowFreqRatio:  2.5,
		BlinkChannels:      []string{"fp1", "fp2", "fpz", "af3", "af4", "af7", "af8", "fz"},
	}
}

// DetectInt16Channel detects basic bad-channel and dirty-segment annotations.
func DetectInt16Channel(studyID string, channel domain.ChannelDef, startIndex uint64, samples []int16, opts DetectorOptions) []domain.QualityAnnotation {
	if len(samples) == 0 {
		return nil
	}
	ch := channel.ChannelID
	var annotations []domain.QualityAnnotation

	for offset := 0; offset < len(samples); offset += opts.WindowSamples {
		end := offset + opts.WindowSamples
		if end > len(samples) {
			end = len(samples)
		}
		window := samples[offset:end]
		if len(window) == 0 {
			continue
		}
		spanStart := startIndex + uint64(offset)
		spanEnd := startIndex + uint64(end)
		if flatline, run := isFlatline(window, opts.FlatlineMaxDelta, opts.FlatlineMinSamples); flatline {
			annotations = append(annotations, annotation(studyID, &ch, spanStart, spanEnd, channel.SampleRate, domain.QualityTypeFlatline, domain.QualitySeverityUnusable, 0.95, map[string]interface{}{
				"longest_run_samples": run,
				"threshold_delta":     opts.FlatlineMaxDelta,
			}))
		}
		if ratio := saturationRatio(window, channel, opts.SaturationMargin); ratio >= opts.SaturationRatio {
			annotations = append(annotations, annotation(studyID, &ch, spanStart, spanEnd, channel.SampleRate, domain.QualityTypeSaturation, domain.QualitySeverityBad, clamp01(ratio), map[string]interface{}{
				"clipping_ratio": ratio,
				"margin":         opts.SaturationMargin,
				"digital_min":    channel.DigitalMin,
				"digital_max":    channel.DigitalMax,
			}))
		}
		if maxAbs := maxAbsInt16(window); opts.HighAmplitudeAbs > 0 && maxAbs >= int(opts.HighAmplitudeAbs) {
			annotations = append(annotations, annotation(studyID, &ch, spanStart, spanEnd, channel.SampleRate, domain.QualityTypeHighAmplitude, domain.QualitySeverityWarning, 0.85, map[string]interface{}{
				"max_abs":   maxAbs,
				"threshold": opts.HighAmplitudeAbs,
			}))
		}
		if maxDelta := maxDeltaAbs(window); opts.SpikeDeltaAbs > 0 && maxDelta >= opts.SpikeDeltaAbs {
			annotations = append(annotations, annotation(studyID, &ch, spanStart, spanEnd, channel.SampleRate, domain.QualityTypeSpike, domain.QualitySeverityWarning, 0.8, map[string]interface{}{
				"max_delta_abs": maxDelta,
				"threshold":     opts.SpikeDeltaAbs,
			}))
		}
		frequencyAnnotations := detectFrequencyIssues(studyID, channel, spanStart, spanEnd, window, opts)
		annotations = append(annotations, frequencyAnnotations...)
		if blink, metrics := detectBlinkLike(channel, window, opts); blink {
			annotations = append(annotations, annotation(studyID, &ch, spanStart, spanEnd, channel.SampleRate, domain.QualityTypeEyeBlink, domain.QualitySeverityBad, 0.85, metrics))
		}
	}

	if opts.BadChannelRatio > 0 {
		unusableOrBad := uint64(0)
		for _, a := range annotations {
			if a.Severity == domain.QualitySeverityBad || a.Severity == domain.QualitySeverityUnusable {
				unusableOrBad += a.EndIndex - a.StartIndex
			}
		}
		ratio := float64(unusableOrBad) / float64(len(samples))
		if ratio >= opts.BadChannelRatio {
			annotations = append(annotations, annotation(studyID, &ch, startIndex, startIndex+uint64(len(samples)), channel.SampleRate, domain.QualityTypeBadChannel, domain.QualitySeverityBad, clamp01(ratio), map[string]interface{}{
				"bad_segment_ratio": ratio,
				"threshold":         opts.BadChannelRatio,
			}))
		}
	}
	return annotations
}

func detectFrequencyIssues(studyID string, channel domain.ChannelDef, startIndex, endIndex uint64, samples []int16, opts DetectorOptions) []domain.QualityAnnotation {
	if channel.SampleRate <= 0 || len(samples) < 4 {
		return nil
	}
	values := int16ToFloat64(samples, channel)
	psd, err := query.WelchPSD(values, channel.SampleRate, float64(len(samples))/channel.SampleRate, 0, 0, channel.SampleRate/2)
	if err != nil {
		return nil
	}
	ch := channel.ChannelID
	var annotations []domain.QualityAnnotation
	if opts.LineFrequency > 0 && opts.LineNoiseWarnRatio > 0 {
		band := opts.LineNoiseBandHz
		if band <= 0 {
			band = 1
		}
		linePower := integrateRange(psd.Frequencies, psd.Power, opts.LineFrequency-band, opts.LineFrequency+band)
		left := integrateRange(psd.Frequencies, psd.Power, opts.LineFrequency-5*band, opts.LineFrequency-2*band)
		right := integrateRange(psd.Frequencies, psd.Power, opts.LineFrequency+2*band, opts.LineFrequency+5*band)
		neighborPower := left + right
		if neighborPower > 0 {
			ratio := linePower / neighborPower
			severity := ""
			confidence := clamp01(ratio / math.Max(opts.LineNoiseBadRatio, opts.LineNoiseWarnRatio))
			if ratio >= opts.LineNoiseBadRatio {
				severity = domain.QualitySeverityBad
			} else if ratio >= opts.LineNoiseWarnRatio {
				severity = domain.QualitySeverityWarning
			}
			if severity != "" {
				annotations = append(annotations, annotation(studyID, &ch, startIndex, endIndex, channel.SampleRate, domain.QualityTypeLineNoise, severity, confidence, map[string]interface{}{
					"line_freq":        opts.LineFrequency,
					"line_power":       linePower,
					"neighbor_power":   neighborPower,
					"line_noise_ratio": ratio,
				}))
			}
		}
	}
	if opts.HighFreqMinHz > 0 && opts.HighFreqWarnRatio > 0 {
		highMax := opts.HighFreqMaxHz
		nyquist := channel.SampleRate / 2
		if highMax <= 0 || highMax > nyquist {
			highMax = nyquist
		}
		highPower := integrateRange(psd.Frequencies, psd.Power, opts.HighFreqMinHz, highMax)
		eegPower := integrateRange(psd.Frequencies, psd.Power, 1, math.Min(30, nyquist))
		if eegPower > 0 && highMax > opts.HighFreqMinHz {
			ratio := highPower / eegPower
			severity := ""
			confidence := clamp01(ratio / math.Max(opts.HighFreqBadRatio, opts.HighFreqWarnRatio))
			if ratio >= opts.HighFreqBadRatio {
				severity = domain.QualitySeverityBad
			} else if ratio >= opts.HighFreqWarnRatio {
				severity = domain.QualitySeverityWarning
			}
			if severity != "" {
				annotations = append(annotations, annotation(studyID, &ch, startIndex, endIndex, channel.SampleRate, domain.QualityTypeHighFreqNoise, severity, confidence, map[string]interface{}{
					"high_freq_min_hz": opts.HighFreqMinHz,
					"high_freq_max_hz": highMax,
					"high_freq_power":  highPower,
					"eeg_power":        eegPower,
					"emg_ratio":        ratio,
				}))
			}
		}
	}
	return annotations
}

func detectBlinkLike(channel domain.ChannelDef, samples []int16, opts DetectorOptions) (bool, map[string]interface{}) {
	if opts.BlinkAmplitudeUV <= 0 || opts.BlinkLowFreqRatio <= 0 || !isBlinkCandidateChannel(channel, opts.BlinkChannels) {
		return false, nil
	}
	values := int16ToFloat64(samples, channel)
	switch channel.Unit {
	case "V", "mV":
		scale := 1e6
		if channel.Unit == "mV" {
			scale = 1e3
		}
		for i := range values {
			values[i] *= scale
		}
	case "", "uV", "µV", "μV":
	default:
		return false, nil
	}
	if len(values) < 4 || channel.SampleRate <= 0 {
		return false, nil
	}
	minV, maxV := values[0], values[0]
	for _, v := range values[1:] {
		if v < minV {
			minV = v
		}
		if v > maxV {
			maxV = v
		}
	}
	peakToPeak := maxV - minV
	if peakToPeak < opts.BlinkAmplitudeUV {
		return false, nil
	}
	psd, err := query.WelchPSD(values, channel.SampleRate, float64(len(values))/channel.SampleRate, 0, 0, math.Min(40, channel.SampleRate/2))
	if err != nil {
		return false, nil
	}
	low := integrateRange(psd.Frequencies, psd.Power, 0.5, 4)
	mid := integrateRange(psd.Frequencies, psd.Power, 4, 30)
	if mid <= 0 {
		return false, nil
	}
	ratio := low / mid
	if ratio < opts.BlinkLowFreqRatio {
		return false, nil
	}
	return true, map[string]interface{}{
		"peak_to_peak_uv": peakToPeak,
		"low_freq_power":  low,
		"mid_freq_power":  mid,
		"low_freq_ratio":  ratio,
		"channel_label":   channel.Label,
	}
}

func int16ToFloat64(samples []int16, channel domain.ChannelDef) []float64 {
	if channel.PhysicalMin == 0 && channel.PhysicalMax == 0 {
		out := make([]float64, len(samples))
		for i, sample := range samples {
			out[i] = float64(sample)
		}
		return out
	}
	channel.DataType = domain.DataTypeADC_RAW_INT16
	values, err := channel.PhysicalValues(domain.SampleBatch{Int16: samples})
	if err != nil {
		return nil
	}
	return values
}

func integrateRange(freqs, power []float64, fmin, fmax float64) float64 {
	if fmax <= fmin {
		return 0
	}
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

func isBlinkCandidateChannel(channel domain.ChannelDef, labels []string) bool {
	label := strings.ToLower(strings.TrimSpace(channel.Label))
	if label == "" {
		return false
	}
	for _, candidate := range labels {
		if label == strings.ToLower(strings.TrimSpace(candidate)) {
			return true
		}
	}
	return false
}

func annotation(studyID string, channelID *uint16, startIndex, endIndex uint64, sampleRate float64, typ, severity string, confidence float64, metrics map[string]interface{}) domain.QualityAnnotation {
	return domain.QualityAnnotation{
		StudyID:          studyID,
		ChannelID:        channelID,
		StartIndex:       startIndex,
		EndIndex:         endIndex,
		StartTimeUS:      indexToUS(startIndex, sampleRate),
		EndTimeUS:        indexToUS(endIndex, sampleRate),
		Type:             typ,
		Severity:         severity,
		Confidence:       confidence,
		Source:           domain.QualitySourceAuto,
		Algorithm:        BasicDetectorAlgorithm,
		AlgorithmVersion: BasicDetectorVersion,
		Metrics:          metrics,
		CreatedAt:        time.Now().UTC(),
		UpdatedAt:        time.Now().UTC(),
	}
}

func isFlatline(samples []int16, maxDelta int16, minRun int) (bool, int) {
	if len(samples) < minRun {
		return false, 0
	}
	current, longest := 1, 1
	for i := 1; i < len(samples); i++ {
		if absInt(int(samples[i])-int(samples[i-1])) <= int(maxDelta) {
			current++
			if current > longest {
				longest = current
			}
		} else {
			current = 1
		}
	}
	return longest >= minRun, longest
}

func saturationRatio(samples []int16, channel domain.ChannelDef, margin int16) float64 {
	minValue, maxValue := int(channel.DigitalMin), int(channel.DigitalMax)
	if minValue == 0 && maxValue == 0 {
		minValue, maxValue = math.MinInt16, math.MaxInt16
	}
	low := minValue + int(margin)
	high := maxValue - int(margin)
	clipped := 0
	for _, sample := range samples {
		value := int(sample)
		if value <= low || value >= high {
			clipped++
		}
	}
	return float64(clipped) / float64(len(samples))
}

func maxAbsInt16(samples []int16) int {
	maxAbs := 0
	for _, sample := range samples {
		value := absInt(int(sample))
		if value > maxAbs {
			maxAbs = value
		}
	}
	return maxAbs
}

func maxDeltaAbs(samples []int16) int {
	maxDelta := 0
	for i := 1; i < len(samples); i++ {
		delta := absInt(int(samples[i]) - int(samples[i-1]))
		if delta > maxDelta {
			maxDelta = delta
		}
	}
	return maxDelta
}

func indexToUS(index uint64, sampleRate float64) int64 {
	if sampleRate <= 0 {
		return 0
	}
	return int64(float64(index) * 1e6 / sampleRate)
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
