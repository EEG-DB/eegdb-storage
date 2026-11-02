package coldstorage

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLocalBackendRoundTrip(t *testing.T) {
	root := t.TempDir()
	b, err := NewLocalBackend(root)
	require.NoError(t, err)

	src := filepath.Join(t.TempDir(), "test.edb")
	require.NoError(t, os.WriteFile(src, []byte("sstable-bytes"), 0644))

	require.NoError(t, b.Upload(context.Background(), src, "study1/L2_file.edb"))

	dst := filepath.Join(t.TempDir(), "downloaded.edb")
	require.NoError(t, b.Download(context.Background(), "study1/L2_file.edb", dst))
	data, err := os.ReadFile(dst)
	require.NoError(t, err)
	assert.Equal(t, []byte("sstable-bytes"), data)

	require.NoError(t, b.Delete(context.Background(), "study1/L2_file.edb"))
	_, err = os.Stat(filepath.Join(root, "study1", "L2_file.edb"))
	assert.True(t, os.IsNotExist(err))
}

func TestLocalBackendRejectsEscapingKeys(t *testing.T) {
	root := t.TempDir()
	b, err := NewLocalBackend(root)
	require.NoError(t, err)

	src := filepath.Join(t.TempDir(), "test.edb")
	require.NoError(t, os.WriteFile(src, []byte("sstable-bytes"), 0644))

	assert.Error(t, b.Upload(context.Background(), src, "../outside.edb"))
	assert.Error(t, b.Download(context.Background(), "../outside.edb", filepath.Join(t.TempDir(), "out.edb")))
	assert.Error(t, b.Delete(context.Background(), "../outside.edb"))
}

func TestLocalBackendHonorsCanceledContext(t *testing.T) {
	dir := t.TempDir()
	b, err := NewLocalBackend(filepath.Join(dir, "cold"))
	require.NoError(t, err)
	src := filepath.Join(dir, "source.edb")
	require.NoError(t, os.WriteFile(src, []byte("payload"), 0600))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	require.ErrorIs(t, b.Upload(ctx, src, "study/file.edb"), context.Canceled)
}
