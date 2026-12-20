package ingest

import (
	"fmt"
	"path/filepath"
	"strings"

	edf "github.com/EEG-DB/eegdb-storage/test/bench/internal/edf"
	"github.com/eegdb/go-edflib"
)

// validateEDFFileHeader checks EDF/BDF header fields after parse.
func validateEDFFileHeader(hdr edflib.Header) error {
	if hdr.NumSignals <= 0 {
		return fmt.Errorf("edf: file has no signals")
	}
	if hdr.DataRecords <= 0 {
		return fmt.Errorf("edf: file has no data records")
	}
	if hdr.DataRecordDurSec <= 0 {
		return fmt.Errorf("edf: invalid data record duration %.6g s (must be > 0)", hdr.DataRecordDurSec)
	}
	for i, sig := range hdr.Signals {
		if err := validateEDFSignal(i, sig, hdr.FileType, hdr.DataRecordDurSec); err != nil {
			return err
		}
	}
	return nil
}

// validateEDFSignal checks one signal header from an EDF/BDF file.
func validateEDFSignal(index int, sig edflib.SignalHeader, fileType edflib.FileType, dataRecordDurSec float64) error {
	label := edf.ChannelLabel(sig.Label, index)
	if err := edf.ValidatePhysicalRange(label, sig.PhysicalMin, sig.PhysicalMax); err != nil {
		return err
	}
	if err := edf.ValidateDigitalRange(label, sig.DigitalMin, sig.DigitalMax, edflib.IsBDF(fileType)); err != nil {
		return err
	}
	if sig.SamplesPerRecord <= 0 {
		return fmt.Errorf("channel %s: invalid samples_per_record %d (must be > 0)", label, sig.SamplesPerRecord)
	}
	rate := sig.SampleRate
	if rate <= 0 && dataRecordDurSec > 0 {
		rate = float64(sig.SamplesPerRecord) / dataRecordDurSec
	}
	if rate <= 0 {
		return fmt.Errorf("channel %s: invalid sample_rate %.6g Hz (must be > 0)", label, sig.SampleRate)
	}
	return nil
}

// extensionMismatchMessage reports when the filename suffix disagrees with EDFlib-detected content.
func extensionMismatchMessage(path string, detected edflib.FileType) string {
	ext := strings.ToLower(filepath.Ext(path))
	contentBDF := edflib.IsBDF(detected)
	contentName := edf.FileTypeName(detected)

	if contentBDF && ext != ".bdf" {
		return fmt.Sprintf("filename extension %q does not match file content (%s detected by EDFlib); use .bdf or rename after export",
			ext, contentName)
	}
	if !contentBDF && ext == ".bdf" {
		return fmt.Sprintf("filename extension .bdf does not match file content (%s detected by EDFlib); use .edf or rename after export",
			contentName)
	}
	return ""
}
