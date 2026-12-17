package db

import (
	"context"
	"testing"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/maintenance"
	"github.com/stretchr/testify/require"
)

func TestCanceledContextStopsLongOperationsBeforeWork(t *testing.T) {
	database := openTestDB(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := database.Maintenance().CheckWithOptions(ctx, maintenance.CheckOptions{})
	require.ErrorIs(t, err, context.Canceled)

	_, err = database.QueryChannelByIndex(ctx, "missing", 0, 0, 1)
	require.ErrorIs(t, err, context.Canceled)

	err = database.CreateStudy(ctx, &domain.Study{})
	require.ErrorIs(t, err, context.Canceled)

	err = database.WriteSample(ctx, "missing", 0, 0, 0)
	require.ErrorIs(t, err, context.Canceled)

	_, err = database.Events().QueryEvents(ctx, "missing", domain.QueryEventsFilter{})
	require.ErrorIs(t, err, context.Canceled)

	_, err = database.Quality().QualityScore(ctx, domain.QueryQualityFilter{})
	require.ErrorIs(t, err, context.Canceled)

	err = database.Maintenance().CompactStudy(ctx, "missing")
	require.ErrorIs(t, err, context.Canceled)

	_, err = database.Imports().ImportEDFWithSource(ctx, "missing.edf", domain.StudyAttrs{}, nil)
	require.ErrorIs(t, err, context.Canceled)
}
