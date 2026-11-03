package sstable

import (
	"math"
	"path/filepath"
	"testing"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBundleCodecModes(t *testing.T) {
	require.False(t, bundleCodecEnabled(eegcodec.BlockCodecFast))
	require.True(t, bundleCodecEnabled(eegcodec.BlockCodecBalanced))
	require.True(t, bundleCodecEnabled(eegcodec.BlockCodecSmallest))
}

func TestWriterBundleInt16RoundTrip(t *testing.T) {
	const n = 2500
	samples := make([][]int16, 4)
	for ch := 0; ch < 4; ch++ {
		samples[ch] = make([]int16, n)
		for i := range samples[ch] {
			tm := float64(i) / float64(n)
			samples[ch][i] = int16(int16(ch)*100 + int16(math.Round(20*math.Sin(2*math.Pi*8*tm+float64(ch)))))
		}
	}
	chunks := make([]domain.ColumnChunk, 4)
	for ch := 0; ch < 4; ch++ {
		chunks[ch] = domain.ColumnChunk{
			ChannelID:  uint16(ch),
			DataType:   domain.DataTypeADC_RAW_INT16,
			StartIndex: 0,
			Samples:    samples[ch],
		}
	}
	channels := make([]domain.ChannelDef, 4)
	for ch := 0; ch < 4; ch++ {
		channels[ch] = domain.ChannelDef{
			ChannelID:  uint16(ch),
			Label:      "EEG",
			DataType:   domain.DataTypeADC_RAW_INT16,
			SampleRate: 250,
		}
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "bundle.edb")
	w, err := NewWriterWithCodec(path, 10000, eegcodec.BlockCodecFLAC)
	require.NoError(t, err)
	require.NoError(t, w.WriteChannelDirectory(channels))
	require.NoError(t, w.WriteBlock(0, chunks))
	require.NoError(t, w.Close())

	r, err := NewReader(path)
	require.NoError(t, err)
	defer r.Close()

	for ch := 0; ch < 4; ch++ {
		got, err := r.ReadChannel(uint16(ch))
		require.NoError(t, err, "ch %d", ch)
		assert.Equal(t, samples[ch], got)
	}

	// Partial range within block should match full decode slice.
	midStart, midEnd := uint64(600), uint64(1200)
	for ch := 0; ch < 4; ch++ {
		full, err := r.ReadChannelByIndex(uint16(ch), 0, n)
		require.NoError(t, err)
		part, err := r.ReadChannelByIndex(uint16(ch), midStart, midEnd)
		require.NoError(t, err)
		assert.Equal(t, full[midStart:midEnd], part)
	}
}

func TestWriterMultiChannelRiceBundleManyChannelsRoundTrip(t *testing.T) {
	const (
		n  = 1500
		ch = 12
	)
	samples := make([][]int16, ch)
	chunks := make([]domain.ColumnChunk, ch)
	channels := make([]domain.ChannelDef, ch)
	for c := 0; c < ch; c++ {
		samples[c] = make([]int16, n)
		for i := range samples[c] {
			base := int16(500 + i/8 + (i%11 - 5))
			samples[c][i] = base + int16(c*2+(i+c)%4)
		}
		chunks[c] = domain.ColumnChunk{
			ChannelID:  uint16(c),
			DataType:   domain.DataTypeADC_RAW_INT16,
			StartIndex: 0,
			Samples:    samples[c],
		}
		channels[c] = domain.ChannelDef{
			ChannelID:  uint16(c),
			Label:      "EEG",
			DataType:   domain.DataTypeADC_RAW_INT16,
			SampleRate: 500,
		}
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "mcrice-bundle.edb")
	w, err := NewWriterWithCodec(path, 10000, eegcodec.BlockCodecBalanced)
	require.NoError(t, err)
	require.NoError(t, w.WriteChannelDirectory(channels))
	require.NoError(t, w.WriteBlock(0, chunks))
	require.NoError(t, w.Close())

	r, err := NewReader(path)
	require.NoError(t, err)
	defer r.Close()

	for c := 0; c < ch; c++ {
		got, err := r.ReadChannel(uint16(c))
		require.NoError(t, err, "ch %d", c)
		assert.Equal(t, samples[c], got)
		part, err := r.ReadChannelByIndex(uint16(c), 300, 600)
		require.NoError(t, err, "ch %d", c)
		assert.Equal(t, samples[c][300:600], part)
	}
}

func TestWriterGraphRiceBundleRoundTrip(t *testing.T) {
	const (
		n  = 1800
		ch = 5
	)
	samples := make([][]int16, ch)
	chunks := make([]domain.ColumnChunk, ch)
	channels := make([]domain.ChannelDef, ch)
	for c := 0; c < ch; c++ {
		samples[c] = make([]int16, n)
	}
	for i := 0; i < n; i++ {
		samples[0][i] = int16(800 + i/5 + (i%19 - 9))
		for c := 1; c < ch; c++ {
			samples[c][i] = samples[c-1][i] + int16((i+c)%3-1)
		}
	}
	for c := 0; c < ch; c++ {
		chunks[c] = domain.ColumnChunk{
			ChannelID:  uint16(c),
			DataType:   domain.DataTypeADC_RAW_INT16,
			StartIndex: 100,
			Samples:    samples[c],
		}
		channels[c] = domain.ChannelDef{
			ChannelID:  uint16(c),
			Label:      "EEG",
			DataType:   domain.DataTypeADC_RAW_INT16,
			SampleRate: 300,
		}
	}

	dir := t.TempDir()
	path := filepath.Join(dir, "graph-rice-bundle.edb")
	w, err := NewWriterWithCodec(path, 10000, eegcodec.BlockCodecBalanced)
	require.NoError(t, err)
	require.NoError(t, w.WriteChannelDirectory(channels))
	require.NoError(t, w.WriteBlock(100, chunks))
	require.NoError(t, w.Close())

	r, err := NewReader(path)
	require.NoError(t, err)
	defer r.Close()

	for c := 0; c < ch; c++ {
		got, err := r.ReadChannel(uint16(c))
		require.NoError(t, err, "ch %d", c)
		assert.Equal(t, samples[c], got)
		part, err := r.ReadChannelByIndex(uint16(c), 500, 900)
		require.NoError(t, err, "ch %d", c)
		assert.Equal(t, samples[c][400:800], part)
	}
}

func TestWriterBestCachedPlanPreservesBlockLayout(t *testing.T) {
	const (
		n  = 1500
		ch = 12
	)
	channels := make([]domain.ChannelDef, ch)
	chunks := make([]domain.ColumnChunk, ch)
	ids := make([]uint16, ch)
	valuesByChannel := make([][]int16, ch)
	for channel := range chunks {
		values := make([]int16, n)
		for sample := range values {
			base := int16(500 + sample/8 + (sample%11 - 5))
			values[sample] = base + int16(channel*2+(sample+channel)%4)
		}
		channels[channel] = domain.ChannelDef{ChannelID: uint16(channel), DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 500}
		chunks[channel] = domain.ColumnChunk{ChannelID: uint16(channel), DataType: domain.DataTypeADC_RAW_INT16, Samples: values}
		ids[channel], valuesByChannel[channel] = uint16(channel), values
	}

	w, err := NewWriterWithCodec(filepath.Join(t.TempDir(), "cached-plan.edb"), 10000, eegcodec.BlockCodecBalanced)
	require.NoError(t, err)
	defer w.Close()
	require.NoError(t, w.WriteChannelDirectory(channels))
	seed, err := w.adaptiveSelector.ExploreBundleInt16(ids, valuesByChannel, 500, int(^uint(0)>>1))
	require.NoError(t, err)
	require.True(t, seed.Used)

	explored, exploredBundle, err := w.assembleBlockData(0, chunks)
	require.NoError(t, err)
	cached, cachedBundle, err := w.assembleBlockData(0, chunks)
	require.NoError(t, err)
	require.Equal(t, exploredBundle, cachedBundle)
	require.Equal(t, explored, cached)
}

func TestWriterBestFallsBackWhenBundleMetadataExceedsSpaceBudget(t *testing.T) {
	channels := []domain.ChannelDef{
		{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 1},
		{ChannelID: 1, DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 1},
	}
	chunks := []domain.ColumnChunk{
		{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, Samples: []int16{11}},
		{ChannelID: 1, DataType: domain.DataTypeADC_RAW_INT16, Samples: []int16{12}},
	}

	w, err := NewWriterWithCodec(filepath.Join(t.TempDir(), "separate-plan.edb"), 10000, eegcodec.BlockCodecBalanced)
	require.NoError(t, err)
	defer w.Close()
	require.NoError(t, w.WriteChannelDirectory(channels))

	explored, exploredBundle, err := w.assembleBlockData(0, chunks)
	require.NoError(t, err)
	require.False(t, exploredBundle)
	cached, cachedBundle, err := w.assembleBlockData(0, chunks)
	require.NoError(t, err)
	require.False(t, cachedBundle)
	require.Equal(t, explored, cached)
}
