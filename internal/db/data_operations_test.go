package db

import (
	"context"
	"testing"
	"time"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/ingest"
	edffixture "github.com/EEG-DB/eegdb-storage/internal/testfixture/edf"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestQueryChannelInt24RoundTrip(t *testing.T) {
	db := openTestDB(t)
	study := mustCreateStudy(t, db, &domain.Study{
		Channels: []domain.ChannelDef{
			{ChannelID: 0, Label: "Fp1", DataType: domain.DataTypeADC_RAW_INT24, SampleRate: 250},
		},
	})

	want := []int32{10, -20, 30, -40}
	n, err := db.WriteContinuousBatch(context.Background(), study.StudyID, 0, 0, domain.SampleBatch{DataType: domain.DataTypeADC_RAW_INT24, Int24: want})
	require.NoError(t, err)
	assert.Equal(t, len(want), n)

	require.NoError(t, db.FlushMemTable(context.Background(), study.StudyID))

	got, err := db.QueryChannelInt24ByIndex(context.Background(), study.StudyID, 0, 0, 4)
	require.NoError(t, err)
	assert.Equal(t, want, got)
}

func TestQueryChannelFloat64RoundTrip(t *testing.T) {
	db := openTestDB(t)
	study := mustCreateStudy(t, db, &domain.Study{
		Channels: []domain.ChannelDef{
			{ChannelID: 0, Label: "X", DataType: domain.DataTypeFLOAT64, SampleRate: 200},
		},
	})

	want := []float64{1.25, 2.5, 3.75}
	n, err := db.WriteContinuousBatch(context.Background(), study.StudyID, 0, 0, domain.SampleBatch{DataType: domain.DataTypeFLOAT64, Float64: want})
	require.NoError(t, err)
	assert.Equal(t, len(want), n)

	require.NoError(t, db.FlushMemTable(context.Background(), study.StudyID))

	got, err := db.QueryChannelFloat64ByIndex(context.Background(), study.StudyID, 0, 0, 3)
	require.NoError(t, err)
	assert.Equal(t, want, got)
}

func TestQueryChannelInt64RoundTrip(t *testing.T) {
	db := openTestDB(t)
	study := mustCreateStudy(t, db, &domain.Study{
		Channels: []domain.ChannelDef{
			{ChannelID: 0, Label: "T", DataType: domain.DataTypeINT64, SampleRate: 100},
		},
	})

	want := []int64{100, -200, 300}
	n, err := db.WriteContinuousBatch(context.Background(), study.StudyID, 0, 0, domain.SampleBatch{DataType: domain.DataTypeINT64, Int64: want})
	require.NoError(t, err)
	assert.Equal(t, len(want), n)

	require.NoError(t, db.FlushMemTable(context.Background(), study.StudyID))

	got, err := db.QueryChannelInt64ByIndex(context.Background(), study.StudyID, 0, 0, 3)
	require.NoError(t, err)
	assert.Equal(t, want, got)
}

func TestQueryChannelFloat32RoundTrip(t *testing.T) {
	db := openTestDB(t)
	study := mustCreateStudy(t, db, &domain.Study{
		Channels: []domain.ChannelDef{
			{ChannelID: 0, Label: "F3", DataType: domain.DataTypeFLOAT32, SampleRate: 512},
		},
	})

	want := []float32{1.5, 2.5, 3.5, 4.5}
	n, err := db.WriteContinuousBatch(context.Background(), study.StudyID, 0, 0, domain.SampleBatch{DataType: domain.DataTypeFLOAT32, Float32: want})
	require.NoError(t, err)
	assert.Equal(t, len(want), n)

	require.NoError(t, db.FlushMemTable(context.Background(), study.StudyID))

	got, err := db.QueryChannelFloat32ByIndex(context.Background(), study.StudyID, 0, 0, 4)
	require.NoError(t, err)
	assert.Equal(t, want, got)
}

func TestContinuousRetransmissionOverridesFlushedData(t *testing.T) {
	db := openTestDB(t)
	study := mustCreateStudy(t, db, &domain.Study{Channels: []domain.ChannelDef{{ChannelID: 0, Label: "F3", DataType: domain.DataTypeFLOAT32, SampleRate: 512}}})
	require.NoError(t, writeFloat32Batch(db, study.StudyID, 0, []float32{1, 2, 3, 4}))
	require.NoError(t, db.FlushMemTable(context.Background(), study.StudyID))
	require.NoError(t, writeFloat32Batch(db, study.StudyID, 1, []float32{20, 30}))

	got, err := db.QueryChannelFloat32ByIndex(context.Background(), study.StudyID, 0, 0, 4)
	require.NoError(t, err)
	assert.Equal(t, []float32{1, 20, 30, 4}, got)
	require.NoError(t, db.FlushMemTable(context.Background(), study.StudyID))
	got, err = db.QueryChannelFloat32ByIndex(context.Background(), study.StudyID, 0, 0, 4)
	require.NoError(t, err)
	assert.Equal(t, []float32{1, 20, 30, 4}, got)
}

func TestQueryChannelSpansPreservesGapsBeforeAndAfterFlush(t *testing.T) {
	db := openTestDB(t)
	study := mustCreateStudy(t, db, &domain.Study{Channels: []domain.ChannelDef{{ChannelID: 0, Label: "F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512}}})
	_, err := db.WriteContinuousBatch(context.Background(), study.StudyID, 0, 0, domain.SampleBatch{DataType: domain.DataTypeADC_RAW_INT16, Int16: []int16{1, 2}})
	require.NoError(t, err)
	_, err = db.WriteContinuousBatch(context.Background(), study.StudyID, 0, 10, domain.SampleBatch{DataType: domain.DataTypeADC_RAW_INT16, Int16: []int16{10, 11}})
	require.NoError(t, err)

	assertSpans := func() {
		spans, queryErr := db.QueryChannelSpansByIndex(context.Background(), study.StudyID, 0, 0, 12)
		require.NoError(t, queryErr)
		require.Len(t, spans, 2)
		assert.Equal(t, domain.SampleSpan[int16]{StartIndex: 0, Values: []int16{1, 2}}, spans[0])
		assert.Equal(t, domain.SampleSpan[int16]{StartIndex: 10, Values: []int16{10, 11}}, spans[1])
	}
	assertSpans()
	require.NoError(t, db.FlushMemTable(context.Background(), study.StudyID))
	assertSpans()
}

func TestFlushPersistsLogicalWriteSequence(t *testing.T) {
	db := openTestDB(t)
	study := mustCreateStudy(t, db, &domain.Study{Channels: []domain.ChannelDef{{ChannelID: 0, Label: "F3", DataType: domain.DataTypeFLOAT32, SampleRate: 512}}})
	require.NoError(t, writeFloat32Batch(db, study.StudyID, 0, []float32{1, 2, 3}))
	require.NoError(t, db.FlushMemTable(context.Background(), study.StudyID))
	manifest, err := db.store.GetSignalManifest(context.Background(), study.StudyID)
	require.NoError(t, err)
	require.Len(t, manifest.SSTableFiles, 1)
	assert.Equal(t, uint64(3), manifest.SSTableFiles[0].MaxWriteSequence)
}

func writeFloat32Batch(db *Database, studyID string, start uint64, values []float32) error {
	_, err := db.WriteContinuousBatch(context.Background(), studyID, 0, start, domain.SampleBatch{DataType: domain.DataTypeFLOAT32, Float32: values})
	return err
}

func TestFloat32BatchPersistsAfterReopen(t *testing.T) {
	dir := t.TempDir()
	opts := DefaultOptions()
	opts.DataDir = dir
	opts.FlushInterval = 0
	opts.GCInterval = 0
	opts.CompactionInterval = 0
	d, err := Open(opts)
	require.NoError(t, err)
	study := mustCreateStudy(t, d, &domain.Study{
		Channels: []domain.ChannelDef{
			{ChannelID: 0, Label: "F3", DataType: domain.DataTypeFLOAT32, SampleRate: 512},
		},
	})

	want := []float32{1.25, 2.25, 3.25}
	n, err := d.WriteContinuousBatch(context.Background(), study.StudyID, 0, 0, domain.SampleBatch{DataType: domain.DataTypeFLOAT32, Float32: want})
	require.NoError(t, err)
	require.Equal(t, len(want), n)
	// Typed batches accumulate in memtable/WAL; flush before close so SSTable is durable.
	require.NoError(t, d.FlushMemTable(context.Background(), study.StudyID))
	require.NoError(t, d.Close())

	reopened, err := Open(opts)
	require.NoError(t, err)
	t.Cleanup(func() { reopened.Close() })
	got, err := reopened.QueryChannelFloat32ByIndex(context.Background(), study.StudyID, 0, 0, uint64(len(want)))
	require.NoError(t, err)
	assert.Equal(t, want, got)
}

func TestQueryChannelDownsample(t *testing.T) {
	db := openTestDB(t)
	study := mustCreateStudy(t, db, &domain.Study{
		Channels: []domain.ChannelDef{
			{ChannelID: 0, Label: "F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512},
		},
	})

	samples := make([]int16, 5120)
	for i := range samples {
		samples[i] = int16(i % 256)
	}
	indices := make([]uint64, len(samples))
	for i := range indices {
		indices[i] = uint64(i)
	}
	_, err := db.WriteSampleBatch(context.Background(), study.StudyID, 0, indices, samples)
	require.NoError(t, err)

	got, rate, err := db.QueryChannelDownsample(context.Background(), study.StudyID, 0, 0, 5120, 8, "mean")
	require.NoError(t, err)
	assert.Equal(t, 640, len(got))
	assert.InDelta(t, 64.0, rate, 0.01)
}

func TestQueryEventsFilter(t *testing.T) {
	db := openTestDB(t)
	study := mustCreateStudy(t, db, &domain.Study{})
	events := []domain.Event{
		{Type: domain.EventTypeStimulus, Onset: 1000, Code: "stim_A", ChannelID: 0xFFFF},
		{Type: domain.EventTypeStimulus, Onset: 2000, Code: "stim_B", ChannelID: 1},
		{Type: domain.EventTypeResponse, Onset: 3000, Code: "resp_1", ChannelID: 0xFFFF},
	}
	require.NoError(t, db.Events().AppendEvents(context.Background(), study.StudyID, events))

	filtered, err := db.Events().QueryEvents(context.Background(), study.StudyID, domain.QueryEventsFilter{
		StartUS:    1500,
		EndUS:      2500,
		CodePrefix: "stim",
	})

	require.NoError(t, err)
	require.Len(t, filtered, 1)
	assert.Equal(t, "stim_B", filtered[0].Code)
}

func TestCompactStudyL0(t *testing.T) {
	db := openTestDB(t)
	study := mustCreateStudy(t, db, &domain.Study{
		Channels: []domain.ChannelDef{
			{ChannelID: 0, Label: "F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512},
		},
	})

	write := func(start uint64, val int16) {
		_, err := db.WriteSampleBatch(context.Background(), study.StudyID, 0, []uint64{start}, []int16{val})
		require.NoError(t, err)
	}
	write(0, 10)
	write(1, 11)
	require.NoError(t, db.FlushMemTable(context.Background(), study.StudyID))
	write(2, 20)
	write(3, 21)
	require.NoError(t, db.FlushMemTable(context.Background(), study.StudyID))

	record, err := db.GetStudyRecord(context.Background(), study.StudyID)
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(record.SSTableFiles), 2)

	require.NoError(t, db.Maintenance().CompactStudy(context.Background(), study.StudyID))
	record, err = db.GetStudyRecord(context.Background(), study.StudyID)
	require.NoError(t, err)

	var l1 int
	for _, ref := range record.SSTableFiles {
		if ref.Level == 1 && !ref.Tombstone {
			l1++
		}
	}
	assert.Equal(t, 1, l1)

	got, err := db.QueryChannelByIndex(context.Background(), study.StudyID, 0, 0, 4)
	require.NoError(t, err)
	assert.Equal(t, []int16{10, 11, 20, 21}, got)
}

func TestImportEDFPartialResume(t *testing.T) {
	dir := t.TempDir()
	edfPath, err := edffixture.CreateEDFFileForTest(dir, 2, 10, 10)
	require.NoError(t, err)

	db := openTestDB(t)
	study, jobID, err := db.Imports().ImportEDFPartial(context.Background(), edfPath, domain.StudyAttrs{Lab: "resume"}, 4)
	require.NoError(t, err)
	assert.NotEmpty(t, jobID)

	study2, err := db.Imports().ImportEDFResume(context.Background(), jobID)
	require.NoError(t, err)
	assert.Equal(t, study.StudyID, study2.StudyID)

	full, err := db.Imports().ImportEDF(context.Background(), edfPath, domain.StudyAttrs{Lab: "full"})
	require.NoError(t, err)

	got, err := db.QueryChannelByIndex(context.Background(), study2.StudyID, 0, 0, ^uint64(0))
	require.NoError(t, err)
	want, err := db.QueryChannelByIndex(context.Background(), full.StudyID, 0, 0, ^uint64(0))
	require.NoError(t, err)
	assert.Equal(t, want, got)
}

func TestAppendEventsPersists(t *testing.T) {
	db := openTestDB(t)
	study := mustCreateStudy(t, db, &domain.Study{})
	require.NoError(t, db.Events().AppendEvents(context.Background(), study.StudyID, []domain.Event{
		{Type: domain.EventTypeMarker, Onset: time.Now().UnixMicro(), Code: "test"},
	}))
	reloaded, err := db.GetStudy(context.Background(), study.StudyID)
	require.NoError(t, err)
	assert.Len(t, reloaded.Events, 1)
}

func TestCompactStudyL1(t *testing.T) {
	db := openTestDB(t)
	study := mustCreateStudy(t, db, &domain.Study{
		Channels: []domain.ChannelDef{
			{ChannelID: 0, Label: "F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512},
		},
	})

	write := func(start uint64, val int16) {
		_, err := db.WriteSampleBatch(context.Background(), study.StudyID, 0, []uint64{start}, []int16{val})
		require.NoError(t, err)
	}

	// Round 1: two L0 → one L1
	write(0, 10)
	write(1, 11)
	require.NoError(t, db.FlushMemTable(context.Background(), study.StudyID))
	write(2, 20)
	write(3, 21)
	require.NoError(t, db.FlushMemTable(context.Background(), study.StudyID))
	require.NoError(t, db.Maintenance().CompactStudy(context.Background(), study.StudyID))

	// Round 2: two more L0 → second L1 (now two active L1 files)
	write(4, 30)
	write(5, 31)
	require.NoError(t, db.FlushMemTable(context.Background(), study.StudyID))
	write(6, 40)
	write(7, 41)
	require.NoError(t, db.FlushMemTable(context.Background(), study.StudyID))
	require.NoError(t, db.Maintenance().CompactStudy(context.Background(), study.StudyID))

	record, err := db.GetStudyRecord(context.Background(), study.StudyID)
	require.NoError(t, err)

	var l2 int
	for _, ref := range record.SSTableFiles {
		if ref.Level == 2 && !ref.Tombstone {
			l2++
		}
	}
	assert.Equal(t, 1, l2)

	got, err := db.QueryChannelByIndex(context.Background(), study.StudyID, 0, 0, 8)
	require.NoError(t, err)
	assert.Equal(t, []int16{10, 11, 20, 21, 30, 31, 40, 41}, got)
}

func TestCompactStudyNoOpSingleL0(t *testing.T) {
	db := openTestDB(t)
	study := mustCreateStudy(t, db, &domain.Study{
		Channels: []domain.ChannelDef{
			{ChannelID: 0, Label: "F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512},
		},
	})
	require.NoError(t, db.WriteSample(context.Background(), study.StudyID, 0, 0, 1))
	require.NoError(t, db.FlushMemTable(context.Background(), study.StudyID))
	require.NoError(t, db.Maintenance().CompactStudy(context.Background(), study.StudyID))
	record, err := db.GetStudyRecord(context.Background(), study.StudyID)
	require.NoError(t, err)
	assert.Len(t, record.SSTableFiles, 1)
}

func TestQueryChannelFloat32Range(t *testing.T) {
	db := openTestDB(t)
	study := mustCreateStudy(t, db, &domain.Study{
		Channels: []domain.ChannelDef{
			{ChannelID: 0, Label: "F3", DataType: domain.DataTypeFLOAT32, SampleRate: 100},
		},
	})

	want := []float32{1.0, 2.0, 3.0, 4.0, 5.0}
	_, err := db.WriteContinuousBatch(context.Background(), study.StudyID, 0, 0, domain.SampleBatch{DataType: domain.DataTypeFLOAT32, Float32: want})
	require.NoError(t, err)
	require.NoError(t, db.FlushMemTable(context.Background(), study.StudyID))

	// 100 Hz → 10ms per sample; query index 2..3 → 20ms..30ms (exclusive end at 40ms → indices 2,3)
	got, err := db.QueryChannelFloat32Range(context.Background(), study.StudyID, 0, 20_000, 40_000)
	require.NoError(t, err)
	assert.Equal(t, []float32{3.0, 4.0}, got)
}

func TestImportEDFSavesJobOnFailure(t *testing.T) {
	dir := t.TempDir()
	edfPath, err := edffixture.CreateEDFFileForTest(dir, 2, 10, 10)
	require.NoError(t, err)

	db := openTestDB(t)
	ctx, cancel := context.WithCancel(context.Background())
	importCtx := &cancelOnErrCheckContext{Context: ctx, cancel: cancel, cancelAt: 4}
	_, err = db.Imports().ImportEDF(importCtx, edfPath, domain.StudyAttrs{Lab: "fail"})
	var inc *ingest.IncompleteError
	require.ErrorAs(t, err, &inc)
	assert.NotEmpty(t, inc.JobID)
	assert.NotNil(t, inc.Study)

	study, resumeErr := db.Imports().ImportEDFResume(context.Background(), inc.JobID)
	require.NoError(t, resumeErr)
	assert.Equal(t, inc.Study.StudyID, study.StudyID)
}

type cancelOnErrCheckContext struct {
	context.Context
	cancel   context.CancelFunc
	checks   int
	cancelAt int
}

func (c *cancelOnErrCheckContext) Err() error {
	c.checks++
	if c.checks == c.cancelAt {
		c.cancel()
	}
	return c.Context.Err()
}

func TestRunCompactionAll(t *testing.T) {
	db := openTestDB(t)
	study := mustCreateStudy(t, db, &domain.Study{
		Channels: []domain.ChannelDef{
			{ChannelID: 0, Label: "F3", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 512},
		},
	})
	require.NoError(t, db.WriteSample(context.Background(), study.StudyID, 0, 0, 1))
	require.NoError(t, db.FlushMemTable(context.Background(), study.StudyID))
	require.NoError(t, db.WriteSample(context.Background(), study.StudyID, 0, 1, 2))
	require.NoError(t, db.FlushMemTable(context.Background(), study.StudyID))

	require.NoError(t, db.Maintenance().RunCompactionAll(context.Background()))
	record, err := db.GetStudyRecord(context.Background(), study.StudyID)
	require.NoError(t, err)
	var l1 int
	for _, ref := range record.SSTableFiles {
		if ref.Level == 1 && !ref.Tombstone {
			l1++
		}
	}
	assert.Equal(t, 1, l1)
}

func TestShortOverwritePreservesTailAcrossGenerations(t *testing.T) {
	ctx := context.Background()
	for mask := 0; mask < 4; mask++ {
		db := openTestDB(t)
		id := mustCreateStudy(t, db, &domain.Study{Channels: []domain.ChannelDef{{Label: "A", SampleRate: 10, DataType: domain.DataTypeADC_RAW_INT16}}}).StudyID
		check := func() {
			got, err := db.QueryChannelByIndex(ctx, id, 0, 0, 4)
			require.NoError(t, err)
			require.Equal(t, []int16{9, 8, 7, 4}, got, "flush mask %d", mask)
		}
		for i, v := range [][]int16{{1, 2, 3, 4}, {7}, {9, 8}} {
			_, err := db.WriteContinuousBatch(ctx, id, 0, []uint64{0, 2, 0}[i], domain.SampleBatch{DataType: domain.DataTypeADC_RAW_INT16, Int16: v})
			require.NoError(t, err)
			if mask&(1<<i) != 0 {
				require.NoError(t, db.FlushMemTable(ctx, id))
			}
		}
		check()
		require.NoError(t, db.FlushMemTable(ctx, id))
		check()
		require.NoError(t, db.Maintenance().CompactStudy(ctx, id))
		check()
	}
}

func TestSignalCoveragePreservesGapsAndDeduplicatesRetries(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	id := mustCreateStudy(t, db, &domain.Study{Channels: []domain.ChannelDef{{Label: "A", SampleRate: 10, DataType: domain.DataTypeADC_RAW_INT16}}}).StudyID
	for _, i := range []uint64{2, 7, 3} {
		_, err := db.WriteContinuousBatch(ctx, id, 0, i, domain.SampleBatch{DataType: domain.DataTypeADC_RAW_INT16, Int16: []int16{1, 2}})
		require.NoError(t, err)
		if i != 3 {
			require.NoError(t, db.FlushMemTable(ctx, id))
		}
	}
	for range 2 {
		spans, err := db.SignalCoverage(ctx, id)
		require.NoError(t, err)
		require.Equal(t, []domain.IndexRange{{Start: 2, End: 5}, {Start: 7, End: 9}}, spans[0])
		got, err := db.QueryChannelsByIndex(ctx, id, map[uint16]domain.IndexRange{0: {End: 10}})
		require.NoError(t, err)
		require.Equal(t, spans[0], got[0].Spans)
		require.NoError(t, db.FlushMemTable(ctx, id))
	}
}

func TestTransferTokenTracksLogicalEdits(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	id := mustCreateStudy(t, db, &domain.Study{Channels: []domain.ChannelDef{{Label: "A", SampleRate: 10, DataType: domain.DataTypeADC_RAW_INT16}}}).StudyID
	token := func() string {
		v, e := db.TransferToken(ctx, id)
		require.NoError(t, e)
		require.NotEmpty(t, v)
		return v
	}
	require.NoError(t, db.WriteSample(ctx, id, 0, 0, 123))
	first := token()
	require.NoError(t, db.FlushMemTable(ctx, id))
	require.Equal(t, first, token())
	require.NoError(t, db.WriteSample(ctx, id, 0, 0, 124))
	second := token()
	require.NotEqual(t, first, second)
	require.NoError(t, db.Events().AppendEvents(ctx, id, []domain.Event{{Type: "marker", Code: "A"}}))
	require.NotEqual(t, second, token())
}
