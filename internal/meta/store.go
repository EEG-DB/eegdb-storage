package meta

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/errdefs"
	"github.com/EEG-DB/eegdb-storage/internal/logging"
	sqliteinfra "github.com/EEG-DB/eegdb-storage/internal/sqlite"
	"github.com/EEG-DB/eegdb-storage/internal/storage"
)

var storeLog = logging.L("meta.store")

// Store manages Study persistence in SQLite (meta.db).
type Store struct {
	closed       bool
	identity     DatabaseIdentity
	catalog      *Catalog
	basePath     string
	db           *sqliteinfra.Handle
	mu           sync.RWMutex
	signalRefs   map[string]signalReadEntry
	writeSchemas map[string]WriteSchema
}

// NewStore creates a new study store at basePath/meta.db.
func NewStore(basePath string) (*Store, error) {
	return NewStoreWithCatalog(basePath, nil)
}

func NewStoreWithCatalog(basePath string, catalog *Catalog) (*Store, error) {
	var catalogID string
	if catalog != nil {
		catalog.mu.RLock()
		defer catalog.mu.RUnlock()
		if err := catalog.check(); err != nil {
			return nil, err
		}
		catalogID = catalog.id
	}
	storeLog.Debug("creating store", "base_path", basePath)
	if err := os.MkdirAll(basePath, 0700); err != nil {
		storeLog.Error("create store dir failed", "base_path", basePath, "err", err)
		return nil, fmt.Errorf("create store dir: %w", err)
	}
	if err := os.Chmod(basePath, 0700); err != nil {
		return nil, fmt.Errorf("secure metadata directory: %w", err)
	}

	db, err := openMetaDB(basePath, catalogID)
	if err != nil {
		storeLog.Error("open meta db failed", "base_path", basePath, "err", err)
		return nil, err
	}

	if err := os.Chmod(filepath.Join(basePath, "meta.db"), 0600); err != nil {
		db.Close()
		return nil, fmt.Errorf("secure metadata file: %w", err)
	}
	s := &Store{basePath: basePath, db: db, catalog: catalog}
	if err := db.QueryRowContext(context.Background(), "SELECT instance_id,catalog_id FROM database_identity WHERE singleton=1").Scan(&s.identity.InstanceID, &s.identity.CatalogID); err != nil {
		db.Close()
		return nil, fmt.Errorf("read database identity: %w", err)
	}
	if catalog != nil && catalogID != s.identity.CatalogID {
		db.Close()
		return nil, ErrCatalogMismatch
	}

	count, err := studyCount(context.Background(), db)
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("count studies: %w", err)
	}
	storeLog.Info("store loaded", "study_count", count)
	return s, nil
}

// Close releases the underlying SQLite handle.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	s.signalRefs = nil
	s.writeSchemas = nil
	return s.db.Close()
}

// Checkpoint flushes committed metadata from the SQLite WAL.
func (s *Store) Checkpoint(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.db.Checkpoint(ctx)
}

// Create creates a new study.
func (s *Store) Create(ctx context.Context, study *domain.Study) error {
	return s.CreateRecord(ctx, storage.NewStudyRecord(study))
}

// CreateRecord creates a study together with its physical storage state.
func (s *Store) CreateRecord(ctx context.Context, study *storage.StudyRecord) error {
	if study == nil || study.Study == nil {
		return errdefs.InvalidArgument("study is required")
	}
	if study.StudyID == "" {
		return errdefs.InvalidArgument("study ID is required")
	}
	if err := domain.ValidateChannelDefinitions(study.Channels); err != nil {
		return errdefs.InvalidArgument(err.Error())
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.signalRefs, study.StudyID)
	delete(s.writeSchemas, study.StudyID)

	err := s.db.Update(ctx, func(tx *sql.Tx) error {
		exists, err := studyExists(ctx, tx, study.StudyID)
		if err != nil {
			return fmt.Errorf("check study exists: %w", err)
		}
		if exists {
			storeLog.Warn("create study failed: already exists", "study_id", study.StudyID)
			return errdefs.AlreadyExists("study", study.StudyID)
		}
		if err := insertStudyTx(ctx, tx, study); err != nil {
			storeLog.Error("save study failed", "study_id", study.StudyID, "err", err)
			return err
		}
		return nil
	})
	if err != nil {
		return err
	}

	storeLog.Debug("study created in store", "study_id", study.StudyID)
	return nil
}

// Get retrieves a study by ID.
func (s *Store) Get(ctx context.Context, studyID string) (*storage.StudyRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	study, err := loadStudy(ctx, s.db, studyID)
	if err != nil {
		if err == sql.ErrNoRows {
			storeLog.Debug("study not found", "study_id", studyID)
			return nil, errdefs.NotFound("study", studyID)
		}
		return nil, err
	}
	return study, nil
}

// IngestState reports whether a Study is complete enough for research use.
func (s *Store) IngestState(ctx context.Context, studyID string) (string, string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var state, detail string
	err := s.db.QueryRowContext(ctx, "SELECT ingest_state,ingest_error FROM studies WHERE study_id=? AND deletion_state='active'", studyID).Scan(&state, &detail)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", errdefs.NotFound("study", studyID)
	}
	return state, detail, err
}
func (s *Store) SetIngestState(ctx context.Context, studyID, state, detail string) error {
	if state != "importing" && state != "ready" && state != "failed" {
		return errdefs.InvalidArgument("invalid ingest state")
	}
	if len(detail) > 512 {
		return errdefs.InvalidArgument("ingest error exceeds 512 bytes")
	}
	if state != "failed" {
		detail = ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.ExecContext(ctx, "UPDATE studies SET ingest_state=?,ingest_error=?,updated_at=? WHERE study_id=? AND deletion_state='active'", state, detail, time.Now().UTC().Format(time.RFC3339Nano), studyID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		return errdefs.NotFound("study", studyID)
	}
	return nil
}

// AdvanceSignalRevision invalidates annotation bindings after a signal write.
func (s *Store) AdvanceSignalRevision(ctx context.Context, studyID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.ExecContext(ctx, "UPDATE studies SET signal_revision=signal_revision+1 WHERE study_id=? AND deletion_state='active'", studyID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return errdefs.NotFound("study", studyID)
	}
	return nil
}

// Update updates an existing study.
func (s *Store) Update(ctx context.Context, study *domain.Study) error {
	if study == nil {
		return errdefs.InvalidArgument("study is required")
	}
	if study.StudyID == "" {
		return errdefs.InvalidArgument("study ID is required")
	}
	if err := domain.ValidateChannelDefinitions(study.Channels); err != nil {
		return errdefs.InvalidArgument(err.Error())
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.signalRefs, study.StudyID)
	delete(s.writeSchemas, study.StudyID)

	err := s.db.Update(ctx, func(tx *sql.Tx) error {
		record, err := loadStudy(ctx, tx, study.StudyID)
		if err != nil {
			if err == sql.ErrNoRows {
				return errdefs.NotFound("study", study.StudyID)
			}
			return err
		}
		record.Study = study
		if err := updateStudyTx(ctx, tx, record); err != nil {
			if err == errStudyNotFound {
				storeLog.Warn("update study failed: not found", "study_id", study.StudyID)
				return errdefs.NotFound("study", study.StudyID)
			}
			storeLog.Error("save study failed", "study_id", study.StudyID, "err", err)
			return err
		}
		return nil
	})
	if err != nil {
		return err
	}

	storeLog.Debug("study updated in store", "study_id", study.StudyID)
	return nil
}

// UpdateCatalog updates only user-managed Study metadata. Event rows and
// physical SSTable references are intentionally outside this mutation.
func (s *Store) UpdateCatalog(ctx context.Context, study *domain.Study) error {
	if study == nil {
		return errdefs.InvalidArgument("study is required")
	}
	if study.StudyID == "" {
		return errdefs.InvalidArgument("study ID is required")
	}
	if err := study.ValidateGeometry(); err != nil {
		return errdefs.InvalidArgument(err.Error())
	}
	if err := domain.ValidateChannelDefinitions(study.Channels); err != nil {
		return errdefs.InvalidArgument(err.Error())
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.signalRefs, study.StudyID)
	delete(s.writeSchemas, study.StudyID)

	return s.db.Update(ctx, func(tx *sql.Tx) error {
		if err := updateStudyBaseTx(ctx, tx, study); err != nil {
			if err == errStudyNotFound {
				return errdefs.NotFound("study", study.StudyID)
			}
			return err
		}
		if err := replaceStudyAttrsTx(ctx, tx, study.StudyID, study.Attributes.ToMap()); err != nil {
			return err
		}
		if err := replaceStudyChannelsTx(ctx, tx, study.StudyID, study.Channels); err != nil {
			return err
		}
		if err := replaceSpatialRow(ctx, tx, study); err != nil {
			return err
		}
		_, storedPath, err := loadStudySourceFileRecord(ctx, tx, study.StudyID)
		if err != nil {
			return err
		}
		return replaceStudySourceFileTx(ctx, tx, study.StudyID, study.SourceFile, storedPath)
	})
}

// PatchCatalog changes only the supplied fields under a single write lock.
func (s *Store) PatchCatalog(ctx context.Context, id string, patch domain.StudyMetadataUpdate) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.db.Update(ctx, func(tx *sql.Tx) error {
		result, err := tx.ExecContext(ctx, `UPDATE studies SET name=COALESCE(?, name),
			subject_id=COALESCE(?, subject_id), patient_id=COALESCE(?, patient_id), updated_at=?
			WHERE study_id=? AND deletion_state=?`, patch.Name, patch.SubjectID, patch.PatientID,
			time.Now().UTC().Format(time.RFC3339Nano), id, DeletionActive)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return errdefs.NotFound("study", id)
		}
		if patch.Attributes != nil {
			return replaceStudyAttrsTx(ctx, tx, id, patch.Attributes.ToMap())
		}
		return nil
	})
}

// Delete removes a study and its dependent rows.
func (s *Store) Delete(ctx context.Context, studyID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.signalRefs, studyID)
	delete(s.writeSchemas, studyID)

	if err := s.db.Update(ctx, func(tx *sql.Tx) error {
		return deleteStudyTx(ctx, tx, studyID)
	}); err != nil {
		return err
	}

	storeLog.Debug("study deleted from store", "study_id", studyID)
	return nil
}

// List returns all study IDs.
func (s *Store) List(ctx context.Context) ([]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.QueryContext(ctx, `SELECT study_id FROM studies WHERE deletion_state = 'active' ORDER BY created_at, study_id`)
	if err != nil {
		return nil, fmt.Errorf("list studies: %w", err)
	}
	defer rows.Close()

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan study ID: %w", err)
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate studies: %w", err)
	}
	return ids, nil
}

// AddSSTableRef adds an SSTable reference to a study.
func (s *Store) AddSSTableRef(ctx context.Context, studyID string, ref domain.SSTableRef) error {
	return s.mutateStorage(ctx, studyID, func(tx *sql.Tx) error {
		if err := insertSSTableRefTx(ctx, tx, studyID, ref); err != nil {
			return err
		}
		return touchStudyTx(ctx, tx, studyID)
	})
}

// GetAll returns a copy of all studies.
func (s *Store) GetAll(ctx context.Context) ([]*storage.StudyRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.QueryContext(ctx, `SELECT study_id FROM studies WHERE deletion_state = 'active' ORDER BY created_at, study_id`)
	if err != nil {
		return nil, fmt.Errorf("list studies: %w", err)
	}
	defer rows.Close()

	var result []*storage.StudyRecord
	for rows.Next() {
		var studyID string
		if err := rows.Scan(&studyID); err != nil {
			return nil, fmt.Errorf("scan study ID: %w", err)
		}
		study, err := loadStudy(ctx, s.db, studyID)
		if err != nil {
			return nil, fmt.Errorf("load study %s: %w", studyID, err)
		}
		result = append(result, study)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate studies: %w", err)
	}
	return result, nil
}

// Count returns number of studies.
func (s *Store) Count(ctx context.Context) (int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	count, err := studyCount(ctx, s.db)
	if err != nil {
		return 0, fmt.Errorf("count studies: %w", err)
	}
	return count, nil
}
