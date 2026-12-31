package meta

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/EEG-DB/eegdb-storage/internal/errdefs"
	"github.com/EEG-DB/eegdb-storage/internal/storage"
)

const (
	DeletionActive    = "active"
	DeletionDeleting  = "deleting"
	DeletionGCPending = "gc_pending"
)

type DeletionCandidate struct {
	Study *storage.StudyRecord
	State string
}

// PrepareStudyDeletion makes a study invisible and atomically retires all of
// its storage references into the deferred GC queue.
func (s *Store) PrepareStudyDeletion(ctx context.Context, studyID string, deletedAt time.Time) (*DeletionCandidate, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.signalRefs, studyID)
	delete(s.writeSchemas, studyID)

	var candidate *DeletionCandidate
	err := s.db.Update(ctx, func(tx *sql.Tx) error {
		var err error
		candidate, err = loadDeletionCandidate(ctx, tx, studyID)
		if err == sql.ErrNoRows {
			return errdefs.NotFound("study", studyID)
		}
		if err != nil {
			return err
		}
		if candidate.State == DeletionActive {
			if _, err := tx.ExecContext(ctx,
				`UPDATE studies SET deletion_state = ?, updated_at = ? WHERE study_id = ?`,
				DeletionDeleting, deletedAt.UTC().Format(time.RFC3339Nano), studyID,
			); err != nil {
				return fmt.Errorf("mark study deleting: %w", err)
			}
			if _, err := tx.ExecContext(ctx,
				`UPDATE study_sstable_files SET tombstone = 1 WHERE study_id = ?`,
				studyID,
			); err != nil {
				return fmt.Errorf("retire study sstables: %w", err)
			}
			for _, ref := range candidate.Study.SSTableFiles {
				if ref.FilePath == "" {
					continue
				}
				if _, err := tx.ExecContext(ctx,
					`INSERT OR REPLACE INTO pending_gc(file_path, deleted_at) VALUES (?, ?)`,
					ref.FilePath, deletedAt.UTC().Format(time.RFC3339),
				); err != nil {
					return fmt.Errorf("enqueue study sstable gc: %w", err)
				}
				ref.Tombstone = true
			}
			candidate.State = DeletionDeleting
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return candidate, nil
}

func (s *Store) MarkStudyGCPending(ctx context.Context, studyID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.signalRefs, studyID)
	delete(s.writeSchemas, studyID)
	result, err := s.db.ExecContext(ctx,
		`UPDATE studies SET deletion_state = ?, updated_at = ? WHERE study_id = ? AND deletion_state IN (?, ?)`,
		DeletionGCPending, time.Now().UTC().Format(time.RFC3339Nano), studyID,
		DeletionDeleting, DeletionGCPending,
	)
	if err != nil {
		return fmt.Errorf("mark study gc pending: %w", err)
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return errdefs.NotFound("deleting study", studyID)
	}
	return nil
}

func (s *Store) ListStudyDeletions(ctx context.Context) ([]*DeletionCandidate, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.QueryContext(ctx,
		`SELECT study_id FROM studies WHERE deletion_state != ? ORDER BY updated_at, study_id`,
		DeletionActive,
	)
	if err != nil {
		return nil, fmt.Errorf("list study deletions: %w", err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	candidates := make([]*DeletionCandidate, 0, len(ids))
	for _, id := range ids {
		candidate, err := loadDeletionCandidate(ctx, s.db, id)
		if err != nil {
			return nil, err
		}
		candidates = append(candidates, candidate)
	}
	return candidates, nil
}

// FinalizeStudyDeletions removes gc_pending metadata after every referenced
// file has left the GC queue.
func (s *Store) FinalizeStudyDeletions(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.db.Update(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, `
			SELECT s.study_id
			FROM studies s
			WHERE s.deletion_state = ?
			  AND NOT EXISTS (
				SELECT 1
				FROM study_sstable_files f
				JOIN pending_gc g ON g.file_path = f.file_path
				WHERE f.study_id = s.study_id
			  )`,
			DeletionGCPending,
		)
		if err != nil {
			return fmt.Errorf("find completed study deletions: %w", err)
		}
		var ids []string
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, id)
		}
		if err := rows.Close(); err != nil {
			return err
		}
		for _, id := range ids {
			if err := deleteStudyTx(ctx, tx, id); err != nil {
				return err
			}
		}
		return nil
	})
}

func loadDeletionCandidate(ctx context.Context, q studyExecutor, studyID string) (*DeletionCandidate, error) {
	var state string
	if err := q.QueryRowContext(ctx,
		`SELECT deletion_state FROM studies WHERE study_id = ?`,
		studyID,
	).Scan(&state); err != nil {
		return nil, err
	}
	study, err := loadStudyWithState(ctx, q, studyID, false)
	if err != nil {
		return nil, err
	}
	return &DeletionCandidate{Study: study, State: state}, nil
}
