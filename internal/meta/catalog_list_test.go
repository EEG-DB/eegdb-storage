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
	newer.Modalities = []string{"eeg"}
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

func TestChannelLocationRoundTrip(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	st := makeTestStudy("spatial")
	x := 0.0
	st.Channels[0].Location = &domain.ChannelLocation{CoordinateFrame: 4, Position: []*float64{nil, &x, nil}, Reference: []*float64{nil, nil, nil}}
	st.Channels[0].Bad = true
	st.FirstSample = 123
	st.Geometry = &domain.Geometry{Digitization: []domain.DigitizationPoint{{Position: []float64{0, 1, 0}}}}
	require.NoError(t, store.Create(ctx, st))
	got, err := store.GetStudyMetadata(ctx, st.StudyID)
	require.NoError(t, err)
	require.Equal(t, st.Channels[0].Location, got.Channels[0].Location)
	require.Equal(t, st.Geometry, got.Geometry)
	require.Equal(t, st.FirstSample, got.FirstSample)
	copy := st.Metadata()
	*copy.Channels[0].Location.Position[1] = 5
	require.Zero(t, x)
	st.Channels[0].Location.Position = []*float64{&x}
	require.Error(t, store.UpdateCatalog(ctx, st))
	st.Channels[0].Location = nil
	st.Geometry = nil
	st.FirstSample = 0
	st.Channels[0].Bad = false
	require.NoError(t, store.UpdateCatalog(ctx, st))
	got, err = store.GetStudyMetadata(ctx, st.StudyID)
	require.NoError(t, err)
	require.Nil(t, got.Channels[0].Location)
	require.Nil(t, got.Geometry)
}

func TestLegacyFIFFLocation(t *testing.T) {
	st := &domain.Study{Channels: []domain.ChannelDef{{ChannelID: 7, Type: "mag"}}}
	require.NoError(t, decodeSpatialRow(`{"version":1,"modalities":["meg"],"sensors":[{"channel_id":7,"bad":true,"coil_type":42,"coordinate_frame":1,"location":[0,null,1,1,0,0,0,1,0,0,0,1]}]}`, st))
	c := st.Channels[0]
	require.True(t, c.Bad)
	require.Equal(t, 42, c.CoilType)
	require.Zero(t, *c.Location.Position[0])
	require.Nil(t, c.Location.Position[1])
	require.Len(t, c.Location.Orientation, 9)
}
