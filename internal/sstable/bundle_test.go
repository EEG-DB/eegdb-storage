package sstable

import (
	"math"
	"math/rand"
	"path/filepath"
	"testing"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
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
	spans := map[uint16]domain.IndexRange{4: {Start: 500, End: 900}, 2: {Start: 500, End: 900}, 1: {Start: 111, End: 361}}
	gotBatch, err := r.ReadChannelsByIndex(spans)
	require.NoError(t, err)
	require.Len(t, gotBatch, len(spans))
	for _, v := range gotBatch {
		span := spans[v.ChannelID]
		require.Equal(t, span.Start, v.StartIndex)
		require.Equal(t, samples[v.ChannelID][span.Start-100:span.End-100], v.Samples)
	}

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

func TestWriterReusesStrongBundleAndAuditsAfterSignalChange(t *testing.T) {
	const sampleCount, channelCount = 500, 12
	random := rand.New(rand.NewSource(19))
	base := make([]int16, sampleCount)
	for i := range base {
		base[i] = int16(random.Intn(4000) - 2000)
	}
	channels := make([]domain.ChannelDef, channelCount+1)
	chunks := make([]domain.ColumnChunk, len(channels))
	for c := 0; c < channelCount; c++ {
		channels[c] = domain.ChannelDef{ChannelID: uint16(c), SampleRate: 500, DataType: domain.DataTypeADC_RAW_INT16}
		values := make([]int16, len(base))
		for i := range values {
			values[i] = base[i] + int16((i+c)%5+c*8)
		}
		chunks[c] = domain.ColumnChunk{ChannelID: uint16(c), DataType: domain.DataTypeADC_RAW_INT16, Samples: values}
	}
	// A differently typed channel still takes the independent path when all
	// the PCM channels can reuse their bundle.
	channels[channelCount] = domain.ChannelDef{ChannelID: channelCount, SampleRate: 1, DataType: domain.DataTypeINT64}
	chunks[channelCount] = domain.ColumnChunk{ChannelID: channelCount, DataType: domain.DataTypeINT64, Int64: []int64{91}}

	path := filepath.Join(t.TempDir(), "bundle-audit.edb")
	w, err := NewWriterWithCodec(path, 1000, eegcodec.BlockCodecBalanced)
	require.NoError(t, err)
	defer w.Close()
	require.NoError(t, w.WriteChannelDirectory(channels))
	groups := w.planBundleGroups(chunks)
	require.Len(t, groups, 1)
	key := groups[0].key

	const auditBlock = bundleWinsRequired + bundleAuditInterval
	write := func(block int) {
		t.Helper()
		for i := 0; i < channelCount; i++ {
			chunks[i].StartIndex = uint64(block * sampleCount)
		}
		chunks[channelCount].StartIndex = uint64(block)
		require.NoError(t, w.WriteBlock(int64(block)*1_000_000, chunks))
	}
	firstSamples := append([]int16(nil), chunks[0].Samples...)
	for block := 0; block <= auditBlock; block++ {
		write(block)
		state := w.bundleHistory[key]
		require.Equal(t, uint8(min(block+1, bundleWinsRequired)), state.wins)
		if block < bundleWinsRequired || block == auditBlock {
			require.Zero(t, state.unchecked)
		} else {
			require.Equal(t, uint8(block-bundleWinsRequired+1), state.unchecked)
		}
	}

	for c := 0; c < channelCount; c++ {
		for i := range chunks[c].Samples {
			chunks[c].Samples[i] = int16(random.Intn(65536) - 32768)
		}
	}
	write(auditBlock + 1)
	require.Zero(t, w.bundleHistory[key].unchecked)
	require.Zero(t, w.bundleHistory[key].reuseBudget())
	require.NoError(t, w.Close())

	reader, err := NewReader(path)
	require.NoError(t, err)
	defer reader.Close()
	reusedStart := uint64(bundleWinsRequired * sampleCount)
	part, err := reader.ReadChannelByIndex(0, reusedStart+15, reusedStart+150)
	require.NoError(t, err)
	assert.Equal(t, firstSamples[15:150], part)
	changedStart := uint64((auditBlock + 1) * sampleCount)
	part, err = reader.ReadChannelByIndex(0, changedStart+15, changedStart+150)
	require.NoError(t, err)
	assert.Equal(t, chunks[0].Samples[15:150], part)
	independent, err := reader.ReadChannelInt64ByIndex(channelCount, bundleWinsRequired, bundleWinsRequired+1)
	require.NoError(t, err)
	assert.Equal(t, []int64{91}, independent)
}

func TestSmallestAlwaysMeasuresIndependentINT16(t *testing.T) {
	w, err := NewWriterWithCodec(filepath.Join(t.TempDir(), "smallest.edb"), 1000, eegcodec.BlockCodecSmallest)
	require.NoError(t, err)
	defer w.Close()
	channels := make([]domain.ChannelDef, 8)
	chunks := make([]domain.ColumnChunk, len(channels))
	rng := rand.New(rand.NewSource(17))
	samples := make([]int16, 1024)
	for i := range samples {
		samples[i] = int16(rng.Intn(8000))
	}
	for i := range chunks {
		channels[i] = domain.ChannelDef{ChannelID: uint16(i), SampleRate: 1024, DataType: domain.DataTypeADC_RAW_INT16}
		chunks[i] = domain.ColumnChunk{ChannelID: uint16(i), DataType: domain.DataTypeADC_RAW_INT16, Samples: samples}
	}
	require.NoError(t, w.WriteChannelDirectory(channels))
	key := w.planBundleGroups(chunks)[0].key
	for i := 0; i < 5; i++ {
		for c := range chunks {
			chunks[c].StartIndex = uint64(i * 1024)
		}
		require.NoError(t, w.WriteBlock(int64(i)*1000000, chunks))
		require.Zero(t, w.bundleHistory[key].unchecked)
	}
	require.Positive(t, w.bundleHistory[key].reuseBudget())
}
