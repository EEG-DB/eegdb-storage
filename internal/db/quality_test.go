package db

import (
	"context"
	"testing"

	"github.com/eegdb/eegdb-storage/internal/domain"
	"github.com/eegdb/eegdb-storage/internal/quality"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDBScanQualityStoresAnnotations(t *testing.T) {
	database := openTestDB(t)
	study := mustCreateStudy(t, database, &domain.Study{
		Name: "quality scan",
		Channels: []domain.ChannelDef{{
			ChannelID:  0,
			Label:      "Fp1",
			DataType:   domain.DataTypeADC_RAW_INT16,
			SampleRate: 256,
			DigitalMin: -32768,
			DigitalMax: 32767,
		}},
	})
	_, err := database.WriteContinuousBatch(context.Background(), study.StudyID, 0, 0, domain.SampleBatch{
		DataType: domain.DataTypeADC_RAW_INT16, Int16: make([]int16, 256),
	})
	require.NoError(t, err)
	require.NoError(t, database.FlushMemTable(context.Background(), study.StudyID))

	opts := quality.DefaultDetectorOptions()
	opts.WindowSamples = 128
	opts.FlatlineMinSamples = 64
	report, err := database.Quality().ScanQuality(context.Background(), study.StudyID, opts)
	require.NoError(t, err)
	assert.Equal(t, 1, report.ScannedChannels)
	assert.NotEmpty(t, report.Annotations)

	annotations, err := database.Quality().QueryQualityAnnotations(context.Background(), domain.QueryQualityFilter{StudyID: study.StudyID})
	require.NoError(t, err)
	assert.NotEmpty(t, annotations)
	assert.Equal(t, domain.QualitySourceAuto, annotations[0].Source)

	events, err := database.Events().QueryEvents(context.Background(), study.StudyID, domain.QueryEventsFilter{
		Type:   domain.EventTypeArtifact,
		Source: domain.EventSourceFromQuality,
	})

	require.NoError(t, err)
	require.NotEmpty(t, events)
	assert.Equal(t, domain.EventTypeArtifact, events[0].Type)
	hasFlatline := false
	for _, event := range events {
		if event.Attributes["quality_type"] == domain.QualityTypeFlatline {
			hasFlatline = true
		}
	}
	assert.True(t, hasFlatline)
	eventCount := len(events)

	_, err = database.Quality().ScanQuality(context.Background(), study.StudyID, opts)
	require.NoError(t, err)
	events, err = database.Events().QueryEvents(context.Background(), study.StudyID, domain.QueryEventsFilter{
		Type:   domain.EventTypeArtifact,
		Source: domain.EventSourceFromQuality,
	})

	require.NoError(t, err)
	assert.Len(t, events, eventCount)
}
