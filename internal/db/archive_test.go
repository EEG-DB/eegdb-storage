package db

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/sstable"
	"github.com/stretchr/testify/require"
)

func singleActiveTable(t *testing.T, db *Database, id string) domain.SSTableRef {
	t.Helper()
	record, err := db.GetStudyRecord(t.Context(), id)
	require.NoError(t, err)
	var active []domain.SSTableRef
	for _, ref := range record.SSTableFiles {
		if !ref.Tombstone {
			active = append(active, ref)
		}
	}
	require.Len(t, active, 1)
	return active[0]
}

func TestArchiveStudySingleInput(t *testing.T) {
	for level, name := range []string{"L0", "L1"} {
		t.Run(name, func(t *testing.T) {
			opts := DefaultOptions()
			opts.DataDir = t.TempDir()
			opts.ImportWindowDurationMs = 1000
			opts.CompactL2WindowDurationMs = 16000
			opts.CompactL2Columnar = true
			opts.CompactL2SharedHuffman = true
			db, err := Open(opts)
			require.NoError(t, err)
			defer db.Close()
			ctx := t.Context()
			study, err := db.Imports().ImportEDF(ctx, createEDFFile(t, 2, 16, 32), domain.StudyAttrs{})
			require.NoError(t, err)
			id := study.StudyID
			if level == 1 {
				require.NoError(t, db.WriteSample(ctx, id, 0, 33, -111))
				require.NoError(t, db.FlushMemTable(ctx, id))
				// Archiving cannot skip over other active inputs.
				changed, err := db.Maintenance().ArchiveStudy(ctx, id)
				require.NoError(t, err)
				require.False(t, changed)
				require.NoError(t, db.Maintenance().CompactStudy(ctx, id))
			}
			before := singleActiveTable(t, db, id)
			require.Equal(t, level, before.Level)
			require.NoError(t, db.Maintenance().CompactStudy(ctx, id))
			require.Equal(t, before.FilePath, singleActiveTable(t, db, id).FilePath)
			ranges := map[uint16]domain.IndexRange{0: {End: 512}, 1: {End: 512}}
			want, err := db.QueryChannelsByIndex(ctx, id, ranges)
			require.NoError(t, err)
			if level == 1 {
				require.Equal(t, int16(-111), want[0].Int16[33])
			}
			changed, err := db.Maintenance().ArchiveStudy(ctx, id)
			require.NoError(t, err)
			require.True(t, changed)
			after := singleActiveTable(t, db, id)
			require.Equal(t, 2, after.Level)
			require.Less(t, after.DataSize, before.DataSize)
			require.Equal(t, before.MaxWriteSequence, after.MaxWriteSequence)
			header, err := sstable.ReadHeader(after.FilePath)
			require.NoError(t, err)
			require.Equal(t, opts.CompactL2WindowDurationMs, header.WindowDurationMs)
			retired, err := sstable.IsTombstone(before.FilePath)
			require.NoError(t, err)
			require.True(t, retired)
			got, err := db.QueryChannelsByIndex(ctx, id, ranges)
			require.NoError(t, err)
			require.Equal(t, want, got)
			changed, err = db.Maintenance().ArchiveStudy(ctx, id)
			require.NoError(t, err)
			require.False(t, changed)
		})
	}
}

func TestArchiveStudyKeepsOriginalOnGrowthOrFailure(t *testing.T) {
	db := openTestDB(t)
	ctx := t.Context()
	study, err := db.Imports().ImportEDF(ctx, createEDFFile(t, 1, 10, 32), domain.StudyAttrs{})
	require.NoError(t, err)
	id := study.StudyID
	input := singleActiveTable(t, db, id)
	before, err := os.ReadFile(input.FilePath)
	require.NoError(t, err)
	checkOriginal := func() {
		t.Helper()
		require.Equal(t, input, singleActiveTable(t, db, id))
		after, err := os.ReadFile(input.FilePath)
		require.NoError(t, err)
		require.Equal(t, before, after)
		paths, err := filepath.Glob(filepath.Join(db.dataDir, "sstables", "*.edb"))
		require.NoError(t, err)
		require.Equal(t, []string{input.FilePath}, paths)
	}

	// Ten repeated file directories and indexes must count against the input.
	m := db.Maintenance()
	m.compactionTargetFileSize = 1
	m.compactL2WindowDurationMs = 1000
	m.maybeOffload = func(context.Context, string, *domain.SSTableRef) error {
		t.Fatal("a larger archive should never reach offload")
		return nil
	}
	changed, err := m.ArchiveStudy(ctx, id)
	require.NoError(t, err)
	require.False(t, changed)
	checkOriginal()

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	changed, err = m.ArchiveStudy(canceled, id)
	require.ErrorIs(t, err, context.Canceled)
	require.False(t, changed)
	checkOriginal()
}

func TestArchiveStudyCleansUnpublishedOutput(t *testing.T) {
	opts := DefaultOptions()
	opts.DataDir = t.TempDir()
	opts.ImportWindowDurationMs = 1000
	opts.CompactL2WindowDurationMs = 10000
	db, err := Open(opts)
	require.NoError(t, err)
	defer db.Close()
	study, err := db.Imports().ImportEDF(t.Context(), createEDFFile(t, 1, 10, 32), domain.StudyAttrs{})
	require.NoError(t, err)
	before := singleActiveTable(t, db, study.StudyID)
	failure := errors.New("offload failed")
	var candidate string
	db.Maintenance().maybeOffload = func(_ context.Context, _ string, ref *domain.SSTableRef) error {
		candidate = ref.FilePath
		return failure
	}
	changed, err := db.Maintenance().ArchiveStudy(t.Context(), study.StudyID)
	require.ErrorIs(t, err, failure)
	require.False(t, changed)
	require.NotEmpty(t, candidate)
	require.NoFileExists(t, candidate)
	require.Equal(t, before, singleActiveTable(t, db, study.StudyID))
}
