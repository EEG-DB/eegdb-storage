package db

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/sstable"
	"github.com/EEG-DB/eegdb-storage/internal/storage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func openTestDBExtra(t *testing.T) (*Database, string) {
	t.Helper()
	dir := t.TempDir()
	opts := Options{
		DataDir:             dir,
		MemTableSize:        64 * 1024 * 1024,
		MaxBlockDurationSec: domain.DefaultMaxBlockDurationSec,
	}
	db, err := Open(opts)
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	return db, dir
}

func TestDBUpdateStudyNotFound(t *testing.T) {
	db, _ := openTestDBExtra(t)

	err := db.UpdateStudy(context.Background(), &domain.Study{
		StudyID: "nonexistent",
		Name:    "test",
	})
	assert.Error(t, err)
}

func TestDBDeleteStudyNotFound(t *testing.T) {
	db, _ := openTestDBExtra(t)

	err := db.DeleteStudy(context.Background(), "nonexistent")
	assert.Error(t, err)
}

func TestDBGetStudyNotFound(t *testing.T) {
	db, _ := openTestDBExtra(t)

	_, err := db.GetStudy(context.Background(), "nonexistent")
	assert.Error(t, err)
}

func TestDBCreateStudyEmptyIDExtra(t *testing.T) {
	db, _ := openTestDBExtra(t)

	study := &domain.Study{}
	err := db.CreateStudy(context.Background(), study)
	require.NoError(t, err)
	assert.NotEmpty(t, study.StudyID)
}

func TestDBQueryChannelFromNonexistentStudy(t *testing.T) {
	db, _ := openTestDBExtra(t)

	_, err := db.QueryChannel(context.Background(), "nonexistent", 0)
	assert.Error(t, err)
}

func TestDBQueryChannelRangeFromNonexistentStudy(t *testing.T) {
	db, _ := openTestDBExtra(t)

	_, err := db.QueryChannelRange(context.Background(), "nonexistent", 0, 0, 1000000)
	assert.Error(t, err)
}

func TestDBFlushMemTableNonexistentStudy(t *testing.T) {
	db, _ := openTestDBExtra(t)

	err := db.FlushMemTable(context.Background(), "nonexistent")
	assert.Error(t, err)
}

func TestDBListStudiesEmpty(t *testing.T) {
	db, _ := openTestDBExtra(t)

	ids, err := db.ListStudies(context.Background())
	require.NoError(t, err)
	assert.Empty(t, ids)
}

func TestDBStatsExtra(t *testing.T) {
	db, _ := openTestDBExtra(t)

	mustCreateStudy(t, db, &domain.Study{
		Name: "Study 1",
		Attributes: domain.StudyAttrs{
			Lab: "lab1",
		},
	})
	mustCreateStudy(t, db, &domain.Study{
		Name: "Study 2",
		Attributes: domain.StudyAttrs{
			Lab: "lab2",
		},
	})

	stats, err := db.Runtime().Stats(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 2, stats.Studies)
	assert.Equal(t, 2, stats.IndexStats.NumStudies)
	assert.Empty(t, stats.StorageStats)
	assert.NotEmpty(t, stats.DataDir)
}

func TestDBCheckValidReferencedSSTable(t *testing.T) {
	db, dir := openTestDBExtra(t)
	path := writeCheckSSTable(t, dir, "valid.edb")
	info, err := os.Stat(path)
	require.NoError(t, err)

	study := &storage.StudyRecord{
		Study: &domain.Study{
			Name: "check valid",
			Channels: []domain.ChannelDef{
				{ChannelID: 0, Label: "C3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 256},
			},
		},
		SSTableFiles: []domain.SSTableRef{{
			FilePath:  path,
			NumBlocks: 1,
			DataSize:  info.Size(),
		}},
	}
	mustCreateStudyRecord(t, db, study)

	result, err := db.Maintenance().Check(context.Background())
	require.NoError(t, err)
	assert.True(t, result.OK)
	assert.Equal(t, 1, result.ReferencedSSTables)
	assert.Equal(t, 1, result.CheckedSSTables)
	assert.Empty(t, result.Issues)
}

func TestDBCheckDetectsMissingAndOrphanSSTables(t *testing.T) {
	db, dir := openTestDBExtra(t)
	orphanPath := writeCheckSSTable(t, dir, "orphan.edb")
	require.FileExists(t, orphanPath)

	study := &storage.StudyRecord{
		Study: &domain.Study{
			Name: "check missing",
			Channels: []domain.ChannelDef{
				{ChannelID: 0, Label: "C3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 256},
			},
		},
		SSTableFiles: []domain.SSTableRef{{
			FilePath: filepath.Join(dir, "sstables", "missing.edb"),
		}},
	}
	mustCreateStudyRecord(t, db, study)

	result, err := db.Maintenance().Check(context.Background())
	require.NoError(t, err)
	assert.False(t, result.OK)
	assert.Equal(t, 1, result.MissingSSTables)
	assert.Equal(t, 1, result.OrphanSSTables)
	assert.Len(t, result.Issues, 2)
}

func TestDBBackupRestoreRoundTrip(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	backupDir := filepath.Join(root, "backup")
	restoreDir := filepath.Join(root, "restore")
	database, err := Open(Options{
		DataDir:      dataDir,
		MemTableSize: 64 * 1024 * 1024,
	})
	require.NoError(t, err)

	study := mustCreateStudy(t, database, &domain.Study{
		Name: "backup",
		Channels: []domain.ChannelDef{
			{ChannelID: 0, Label: "C3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 256},
		},
	})
	_, err = database.WriteContinuousBatch(context.Background(), study.StudyID, 0, 0, domain.SampleBatch{
		DataType: domain.DataTypeADC_RAW_INT16, Int16: []int16{7, 8, 9},
	})
	require.NoError(t, err)
	manifest, err := database.Maintenance().Backup(context.Background(), backupDir)
	require.NoError(t, err)
	require.NotEmpty(t, manifest.Files)
	require.NoError(t, database.Close())

	restoredManifest, err := RestoreBackup(context.Background(), backupDir, restoreDir)
	require.NoError(t, err)
	assert.Equal(t, len(manifest.Files), len(restoredManifest.Files))

	restored, err := Open(Options{
		DataDir:      restoreDir,
		MemTableSize: 64 * 1024 * 1024,
	})
	require.NoError(t, err)
	t.Cleanup(func() { restored.Close() })
	got, err := restored.QueryChannelByIndex(context.Background(), study.StudyID, 0, 0, 3)
	require.NoError(t, err)
	assert.Equal(t, []int16{7, 8, 9}, got)
}

func TestRestoreBackupHonorsCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := RestoreBackup(ctx, "unused-backup", "unused-destination")

	require.ErrorIs(t, err, context.Canceled)
}

func TestRestoreBackupRejectsChecksumMismatch(t *testing.T) {
	root := t.TempDir()
	dataDir := filepath.Join(root, "data")
	backupDir := filepath.Join(root, "backup")
	restoreDir := filepath.Join(root, "restore")
	database, err := Open(Options{
		DataDir:      dataDir,
		MemTableSize: 64 * 1024 * 1024,
	})
	require.NoError(t, err)
	study := mustCreateStudy(t, database, &domain.Study{
		Name: "backup bad checksum",
		Channels: []domain.ChannelDef{
			{ChannelID: 0, Label: "C3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 256},
		},
	})
	_, err = database.WriteContinuousBatch(context.Background(), study.StudyID, 0, 0, domain.SampleBatch{
		DataType: domain.DataTypeADC_RAW_INT16, Int16: []int16{1},
	})
	require.NoError(t, err)
	manifest, err := database.Maintenance().Backup(context.Background(), backupDir)
	require.NoError(t, err)
	require.NoError(t, database.Close())
	require.NotEmpty(t, manifest.Files)

	target := filepath.Join(backupDir, "data", filepath.FromSlash(manifest.Files[0].Path))
	require.NoError(t, os.WriteFile(target, []byte("tampered"), 0644))

	_, err = RestoreBackup(context.Background(), backupDir, restoreDir)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "mismatch")
}

func TestDBFindStudiesEmpty(t *testing.T) {
	db, _ := openTestDBExtra(t)

	// No studies indexed
	results, err := db.FindStudies(context.Background(), map[string]string{"lab": "lab1"})
	require.NoError(t, err)
	assert.Empty(t, results)
}

func writeCheckSSTable(t *testing.T, dataDir, name string) string {
	t.Helper()
	path := filepath.Join(dataDir, "sstables", name)
	writer, err := sstable.NewWriter(path, domain.DefaultWindowDurationMs)
	require.NoError(t, err)
	channels := []domain.ChannelDef{
		{ChannelID: 0, Label: "C3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 256},
	}
	require.NoError(t, writer.WriteChannelDirectory(channels))
	require.NoError(t, writer.WriteBlock(0, []domain.ColumnChunk{{
		ChannelID: 0,
		DataType:  domain.DataTypeADC_RAW_INT16,
		Samples:   []int16{1, 2, 3},
	}}))
	require.NoError(t, writer.Close())
	return path
}

func TestDBFindStudiesNonExistentAttribute(t *testing.T) {
	db, _ := openTestDBExtra(t)

	mustCreateStudy(t, db, &domain.Study{
		Name: "Study 1",
		Attributes: domain.StudyAttrs{
			Lab: "lab1",
		},
	})

	// Search for attribute that doesn't match
	results, err := db.FindStudies(context.Background(), map[string]string{"lab": "lab2"})
	require.NoError(t, err)
	assert.Empty(t, results)
}

func TestDBWriteSampleAndQueryNonexistentChannel(t *testing.T) {
	db, _ := openTestDBExtra(t)

	s := mustCreateStudy(t, db, &domain.Study{
		Name: "Study 1",
		Channels: []domain.ChannelDef{
			{ChannelID: 0, Label: "EEG_F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512},
		},
	})

	// Query channel that doesn't exist in SSTable
	samples, err := db.QueryChannel(context.Background(), s.StudyID, 99)
	require.NoError(t, err)
	assert.Empty(t, samples)
}

func TestDBQueryChannelWithCorruptedSSTable(t *testing.T) {
	db, _ := openTestDBExtra(t)

	sstPath := "/nonexistent/path/file.edb"

	s := mustCreateStudyRecord(t, db, &storage.StudyRecord{
		Study: &domain.Study{
			Name: "Study 1",
			Channels: []domain.ChannelDef{
				{ChannelID: 0, Label: "EEG_F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512},
			},
		},
		SSTableFiles: []domain.SSTableRef{
			{FilePath: sstPath},
		},
	})

	_, err := db.QueryChannel(context.Background(), s.StudyID, 0)
	require.ErrorContains(t, err, "open SSTable")
}

func TestDBQueryChannelRangeWithCorruptedSSTable(t *testing.T) {
	db, _ := openTestDBExtra(t)

	sstPath := "/nonexistent/path/file2.edb"

	s := mustCreateStudyRecord(t, db, &storage.StudyRecord{
		Study: &domain.Study{
			Name: "Study 1",
			Channels: []domain.ChannelDef{
				{ChannelID: 0, Label: "EEG_F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512},
			},
		},
		SSTableFiles: []domain.SSTableRef{
			{FilePath: sstPath},
		},
	})

	_, err := db.QueryChannelRange(context.Background(), s.StudyID, 0, 0, 1000000)
	require.ErrorContains(t, err, "open SSTable")
}

func TestDBWriteSampleAndFlushEmptyMemtable(t *testing.T) {
	db, _ := openTestDBExtra(t)

	s := mustCreateStudy(t, db, &domain.Study{
		Name: "Study 1",
		Channels: []domain.ChannelDef{
			{ChannelID: 0, Label: "EEG_F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512},
		},
	})

	err := db.FlushMemTable(context.Background(), s.StudyID)
	require.NoError(t, err)
}

func TestDBMultipleSSTableFiles(t *testing.T) {
	db, dir := openTestDBExtra(t)

	sstPath1 := filepath.Join(dir, "sstables", "test1.edb")
	sstPath2 := filepath.Join(dir, "sstables", "test2.edb")

	s := mustCreateStudyRecord(t, db, &storage.StudyRecord{
		Study: &domain.Study{
			Name: "Study 1",
			Channels: []domain.ChannelDef{
				{ChannelID: 0, Label: "EEG_F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512},
			},
		},
		SSTableFiles: []domain.SSTableRef{
			{FilePath: sstPath1},
			{FilePath: sstPath2},
		},
	})

	_, err := db.QueryChannel(context.Background(), s.StudyID, 0)
	require.ErrorContains(t, err, "open SSTable")
}

func TestDBCreateStudyWithAutoTimestamp(t *testing.T) {
	db, _ := openTestDBExtra(t)

	before := time.Now().UTC()
	study := mustCreateStudy(t, db, &domain.Study{Name: "Study 1"})
	after := time.Now().UTC()

	got, err := db.GetStudy(context.Background(), study.StudyID)
	require.NoError(t, err)
	assert.True(t, !got.CreatedAt.IsZero())
	assert.True(t, got.CreatedAt.After(before) || got.CreatedAt.Equal(before))
	assert.True(t, got.CreatedAt.Before(after) || got.CreatedAt.Equal(after))
}

func TestDBDeleteStudyRemovesFromIndex(t *testing.T) {
	db, _ := openTestDBExtra(t)

	s := mustCreateStudy(t, db, &domain.Study{
		Name: "Study 1",
		Attributes: domain.StudyAttrs{
			Lab: "lab1",
		},
	})

	results, _ := db.FindStudies(context.Background(), map[string]string{"lab": "lab1"})
	assert.Len(t, results, 1)

	db.DeleteStudy(context.Background(), s.StudyID)

	results, _ = db.FindStudies(context.Background(), map[string]string{"lab": "lab1"})
	assert.Empty(t, results)
}

func TestDBUpdateStudyUpdatesIndex(t *testing.T) {
	db, _ := openTestDBExtra(t)

	s := mustCreateStudy(t, db, &domain.Study{
		Name: "Study 1",
		Attributes: domain.StudyAttrs{
			Lab: "lab1",
		},
	})

	study, _ := db.GetStudy(context.Background(), s.StudyID)
	study.Attributes.Lab = "lab2"
	db.UpdateStudy(context.Background(), study)

	results, _ := db.FindStudies(context.Background(), map[string]string{"lab": "lab1"})
	assert.Empty(t, results)

	results, _ = db.FindStudies(context.Background(), map[string]string{"lab": "lab2"})
	assert.Len(t, results, 1)
}
