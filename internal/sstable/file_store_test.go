package sstable

import (
	"path/filepath"
	"testing"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestFileStoreLifecycle(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lifecycle.edb")
	files := FileStore{}

	state, err := files.State(path)
	require.NoError(t, err)
	require.Equal(t, FileMissing, state)

	writer, err := NewWriter(path, 1000)
	require.NoError(t, err)
	require.NoError(t, writer.WriteChannelDirectory([]domain.ChannelDef{{
		ChannelID:  0,
		Label:      "EEG",
		DataType:   domain.DataTypeADC_RAW_INT16,
		SampleRate: 256,
	}}))
	require.NoError(t, writer.Close())

	state, err = files.State(path)
	require.NoError(t, err)
	require.Equal(t, FileActive, state)
	exists, err := files.Exists(path)
	require.NoError(t, err)
	require.True(t, exists)
	size, err := files.Size(path)
	require.NoError(t, err)
	require.Positive(t, size)

	reader, err := files.Open(path)
	require.NoError(t, err)
	require.NoError(t, reader.Close())

	require.NoError(t, files.Retire(path))
	state, err = files.State(path)
	require.NoError(t, err)
	require.Equal(t, FileTombstoned, state)

	require.NoError(t, files.Remove(path))
	require.NoError(t, files.Remove(path))
	exists, err = files.Exists(path)
	require.NoError(t, err)
	require.False(t, exists)
	state, err = files.State(path)
	require.NoError(t, err)
	require.Equal(t, FileMissing, state)
}
