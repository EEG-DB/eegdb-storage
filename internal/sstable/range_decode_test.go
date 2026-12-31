package sstable

import (
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestParallelIndexedReads(t *testing.T) {
	const count = 16
	var indexes rangeIndexes
	tasks := make([]rangeTask, count)
	samples := make([][]int16, count)
	for i := range samples {
		x := make([]int16, 4097)
		for j := range x {
			x[j] = int16(j%31 + i)
		}
		samples[i] = x
		data, algo, err := codec.EncodeInt16SamplesPreferred(x, wire.AlgoPredictiveRice, 256)
		require.NoError(t, err)
		h := ChunkHeader{DataType: domain.DataTypeADC_RAW_INT16, CompressAlgo: uint8(algo), NumSamples: uint32(len(x))}
		idx, err := indexes.get(uint64(i), h, data)
		require.NoError(t, err)
		require.NotNil(t, idx)
		same, err := indexes.get(uint64(i), h, data)
		require.NoError(t, err)
		require.Same(t, idx, same)
		tasks[i] = rangeTask{i, idx, 2040 + i, 2300 + i}
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			out := make([]domain.ColumnChunk, count)
			for i := range out {
				out[i].DataType = domain.DataTypeADC_RAW_INT16
			}
			if err := decodeRanges(tasks, out); err != nil {
				t.Error(err)
				return
			}
			for i, v := range out {
				if !slices.Equal(v.Samples, samples[i][tasks[i].lo:tasks[i].hi]) {
					t.Error(fmt.Errorf("wrong output for slot %d", i))
				}
			}
		})
	}
	wg.Wait()
	require.LessOrEqual(t, indexes.bytes, rangeIndexBudget)
	tasks[3].lo = -1
	out := make([]domain.ColumnChunk, count)
	for i := range out {
		out[i].DataType = domain.DataTypeADC_RAW_INT16
	}
	require.Error(t, decodeRanges(tasks, out))
}
