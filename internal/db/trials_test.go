package db

import (
	"context"
	"testing"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestQueryTrialsBuildsTrialView(t *testing.T) {
	database := openTestDB(t)
	study := mustCreateStudy(t, database, &domain.Study{})
	require.NoError(t, database.Events().AppendEvents(context.Background(), study.StudyID, []domain.Event{
		{Type: domain.EventTypeMarker, Onset: 900, ChannelID: 0xFFFF, Code: "trial_start", TrialID: "t1"},
		{Type: domain.EventTypeStimulus, Onset: 1000, ChannelID: 0xFFFF, Code: "target", TrialID: "t1", Attributes: map[string]string{"condition": "rare"}},
		{Type: domain.EventTypeResponse, Onset: 1450, ChannelID: 0xFFFF, Code: "button_left", TrialID: "t1", Attributes: map[string]string{"correct": "true"}},
		{Type: domain.EventTypeArtifact, Onset: 1200, Duration: 100, ChannelID: 0xFFFF, Code: "blink", TrialID: "t1"},
		{Type: domain.EventTypeStimulus, Onset: 2000, ChannelID: 0xFFFF, Code: "standard", TrialID: "t2", Attributes: map[string]string{"condition": "common"}},
	}))

	correct := true
	trials, err := database.Events().QueryTrials(context.Background(), study.StudyID, domain.QueryTrialsFilter{
		StimulusCode: "target",
		Correct:      &correct,
		HasArtifact:  &correct,
	})

	require.NoError(t, err)
	require.Len(t, trials, 1)
	trial := trials[0]
	assert.Equal(t, "t1", trial.TrialID)
	assert.Equal(t, "rare", trial.Condition)
	require.NotNil(t, trial.ReactionTimeUS)
	assert.Equal(t, int64(450), *trial.ReactionTimeUS)
	require.NotNil(t, trial.Correct)
	assert.True(t, *trial.Correct)
	require.NotNil(t, trial.Stimulus)
	assert.Equal(t, "target", trial.Stimulus.Code)
	require.NotNil(t, trial.Response)
	assert.Equal(t, "button_left", trial.Response.Code)
	require.Len(t, trial.Artifacts, 1)
	require.Len(t, trial.Markers, 1)
}
