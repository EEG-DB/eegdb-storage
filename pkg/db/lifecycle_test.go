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
	database, err := Open(Options{
		DataDir:          t.TempDir(),
		SkipFlushOnClose: true,
	})
	require.NoError(t, err)
	require.NoError(t, database.Close())
	require.NoError(t, database.Close())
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

func TestDatabasesMayUseIndependentSegmentDurations(t *testing.T) {
	first, err := Open(Options{DataDir: t.TempDir(), SegmentDurationSec: 0.5, SkipFlushOnClose: true})
	require.NoError(t, err)
	defer first.Close()
	second, err := Open(Options{DataDir: t.TempDir(), SegmentDurationSec: 2, SkipFlushOnClose: true})
	require.NoError(t, err)
	defer second.Close()
	require.Equal(t, 0.5, first.opts.SegmentDurationSec)
	require.Equal(t, 2.0, second.opts.SegmentDurationSec)
}
