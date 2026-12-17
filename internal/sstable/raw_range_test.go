package sstable

import (
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestRawPCMRange(t *testing.T) {
	for _, dt := range []uint8{domain.DataTypeADC_RAW_INT16, domain.DataTypeADC_RAW_INT24} {
		size := 2
		if dt == domain.DataTypeADC_RAW_INT24 {
			size = 3
		}
		h := ChunkHeader{DataType: dt, NumSamples: 30720}
		data := make([]byte, 30720*size)
		data[15001*size-1] = 128
		v, err := decodeChunkPayload(h, data, 15000, 15256)
		require.NoError(t, err)
		if size == 2 {
			require.Len(t, v.Samples, 256)
			require.Equal(t, int16(-32768), v.Samples[0])
			require.Equal(t, 256, cap(v.Samples))
		} else {
			require.Len(t, v.Samples24, 256)
			require.Equal(t, int32(-8388608), v.Samples24[0])
			require.Equal(t, 256, cap(v.Samples24))
		}
		_, err = decodeChunkPayload(h, data[:len(data)-1], 15000, 15256)
		require.Error(t, err)
	}
}
