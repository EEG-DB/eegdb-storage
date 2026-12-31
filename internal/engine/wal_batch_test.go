package engine

import (
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBatchWALPartialCheckpointAndRestart(t *testing.T) {
	dir := t.TempDir()
	w, err := NewWAL(dir)
	require.NoError(t, err)
	values := make([]int16, batchLimit+3)
	for i := range values {
		values[i] = int16(i)
	}
	last, err := w.WriteTypedBatchTracked("test", 5, 100, domain.DataTypeADC_RAW_INT16, values)
	require.NoError(t, err)
	require.Equal(t, uint64(len(values)), last)
	info, err := os.Stat(filepath.Join(dir, "test", "000001.wal"))
	require.NoError(t, err)
	require.Less(t, info.Size(), int64(2*len(values)+128))
	require.NoError(t, w.CheckpointUpTo("test", batchLimit-1))
	require.NoError(t, w.Close())
	w, err = NewWAL(dir)
	require.NoError(t, err)
	defer w.Close()
	seq, err := w.WriteTracked("test", 5, 100+last, 7)
	require.NoError(t, err)
	require.Equal(t, last+1, seq)
	recs, err := w.Recover("test")
	require.NoError(t, err)
	require.Len(t, recs, 5)
	for i, r := range recs {
		require.Equal(t, uint64(batchLimit+i), r.Sequence)
		require.Equal(t, 99+r.Sequence, r.SampleIndex)
	}
	require.Equal(t, int16(-1), recs[0].Value)
	require.Equal(t, int16(7), recs[4].Value)
	require.NoError(t, w.CheckpointUpTo("test", seq))
	recs, err = w.Recover("test")
	require.NoError(t, err)
	require.Empty(t, recs)
}

func TestBatchWALReplayTypesAndSparseIndices(t *testing.T) {
	dir := t.TempDir()
	w, err := NewWAL(dir)
	require.NoError(t, err)
	require.NoError(t, w.WriteBatch("a", 0, []uint64{10, 2, 10}, []int16{-5, 4, 8}))
	require.NoError(t, w.WriteTypedBatch("a", 1, 7, domain.DataTypeADC_RAW_INT24, []int32{-8388608, 8388607, -1}))
	require.NoError(t, w.WriteTypedBatch("a", 2, 0, domain.DataTypeFLOAT32, []float32{math.Float32frombits(0x7fc00001)}))
	require.NoError(t, w.WriteTypedBatch("a", 3, 0, domain.DataTypeFLOAT64, []float64{math.Copysign(0, -1), math.Float64frombits(0x7ff8000000001234)}))
	require.NoError(t, w.WriteTypedBatch("a", 4, 0, domain.DataTypeINT64, []int64{math.MinInt64, math.MaxInt64}))
	require.NoError(t, w.Close())
	w, err = NewWAL(dir)
	require.NoError(t, err)
	defer w.Close()
	mm := NewMemTableManager(w, filepath.Join(dir, "out"), 1<<20, 1000, codec.BlockCodecBalanced, codec.LossyCodecNone, codec.DefaultLossyParams())
	require.NoError(t, mm.Recover("a", nil))
	mt := mm.GetMemTable("a")
	runs := mt.SnapshotChannelChunks(0)
	require.Len(t, runs, 2)
	require.Equal(t, uint64(2), runs[0].StartIndex)
	require.Equal(t, []int16{4}, runs[0].Samples)
	require.Equal(t, []int16{8}, runs[1].Samples)
	require.Equal(t, []int32{-8388608, 8388607, -1}, mt.ReadTypedInt24Range(1, 7, 10))
	require.Equal(t, uint32(0x7fc00001), math.Float32bits(mt.ReadTypedFloat32Range(2, 0, 1)[0]))
	vals := mt.ReadTypedFloat64Range(3, 0, 2)
	require.True(t, math.Signbit(vals[0]))
	require.Equal(t, uint64(0x7ff8000000001234), math.Float64bits(vals[1]))
	require.Equal(t, []int64{math.MinInt64, math.MaxInt64}, mt.ReadTypedInt64Range(4, 0, 2))
}

func TestBatchWALRejectsDamage(t *testing.T) {
	dir := t.TempDir()
	w, err := NewWAL(dir)
	require.NoError(t, err)
	require.Error(t, w.WriteTypedBatch("a", 0, 0, domain.DataTypeADC_RAW_INT24, []int32{8388608}))
	require.NoError(t, w.WriteTypedBatch("a", 0, 0, domain.DataTypeADC_RAW_INT16, []int16{1, 2, 3}))
	require.NoError(t, w.Close())
	path := filepath.Join(dir, "a", "000001.wal")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	for _, damaged := range [][]byte{data[:len(data)-1], data} {
		damaged[len(damaged)-1] ^= 1
		require.NoError(t, os.WriteFile(path, damaged, 0600))
		_, err = w.Recover("a")
		require.Error(t, err)
		require.Error(t, w.Checkpoint("a"))
		require.FileExists(t, path)
	}
}

func TestBatchWALFrameBoundaryDoesNotReplaceEarlierRun(t *testing.T) {
	dir := t.TempDir()
	w, err := NewWAL(dir)
	require.NoError(t, err)
	defer w.Close()
	require.NoError(t, w.WriteTypedBatch("a", 0, batchLimit, domain.DataTypeADC_RAW_INT16, []int16{2, 3}))
	values := make([]int16, batchLimit+1)
	values[batchLimit] = 1
	require.NoError(t, w.WriteTypedBatch("a", 0, 0, domain.DataTypeADC_RAW_INT16, values))
	mm := NewMemTableManager(w, filepath.Join(dir, "out"), 1<<20, 1000, codec.BlockCodecBalanced, codec.LossyCodecNone, codec.DefaultLossyParams())
	require.NoError(t, mm.Recover("a", nil))
	require.Equal(t, []int16{1, 3}, mm.GetMemTable("a").ReadTypedInt16Range(0, batchLimit, batchLimit+2))
}

func TestWALRejectsForeignStudy(t *testing.T) {
	for _, batch := range []bool{false, true} {
		dir := t.TempDir()
		w, err := NewWAL(dir)
		require.NoError(t, err)
		if batch {
			err = w.WriteBatch("source", 0, []uint64{1}, []int16{2})
		} else {
			err = w.Write("source", 0, 1, 2)
		}
		require.NoError(t, err)
		require.NoError(t, w.Close())
		require.NoError(t, os.Rename(filepath.Join(dir, "source"), filepath.Join(dir, "target")))
		w, err = NewWAL(dir)
		require.NoError(t, err)
		_, err = w.Recover("target")
		require.ErrorContains(t, err, "study mismatch")
		require.NoError(t, w.Close())
	}
}

func TestWALExistingMixedCaseDirectory(t *testing.T) {
	dir := t.TempDir()
	w, err := NewWAL(dir)
	require.NoError(t, err)
	require.NoError(t, w.Write("Study", 0, 0, 11))
	require.NoError(t, w.Close())
	require.NoError(t, os.Rename(filepath.Join(dir, walDirectoryName("Study")), filepath.Join(dir, "Study")))
	w, err = NewWAL(dir)
	require.NoError(t, err)
	defer w.Close()
	records, err := w.Recover("Study")
	require.NoError(t, err)
	require.Len(t, records, 1)
	require.Equal(t, int16(11), records[0].Value)
}

func TestChannelWindowReplay(t *testing.T) {
	dir := t.TempDir()
	w, err := NewWAL(dir)
	require.NoError(t, err)
	x := make([]int16, batchLimit+1)
	x[batchLimit] = 42
	writes := []domain.ChannelWrite{
		{ChannelID: 7, StartIndex: 123, Samples: domain.SampleBatch{DataType: domain.DataTypeADC_RAW_INT16, Int16: x}},
		{ChannelID: 3, StartIndex: 77, Samples: domain.SampleBatch{DataType: domain.DataTypeFLOAT32, Float32: []float32{-2, 3}}},
	}
	last, err := w.appendChannels("window", writes, nil)
	require.NoError(t, err)
	require.Equal(t, uint64(len(x)+2), last)
	require.NoError(t, w.Close())
	w, err = NewWAL(dir)
	require.NoError(t, err)
	defer w.Close()
	var got []domain.ChannelWrite
	err = w.recoverBatches("window", func(b walBatch) {
		got = append(got, domain.ChannelWrite{ChannelID: b.channel, StartIndex: b.start, Samples: b.samples})
	})
	require.NoError(t, err)
	require.Equal(t, writes, got)
}

func TestQueuedChannelsShareCommit(t *testing.T) {
	for _, fail := range []bool{false, true} {
		dir := t.TempDir()
		w, err := NewWAL(dir)
		require.NoError(t, err)
		if fail {
			require.NoError(t, w.Write("a", 0, 0, 1))
			require.NoError(t, w.files["a"].file.Close())
		}
		mm := NewMemTableManager(w, dir, 1<<20, 1000, codec.BlockCodecBalanced, codec.LossyCodecNone, codec.DefaultLossyParams())
		state := mm.state("a", true)
		state.mu.Lock()
		results := make(chan error, 8)
		for i := range cap(results) {
			go func() {
				_, err := mm.WriteContinuousBatch("a", uint16(i), 0, domain.DataTypeADC_RAW_INT16, []int16{int16(i + 1)})
				results <- err
			}()
		}
		assert.Eventually(t, func() bool {
			state.queueMu.Lock()
			defer state.queueMu.Unlock()
			return state.pending != nil && len(state.pending.writes) == cap(results)
		}, 3*time.Second, time.Millisecond)
		state.mu.Unlock()
		for range cap(results) {
			if fail {
				require.Error(t, <-results)
			} else {
				require.NoError(t, <-results)
			}
		}
		if fail {
			require.Zero(t, state.active.maxWALSequence)
			require.Empty(t, state.active.table.SnapshotChannelChunks(0))
			_ = w.Close()
			continue
		}
		require.Equal(t, uint64(cap(results)), state.active.maxWALSequence)
		require.NoError(t, w.Close())
		reopened, err := NewWAL(dir)
		require.NoError(t, err)
		records, err := reopened.Recover("a")
		require.NoError(t, err)
		require.Len(t, records, cap(results))
		for i, r := range records {
			require.Equal(t, uint64(i+1), r.Sequence)
			require.Equal(t, int16(r.ChannelID+1), r.Value)
		}
		require.NoError(t, reopened.Close())
	}
}
