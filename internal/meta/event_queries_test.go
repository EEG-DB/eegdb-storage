package meta

import (
	"context"
	"testing"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStoreQueryEventsFilter(t *testing.T) {
	store := openTestStore(t)
	require.NoError(t, store.Create(context.Background(), makeTestStudy("s1")))
	events := []domain.Event{
		{Onset: 100, Code: "stim_A", Type: domain.EventTypeStimulus, TrialID: "t1", Source: "bids", ChannelID: 0xFFFF},
		{Onset: 200, Code: "stim_B", Type: domain.EventTypeStimulus, TrialID: "t2", Source: "bids", ChannelID: 1},
		{Onset: 300, Code: "resp", Type: domain.EventTypeResponse, TrialID: "t2", Source: "manual", ChannelID: 0xFFFF},
	}
	require.NoError(t, store.AppendEvents(context.Background(), "s1", events))

	ch := uint16(1)
	got, err := store.QueryEvents(context.Background(), "s1", domain.QueryEventsFilter{
		StartUS:    150,
		EndUS:      250,
		CodePrefix: "stim",
		ChannelID:  &ch,
		Type:       domain.EventTypeStimulus,
		TrialID:    "t2",
		Source:     "bids",
	})

	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "stim_B", got[0].Code)
	assert.Equal(t, domain.EventTypeStimulus, got[0].Type)
	assert.Equal(t, "t2", got[0].TrialID)
}

func TestStoreQueryEventsReflectsSourceReplacement(t *testing.T) {
	store := openTestStore(t)
	require.NoError(t, store.Create(context.Background(), makeTestStudy("s1")))
	require.NoError(t, store.AppendEvents(context.Background(), "s1", []domain.Event{
		{Type: domain.EventTypeMarker, Onset: 1, Code: "old", Source: "manual"},
		{Type: domain.EventTypeMarker, Onset: 2, Code: "keep", Source: "bids"},
	}))
	require.NoError(t, store.ReplaceEventsBySource(context.Background(), "s1", "manual", []domain.Event{
		{Type: domain.EventTypeMarker, Onset: 3, Code: "new", Source: "manual"},
	}))

	got, err := store.QueryEvents(context.Background(), "s1", domain.QueryEventsFilter{})
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, []string{"keep", "new"}, []string{got[0].Code, got[1].Code})
}

func TestStoreReplaceEventsIsAtomicAndCanClear(t *testing.T) {
	store := openTestStore(t)
	require.NoError(t, store.Create(context.Background(), makeTestStudy("s1")))
	require.NoError(t, store.AppendEvents(context.Background(), "s1", []domain.Event{
		{Type: domain.EventTypeMarker, Onset: 1, Code: "old-a"},
		{Type: domain.EventTypeMarker, Onset: 2, Code: "old-b"},
	}))
	require.NoError(t, store.ReplaceEvents(context.Background(), "s1", []domain.Event{
		{Type: domain.EventTypeStimulus, Onset: 3, Code: "new"},
	}))

	got, err := store.QueryEvents(context.Background(), "s1", domain.QueryEventsFilter{})
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "new", got[0].Code)

	require.NoError(t, store.ReplaceEvents(context.Background(), "s1", []domain.Event{}))
	got, err = store.QueryEvents(context.Background(), "s1", domain.QueryEventsFilter{})
	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestEventPagesOrderEqualOnsetsAfterFiltering(t *testing.T) {
	ctx := context.Background()
	s := openTestStore(t)
	require.NoError(t, s.Create(ctx, makeTestStudy("paged")))
	for _, code := range []string{"B", "A2", "A3", "A1"} {
		require.NoError(t, s.AppendEvents(ctx, "paged", []domain.Event{{Type: "marker", Code: code, Onset: 10}}))
	}
	page, err := s.QueryEvents(ctx, "paged", domain.QueryEventsFilter{CodePrefix: "A", Offset: 1, Limit: 1})
	require.NoError(t, err)
	require.Len(t, page, 1)
	require.Equal(t, "A3", page[0].Code)
}
