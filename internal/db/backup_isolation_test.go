package db

import (
	"context"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/require"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func createIsolationBackup(t *testing.T, dir, backup string) {
	t.Helper()
	ctx := context.Background()
	d, err := Open(Options{DataDir: dir})
	require.NoError(t, err)
	defer d.Close()
	id := mustCreateStudy(t, d, &domain.Study{StudyID: "study", Name: "backup", Channels: []domain.ChannelDef{{Label: "C", SampleRate: 128, DataType: 1}}}).StudyID
	_, err = d.WriteContinuousBatch(ctx, id, 0, 0, domain.SampleBatch{DataType: domain.DataTypeADC_RAW_INT16, Int16: []int16{7, 8, 9}})
	require.NoError(t, err)
	require.NoError(t, d.FlushMemTable(ctx, id))
	require.NoError(t, d.store.EnqueueGC(ctx, filepath.Join(d.dataDir, "sstables", "retired.edb"), time.Unix(1, 0)))
	r, err := d.Maintenance().Check(ctx)
	require.NoError(t, err)
	t.Logf("check OK=%v missing=%d orphan=%d", r.OK, r.MissingSSTables, r.OrphanSSTables)
	_, err = d.Maintenance().Backup(ctx, backup)
	require.NoError(t, err)
}
func TestDBBackupRelative(t *testing.T) {
	t.Chdir(t.TempDir())
	createIsolationBackup(t, "relative", "backup")
}
func TestDBBackupAbsolute(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	src := filepath.Join(root, "src")
	backup := filepath.Join(root, "backup")
	restored := filepath.Join(root, "restored")
	createIsolationBackup(t, src, backup)
	_, err := RestoreBackup(ctx, backup, restored)
	require.NoError(t, err)
	require.NoError(t, os.Rename(src, src+"-offline"))
	_, err = RestoreBackup(ctx, backup, restored+"-second")
	if err != nil {
		t.Errorf("restore with source offline: %v", err)
	}
	d, err := Open(Options{DataDir: restored})
	require.NoError(t, err)
	defer d.Close()
	paths, err := d.store.ListPendingGCBefore(ctx, time.Now())
	require.NoError(t, err)
	require.Equal(t, []string{filepath.Join(restored, "sstables", "retired.edb")}, paths)
	got, err := d.QueryChannel(ctx, "study", 0)
	require.NoError(t, err)
	require.Equal(t, []int16{7, 8, 9}, got)
}

// This fixture creates all paths and samples under a new private test root.
func TestDBRestoreIsolation(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	src, backup, restored := filepath.Join(root, "source"), filepath.Join(root, "backup"), filepath.Join(root, "copy")
	createIsolationBackup(t, src, backup)
	_, err := RestoreBackup(ctx, backup, restored)
	require.NoError(t, err)
	d, err := Open(Options{DataDir: restored})
	require.NoError(t, err)
	err = d.DeleteStudy(ctx, "study")
	require.NoError(t, d.Close())
	require.NoError(t, err)
	original, err := Open(Options{DataDir: src})
	require.NoError(t, err)
	defer original.Close()
	check, err := original.Maintenance().Check(ctx)
	require.NoError(t, err)
	t.Logf("source after deleting the test copy: OK=%v corrupt=%d", check.OK, check.CorruptSSTables)
	got, err := original.QueryChannel(ctx, "study", 0)
	t.Logf("original data=%v err=%v", got, err)
	require.NoError(t, err)
	require.Equal(t, []int16{7, 8, 9}, got)
	require.True(t, check.OK)
}
