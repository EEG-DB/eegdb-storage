package db

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUpdateStudyPreservesEventsAndStorageState(t *testing.T) {
	database, _ := openTestDBExtra(t)
	study := mustCreateStudy(t, database, &domain.Study{Name: "before"})
	stale := *study

	require.NoError(t, database.store.AddSSTableRef(context.Background(), study.StudyID, domain.SSTableRef{
		FilePath: "/data/published.edb",
	}))
	require.NoError(t, database.Events().AppendEvents(context.Background(), study.StudyID, []domain.Event{{
		Type: domain.EventTypeMarker, Code: "M1",
	}}))

	stale.Name = "after"
	require.NoError(t, database.UpdateStudy(context.Background(), &stale))

	got, err := database.GetStudyRecord(context.Background(), study.StudyID)
	require.NoError(t, err)
	assert.Equal(t, "after", got.Name)
	require.Len(t, got.Events, 1)
	assert.Equal(t, "M1", got.Events[0].Code)
	require.Len(t, got.SSTableFiles, 1)
	assert.Equal(t, "/data/published.edb", got.SSTableFiles[0].FilePath)
}

func TestUpdateStudyMetadataCannotChangeSignalSchema(t *testing.T) {
	database := openTestDB(t)
	study := mustCreateStudy(t, database, &domain.Study{
		Name:     "before",
		Channels: []domain.ChannelDef{{ChannelID: 7, DataType: domain.DataTypeFLOAT32, SampleRate: 256}},
	})
	name := "after"

	updated, err := database.UpdateStudyMetadata(context.Background(), study.StudyID, domain.StudyMetadataUpdate{Name: &name})
	require.NoError(t, err)
	assert.Equal(t, "after", updated.Name)
	require.Len(t, updated.Channels, 1)
	assert.Equal(t, uint16(7), updated.Channels[0].ChannelID)
	assert.Equal(t, uint8(domain.DataTypeFLOAT32), updated.Channels[0].DataType)
}

func TestConcurrentEventAppendsDoNotLoseEvents(t *testing.T) {
	database, _ := openTestDBExtra(t)
	study := mustCreateStudy(t, database, &domain.Study{Name: "events"})

	const writers = 20
	start := make(chan struct{})
	var wg sync.WaitGroup
	errs := make(chan error, writers)
	for i := 0; i < writers; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs <- database.Events().AppendEvents(context.Background(), study.StudyID, []domain.Event{{
				Type: domain.EventTypeMarker, Code: fmt.Sprintf("M%d", i), Onset: int64(i),
			}})
		}()
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		require.NoError(t, err)
	}

	events, err := database.Events().QueryEvents(context.Background(), study.StudyID, domain.QueryEventsFilter{})
	require.NoError(t, err)
	assert.Len(t, events, writers)
}

func TestStaleStudyUpdatePreservesPublishedBounds(t *testing.T) {
	ctx := context.Background()
	d := openTestDB(t)
	st := createWALStudy(t, d, "study")
	id := st.StudyID
	_, err := d.WriteContinuousBatch(ctx, id, 0, 0, domain.SampleBatch{DataType: 1, Int16: []int16{7, 8, 9}})
	require.NoError(t, err)
	require.NoError(t, d.FlushMemTable(ctx, id))
	got, err := d.GetStudyMetadata(ctx, id)
	require.NoError(t, err)
	require.Equal(t, uint64(3), got.EndIndex)
	st.Name = "new name"
	require.NoError(t, d.UpdateStudy(ctx, st))
	got, err = d.GetStudyMetadata(ctx, id)
	require.NoError(t, err)
	require.Equal(t, st.Name, got.Name)
	require.Equal(t, uint64(3), got.EndIndex)
	require.Equal(t, int64(3), got.NumSamples)
}

func TestPatchStudyIdentifiers(t *testing.T) {
	database := openTestDB(t)
	ctx := context.Background()
	study := mustCreateStudy(t, database, &domain.Study{Name: "record", PatientID: "P01"})
	subject, empty := "0001", ""
	got, err := database.UpdateStudyMetadata(ctx, study.StudyID, domain.StudyMetadataUpdate{SubjectID: &subject})
	require.NoError(t, err)
	assert.Equal(t, "P01", got.PatientID)
	assert.Equal(t, subject, got.SubjectID)
	got, err = database.UpdateStudyMetadata(ctx, study.StudyID, domain.StudyMetadataUpdate{PatientID: &empty})
	require.NoError(t, err)
	assert.Empty(t, got.PatientID)
	assert.Equal(t, subject, got.SubjectID)
	assert.Equal(t, "record", got.Name)
}
