package sstable

import (
	"path/filepath"
	"testing"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMarkTombstoneRejectsReader(t *testing.T) {
	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "tomb.edb")

	channels := []domain.ChannelDef{
		{ChannelID: 0, Label: "EEG", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 256},
	}
	writer, err := NewWriter(path, 1000)
	require.NoError(t, err)
	require.NoError(t, writer.WriteChannelDirectory(channels))
	require.NoError(t, writer.WriteBlock(0, []domain.ColumnChunk{
		{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, Samples: []int16{1, 2, 3}},
	}))
	require.NoError(t, writer.Close())

	ok, err := IsTombstone(path)
	require.NoError(t, err)
	assert.False(t, ok)

	require.NoError(t, MarkTombstone(path))

	ok, err = IsTombstone(path)
	require.NoError(t, err)
	assert.True(t, ok)

	_, err = NewReader(path)
	assert.Error(t, err)
	assert.Contains(t, err.Error(), "tombstoned")

	require.NoError(t, MarkTombstone(path)) // idempotent
}
