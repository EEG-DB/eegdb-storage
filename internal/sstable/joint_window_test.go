package sstable

import (
	"math/rand"
	"path/filepath"
	"testing"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestDynamicReferenceSwitch(t *testing.T) {
	const rate = 256
	const seconds = 12
	const cut = 5 * rate
	defs := make([]domain.ChannelDef, 5)
	chunks := make([]domain.ColumnChunk, len(defs))
	rng := rand.New(rand.NewSource(765))
	for i := range defs {
		defs[i] = domain.ChannelDef{ChannelID: uint16(i), SampleRate: rate, DataType: domain.DataTypeADC_RAW_INT16}
		x := make([]int16, seconds*rate)
		for j := range x {
			x[j] = int16(rng.Intn(16384) - 8192)
		}
		if i > 0 {
			copy(x[:cut], chunks[0].Samples[:cut])
		}
		chunks[i] = domain.ColumnChunk{ChannelID: uint16(i), DataType: defs[i].DataType, Samples: x}
	}
	var sizes []int
	for _, dynamic := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "switch.edb")
		w, err := NewWriterWithCodec(path, seconds*1000, eegcodec.BlockCodecBalanced)
		require.NoError(t, err)
		if dynamic {
			w.EnableDynamicWindows()
		}
		require.NoError(t, w.WriteChannelDirectory(defs))
		require.Equal(t, uint64(5000), w.jointBoundary(blockInterval{duration: seconds * 1000, chunks: chunks}))
		require.NoError(t, w.WriteBlock(0, chunks))
		require.NoError(t, w.Close())
		r, err := NewReader(path)
		require.NoError(t, err)
		sizes = append(sizes, len(r.data))
		if dynamic {
			require.Equal(t, 2, r.BlockCount())
		}
		for i, c := range chunks {
			got, err := r.ReadChannelByIndex(uint16(i), cut-50, cut+50)
			require.NoError(t, err)
			require.Equal(t, c.Samples[cut-50:cut+50], got)
		}
		require.NoError(t, r.Close())
	}
	t.Logf("whole=%d split=%d", sizes[0], sizes[1])
	require.Less(t, sizes[1], sizes[0])
}

func TestJointBoundaryNeedsSustainedEvidenceAndAlignedChannels(t *testing.T) {
	const rate = 128
	const n = 8 * rate
	r := rand.New(rand.NewSource(6))
	a, b := make([]int32, n), make([]int32, n)
	for i := range a {
		a[i] = int32(r.Intn(1000000))
		b[i] = int32(r.Intn(1000000))
	}
	w, err := NewWriterWithCodec(filepath.Join(t.TempDir(), "joint24.edb"), 8000, eegcodec.BlockCodecBalanced)
	require.NoError(t, err)
	defer w.Close()
	require.NoError(t, w.WriteChannelDirectory([]domain.ChannelDef{
		{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT24, SampleRate: rate},
		{ChannelID: 1, DataType: domain.DataTypeADC_RAW_INT24, SampleRate: rate},
	}))
	whole := blockInterval{duration: 8000, chunks: []domain.ColumnChunk{
		{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT24, Samples24: a},
		{ChannelID: 1, DataType: domain.DataTypeADC_RAW_INT24, Samples24: b},
	}}
	require.Zero(t, w.jointBoundary(whole))
	copy(b[4*rate:5*rate], a[4*rate:5*rate])
	require.Zero(t, w.jointBoundary(whole))
	copy(b[5*rate:], a[5*rate:])
	require.Equal(t, uint64(4000), w.jointBoundary(whole))
	whole.chunks[1].StartIndex = 10
	require.Zero(t, w.jointBoundary(whole))
	whole.chunks[1].StartIndex = 0
	w.blockCodec = eegcodec.BlockCodecFast
	require.Zero(t, w.jointBoundary(whole))
}
