package db

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/idgen"
	"github.com/EEG-DB/eegdb-storage/internal/ingest"
	"github.com/EEG-DB/eegdb-storage/internal/logging"
	"github.com/EEG-DB/eegdb-storage/internal/storage"
)

// ImportEDF imports an EDF file as a new study.
func (s *Imports) ImportEDF(ctx context.Context, filePath string, attrs domain.StudyAttrs) (*domain.Study, error) {
	return s.ImportEDFWithSource(ctx, filePath, attrs, nil)
}

// ImportEDFWithSource imports an EDF/BDF file and records source provenance.
func (s *Imports) ImportEDFWithSource(ctx context.Context, filePath string, attrs domain.StudyAttrs, source *domain.SourceFileMetadata) (*domain.Study, error) {
	return s.importEDFWithSource(ctx, filePath, attrs, source, false)
}

// ImportUploadedEDF imports a transfer-owned temporary file. If the import is
// interrupted, ownership is persisted with the resume job so completion can
// safely remove the upload.
func (s *Imports) ImportUploadedEDF(ctx context.Context, filePath string, attrs domain.StudyAttrs, source *domain.SourceFileMetadata) (*domain.Study, error) {
	return s.importEDFWithSource(ctx, filePath, attrs, source, true)
}

func (s *Imports) importEDFWithSource(
	ctx context.Context,
	filePath string,
	attrs domain.StudyAttrs,
	source *domain.SourceFileMetadata,
	removeSourceOnComplete bool,
) (*domain.Study, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.operationMu.RLock()
	defer s.operationMu.RUnlock()
	studyID, err := idgen.GenerateStudyID()
	if err != nil {
		return nil, fmt.Errorf("generate study ID: %w", err)
	}
	defer logging.StartTimer(s.logger, "import_edf", "file_path", filePath, "study_id", studyID)()
	s.logger.Info("importing EDF", "file_path", filePath, "study_id", studyID)
	importFile := s.importer.ImportContext
	if source == nil || source.SHA256 == "" {
		importFile = s.importer.ImportWithSHA256
	}
	result, err := importFile(ctx, filePath, studyID, attrs)
	if ctxErr := ctx.Err(); ctxErr != nil {
		if result != nil && !result.Completed && result.LastRecord > 0 && result.SSTablePath != "" {
			persistCtx := context.WithoutCancel(ctx)
			study, jobID, saveErr := s.savePartialImportJob(persistCtx, filePath, studyID, attrs, result, removeSourceOnComplete)
			if saveErr == nil {
				return study, &ingest.IncompleteError{Study: study, JobID: jobID, Cause: ctxErr}
			}
			return nil, errors.Join(ctxErr, fmt.Errorf("save interrupted import: %w", saveErr))
		}
		if result != nil && result.Completed && result.SSTablePath != "" {
			// Canceled after the last block, before publishing the study.
			if removeErr := s.sstableFiles.Remove(result.SSTablePath); removeErr != nil {
				return nil, errors.Join(ctxErr, removeErr)
			}
		}
		return nil, ctxErr
	}
	if err != nil {
		if result != nil && !result.Completed && result.LastRecord > 0 && result.SSTablePath != "" {
			study, jobID, saveErr := s.savePartialImportJob(ctx, filePath, studyID, attrs, result, removeSourceOnComplete)
			if saveErr == nil {
				return study, &ingest.IncompleteError{Study: study, JobID: jobID, Cause: err}
			}
		}
		s.logger.Error("import EDF failed", "file_path", filePath, "err", err)
		return nil, fmt.Errorf("import edf: %w", err)
	}
	sourceMeta := s.sourceFileMetadata(ctx, filePath, source, result.SourceSHA256)
	sourceMeta.Format = result.SourceFileFormat
	var dataSize int64
	if size, statErr := s.sstableFiles.Size(result.SSTablePath); statErr == nil {
		dataSize = size
	}
	study := &storage.StudyRecord{Study: &domain.Study{
		StudyID: studyID, Name: studyID, PatientID: result.PatientID,
		CreatedAt: time.Now().UTC(), Attributes: attrs, Channels: result.Channels,
		Events: result.Events, DataRecordDurSec: result.DataRecordDurSec,
		RecordStartTime: result.StartTime, SourceFileFormat: result.SourceFileFormat,
		SourceFormatWarning: result.SourceFormatWarning, SourceFile: sourceMeta,
		StartIndex: result.StartIndex, EndIndex: result.EndIndex, NumSamples: result.NumSamples,
	}, SSTableFiles: []domain.SSTableRef{{
		FilePath: result.SSTablePath, IndexRange: domain.IndexRange{Start: result.StartIndex, End: result.EndIndex},
		NumBlocks: result.NumBlocks, DataSize: dataSize,
	}},
	}
	if !removeSourceOnComplete {
		study.SourceStoredPath = filePath
	}
	if err := s.createStudy(ctx, study); err != nil {
		_ = s.sstableFiles.Remove(result.SSTablePath)
		return nil, fmt.Errorf("create study: %w", err)
	}
	if len(study.Channels) > 0 {
		s.memtables.SetStudyChannels(studyID, study.Channels)
	}
	s.logger.Info("EDF import complete", "study_id", studyID, "channels", result.NumChannels,
		"samples", result.NumSamples, "blocks", result.NumBlocks, "duration", result.Duration)
	return study.Study, nil
}

func (s *Imports) sourceFileMetadata(ctx context.Context, filePath string, source *domain.SourceFileMetadata, importedSHA256 string) *domain.SourceFileMetadata {
	meta := &domain.SourceFileMetadata{}
	if source != nil {
		*meta = *source
	}
	if meta.OriginalName == "" {
		meta.OriginalName = filepath.Base(filePath)
	}
	if meta.ImportedAt.IsZero() {
		meta.ImportedAt = time.Now().UTC()
	}
	if meta.SoftwareVersion == "" {
		meta.SoftwareVersion = domain.EEGDBVersion
	}
	if fi, err := os.Stat(filePath); err == nil {
		meta.SizeBytes = fi.Size()
		meta.ModifiedAt = fi.ModTime().UTC()
	}
	meta.SHA256 = cmp.Or(meta.SHA256, importedSHA256)
	if meta.SHA256 == "" {
		if sum, err := fileSHA256(ctx, filePath); err == nil {
			meta.SHA256 = sum
		}
	}
	return meta
}
