package db

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDatabaseCloseIsIdempotent(t *testing.T) {
	database, err := openWithoutFlushOnClose(Options{DataDir: t.TempDir()})
	require.NoError(t, err)
	require.NoError(t, database.Close())
	require.NoError(t, database.Close())
}

func openWithoutFlushOnClose(opts Options) (*Database, error) {
	database, err := Open(opts)
	if err == nil {
		database.skipFlushOnClose = true
	}
	return database, err
}

func TestOpenReleasesResourcesAfterLateInitializationFailure(t *testing.T) {
	if _, err := os.Stat("/proc/self/fd"); err != nil {
		t.Skip("/proc/self/fd is unavailable")
	}
	dataDir := t.TempDir()
	_, err := Open(Options{
		DataDir: dataDir,
		ColdStorage: ColdStorageOptions{
			Enabled:  true,
			Provider: "invalid",
		},
	})
	require.Error(t, err)

	entries, err := os.ReadDir("/proc/self/fd")
	require.NoError(t, err)
	for _, entry := range entries {
		target, readErr := os.Readlink(filepath.Join("/proc/self/fd", entry.Name()))
		if readErr == nil {
			assert.False(t, strings.HasPrefix(target, dataDir), "leaked descriptor %s -> %s", entry.Name(), target)
		}
	}
}

func TestDatabasesMayUseIndependentBlockDurations(t *testing.T) {
	first, err := openWithoutFlushOnClose(Options{DataDir: t.TempDir(), MaxBlockDurationSec: 0.5})
	require.NoError(t, err)
	defer first.Close()
	second, err := openWithoutFlushOnClose(Options{DataDir: t.TempDir(), MaxBlockDurationSec: 2})
	require.NoError(t, err)
	defer second.Close()
	require.Equal(t, 0.5, first.opts.MaxBlockDurationSec)
	require.Equal(t, 2.0, second.opts.MaxBlockDurationSec)
}
