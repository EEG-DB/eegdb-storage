package db

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/sstable"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWriteSampleCanOverwriteExplicitIndexZero(t *testing.T) {
	db := openTestDB(t)
	study := mustCreateStudy(t, db, &domain.Study{Channels: []domain.ChannelDef{{ChannelID: 0, Label: "F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512}}})
	require.NoError(t, db.WriteSample(context.Background(), study.StudyID, 0, 0, 1))
	require.NoError(t, db.WriteSample(context.Background(), study.StudyID, 0, 1, 2))
	require.NoError(t, db.WriteSample(context.Background(), study.StudyID, 0, 0, 9))

	got, err := db.QueryChannelByIndex(context.Background(), study.StudyID, 0, 0, 2)
	require.NoError(t, err)
	assert.Equal(t, []int16{9, 2}, got)
	require.NoError(t, db.FlushMemTable(context.Background(), study.StudyID))
	got, err = db.QueryChannelByIndex(context.Background(), study.StudyID, 0, 0, 2)
	require.NoError(t, err)
	assert.Equal(t, []int16{9, 2}, got)
}

func TestMixedScalarAndContinuousWritesUseLastWriteWins(t *testing.T) {
	db := openTestDB(t)
	study := mustCreateStudy(t, db, &domain.Study{Channels: []domain.ChannelDef{{ChannelID: 0, Label: "F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512}}})
	_, err := db.WriteContinuousBatch(context.Background(), study.StudyID, 0, 0, domain.SampleBatch{DataType: domain.DataTypeADC_RAW_INT16, Int16: []int16{1, 2, 3}})
	require.NoError(t, err)
	require.NoError(t, db.WriteSample(context.Background(), study.StudyID, 0, 1, 9))

	got, err := db.QueryChannelByIndex(context.Background(), study.StudyID, 0, 0, 3)
	require.NoError(t, err)
	assert.Equal(t, []int16{1, 9, 3}, got)
	require.NoError(t, db.FlushMemTable(context.Background(), study.StudyID))
	got, err = db.QueryChannelByIndex(context.Background(), study.StudyID, 0, 0, 3)
	require.NoError(t, err)
	assert.Equal(t, []int16{1, 9, 3}, got)
}

func TestConcurrentCompactionsForStudyAreSerialized(t *testing.T) {
	db := openTestDB(t)
	study := mustCreateStudy(t, db, &domain.Study{Channels: []domain.ChannelDef{{ChannelID: 0, Label: "F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512}}})
	for i := uint64(0); i < 2; i++ {
		_, err := db.WriteContinuousBatch(context.Background(), study.StudyID, 0, i, domain.SampleBatch{DataType: domain.DataTypeADC_RAW_INT16, Int16: []int16{int16(i + 1)}})
		require.NoError(t, err)
		require.NoError(t, db.FlushMemTable(context.Background(), study.StudyID))
	}
	start := make(chan struct{})
	errs := make(chan error, 2)
	var ready sync.WaitGroup
	ready.Add(2)
	for i := 0; i < 2; i++ {
		go func() {
			ready.Done()
			<-start
			errs <- db.Maintenance().CompactStudy(context.Background(), study.StudyID)
		}()
	}
	ready.Wait()
	close(start)
	require.NoError(t, <-errs)
	require.NoError(t, <-errs)
}

func TestLogicalSequencePreventsStaleCompactionOutputOverwritingRetry(t *testing.T) {
	db := openTestDB(t)
	study := mustCreateStudy(t, db, &domain.Study{Channels: []domain.ChannelDef{{ChannelID: 0, Label: "F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512}}})
	root := filepath.Join(db.dataDir, "sstables")
	staleOutput := writeLSMTestTable(t, root, "stale-l1.edb", study.Channels, 0, []int16{1, 2})
	retry := writeLSMTestTable(t, root, "retry-l0.edb", study.Channels, 1, []int16{9})

	// The stale compacted file was physically created later, but represents an
	// older logical generation than the TCP retry.
	require.NoError(t, db.store.AddSSTableRef(context.Background(), study.StudyID, domain.SSTableRef{
		FilePath: staleOutput, Level: 1, IndexRange: domain.IndexRange{Start: 0, End: 2},
		MaxWriteSequence: 20, CreatedAt: time.Now().Add(time.Hour),
	}))
	require.NoError(t, db.store.AddSSTableRef(context.Background(), study.StudyID, domain.SSTableRef{
		FilePath: retry, Level: 0, IndexRange: domain.IndexRange{Start: 1, End: 2},
		MaxWriteSequence: 30, CreatedAt: time.Now().Add(-time.Hour),
	}))

	got, err := db.QueryChannelByIndex(context.Background(), study.StudyID, 0, 0, 2)
	require.NoError(t, err)
	assert.Equal(t, []int16{1, 9}, got)
}

func TestCompactionCarriesHighestLogicalSequence(t *testing.T) {
	db := openTestDB(t)
	study := mustCreateStudy(t, db, &domain.Study{Channels: []domain.ChannelDef{{ChannelID: 0, Label: "F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512}}})
	_, err := db.WriteContinuousBatch(context.Background(), study.StudyID, 0, 0, domain.SampleBatch{DataType: domain.DataTypeADC_RAW_INT16, Int16: []int16{1, 2}})
	require.NoError(t, err)
	require.NoError(t, db.FlushMemTable(context.Background(), study.StudyID))
	_, err = db.WriteContinuousBatch(context.Background(), study.StudyID, 0, 1, domain.SampleBatch{DataType: domain.DataTypeADC_RAW_INT16, Int16: []int16{8, 9}})
	require.NoError(t, err)
	require.NoError(t, db.FlushMemTable(context.Background(), study.StudyID))

	require.NoError(t, db.Maintenance().CompactStudy(context.Background(), study.StudyID))
	manifest, err := db.store.GetSignalManifest(context.Background(), study.StudyID)
	require.NoError(t, err)
	var compacted *domain.SSTableRef
	for i := range manifest.SSTableFiles {
		if !manifest.SSTableFiles[i].Tombstone && manifest.SSTableFiles[i].Level == 1 {
			compacted = &manifest.SSTableFiles[i]
		}
	}
	require.NotNil(t, compacted)
	assert.Equal(t, uint64(4), compacted.MaxWriteSequence)
	got, err := db.QueryChannelByIndex(context.Background(), study.StudyID, 0, 0, 3)
	require.NoError(t, err)
	assert.Equal(t, []int16{1, 8, 9}, got)
}

func TestIndexedBatchRetransmissionIsDeduplicatedDuringFlush(t *testing.T) {
	db := openTestDB(t)
	study := mustCreateStudy(t, db, &domain.Study{Channels: []domain.ChannelDef{{ChannelID: 0, Label: "F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512}}})
	_, err := db.WriteSampleBatch(context.Background(), study.StudyID, 0, []uint64{1, 2}, []int16{1, 2})
	require.NoError(t, err)
	_, err = db.WriteSampleBatch(context.Background(), study.StudyID, 0, []uint64{1}, []int16{9})
	require.NoError(t, err)
	require.NoError(t, db.FlushMemTable(context.Background(), study.StudyID))

	got, err := db.QueryChannelByIndex(context.Background(), study.StudyID, 0, 1, 3)
	require.NoError(t, err)
	assert.Equal(t, []int16{9, 2}, got)
}

func TestMaintenancePublishesSplitCompactionOutputs(t *testing.T) {
	opts := DefaultOptions()
	opts.DataDir = t.TempDir()
	opts.FlushInterval = 0
	opts.GCInterval = 0
	opts.MaxBlockDurationSec = 1
	opts.CompactionTargetFileSize = 1
	db, err := Open(opts)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	study := mustCreateStudy(t, db, &domain.Study{Channels: []domain.ChannelDef{{ChannelID: 0, Label: "F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 4}}})
	_, err = db.WriteContinuousBatch(context.Background(), study.StudyID, 0, 0, domain.SampleBatch{DataType: domain.DataTypeADC_RAW_INT16, Int16: []int16{1, 2, 3, 4}})
	require.NoError(t, err)
	require.NoError(t, db.FlushMemTable(context.Background(), study.StudyID))
	_, err = db.WriteContinuousBatch(context.Background(), study.StudyID, 0, 4, domain.SampleBatch{DataType: domain.DataTypeADC_RAW_INT16, Int16: []int16{5, 6, 7, 8}})
	require.NoError(t, err)
	require.NoError(t, db.FlushMemTable(context.Background(), study.StudyID))

	require.NoError(t, db.Maintenance().CompactStudy(context.Background(), study.StudyID))
	manifest, err := db.store.GetSignalManifest(context.Background(), study.StudyID)
	require.NoError(t, err)
	var activeL1 int
	for _, ref := range manifest.SSTableFiles {
		if !ref.Tombstone && ref.Level == 1 {
			activeL1++
		}
	}
	assert.Equal(t, 2, activeL1)
	got, err := db.QueryChannelByIndex(context.Background(), study.StudyID, 0, 0, 8)
	require.NoError(t, err)
	assert.Equal(t, []int16{1, 2, 3, 4, 5, 6, 7, 8}, got)
}

func writeLSMTestTable(t *testing.T, dir, name string, channels []domain.ChannelDef, start uint64, values []int16) string {
	t.Helper()
	path := filepath.Join(dir, name)
	writer, err := sstable.NewWriter(path, domain.DefaultWindowDurationMs)
	require.NoError(t, err)
	require.NoError(t, writer.WriteChannelDirectory(channels))
	require.NoError(t, writer.WriteBlock(int64(start), []domain.ColumnChunk{{
		ChannelID: channels[0].ChannelID, DataType: domain.DataTypeADC_RAW_INT16,
		StartIndex: start, Samples: values,
	}}))
	require.NoError(t, writer.Close())
	return path
}

func TestFeedbackSmallFlushesAndLivePolicy(t *testing.T) {
	ctx := t.Context()
	path := t.TempDir()
	db, err := OpenEmbedded(path, EmbeddedOptions{Options: map[string]any{"compression": "balanced", "flush_interval": "0s"}})
	require.NoError(t, err)
	defer db.Close()
	const kind = domain.DataTypeADC_RAW_INT16
	study := mustCreateStudy(t, db, &domain.Study{Channels: []domain.ChannelDef{{Label: "C3", DataType: kind, SampleRate: 256}}})
	id := study.StudyID
	var want []int16
	for i := range 6 {
		if i == 3 {
			require.NoError(t, db.ChangeSetting("max_block_duration_sec", .5, false, false))
			require.NoError(t, db.ChangeSetting("compression", "fast", false, false))
		}
		samples := make([]int16, 173)
		for j := range samples {
			samples[j] = int16(len(want) + j)
		}
		n, err := db.WriteContinuousBatch(ctx, id, 0, uint64(len(want)), domain.SampleBatch{DataType: kind, Int16: samples})
		require.NoError(t, err)
		require.Equal(t, len(samples), n)
		want = append(want, samples...)
		require.NoError(t, db.FlushMemTable(ctx, id))
	}
	require.NoError(t, db.WriteSample(ctx, id, 0, 512, -42))
	want[512] = -42
	require.NoError(t, db.FlushMemTable(ctx, id))
	require.NoError(t, db.Maintenance().CompactStudy(ctx, id))
	ref := singleActiveTable(t, db, id)
	h, err := sstable.ReadHeader(ref.FilePath)
	require.NoError(t, err)
	require.Equal(t, uint32(500), h.WindowDurationMs)
	require.NoError(t, db.Close())
	reopened, err := OpenEmbedded(path, EmbeddedOptions{})
	require.NoError(t, err)
	defer reopened.Close()
	got, err := reopened.QueryChannelByIndex(ctx, id, 0, 0, uint64(len(want)))
	require.NoError(t, err)
	require.Equal(t, want, got)
}
