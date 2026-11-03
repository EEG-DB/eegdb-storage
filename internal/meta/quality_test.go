package meta

import (
	"context"
	"testing"

	"github.com/eegdb/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStoreQualityAnnotationsAndSummaries(t *testing.T) {
	store := openTestStore(t)
	study := makeTestStudy("quality_001")
	require.NoError(t, store.Create(context.Background(), study))

	ch := uint16(0)
	stored, err := store.AddQualityAnnotation(context.Background(), domain.QualityAnnotation{
		StudyID:    study.StudyID,
		ChannelID:  &ch,
		StartIndex: 10,
		EndIndex:   20,
		Type:       domain.QualityTypeFlatline,
		Severity:   domain.QualitySeverityUnusable,
		Source:     domain.QualitySourceManual,
		Metrics: map[string]interface{}{
			"variance": 0,
		},
	})

	require.NoError(t, err)
	assert.NotZero(t, stored.ID)
	stored.Severity = domain.QualitySeverityWarning
	stored.ReviewNote = "confirmed by reviewer"
	updated, err := store.UpdateQualityAnnotation(context.Background(), stored)
	require.NoError(t, err)
	assert.Equal(t, domain.QualitySeverityWarning, updated.Severity)
	_, err = store.AddQualityAnnotation(context.Background(), domain.QualityAnnotation{
		StudyID:    study.StudyID,
		StartIndex: 15,
		EndIndex:   25,
		Type:       domain.QualityTypeDropout,
		Severity:   domain.QualitySeverityBad,
		Source:     domain.QualitySourceManual,
	})

	require.NoError(t, err)

	start, end := uint64(0), uint64(30)
	got, err := store.QueryQualityAnnotations(context.Background(), domain.QueryQualityFilter{
		StudyID:    study.StudyID,
		ChannelID:  &ch,
		StartIndex: &start,
		EndIndex:   &end,
	})

	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, domain.QualityTypeFlatline, got[0].Type)
	assert.Equal(t, float64(0), got[0].Metrics["variance"])

	summaries, err := store.QualitySummaries(context.Background(), study.StudyID)
	require.NoError(t, err)
	require.Len(t, summaries, 2)
	assert.Equal(t, domain.QualitySeverityBad, summaries[0].WorstSeverity)
	assert.Equal(t, 0, summaries[0].UnusableCount)
	overviewAnnotations, overviewSummaries, err := store.QueryQualityOverview(
		context.Background(),
		domain.QueryQualityFilter{StudyID: study.StudyID, ChannelID: &ch, StartIndex: &start, EndIndex: &end},
	)
	require.NoError(t, err)
	assert.Len(t, overviewAnnotations, 2)
	assert.Equal(t, summaries, overviewSummaries)

	require.NoError(t, store.DeleteQualityAnnotation(context.Background(), study.StudyID, stored.ID))
	remaining, err := store.QueryQualityAnnotations(context.Background(), domain.QueryQualityFilter{StudyID: study.StudyID})
	require.NoError(t, err)
	require.Len(t, remaining, 1)
	assert.Equal(t, domain.QualityTypeDropout, remaining[0].Type)
}

func TestReplaceQualityScanRollsBackAnnotationsAndEventsTogether(t *testing.T) {
	store := openTestStore(t)
	study := makeTestStudy("quality_atomic")
	require.NoError(t, store.Create(context.Background(), study))
	algorithm, version := "detector", "1"
	oldAnnotation := domain.QualityAnnotation{
		Type: domain.QualityTypeFlatline, Severity: domain.QualitySeverityBad,
		StartIndex: 1, EndIndex: 5,
	}
	oldEvent := domain.Event{
		Type: domain.EventTypeArtifact, Source: domain.EventSourceFromQuality, Code: "old",
		Attributes: map[string]string{"algorithm": algorithm, "algorithm_version": version},
	}
	require.NoError(t, store.ReplaceQualityScan(
		context.Background(), study.StudyID, algorithm, version,
		[]domain.QualityAnnotation{oldAnnotation}, []domain.Event{oldEvent},
	))

	invalidAnnotation := oldAnnotation
	invalidAnnotation.Type = domain.QualityTypeDropout
	invalidAnnotation.Metrics = map[string]interface{}{"invalid": func() {}}
	err := store.ReplaceQualityScan(
		context.Background(), study.StudyID, algorithm, version,
		[]domain.QualityAnnotation{invalidAnnotation},
		[]domain.Event{{Type: domain.EventTypeArtifact, Source: domain.EventSourceFromQuality, Code: "new"}},
	)
	require.Error(t, err)

	annotations, err := store.QueryQualityAnnotations(context.Background(), domain.QueryQualityFilter{StudyID: study.StudyID})
	require.NoError(t, err)
	require.Len(t, annotations, 1)
	assert.Equal(t, domain.QualityTypeFlatline, annotations[0].Type)
	events, err := store.QueryEvents(context.Background(), study.StudyID, domain.QueryEventsFilter{Source: domain.EventSourceFromQuality})
	require.NoError(t, err)
	require.Len(t, events, 1)
	assert.Equal(t, "old", events[0].Code)
}
