package db

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestImportEDFCanceledBeforePublicationRemovesOutput(t *testing.T) {
	db := openTestDB(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	// Cancellation after reading the only record cannot be resumed.
	late := &cancelOnErrCheckContext{Context: ctx, cancel: cancel, cancelAt: 4}
	path := createEDFFile(t, 1, 1, 64)
	_, err := db.Imports().ImportEDF(late, path, domain.StudyAttrs{})
	require.ErrorIs(t, err, context.Canceled)
	files, err := os.ReadDir(filepath.Join(db.dataDir, "sstables"))
	require.NoError(t, err)
	require.Empty(t, files)
	require.FileExists(t, path)
}

func TestImportEDFUnicodeSourceMetadata(t *testing.T) {
	original := createEDFFile(t, 2, 13, 64)
	src, err := os.ReadFile(original)
	require.NoError(t, err)
	db := openTestDB(t)
	dir := filepath.Join(t.TempDir(), "真实脑电")
	require.NoError(t, os.Mkdir(dir, 0700))
	for _, name := range []string{"记录.edf", "记录🧠.edf"} {
		path := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(path, src, 0600))
		study, err := db.Imports().ImportEDF(t.Context(), path, domain.StudyAttrs{})
		require.NoError(t, err)
		require.Equal(t, name, study.SourceFile.OriginalName)
		require.Equal(t, fmt.Sprintf("%x", sha256.Sum256(src)), study.SourceFile.SHA256)
		samples, err := db.QueryChannelByIndex(t.Context(), study.StudyID, 0, 0, 13*64)
		require.NoError(t, err)
		require.Len(t, samples, 13*64)
		after, err := os.ReadFile(path)
		require.NoError(t, err)
		require.Equal(t, src, after)
	}

	// Uploaders can provide a previously computed digest. Keep it verbatim.
	source := &domain.SourceFileMetadata{SHA256: strings.Repeat("a", 64)}
	study, err := db.Imports().ImportEDFWithSource(t.Context(), original, domain.StudyAttrs{}, source)
	require.NoError(t, err)
	require.Equal(t, source.SHA256, study.SourceFile.SHA256)
	require.Empty(t, source.OriginalName)
}
