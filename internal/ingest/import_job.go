package ingest

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
)

// ImportJob tracks a resumable EDF import.
type ImportJob struct {
	JobID                  string            `json:"job_id"`
	FilePath               string            `json:"file_path"`
	StudyID                string            `json:"study_id"`
	LastRecord             int               `json:"last_record"`
	SSTablePath            string            `json:"sstable_path,omitempty"`
	Attrs                  domain.StudyAttrs `json:"attrs"`
	CreatedAt              time.Time         `json:"created_at"`
	RemoveSourceOnComplete bool              `json:"remove_source_on_complete,omitempty"`
}

func importJobsDir(dataDir string) string {
	return filepath.Join(dataDir, "import_jobs")
}

// SaveImportJob persists an import job to disk.
func SaveImportJob(dataDir string, job *ImportJob) error {
	if job == nil {
		return fmt.Errorf("import job is required")
	}
	if err := validateImportJobID(job.JobID); err != nil {
		return err
	}
	if err := os.MkdirAll(importJobsDir(dataDir), 0755); err != nil {
		return err
	}
	path := filepath.Join(importJobsDir(dataDir), job.JobID+".json")
	data, err := json.MarshalIndent(job, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(importJobsDir(dataDir), ".import-job-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer os.Remove(tmpPath)
	if err := tmp.Chmod(0o640); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, path)
}

// LoadImportJob loads a persisted import job.
func LoadImportJob(dataDir, jobID string) (*ImportJob, error) {
	if err := validateImportJobID(jobID); err != nil {
		return nil, err
	}
	path := filepath.Join(importJobsDir(dataDir), jobID+".json")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("load import job: %w", err)
	}
	var job ImportJob
	if err := json.Unmarshal(data, &job); err != nil {
		return nil, fmt.Errorf("parse import job: %w", err)
	}
	return &job, nil
}

// ListImportJobs returns persisted import jobs ordered by creation time.
func ListImportJobs(dataDir string) ([]*ImportJob, error) {
	entries, err := os.ReadDir(importJobsDir(dataDir))
	if os.IsNotExist(err) {
		return []*ImportJob{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list import jobs: %w", err)
	}
	jobs := make([]*ImportJob, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		jobID := strings.TrimSuffix(entry.Name(), ".json")
		job, err := LoadImportJob(dataDir, jobID)
		if err != nil {
			return nil, err
		}
		jobs = append(jobs, job)
	}
	sort.Slice(jobs, func(i, j int) bool {
		if jobs[i].CreatedAt.Equal(jobs[j].CreatedAt) {
			return jobs[i].JobID < jobs[j].JobID
		}
		return jobs[i].CreatedAt.Before(jobs[j].CreatedAt)
	})
	return jobs, nil
}

// DeleteImportJob removes a completed import job file.
func DeleteImportJob(dataDir, jobID string) error {
	if err := validateImportJobID(jobID); err != nil {
		return err
	}
	path := filepath.Join(importJobsDir(dataDir), jobID+".json")
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func validateImportJobID(jobID string) error {
	if jobID == "" || len(jobID) > 64 || strings.TrimSpace(jobID) != jobID {
		return fmt.Errorf("invalid import job ID")
	}
	for _, r := range jobID {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			continue
		}
		return fmt.Errorf("invalid import job ID")
	}
	return nil
}
