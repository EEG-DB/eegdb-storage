package meta

import (
	"context"
	"testing"
	"time"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/storage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPublishSSTableAdvancesStorageWithoutReplacingCatalog(t *testing.T) {
	store, err := NewStore(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })

	study := &domain.Study{
		StudyID: "publish",
		Name:    "original",
		Events:  []domain.Event{{Code: "existing", Onset: 1}},
	}
	require.NoError(t, store.Create(context.Background(), study))

	ref := domain.SSTableRef{
		FilePath:         "/data/published.edb",
		IndexRange:       domain.IndexRange{Start: 10, End: 20},
		NumBlocks:        2,
		MaxWriteSequence: 42,
	}
	require.NoError(t, store.PublishSSTable(context.Background(), study.StudyID, ref, 20, 20))

	got, err := store.Get(context.Background(), study.StudyID)
	require.NoError(t, err)
	assert.Equal(t, "original", got.Name)
	require.Len(t, got.Events, 1)
	require.Len(t, got.SSTableFiles, 1)
	assert.Equal(t, uint64(20), got.EndIndex)
	assert.Equal(t, int64(20), got.NumSamples)
	assert.Equal(t, uint64(42), got.SSTableFiles[0].MaxWriteSequence)
}

func TestCommitCompactionRollsBackAllMetadataOnInvalidInput(t *testing.T) {
	store, err := NewStore(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })

	study := &storage.StudyRecord{Study: &domain.Study{
		StudyID: "compact",
	}, SSTableFiles: []domain.SSTableRef{{
		FilePath: "/data/input.edb",
	}},
	}
	require.NoError(t, store.CreateRecord(context.Background(), study))

	err = store.CommitCompaction(
		context.Background(),
		study.StudyID,
		domain.SSTableRef{FilePath: "/data/output.edb"},
		[]string{"/data/missing.edb"},
		time.Now(),
	)
	require.Error(t, err)

	got, getErr := store.Get(context.Background(), study.StudyID)
	require.NoError(t, getErr)
	require.Len(t, got.SSTableFiles, 1)
	assert.Equal(t, "/data/input.edb", got.SSTableFiles[0].FilePath)
	assert.False(t, got.SSTableFiles[0].Tombstone)
	count, countErr := store.PendingGCCount(context.Background())
	require.NoError(t, countErr)
	assert.Zero(t, count)
}

func TestCommitCompactionFilesPublishesAllOutputsAtomically(t *testing.T) {
	store, err := NewStore(t.TempDir())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	study := &storage.StudyRecord{Study: &domain.Study{StudyID: "split-compact"}, SSTableFiles: []domain.SSTableRef{
		{FilePath: "/data/in-a.edb"}, {FilePath: "/data/in-b.edb"},
	}}
	require.NoError(t, store.CreateRecord(context.Background(), study))
	outputs := []domain.SSTableRef{
		{FilePath: "/data/out-a.edb", Level: 1, IndexRange: domain.IndexRange{Start: 0, End: 100}},
		{FilePath: "/data/out-b.edb", Level: 1, IndexRange: domain.IndexRange{Start: 100, End: 200}},
	}
	require.NoError(t, store.CommitCompactionFiles(context.Background(), study.StudyID, outputs, []string{"/data/in-a.edb", "/data/in-b.edb"}, time.Now()))

	got, err := store.Get(context.Background(), study.StudyID)
	require.NoError(t, err)
	var activeOutputs, retiredInputs int
	for _, ref := range got.SSTableFiles {
		if ref.Tombstone {
			retiredInputs++
		} else if ref.Level == 1 {
			activeOutputs++
		}
	}
	assert.Equal(t, 2, activeOutputs)
	assert.Equal(t, 2, retiredInputs)
}
