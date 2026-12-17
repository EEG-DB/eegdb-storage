package db

import (
	"context"
	"testing"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/require"
)

func createWALStudy(t *testing.T, db *Database, id string) *domain.Study {
	st := &domain.Study{StudyID: id, Name: "test", Channels: []domain.ChannelDef{{Label: "C", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 128}}}
	require.NoError(t, db.CreateStudy(context.Background(), st))
	return st
}

func TestWALCaseDistinctStudies(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	opts := Options{DataDir: dir}
	d, err := openWithoutFlushOnClose(opts)
	require.NoError(t, err)
	x := createWALStudy(t, d, "TestStudy").StudyID
	y := createWALStudy(t, d, "teststudy").StudyID
	require.NoError(t, d.WriteSample(ctx, x, 0, 0, 11))
	require.NoError(t, d.WriteSample(ctx, y, 0, 1, 22))
	require.NoError(t, d.Close())
	d, err = openWithoutFlushOnClose(opts)
	require.NoError(t, err)
	defer d.Close()
	vx, err := d.QueryChannel(ctx, x, 0)
	require.NoError(t, err)
	vy, err := d.QueryChannel(ctx, y, 0)
	require.NoError(t, err)
	t.Logf("x %v, y %v", vx, vy)
	require.Equal(t, []int16{11}, vx)
	require.Equal(t, []int16{22}, vy)
}
