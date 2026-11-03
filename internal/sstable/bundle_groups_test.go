package sstable

import (
	"math"
	"path/filepath"
	"testing"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestWriterBuildsMultipleSamplingRateBundles(t *testing.T) {
	rates := []float64{1000, 1000, 250, 250}
	counts := []int{4000, 4000, 1000, 1000}
	channels := make([]domain.ChannelDef, 4)
	chunks := make([]domain.ColumnChunk, 4)
	for channel := range channels {
		channels[channel] = domain.ChannelDef{ChannelID: uint16(channel), DataType: domain.DataTypeADC_RAW_INT16, SampleRate: rates[channel]}
		samples := make([]int16, counts[channel])
		for i := range samples {
			samples[i] = int16(math.Round(1000*math.Sin(float64(i)*0.01)) + float64(channel%2))
		}
		chunks[channel] = domain.ColumnChunk{ChannelID: uint16(channel), DataType: domain.DataTypeADC_RAW_INT16, Samples: samples}
	}
	path := filepath.Join(t.TempDir(), "multi-rate.edb")
	writer, err := NewWriterWithCodec(path, 10000, eegcodec.BlockCodecBalanced)
	require.NoError(t, err)
	require.NoError(t, writer.WriteChannelDirectory(channels))
	require.NoError(t, writer.WriteBlock(0, chunks))
	require.NoError(t, writer.Close())
	reader, err := NewReader(path)
	require.NoError(t, err)
	defer reader.Close()
	for channel := range chunks {
		got, err := reader.ReadChannel(uint16(channel))
		require.NoError(t, err)
		require.Equal(t, chunks[channel].Samples, got)
	}
}
