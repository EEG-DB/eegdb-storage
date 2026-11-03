package sstable

import (
	"testing"

	"github.com/eegdb/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBloomFilterNoFalseNegative(t *testing.T) {
	bf := NewBloomFilter(1000, 0.01)
	for i := uint64(0); i < 500; i++ {
		bf.Add(bloomChannelKey(0, i*512))
	}
	for i := uint64(0); i < 500; i++ {
		assert.True(t, bf.MaybeContains(bloomChannelKey(0, i*512)),
			"Bloom filter must not have false negatives")
	}
}

func TestBloomFilterSerializeRoundTrip(t *testing.T) {
	bf := NewBloomFilter(64, 0.01)
	bf.Add(bloomChannelKey(3, 1024))
	data := bf.Serialize()
	got, err := DeserializeBloom(data)
	require.NoError(t, err)
	assert.True(t, got.MaybeContains(bloomChannelKey(3, 1024)))
}

func TestReaderBloomSkipAbsentChannel(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/bloom.edb"
	channels := []domain.ChannelDef{
		{ChannelID: 0, Label: "F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512},
		{ChannelID: 1, Label: "F4", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512},
	}
	w, err := NewWriter(path, 1000)
	require.NoError(t, err)
	require.NoError(t, w.WriteChannelDirectory(channels))
	require.NoError(t, w.WriteBlock(0, []domain.ColumnChunk{
		{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, StartIndex: 0, Samples: []int16{1, 2, 3}},
	}))
	require.NoError(t, w.Close())

	r, err := NewReader(path)
	require.NoError(t, err)
	defer r.Close()

	assert.True(t, r.MaybeHasChannelData(0, 0, 10))
	assert.False(t, r.MaybeHasChannelData(1, 0, 10))

	got, err := r.ReadChannelByIndex(0, 0, 10)
	require.NoError(t, err)
	assert.Equal(t, []int16{1, 2, 3}, got)
}
