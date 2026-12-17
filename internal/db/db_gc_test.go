package db

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/meta"
	"github.com/EEG-DB/eegdb-storage/internal/sstable"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func openTestDBWithGC(t *testing.T) *Database {
	t.Helper()
	dir := t.TempDir()
	db, err := Open(Options{
		DataDir:       dir,
		MemTableSize:  64 * 1024 * 1024,
		FlushInterval: 0,
		GCInterval:    0,
		GCGracePeriod: 0,
	})
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	return db
}

func TestDBDeleteStudyTombstoneAndGC(t *testing.T) {
	db := openTestDBWithGC(t)

	edfPath := createEDFFile(t, 1, 2, 5)
	study, err := db.Imports().ImportEDF(context.Background(), edfPath, domain.StudyAttrs{Lab: "gc_lab"})
	require.NoError(t, err)
	record, err := db.GetStudyRecord(context.Background(), study.StudyID)
	require.NoError(t, err)
	require.Len(t, record.SSTableFiles, 1)

	sstablePath := record.SSTableFiles[0].FilePath
	_, err = os.Stat(sstablePath)
	require.NoError(t, err)

	require.NoError(t, db.DeleteStudy(context.Background(), study.StudyID))

	_, err = db.GetStudy(context.Background(), study.StudyID)
	assert.Error(t, err)

	ok, err := sstable.IsTombstone(sstablePath)
	require.NoError(t, err)
	assert.True(t, ok)

	_, err = os.Stat(sstablePath)
	require.NoError(t, err, "file should remain until GC")

	_, err = sstable.NewReader(sstablePath)
	assert.Error(t, err)

	n, err := db.store.PendingGCCount(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, n)

	require.NoError(t, db.Maintenance().RunStorageGC(context.Background()))

	_, err = os.Stat(sstablePath)
	assert.True(t, os.IsNotExist(err))

	n, err = db.store.PendingGCCount(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 0, n)
}

func TestDBDeleteStudyRemovesWAL(t *testing.T) {
	db := openTestDBWithGC(t)

	study := mustCreateStudy(t, db, &domain.Study{
		Channels: []domain.ChannelDef{
			{ChannelID: 0, Label: "EEG", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 256},
		},
	})

	require.NoError(t, db.WriteSample(context.Background(), study.StudyID, 0, 1, 100))

	walDir := filepath.Join(db.dataDir, "wal", study.StudyID)
	_, err := os.Stat(walDir)
	require.NoError(t, err)

	require.NoError(t, db.DeleteStudy(context.Background(), study.StudyID))

	_, err = os.Stat(walDir)
	assert.True(t, os.IsNotExist(err))
}

func TestDBDeleteStudyTombstonesFlushedMemTableFile(t *testing.T) {
	db := openTestDBWithGC(t)

	study := mustCreateStudy(t, db, &domain.Study{
		Channels: []domain.ChannelDef{
			{ChannelID: 0, Label: "EEG", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 256},
		},
	})
	require.NoError(t, db.WriteSample(context.Background(), study.StudyID, 0, 1, 100))

	require.NoError(t, db.DeleteStudy(context.Background(), study.StudyID))

	entries, err := os.ReadDir(filepath.Join(db.dataDir, "sstables"))
	require.NoError(t, err)
	var paths []string
	for _, entry := range entries {
		if filepath.Ext(entry.Name()) == domain.SSTableFileExt {
			paths = append(paths, filepath.Join(db.dataDir, "sstables", entry.Name()))
		}
	}
	require.NotEmpty(t, paths)
	for _, path := range paths {
		ok, err := sstable.IsTombstone(path)
		require.NoError(t, err)
		assert.True(t, ok, path)
	}
}

func TestDBWriteDeletedStudyFails(t *testing.T) {
	db := openTestDBWithGC(t)

	study := mustCreateStudy(t, db, &domain.Study{
		Channels: []domain.ChannelDef{
			{ChannelID: 0, Label: "EEG", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 256},
		},
	})
	require.NoError(t, db.DeleteStudy(context.Background(), study.StudyID))

	err := db.WriteSample(context.Background(), study.StudyID, 0, 1, 100)
	assert.Error(t, err)

	walDir := filepath.Join(db.dataDir, "wal", study.StudyID)
	_, statErr := os.Stat(walDir)
	assert.True(t, os.IsNotExist(statErr))
}

func TestRunStorageGCSkipsNonTombstonedFile(t *testing.T) {
	db := openTestDBWithGC(t)

	study := mustCreateStudy(t, db, &domain.Study{
		Channels: []domain.ChannelDef{
			{ChannelID: 0, Label: "EEG", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 256},
		},
	})
	require.NoError(t, db.WriteSample(context.Background(), study.StudyID, 0, 1, 100))
	require.NoError(t, db.FlushMemTable(context.Background(), study.StudyID))
	record, err := db.GetStudyRecord(context.Background(), study.StudyID)
	require.NoError(t, err)
	require.Len(t, record.SSTableFiles, 1)
	path := record.SSTableFiles[0].FilePath

	require.NoError(t, db.store.EnqueueGC(context.Background(), path, time.Now().UTC()))
	require.NoError(t, db.Maintenance().RunStorageGC(context.Background()))

	_, err = os.Stat(path)
	require.NoError(t, err)
	n, err := db.store.PendingGCCount(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, n)
}

func TestStudyDeletionResumesAfterReopen(t *testing.T) {
	dataDir := t.TempDir()
	options := Options{
		DataDir:       dataDir,
		MemTableSize:  64 * 1024 * 1024,
		FlushInterval: 0,
		GCInterval:    0,
		GCGracePeriod: 0,
	}
	database, err := openWithoutFlushOnClose(options)
	require.NoError(t, err)

	edfPath := createEDFFile(t, 1, 2, 5)
	study, err := database.Imports().ImportEDF(context.Background(), edfPath, domain.StudyAttrs{})
	require.NoError(t, err)
	require.NoError(t, database.DeleteStudy(context.Background(), study.StudyID))

	deletions, err := database.store.ListStudyDeletions(context.Background())
	require.NoError(t, err)
	require.Len(t, deletions, 1)
	assert.Equal(t, meta.DeletionGCPending, deletions[0].State)
	require.NoError(t, database.Close())

	database, err = openWithoutFlushOnClose(options)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, database.Close()) })
	_, err = database.GetStudy(context.Background(), study.StudyID)
	require.Error(t, err)

	require.NoError(t, database.Maintenance().RunStorageGC(context.Background()))
	deletions, err = database.store.ListStudyDeletions(context.Background())
	require.NoError(t, err)
	assert.Empty(t, deletions)
}
