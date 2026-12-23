package db

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/errdefs"
	"github.com/EEG-DB/eegdb-storage/internal/meta"
	"github.com/stretchr/testify/require"
)

// Pause a writer at a specific exclusive lock. TryRLock stops succeeding
// once the writer has queued, independent of signal copy or I/O timing.
func pauseWriter(t *testing.T, mu *sync.RWMutex, write func() error, during func()) error {
	t.Helper()
	done := make(chan error, 1)
	func() {
		mu.RLock()
		defer mu.RUnlock()
		go func() { done <- write() }()
		require.Eventually(t, func() bool {
			if !mu.TryRLock() {
				return true
			}
			mu.RUnlock()
			return false
		}, 5*time.Second, time.Millisecond)
		during()
	}()
	return <-done
}

func TestFrozenPublicationBarrier(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	open := func() (*Database, string) {
		catalog, err := meta.OpenCatalog(dir)
		require.NoError(t, err)
		t.Cleanup(func() { catalog.Close() })
		db, err := Open(Options{DataDir: t.TempDir(), Catalog: catalog})
		require.NoError(t, err)
		t.Cleanup(func() { db.Close() })
		study := mustCreateStudy(t, db, &domain.Study{Channels: []domain.ChannelDef{{Label: "A", SampleRate: 256, DataType: 1}}})
		link, err := db.People().LinkStudy(ctx, study.StudyID, "op", meta.Identifier{Issuer: "site", Value: study.StudyID})
		require.NoError(t, err)
		return db, link.PersonID
	}
	db, person := open()
	other, parent := open()
	studies, err := db.People().PersonStudies(ctx, person)
	require.NoError(t, err)
	require.Len(t, studies, 1)
	sid := studies[0]
	require.NoError(t, db.WriteSample(ctx, sid, 0, 0, 7))
	req := meta.DatasetRequest{Name: "set", Version: "v1", Members: []meta.Selection{{StudyID: sid, Split: "train"}}}
	freeze := func(ctx context.Context) func() error {
		return func() error { _, err := db.Freeze(ctx, "op", req, 0); return err }
	}
	cancelCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	require.ErrorIs(t, pauseWriter(t, &db.opMu, freeze(cancelCtx), cancel), context.Canceled)
	err = pauseWriter(t, &db.opMu, freeze(ctx), func() {
		// Another database and catalog handle merge the subject after copy.
		_, err := other.People().ResolvePeople(ctx, "op", meta.Resolution{Person: parent, Other: person, Reason: "confirmed"}, true)
		require.NoError(t, err)
	})
	require.ErrorIs(t, err, errdefs.ErrConflict)
	require.ErrorContains(t, err, "person assignments changed")
	list, err := db.ListDatasets(ctx)
	require.NoError(t, err)
	require.Empty(t, list)
	require.NoError(t, db.Maintenance().RunStorageGC(ctx))
	d, err := db.Freeze(ctx, "op", req, 0)
	require.NoError(t, err)

	// Hold the same lease as ReadWindows while the final reference is retired.
	path := filepath.Join(db.dataDir, "snapshots", d.Members[0].SignalSHA+".edb")
	err = pauseWriter(t, &db.sstableReadMu, func() error { return db.DeleteDataset(ctx, d.SnapshotID) }, func() {
		source, err := db.windowSource(ctx, d.SnapshotID)
		require.NoError(t, err)
		batch, err := source.QueryChannelsByIndex(ctx, sid, map[uint16]domain.IndexRange{0: {Start: 0, End: 1}})
		require.NoError(t, err)
		require.Equal(t, []int16{7}, batch[0].Int16)
		require.FileExists(t, path)
	})
	require.NoError(t, err)
	require.NoFileExists(t, path)
}
