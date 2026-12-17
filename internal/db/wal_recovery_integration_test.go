package db

import (
	"context"
	"testing"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestDBWALRecoveryOnReopen verifies unflushed WAL data survives close/reopen.
func TestDBWALRecoveryOnReopen(t *testing.T) {
	dir := t.TempDir()
	opts := Options{
		DataDir:       dir,
		MemTableSize:  64 * 1024 * 1024,
		FlushInterval: 0,
	}

	db1, err := openWithoutFlushOnClose(opts)
	require.NoError(t, err)

	channels := []domain.ChannelDef{
		{ChannelID: 0, Label: "EEG_F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512},
	}
	study := &domain.Study{Name: "WAL Recover", Channels: channels}
	require.NoError(t, db1.CreateStudy(context.Background(), study))

	for i := 0; i < 5; i++ {
		require.NoError(t, db1.WriteSample(context.Background(), study.StudyID, 0, uint64(i), int16(10+i)))
	}
	require.NoError(t, db1.Close())

	db2, err := openWithoutFlushOnClose(opts)
	require.NoError(t, err)
	defer db2.Close()

	samples, err := db2.QueryChannel(context.Background(), study.StudyID, 0)
	require.NoError(t, err)
	require.Len(t, samples, 5)
	assert.Equal(t, int16(10), samples[0])
	assert.Equal(t, int16(14), samples[4])
}

// TestDBWriteSampleBatchAndFlush exercises batch write + flush + query.
func TestDBWriteSampleBatchAndFlush(t *testing.T) {
	db := openTestDB(t)

	study := mustCreateStudy(t, db, &domain.Study{
		Name: "Batch",
		Channels: []domain.ChannelDef{
			{ChannelID: 0, Label: "CH0", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512},
		},
	})

	indices := []uint64{0, 1, 2, 3}
	values := []int16{11, 22, 33, 44}
	n, err := db.WriteSampleBatch(context.Background(), study.StudyID, 0, indices, values)
	require.NoError(t, err)
	assert.Equal(t, 4, n)

	require.NoError(t, db.FlushMemTable(context.Background(), study.StudyID))

	samples, err := db.QueryChannel(context.Background(), study.StudyID, 0)
	require.NoError(t, err)
	require.Len(t, samples, 4)
	assert.Equal(t, int16(11), samples[0])
	assert.Equal(t, int16(44), samples[3])
}
