//go:build cgo

package edffixture

import (
	"path/filepath"
	"time"

	"github.com/eegdb/go-edflib"
)

// CreateAnnotatedEDFForTest writes a minimal EDF+ file with one annotation.
func CreateAnnotatedEDFForTest(dir string) (path string, recordStart time.Time, err error) {
	edfPath := filepath.Join(dir, "annot_api.edf")
	w, err := edflib.CreateWriter(edfPath, edflib.FileTypeEDFPlus, 1)
	if err != nil {
		return "", time.Time{}, err
	}
	start := time.Date(2024, 6, 1, 12, 0, 0, 0, time.UTC)
	if err := w.SetStartTime(start); err != nil {
		w.Close()
		return "", time.Time{}, err
	}
	sig := edflib.SignalHeader{
		Label:            "EEG",
		Transducer:       "AgAgCl",
		PhysicalDim:      "uV",
		PhysicalMin:      -500,
		PhysicalMax:      500,
		DigitalMin:       -32768,
		DigitalMax:       32767,
		SamplesPerRecord: 10,
		SampleRate:       10,
	}
	if err := w.ConfigureSignal(0, sig); err != nil {
		w.Close()
		return "", time.Time{}, err
	}
	samples := make([]int16, 10)
	for i := range samples {
		samples[i] = int16(i)
	}
	if err := w.WriteRecord([][]int16{samples}); err != nil {
		w.Close()
		return "", time.Time{}, err
	}
	if err := w.WriteAnnotation(2_000_000, 500_000, "stimulus"); err != nil {
		w.Close()
		return "", time.Time{}, err
	}
	if err := w.Close(); err != nil {
		return "", time.Time{}, err
	}
	return edfPath, start, nil
}
