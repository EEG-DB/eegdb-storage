package engine

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWALRemoveStudy(t *testing.T) {
	tmpDir := t.TempDir()
	walDir := filepath.Join(tmpDir, "wal")
	wal, err := NewWAL(walDir)
	require.NoError(t, err)
	defer wal.Close()

	studyID := "study-rm"
	require.NoError(t, wal.Write(studyID, 0, 1, 10))
	require.NoError(t, wal.Sync(studyID))

	studyDir := filepath.Join(walDir, studyID)
	_, err = os.Stat(studyDir)
	require.NoError(t, err)

	require.NoError(t, wal.RemoveStudy(studyID))

	_, err = os.Stat(studyDir)
	assert.True(t, os.IsNotExist(err))

	records, err := wal.Recover(studyID)
	require.NoError(t, err)
	assert.Empty(t, records)
}
