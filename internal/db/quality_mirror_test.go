package db

import (
	"context"
	"github.com/eegdb/eegdb-storage/internal/domain"
	"github.com/eegdb/eegdb-storage/internal/quality"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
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
		for _, e := range events {
			t.Logf("event %s @ %d", e.Code, e.Onset)
		}
		return token, events[0].Onset
	}
	_, tsBefore := show()
	annotations, err := d.Quality().QueryQualityAnnotations(ctx, domain.QueryQualityFilter{StudyID: id})
	require.NoError(t, err)
	a := annotations[0]
	a.ReviewNote = "review"
	_, err = d.Quality().UpdateQualityAnnotation(ctx, a)
	require.NoError(t, err)
	_, tsAfter := show()
	require.Equal(t, origin.UnixMicro()+4_000_000, tsBefore)
	require.Equal(t, tsBefore, tsAfter)
}
