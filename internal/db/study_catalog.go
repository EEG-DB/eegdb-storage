package db

import (
	"context"
	"crypto/rand"
	"fmt"
	"time"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/errdefs"
	"github.com/EEG-DB/eegdb-storage/internal/idgen"
	"github.com/EEG-DB/eegdb-storage/internal/logging"
	"github.com/EEG-DB/eegdb-storage/internal/meta"
	"github.com/EEG-DB/eegdb-storage/internal/sstable"
	"github.com/EEG-DB/eegdb-storage/internal/storage"
)

// CreateStudy creates a study, assigning an ID when one is not supplied.
func (db *Database) CreateStudy(ctx context.Context, study *domain.Study) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	db.opMu.RLock()
	defer db.opMu.RUnlock()
	return db.createStudy(ctx, storage.NewStudyRecord(study))
}

// CreateStudyMetadata creates a study from public catalog fields.
func (db *Database) CreateStudyMetadata(ctx context.Context, metadata *domain.StudyMetadata) (*domain.StudyMetadata, error) {
	if metadata == nil {
		return nil, errdefs.InvalidArgument("study metadata is required")
	}
	study := &domain.Study{
		Modalities: metadata.Modalities, FirstSample: metadata.FirstSample, MeasurementTime: metadata.MeasurementTime, Geometry: metadata.Geometry, Name: metadata.Name, Attributes: metadata.Attributes, Channels: metadata.Channels,
		SubjectID: metadata.SubjectID, PatientID: metadata.PatientID,
		DataRecordDurSec: metadata.DataRecordDurSec, RecordStartTime: metadata.RecordStartTime,
		SourceFileFormat: metadata.SourceFileFormat, SourceFormatWarning: metadata.SourceFormatWarning,
	}
	if metadata.SourceFile != nil {
		study.SourceFile = &domain.SourceFileMetadata{
			OriginalName: metadata.SourceFile.OriginalName, SourceURI: metadata.SourceFile.SourceURI,
			Format: metadata.SourceFile.Format, SHA256: metadata.SourceFile.SHA256,
			SizeBytes: metadata.SourceFile.SizeBytes, ModifiedAt: metadata.SourceFile.ModifiedAt,
			ImportedAt: metadata.SourceFile.ImportedAt, ImportedBy: metadata.SourceFile.ImportedBy,
			SoftwareVersion: metadata.SourceFile.SoftwareVersion,
		}
	}
	if err := db.CreateStudy(ctx, study); err != nil {
		return nil, err
	}
	return study.Metadata(), nil
}

func (db *Database) createStudy(ctx context.Context, study *storage.StudyRecord) error {
	if study == nil || study.Study == nil {
		return errdefs.InvalidArgument("study is required")
	}
	channels, err := domain.NormalizeChannelDefinitions(study.Channels)
	if err != nil {
		return errdefs.InvalidArgument(err.Error())
	}
	study.Channels = channels
	if err := study.Study.ValidateGeometry(); err != nil {
		return errdefs.InvalidArgument(err.Error())
	}
	if study.StudyID == "" {
		studyID, err := idgen.GenerateStudyID()
		if err != nil {
			db.logger.Error("generate study ID failed", "err", err)
			return fmt.Errorf("generate study ID: %w", err)
		}
		study.StudyID = studyID
	}
	if study.CreatedAt.IsZero() {
		study.CreatedAt = time.Now().UTC()
	}
	if err := db.store.CreateRecord(ctx, study); err != nil {
		db.logger.Error("create study failed", "study_id", study.StudyID, "err", err)
		return fmt.Errorf("store study: %w", err)
	}
	if len(study.Channels) > 0 {
		db.memtables.SetStudyChannels(study.StudyID, study.Channels)
	}
	db.logger.Info("study created", "study_id", study.StudyID)
	return nil
}

func (db *Database) IngestState(ctx context.Context, studyID string) (string, string, error) {
	return db.store.IngestState(ctx, studyID)
}
func (db *Database) SetIngestState(ctx context.Context, studyID, state, detail string) error {
	db.opMu.Lock()
	defer db.opMu.Unlock()
	return db.store.SetIngestState(ctx, studyID, state, detail)
}

// GetStudy retrieves a domain study by ID.
func (db *Database) GetStudy(ctx context.Context, studyID string) (*domain.Study, error) {
	record, err := db.GetStudyRecord(ctx, studyID)
	if err != nil {
		return nil, err
	}
	return record.Study, nil
}

// GetStudyRecord retrieves database-local state for maintenance and export.
func (db *Database) GetStudyRecord(ctx context.Context, studyID string) (*storage.StudyRecord, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	study, err := db.store.Get(ctx, studyID)
	if err != nil {
		db.logger.Warn("get study failed", "study_id", studyID, "err", err)
		return nil, err
	}
	db.logger.Debug("study retrieved", "study_id", studyID)
	return study, nil
}

// GetStudyMetadata returns the public catalog projection of a study.
func (db *Database) GetStudyMetadata(ctx context.Context, studyID string) (*domain.StudyMetadata, error) {
	m, err := db.store.GetStudyMetadata(ctx, studyID)
	if err != nil {
		return nil, err
	}
	state, _, err := db.store.IngestState(ctx, studyID)
	if err != nil {
		return nil, err
	}
	m.IngestState = state
	return m, nil
}

// UpdateStudy updates a study.
func (db *Database) UpdateStudy(ctx context.Context, study *domain.Study) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	db.opMu.RLock()
	defer db.opMu.RUnlock()
	db.transferTokens.Delete(study.StudyID)
	if err := db.store.UpdateCatalog(ctx, study); err != nil {
		db.logger.Error("update study failed", "study_id", study.StudyID, "err", err)
		return err
	}
	if len(study.Channels) > 0 {
		db.memtables.SetStudyChannels(study.StudyID, study.Channels)
	}
	db.logger.Info("study updated", "study_id", study.StudyID)
	return nil
}

// UpdateStudyMetadata applies a user-managed metadata patch. Signal channel
// definitions and storage state cannot be changed through the catalog API.
func (db *Database) UpdateStudyMetadata(ctx context.Context, studyID string, update domain.StudyMetadataUpdate) (*domain.StudyMetadata, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	db.opMu.RLock()
	defer db.opMu.RUnlock()
	db.transferTokens.Delete(studyID)
	if err := db.store.PatchCatalog(ctx, studyID, update); err != nil {
		return nil, err
	}
	return db.store.GetStudyMetadata(ctx, studyID)
}

// DeleteStudy logically deletes a study and schedules physical cleanup.
func (db *Database) DeleteStudy(ctx context.Context, studyID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	db.opMu.Lock()
	defer db.opMu.Unlock()
	db.transferTokens.Delete(studyID)
	db.sstableReadMu.Lock()
	defer db.sstableReadMu.Unlock()
	_, err := db.store.Get(ctx, studyID)
	if err == nil {
		if err := db.FlushMemTable(ctx, studyID); err != nil {
			db.logger.Error("flush before delete failed", "study_id", studyID, "err", err)
			return fmt.Errorf("flush before delete: %w", err)
		}
	}
	candidate, err := db.store.PrepareStudyDeletion(ctx, studyID, time.Now().UTC())
	if err != nil {
		return err
	}
	if err := db.finishStudyDeletion(ctx, candidate); err != nil {
		return err
	}
	db.logger.Info("study deleted", "study_id", studyID)
	return nil
}

func (db *Database) finishStudyDeletion(ctx context.Context, candidate *meta.DeletionCandidate) error {
	studyID := candidate.Study.StudyID
	db.memtables.DropStudy(studyID)
	if db.wal != nil {
		if err := db.wal.RemoveStudy(studyID); err != nil {
			return fmt.Errorf("remove study WAL: %w", err)
		}
	}
	for _, ref := range candidate.Study.SSTableFiles {
		if ref.FilePath == "" {
			continue
		}
		db.readers.evict(ref.FilePath)
		state, err := db.sstableFiles.State(ref.FilePath)
		if err == nil {
			if state == sstable.FileActive {
				if err := db.sstableFiles.Retire(ref.FilePath); err != nil {
					db.logger.Warn("defer deleted sstable tombstone to gc", "study_id", studyID, "path", ref.FilePath, "err", err)
				}
			}
		} else {
			db.logger.Warn("inspect deleted sstable failed", "study_id", studyID, "path", ref.FilePath, "err", err)
		}
	}
	if err := db.store.MarkStudyGCPending(ctx, studyID); err != nil {
		return err
	}
	return db.store.FinalizeStudyDeletions(ctx)
}

func (db *Database) resumeStudyDeletions(ctx context.Context) error {
	candidates, err := db.store.ListStudyDeletions(ctx)
	if err != nil {
		return err
	}
	for _, candidate := range candidates {
		if err := db.finishStudyDeletion(ctx, candidate); err != nil {
			return fmt.Errorf("resume study deletion %s: %w", candidate.Study.StudyID, err)
		}
	}
	return nil
}

// FindStudies finds studies by attributes.
func (db *Database) FindStudies(ctx context.Context, attrs map[string]string) ([]*domain.Study, error) {
	defer logging.StartTimer(db.logger, "find_studies", "attrs", attrs)()
	ids, err := db.store.FindStudies(ctx, attrs)
	if err != nil {
		return nil, err
	}
	studies := make([]*domain.Study, 0, len(ids))
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if study, err := db.store.Get(ctx, id); err == nil {
			studies = append(studies, study.Study)
		}
	}
	return studies, nil
}

// FindStudyMetadata finds public study projections by attributes.
func (db *Database) FindStudyMetadata(ctx context.Context, attrs map[string]string) ([]*domain.StudyMetadata, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	items, err := db.store.ListStudyMetadata(ctx, attrs)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		item.IngestState, _, err = db.store.IngestState(ctx, item.StudyID)
		if err != nil {
			return nil, err
		}
	}
	return items, nil
}

// ListStudyMetadata returns the active catalog in ListStudies order.
func (db *Database) ListStudyMetadata(ctx context.Context) ([]*domain.StudyMetadata, error) {
	return db.FindStudyMetadata(ctx, nil)
}

// ListStudies returns all study IDs.
func (db *Database) ListStudies(ctx context.Context) ([]string, error) {
	return db.store.List(ctx)
}

// TransferToken lets clients verify that no sample, event or catalog write
// overlapped a multi-request download. The exclusive barrier waits for active
// writes, never for network I/O. Reopening the database invalidates all tokens.
func (db *Database) TransferToken(ctx context.Context, studyID string) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	db.opMu.Lock()
	defer db.opMu.Unlock()
	if value, ok := db.transferTokens.Load(studyID); ok {
		return value.(string), nil
	}
	if err := db.store.RequireStudy(ctx, studyID); err != nil {
		return "", err
	}
	token := rand.Text()
	db.transferTokens.Store(studyID, token)
	return token, nil
}
