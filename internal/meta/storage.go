package meta

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/errdefs"
)

// PublishSSTable atomically attaches an SSTable and advances the study high-water marks.
func (s *Store) PublishSSTable(ctx context.Context, studyID string, ref domain.SSTableRef, endIndex uint64, numSamples int64) error {
	return s.mutateStorage(ctx, studyID, func(tx *sql.Tx) error {
		if err := insertSSTableRefTx(ctx, tx, studyID, ref); err != nil {
			return err
		}
		return advanceStudyStorageTx(ctx, tx, studyID, endIndex, numSamples)
	})
}

// CommitCompaction atomically publishes the replacement SSTable, retires its
// inputs, and queues those inputs for physical garbage collection.
func (s *Store) CommitCompaction(
	ctx context.Context,
	studyID string,
	newRef domain.SSTableRef,
	removed []string,
	deletedAt time.Time,
) error {
	return s.CommitCompactionFiles(ctx, studyID, []domain.SSTableRef{newRef}, removed, deletedAt)
}

// CommitCompactionFiles atomically publishes every replacement SSTable,
// retires all inputs, and queues those inputs for physical garbage collection.
func (s *Store) CommitCompactionFiles(
	ctx context.Context,
	studyID string,
	newRefs []domain.SSTableRef,
	removed []string,
	deletedAt time.Time,
) error {
	return s.mutateStorage(ctx, studyID, func(tx *sql.Tx) error {
		if len(newRefs) == 0 {
			return errdefs.InvalidArgument("compaction requires at least one output SSTable")
		}
		for _, newRef := range newRefs {
			if err := insertSSTableRefTx(ctx, tx, studyID, newRef); err != nil {
				return err
			}
		}
		for _, path := range removed {
			result, err := tx.ExecContext(ctx,
				`UPDATE study_sstable_files SET tombstone = 1 WHERE study_id = ? AND file_path = ? AND tombstone = 0`,
				studyID, path,
			)
			if err != nil {
				return fmt.Errorf("retire compacted sstable %s: %w", path, err)
			}
			affected, err := result.RowsAffected()
			if err != nil {
				return fmt.Errorf("count retired sstable %s: %w", path, err)
			}
			if affected != 1 {
				return fmt.Errorf("compaction input %s is not active", path)
			}
			if _, err := tx.ExecContext(ctx,
				`INSERT OR REPLACE INTO pending_gc(file_path, deleted_at) VALUES (?, ?)`,
				path, deletedAt.UTC().Format(time.RFC3339),
			); err != nil {
				return fmt.Errorf("enqueue compacted sstable gc %s: %w", path, err)
			}
		}
		return touchStudyTx(ctx, tx, studyID)
	})
}

func (s *Store) mutateStorage(ctx context.Context, studyID string, mutation func(*sql.Tx) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.signalRefs, studyID)

	return s.db.Update(ctx, func(tx *sql.Tx) error {
		exists, err := studyExists(ctx, tx, studyID)
		if err != nil {
			return fmt.Errorf("check study exists: %w", err)
		}
		if !exists {
			return errdefs.NotFound("study", studyID)
		}
		return mutation(tx)
	})
}

func insertSSTableRefTx(ctx context.Context, tx *sql.Tx, studyID string, ref domain.SSTableRef) error {
	if ref.FilePath == "" {
		return errdefs.InvalidArgument("sstable file path is required")
	}
	createdAt := ref.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	tombstone := 0
	if ref.Tombstone {
		tombstone = 1
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT OR REPLACE INTO study_sstable_files(
			study_id, file_path, shard_id, start_index, end_index,
			num_blocks, data_size, level, remote_key, max_write_sequence, created_at, tombstone
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		studyID, ref.FilePath, ref.ShardID, ref.IndexRange.Start, ref.IndexRange.End,
		ref.NumBlocks, ref.DataSize, ref.Level, ref.RemoteKey, ref.MaxWriteSequence,
		createdAt.UTC().Format(time.RFC3339Nano), tombstone,
	); err != nil {
		return fmt.Errorf("insert sstable ref: %w", err)
	}
	return nil
}

func advanceStudyStorageTx(ctx context.Context, tx *sql.Tx, studyID string, endIndex uint64, numSamples int64) error {
	_, err := tx.ExecContext(ctx, `
		UPDATE studies
		SET end_index = MAX(end_index, ?),
		    num_samples = MAX(num_samples, ?),
		    updated_at = ?
		WHERE study_id = ?`,
		endIndex, numSamples, time.Now().UTC().Format(time.RFC3339Nano), studyID,
	)
	if err != nil {
		return fmt.Errorf("advance study storage: %w", err)
	}
	return nil
}

// IsSSTableRetired reports whether metadata has made the SSTable unreachable.
func (s *Store) IsSSTableRetired(ctx context.Context, filePath string) (bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var retired int
	err := s.db.QueryRowContext(ctx,
		`SELECT tombstone FROM study_sstable_files WHERE file_path = ? LIMIT 1`,
		filePath,
	).Scan(&retired)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read sstable retirement state: %w", err)
	}
	return retired != 0, nil
}

// L0Candidates finds restart work without opening every archived study.
func (s *Store) L0Candidates(ctx context.Context) ([]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.QueryContext(ctx, `SELECT f.study_id FROM study_sstable_files f
 JOIN studies s ON s.study_id=f.study_id WHERE f.level=0 AND f.tombstone=0
 AND s.deletion_state='active' GROUP BY f.study_id HAVING count(*)>=2 ORDER BY count(*) DESC`)
	if err != nil {
		return nil, err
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
	return ids, rows.Err()
}
