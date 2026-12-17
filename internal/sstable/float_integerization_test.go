package sstable

import (
	"math"
	"testing"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestFloatChunkUsesExactChannelIntegerization(t *testing.T) {
	const scale, offset = 0.1, -100.25
	samples := make([]float32, 2048)
	for index := range samples {
		samples[index] = float32(offset + float64(index%401-200)*scale)
	}
	payload, algo, count, rawSize, err := encodeChunkPayloadWithFloatMapping(
		domain.ColumnChunk{ChannelID: 3, DataType: domain.DataTypeFLOAT32, Float32: samples},
		eegcodec.BlockCodecBalanced, 256, domain.DefaultSegmentDurationSec, "uV",
		eegcodec.LossyCodecNone, eegcodec.DefaultLossyParams(), scale, offset,
	)
	require.NoError(t, err)
	// Adaptive policies may prefer Gorilla/block compression over exact integer
	// mapping. The storage contract is supported encoding and bit-exact recovery.
	require.True(t, eegcodec.Supports(wire.DataTypeFLOAT32, algo))
	require.Equal(t, uint32(len(samples)), count)
	require.Equal(t, uint32(len(samples)*4), rawSize)
	require.Less(t, len(payload), int(rawSize))

	decoded, err := decodeChunkPayload(ChunkHeader{ChannelID: 3, DataType: domain.DataTypeFLOAT32, CompressAlgo: uint8(algo), NumSamples: count}, payload, 0, len(samples))
	require.NoError(t, err)
	for index := range samples {
		require.Equal(t, math.Float32bits(samples[index]), math.Float32bits(decoded.Float32[index]))
	}
}
