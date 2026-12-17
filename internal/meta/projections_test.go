package meta

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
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

func TestSignalReadRefs(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	study := makeTestStudy("rates")
	ch := study.Channels[0]
	ch.ChannelID = 2
	study.Channels = append(study.Channels, ch)
	require.NoError(t, store.Create(ctx, study))
	require.NoError(t, store.AddSSTableRef(ctx, study.StudyID, domain.SSTableRef{FilePath: "rates.edb"}))
	refs, mixed, err := store.SignalReadRefs(ctx, study.StudyID)
	require.NoError(t, err)
	require.False(t, mixed)
	manifest, err := store.GetSignalManifest(ctx, study.StudyID)
	require.NoError(t, err)
	require.Equal(t, manifest.SSTableFiles, refs)
	refs[0].FilePath = "changed"
	cached, _, err := store.SignalReadRefs(ctx, study.StudyID)
	require.NoError(t, err)
	require.Equal(t, manifest.SSTableFiles, cached)
	study.Channels[1].SampleRate = 512.5
	err = store.UpdateCatalog(ctx, study)
	require.NoError(t, err)
	_, mixed, err = store.SignalReadRefs(ctx, study.StudyID)
	require.NoError(t, err)
	require.True(t, mixed)
	_, _, err = store.SignalReadRefs(ctx, "missing")
	require.EqualError(t, err, store.RequireStudy(ctx, "missing").Error())
}

func TestSignalReadCacheBoundsAndInvalidation(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	const id = "cached"
	require.NoError(t, store.Create(ctx, makeTestStudy(id)))
	refs, _, err := store.SignalReadRefs(ctx, id)
	require.NoError(t, err)
	require.Empty(t, refs)
	require.Contains(t, store.signalRefs, id)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	_, _, err = store.SignalReadRefs(cancelled, id)
	require.ErrorIs(t, err, context.Canceled)
	for i := 0; i <= maxSignalFilesPerStudy; i++ {
		require.NoError(t, store.AddSSTableRef(ctx, id, domain.SSTableRef{FilePath: fmt.Sprintf("file%d.edb", i)}))
		if i == 0 || i == maxSignalFilesPerStudy-1 {
			require.NotContains(t, store.signalRefs, id)
			refs, _, err = store.SignalReadRefs(ctx, id)
			require.NoError(t, err)
			require.Len(t, refs, i+1)
			require.Contains(t, store.signalRefs, id)
		}
	}
	refs, _, err = store.SignalReadRefs(ctx, id)
	require.NoError(t, err)
	require.Len(t, refs, maxSignalFilesPerStudy+1)
	require.NotContains(t, store.signalRefs, id)
	for i := 0; i <= maxSignalStudies; i++ {
		name := fmt.Sprintf("study-%d", i)
		require.NoError(t, store.Create(ctx, makeTestStudy(name)))
		_, _, err = store.SignalReadRefs(ctx, name)
		require.NoError(t, err)
	}
	require.Len(t, store.signalRefs, maxSignalStudies)
}

func TestSignalReadRefsCacheOnlyLiveFiles(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)
	const id = "retired"
	require.NoError(t, store.Create(ctx, makeTestStudy(id)))
	for i := 0; i <= maxSignalFilesPerStudy; i++ {
		require.NoError(t, store.AddSSTableRef(ctx, id, domain.SSTableRef{FilePath: fmt.Sprintf("f%d", i), Tombstone: i > 0}))
	}
	refs, _, err := store.SignalReadRefs(ctx, id)
	require.NoError(t, err)
	require.Len(t, refs, 1)
	require.Equal(t, "f0", refs[0].FilePath)
	require.Contains(t, store.signalRefs, id)
	manifest, err := store.GetSignalManifest(ctx, id)
	require.NoError(t, err)
	require.Len(t, manifest.SSTableFiles, maxSignalFilesPerStudy+1)
}
