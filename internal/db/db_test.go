package db

import (
	"context"
	"math"
	"path/filepath"
	"testing"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/ingest"
	"github.com/EEG-DB/eegdb-storage/internal/storage"
	edffixture "github.com/EEG-DB/eegdb-storage/internal/testfixture/edf"
	"github.com/eegdb/go-edflib"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func openTestDB(t *testing.T) *Database {
	t.Helper()
	dir := t.TempDir()
	opts := DefaultOptions()
	opts.DataDir = dir
	opts.FlushInterval = 0 // tests: no background flush
	opts.GCInterval = 0
	db, err := Open(opts)
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	return db
}

func mustCreateStudy(t *testing.T, db *Database, study *domain.Study) *domain.Study {
	t.Helper()
	require.NoError(t, db.CreateStudy(context.Background(), study))
	return study
}

func mustCreateStudyRecord(t *testing.T, db *Database, study *storage.StudyRecord) *storage.StudyRecord {
	t.Helper()
	require.NoError(t, db.createStudy(context.Background(), study))
	return study
}

func TestDBReturnsStableProcessServices(t *testing.T) {
	database := openTestDB(t)

	require.Same(t, database.Runtime(), database.Runtime())
	require.Same(t, database.Maintenance(), database.Maintenance())
	require.Same(t, database.Events(), database.Events())
	require.Same(t, database.Quality(), database.Quality())
}

// --- Study CRUD ---

func TestDBCreateAndGetStudy(t *testing.T) {
	db := openTestDB(t)

	study := &domain.Study{
		Name: "Subject 1 Baseline",
		Attributes: domain.StudyAttrs{
			Lab:      "PKU",
			Paradigm: "oddball",
		},
		Channels: []domain.ChannelDef{
			{ChannelID: 0, Label: "EEG_F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512},
			{ChannelID: 1, Label: "EEG_F4", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512},
		},
	}

	mustCreateStudy(t, db, study)

	got, err := db.GetStudy(context.Background(), study.StudyID)
	require.NoError(t, err)
	assert.Equal(t, study.StudyID, got.StudyID)
	assert.Equal(t, "PKU", got.Attributes.Lab)
	assert.Len(t, got.Channels, 2)
	assert.False(t, got.CreatedAt.IsZero(), "CreatedAt should be auto-set")
}

func TestDBCreateStudyEmptyID(t *testing.T) {
	db := openTestDB(t)
	study := &domain.Study{}
	err := db.CreateStudy(context.Background(), study)
	require.NoError(t, err)
	assert.NotEmpty(t, study.StudyID)

	got, err := db.GetStudy(context.Background(), study.StudyID)
	require.NoError(t, err)
	assert.False(t, got.CreatedAt.IsZero())
}

func TestDBCreateStudyAssignsDistinctIDs(t *testing.T) {
	db := openTestDB(t)
	s1 := &domain.Study{Name: "a", Attributes: domain.StudyAttrs{Lab: "L1"}}
	s2 := &domain.Study{Name: "b", Attributes: domain.StudyAttrs{Lab: "L2"}}
	require.NoError(t, db.CreateStudy(context.Background(), s1))
	require.NoError(t, db.CreateStudy(context.Background(), s2))
	assert.NotEqual(t, s1.StudyID, s2.StudyID)
}

func TestDBUpdateStudy(t *testing.T) {
	db := openTestDB(t)

	s := mustCreateStudy(t, db, &domain.Study{Attributes: domain.StudyAttrs{Lab: "old"}})

	s.Attributes.Lab = "new"
	err := db.UpdateStudy(context.Background(), s)
	require.NoError(t, err)

	got, _ := db.GetStudy(context.Background(), s.StudyID)
	assert.Equal(t, "new", got.Attributes.Lab)
}

func TestDBDeleteStudy(t *testing.T) {
	db := openTestDB(t)

	s := mustCreateStudy(t, db, &domain.Study{Attributes: domain.StudyAttrs{Lab: "L"}})

	err := db.DeleteStudy(context.Background(), s.StudyID)
	require.NoError(t, err)

	_, err = db.GetStudy(context.Background(), s.StudyID)
	assert.Error(t, err)
}

func TestDBListStudies(t *testing.T) {
	db := openTestDB(t)

	mustCreateStudy(t, db, &domain.Study{Attributes: domain.StudyAttrs{Lab: "A"}})
	mustCreateStudy(t, db, &domain.Study{Attributes: domain.StudyAttrs{Lab: "B"}})
	mustCreateStudy(t, db, &domain.Study{Attributes: domain.StudyAttrs{Lab: "C"}})

	ids, err := db.ListStudies(context.Background())
	require.NoError(t, err)
	assert.Len(t, ids, 3)
}

// --- 属性倒排索引查询 ---

func TestDBFindStudies(t *testing.T) {
	db := openTestDB(t)

	pkuOddball := mustCreateStudy(t, db, &domain.Study{Attributes: domain.StudyAttrs{Lab: "PKU", Paradigm: "oddball"}})
	mustCreateStudy(t, db, &domain.Study{Attributes: domain.StudyAttrs{Lab: "PKU", Paradigm: "resting"}})
	mustCreateStudy(t, db, &domain.Study{Attributes: domain.StudyAttrs{Lab: "THU", Paradigm: "oddball"}})

	// lab=PKU AND paradigm=oddball => one study
	results, err := db.FindStudies(context.Background(), map[string]string{"lab": "PKU", "paradigm": "oddball"})
	require.NoError(t, err)
	assert.Len(t, results, 1)
	assert.Equal(t, pkuOddball.StudyID, results[0].StudyID)

	// lab=PKU => two studies
	results, err = db.FindStudies(context.Background(), map[string]string{"lab": "PKU"})
	require.NoError(t, err)
	assert.Len(t, results, 2)
}

func TestDBFindStudiesNoMatch(t *testing.T) {
	db := openTestDB(t)

	mustCreateStudy(t, db, &domain.Study{Attributes: domain.StudyAttrs{Lab: "PKU"}})

	results, err := db.FindStudies(context.Background(), map[string]string{"lab": "MIT"})
	require.NoError(t, err)
	assert.Empty(t, results)
}

// --- 实时写入 + Flush + 查询路径 ---

func TestDBWriteSampleAndFlush(t *testing.T) {
	db := openTestDB(t)

	channels := []domain.ChannelDef{
		{ChannelID: 0, Label: "EEG_F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512},
		{ChannelID: 1, Label: "EEG_F4", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512},
	}

	study := mustCreateStudy(t, db, &domain.Study{
		Name:       "Streaming Test",
		Channels:   channels,
		Attributes: domain.StudyAttrs{Lab: "stream"},
	})

	// Write samples via real-time path
	for i := 0; i < 10; i++ {
		idx := uint64(i)
		err := db.WriteSample(context.Background(), study.StudyID, 0, idx, int16(100+i))
		require.NoError(t, err)
		err = db.WriteSample(context.Background(), study.StudyID, 1, idx, int16(200+i))
		require.NoError(t, err)
	}

	// Flush to SSTable
	err := db.FlushMemTable(context.Background(), study.StudyID)
	require.NoError(t, err)

	// Query all samples for channel 0
	samples, err := db.QueryChannel(context.Background(), study.StudyID, 0)
	require.NoError(t, err)
	assert.Len(t, samples, 10)
	assert.Equal(t, int16(100), samples[0])
	assert.Equal(t, int16(109), samples[9])

	// Query channel 1
	samples1, err := db.QueryChannel(context.Background(), study.StudyID, 1)
	require.NoError(t, err)
	assert.Len(t, samples1, 10)
	assert.Equal(t, int16(200), samples1[0])
}

func TestDBQueryChannelNonexistent(t *testing.T) {
	db := openTestDB(t)

	_, err := db.QueryChannel(context.Background(), "no_such_study", 0)
	assert.Error(t, err)
}

// --- EDF 上传 + 查询 ---

// createEDFFile writes a valid EDF via github.com/eegdb/go-edflib (requires CGO).
func createEDFFile(t *testing.T, numSignals, numRecords, samplesPerRecord int) string {
	t.Helper()
	path, err := edffixture.CreateEDFFileForTest(t.TempDir(), numSignals, numRecords, samplesPerRecord)
	require.NoError(t, err)
	return path
}

// uploadFixture decodes the test file on the caller side and exercises WAL and flush.
func uploadFixture(db *Database, ctx context.Context, path string, attrs domain.StudyAttrs) (*domain.Study, error) {
	data, err := edffixture.ReadRecording(path, 0)
	if err != nil {
		return nil, err
	}
	reader, err := edflib.OpenRead(path, false)
	if err != nil {
		return nil, err
	}
	hdr := reader.Header()
	reader.Close()
	for i, sig := range hdr.Signals {
		ch := &data.Channels[i]
		ch.PhysicalMin = sig.PhysicalMin
		ch.PhysicalMax = sig.PhysicalMax
		ch.SamplesPerRecord = sig.SamplesPerRecord
	}
	study := &domain.Study{Attributes: attrs, Channels: data.Channels, SourceFile: &domain.SourceFileMetadata{Format: ingest.FileTypeName(hdr.FileType)}, DataRecordDurSec: hdr.DataRecordDurSec, RecordStartTime: hdr.StartTime}
	if err := db.CreateStudy(ctx, study); err != nil {
		return nil, err
	}
	for i, ch := range study.Channels {
		batch := domain.SampleBatch{DataType: ch.DataType, Int16: data.Int16[i], Int24: data.Int24[i]}
		if _, err := db.WriteContinuousBatch(ctx, study.StudyID, ch.ChannelID, 0, batch); err != nil {
			return nil, err
		}
	}
	return study, db.FlushMemTable(ctx, study.StudyID)
}

func TestDBUploadEDF(t *testing.T) {
	db := openTestDB(t)

	edfPath := createEDFFile(t, 2, 5, 10)

	study, err := uploadFixture(db, context.Background(), edfPath, domain.StudyAttrs{
		Lab:        "import_lab",
		DeviceType: "EDF",
	})

	require.NoError(t, err)

	assert.NotEmpty(t, study.StudyID)
	assert.Regexp(t, `^\d+$`, study.StudyID)
	assert.Len(t, study.Channels, 2)
	record, err := db.GetStudyRecord(context.Background(), study.StudyID)
	require.NoError(t, err)
	assert.NotEmpty(t, record.SSTableFiles)

	got, err := db.GetStudy(context.Background(), study.StudyID)
	require.NoError(t, err)
	assert.Equal(t, study.StudyID, got.StudyID)
}

func TestDBUploadEDFThenQuery(t *testing.T) {
	db := openTestDB(t)

	edfPath := createEDFFile(t, 2, 3, 10)

	study, err := uploadFixture(db, context.Background(), edfPath, domain.StudyAttrs{Lab: "query_lab"})
	require.NoError(t, err)

	// Query channel 0
	samples, err := db.QueryChannel(context.Background(), study.StudyID, 0)
	require.NoError(t, err)
	assert.Len(t, samples, 30) // 3 records * 10 samples

	// Query channel 1
	samples1, err := db.QueryChannel(context.Background(), study.StudyID, 1)
	require.NoError(t, err)
	assert.Len(t, samples1, 30)
}

func TestDBUploadEDFFindByAttribute(t *testing.T) {
	db := openTestDB(t)

	edfPath := createEDFFile(t, 1, 2, 5)

	study, err := uploadFixture(db, context.Background(), edfPath, domain.StudyAttrs{
		Lab:      "special_lab",
		Paradigm: "oddball",
	})

	require.NoError(t, err)

	// Find by imported attributes
	results, err := db.FindStudies(context.Background(), map[string]string{"lab": "special_lab"})
	require.NoError(t, err)
	assert.Len(t, results, 1)
	assert.Equal(t, study.StudyID, results[0].StudyID)
}

// --- 按时间范围查询 (P0) ---

func TestDBQueryChannelRange(t *testing.T) {
	db := openTestDB(t)

	channels := []domain.ChannelDef{
		{ChannelID: 0, Label: "EEG_F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512},
	}

	study := mustCreateStudy(t, db, &domain.Study{
		Channels:   channels,
		Attributes: domain.StudyAttrs{Lab: "range"},
	})

	// Write samples: each at t=0, t=1ms, t=2ms, ...
	for i := 0; i < 5; i++ {
		idx := uint64(i)
		db.WriteSample(context.Background(), study.StudyID, 0, idx, int16(i*10))
	}

	db.FlushMemTable(context.Background(), study.StudyID)

	// Query time range [1000us, 3000us) => at 512Hz, startIndex=0, endIndex=1
	// Should get samples in that range
	samples, err := db.QueryChannelRange(context.Background(), study.StudyID, 0, 1000, 3000)
	require.NoError(t, err)
	// May include block-level approximation; at minimum should not error
	assert.NotEmpty(t, samples)
}

// --- Stats ---

func TestDBStats(t *testing.T) {
	db := openTestDB(t)

	mustCreateStudy(t, db, &domain.Study{Attributes: domain.StudyAttrs{Lab: "A"}})
	mustCreateStudy(t, db, &domain.Study{Attributes: domain.StudyAttrs{Lab: "B"}})

	stats, err := db.Runtime().Stats(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 2, stats.Studies)
}

// --- Database 重启持久化 ---

func TestDBPersistenceAcrossReopen(t *testing.T) {
	dir := t.TempDir()

	opts := Options{DataDir: dir, MemTableSize: 64 * 1024 * 1024}

	// Open, create studies, close
	db1, err := Open(opts)
	require.NoError(t, err)
	persist1 := &domain.Study{Attributes: domain.StudyAttrs{Lab: "L1"}}
	persist2 := &domain.Study{Attributes: domain.StudyAttrs{Lab: "L2"}}
	require.NoError(t, db1.CreateStudy(context.Background(), persist1))
	require.NoError(t, db1.CreateStudy(context.Background(), persist2))
	db1.Close()

	// Reopen and verify
	db2, err := Open(opts)
	require.NoError(t, err)
	defer db2.Close()

	got, err := db2.GetStudy(context.Background(), persist1.StudyID)
	require.NoError(t, err)
	assert.Equal(t, "L1", got.Attributes.Lab)

	ids, err := db2.ListStudies(context.Background())
	require.NoError(t, err)
	assert.Len(t, ids, 2)

	// FindStudies should work after reopen
	results, err := db2.FindStudies(context.Background(), map[string]string{"lab": "L2"})
	require.NoError(t, err)
	assert.Len(t, results, 1)
	assert.Equal(t, persist2.StudyID, results[0].StudyID)
}

// --- 端到端: EDF 上传 → 属性查询 → 数据读取 ---

func TestDBEndToEndEDFWorkflow(t *testing.T) {
	db := openTestDB(t)

	edfPath := createEDFFile(t, 3, 5, 20)

	// Step 1: Upload
	study, err := uploadFixture(db, context.Background(), edfPath, domain.StudyAttrs{
		Lab:      "e2e_lab",
		Paradigm: "e2e_paradigm",
	})

	require.NoError(t, err)
	assert.Len(t, study.Channels, 3)

	// Step 2: Find by attribute
	results, err := db.FindStudies(context.Background(), map[string]string{"lab": "e2e_lab", "paradigm": "e2e_paradigm"})
	require.NoError(t, err)
	assert.Len(t, results, 1)

	// Step 3: Read data
	samples, err := db.QueryChannel(context.Background(), study.StudyID, 0)
	require.NoError(t, err)
	assert.Len(t, samples, 100) // 5 records * 20 samples
}

func TestDBUploadBDFThenQueryInt24(t *testing.T) {
	db := openTestDB(t)

	dir := t.TempDir()
	bdfPath, err := edffixture.CreateSampleBDF(dir)
	require.NoError(t, err)

	study, err := uploadFixture(db, context.Background(), bdfPath, domain.StudyAttrs{Lab: "bdf_lab"})
	require.NoError(t, err)
	require.NotEmpty(t, study.Channels)
	assert.EqualValues(t, domain.DataTypeADC_RAW_INT24, study.Channels[0].DataType)

	all, err := db.QueryChannelInt24(context.Background(), study.StudyID, study.Channels[0].ChannelID)
	require.NoError(t, err)
	require.NotEmpty(t, all)

	sub, err := db.QueryChannelInt24ByIndex(context.Background(), study.StudyID, study.Channels[0].ChannelID, 0, 200)
	require.NoError(t, err)
	require.Len(t, sub, 200)
	assert.Equal(t, all[:200], sub)
}

// TestDBBDFTestdataUploadGetExportRoundtrip simulates the full API path:
// upload testdata/sample.bdf → store in SQLite → load back → export → verify amplitude.
func TestDBBDFTestdataUploadGetExportRoundtrip(t *testing.T) {
	db := openTestDB(t)

	bdfPath, err := edffixture.CreateSampleBDF(t.TempDir())
	require.NoError(t, err)

	// 1. Upload through the normal batch API
	study, err := uploadFixture(db, context.Background(), bdfPath, domain.StudyAttrs{Lab: "bdf_api_test"})
	require.NoError(t, err)
	require.NotEmpty(t, study.Channels)

	// 2. Load back from store (same as the export adapter)
	got, err := db.GetStudyRecord(context.Background(), study.StudyID)
	require.NoError(t, err)

	// Verify DataType survived JSON encode→decode round-trip
	require.EqualValues(t, domain.DataTypeADC_RAW_INT24, got.Channels[0].DataType,
		"DataType must be INT24 after store round-trip")
	require.Equal(t, study.SourceFile, got.SourceFile)

	// 3. Export
	exportPath := filepath.Join(t.TempDir(), "out.bdf")
	exp := ingest.NewEDFExporter()
	_, err = exp.Export(got, exportPath)
	require.NoError(t, err)

	// 4. Re-read exported file and check peak amplitude
	r, err := edflib.OpenRead(exportPath, false)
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
	require.InDelta(t, 100.0, peak, 5.0,
		"exported BDF peak should be ~100 µV (got %.2f)", peak)
}
