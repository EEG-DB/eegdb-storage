//go:build cgo

package ingest

import (
	"path/filepath"
	"testing"
	"time"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/eegdb/go-edflib"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEDFImportAnnotationsViaEDFlib(t *testing.T) {
	tmpDir := t.TempDir()
	edfPath := filepath.Join(tmpDir, "annot.edf")

	w, err := edflib.CreateWriter(edfPath, edflib.FileTypeEDFPlus, 1)
	require.NoError(t, err)
	start := time.Date(2024, 6, 1, 12, 0, 0, 0, time.UTC)
	require.NoError(t, w.SetStartTime(start))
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
	require.NoError(t, w.ConfigureSignal(0, sig))
	samples := make([]int16, 10)
	for i := range samples {
		samples[i] = int16(i)
	}
	require.NoError(t, w.WriteRecord([][]int16{samples}))
	require.NoError(t, w.WriteAnnotation(2_000_000, 500_000, "stimulus"))
	require.NoError(t, w.Close())

	importer := NewEDFImporter(tmpDir, 0, eegcodec.BlockCodecBalanced, eegcodec.LossyCodecNone, eegcodec.DefaultLossyParams())
	result, err := importer.Import(edfPath, "annot_study", domain.StudyAttrs{Lab: "test"})
	require.NoError(t, err)
	require.NotEmpty(t, result.Events)
	assert.Equal(t, "stimulus", result.Events[0].Code)
	assert.Greater(t, result.Events[0].Onset, start.UnixMicro())
}
