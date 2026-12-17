package meta

import (
	"context"
	"testing"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func createIndexedStudy(t *testing.T, store *Store, id string, attrs domain.StudyAttrs) {
	t.Helper()
	study := makeTestStudy(id)
	study.Attributes = attrs
	require.NoError(t, store.Create(context.Background(), study))
}

func TestStoreFindStudiesUsesPersistedAttributes(t *testing.T) {
	store := openTestStore(t)
	createIndexedStudy(t, store, "s1", domain.StudyAttrs{Lab: "PKU", Paradigm: "oddball"})
	createIndexedStudy(t, store, "s2", domain.StudyAttrs{Lab: "PKU", Paradigm: "resting"})
	createIndexedStudy(t, store, "s3", domain.StudyAttrs{Lab: "THU", Paradigm: "oddball"})

	results, err := store.FindStudies(context.Background(), map[string]string{
		"lab":      "PKU",
		"paradigm": "oddball",
	})
	require.NoError(t, err)
	assert.Equal(t, []string{"s1"}, results)

	results, err = store.FindStudiesByAttr(context.Background(), "lab", "MIT")
	require.NoError(t, err)
	assert.Nil(t, results)
}

func TestStoreFindStudiesTracksCatalogUpdatesAndDeletes(t *testing.T) {
	store := openTestStore(t)
	createIndexedStudy(t, store, "s1", domain.StudyAttrs{Lab: "PKU"})

	study, err := store.Get(context.Background(), "s1")
	require.NoError(t, err)
	study.Attributes.Lab = "THU"
	require.NoError(t, store.UpdateCatalog(context.Background(), study.Study))

	results, err := store.FindStudiesByAttr(context.Background(), "lab", "PKU")
	require.NoError(t, err)
	assert.Nil(t, results)
	results, err = store.FindStudiesByAttr(context.Background(), "lab", "THU")
	require.NoError(t, err)
	assert.Equal(t, []string{"s1"}, results)

	require.NoError(t, store.Delete(context.Background(), "s1"))
	results, err = store.FindStudiesByAttr(context.Background(), "lab", "THU")
	require.NoError(t, err)
	assert.Nil(t, results)
}

func TestStoreIndexStats(t *testing.T) {
	store := openTestStore(t)
	createIndexedStudy(t, store, "s1", domain.StudyAttrs{Lab: "PKU", Paradigm: "oddball"})
	createIndexedStudy(t, store, "s2", domain.StudyAttrs{Lab: "PKU", Condition: "baseline"})

	stats, err := store.IndexStats(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 2, stats.NumStudies)
	assert.Equal(t, 3, stats.NumPostings)
}

func TestValidateAttrKey(t *testing.T) {
	assert.NoError(t, ValidateAttrKey("lab"))
	assert.Error(t, ValidateAttrKey(""))
	assert.Error(t, ValidateAttrKey("key=value"))
}
