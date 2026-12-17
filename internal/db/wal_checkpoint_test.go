package db

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestWALCheckpointRecovery(t *testing.T) {
	for _, mode := range []string{"truncated", "missing", "stale"} {
		t.Run(mode, func(t *testing.T) {
			ctx := context.Background()
			dir := t.TempDir()
			opts := Options{DataDir: dir}
			d, err := Open(opts)
			require.NoError(t, err)
			id := createWALStudy(t, d, "study").StudyID
			_, err = d.WriteContinuousBatch(ctx, id, 0, 0, domain.SampleBatch{DataType: 1, Int16: []int16{7, 8, 9}})
			require.NoError(t, err)
			require.NoError(t, d.Close())
			path := filepath.Join(dir, "wal", id, "checkpoint")
			switch mode {
			case "truncated":
				require.NoError(t, os.Truncate(path, 0))
				_, err = Open(opts)
				require.ErrorContains(t, err, "invalid WAL checkpoint")
				return
			case "missing":
				require.NoError(t, os.Remove(path))
			case "stale":
				require.NoError(t, os.WriteFile(path, make([]byte, 8), 0644))
			}
			d, err = Open(opts)
			require.NoError(t, err)
			defer d.Close()
			require.NoError(t, d.WriteSample(ctx, id, 0, 0, 99))
			before, err := d.QueryChannel(ctx, id, 0)
			require.NoError(t, err)
			require.NoError(t, d.FlushMemTable(ctx, id))
			after, err := d.QueryChannel(ctx, id, 0)
			require.NoError(t, err)
			require.Equal(t, []int16{99, 8, 9}, before)
			require.Equal(t, before, after)
		})
	}
}
