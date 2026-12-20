package bench_test

import (
	"context"
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/EEG-DB/eegdb-codec/pkg/codec"
	fixture "github.com/EEG-DB/eegdb-storage/internal/testfixture/edf"
	"github.com/stretchr/testify/require"
)

func TestImportEDFCanceledBeforePublicationRemovesOutput(t *testing.T) {
	dataDir := t.TempDir()
	di := newDirectImport(t, dataDir, codec.BlockCodecBalanced, 10000, true, false)
	defer di.catalog.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	// Cancellation after reading the only record cannot be resumed.
	late := &cancelOnErrCheckContext{Context: ctx, cancel: cancel, cancelAt: 4}
	path, err := fixture.CreateEDFFileForTest(t.TempDir(), 1, 1, 64)
	require.NoError(t, err)
	_, err = di.run(late, path)
	require.ErrorIs(t, err, context.Canceled)
	files, err := os.ReadDir(filepath.Join(dataDir, "sstables"))
	require.NoError(t, err)
	require.Empty(t, files)
	require.FileExists(t, path)
}

func TestImportEDFUnicodeSourceMetadata(t *testing.T) {
	original, err := fixture.CreateEDFFileForTest(t.TempDir(), 2, 13, 64)
	require.NoError(t, err)
	src, err := os.ReadFile(original)
	require.NoError(t, err)
	dataDir := t.TempDir()
	di := newDirectImport(t, dataDir, codec.BlockCodecBalanced, 10000, true, false)
	defer di.catalog.Close()
	dir := filepath.Join(t.TempDir(), "真实脑电")
	require.NoError(t, os.Mkdir(dir, 0700))
	for _, name := range []string{"记录.edf", "记录🧠.edf"} {
		path := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(path, src, 0600))
		study, err := di.run(t.Context(), path)
		require.NoError(t, err)
		require.Equal(t, name, study.SourceFile.OriginalName)
		require.Equal(t, fmt.Sprintf("%x", sha256.Sum256(src)), study.SourceFile.SHA256)
		after, err := os.ReadFile(path)
		require.NoError(t, err)
		require.Equal(t, src, after)
	}
}

type cancelOnErrCheckContext struct {
	context.Context
	cancel   context.CancelFunc
	checks   int
	cancelAt int
}

func (c *cancelOnErrCheckContext) Err() error {
	c.checks++
	if c.checks == c.cancelAt {
		c.cancel()
	}
	return c.Context.Err()
}
