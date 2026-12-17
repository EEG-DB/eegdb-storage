package meta

import (
	"context"
	"testing"
	"time"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestCatalogListProjectsActiveStudiesInOrder(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	newer := makeTestStudy("a")
	newer.CreatedAt = time.Now().UTC()
	newer.Attributes.Custom = map[string]string{"group": "new"}
	newer.AcquisitionMetadata = &domain.AcquisitionMetadata{Version: 1, Modalities: []string{"eeg"}}
	newer.SourceFile = &domain.SourceFileMetadata{OriginalName: "file.edf", Format: "edf", SizeBytes: 23, ImportedAt: newer.CreatedAt}
	newer.RecordStartTime = newer.CreatedAt
	newer.Channels = append(newer.Channels, domain.ChannelDef{ChannelID: 1, Label: "Cz", SampleRate: 128, DataType: domain.DataTypeADC_RAW_INT16})
	older := makeTestStudy("b")
	older.CreatedAt = newer.CreatedAt.Add(-time.Hour)
	for _, study := range []*domain.Study{newer, older, makeTestStudy("gone")} {
		require.NoError(t, store.Create(ctx, study))
	}
	_, err := store.db.ExecContext(ctx, "UPDATE studies SET deletion_state='pending' WHERE study_id='gone'")
	require.NoError(t, err)
	a, err := store.GetStudyMetadata(ctx, "a")
	require.NoError(t, err)
	b, err := store.GetStudyMetadata(ctx, "b")
	require.NoError(t, err)
	list, err := store.ListStudyMetadata(ctx, nil)
	require.NoError(t, err)
	require.Equal(t, []*domain.StudyMetadata{b, a}, list)
	filtered, err := store.ListStudyMetadata(ctx, map[string]string{"lab": "test_lab"})
	require.NoError(t, err)
	require.Equal(t, []*domain.StudyMetadata{a, b}, filtered)
	filtered, err = store.ListStudyMetadata(ctx, map[string]string{"acquisition_modality": "eeg", "group": "new"})
	require.NoError(t, err)
	require.Equal(t, []*domain.StudyMetadata{a}, filtered)
	_, err = store.db.ExecContext(ctx, "UPDATE study_acquisition SET metadata='[]' WHERE study_id='a'")
	require.NoError(t, err)
	list, err = store.ListStudyMetadata(ctx, nil)
	require.ErrorContains(t, err, "decode acquisition metadata")
	require.Nil(t, list)
}

func TestCatalogListAcrossPages(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	_, err := store.db.ExecContext(ctx, "WITH RECURSIVE page(n) AS (SELECT 1 UNION ALL SELECT n+1 FROM page WHERE n<=?) INSERT INTO studies(study_id,name,created_at,updated_at) SELECT printf('s%03d', n), 'name', '', '' FROM page", catalogPageSize)
	require.NoError(t, err)
	_, err = store.db.ExecContext(ctx, "INSERT INTO study_attrs(study_id,attr_key,attr_value) SELECT study_id,'lab',study_id FROM studies")
	require.NoError(t, err)
	list, err := store.ListStudyMetadata(ctx, nil)
	require.NoError(t, err)
	require.Len(t, list, catalogPageSize+1)
	for _, study := range list {
		require.Equal(t, study.StudyID, study.Attributes.Lab)
	}
}
