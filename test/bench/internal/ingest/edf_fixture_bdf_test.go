//go:build cgo

package ingest

import (
	"math"
	"path/filepath"
	"testing"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	edf "github.com/EEG-DB/eegdb-storage/test/bench/internal/edf"
	"github.com/EEG-DB/eegdb-storage/internal/storage"
	edffixture "github.com/EEG-DB/eegdb-storage/internal/testfixture/edf"
	"github.com/eegdb/go-edflib"
	"github.com/stretchr/testify/require"
)

func TestSampleBDFFixtureAmplitude(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path, err := edffixture.CreateSampleBDF(dir)
	require.NoError(t, err)

	r, err := edflib.OpenRead(path, false)
	require.NoError(t, err)
	defer r.Close()

	phys, err := r.ReadPhysical(0, 2000)
	require.NoError(t, err)
	var peak float64
	for _, v := range phys {
		if a := math.Abs(v); a > peak {
			peak = a
		}
	}
	require.InDelta(t, edffixture.SampleSineAmplitudeU, peak, 5.0, "BDF fixture peak should be ~100 µV")
}

func TestSampleBDFFixtureImportExportRoundtrip(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	bdfPath, err := edffixture.CreateSampleBDF(dir)
	require.NoError(t, err)

	imp := NewEDFImporter(t.TempDir(), 0, eegcodec.BlockCodecBalanced, eegcodec.LossyCodecNone, eegcodec.DefaultLossyParams())
	res, err := imp.Import(bdfPath, "bdf-roundtrip", domain.StudyAttrs{})
	require.NoError(t, err)
	require.Equal(t, "bdfplus", res.SourceFileFormat)

	study := &storage.StudyRecord{
		Study: &domain.Study{
			StudyID:          res.StudyID,
			Channels:         res.Channels,
			DataRecordDurSec: res.DataRecordDurSec,
			RecordStartTime:  res.StartTime,
			SourceFileFormat: res.SourceFileFormat,
			PatientID:        res.PatientID,
			Events:           res.Events,
		},
		SSTableFiles: []domain.SSTableRef{{FilePath: res.SSTablePath}},
	}
	out := filepath.Join(t.TempDir(), "out.bdf")
	exp := edf.NewEDFExporter()
	_, err = exp.Export(study, out)
	require.NoError(t, err)

	r, err := edflib.OpenRead(out, false)
	require.NoError(t, err)
	defer r.Close()
	phys, err := r.ReadPhysical(0, 2000)
	require.NoError(t, err)
	var peak float64
	for _, v := range phys {
		if a := math.Abs(v); a > peak {
			peak = a
		}
	}
	require.InDelta(t, edffixture.SampleSineAmplitudeU, peak, 5.0)
}
