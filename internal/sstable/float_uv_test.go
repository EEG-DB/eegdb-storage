package sstable

import (
	"path/filepath"
	"testing"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFloat32UVQuantizeRoundTrip(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "uv.edb")

	samples := make([]float32, 1000)
	for i := range samples {
		samples[i] = float32(float64(i%200-100) * 0.1e-6) // Volts, 0.1µV steps
	}

	params := eegcodec.LossyParams{UVPrecision: 0.1}
	w, err := NewWriterWithCodecLossyParams(path, 10000, eegcodec.BlockCodecBalanced, eegcodec.LossyCodecUV, params)
	require.NoError(t, err)
	require.NoError(t, w.WriteChannelDirectory([]domain.ChannelDef{
		{ChannelID: 0, Label: "Fp1", DataType: domain.DataTypeFLOAT32, SampleRate: 1000, Unit: "V"},
	}))
	require.NoError(t, w.WriteBlock(0, []domain.ColumnChunk{
		{ChannelID: 0, DataType: domain.DataTypeFLOAT32, Float32: samples, StartIndex: 0},
	}))
	require.NoError(t, w.Close())

	r, err := NewReader(path)
	require.NoError(t, err)
	defer r.Close()

	got, err := r.ReadChannelFloat32(0)
	require.NoError(t, err)
	require.Len(t, got, len(samples))
	step := 0.1e-6
	for i := range samples {
		assert.InDelta(t, float64(samples[i]), float64(got[i]), step/2+1e-15, "i=%d", i)
	}
}
