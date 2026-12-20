package ingest

import (
	"fmt"
	"math"
	"strings"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
)

const (
	edf16DigitalMin = -32768
	edf16DigitalMax = 32767
)

// validateStudyForExport checks study-level fields required for export.
func validateStudyForExport(study *domain.Study) error {
	if _, err := RequireSourceFileType(study); err != nil {
		return err
	}
	if study.DataRecordDurSec <= 0 {
		return fmt.Errorf("study: invalid data_record_dur_sec %.6g (must be > 0)", study.DataRecordDurSec)
	}
	if study.RecordStartTime.IsZero() {
		return fmt.Errorf("study: record_start_time is required for export")
	}
	return nil
}

// validateChannelDefForBDFExport checks channel metadata before writing BDF.
func validateChannelDefForBDFExport(ch domain.ChannelDef, dataRecordDurSec float64) error {
	label := ChannelLabel(ch.Label, int(ch.ChannelID))
	if err := ValidatePhysicalRange(label, ch.PhysicalMin, ch.PhysicalMax); err != nil {
		return err
	}
	if err := ValidateDigitalRange(label, int(ch.DigitalMin), int(ch.DigitalMax), true); err != nil {
		return err
	}
	if _, err := samplesPerRecordForExport(ch, dataRecordDurSec); err != nil {
		return err
	}
	if ch.SampleRate <= 0 && ch.SamplesPerRecord <= 0 {
		return fmt.Errorf("channel %s: sample_rate must be > 0 when samples_per_record is unset", label)
	}
	return nil
}

// validateChannelDefForEDFExport checks channel metadata before writing EDF.
func validateChannelDefForEDFExport(ch domain.ChannelDef, dataRecordDurSec float64) error {
	label := ChannelLabel(ch.Label, int(ch.ChannelID))
	if err := ValidatePhysicalRange(label, ch.PhysicalMin, ch.PhysicalMax); err != nil {
		return err
	}
	if err := ValidateDigitalRange(label, int(ch.DigitalMin), int(ch.DigitalMax), false); err != nil {
		return err
	}
	if _, err := samplesPerRecordForExport(ch, dataRecordDurSec); err != nil {
		return err
	}
	if ch.SampleRate <= 0 && ch.SamplesPerRecord <= 0 {
		return fmt.Errorf("channel %s: sample_rate must be > 0 when samples_per_record is unset", label)
	}
	return nil
}

func ValidatePhysicalRange(label string, physMin, physMax float64) error {
	if physMax <= physMin {
		return fmt.Errorf("channel %s: invalid physical range: physical_min (%.6g) must be less than physical_max (%.6g)",
			label, physMin, physMax)
	}
	return nil
}

func ValidateDigitalRange(label string, digMin, digMax int, allowBDFRange bool) error {
	if digMax <= digMin {
		return fmt.Errorf("channel %s: invalid digital range: digital_min (%d) must be less than digital_max (%d)",
			label, digMin, digMax)
	}
	if allowBDFRange {
		return nil
	}
	if digMin < edf16DigitalMin || digMax > edf16DigitalMax {
		return fmt.Errorf("channel %s: digital_min (%d) and digital_max (%d) must be within [%d, %d] for EDF export",
			label, digMin, digMax, edf16DigitalMin, edf16DigitalMax)
	}
	return nil
}

func ChannelLabel(label string, index int) string {
	label = strings.TrimSpace(label)
	if label == "" {
		return fmt.Sprintf("%d", index)
	}
	return fmt.Sprintf("%d (%s)", index, label)
}

// samplesPerRecordForExport returns EDF samples-per-data-record for a channel.
func samplesPerRecordForExport(ch domain.ChannelDef, durSec float64) (int, error) {
	if ch.SamplesPerRecord > 0 {
		if ch.SampleRate > 0 && math.Abs(ch.SampleRate*durSec-float64(ch.SamplesPerRecord)) > 1e-7 {
			return 0, fmt.Errorf("channel %s: sample rate conflicts with samples per record", ch.Label)
		}
		return ch.SamplesPerRecord, nil
	}
	if ch.SampleRate <= 0 || durSec <= 0 {
		return 0, fmt.Errorf("channel %s: cannot derive samples_per_record (set samples_per_record or valid sample_rate and data_record_dur_sec)",
			ChannelLabel(ch.Label, int(ch.ChannelID)))
	}
	spr := int(math.Round(ch.SampleRate * durSec))
	if math.Abs(float64(spr)-ch.SampleRate*durSec) > 1e-7 {
		return 0, fmt.Errorf("channel %s: fractional samples per record", ch.Label)
	}
	if spr < 1 {
		return 0, fmt.Errorf("channel %s: invalid samples_per_record %d (must be > 0)", ChannelLabel(ch.Label, int(ch.ChannelID)), spr)
	}
	return spr, nil
}
