package engine

import (
	"path/filepath"
	"testing"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/sstable"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMemTableWriteAndRead(t *testing.T) {
	mt := NewMemTable("test_study", 1024*1024)

	mt.Write(0, 1000000, 100)
	mt.Write(0, 1000001, 101)
	mt.Write(1, 1000000, 200)

	recs0 := mt.ReadChannel(0)
	assert.Len(t, recs0, 2)
	assert.Equal(t, int16(100), recs0[0].Value)
	assert.Equal(t, int16(101), recs0[1].Value)

	recs1 := mt.ReadChannel(1)
	assert.Len(t, recs1, 1)
	assert.Equal(t, int16(200), recs1[0].Value)
}

func TestMemTableWriteBatch(t *testing.T) {
	mt := NewMemTable("test_study", 1024*1024)

	sampleIndices := []uint64{1000, 1001, 1002}
	values := []int16{10, 20, 30}
	err := mt.WriteBatch(0, sampleIndices, values)
	require.NoError(t, err)

	recs := mt.ReadChannel(0)
	assert.Len(t, recs, 3)
	assert.Equal(t, int16(30), recs[2].Value)
}

func TestMemTableWriteBatchMismatch(t *testing.T) {
	mt := NewMemTable("test_study", 1024*1024)
	err := mt.WriteBatch(0, []uint64{1, 2}, []int16{1})
	assert.Error(t, err)
}

func TestMemTableManagerRecoverTypedWAL(t *testing.T) {
	dir := t.TempDir()
	wal, err := NewWAL(filepath.Join(dir, "wal"))
	require.NoError(t, err)
	values := []float32{0.5, 1.5, 2.5}
	require.NoError(t, wal.WriteTypedBatch("study_typed", 0, 0, domain.DataTypeFLOAT32, values))
	require.NoError(t, wal.WriteTypedBatch("study_typed", 0, 1, domain.DataTypeFLOAT32, []float32{7}))
	require.NoError(t, wal.WriteTypedBatch("study_typed", 0, 0, domain.DataTypeFLOAT32, []float32{9}))
	require.NoError(t, wal.Sync("study_typed"))
	require.NoError(t, wal.Close())

	wal2, err := NewWAL(filepath.Join(dir, "wal"))
	require.NoError(t, err)
	defer wal2.Close()
	mm := NewMemTableManager(wal2, filepath.Join(dir, "sstables"), 1024*1024, domain.DefaultWindowDurationMs, eegcodec.BlockCodecLZ4, eegcodec.LossyCodecNone, eegcodec.DefaultLossyParams())
	require.NoError(t, mm.Recover("study_typed", []domain.ChannelDef{
		{ChannelID: 0, Label: "F3", DataType: domain.DataTypeFLOAT32, SampleRate: 512},
	}))
	got := mm.GetMemTable("study_typed").ReadTypedFloat32Range(0, 0, 3)
	assert.Equal(t, []float32{9, 7, 2.5}, got)
}

func TestTypedBatchSkipListOutOfOrderRetransmitAndOverlap(t *testing.T) {
	mt := NewMemTable("study_skiplist", 1024*1024)

	require.NoError(t, mt.WriteTypedContinuous(0, 4, domain.DataTypeFLOAT32, []float32{40, 41}))
	require.NoError(t, mt.WriteTypedContinuous(0, 0, domain.DataTypeFLOAT32, []float32{10, 11, 12, 13}))
	// Same-key retry replaces the whole old batch.
	require.NoError(t, mt.WriteTypedContinuous(0, 4, domain.DataTypeFLOAT32, []float32{50, 51}))
	// Later overlapping data wins for the overlapping sample indices.
	require.NoError(t, mt.WriteTypedContinuous(0, 2, domain.DataTypeFLOAT32, []float32{20, 21, 22}))

	got := mt.ReadTypedFloat32Range(0, 0, 6)
	assert.Equal(t, []float32{10, 11, 20, 21, 22, 51}, got)
	assert.Equal(t, int64(6), mt.RecordCount())
}

func TestTypedBatchSkipListKeepsIndexGaps(t *testing.T) {
	mt := NewMemTable("study_skiplist_gap", 1024*1024)
	require.NoError(t, mt.WriteTypedContinuous(0, 10, domain.DataTypeINT64, []int64{1, 2}))
	require.NoError(t, mt.WriteTypedContinuous(0, 20, domain.DataTypeINT64, []int64{3, 4}))

	assert.Equal(t, []int64{1, 2}, mt.ReadTypedInt64Range(0, 10, 30))
	assert.Equal(t, []int64{3, 4}, mt.ReadTypedInt64Range(0, 20, 30))
	assert.Nil(t, mt.ReadTypedInt64Range(0, 12, 20))
}

func TestTypedBatchSkipListFlushAggregatesSortedRuns(t *testing.T) {
	dir := t.TempDir()
	mt := NewMemTable("study_skiplist_flush", 1024*1024)
	require.NoError(t, mt.WriteTypedContinuous(0, 3, domain.DataTypeFLOAT32, []float32{30, 31}))
	require.NoError(t, mt.WriteTypedContinuous(0, 0, domain.DataTypeFLOAT32, []float32{10, 11, 12}))
	require.NoError(t, mt.WriteTypedContinuous(0, 1, domain.DataTypeFLOAT32, []float32{20, 21}))

	path := filepath.Join(dir, "skiplist.edb")
	_, err := mt.Flush(path, []domain.ChannelDef{{ChannelID: 0, Label: "F3", DataType: domain.DataTypeFLOAT32, SampleRate: 512}}, domain.DefaultWindowDurationMs, eegcodec.BlockCodecLZ4, eegcodec.LossyCodecNone, eegcodec.DefaultLossyParams(), domain.DefaultSegmentDurationSec, false)
	require.NoError(t, err)

	reader, err := sstable.NewReader(path)
	require.NoError(t, err)
	defer reader.Close()
	got, err := reader.ReadChannelFloat32ByIndex(0, 0, 5)
	require.NoError(t, err)
	assert.Equal(t, []float32{10, 20, 21, 30, 31}, got)
}

func TestMemTableReadChannelRange(t *testing.T) {
	mt := NewMemTable("test_study", 1024*1024)

	mt.Write(0, 1000, 1)
	mt.Write(0, 2000, 2)
	mt.Write(0, 3000, 3)
	mt.Write(0, 4000, 4)
	mt.Write(0, 5000, 5)

	// Query [2000, 4000)
	recs := mt.ReadChannelRange(0, 2000, 4000)
	assert.Len(t, recs, 2)
	assert.Equal(t, int16(2), recs[0].Value)
	assert.Equal(t, int16(3), recs[1].Value)
}

func TestMemTableSizeTracking(t *testing.T) {
	mt := NewMemTable("test_study", 100)

	assert.Equal(t, int64(0), mt.Size())
	assert.False(t, mt.IsFull())

	mt.Write(0, 1000, 1)
	assert.Equal(t, memTableRecordBytes, mt.Size())
	assert.False(t, mt.IsFull())

	// Fill up
	for i := 0; i < 10; i++ {
		mt.Write(0, uint64(2000+i), int16(i))
	}
	assert.True(t, mt.IsFull())
}

func TestMemTableBatchAccountsForRetainedCapacity(t *testing.T) {
	mt := NewMemTable("sizes", 1024)
	mt.Write(1, 0, 10)
	for i := 0; i < 20; i++ {
		assert.NoError(t, mt.WriteBatch(0, []uint64{0, 1, 2}, []int16{1, 2, 3}))
		assert.Equal(t, int64(cap(mt.records[0])+cap(mt.records[1]))*memTableRecordBytes, mt.Size())
	}
}

func TestMemTableTimeRange(t *testing.T) {
	mt := NewMemTable("test_study", 1024*1024)

	mt.Write(0, 5000, 1)
	mt.Write(0, 3000, 2)
	mt.Write(0, 7000, 3)

	minIdx, maxIdx := mt.IndexRange()
	assert.Equal(t, uint64(3000), minIdx)
	assert.Equal(t, uint64(7000), maxIdx)
}

func TestMemTableClear(t *testing.T) {
	mt := NewMemTable("test_study", 1024*1024)

	mt.Write(0, 1000, 1)
	mt.Write(0, 2000, 2)
	assert.Equal(t, int64(cap(mt.records[0]))*memTableRecordBytes, mt.Size())

	mt.Clear()
	assert.Equal(t, int64(0), mt.Size())
	assert.Nil(t, mt.ReadChannel(0))
}

func TestMemTableFlushToSSTable(t *testing.T) {
	tmpDir := t.TempDir()
	mt := NewMemTable("test_study", 1024*1024)

	mt.Write(0, 0, 100)
	mt.Write(0, 1000000, 101)
	mt.Write(1, 0, 200)
	mt.Write(1, 1000000, 201)

	channels := []domain.ChannelDef{
		{ChannelID: 0, Label: "EEG_F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512},
		{ChannelID: 1, Label: "EEG_F4", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512},
	}

	outputPath := filepath.Join(tmpDir, "flush_test.edb")
	path, err := mt.Flush(outputPath, channels, domain.DefaultWindowDurationMs, eegcodec.BlockCodecLZ4, eegcodec.LossyCodecNone, eegcodec.DefaultLossyParams(), domain.DefaultSegmentDurationSec, false)
	require.NoError(t, err)
	assert.Equal(t, outputPath, path)

	// Verify the SSTable can be read back
	reader, err := sstable.NewReader(path)
	require.NoError(t, err)
	defer reader.Close()

	samples0, err := reader.ReadChannel(0)
	require.NoError(t, err)
	assert.Equal(t, []int16{100, 101}, samples0)

	samples1, err := reader.ReadChannel(1)
	require.NoError(t, err)
	assert.Equal(t, []int16{200, 201}, samples1)
}

func TestMemTableFlushEmpty(t *testing.T) {
	tmpDir := t.TempDir()
	mt := NewMemTable("test_study", 1024*1024)

	outputPath := filepath.Join(tmpDir, "empty.edb")
	_, err := mt.Flush(outputPath, nil, domain.DefaultWindowDurationMs, eegcodec.BlockCodecLZ4, eegcodec.LossyCodecNone, eegcodec.DefaultLossyParams(), domain.DefaultSegmentDurationSec, false)
	assert.Error(t, err)
}

func TestMemTableManagerWriteAndFlush(t *testing.T) {
	tmpDir := t.TempDir()
	walDir := filepath.Join(tmpDir, "wal")
	flushDir := filepath.Join(tmpDir, "flush")

	wal, err := NewWAL(walDir)
	require.NoError(t, err)
	defer wal.Close()

	mm := NewMemTableManager(wal, flushDir, 1024*1024, 0, eegcodec.BlockCodecLZ4, eegcodec.LossyCodecNone, eegcodec.DefaultLossyParams())

	channels := []domain.ChannelDef{
		{ChannelID: 0, Label: "EEG_F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512},
	}

	err = mm.Write("study_001", 0, 1000, 42)
	require.NoError(t, err)
	err = mm.Write("study_001", 0, 1001, 43)
	require.NoError(t, err)

	path, err := mm.Flush("study_001", channels, nil)
	require.NoError(t, err)
	assert.NotEmpty(t, path)

	// Verify SSTable content
	reader, err := sstable.NewReader(path)
	require.NoError(t, err)
	defer reader.Close()

	samples, err := reader.ReadChannel(0)
	require.NoError(t, err)
	assert.Equal(t, []int16{42, 43}, samples)
}

func TestMemTableManagerFlushEmpty(t *testing.T) {
	tmpDir := t.TempDir()
	walDir := filepath.Join(tmpDir, "wal")
	flushDir := filepath.Join(tmpDir, "flush")

	wal, err := NewWAL(walDir)
	require.NoError(t, err)
	defer wal.Close()

	mm := NewMemTableManager(wal, flushDir, 1024*1024, 0, eegcodec.BlockCodecLZ4, eegcodec.LossyCodecNone, eegcodec.DefaultLossyParams())

	path, err := mm.Flush("nonexistent", nil, nil)
	require.NoError(t, err)
	assert.Empty(t, path)
}

func TestExplicitZeroIndexDoesNotAppendAfterContinuousWrite(t *testing.T) {
	mm := NewMemTableManager(nil, t.TempDir(), 1024*1024, 0, eegcodec.BlockCodecLZ4, eegcodec.LossyCodecNone, eegcodec.DefaultLossyParams())
	_, err := mm.WriteContinuousBatch("study", 0, 100, domain.DataTypeADC_RAW_INT16, []int16{1, 2})
	require.NoError(t, err)
	_, err = mm.WriteContinuousBatch("study", 0, 0, domain.DataTypeADC_RAW_INT16, []int16{3, 4})
	require.NoError(t, err)
	require.NoError(t, mm.Write("study", 0, 0, 9))

	chunks := mm.GetMemTable("study").SnapshotChannelChunks(0)
	found := false
	for _, chunk := range chunks {
		for i, value := range chunk.Samples {
			if chunk.StartIndex+uint64(i) == 0 && value == 9 {
				found = true
			}
		}
	}
	assert.True(t, found, "zero must remain an explicit sample index")
}

func TestMemTableFlushAlignsDifferentSampleRatesByTime(t *testing.T) {
	mt := NewMemTable("mixed-rate", 1024*1024)
	require.NoError(t, mt.WriteTypedContinuous(0, 0, domain.DataTypeADC_RAW_INT16, make([]int16, 500)))
	require.NoError(t, mt.WriteTypedContinuous(1, 0, domain.DataTypeADC_RAW_INT16, make([]int16, 2000)))
	channels := []domain.ChannelDef{
		{ChannelID: 0, Label: "slow", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 250},
		{ChannelID: 1, Label: "fast", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 1000},
	}
	path := filepath.Join(t.TempDir(), "mixed-rate.edb")
	_, err := mt.Flush(path, channels, 1000, eegcodec.BlockCodecLZ4, eegcodec.LossyCodecNone, eegcodec.DefaultLossyParams(), domain.DefaultSegmentDurationSec, false)
	require.NoError(t, err)

	reader, err := sstable.NewReader(path)
	require.NoError(t, err)
	defer reader.Close()
	assert.Equal(t, 2, reader.BlockCount())
	slow, err := reader.ReadChannelChunks(0)
	require.NoError(t, err)
	fast, err := reader.ReadChannelChunks(1)
	require.NoError(t, err)
	require.Len(t, slow, 2)
	require.Len(t, fast, 2)
	assert.Equal(t, uint64(250), slow[1].StartIndex)
	assert.Equal(t, uint64(1000), fast[1].StartIndex)
}

func TestRangeSnapshotClipsAndOwnsBatches(t *testing.T) {
	mt := NewMemTable("short", 1<<20)
	v := make([]int16, 262144)
	for i := range v {
		v[i] = int16(i)
	}
	require.NoError(t, mt.WriteTypedContinuous(0, 0, domain.DataTypeADC_RAW_INT16, v))
	mt.Write(0, 10001, -1)
	require.NoError(t, mt.WriteTypedContinuous(0, 10001, domain.DataTypeADC_RAW_INT16, []int16{-2}))
	chunks := mt.SnapshotChannelRange(0, 10000, 10256)
	require.Len(t, chunks, 3)
	require.Equal(t, v[10000:10256], chunks[0].Samples)
	require.Equal(t, []int16{-2}, chunks[2].Samples)
	chunks[0].Samples[0] = 0
	require.Equal(t, []int16{10000}, mt.SnapshotChannelRange(0, 10000, 10001)[0].Samples)
}

func BenchmarkShortRangeSnapshot(b *testing.B) {
	mt := NewMemTable("short", 1<<26)
	for i := range 64 {
		require.NoError(b, mt.WriteTypedContinuous(0, uint64(i*4096), domain.DataTypeADC_RAW_INT16, make([]int16, 4096)))
	}
	require.NoError(b, mt.WriteTypedContinuous(0, 10001, domain.DataTypeADC_RAW_INT16, []int16{7}))
	for b.Loop() {
		mt.SnapshotChannelRange(0, 10000, 10256)
	}
}
