package ingest

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestImportJobRoundTrip(t *testing.T) {
	dataDir := t.TempDir()
	job := &ImportJob{
		JobID:     "job-123",
		FilePath:  "/tmp/source.edf",
		StudyID:   "study-123",
		CreatedAt: time.Now().UTC(),
	}

	require.NoError(t, SaveImportJob(dataDir, job))
	loaded, err := LoadImportJob(dataDir, job.JobID)
	require.NoError(t, err)
	assert.Equal(t, job, loaded)
	require.NoError(t, DeleteImportJob(dataDir, job.JobID))
}

func TestImportJobRejectsPathTraversalIDs(t *testing.T) {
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
			err := SaveImportJob(dataDir, &ImportJob{JobID: jobID})
			assert.Error(t, err)
			_, err = LoadImportJob(dataDir, jobID)
			assert.Error(t, err)
			assert.Error(t, DeleteImportJob(dataDir, jobID))
		})
	}
}
