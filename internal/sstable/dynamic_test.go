package sstable

import (
	"math/rand"
	"path/filepath"
	"testing"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestDynamicMixedRates(t *testing.T) {
	for _, step := range []bool{false, true} {
		path := filepath.Join(t.TempDir(), "dynamic.edb")
		w, err := NewWriter(path, 6000)
		require.NoError(t, err)
		w.EnableDynamicWindows()
		require.NoError(t, w.WriteChannelDirectory([]domain.ChannelDef{{ChannelID: 0, SampleRate: 100}, {ChannelID: 1, SampleRate: 1}, {ChannelID: 2, SampleRate: 62.5}}))
		fast := make([]int16, 800)
		if step {
			for i := 225; i < len(fast); i++ {
				fast[i] = 900
			}
		}
		sparse := []int16{1, 2, 3, 4, 5, 6}
		floats := make([]float64, 500)
		for i := range floats {
			floats[i] = float64(i) * 1e-14
		}
		require.NoError(t, w.WriteBlock(0, []domain.ColumnChunk{
			{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, Samples: fast},
			{ChannelID: 1, DataType: domain.DataTypeADC_RAW_INT16, StartIndex: 2, Samples: sparse},
			{ChannelID: 2, DataType: domain.DataTypeFLOAT64, Float64: floats},
		}))
		require.NoError(t, w.Close())
		r, err := NewReader(path)
		require.NoError(t, err)
		defer r.Close()
		require.NotZero(t, r.Header().Flags&domain.FileFlagMillisecondIndex)
		want := []uint32{6000, 2000}
		// The 2.25 s step is a candidate. Extra headers cost more than it saves.
		// The 6 s cap remains mandatory regardless of cost.
		var got []uint32
		for _, entry := range r.blockEntries {
			var h BlockHeader
			require.NoError(t, h.Deserialize(r.data[entry.Offset:entry.Offset+BlockHeaderSize]))
			got = append(got, h.WindowDurationMs)
		}
		require.Equal(t, want, got)
		values, err := r.ReadChannelByIndex(0, 221, 611)
		require.NoError(t, err)
		require.Equal(t, fast[221:611], values)
		values, err = r.ReadChannelByIndex(1, 2, 8)
		require.NoError(t, err)
		require.Equal(t, sparse, values)
		f, err := r.ReadChannelFloat64(2)
		require.NoError(t, err)
		require.Equal(t, floats, f)
	}
}

func TestLocalSegmentsRangeAndCorruption(t *testing.T) {
	w, err := NewWriterWithCodec(filepath.Join(t.TempDir(), "local.edb"), 10000, eegcodec.BlockCodecBalanced)
	require.NoError(t, err)
	defer w.Close()
	d := domain.ChannelDef{SampleRate: 256}
	x := make([]int16, 2560)
	for i := 1024; i < len(x); i++ {
		x[i] = int16(i * i)
	}
	c := domain.ColumnChunk{StartIndex: 77, DataType: domain.DataTypeADC_RAW_INT16, Samples: x}
	p := w.encodeSegments(c, d, []uint64{77 + 1024}, 1<<20)
	require.NotEmpty(t, p)
	require.Nil(t, w.encodeSegments(c, d, []uint64{77 + 1024}, len(p)))
	h := ChunkHeader{DataType: c.DataType, CompressAlgo: segmentedAlgo, NumSamples: uint32(len(x))}
	part, err := decodeChunkPayload(h, p, 1010, 1040)
	require.NoError(t, err)
	require.Equal(t, x[1010:1040], part.Samples)
	for _, bad := range [][]byte{p[:8], p[:len(p)-1], {segmentedAlgo, 1, 0, 0, 0, 1, 0, 0, 0, 1}} {
		_, err := decodeChunkPayload(h, bad, 0, 0)
		require.Error(t, err)
	}
}

func TestIsolatedChangeStaysInsideBlock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "isolated.edb")
	w, err := NewWriter(path, 10000)
	require.NoError(t, err)
	w.EnableDynamicWindows()
	var defs []domain.ChannelDef
	var chunks []domain.ColumnChunk
	for i := range 4 {
		rate := 256 + i*4
		defs = append(defs, domain.ChannelDef{ChannelID: uint16(i), SampleRate: float64(rate), DataType: domain.DataTypeADC_RAW_INT16})
		x := make([]int16, rate*10)
		if i == 0 {
			rng := rand.New(rand.NewSource(42))
			for j := range x {
				x[j] = int16(rng.Uint32())
				if j < 4*rate {
					x[j] >>= 12
				}
			}
		}
		chunks = append(chunks, domain.ColumnChunk{ChannelID: uint16(i), DataType: domain.DataTypeADC_RAW_INT16, Samples: x})
	}
	require.NoError(t, w.WriteChannelDirectory(defs))
	require.NoError(t, w.WriteBlock(0, chunks))
	require.NoError(t, w.Close())
	r, err := NewReader(path)
	require.NoError(t, err)
	defer r.Close()
	require.Equal(t, 1, r.BlockCount())
	off := r.blockEntries[0].Offset + BlockHeaderSize + 1
	var h ChunkHeader
	require.NoError(t, h.Deserialize(r.data[off:off+ChunkHeaderSize]))
	require.Equal(t, uint8(segmentedAlgo), h.CompressAlgo)
	got, err := r.ReadChannelByIndex(0, 1018, 1045)
	require.NoError(t, err)
	require.Equal(t, chunks[0].Samples[1018:1045], got)
}

func TestWindowPoliciesAndShortRead(t *testing.T) {
	// A channel-wide step is cheap to encode as two Delta segments.
	// L0 cuts immediately. L1 and L2 can reject another physical header.
	for _, policy := range []windowPolicy{flushWindows, compactionWindows, archiveWindows} {
		path := filepath.Join(t.TempDir(), "step.edb")
		w, err := NewWriterWithCodec(path, 60000, eegcodec.BlockCodecLZ4)
		require.NoError(t, err)
		switch policy {
		case flushWindows:
			w.EnableFlushWindows()
		case compactionWindows:
			w.EnableCompactionWindows()
		case archiveWindows:
			w.EnableDynamicWindows()
		}
		require.NoError(t, w.WriteChannelDirectory([]domain.ChannelDef{{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 256}}))
		values := make([]int16, 8*256)
		for i := 4 * 256; i < len(values); i++ {
			values[i] = 1024
		}
		require.NoError(t, w.WriteBlock(0, []domain.ColumnChunk{{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, Samples: values}}))
		require.NoError(t, w.Close())
		r, err := NewReader(path)
		require.NoError(t, err)
		defer r.Close()
		require.NotZero(t, r.Header().Flags&domain.FileFlagDynamicWindows)
		if policy == flushWindows {
			require.Equal(t, 2, r.BlockCount())
			first, end := r.timeIndexedBlockRange(0, 1024, 1200)
			require.Equal(t, 1, first)
			require.Equal(t, 2, end)
		} else {
			require.Equal(t, 1, r.BlockCount())
		}
		got, err := r.ReadChannelByIndex(0, 1017, 1200)
		require.NoError(t, err)
		require.Equal(t, values[1017:1200], got)
	}
}
