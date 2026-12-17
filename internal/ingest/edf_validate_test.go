package ingest

import (
	"testing"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/eegdb/go-edflib"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidatePhysicalRange_RejectsEqual(t *testing.T) {
	err := validatePhysicalRange("0 (EEG)", 0, 0)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "physical_min")
	assert.Contains(t, err.Error(), "physical_max")
}

func TestValidateDigitalRange_RejectsBDFRangeForEDFExport(t *testing.T) {
	err := validateDigitalRange("1 (CH1)", -8388608, 8388607, false)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "digital_min")
}

func TestValidateChannelDefForEDFExport_RejectsBDFDigitalMetadata(t *testing.T) {
	ch := domain.ChannelDef{
		ChannelID:        1,
		Label:            "CH1",
		SampleRate:       10,
		SamplesPerRecord: 10,
		PhysicalMin:      -500,
		PhysicalMax:      500,
		DigitalMin:       -8388608,
		DigitalMax:       8388607,
	}
	err := validateChannelDefForEDFExport(ch, 1.0)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "digital_min")
}

func TestValidateChannelDefForEDFExport_OK(t *testing.T) {
	ch := domain.ChannelDef{
		ChannelID:        0,
		Label:            "EEG",
		SampleRate:       256,
		SamplesPerRecord: 256,
		PhysicalMin:      -500,
		PhysicalMax:      500,
		DigitalMin:       -32768,
		DigitalMax:       32767,
	}
	require.NoError(t, validateChannelDefForEDFExport(ch, 1.0))
}

func TestValidateStudyForExport_MissingSourceFileFormat(t *testing.T) {
	err := validateStudyForExport(&domain.Study{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "source_file_format")
}

func TestValidateStudyForExport_MissingRecordStartTime(t *testing.T) {
	study := &domain.Study{
		SourceFileFormat: FormatEDFPlus,
		DataRecordDurSec: 1.0,
	}
	err := validateStudyForExport(study)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "record_start_time")
}

func TestValidateEDFSignal_RejectsInvalidPhysical(t *testing.T) {
	sig := edflib.SignalHeader{
		Label:            "EEG",
		PhysicalMin:      100,
		PhysicalMax:      100,
		DigitalMin:       -32768,
		DigitalMax:       32767,
		SamplesPerRecord: 256,
		SampleRate:       256,
	}
	err := validateEDFSignal(0, sig, edflib.FileTypeEDFPlus, 1.0)
	require.Error(t, err)
}

func TestSamplesPerRecordForExport_RequiresExactClock(t *testing.T) {
	ch := domain.ChannelDef{
		SampleRate:       9999,
		SamplesPerRecord: 256,
	}
	_, err := samplesPerRecordForExport(ch, 1.0)
	require.Error(t, err)
	ch.SampleRate, ch.SamplesPerRecord = 12.25, 0
	_, err = samplesPerRecordForExport(ch, 1)
	require.Error(t, err)
	spr, err := samplesPerRecordForExport(ch, 4)
	require.NoError(t, err)
	assert.Equal(t, 49, spr)
}
