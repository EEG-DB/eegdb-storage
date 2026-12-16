package sstable

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestWindowsMapLifetime(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mapped.edb")
	src := make([]byte, mmapThresholdBytes+1)
	src[0], src[len(src)-1] = 7, 11
	require.NoError(t, os.WriteFile(path, src, 0600))
	f, err := os.Open(path)
	require.NoError(t, err)
	data, err := mapFileReadOnly(f, int64(len(src)))
	require.NoError(t, f.Close())
	require.NoError(t, err)
	r := &Reader{data: data, useMmap: true}
	defer r.Close()
	require.Equal(t, src, r.data)
	// Windows refuses to truncate a file with a live mapped view.
	require.Error(t, os.Truncate(path, 0))
	require.NoError(t, r.Close())
	require.NoError(t, r.Close())
	require.Nil(t, r.data)
	require.NoError(t, os.Remove(path))
}

func TestWindowsMapReleasedAfterInvalidHeader(t *testing.T) {
	path := filepath.Join(t.TempDir(), "corrupt.edb")
	require.NoError(t, os.WriteFile(path, make([]byte, mmapThresholdBytes), 0600))
	_, err := NewReader(path)
	require.Error(t, err)
	require.NoError(t, os.Remove(path))
}
