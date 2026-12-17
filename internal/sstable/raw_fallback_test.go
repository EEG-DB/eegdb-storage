package sstable

import (
	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestFixedLosslessNeverExpandsSignalChunks(t *testing.T) {
	for _, mode := range []eegcodec.BlockCodec{eegcodec.BlockCodecLZ4, eegcodec.BlockCodecZstd} {
		for _, chunk := range []domain.ColumnChunk{
			{DataType: domain.DataTypeADC_RAW_INT16, Samples: []int16{-32768, 32767}},
			{DataType: domain.DataTypeADC_RAW_INT24, Samples24: []int32{-8388608, 8388607}},
			{DataType: domain.DataTypeFLOAT32, Float32: []float32{-12.34}},
			{DataType: domain.DataTypeFLOAT64, Float64: []float64{1.234}},
			{DataType: domain.DataTypeINT64, Int64: []int64{-987654321}},
		} {
			data, algo, n, size, err := encodeChunkPayload(chunk, mode, 256, 1, "", eegcodec.LossyCodecNone, eegcodec.LossyParams{})
			require.NoError(t, err)
			require.LessOrEqual(t, len(data), int(size))
			if len(data) == int(size) {
				require.Equal(t, wire.AlgoNone, algo)
			}
			got, err := decodeChunkPayload(ChunkHeader{DataType: chunk.DataType, NumSamples: n, CompressAlgo: uint8(algo)}, data, 0, int(n))
			require.NoError(t, err)
			require.Equal(t, chunk, got)
		}
	}
}
