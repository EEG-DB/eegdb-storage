package db

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLegacyImportJobRoundTrip(t *testing.T) {
	dataDir := t.TempDir()
	job := &legacyImportJob{
		JobID:     "job-123",
		FilePath:  "/tmp/source.edf",
		StudyID:   "study-123",
		CreatedAt: time.Now().UTC(),
	}

	require.NoError(t, saveLegacyJob(dataDir, job))
	loaded, err := loadLegacyJob(dataDir, job.JobID)
	require.NoError(t, err)
	assert.Equal(t, job, loaded)
}

func TestLegacyImportJobRejectsPathTraversalIDs(t *testing.T) {
	dataDir := t.TempDir()
	invalidIDs := []string{
		"../job",
		`..\job`,
		"/absolute",
		"nested/job",
		"job.json",
		" job",
	}

	for _, jobID := range invalidIDs {
		t.Run(jobID, func(t *testing.T) {
			err := saveLegacyJob(dataDir, &legacyImportJob{JobID: jobID})
			assert.Error(t, err)
			_, err = loadLegacyJob(dataDir, jobID)
			assert.Error(t, err)
		})
	}
}
