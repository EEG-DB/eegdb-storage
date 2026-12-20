package ingest

import (
	"testing"

	"github.com/eegdb/go-edflib"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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

func TestExtensionMismatchMessage_EDFNameBDFContent(t *testing.T) {
	msg := extensionMismatchMessage("/data/recording.edf", edflib.FileTypeBDFPlus)
	assert.Contains(t, msg, "bdfplus")
	assert.Contains(t, msg, ".edf")
}

func TestExtensionMismatchMessage_BDFNameEDFContent(t *testing.T) {
	msg := extensionMismatchMessage("/data/recording.bdf", edflib.FileTypeEDFPlus)
	assert.Contains(t, msg, "edfplus")
}
