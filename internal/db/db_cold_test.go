package db

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/sstable"
	"github.com/EEG-DB/eegdb-storage/internal/storage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestColdStorageDownloadOnRead(t *testing.T) {
	dir := t.TempDir()
	coldDir := filepath.Join(dir, "cold")
	opts := DefaultOptions()
	opts.DataDir = dir
	opts.FlushInterval = 0
	opts.GCInterval = 0
	opts.ColdStorage = ColdStorageOptions{
		Enabled:      true,
		Provider:     "local",
		LocalDir:     coldDir,
		OffloadLevel: 2,
	}

	db, err := Open(opts)
	require.NoError(t, err)
	defer db.Close()

	study := &storage.StudyRecord{
		Study: &domain.Study{StudyID: "cold-read"},
		SSTableFiles: []domain.SSTableRef{{
			FilePath:   filepath.Join(dir, "sstables", "missing.edb"),
			RemoteKey:  "cold-read/L2_test.edb",
			Level:      2,
			IndexRange: domain.IndexRange{Start: 0, End: 1},
		}},
	}
	require.NoError(t, db.store.CreateRecord(context.Background(), study))

	payload := []byte("fake-sstable")
	require.NoError(t, db.coldStore.Upload(context.Background(),
		writeTempFile(t, payload),
		study.SSTableFiles[0].RemoteKey,
	))
	_, err = os.Stat(study.SSTableFiles[0].FilePath)
	assert.True(t, os.IsNotExist(err))

	path, err := db.ensureSSTableLocal(context.Background(), study.SSTableFiles[0])
	require.NoError(t, err)
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, payload, data)
}

func TestColdStorageDownloadHonorsCancellationWithoutPublishingPartialFile(t *testing.T) {
	dir := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	db := &Database{
		dataDir:      dir,
		coldStore:    canceledDownloadBackend{cancel: cancel},
		sstableFiles: sstable.FileStore{},
		logger:       dbLog,
	}
	localPath := filepath.Join(dir, "sstables", "cache", "remote.edb")

	_, err := db.ensureSSTableLocal(ctx, domain.SSTableRef{FilePath: localPath, RemoteKey: "study/remote.edb"})
	require.ErrorIs(t, err, context.Canceled)
	_, statErr := os.Stat(localPath)
	require.True(t, os.IsNotExist(statErr))
	matches, globErr := filepath.Glob(filepath.Join(filepath.Dir(localPath), ".remote.edb.download-*"))
	require.NoError(t, globErr)
	require.Empty(t, matches)
}

type canceledDownloadBackend struct {
	cancel context.CancelFunc
}

func (canceledDownloadBackend) Upload(context.Context, string, string) error { return nil }

func (b canceledDownloadBackend) Download(ctx context.Context, _ string, localPath string) error {
	if err := os.WriteFile(localPath, []byte("partial"), 0644); err != nil {
		return err
	}
	b.cancel()
	return ctx.Err()
}

func (canceledDownloadBackend) Delete(context.Context, string) error { return nil }

func writeTempFile(t *testing.T, data []byte) string {
	t.Helper()
	f := filepath.Join(t.TempDir(), "src.edb")
	require.NoError(t, os.WriteFile(f, data, 0644))
	return f
}
