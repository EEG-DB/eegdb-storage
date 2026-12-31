package sstable

import (
	"errors"
	"math"
	"math/rand"
	"path/filepath"
	"slices"
	"testing"

	"github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/sstable/blockseg"
	"github.com/stretchr/testify/require"
)

func TestFlushParts(t *testing.T) {
	for _, c := range []struct {
		raw, span uint64
		ratio     float64
		parts     uint64
		reason    string
	}{
		{0, 60000, 1, 0, "empty"},
		{1, 0, 1, 0, "empty"},
		{2 << 20, 60000, 0, 1, "whole"},
		{2<<20 + 1, 60000, 0, 2, "raw"},
		{768 << 10, 60000, 1, 1, "whole"},
		{768<<10 + 1, 60000, 1, 2, "feedback"},
		{1 << 20, 60000, 1, 2, "feedback"},
		{1<<20 + 1, 60000, 1, 3, "feedback"},
		{1228800, 60000, 500000.0 / 1228800, 1, "whole"},
		{1228800, 60000, 960000.0 / 1228800, 2, "feedback"},
		{9 << 20, 2500, 0, 2, "duration"},
		{9 << 20, 500, 0, 1, "duration"},
	} {
		parts, reason := flushParts(c.raw, c.span, c.ratio)
		require.Equal(t, c.parts, parts, "%+v", c)
		require.Equal(t, c.reason, reason)
	}
	for _, span := range []uint64{3001, 60001, math.MaxUint32} {
		const parts = 3
		var prev uint64
		for i := uint64(1); i <= parts; i++ {
			hi := flushBoundary(span, i, parts)
			require.GreaterOrEqual(t, hi-prev, span/parts)
			require.LessOrEqual(t, hi-prev, span/parts+1)
			prev = hi
		}
		require.Equal(t, span, prev)
	}
}

func TestFlushHistoryIdentity(t *testing.T) {
	c := []domain.ColumnChunk{{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16}, {ChannelID: 1, DataType: domain.DataTypeADC_RAW_INT24}}
	rates := []float64{256, 62.5}
	var h flushHistory
	h.observe(1000, codec.BlockCodecFast, c, rates, 0, .4)
	require.True(t, h.matches(1000, codec.BlockCodecFast, c, rates))
	require.False(t, h.matches(1001, codec.BlockCodecFast, c, rates))
	require.False(t, h.matches(1000, codec.BlockCodecBalanced, c, rates))
	require.False(t, h.matches(1000, codec.BlockCodecFast, c[:1], rates[:1]))
	require.False(t, h.matches(1000, codec.BlockCodecFast, c, []float64{256, 62.75}))
	c[0].DataType = domain.DataTypeADC_RAW_INT24
	require.False(t, h.matches(1000, codec.BlockCodecFast, c, rates))
	c[0].DataType = domain.DataTypeADC_RAW_INT16
	c[0], c[1] = c[1], c[0]
	require.False(t, h.matches(1000, codec.BlockCodecFast, c, rates))
}

func newFlushWriter(t *testing.T, ms uint32, mode codec.BlockCodec, defs []domain.ChannelDef) *Writer {
	t.Helper()
	w, err := NewWriterWithCodec(filepath.Join(t.TempDir(), "flush.edb"), ms, mode)
	require.NoError(t, err)
	t.Cleanup(func() {
		if w.file != nil {
			_ = w.Close()
		}
	})
	w.EnableFlushWindows()
	require.NoError(t, w.WriteChannelDirectory(defs))
	return w
}

func TestFlushFeedbackMixedRates(t *testing.T) {
	// Non-integral sample counts make the slow channel's next sample
	// cross the cap. No extra block may be created for that clock.
	const ms = 4001
	defs := []domain.ChannelDef{
		{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 110000},
		{ChannelID: 1, DataType: domain.DataTypeADC_RAW_INT24, SampleRate: 62.5},
	}
	w := newFlushWriter(t, ms, codec.BlockCodecFast, defs)
	rng := rand.New(rand.NewSource(42))
	var a []int16
	var b []int32
	for i := 0; i < 2; i++ {
		end := uint64(i+1) * ms * 1000
		x := make([]int16, int(blockseg.FirstSampleAtOrAfterTime(end, defs[0].SampleRate))-len(a))
		y := make([]int32, int(blockseg.FirstSampleAtOrAfterTime(end, defs[1].SampleRate))-len(b))
		if i == 0 {
			for j := range x {
				x[j] = int16(rng.Uint32())
			}
		}
		for j := range y {
			y[j] = int32(rng.Uint32()) >> 8
		}
		chunks := []domain.ColumnChunk{
			{ChannelID: 0, StartIndex: uint64(len(a)), DataType: defs[0].DataType, Samples: x},
			{ChannelID: 1, StartIndex: uint64(len(b)), DataType: defs[1].DataType, Samples24: y},
		}
		prior, before := w.flushHistory.ratio, w.currentOffset
		require.NoError(t, w.WriteBlock(int64(i)*ms*1000, chunks))
		observed := float64(w.currentOffset-before) / float64(2*len(x)+3*len(y))
		if i == 0 {
			require.Equal(t, 1, w.BlockCount())
			require.Equal(t, observed, w.flushHistory.ratio)
		} else {
			require.Equal(t, 3, w.BlockCount())
			require.Equal(t, (3*prior+observed)/4, w.flushHistory.ratio)
		}
		require.Equal(t, end, w.flushHistory.nextUS)
		a = append(a, x...)
		b = append(b, y...)
	}
	require.NoError(t, w.Close())
	r, err := NewReader(w.Path())
	require.NoError(t, err)
	defer r.Close()
	require.NotZero(t, r.Header().Flags&domain.FileFlagMillisecondIndex)
	n, err := r.VerifyBlockCRCs()
	require.NoError(t, err)
	require.Equal(t, 3, n)
	for i, want := range []uint32{4001, 2000, 2001} {
		var h BlockHeader
		require.NoError(t, h.Deserialize(r.data[r.blockEntries[i].Offset:][:BlockHeaderSize]))
		require.Equal(t, want, h.WindowDurationMs)
	}
	x, err := r.ReadChannel(0)
	require.NoError(t, err)
	require.True(t, slices.Equal(x, a))
	y, err := r.ReadChannelInt24(1)
	require.NoError(t, err)
	require.Equal(t, b, y)
	for _, us := range []uint64{4001000, 6001000} {
		lo := blockseg.FirstSampleAtOrAfterTime(us, defs[1].SampleRate) - 2
		got, err := r.ReadChannelInt24ByIndex(1, lo, lo+5)
		require.NoError(t, err)
		require.Equal(t, b[lo:lo+5], got)
	}
}

func TestFlushFeedbackContinuity(t *testing.T) {
	const kind = domain.DataTypeADC_RAW_INT16
	defs := []domain.ChannelDef{{ChannelID: 0, DataType: kind, SampleRate: 100}}
	for _, mode := range []codec.BlockCodec{codec.BlockCodecFast, codec.BlockCodecBalanced, codec.BlockCodecSmallest} {
		t.Run(mode.String(), func(t *testing.T) {
			w := newFlushWriter(t, 500, mode, defs)
			write := func(start int64, index uint64, n int) error {
				return w.WriteBlock(start, []domain.ColumnChunk{{DataType: kind, StartIndex: index, Samples: make([]int16, n)}})
			}
			require.NoError(t, write(0, 0, 50))
			require.Positive(t, w.flushHistory.ratio)
			h := w.flushHistory
			require.NoError(t, w.WriteBlock(500000, nil))
			require.Equal(t, h, w.flushHistory)
			require.NoError(t, write(500000, 53, 47))
			require.Zero(t, w.flushHistory.ratio)
			require.NoError(t, write(1000000, 100, 50))
			require.Positive(t, w.flushHistory.ratio)
			require.NoError(t, write(1500000, 150, 15))
			require.Zero(t, w.flushHistory.ratio)
			require.NoError(t, write(2000000, 200, 50))
			h = w.flushHistory
			w.writeErr = errors.New("injected write failure")
			require.ErrorIs(t, write(2500000, 250, 50), w.writeErr)
			require.Equal(t, h, w.flushHistory)
			require.Equal(t, 5, w.BlockCount())
		})
	}
}

func TestFlushFeedbackScope(t *testing.T) {
	const kind = domain.DataTypeADC_RAW_INT16
	defs := []domain.ChannelDef{{DataType: kind, SampleRate: 256}}
	x := make([]int16, 8*256)
	for i := 4 * 256; i < len(x); i++ {
		x[i] = 1024
	}
	for _, mode := range []codec.BlockCodec{codec.BlockCodecFast, codec.BlockCodecBalanced, codec.BlockCodecSmallest, codec.BlockCodecLZ4, codec.BlockCodecZstd} {
		t.Run(mode.String(), func(t *testing.T) {
			w := newFlushWriter(t, 8000, mode, defs)
			require.NoError(t, w.WriteBlock(0, []domain.ColumnChunk{{DataType: kind, Samples: x}}))
			if codec.IsAdaptiveBlockCodec(mode) {
				require.Equal(t, 1, w.BlockCount())
				require.Positive(t, w.flushHistory.ratio)
			} else {
				require.Equal(t, 2, w.BlockCount())
				require.Zero(t, w.flushHistory.ratio)
			}
		})
	}
	w := newFlushWriter(t, 2000, codec.BlockCodecFast, defs)
	require.NoError(t, w.WriteBlock(0, []domain.ColumnChunk{{DataType: kind, Samples: x}}))
	require.Equal(t, 4, w.BlockCount())
	require.Zero(t, w.flushHistory.ratio)
}

func TestFlushFeedbackExcludesOtherPaths(t *testing.T) {
	const kind = domain.DataTypeADC_RAW_INT16
	w := newFlushWriter(t, 60000, codec.BlockCodecBalanced, []domain.ChannelDef{{DataType: kind, SampleRate: 160}})
	group := []domain.ColumnChunk{{DataType: kind}}
	plan := func() flushPlan { return w.planFlush(0, 60000, group, []float64{160}, []int{9600}) }
	require.Equal(t, uint64(19200), plan().raw)
	for _, typ := range []uint8{domain.DataTypeFLOAT32, domain.DataTypeFLOAT64, domain.DataTypeINT64, domain.DataTypeEVENT} {
		group[0].DataType = typ
		require.Zero(t, plan())
	}
	group[0].DataType = kind
	for _, policy := range []windowPolicy{archiveWindows, compactionWindows} {
		w.windowPolicy = policy
		require.Zero(t, plan())
	}
	w.windowPolicy = flushWindows
	w.lossyCodec = codec.LossyCodecDCT
	require.Zero(t, plan())
}

func TestFlushFeedbackSparseGroup(t *testing.T) {
	// Two disjoint runs share a window start. The next block start cannot
	// serve as a time-index bound for the first run.
	const kind = domain.DataTypeADC_RAW_INT16
	w := newFlushWriter(t, 60000, codec.BlockCodecFast, []domain.ChannelDef{{DataType: kind, SampleRate: 256}})
	for _, start := range []uint64{1000, 8000} {
		require.NoError(t, w.WriteBlock(0, []domain.ColumnChunk{{DataType: kind, StartIndex: start, Samples: []int16{4, 5, 6}}}))
		require.Zero(t, w.flushHistory.ratio)
	}
	require.NoError(t, w.Close())
	r, err := NewReader(w.Path())
	require.NoError(t, err)
	defer r.Close()
	require.Zero(t, r.Header().Flags&domain.FileFlagMillisecondIndex)
	got, err := r.ReadChannelChunksByIndex(0, 1001, 8002)
	require.NoError(t, err)
	require.Len(t, got, 2)
	require.Equal(t, uint64(1001), got[0].StartIndex)
	require.Equal(t, []int16{5, 6}, got[0].Samples)
	require.Equal(t, uint64(8000), got[1].StartIndex)
	require.Equal(t, []int16{4, 5}, got[1].Samples)
}

func TestFlushFeedbackLongRecording(t *testing.T) {
	const rate = 512
	const count = rate * 60
	const kind = domain.DataTypeADC_RAW_INT16
	defs := []domain.ChannelDef{{DataType: kind, SampleRate: rate}}
	values := make([]int16, 60*count)
	rng := rand.New(rand.NewSource(11))
	for i := range values {
		values[i] = int16(i % 71)
		if i%count >= count-128 {
			values[i] = int16(rng.Uint32())
		}
	}
	for _, feedback := range []bool{false, true} {
		w, err := NewWriterWithCodec(filepath.Join(t.TempDir(), "hour.edb"), 60000, codec.BlockCodecFast)
		require.NoError(t, err)
		if feedback {
			w.EnableFlushWindows()
		}
		require.NoError(t, w.WriteChannelDirectory(defs))
		for i := 0; i < len(values); i += count {
			require.NoError(t, w.WriteBlock(int64(i/rate)*1000000, []domain.ColumnChunk{{DataType: kind, StartIndex: uint64(i), Samples: values[i : i+count]}}))
		}
		require.NoError(t, w.Close())
		r, err := NewReader(w.Path())
		require.NoError(t, err)
		require.Equal(t, 60, r.BlockCount())
		got, err := r.ReadChannel(0)
		require.NoError(t, err)
		require.True(t, slices.Equal(values, got))
		for i := count; i < len(values); i += count {
			x, err := r.ReadChannelByIndex(0, uint64(i-130), uint64(i+20))
			require.NoError(t, err)
			require.Equal(t, values[i-130:i+20], x)
		}
		require.NoError(t, r.Close())
	}
}
