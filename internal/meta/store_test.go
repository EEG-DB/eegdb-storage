package meta

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStoreHonorsCanceledContext(t *testing.T) {
	store := openTestStore(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := store.Get(ctx, "study")

	require.Error(t, err)
	assert.True(t, errors.Is(err, context.Canceled), err)
}

func makeTestStudy(id string) *domain.Study {
	return &domain.Study{
		StudyID:   id,
		Name:      id,
		CreatedAt: time.Now().UTC(),
		Attributes: domain.StudyAttrs{
			Lab:      "test_lab",
			Paradigm: "oddball",
		},
		Channels: []domain.ChannelDef{
			{ChannelID: 0, Label: "EEG_F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512},
		},
	}
}

func newStoreForTest(t *testing.T, dir string) *Store {
	t.Helper()
	store, err := NewStore(dir)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	return store
}

func TestStoreCreateAndGet(t *testing.T) {
	dir := t.TempDir()
	store := newStoreForTest(t, dir)

	study := makeTestStudy("study_001")
	err := store.Create(context.Background(), study)
	require.NoError(t, err)

	got, err := store.Get(context.Background(), "study_001")
	require.NoError(t, err)
	assert.Equal(t, "study_001", got.StudyID)
	assert.Equal(t, "test_lab", got.Attributes.Lab)
	assert.Len(t, got.Channels, 1)
}

func TestStoreCreateDuplicate(t *testing.T) {
	dir := t.TempDir()
	store := newStoreForTest(t, dir)

	study := makeTestStudy("dup_study")
	store.Create(context.Background(), study)
	err := store.Create(context.Background(), study)
	assert.Error(t, err)
}

func TestStoreCreateEmptyID(t *testing.T) {
	dir := t.TempDir()
	store := newStoreForTest(t, dir)

	err := store.Create(context.Background(), &domain.Study{})
	assert.Error(t, err)
}

func TestStoreGetNotFound(t *testing.T) {
	dir := t.TempDir()
	store := newStoreForTest(t, dir)

	_, err := store.Get(context.Background(), "nonexistent")
	assert.Error(t, err)
}

func TestStoreUpdate(t *testing.T) {
	dir := t.TempDir()
	store := newStoreForTest(t, dir)

	study := makeTestStudy("study_upd")
	store.Create(context.Background(), study)

	study.Attributes.Paradigm = "resting"
	err := store.Update(context.Background(), study)
	require.NoError(t, err)

	got, _ := store.Get(context.Background(), "study_upd")
	assert.Equal(t, "resting", got.Attributes.Paradigm)
}

func TestStoreUpdateNotFound(t *testing.T) {
	dir := t.TempDir()
	store := newStoreForTest(t, dir)

	err := store.Update(context.Background(), &domain.Study{StudyID: "ghost"})
	assert.Error(t, err)
}

func TestStoreDelete(t *testing.T) {
	dir := t.TempDir()
	store := newStoreForTest(t, dir)

	store.Create(context.Background(), makeTestStudy("study_del"))
	err := store.Delete(context.Background(), "study_del")
	require.NoError(t, err)

	_, err = store.Get(context.Background(), "study_del")
	assert.Error(t, err)
	count, err := store.Count(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 0, count)
}

func TestStoreList(t *testing.T) {
	dir := t.TempDir()
	store := newStoreForTest(t, dir)

	store.Create(context.Background(), makeTestStudy("s1"))
	store.Create(context.Background(), makeTestStudy("s2"))
	store.Create(context.Background(), makeTestStudy("s3"))

	ids, err := store.List(context.Background())
	require.NoError(t, err)
	assert.Len(t, ids, 3)
}

func TestStoreCount(t *testing.T) {
	dir := t.TempDir()
	store := newStoreForTest(t, dir)

	count, err := store.Count(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 0, count)
	store.Create(context.Background(), makeTestStudy("s1"))
	count, err = store.Count(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 1, count)
	store.Create(context.Background(), makeTestStudy("s2"))
	count, err = store.Count(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 2, count)
}

func TestStoreCatalogQueriesReturnErrorsAfterClose(t *testing.T) {
	store := newStoreForTest(t, t.TempDir())
	require.NoError(t, store.Close())

	_, err := store.List(context.Background())
	require.Error(t, err)
	_, err = store.GetAll(context.Background())
	require.Error(t, err)
	_, err = store.Count(context.Background())
	require.Error(t, err)
}

func TestStoreAddSSTableRef(t *testing.T) {
	dir := t.TempDir()
	store := newStoreForTest(t, dir)

	store.Create(context.Background(), makeTestStudy("study_sst"))

	ref := domain.SSTableRef{
		FilePath:  "/data/test.edb",
		NumBlocks: 10,
	}
	err := store.AddSSTableRef(context.Background(), "study_sst", ref)
	require.NoError(t, err)

	got, _ := store.Get(context.Background(), "study_sst")
	assert.Len(t, got.SSTableFiles, 1)
	assert.Equal(t, "/data/test.edb", got.SSTableFiles[0].FilePath)
	assert.Equal(t, 10, got.SSTableFiles[0].NumBlocks)
}

func TestStorePersistence(t *testing.T) {
	dir := t.TempDir()

	// Create and populate
	store := newStoreForTest(t, dir)
	store.Create(context.Background(), makeTestStudy("persist_001"))
	store.Create(context.Background(), makeTestStudy("persist_002"))
	require.NoError(t, store.Close())

	// Reopen should load from disk.
	store2 := newStoreForTest(t, dir)
	count, err := store2.Count(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 2, count)

	got, err := store2.Get(context.Background(), "persist_001")
	require.NoError(t, err)
	assert.Equal(t, "test_lab", got.Attributes.Lab)
}

func TestStoreGetReturnsCopy(t *testing.T) {
	dir := t.TempDir()
	store := newStoreForTest(t, dir)

	store.Create(context.Background(), makeTestStudy("study_copy"))
	got, _ := store.Get(context.Background(), "study_copy")

	got.Name = "mutated"

	original, _ := store.Get(context.Background(), "study_copy")
	assert.NotEqual(t, "mutated", original.Name, "Get should return a copy")
}
