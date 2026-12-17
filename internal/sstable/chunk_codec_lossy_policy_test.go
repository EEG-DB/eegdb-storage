package sstable

import (
	"testing"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestUVLossyRejectsIntegerChunks(t *testing.T) {
	_, _, _, _, err := encodeChunkPayload(domain.ColumnChunk{
		ChannelID: 3, DataType: domain.DataTypeADC_RAW_INT16, Samples: []int16{1, 2, 3},
	}, eegcodec.BlockCodecBalanced, 256, domain.DefaultSegmentDurationSec, "uV", eegcodec.LossyCodecUV, eegcodec.DefaultLossyParams())
	require.ErrorContains(t, err, "requires FLOAT")
}

func TestUVLossyFloat64RoundTrip(t *testing.T) {
	samples := []float64{-1.234, 0, 2.718, 9.999}
	payload, algo, count, _, err := encodeChunkPayload(domain.ColumnChunk{
		ChannelID: 4, DataType: domain.DataTypeFLOAT64, Float64: samples,
	}, eegcodec.BlockCodecBalanced, 1000, domain.DefaultSegmentDurationSec, "uV", eegcodec.LossyCodecUV, eegcodec.LossyParams{UVPrecision: 0.01})
	require.NoError(t, err)
	decoded, err := decodeChunkPayload(ChunkHeader{ChannelID: 4, DataType: domain.DataTypeFLOAT64, CompressAlgo: uint8(algo), NumSamples: count}, payload, 0, len(samples))
	require.NoError(t, err)
	for i := range samples {
		require.InDelta(t, samples[i], decoded.Float64[i], 0.0051)
	}
}
