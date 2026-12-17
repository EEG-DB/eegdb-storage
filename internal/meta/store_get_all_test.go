package meta

import (
	"context"
	"testing"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/storage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func mustGetAll(t *testing.T, store *Store, ctx context.Context) []*storage.StudyRecord {
	t.Helper()
	studies, err := store.GetAll(ctx)
	require.NoError(t, err)
	return studies
}

func TestStoreGetAllEmpty(t *testing.T) {
	dir := t.TempDir()
	store := newStoreForTest(t, dir)

	all := mustGetAll(t, store, context.Background())
	assert.Empty(t, all)
}

func TestStoreGetAllMultiple(t *testing.T) {
	dir := t.TempDir()
	store := newStoreForTest(t, dir)

	store.Create(context.Background(), makeTestStudy("s1"))
	store.Create(context.Background(), makeTestStudy("s2"))
	store.Create(context.Background(), makeTestStudy("s3"))

	all := mustGetAll(t, store, context.Background())
	assert.Len(t, all, 3)

	// Verify all studies are present
	ids := make(map[string]bool)
	for _, s := range all {
		ids[s.StudyID] = true
	}
	assert.True(t, ids["s1"])
	assert.True(t, ids["s2"])
	assert.True(t, ids["s3"])
}

func TestStoreGetAllReturnsCopies(t *testing.T) {
	dir := t.TempDir()
	store := newStoreForTest(t, dir)

	store.Create(context.Background(), makeTestStudy("s1"))

	all := mustGetAll(t, store, context.Background())
	assert.Len(t, all, 1)

	// Mutate the returned study
	all[0].Name = "mutated"

	// Original should be unchanged
	original, _ := store.Get(context.Background(), "s1")
	assert.NotEqual(t, "mutated", original.Name)
}

func TestStoreGetAllWithSSTableRefs(t *testing.T) {
	dir := t.TempDir()
	store := newStoreForTest(t, dir)

	store.Create(context.Background(), makeTestStudy("s1"))
	store.Create(context.Background(), makeTestStudy("s2"))

	store.AddSSTableRef(context.Background(), "s1", domain.SSTableRef{
		FilePath:  "/data/s1.edb",
		NumBlocks: 5,
	})

	store.AddSSTableRef(context.Background(), "s2", domain.SSTableRef{
		FilePath:  "/data/s2.edb",
		NumBlocks: 10,
	})

	all := mustGetAll(t, store, context.Background())
	assert.Len(t, all, 2)

	for _, s := range all {
		if s.StudyID == "s1" {
			assert.Len(t, s.SSTableFiles, 1)
			assert.Equal(t, "/data/s1.edb", s.SSTableFiles[0].FilePath)
		} else if s.StudyID == "s2" {
			assert.Len(t, s.SSTableFiles, 1)
			assert.Equal(t, "/data/s2.edb", s.SSTableFiles[0].FilePath)
		}
	}
}

func TestStoreGetAllAfterDelete(t *testing.T) {
	dir := t.TempDir()
	store := newStoreForTest(t, dir)

	store.Create(context.Background(), makeTestStudy("s1"))
	store.Create(context.Background(), makeTestStudy("s2"))
	store.Create(context.Background(), makeTestStudy("s3"))

	store.Delete(context.Background(), "s2")

	all := mustGetAll(t, store, context.Background())
	assert.Len(t, all, 2)

	ids := make(map[string]bool)
	for _, s := range all {
		ids[s.StudyID] = true
	}
	assert.True(t, ids["s1"])
	assert.False(t, ids["s2"])
	assert.True(t, ids["s3"])
}

func TestStoreGetAllPersistence(t *testing.T) {
	dir := t.TempDir()

	// Create studies
	store1 := newStoreForTest(t, dir)
	store1.Create(context.Background(), makeTestStudy("persist1"))
	store1.Create(context.Background(), makeTestStudy("persist2"))
	require.NoError(t, store1.Close())

	// Reopen and verify GetAll works
	store2 := newStoreForTest(t, dir)

	all := mustGetAll(t, store2, context.Background())
	assert.Len(t, all, 2)
}
