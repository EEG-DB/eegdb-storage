package sstable

import (
	"os"
	"path/filepath"
	"testing"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb-codec/pkg/wire"
	"github.com/eegdb/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTypedByIndexSkipsNonOverlappingBlocks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "typed-range.edb")
	channels := []domain.ChannelDef{
		{ChannelID: 1, Label: "I24", DataType: domain.DataTypeADC_RAW_INT24, SampleRate: 1000},
		{ChannelID: 2, Label: "F32", DataType: domain.DataTypeFLOAT32, SampleRate: 1000},
		{ChannelID: 3, Label: "F64", DataType: domain.DataTypeFLOAT64, SampleRate: 1000},
		{ChannelID: 4, Label: "I64", DataType: domain.DataTypeINT64, SampleRate: 1000},
	}
	w, err := NewWriter(path, 100)
	require.NoError(t, err)
	require.NoError(t, w.WriteChannelDirectory(channels))
	require.NoError(t, w.WriteBlock(0, []domain.ColumnChunk{
		{ChannelID: 1, DataType: domain.DataTypeADC_RAW_INT24, StartIndex: 0, Samples24: []int32{1, 2, 3}},
		{ChannelID: 2, DataType: domain.DataTypeFLOAT32, StartIndex: 0, Float32: []float32{1, 2, 3}},
		{ChannelID: 3, DataType: domain.DataTypeFLOAT64, StartIndex: 0, Float64: []float64{1, 2, 3}},
		{ChannelID: 4, DataType: domain.DataTypeINT64, StartIndex: 0, Int64: []int64{1, 2, 3}},
	}))
	require.NoError(t, w.WriteBlock(100000, []domain.ColumnChunk{
		{ChannelID: 1, DataType: domain.DataTypeADC_RAW_INT24, StartIndex: 100, Samples24: []int32{101, 102, 103}},
		{ChannelID: 2, DataType: domain.DataTypeFLOAT32, StartIndex: 100, Float32: []float32{101, 102, 103}},
		{ChannelID: 3, DataType: domain.DataTypeFLOAT64, StartIndex: 100, Float64: []float64{101, 102, 103}},
		{ChannelID: 4, DataType: domain.DataTypeINT64, StartIndex: 100, Int64: []int64{101, 102, 103}},
	}))
	require.NoError(t, w.Close())

	r, err := NewReader(path)
	require.NoError(t, err)
	firstBlock := r.BlockIndexEntries()[0]
	require.NoError(t, r.Close())

	f, err := os.OpenFile(path, os.O_RDWR, 0)
	require.NoError(t, err)
	_, err = f.WriteAt([]byte{0xff}, int64(firstBlock.Offset)+BlockHeaderSize)
	require.NoError(t, err)
	require.NoError(t, f.Close())

	r, err = NewReader(path)
	require.NoError(t, err)
	defer r.Close()

	gotI24, err := r.ReadChannelInt24ByIndex(1, 100, 103)
	require.NoError(t, err)
	require.Equal(t, []int32{101, 102, 103}, gotI24)
	gotF32, err := r.ReadChannelFloat32ByIndex(2, 100, 103)
	require.NoError(t, err)
	require.Equal(t, []float32{101, 102, 103}, gotF32)
	gotF64, err := r.ReadChannelFloat64ByIndex(3, 100, 103)
	require.NoError(t, err)
	require.Equal(t, []float64{101, 102, 103}, gotF64)
	gotI64, err := r.ReadChannelInt64ByIndex(4, 100, 103)
	require.NoError(t, err)
	require.Equal(t, []int64{101, 102, 103}, gotI64)
}

func TestReadChannelInt64ByIndexClipsOverlappingChunk(t *testing.T) {
	path := filepath.Join(t.TempDir(), "int64-range.edb")
	w, err := NewWriter(path, 1000)
	require.NoError(t, err)
	require.NoError(t, w.WriteChannelDirectory([]domain.ChannelDef{{
		ChannelID:  7,
		Label:      "I64",
		DataType:   domain.DataTypeINT64,
		SampleRate: 10,
	}}))
	require.NoError(t, w.WriteBlock(0, []domain.ColumnChunk{{
		ChannelID:  7,
		DataType:   domain.DataTypeINT64,
		StartIndex: 0,
		Int64:      []int64{10, 11, 12, 13, 14, 15},
	}}))
	require.NoError(t, w.Close())

	r, err := NewReader(path)
	require.NoError(t, err)
	defer r.Close()

	chunks, err := r.ReadChannelChunksByIndex(7, 2, 5)
	require.NoError(t, err)
	require.Len(t, chunks, 1)
	require.Equal(t, uint64(2), chunks[0].StartIndex)
	require.Equal(t, []int64{12, 13, 14}, chunks[0].Int64)

	values, err := r.ReadChannelInt64ByIndex(7, 2, 5)
	require.NoError(t, err)
	require.Equal(t, []int64{12, 13, 14}, values)
}

func TestDecodeEventChunkReportsRawUncompressedSize(t *testing.T) {
	events := []domain.Event{
		{Onset: 1, Duration: 2, ChannelID: 3, Code: "A", Description: "alpha"},
		{Onset: 4, Duration: 5, ChannelID: 6, Code: "BC", Description: "beta"},
	}
	_, _, count, rawSize, err := encodeChunkPayload(
		domain.ColumnChunk{ChannelID: 9, DataType: domain.DataTypeEVENT, Events: events},
		eegcodec.BlockCodecBalanced,
		0,
		domain.DefaultSegmentDurationSec,
		"",
		eegcodec.LossyCodecNone,
		eegcodec.DefaultLossyParams(),
	)
	require.NoError(t, err)
	require.Equal(t, uint32(2), count)
	require.Equal(t, uint32((22+1+5)+(22+2+4)), rawSize)
}

func TestReadFloatChannelsByIndexClipOverlappingChunk(t *testing.T) {
	path := filepath.Join(t.TempDir(), "float-range.edb")
	w, err := NewWriter(path, 1000)
	require.NoError(t, err)
	require.NoError(t, w.WriteChannelDirectory([]domain.ChannelDef{
		{ChannelID: 1, Label: "F32", DataType: domain.DataTypeFLOAT32, SampleRate: 10},
		{ChannelID: 2, Label: "F64", DataType: domain.DataTypeFLOAT64, SampleRate: 10},
	}))
	require.NoError(t, w.WriteBlock(0, []domain.ColumnChunk{
		{ChannelID: 1, DataType: domain.DataTypeFLOAT32, Float32: []float32{10, 11, 12, 13, 14, 15}},
		{ChannelID: 2, DataType: domain.DataTypeFLOAT64, Float64: []float64{20, 21, 22, 23, 24, 25}},
	}))
	require.NoError(t, w.Close())

	r, err := NewReader(path)
	require.NoError(t, err)
	defer r.Close()
	got32, err := r.ReadChannelFloat32ByIndex(1, 2, 5)
	require.NoError(t, err)
	require.Equal(t, []float32{12, 13, 14}, got32)
	got64, err := r.ReadChannelFloat64ByIndex(2, 1, 4)
	require.NoError(t, err)
	require.Equal(t, []float64{21, 22, 23}, got64)
}

func TestDataTypeRoundtrip(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "multi.edb")

	channels := []domain.ChannelDef{
		{ChannelID: 0, Label: "I16", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 200},
		{ChannelID: 1, Label: "I24", DataType: domain.DataTypeADC_RAW_INT24, SampleRate: 200},
		{ChannelID: 2, Label: "F32", DataType: domain.DataTypeFLOAT32, SampleRate: 200},
		{ChannelID: 3, Label: "F64", DataType: domain.DataTypeFLOAT64, SampleRate: 200},
		{ChannelID: 4, Label: "I64", DataType: domain.DataTypeINT64, SampleRate: 200},
		{ChannelID: 5, Label: "EVT", DataType: domain.DataTypeEVENT, SampleRate: 0},
	}

	wantI16 := []int16{100, 102, 98, 105}
	wantI24 := []int32{100000, 100010, 99990, 100050}
	wantF32 := []float32{1.5, 2.5, 3.5}
	wantF64 := []float64{10.5, 20.25}
	wantI64 := []int64{1, 2, 4, 8}
	wantEvents := []domain.Event{
		{Onset: 1000, Duration: 500, ChannelID: 0, Code: "A", Description: "alpha"},
		{Onset: 2000, Duration: 0, ChannelID: 1, Code: "B", Description: "beta"},
	}

	w, err := NewWriter(path, domain.DefaultWindowDurationMs)
	require.NoError(t, err)
	require.NoError(t, w.WriteChannelDirectory(channels))
	require.NoError(t, w.WriteBlock(0, []domain.ColumnChunk{
		{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, Samples: wantI16},
		{ChannelID: 1, DataType: domain.DataTypeADC_RAW_INT24, Samples24: wantI24},
		{ChannelID: 2, DataType: domain.DataTypeFLOAT32, Float32: wantF32},
		{ChannelID: 3, DataType: domain.DataTypeFLOAT64, Float64: wantF64},
		{ChannelID: 4, DataType: domain.DataTypeINT64, Int64: wantI64},
		{ChannelID: 5, DataType: domain.DataTypeEVENT, Events: wantEvents},
	}))
	require.NoError(t, w.Close())

	r, err := NewReader(path)
	require.NoError(t, err)
	defer r.Close()

	gotI16, err := r.ReadChannel(0)
	require.NoError(t, err)
	assert.Equal(t, wantI16, gotI16)

	gotI24, err := r.ReadChannelInt24(1)
	require.NoError(t, err)
	assert.Equal(t, wantI24, gotI24)

	gotF32, err := r.ReadChannelFloat32(2)
	require.NoError(t, err)
	assert.Equal(t, wantF32, gotF32)

	gotF64, err := r.ReadChannelFloat64(3)
	require.NoError(t, err)
	assert.Equal(t, wantF64, gotF64)

	gotI64, err := r.ReadChannelInt64(4)
	require.NoError(t, err)
	assert.Equal(t, wantI64, gotI64)

	gotEvents, err := r.ReadChannelEvents(5)
	require.NoError(t, err)
	assert.Equal(t, wantEvents, gotEvents)
}

func TestDataTypeInt24CompressionRoundtrip(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "i24.edb")

	// Smooth ramp: should delta-compress well
	samples := make([]int32, 512)
	for i := range samples {
		samples[i] = int32(i * 100)
	}

	w, err := NewWriter(path, domain.DefaultWindowDurationMs)
	require.NoError(t, err)
	require.NoError(t, w.WriteChannelDirectory([]domain.ChannelDef{
		{ChannelID: 0, Label: "I24", DataType: domain.DataTypeADC_RAW_INT24, SampleRate: 512},
	}))
	require.NoError(t, w.WriteBlock(0, []domain.ColumnChunk{
		{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT24, Samples24: samples},
	}))
	require.NoError(t, w.Close())

	r, err := NewReader(path)
	require.NoError(t, err)
	defer r.Close()

	got, err := r.ReadChannelInt24(0)
	require.NoError(t, err)
	assert.Equal(t, samples, got)

	window, err := r.ReadChannelInt24ByIndex(0, 100, 120)
	require.NoError(t, err)
	require.Len(t, window, 20)
	assert.Equal(t, samples[100:120], window)
}

func TestDataTypeInt24FrameBitPackCandidate(t *testing.T) {
	t.Parallel()
	samples := make([]int32, 100)
	x := uint32(1)
	for i := range samples {
		x = x*1664525 + 1013904223
		samples[i] = 100000 + int32((x>>16)&15)
	}

	payload, algo, n, rawSize, err := encodeChunkPayload(domain.ColumnChunk{
		ChannelID: 0,
		DataType:  domain.DataTypeADC_RAW_INT24,
		Samples24: samples,
	}, eegcodec.BlockCodecBalanced, 250, domain.DefaultSegmentDurationSec, "uV", eegcodec.LossyCodecNone, eegcodec.LossyParams{})

	require.NoError(t, err)
	// Balanced may select cheaper Delta despite a smaller FrameBitPack result.
	// Keep validating both adaptive savings and the explicit FrameBitPack path.
	assert.True(t, eegcodec.Supports(wire.DataTypeADC_RAW_INT24, algo))
	assert.Less(t, len(payload), len(samples)*3/2)
	assert.Equal(t, uint32(len(samples)), n)
	assert.Equal(t, uint32(len(samples)*3), rawSize)

	chunk, err := decodeChunkPayload(ChunkHeader{
		ChannelID:        0,
		DataType:         domain.DataTypeADC_RAW_INT24,
		CompressAlgo:     uint8(algo),
		NumSamples:       n,
		CompressedSize:   uint32(len(payload)),
		UncompressedSize: rawSize,
	}, payload, 10, 20)
	require.NoError(t, err)
	assert.Equal(t, samples[10:20], chunk.Samples24)
	framePayload, frameAlgo, err := eegcodec.EncodeInt32SamplesPreferred(samples, wire.AlgoFrameBitPack, 250, 1)
	require.NoError(t, err)
	frameChunk, err := decodeChunkPayload(ChunkHeader{DataType: domain.DataTypeADC_RAW_INT24, CompressAlgo: uint8(frameAlgo), NumSamples: n}, framePayload, 10, 20)
	require.NoError(t, err)
	assert.Equal(t, samples[10:20], frameChunk.Samples24)
}

func TestDecodeChunkPayloadLPCRiceRanges(t *testing.T) {
	int16Samples := make([]int16, 1200)
	int24Samples := make([]int32, 1200)
	for i := range int16Samples {
		int16Samples[i] = int16(i/5 + i%11 - 5)
		int24Samples[i] = int32(int16Samples[i]) * 64
	}

	payload16, algo16, err := eegcodec.EncodeInt16SamplesPreferred(int16Samples, wire.AlgoLPCRice, 256, domain.DefaultSegmentDurationSec)
	require.NoError(t, err)
	chunk16, err := decodeChunkPayload(ChunkHeader{DataType: domain.DataTypeADC_RAW_INT16, CompressAlgo: uint8(algo16), NumSamples: uint32(len(int16Samples))}, payload16, 500, 550)
	require.NoError(t, err)
	assert.Equal(t, int16Samples[500:550], chunk16.Samples)

	payload24, algo24, err := eegcodec.EncodeInt32SamplesPreferred(int24Samples, wire.AlgoLPCRice, 256, domain.DefaultSegmentDurationSec)
	require.NoError(t, err)
	chunk24, err := decodeChunkPayload(ChunkHeader{DataType: domain.DataTypeADC_RAW_INT24, CompressAlgo: uint8(algo24), NumSamples: uint32(len(int24Samples))}, payload24, 500, 550)
	require.NoError(t, err)
	assert.Equal(t, int24Samples[500:550], chunk24.Samples24)
}

func TestDataTypeUnsupportedWrite(t *testing.T) {
	t.Parallel()
	w, err := NewWriter(filepath.Join(t.TempDir(), "bad.edb"), domain.DefaultWindowDurationMs)
	require.NoError(t, err)
	defer w.file.Close()
	require.NoError(t, w.WriteChannelDirectory([]domain.ChannelDef{
		{ChannelID: 0, Label: "X", DataType: 0x99, SampleRate: 1},
	}))
	err = w.WriteBlock(0, []domain.ColumnChunk{
		{ChannelID: 0, DataType: 0x99, Samples: []int16{1}},
	})
	require.Error(t, err)
}
