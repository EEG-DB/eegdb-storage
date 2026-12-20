package ingest

import (
	"path/filepath"
	"testing"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	edf "github.com/EEG-DB/eegdb-storage/test/bench/internal/edf"
	"github.com/EEG-DB/eegdb-storage/internal/storage"
	"github.com/eegdb/go-edflib"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestEDFImportExportDigitalMatch imports a real EDF via edflib, exports, and compares digital samples.
func TestEDFImportExportDigitalMatch(t *testing.T) {
	tmpDir := t.TempDir()
	edfPath := mustCreateTestEDF(t, 2, 5, 256)

	importer := NewEDFImporter(filepath.Join(tmpDir, "sst"), 0, eegcodec.BlockCodecBalanced, eegcodec.LossyCodecNone, eegcodec.DefaultLossyParams())
	result, err := importer.Import(edfPath, "study", domain.StudyAttrs{})
	require.NoError(t, err)

	study := &storage.StudyRecord{Study: &domain.Study{
		StudyID:          "study",
		Channels:         result.Channels,
		DataRecordDurSec: result.DataRecordDurSec,
		RecordStartTime:  result.StartTime,
		SourceFileFormat: result.SourceFileFormat,
	}, SSTableFiles: []domain.SSTableRef{{FilePath: result.SSTablePath}}}

	exported := filepath.Join(tmpDir, "out.edf")
	_, err = edf.NewEDFExporter().Export(study, exported)
	require.NoError(t, err)

	orig, err := edflib.OpenRead(edfPath, true)
	require.NoError(t, err)
	defer orig.Close()
	expR, err := edflib.OpenRead(exported, true)
	require.NoError(t, err)
	defer expR.Close()

	oh := orig.Header()
	eh := expR.Header()
	assert.Equal(t, oh.NumSignals, eh.NumSignals)
	assert.Equal(t, oh.DataRecords, eh.DataRecords)
	assert.InDelta(t, oh.DataRecordDurSec, eh.DataRecordDurSec, 1e-6)

	mismatch := 0
	for rec := 0; rec < int(oh.DataRecords); rec++ {
		for sig := 0; sig < oh.NumSignals; sig++ {
			o, err := orig.ReadRecordDigital(sig)
			require.NoError(t, err)
			e, err := expR.ReadRecordDigital(sig)
			require.NoError(t, err)
			require.Equal(t, len(o), len(e), "rec %d sig %d", rec, sig)
			for i := range o {
				if o[i] != e[i] {
					mismatch++
				}
			}
		}
	}
	assert.Zero(t, mismatch, "digital samples should match after import→export")

}
