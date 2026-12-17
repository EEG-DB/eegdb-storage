package db

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestReaderCacheReleasesLargeSSTableForGC(t *testing.T) {
	db := openTestDBWithGC(t)
	study := mustCreateStudy(t, db, &domain.Study{Channels: []domain.ChannelDef{
		{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 4096, Label: "CH0"},
	}})
	rng := rand.New(rand.NewPCG(1, 2))
	data := make([]int16, 160<<10)
	for i := range data {
		data[i] = int16(rng.Uint32())
	}
	_, err := db.WriteContinuousBatch(t.Context(), study.StudyID, 0, 0, domain.SampleBatch{DataType: domain.DataTypeADC_RAW_INT16, Int16: data})
	require.NoError(t, err)
	require.NoError(t, db.FlushMemTable(t.Context(), study.StudyID))
	for i := 0; i < 2; i++ {
		got, err := db.QueryChannelByIndex(t.Context(), study.StudyID, 0, 4090, 4100)
		require.NoError(t, err)
		require.Equal(t, data[4090:4100], got)
	}
	require.Len(t, db.readers.idle, 1)
	require.Greater(t, db.readers.bytes, int64(256<<10))
	path := db.readers.idle[0].path
	require.NoError(t, db.DeleteStudy(t.Context(), study.StudyID))
	require.Empty(t, db.readers.idle)
	require.NoError(t, db.Maintenance().RunStorageGC(t.Context()))
	require.NoFileExists(t, path)
}

func cachedStudy(t *testing.T, db *Database) string {
	t.Helper()
	study := mustCreateStudy(t, db, &domain.Study{Channels: []domain.ChannelDef{{ChannelID: 0, Label: "F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512}}})
	ctx := context.Background()
	require.NoError(t, db.WriteSample(ctx, study.StudyID, 0, 0, 3))
	require.NoError(t, db.FlushMemTable(ctx, study.StudyID))
	got, err := db.QueryChannelByIndex(ctx, study.StudyID, 0, 0, 1)
	require.NoError(t, err)
	require.Equal(t, []int16{3}, got)
	require.Len(t, db.readers.idle, 1)
	return study.StudyID
}

func TestReaderCacheLifecycle(t *testing.T) {
	db := openTestDB(t)
	id := cachedStudy(t, db)
	first := db.readers.idle[0].Reader
	ctx := context.Background()
	got, err := db.QueryChannelByIndex(ctx, id, 0, 0, 1)
	require.NoError(t, err)
	require.Same(t, first, db.readers.idle[0].Reader)
	got[0] = 100
	require.NoError(t, db.WriteSample(ctx, id, 0, 1, 5))
	for _, flush := range []bool{false, true} {
		if flush {
			require.NoError(t, db.FlushMemTable(ctx, id))
		}
		got, err = db.QueryChannelByIndex(ctx, id, 0, 0, 2)
		require.NoError(t, err)
		require.Equal(t, []int16{3, 5}, got)
	}
	require.Len(t, db.readers.idle, 2)
	require.NoError(t, db.Maintenance().CompactStudy(ctx, id))
	require.Empty(t, db.readers.idle)
	got, err = db.QueryChannelByIndex(ctx, id, 0, 0, 2)
	require.NoError(t, err)
	require.Equal(t, []int16{3, 5}, got)
	require.Len(t, db.readers.idle, 1)
	require.NoError(t, db.DeleteStudy(ctx, id))
	require.Empty(t, db.readers.idle)
	_, err = db.QueryChannelByIndex(ctx, id, 0, 0, 2)
	require.Error(t, err)
}

func TestReaderCacheConcurrentQueries(t *testing.T) {
	db := openTestDB(t)
	id := cachedStudy(t, db)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := 0; n < 50; n++ {
				got, err := db.QueryChannelByIndex(context.Background(), id, 0, 0, 1)
				if err != nil || len(got) != 1 || got[0] != 3 {
					t.Errorf("read %v, err %v", got, err)
					return
				}
				got[0] = 0
			}
		}()
	}
	wg.Wait()
	require.Len(t, db.readers.idle, 1)
	require.NoError(t, db.Close())
	require.Empty(t, db.readers.idle)
	require.Zero(t, db.readers.bytes)
	_, err := db.QueryChannelByIndex(context.Background(), id, 0, 0, 1)
	require.Error(t, err)
}

func TestReaderCacheEvictionAndReplacement(t *testing.T) {
	db := openTestDB(t)
	id := cachedStudy(t, db)
	path := db.readers.idle[0].path
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	dir := t.TempDir()
	for i := 0; i < maxIdleReaders; i++ {
		copyPath := filepath.Join(dir, fmt.Sprintf("%d.edb", i))
		require.NoError(t, os.WriteFile(copyPath, data, 0600))
		reader, err := db.openSSTableReader(context.Background(), domain.SSTableRef{FilePath: copyPath})
		require.NoError(t, err)
		require.NoError(t, reader.Close())
	}
	require.Len(t, db.readers.idle, maxIdleReaders)
	require.Nil(t, db.readers.take(path))
	require.Equal(t, int64(maxIdleReaders*len(data)), db.readers.bytes)
	_, err = db.QueryChannelByIndex(context.Background(), id, 0, 0, 1)
	require.NoError(t, err)
	// Replace the path with a different file of the same size and timestamp.
	info, err := os.Stat(path)
	require.NoError(t, err)
	data[0] ^= 1
	require.NoError(t, os.WriteFile(path+".new", data, 0600))
	require.NoError(t, os.Chtimes(path+".new", info.ModTime(), info.ModTime()))
	require.NoError(t, os.Rename(path+".new", path))
	_, err = db.QueryChannelByIndex(context.Background(), id, 0, 0, 1)
	require.Error(t, err)
	require.NoError(t, db.Close())
}

func TestReaderCacheFileBudget(t *testing.T) {
	db := openTestDB(t)
	cachedStudy(t, db)
	first := db.readers.idle[0]
	other, err := db.sstableFiles.Open(first.path)
	require.NoError(t, err)
	// Charge a second reader the full budget without a large test fixture.
	large := &readerLease{Reader: other, cache: &db.readers, path: "large.edb", size: maxIdleFileBytes}
	require.NoError(t, large.Close())
	require.Len(t, db.readers.idle, 1)
	require.Same(t, large, db.readers.idle[0])
	require.Equal(t, int64(maxIdleFileBytes), db.readers.bytes)
}
