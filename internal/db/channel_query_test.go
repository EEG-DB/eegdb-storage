package db

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/EEG-DB/eegdb-storage/internal/audit"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChunkIteratorWindows(t *testing.T) {
	db := openTestDB(t)
	study := mustCreateStudy(t, db, &domain.Study{
		Channels: []domain.ChannelDef{
			{ChannelID: 0, Label: "F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512},
		},
	})
	for i := uint64(0); i < 10; i++ {
		require.NoError(t, db.WriteSample(context.Background(), study.StudyID, 0, i, int16(i)))
	}
	require.NoError(t, db.FlushMemTable(context.Background(), study.StudyID))

	it, err := NewChunkIterator(db, study.StudyID, 0, 0, 10, 4, 4)
	require.NoError(t, err)

	var chunks []Chunk
	for {
		c, ok, err := it.Next(context.Background())
		require.NoError(t, err)
		if !ok {
			break
		}
		chunks = append(chunks, c)
	}
	require.Len(t, chunks, 3)
	assert.Equal(t, uint64(0), chunks[0].StartIndex)
	assert.Equal(t, []int16{0, 1, 2, 3}, chunks[0].Samples)
}

func TestQueryChannelRereferenceByIndex(t *testing.T) {
	db := openTestDB(t)
	study := mustCreateStudy(t, db, &domain.Study{
		Channels: []domain.ChannelDef{
			{ChannelID: 0, Label: "F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512, PhysicalMin: -32768, PhysicalMax: 32767, Unit: "uV"},
			{ChannelID: 1, Label: "M1", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512, PhysicalMin: -32768, PhysicalMax: 32767, Unit: "uV"},
			{ChannelID: 2, Label: "M2", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512, PhysicalMin: -32768, PhysicalMax: 32767, Unit: "uV"},
		},
	})
	require.NoError(t, db.WriteSample(context.Background(), study.StudyID, 0, 0, 100))
	require.NoError(t, db.WriteSample(context.Background(), study.StudyID, 1, 0, 20))
	require.NoError(t, db.WriteSample(context.Background(), study.StudyID, 2, 0, 40))
	require.NoError(t, db.FlushMemTable(context.Background(), study.StudyID))

	got, unit, err := db.QueryChannelRereferenceByIndex(context.Background(), study.StudyID, 0, []uint16{1, 2}, 0, 1)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "uV", unit)
	assert.InDelta(t, 70, got[0], 0.01)
}

func TestPhysicalConversion(t *testing.T) {
	phys := domain.Int16SamplesToPhysical([]int16{0}, -500, 500)
	assert.InDelta(t, 0, phys[0], 0.01)
	max := domain.StorageInt16ToPhysical(32767, -500, 500)
	assert.InDelta(t, 500, max, 0.5)
}

func TestEventIndexRebuildOnReopen(t *testing.T) {
	dir := t.TempDir()
	opts := DefaultOptions()
	opts.DataDir = dir
	opts.FlushInterval = 0
	opts.GCInterval = 0

	db1, err := Open(opts)
	require.NoError(t, err)
	study := &domain.Study{
		StudyID: "evt-study",
		Events: []domain.Event{
			{Type: domain.EventTypeMarker, Onset: 100, Code: "a", ChannelID: 0xFFFF},
		},
	}
	require.NoError(t, db1.CreateStudy(context.Background(), study))
	require.NoError(t, db1.Close())

	db2, err := Open(opts)
	require.NoError(t, err)
	defer db2.Close()

	got, err := db2.Events().QueryEvents(context.Background(), "evt-study", domain.QueryEventsFilter{CodePrefix: "a"})
	require.NoError(t, err)
	require.Len(t, got, 1)
}

func TestRetentionPolicy(t *testing.T) {
	dir := t.TempDir()
	auditPath := filepath.Join(dir, "audit.log")
	logFile, err := os.Create(auditPath)
	require.NoError(t, err)
	defer logFile.Close()

	opts := DefaultOptions()
	opts.DataDir = dir
	opts.FlushInterval = 0
	opts.GCInterval = 0
	opts.RetentionDays = 7
	opts.AuditLogger = audit.NewLogger(logFile)

	db, err := Open(opts)
	require.NoError(t, err)
	defer db.Close()

	old := &domain.Study{
		StudyID:   "old-study",
		CreatedAt: time.Now().UTC().AddDate(0, 0, -30),
	}
	require.NoError(t, db.CreateStudy(context.Background(), old))
	require.NoError(t, db.Maintenance().RunRetentionPolicy(context.Background()))

	_, err = db.GetStudy(context.Background(), "old-study")
	assert.Error(t, err)

	require.NoError(t, logFile.Sync())
	data, err := os.ReadFile(auditPath)
	require.NoError(t, err)
	assert.Contains(t, string(data), "retention_delete")
}

func TestRereferenceSparseIntersection(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	ch := domain.ChannelDef{SampleRate: 10, DataType: domain.DataTypeADC_RAW_INT16, PhysicalMin: -32768, PhysicalMax: 32767, Unit: "uV"}
	ref := ch
	ref.ChannelID = 1
	id := mustCreateStudy(t, db, &domain.Study{Channels: []domain.ChannelDef{ch, ref}}).StudyID
	_, err := db.WriteSampleBatch(ctx, id, 0, []uint64{0, 1, 2, 3}, []int16{10, 20, 30, 40})
	require.NoError(t, err)
	_, err = db.WriteSampleBatch(ctx, id, 1, []uint64{0, 2, 3}, []int16{1, 3, 4})
	require.NoError(t, err)
	got, _, err := db.QueryChannelRereferenceByIndex(ctx, id, 0, []uint16{1}, 0, 4)
	require.NoError(t, err)
	require.Equal(t, []float64{9, 27, 36}, got)
	ref.SampleRate = 9
	_, _, err = ch.Rereference([]domain.ChannelDef{ref}, nil, 0)
	require.Error(t, err)
}
