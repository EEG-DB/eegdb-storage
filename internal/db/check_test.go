package db

import (
	"context"
	"testing"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/maintenance"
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
