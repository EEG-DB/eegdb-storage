package db

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/errdefs"
	"github.com/EEG-DB/eegdb-storage/internal/idgen"
	"github.com/EEG-DB/eegdb-storage/internal/ingest"
	"github.com/EEG-DB/eegdb-storage/internal/storage"
)

// ImportJobStatus exposes resumable import progress without revealing local file paths.
type ImportJobStatus struct {
	JobID      string    `json:"job_id"`
	StudyID    string    `json:"study_id"`
	LastRecord int       `json:"last_record"`
	CreatedAt  time.Time `json:"created_at"`
}

// ListImportJobs returns pending EDF/BDF imports in creation order.
func (s *Imports) ListImportJobs(ctx context.Context) ([]ImportJobStatus, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.jobMu.Lock()
	defer s.jobMu.Unlock()
	s.operationMu.RLock()
	defer s.operationMu.RUnlock()
	jobs, err := ingest.ListImportJobs(s.dataDir)
	if err != nil {
		return nil, err
	}
	statuses := make([]ImportJobStatus, len(jobs))
	for i, job := range jobs {
		statuses[i] = ImportJobStatus{JobID: job.JobID, StudyID: job.StudyID, LastRecord: job.LastRecord, CreatedAt: job.CreatedAt}
	}
	return statuses, nil
}

func (s *Imports) savePartialImportJob(
	ctx context.Context,
	filePath, studyID string,
	attrs domain.StudyAttrs,
	result *ingest.ImportResult,
	removeSourceOnComplete bool,
) (*domain.Study, string, error) {
	study := s.buildStudyFromImportResult(studyID, attrs, result)
	if err := s.createStudy(ctx, study); err != nil {
		return nil, "", err
	}
	if len(study.Channels) > 0 {
		s.memtables.SetStudyChannels(studyID, study.Channels)
	}
	jobID, err := idgen.GenerateStudyID()
	if err != nil {
		return study.Study, "", err
	}
	job := &ingest.ImportJob{
		JobID:                  jobID,
		FilePath:               filePath,
		StudyID:                studyID,
		LastRecord:             result.LastRecord,
		SSTablePath:            result.SSTablePath,
		Attrs:                  attrs,
		CreatedAt:              time.Now().UTC(),
		RemoveSourceOnComplete: removeSourceOnComplete,
	}
	if err := ingest.SaveImportJob(s.dataDir, job); err != nil {
		return study.Study, "", err
	}
	return study.Study, jobID, nil
}

// ImportEDFResume resumes an interrupted EDF import.
func (s *Imports) ImportEDFResume(ctx context.Context, jobID string) (*domain.Study, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.jobMu.Lock()
	defer s.jobMu.Unlock()
	s.operationMu.RLock()
	defer s.operationMu.RUnlock()

	job, err := ingest.LoadImportJob(s.dataDir, jobID)
	if err != nil {
		return nil, err
	}
	result, err := s.importer.ImportFromRecordContext(ctx, job.FilePath, job.StudyID, job.Attrs, job.LastRecord, job.SSTablePath)
	if ctxErr := ctx.Err(); ctxErr != nil {
		return nil, ctxErr
	}
	if err != nil {
		return nil, err
	}
	var ref *domain.SSTableRef
	if result.SSTablePath != "" {
		published := domain.SSTableRef{
			FilePath:  result.SSTablePath,
			Level:     0,
			CreatedAt: time.Now().UTC(),
		}
		if size, statErr := s.sstableFiles.Size(result.SSTablePath); statErr == nil {
			published.DataSize = size
		}
		published.IndexRange = domain.IndexRange{Start: result.StartIndex, End: result.EndIndex}
		published.NumBlocks = result.NumBlocks
		ref = &published
	}
	endIndex := result.EndIndex
	if result.Completed {
		endIndex = uint64(result.NumSamples)
	}
	if err := s.store.PublishImportProgress(ctx, job.StudyID, ref, result.Events, endIndex, result.NumSamples); err != nil {
		return nil, err
	}
	s.transferTokens.Delete(job.StudyID)
	study, err := s.store.Get(ctx, job.StudyID)
	if err != nil {
		return nil, err
	}
	if result.Completed {
		if err := ingest.DeleteImportJob(s.dataDir, jobID); err != nil {
			s.logger.Warn("delete completed import job failed", "job_id", jobID, "err", err)
		}
		if job.RemoveSourceOnComplete {
			if err := os.Remove(job.FilePath); err != nil && !os.IsNotExist(err) {
				s.logger.Warn("delete completed import source failed", "job_id", jobID, "path", job.FilePath, "err", err)
			}
		}
	} else {
		job.LastRecord = result.LastRecord
		job.SSTablePath = result.SSTablePath
		if err := ingest.SaveImportJob(s.dataDir, job); err != nil {
			return study.Study, err
		}
	}
	return study.Study, nil
}

// CancelImport removes a pending resume job and logically deletes its partial Study.
func (s *Imports) CancelImport(ctx context.Context, jobID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.jobMu.Lock()
	defer s.jobMu.Unlock()
	job, err := ingest.LoadImportJob(s.dataDir, jobID)
	if err != nil {
		return err
	}
	if s.deleteStudy == nil {
		return fmt.Errorf("study deletion is unavailable")
	}
	if _, err := s.store.Get(ctx, job.StudyID); err == nil {
		if err := s.deleteStudy(ctx, job.StudyID); err != nil {
			return fmt.Errorf("delete partial import study: %w", err)
		}
	} else if !errors.Is(err, errdefs.ErrNotFound) {
		return fmt.Errorf("load partial import study: %w", err)
	}
	if err := ingest.DeleteImportJob(s.dataDir, jobID); err != nil {
		return fmt.Errorf("delete import job: %w", err)
	}
	if job.RemoveSourceOnComplete {
		if err := os.Remove(job.FilePath); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove owned import source: %w", err)
		}
	}
	return nil
}

// ImportEDFPartial imports at most maxRecords EDF data records and saves a resume job if incomplete.
func (s *Imports) ImportEDFPartial(ctx context.Context, filePath string, attrs domain.StudyAttrs, maxRecords int) (*domain.Study, string, error) {
	s.operationMu.RLock()
	defer s.operationMu.RUnlock()

	studyID, err := idgen.GenerateStudyID()
	if err != nil {
		return nil, "", fmt.Errorf("generate study ID: %w", err)
	}
	result, err := s.importer.ImportWithMaxRecords(filePath, studyID, attrs, maxRecords)
	if err != nil {
		return nil, "", err
	}
	study := s.buildStudyFromImportResult(studyID, attrs, result)
	if err := s.createStudy(ctx, study); err != nil {
		_ = s.sstableFiles.Remove(result.SSTablePath)
		return nil, "", err
	}
	if len(study.Channels) > 0 {
		s.memtables.SetStudyChannels(studyID, study.Channels)
	}
	if result.Completed {
		return study.Study, "", nil
	}
	jobID, err := idgen.GenerateStudyID()
	if err != nil {
		return study.Study, "", fmt.Errorf("generate job ID: %w", err)
	}
	job := &ingest.ImportJob{
		JobID:       jobID,
		FilePath:    filePath,
		StudyID:     studyID,
		LastRecord:  result.LastRecord,
		SSTablePath: result.SSTablePath,
		Attrs:       attrs,
		CreatedAt:   time.Now().UTC(),
	}
	if err := ingest.SaveImportJob(s.dataDir, job); err != nil {
		return study.Study, "", err
	}
	return study.Study, jobID, nil
}

func (s *Imports) buildStudyFromImportResult(studyID string, attrs domain.StudyAttrs, result *ingest.ImportResult) *storage.StudyRecord {
	var dataSize int64
	if size, statErr := s.sstableFiles.Size(result.SSTablePath); statErr == nil {
		dataSize = size
	}
	return &storage.StudyRecord{Study: &domain.Study{
		StudyID:             studyID,
		Name:                studyID,
		PatientID:           result.PatientID,
		CreatedAt:           time.Now().UTC(),
		Attributes:          attrs,
		Channels:            result.Channels,
		Events:              result.Events,
		DataRecordDurSec:    result.DataRecordDurSec,
		RecordStartTime:     result.StartTime,
		SourceFileFormat:    result.SourceFileFormat,
		SourceFormatWarning: result.SourceFormatWarning,
		StartIndex:          result.StartIndex,
		EndIndex:            result.EndIndex,
		NumSamples:          result.NumSamples,
	}, SSTableFiles: []domain.SSTableRef{{
		FilePath:   result.SSTablePath,
		Level:      0,
		CreatedAt:  time.Now().UTC(),
		IndexRange: domain.IndexRange{Start: result.StartIndex, End: result.EndIndex},
		NumBlocks:  result.NumBlocks,
		DataSize:   dataSize,
	}},
	}
}
