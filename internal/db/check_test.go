package db

import (
	"context"
	"os"
	"testing"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/maintenance"
	"github.com/EEG-DB/eegdb-storage/internal/sstable"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDBCheckReportsHealthyFlushedStudy(t *testing.T) {
	db := openTestDB(t)
	study := mustCreateStudy(t, db, &domain.Study{
		Name: "healthy check",
		Channels: []domain.ChannelDef{
			{ChannelID: 0, Label: "Cz", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 1000},
		},
	})
	for i := 0; i < 8; i++ {
		require.NoError(t, db.WriteSample(context.Background(), study.StudyID, 0, uint64(i), int16(i)))
	}
	require.NoError(t, db.FlushMemTable(context.Background(), study.StudyID))

	result, err := db.Maintenance().CheckWithOptions(context.Background(), maintenance.CheckOptions{})
	require.NoError(t, err)
	assert.True(t, result.OK)
	assert.Equal(t, 1, result.Studies)
	assert.Equal(t, 1, result.CheckedSSTables)
	assert.Greater(t, result.CheckedBlocks, 0)
	assert.Equal(t, result.CheckedBlocks, result.VerifiedChecksumBlocks)
	assert.Empty(t, result.Issues)
}

func TestDBCheckReportsStudyMetadataProblems(t *testing.T) {
	db := openTestDB(t)
	study := mustCreateStudy(t, db, &domain.Study{
		Name: "broken metadata check",
		Channels: []domain.ChannelDef{
			{ChannelID: 0, Label: "Cz", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 1000},
		},
	})
	stored, err := db.GetStudy(context.Background(), study.StudyID)
	require.NoError(t, err)
	stored.StartIndex = 10
	stored.EndIndex = 2
	stored.NumSamples = 99
	require.NoError(t, db.store.Update(context.Background(), stored))

	result, err := db.Maintenance().CheckWithOptions(context.Background(), maintenance.CheckOptions{Quick: true})
	require.NoError(t, err)
	assert.False(t, result.OK)
	assert.GreaterOrEqual(t, result.InvalidStudies, 1)
}

func TestDBCheckReportsStudyCoverageMismatch(t *testing.T) {
	db := openTestDB(t)
	study := mustCreateStudy(t, db, &domain.Study{
		Name: "coverage mismatch",
		Channels: []domain.ChannelDef{
			{ChannelID: 0, Label: "Cz", DataType: domain.DataTypeADC_RAW_INT16, SampleRate: 1000},
		},
	})
	for i := 0; i < 8; i++ {
		require.NoError(t, db.WriteSample(context.Background(), study.StudyID, 0, uint64(i), int16(i)))
	}
	require.NoError(t, db.FlushMemTable(context.Background(), study.StudyID))

	stored, err := db.GetStudy(context.Background(), study.StudyID)
	require.NoError(t, err)
	stored.EndIndex = 99
	stored.NumSamples = 99
	require.NoError(t, db.store.Update(context.Background(), stored))

	result, err := db.Maintenance().CheckWithOptions(context.Background(), maintenance.CheckOptions{Quick: true})
	require.NoError(t, err)
	assert.True(t, result.OK)
	assert.GreaterOrEqual(t, result.IndexRangeMismatches, 1)
	assert.Contains(t, checkIssueMessages(result), "study end_index=99 but sstable coverage ends at 8")
}

func checkIssueMessages(result *maintenance.CheckResult) []string {
	out := make([]string, 0, len(result.Issues))
	for _, issue := range result.Issues {
		out = append(out, issue.Message)
	}
	return out
}

func TestBlockCRCCheckedByMaintenanceOnly(t *testing.T) {
	db := openTestDB(t)
	ctx := t.Context()
	s := mustCreateStudy(t, db, &domain.Study{Channels: []domain.ChannelDef{{Label: "C3", SampleRate: 256, DataType: domain.DataTypeADC_RAW_INT16}}})
	require.NoError(t, db.WriteSample(ctx, s.StudyID, 0, 0, 42))
	require.NoError(t, db.FlushMemTable(ctx, s.StudyID))
	ref := singleActiveTable(t, db, s.StudyID)
	r, err := sstable.NewReader(ref.FilePath)
	require.NoError(t, err)
	e := r.BlockIndexEntries()[0]
	require.NoError(t, r.Close())
	data, err := os.ReadFile(ref.FilePath)
	require.NoError(t, err)
	data[e.Offset+uint64(e.Size)-1] ^= 1
	require.NoError(t, os.WriteFile(ref.FilePath, data, 0600))
	values, err := db.QueryChannelByIndex(ctx, s.StudyID, 0, 0, 1)
	require.NoError(t, err)
	require.Equal(t, []int16{42}, values)
	_, err = db.SignalCoverage(ctx, s.StudyID)
	require.NoError(t, err)
	_, err = db.signalCoverage(ctx, s.StudyID, true)
	require.ErrorContains(t, err, "CRC mismatch")
	result, err := db.Maintenance().Check(ctx)
	require.NoError(t, err)
	require.False(t, result.OK)
	require.Equal(t, 1, result.CorruptSSTables)
	_, err = db.Maintenance().Backup(ctx, t.TempDir())
	require.ErrorContains(t, err, "pre-backup check failed")
	changed, err := db.Maintenance().ArchiveStudy(ctx, s.StudyID)
	require.ErrorContains(t, err, "CRC mismatch")
	require.False(t, changed)
	require.Equal(t, ref.FilePath, singleActiveTable(t, db, s.StudyID).FilePath)
	require.NoError(t, db.WriteSample(ctx, s.StudyID, 0, 0, 77))
	require.NoError(t, db.FlushMemTable(ctx, s.StudyID))
	require.ErrorContains(t, db.Maintenance().CompactStudy(ctx, s.StudyID), "CRC mismatch")
}
