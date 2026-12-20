package db

import (
	"context"
	"testing"
	"time"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/quality"
	"github.com/stretchr/testify/require"
)

func TestQualityReviewPreservesRecordingOrigin(t *testing.T) {
	d := openTestDB(t)
	ctx := context.Background()
	origin := time.Unix(1700000000, 0).UTC()
	st := mustCreateStudy(t, d, &domain.Study{Name: "gap", RecordStartTime: origin, Channels: []domain.ChannelDef{{Label: "C", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 128}}})
	id := st.StudyID
	_, err := d.WriteContinuousBatch(ctx, id, 0, 512, domain.SampleBatch{DataType: domain.DataTypeADC_RAW_INT16, Int16: make([]int16, 128)})
	require.NoError(t, err)
	opts := quality.DefaultDetectorOptions()
	opts.WindowSamples = 128
	opts.FlatlineMinSamples = 64
	_, err = d.Quality().ScanQuality(ctx, id, opts)
	require.NoError(t, err)
	show := func() (string, int64) {
		events, err := d.Events().QueryEvents(ctx, id, domain.QueryEventsFilter{Type: domain.EventTypeArtifact})
		require.NoError(t, err)
		token, err := d.TransferToken(ctx, id)
		require.NoError(t, err)
		require.NotEmpty(t, events)
		return token, events[0].Onset
	}
	before, tsBefore := show()
	annotations, err := d.Quality().QueryQualityAnnotations(ctx, domain.QueryQualityFilter{StudyID: id})
	require.NoError(t, err)
	a := annotations[0]
	a.ReviewNote = "review"
	_, err = d.Quality().UpdateQualityAnnotation(ctx, a)
	require.NoError(t, err)
	after, tsAfter := show()
	require.NotEqual(t, before, after)
	require.NoError(t, d.Quality().DeleteQualityAnnotation(ctx, id, a.ID))
	deleted, err := d.TransferToken(ctx, id)
	require.NoError(t, err)
	require.NotEqual(t, after, deleted)
	require.Equal(t, origin.UnixMicro()+4_000_000, tsBefore)
	require.Equal(t, tsBefore, tsAfter)
}

func TestTransferTokenTracksResume(t *testing.T) {
	d := openTestDB(t)
	ctx := t.Context()
	st := mustCreateStudy(t, d, &domain.Study{Channels: []domain.ChannelDef{{Label: "C", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 10}}})
	write := func(start uint64, n int) {
		_, err := d.WriteContinuousBatch(ctx, st.StudyID, 0, start, domain.SampleBatch{DataType: domain.DataTypeADC_RAW_INT16, Int16: make([]int16, n)})
		require.NoError(t, err)
		require.NoError(t, d.FlushMemTable(ctx, st.StudyID))
	}
	write(0, 40)
	show := func(count int) string {
		token, err := d.TransferToken(ctx, st.StudyID)
		require.NoError(t, err)
		data, err := d.QueryChannelByIndex(ctx, st.StudyID, 0, 0, 100)
		require.NoError(t, err)
		require.Len(t, data, count)
		return token
	}
	before := show(40)
	write(40, 60)
	after := show(100)
	if before == after {
		t.Errorf("resume changed sample count with unchanged transfer token")
	}
}
