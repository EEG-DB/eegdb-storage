package ingest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/sstable"
	"github.com/EEG-DB/eegdb-storage/internal/storage"
	"github.com/eegdb/go-edflib"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// createTestSSTable creates a simple SSTable with known data for export testing
func createTestSSTable(t *testing.T, dir string, channels []domain.ChannelDef, samplesPerCh int) string {
	t.Helper()
	path := filepath.Join(dir, "test.edb")

	writer, err := sstable.NewWriter(path, domain.DefaultWindowDurationMs)
	require.NoError(t, err)

	err = writer.WriteChannelDirectory(channels)
	require.NoError(t, err)

	// Write one block with all samples
	chunks := make([]domain.ColumnChunk, len(channels))
	for i, ch := range channels {
		samples := make([]int16, samplesPerCh)
		for j := range samples {
			samples[j] = int16((i+1)*1000 + j)
		}
		chunks[i] = domain.ColumnChunk{
			ChannelID: ch.ChannelID,
			DataType:  domain.DataTypeADC_RAW_INT16,
			Samples:   samples,
		}
	}

	err = writer.WriteBlock(0, chunks)
	require.NoError(t, err)

	err = writer.Close()
	require.NoError(t, err)

	return path
}

func studyForExport(studyID string, channels []domain.ChannelDef, sstablePath string) *storage.StudyRecord {
	return &storage.StudyRecord{Study: &domain.Study{
		StudyID:          studyID,
		Channels:         channels,
		DataRecordDurSec: 1.0,
		RecordStartTime:  time.Date(2024, 1, 15, 10, 30, 0, 0, time.UTC),
		SourceFileFormat: FormatEDFPlus,
	}, SSTableFiles: []domain.SSTableRef{{FilePath: sstablePath}}}
}

func studyForBDFExport(studyID string, channels []domain.ChannelDef, sstablePath string) *storage.StudyRecord {
	s := studyForExport(studyID, channels, sstablePath)
	s.SourceFileFormat = FormatBDFPlus
	return s
}

// TestEDFExportBasic verifies basic EDF export functionality
func TestEDFExportBasic(t *testing.T) {
	tmpDir := t.TempDir()

	channels := []domain.ChannelDef{
		{ChannelID: 0, Label: "EEG_F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 10, SamplesPerRecord: 10, PhysicalMin: -500, PhysicalMax: 500, DigitalMin: -32768, DigitalMax: 32767},
		{ChannelID: 1, Label: "EEG_F4", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 10, SamplesPerRecord: 10, PhysicalMin: -500, PhysicalMax: 500, DigitalMin: -32768, DigitalMax: 32767},
	}

	sstablePath := createTestSSTable(t, tmpDir, channels, 30)

	study := studyForExport("export_test", channels, sstablePath)
	study.PatientID = "P001"

	// Export
	exporter := NewEDFExporter()
	exportedPath := filepath.Join(tmpDir, "exported.edf")
	result, err := exporter.Export(study, exportedPath)
	require.NoError(t, err)
	assert.Equal(t, 2, result.NumChannels)
	assert.Greater(t, result.NumRecords, 0)

	// Verify file exists
	stat, err := os.Stat(exportedPath)
	require.NoError(t, err)
	assert.Greater(t, stat.Size(), int64(256+2*256)) // Header + signal headers

	// Verify via EDFlib
	r, err := edflib.OpenRead(exportedPath, false)
	require.NoError(t, err)
	defer r.Close()
	hdr := r.Header()
	assert.Equal(t, 2, hdr.NumSignals)
	assert.Equal(t, "P001", hdr.PatientCode)
	assert.Equal(t, "EEG_F3", strings.TrimSpace(hdr.Signals[0].Label))
	assert.Equal(t, "EEG_F4", strings.TrimSpace(hdr.Signals[1].Label))

	s0, err := r.ReadRecordDigital(0)
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(s0), 10)
	assert.Equal(t, int16(1000), s0[0])
}

// TestEDFExportBDFSourceWritesBDF exports as BDF when SourceFileFormat says bdfplus.
func TestEDFExportBDFSourceWritesBDF(t *testing.T) {
	tmpDir := t.TempDir()

	channels := []domain.ChannelDef{
		{ChannelID: 0, Label: "CH0", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 10, SamplesPerRecord: 10, PhysicalMin: -500, PhysicalMax: 500, DigitalMin: -32768, DigitalMax: 32767},
		{ChannelID: 1, Label: "CH1", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 10, SamplesPerRecord: 10, PhysicalMin: -500, PhysicalMax: 500, DigitalMin: -8388608, DigitalMax: 8388607},
	}

	sstablePath := createTestSSTable(t, tmpDir, channels, 10)
	study := studyForBDFExport("bdf_meta", channels, sstablePath)

	exportedPath := filepath.Join(tmpDir, "out.bdf")
	result, err := NewEDFExporter().Export(study, exportedPath)
	require.NoError(t, err)
	assert.Equal(t, FormatBDFPlus, result.SourceFileFormat)

	r, err := edflib.OpenRead(exportedPath, false)
	require.NoError(t, err)
	defer r.Close()
	assert.True(t, edflib.IsBDF(r.Header().FileType))
	assert.Equal(t, -8388608, r.Header().Signals[1].DigitalMin)
	assert.Equal(t, 8388607, r.Header().Signals[1].DigitalMax)
}

// TestEDFExportRejectsInvalidPhysicalRange rejects physical_min >= physical_max.
func TestEDFExportRejectsInvalidPhysicalRange(t *testing.T) {
	ch := domain.ChannelDef{
		ChannelID: 0, Label: "EEG", SampleRate: 10, SamplesPerRecord: 10,
		PhysicalMin: 0, PhysicalMax: 0,
		DigitalMin: -32768, DigitalMax: 32767,
	}
	err := validateChannelDefForEDFExport(ch, 1.0)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "physical_min")
}

// TestEDFExportRoundTrip verifies that data exported to EDF can be re-imported
// and the original values are preserved.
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
	_, err = NewEDFExporter().Export(study, exported)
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

func TestEDFExportRoundTrip(t *testing.T) {
	tmpDir := t.TempDir()

	channels := []domain.ChannelDef{
		{ChannelID: 0, Label: "CH0", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 10, SamplesPerRecord: 10, PhysicalMin: -500, PhysicalMax: 500, DigitalMin: -32768, DigitalMax: 32767},
		{ChannelID: 1, Label: "CH1", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 10, SamplesPerRecord: 10, PhysicalMin: -500, PhysicalMax: 500, DigitalMin: -32768, DigitalMax: 32767},
	}

	sstablePath := createTestSSTable(t, tmpDir, channels, 20)

	study := studyForExport("roundtrip", channels, sstablePath)

	// Export
	exporter := NewEDFExporter()
	exportedPath := filepath.Join(tmpDir, "roundtrip.edf")
	_, err := exporter.Export(study, exportedPath)
	require.NoError(t, err)

	// Re-import using existing EDFImporter
	importer := NewEDFImporter(tmpDir, 0, eegcodec.BlockCodecBalanced, eegcodec.LossyCodecNone, eegcodec.DefaultLossyParams())
	result, err := importer.Import(exportedPath, "reimported", domain.StudyAttrs{})
	require.NoError(t, err)
	assert.Equal(t, 2, result.NumChannels)

	// Read the re-imported SSTable and compare
	reader, err := sstable.NewReader(result.SSTablePath)
	require.NoError(t, err)
	defer reader.Close()

	// Read original data
	origReader, err := sstable.NewReader(sstablePath)
	require.NoError(t, err)
	defer origReader.Close()

	for _, ch := range channels {
		origSamples, err := origReader.ReadChannel(ch.ChannelID)
		require.NoError(t, err)

		reimportedSamples, err := reader.ReadChannel(ch.ChannelID)
		require.NoError(t, err)

		// Compare (may have padding at end due to record alignment)
		compareLen := min(len(origSamples), len(reimportedSamples))
		for i := 0; i < compareLen; i++ {
			assert.Equal(t, origSamples[i], reimportedSamples[i],
				"channel %d sample %d mismatch", ch.ChannelID, i)
		}
	}
}

func TestEDFExportNoChannels(t *testing.T) {
	exporter := NewEDFExporter()
	study := &storage.StudyRecord{Study: &domain.Study{
		StudyID:  "empty",
		Channels: []domain.ChannelDef{},
	}, SSTableFiles: []domain.SSTableRef{{FilePath: "dummy.edb"}}}
	_, err := exporter.Export(study, "test.edf")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "no channels")
}

func TestEDFExportRequiresSourceFileFormat(t *testing.T) {
	tmpDir := t.TempDir()
	channels := []domain.ChannelDef{
		{ChannelID: 0, Label: "CH0", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 10, SamplesPerRecord: 10, PhysicalMin: -500, PhysicalMax: 500, DigitalMin: -32768, DigitalMax: 32767},
	}
	sstablePath := createTestSSTable(t, tmpDir, channels, 10)
	study := &storage.StudyRecord{Study: &domain.Study{
		Channels:         channels,
		DataRecordDurSec: 1.0,
		RecordStartTime:  time.Date(2024, 1, 15, 10, 30, 0, 0, time.UTC),
	}, SSTableFiles: []domain.SSTableRef{{FilePath: sstablePath}}}
	_, err := NewEDFExporter().Export(study, filepath.Join(tmpDir, "out.edf"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "source_file_format")
}

func TestEDFExportNoSSTables(t *testing.T) {
	exporter := NewEDFExporter()
	study := &storage.StudyRecord{Study: &domain.Study{
		StudyID: "empty",
		Channels: []domain.ChannelDef{
			{ChannelID: 0, Label: "CH1"},
		},
	}}
	_, err := exporter.Export(study, "test.edf")
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "no SSTable files")
}

func TestEDFExportInvalidSSTable(t *testing.T) {
	exporter := NewEDFExporter()
	study := &storage.StudyRecord{Study: &domain.Study{
		StudyID: "bad",
		Channels: []domain.ChannelDef{
			{ChannelID: 0, Label: "CH1"},
		},
	}, SSTableFiles: []domain.SSTableRef{{FilePath: "nonexistent.edb"}}}
	_, err := exporter.Export(study, "test.edf")
	assert.Error(t, err)
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func TestEDFRejectsGapsAndPartialRecords(t *testing.T) {
	dir := t.TempDir()
	channels := []domain.ChannelDef{{ChannelID: 0, Label: "C", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 10, SamplesPerRecord: 10, PhysicalMin: -100, PhysicalMax: 100, DigitalMin: -2048, DigitalMax: 2047}}
	for _, start := range []uint64{0, 1} {
		path := filepath.Join(dir, "input.edb")
		w, err := sstable.NewWriter(path, domain.DefaultWindowDurationMs)
		require.NoError(t, err)
		require.NoError(t, w.WriteChannelDirectory(channels))
		require.NoError(t, w.WriteBlock(0, []domain.ColumnChunk{{ChannelID: 0, StartIndex: start, DataType: domain.DataTypeADC_RAW_INT16, Samples: make([]int16, 9)}}))
		require.NoError(t, w.Close())
		target := filepath.Join(dir, "out.edf")
		_, err = NewEDFExporter().Export(studyForExport("s", channels, path), target)
		require.ErrorContains(t, err, []string{"incomplete", "gap"}[start])
		require.NoFileExists(t, target)
	}
}

func TestExportClassicRecordingsWithPlusWriter(t *testing.T) {
	for _, format := range []string{FormatEDF, FormatBDF} {
		t.Run(format, func(t *testing.T) {
			dir := t.TempDir()
			channels := []domain.ChannelDef{{ChannelID: 0, Label: "C", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 10, SamplesPerRecord: 10, PhysicalMin: -100, PhysicalMax: 100, DigitalMin: -2048, DigitalMax: 2047}}
			study := studyForExport("s", channels, createTestSSTable(t, dir, channels, 10))
			study.SourceFileFormat = format
			target := filepath.Join(dir, "out."+format)
			result, err := NewEDFExporter().Export(study, target)
			require.NoError(t, err)
			require.Equal(t, format+"plus", result.SourceFileFormat)
			r, err := edflib.OpenRead(target, false)
			require.NoError(t, err)
			defer r.Close()
			require.Equal(t, format+"plus", FileTypeName(r.Header().FileType))
			require.Equal(t, 2047, r.Header().Signals[0].DigitalMax)
		})
	}
}

func TestEDFDoesNotSilentlyClipOutOfRangeSamples(t *testing.T) {
	dir := t.TempDir()
	channels := []domain.ChannelDef{{ChannelID: 0, Label: "C", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 10, SamplesPerRecord: 10, PhysicalMin: -100, PhysicalMax: 100, DigitalMin: -1000, DigitalMax: 1000}}
	study := studyForExport("s", channels, createTestSSTable(t, dir, channels, 10))
	target := filepath.Join(dir, "out.edf")
	require.NoError(t, os.WriteFile(target, []byte("keep"), 0600))
	_, err := NewEDFExporter().Export(study, target)
	require.ErrorContains(t, err, "channel 0 index 1: digital sample 1001")
	got, err := os.ReadFile(target)
	require.NoError(t, err)
	require.Equal(t, "keep", string(got))
}
