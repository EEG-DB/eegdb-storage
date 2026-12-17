package sstable

import (
	"path/filepath"
	"testing"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLossyWriterReaderRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lossy.edb")
	w, err := NewWriterWithCodecAndLossy(path, 1000, eegcodec.BlockCodecBalanced, eegcodec.LossyCodecDWT)
	require.NoError(t, err)

	channels := []domain.ChannelDef{{ChannelID: 0, Label: "EEG", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 250}}
	require.NoError(t, w.WriteChannelDirectory(channels))

	samples := make([]int16, 2500)
	for i := range samples {
		samples[i] = int16(i % 500)
	}
	require.NoError(t, w.WriteBlock(0, []domain.ColumnChunk{{
		ChannelID: 0,
		DataType:  domain.DataTypeADC_RAW_INT16,
		Samples:   samples,
	}}))
	require.NoError(t, w.Close())

	r, err := NewReader(path)
	require.NoError(t, err)
	defer r.Close()

	got, err := r.ReadChannelByIndex(0, 0, uint64(len(samples)))
	require.NoError(t, err)
	assert.Len(t, got, len(samples))
}
