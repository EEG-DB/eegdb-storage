//go:build cgo

package edffixture

import (
	"fmt"
	"math"
	"path/filepath"
	"time"

	"github.com/eegdb/go-edflib"
)

// Default manual test fixture: 4 channels, 200 Hz, 60 s, 10 Hz 100 µV sine.
const (
	SampleNumChannels    = 4
	SampleRateHz         = 200
	SampleDurationSec    = 60
	SampleDataRecordSec  = 1.0
	SampleSineFreqHz     = 10.0
	SampleSineAmplitudeU = 100.0 // µV peak
	SamplePhysMinU       = -500.0
	SamplePhysMaxU       = 500.0
)

type fixtureSpec struct {
	path             string
	fileType         edflib.FileType
	numSignals       int
	numRecords       int
	samplesPerRecord int
	digitalMin       int
	digitalMax       int
	physicalMin      float64
	physicalMax      float64
	patientCode      string
	annotation       string
	sineHz           float64 // 0 = use ramp pattern (unit tests)
	sineAmplitudeUv  float64
	sampleRateHz     float64
}

func sampleRecordsAndSPR() (numRecords, spr int) {
	spr = int(SampleRateHz * SampleDataRecordSec)
	if spr < 1 {
		spr = 1
	}
	numRecords = int(SampleDurationSec / SampleDataRecordSec)
	if numRecords < 1 {
		numRecords = 1
	}
	return numRecords, spr
}

func defaultSampleSpec(path string, fileType edflib.FileType, digitalMin, digitalMax int, patientCode string) fixtureSpec {
	numRecords, spr := sampleRecordsAndSPR()
	return fixtureSpec{
		path:             path,
		fileType:         fileType,
		numSignals:       SampleNumChannels,
		numRecords:       numRecords,
		samplesPerRecord: spr,
		digitalMin:       digitalMin,
		digitalMax:       digitalMax,
		physicalMin:      SamplePhysMinU,
		physicalMax:      SamplePhysMaxU,
		patientCode:      patientCode,
		sineHz:           SampleSineFreqHz,
		sineAmplitudeUv:  SampleSineAmplitudeU,
		sampleRateHz:     SampleRateHz,
		annotation:       fmt.Sprintf("%.0f Hz %.0f uV sine %d ch %d s", SampleSineFreqHz, SampleSineAmplitudeU, SampleNumChannels, SampleDurationSec),
	}
}

// CreateEDFFileForTest writes a minimal valid EDF+ file using go-edflib (ramp waveform).
func CreateEDFFileForTest(dir string, numSignals, numRecords, samplesPerRecord int) (string, error) {
	return writeFixtureFile(fixtureSpec{
		path:             filepath.Join(dir, fmt.Sprintf("test_%d_%d.edf", numSignals, numRecords)),
		fileType:         edflib.FileTypeEDFPlus,
		numSignals:       numSignals,
		numRecords:       numRecords,
		samplesPerRecord: samplesPerRecord,
		digitalMin:       -32768,
		digitalMax:       32767,
		physicalMin:      SamplePhysMinU,
		physicalMax:      SamplePhysMaxU,
	})
}

// CreateBDFFileForTest writes a minimal valid BDF+ file using go-edflib (ramp waveform).
func CreateBDFFileForTest(dir string, numSignals, numRecords, samplesPerRecord int) (string, error) {
	return writeFixtureFile(fixtureSpec{
		path:             filepath.Join(dir, fmt.Sprintf("test_%d_%d.bdf", numSignals, numRecords)),
		fileType:         edflib.FileTypeBDFPlus,
		numSignals:       numSignals,
		numRecords:       numRecords,
		samplesPerRecord: samplesPerRecord,
		digitalMin:       -8388608,
		digitalMax:       8388607,
		physicalMin:      SamplePhysMinU,
		physicalMax:      SamplePhysMaxU,
	})
}

// CreateSampleEDF writes sample.edf: 4×200 Hz, 60 s, 10 Hz 100 µV sine.
func CreateSampleEDF(dir string) (string, error) {
	spec := defaultSampleSpec(filepath.Join(dir, "sample.edf"), edflib.FileTypeEDFPlus, -32768, 32767, "P_EDF_001")
	return writeFixtureFile(spec)
}

// CreateSampleBDF writes sample.bdf: same signal as sample.edf, BDF+ 24-bit header.
func CreateSampleBDF(dir string) (string, error) {
	spec := defaultSampleSpec(filepath.Join(dir, "sample.bdf"), edflib.FileTypeBDFPlus, -8388608, 8388607, "P_BDF_001")
	return writeFixtureFile(spec)
}

// CreateScaleEDFFile writes an EDF+ with numSignals at sampleRateHz for durationSec seconds.
// Each data record is 1 s (samplesPerRecord = sampleRateHz). Uses the same 10 Hz sine as sample.edf.
func CreateScaleEDFFile(dir string, numSignals, sampleRateHz, durationSec int) (string, error) {
	if numSignals <= 0 || sampleRateHz <= 0 || durationSec <= 0 {
		return "", fmt.Errorf("invalid scale EDF dimensions: signals=%d rate=%d duration=%d", numSignals, sampleRateHz, durationSec)
	}
	return writeFixtureFile(fixtureSpec{
		path:             filepath.Join(dir, fmt.Sprintf("scale_%dch_%dhz_%ds.edf", numSignals, sampleRateHz, durationSec)),
		fileType:         edflib.FileTypeEDFPlus,
		numSignals:       numSignals,
		numRecords:       durationSec,
		samplesPerRecord: sampleRateHz,
		digitalMin:       -32768,
		digitalMax:       32767,
		physicalMin:      SamplePhysMinU,
		physicalMax:      SamplePhysMaxU,
		sineHz:           SampleSineFreqHz,
		sineAmplitudeUv:  SampleSineAmplitudeU,
		sampleRateHz:     float64(sampleRateHz),
	})
}

// CreateMisnamedBDFAsEDF writes sample_misnamed.edf (BDF+ content, .edf extension).
func CreateMisnamedBDFAsEDF(dir string) (string, error) {
	spec := defaultSampleSpec(filepath.Join(dir, "sample_misnamed.edf"), edflib.FileTypeBDFPlus, -8388608, 8388607, "P_MISNAMED")
	spec.numRecords = 10 // shorter file for quick mismatch test
	return writeFixtureFile(spec)
}

func writeFixtureFile(spec fixtureSpec) (string, error) {
	if spec.numSignals <= 0 || spec.numRecords <= 0 || spec.samplesPerRecord <= 0 {
		return "", fmt.Errorf("invalid fixture dimensions")
	}
	if spec.physicalMin == 0 && spec.physicalMax == 0 {
		spec.physicalMin = SamplePhysMinU
		spec.physicalMax = SamplePhysMaxU
	}
	if spec.sampleRateHz <= 0 {
		spec.sampleRateHz = float64(spec.samplesPerRecord)
	}

	w, err := edflib.CreateWriter(spec.path, spec.fileType, spec.numSignals)
	if err != nil {
		return "", err
	}
	start := time.Date(2024, 1, 15, 10, 30, 0, 0, time.UTC)
	if err := w.SetStartTime(start); err != nil {
		w.Close()
		return "", err
	}
	if spec.patientCode != "" {
		_ = w.SetPatientCode(spec.patientCode)
	}

	for i := 0; i < spec.numSignals; i++ {
		if err := w.ConfigureSignal(i, edflib.SignalHeader{
			Label:            fmt.Sprintf("CH%d", i),
			Transducer:       "EEG",
			PhysicalDim:      "uV",
			PhysicalMin:      spec.physicalMin,
			PhysicalMax:      spec.physicalMax,
			DigitalMin:       spec.digitalMin,
			DigitalMax:       spec.digitalMax,
			SamplesPerRecord: spec.samplesPerRecord,
			SampleRate:       spec.sampleRateHz,
		}); err != nil {
			w.Close()
			return "", err
		}
	}

	bdf := spec.fileType == edflib.FileTypeBDF || spec.fileType == edflib.FileTypeBDFPlus
	for rec := 0; rec < spec.numRecords; rec++ {
		if bdf {
			for ch := 0; ch < spec.numSignals; ch++ {
				samples := make([]int32, spec.samplesPerRecord)
				for s := 0; s < spec.samplesPerRecord; s++ {
					idx := rec*spec.samplesPerRecord + s
					physical := fixtureSamplePhysical(spec, idx, ch)
					samples[s] = physicalToDigital32(physical, spec.physicalMin, spec.physicalMax, spec.digitalMin, spec.digitalMax)
				}
				if err := w.WriteDigital(samples); err != nil {
					w.Close()
					return "", fmt.Errorf("write BDF record %d signal %d: %w", rec, ch, err)
				}
			}
			continue
		}
		record := make([][]int16, spec.numSignals)
		for ch := 0; ch < spec.numSignals; ch++ {
			samples := make([]int16, spec.samplesPerRecord)
			for s := 0; s < spec.samplesPerRecord; s++ {
				idx := rec*spec.samplesPerRecord + s
				samples[s] = fixtureSampleDigital(spec, idx, ch)
			}
			record[ch] = samples
		}
		if err := w.WriteRecord(record); err != nil {
			w.Close()
			return "", err
		}
	}

	if spec.annotation != "" {
		if err := w.WriteAnnotation(2_000_000, 0, spec.annotation); err != nil {
			w.Close()
			return "", err
		}
	}
	if err := w.Close(); err != nil {
		return "", err
	}
	return spec.path, nil
}

func fixtureSamplePhysical(spec fixtureSpec, sampleIdx, channel int) float64 {
	if spec.sineHz > 0 {
		t := float64(sampleIdx) / spec.sampleRateHz
		return spec.sineAmplitudeUv * math.Sin(2*math.Pi*spec.sineHz*t)
	}
	return float64((sampleIdx + channel*10) % 300)
}

func fixtureSampleDigital(spec fixtureSpec, sampleIdx, channel int) int16 {
	if spec.sineHz > 0 {
		return physicalToDigital(fixtureSamplePhysical(spec, sampleIdx, channel), spec.physicalMin, spec.physicalMax, spec.digitalMin, spec.digitalMax)
	}
	return int16((sampleIdx + channel*10) % 30000)
}

func physicalToDigital(physical, physMin, physMax float64, digMin, digMax int) int16 {
	span := physMax - physMin
	if span <= 0 {
		return 0
	}
	d := (physical-physMin)*float64(digMax-digMin)/span + float64(digMin)
	if d > float64(digMax) {
		return int16(digMax)
	}
	if d < float64(digMin) {
		return int16(digMin)
	}
	return int16(math.Round(d))
}

func physicalToDigital32(physical, physMin, physMax float64, digMin, digMax int) int32 {
	span := physMax - physMin
	if span <= 0 {
		return 0
	}
	d := (physical-physMin)*float64(digMax-digMin)/span + float64(digMin)
	if d > float64(digMax) {
		return int32(digMax)
	}
	if d < float64(digMin) {
		return int32(digMin)
	}
	return int32(math.Round(d))
}
