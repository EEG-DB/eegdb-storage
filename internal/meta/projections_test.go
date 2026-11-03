package meta

import (
	"context"
	"testing"
	"time"

	"github.com/eegdb/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStoreProjectionQueries(t *testing.T) {
	store := openTestStore(t)
	old := makeTestStudy("old")
	old.CreatedAt = time.Now().UTC().Add(-48 * time.Hour)
	require.NoError(t, store.Create(context.Background(), old))
	require.NoError(t, store.Create(context.Background(), makeTestStudy("new")))
	require.NoError(t, store.AddSSTableRef(context.Background(), "old", domain.SSTableRef{
		FilePath: "old.edb", DataSize: 100, RemoteKey: "remote/old.edb",
	}))

	expired, err := store.ListStudiesBefore(context.Background(), time.Now().UTC().Add(-24*time.Hour))
	require.NoError(t, err)
	assert.Equal(t, []string{"old"}, expired)

	recovery, err := store.ListRecoveryStudies(context.Background())
	require.NoError(t, err)
	require.Len(t, recovery, 2)
	assert.NotEmpty(t, recovery[0].Channels)
	assert.NotEmpty(t, recovery[1].Channels)

	stats, err := store.SSTableStats(context.Background())
	require.NoError(t, err)
	assert.Equal(t, StorageStats{Referenced: 1, RemoteOnly: 1, ActiveBytes: 100}, stats)
}

func TestStudyReadProjectionsDoNotHydrateUnrelatedChildren(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	study := makeTestStudy("projected")
	study.StartIndex = 10
	study.EndIndex = 42
	study.NumSamples = 32
	require.NoError(t, store.Create(ctx, study))
	require.NoError(t, store.AddSSTableRef(ctx, study.StudyID, domain.SSTableRef{
		FilePath: "projected.edb",
		IndexRange: domain.IndexRange{
			Start: 10,
			End:   42,
		},
	}))

	_, err := store.db.ExecContext(ctx, `
		INSERT INTO study_events (study_id, onset_us, channel_id, code, attributes_json)
		VALUES (?, 0, 0, 'corrupt', '{')`, study.StudyID)
	require.NoError(t, err)

	_, err = store.Get(ctx, study.StudyID)
	require.ErrorContains(t, err, "unmarshal event attributes")

	metadata, err := store.GetStudyMetadata(ctx, study.StudyID)
	require.NoError(t, err)
	assert.Equal(t, study.StudyID, metadata.StudyID)
	assert.Equal(t, uint64(42), metadata.EndIndex)

	manifest, err := store.GetSignalManifest(ctx, study.StudyID)
	require.NoError(t, err)
	assert.Equal(t, uint64(10), manifest.StartIndex)
	require.Len(t, manifest.SSTableFiles, 1)

	channel, err := store.GetChannelDefinition(ctx, study.StudyID, 0)
	require.NoError(t, err)
	assert.Equal(t, "EEG_F3", channel.Label)
	require.NoError(t, store.RequireStudy(ctx, study.StudyID))
}
