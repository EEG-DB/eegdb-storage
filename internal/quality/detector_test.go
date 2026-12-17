package quality

import (
	"math"
	"testing"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDetectInt16ChannelFlatlineSaturationAndBadChannel(t *testing.T) {
	ch := domain.ChannelDef{
		ChannelID:  3,
		DataType:   domain.DataTypeADC_RAW_INT16,
		SampleRate: 256,
		DigitalMin: -32768,
		DigitalMax: 32767,
	}
	samples := make([]int16, 256)
	for i := range samples {
		samples[i] = 32767
	}
	opts := DefaultDetectorOptions()
	opts.WindowSamples = 128
	opts.FlatlineMinSamples = 64
	opts.SaturationRatio = 0.5
	opts.BadChannelRatio = 0.2

	annotations := DetectInt16Channel("s1", ch, 1000, samples, opts)
	require.NotEmpty(t, annotations)

	types := map[string]bool{}
	for _, annotation := range annotations {
		types[annotation.Type] = true
		require.NotNil(t, annotation.ChannelID)
		assert.Equal(t, uint16(3), *annotation.ChannelID)
		assert.Equal(t, "s1", annotation.StudyID)
		assert.Greater(t, annotation.EndIndex, annotation.StartIndex)
	}
	assert.True(t, types[domain.QualityTypeFlatline])
	assert.True(t, types[domain.QualityTypeSaturation])
	assert.True(t, types[domain.QualityTypeBadChannel])
}

func TestDetectInt16ChannelLineNoise(t *testing.T) {
	ch := domain.ChannelDef{ChannelID: 1, Label: "Cz", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 256}
	samples := sineSamples(256, 256, 50, 12000)
	opts := DefaultDetectorOptions()
	opts.WindowSamples = 256
	opts.FlatlineMinSamples = 512
	opts.HighAmplitudeAbs = 32000
	opts.SpikeDeltaAbs = 32000
	opts.LineNoiseWarnRatio = 1.5
	opts.LineNoiseBadRatio = 3
	opts.HighFreqWarnRatio = 10

	annotations := DetectInt16Channel("s1", ch, 0, samples, opts)
	assertHasQualityType(t, annotations, domain.QualityTypeLineNoise)
}

func TestDetectInt16ChannelHighFrequencyNoise(t *testing.T) {
	ch := domain.ChannelDef{ChannelID: 1, Label: "T8", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 256}
	samples := sineSamples(256, 256, 80, 10000)
	opts := DefaultDetectorOptions()
	opts.WindowSamples = 256
	opts.FlatlineMinSamples = 512
	opts.HighAmplitudeAbs = 32000
	opts.SpikeDeltaAbs = 32000
	opts.LineNoiseWarnRatio = 100
	opts.HighFreqWarnRatio = 0.2
	opts.HighFreqBadRatio = 0.5

	annotations := DetectInt16Channel("s1", ch, 0, samples, opts)
	assertHasQualityType(t, annotations, domain.QualityTypeHighFreqNoise)
}

func TestDetectInt16ChannelEyeBlink(t *testing.T) {
	ch := domain.ChannelDef{
		ChannelID:   1,
		Label:       "Fp1",
		DataType:    domain.DataTypeADC_RAW_INT16,
		SampleRate:  256,
		PhysicalMin: -500,
		PhysicalMax: 500,
	}
	samples := sineSamples(256, 256, 1, 18000)
	opts := DefaultDetectorOptions()
	opts.WindowSamples = 256
	opts.FlatlineMinSamples = 512
	opts.HighAmplitudeAbs = 32000
	opts.SpikeDeltaAbs = 32000
	opts.LineNoiseWarnRatio = 100
	opts.HighFreqWarnRatio = 100
	opts.BlinkAmplitudeUV = 100
	opts.BlinkLowFreqRatio = 1.5

	annotations := DetectInt16Channel("s1", ch, 0, samples, opts)
	assertHasQualityType(t, annotations, domain.QualityTypeEyeBlink)
}

func sineSamples(n int, sampleRate, freq, amplitude float64) []int16 {
	out := make([]int16, n)
	for i := range out {
		out[i] = int16(amplitude * math.Sin(2*math.Pi*freq*float64(i)/sampleRate))
	}
	return out
}

func assertHasQualityType(t *testing.T, annotations []domain.QualityAnnotation, typ string) {
	t.Helper()
	for _, annotation := range annotations {
		if annotation.Type == typ {
			return
		}
	}
	t.Fatalf("missing annotation type %s in %#v", typ, annotations)
}

func TestDetectInt16ChannelSpike(t *testing.T) {
	ch := domain.ChannelDef{ChannelID: 1, DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512}
	samples := []int16{0, 10, -20, 25000, -25000, 15, 20}
	opts := DefaultDetectorOptions()
	opts.WindowSamples = len(samples)
	opts.SpikeDeltaAbs = 30000
	opts.HighAmplitudeAbs = 32000
	opts.BadChannelRatio = 1

	annotations := DetectInt16Channel("s1", ch, 0, samples, opts)
	require.Len(t, annotations, 1)
	assert.Equal(t, domain.QualityTypeSpike, annotations[0].Type)
}

func TestDetectorOptionsNormalizeAndValidate(t *testing.T) {
	opts := (DetectorOptions{WindowSamples: 128}).Normalize()

	assert.Equal(t, 128, opts.WindowSamples)
	assert.Equal(t, DefaultDetectorOptions().FlatlineMinSamples, opts.FlatlineMinSamples)
	require.NoError(t, opts.Validate())

	opts.HighFreqWarnRatio = 2
	opts.HighFreqBadRatio = 1
	require.Error(t, opts.Validate())
}
