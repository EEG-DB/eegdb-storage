package sstable

import (
	"math/rand"
	"os"
	"path/filepath"
	"testing"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestLayoutCostSelectsSmallerFile(t *testing.T) {
	const rate = 512
	const n = rate * 10
	for _, correlated := range []bool{false, true} {
		rng := rand.New(rand.NewSource(42))
		var defs []domain.ChannelDef
		var chunks []domain.ColumnChunk
		for i := range 6 {
			defs = append(defs, domain.ChannelDef{ChannelID: uint16(i), SampleRate: rate, DataType: domain.DataTypeADC_RAW_INT16})
			x := make([]int16, n)
			for j := range x {
				if correlated {
					x[j] = int16(rng.Uint32())
					if j < n/2 {
						x[j] >>= 7
						if i > 0 {
							x[j] = chunks[0].Samples[j] + int16(i)
						}
					}
				} else if j >= n/2 {
					x[j] = 100
				}
			}
			chunks = append(chunks, domain.ColumnChunk{ChannelID: uint16(i), DataType: domain.DataTypeADC_RAW_INT16, Samples: x})
		}
		measureFile := func(mode string) (int64, int) {
			path := filepath.Join(t.TempDir(), mode+".edb")
			w, err := NewWriter(path, 10000)
			require.NoError(t, err)
			require.NoError(t, w.WriteChannelDirectory(defs))
			if mode == "auto" {
				w.EnableDynamicWindows()
			}
			if mode == "split" {
				for k := range 2 {
					var group []domain.ColumnChunk
					for _, c := range chunks {
						group = append(group, subChunk(c, k*n/2, (k+1)*n/2))
					}
					require.NoError(t, w.writePhysicalBlock(int64(k*5000000), 5000, group))
				}
			} else {
				require.NoError(t, w.WriteBlock(0, chunks))
			}
			require.NoError(t, w.Close())
			info, err := os.Stat(path)
			require.NoError(t, err)
			r, err := NewReader(path)
			require.NoError(t, err)
			defer r.Close()
			for i, c := range chunks {
				got, err := r.ReadChannelByIndex(uint16(i), n/2-17, n/2+29)
				require.NoError(t, err)
				require.Equal(t, c.Samples[n/2-17:n/2+29], got)
			}
			return info.Size(), r.BlockCount()
		}
		whole, _ := measureFile("whole")
		split, _ := measureFile("split")
		auto, blocks := measureFile("auto")
		require.Equal(t, min(whole, split), auto)
		if correlated {
			require.Less(t, split, whole)
			require.Equal(t, 2, blocks)
		} else {
			require.Less(t, whole, split)
			require.Equal(t, 1, blocks)
		}
	}
}

func TestTrialModelDirectoryIsIsolated(t *testing.T) {
	w := &Writer{
		sharedHuffmanModels: map[uint16]sharedHuffmanModelEntry{
			0: {id: 1, data: []byte{1, 2, 3}},
			1: {id: 2, data: []byte{4, 5}},
		},
		sharedHuffmanModelsUsed: map[uint32]bool{1: true},
	}
	trial := w.trialEncoder()
	trial.sharedHuffmanModelsUsed[2] = true
	original, err := w.modelDirectory()
	require.NoError(t, err)
	candidate, err := trial.modelDirectory()
	require.NoError(t, err)
	require.Len(t, original, 12+12+3)
	require.Len(t, candidate, len(original)+12+2)
	require.False(t, w.sharedHuffmanModelsUsed[2])
}

func TestLayoutRejectedTrialPreservesHistory(t *testing.T) {
	var outputs [][]byte
	for _, auto := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "step.edb")
		w, err := NewWriter(path, 4000)
		require.NoError(t, err)
		if auto {
			w.EnableDynamicWindows()
		}
		require.NoError(t, w.WriteChannelDirectory([]domain.ChannelDef{{SampleRate: 100, DataType: domain.DataTypeADC_RAW_INT16}}))
		x := make([]int16, 400)
		for i := 200; i < len(x); i++ {
			x[i] = 11
		}
		for i := range 3 {
			require.NoError(t, w.WriteBlock(int64(i)*4000000, []domain.ColumnChunk{{StartIndex: uint64(i * 400), DataType: domain.DataTypeADC_RAW_INT16, Samples: x}}))
		}
		require.NoError(t, w.Close())
		require.Equal(t, 3, w.BlockCount())
		data, err := os.ReadFile(path)
		require.NoError(t, err)
		var blocks []byte
		for _, entry := range w.blockEntries {
			blocks = append(blocks, data[entry.Offset:entry.Offset+uint64(entry.Size)]...)
		}
		outputs = append(outputs, blocks)
	}
	require.Equal(t, outputs[0], outputs[1])
}

func TestBalancedScreenPreservesJointAndUncertainTrials(t *testing.T) {
	w, err := NewWriter(filepath.Join(t.TempDir(), "screen.edb"), 4000)
	require.NoError(t, err)
	defer w.Close()
	require.NoError(t, w.WriteChannelDirectory([]domain.ChannelDef{{ChannelID: 0, SampleRate: 256}, {ChannelID: 1, SampleRate: 256}}))
	a := domain.ColumnChunk{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, Samples: make([]int16, 512)}
	b := a
	b.ChannelID = 1
	parts := []blockInterval{{chunks: []domain.ColumnChunk{a}}, {chunks: []domain.ColumnChunk{a}}}
	overhead := 2 * (BlockIndexEntrySize + BlockHeaderSize + BlockFooterSize + 1 + ChunkHeaderSize)
	require.True(t, w.screenSplit(parts, overhead+1))
	require.False(t, w.screenSplit(parts, overhead+2*w.payloadBudget(a, 256)+1))
	w.localCuts = map[uint16][]uint64{0: {256}}
	require.False(t, w.screenSplit(parts, overhead+1))
	parts[1].chunks = append(parts[1].chunks, b)
	require.False(t, w.screenSplit(parts, 1))
	require.Positive(t, w.payloadBudget(domain.ColumnChunk{DataType: domain.DataTypeADC_RAW_INT24, Samples24: make([]int32, 1024)}, 256))
}

func TestScreenIndependentAlignedChannels(t *testing.T) {
	w, err := NewWriter(filepath.Join(t.TempDir(), "unrelated.edb"), 4000)
	require.NoError(t, err)
	defer w.Close()
	require.NoError(t, w.WriteChannelDirectory([]domain.ChannelDef{{ChannelID: 0, SampleRate: 256}, {ChannelID: 1, SampleRate: 256}}))
	rng := rand.New(rand.NewSource(448))
	a, b := make([]int16, 512), make([]int16, 512)
	for i := range a {
		a[i] = int16(rng.Intn(4096))
		b[i] = int16(rng.Intn(4096))
	}
	chunks := []domain.ColumnChunk{{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, Samples: a}, {ChannelID: 1, DataType: domain.DataTypeADC_RAW_INT16, Samples: b}}
	parts := []blockInterval{{chunks: chunks}, {chunks: chunks}}
	require.True(t, w.screenSplit(parts, 512))
	copy(b, a)
	require.False(t, w.screenSplit(parts, 512))
}
