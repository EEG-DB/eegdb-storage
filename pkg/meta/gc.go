package meta

import (
	"context"
	"fmt"
	"time"
)

// EnqueueGC records an SSTable file path for deferred physical deletion.
func (s *Store) EnqueueGC(ctx context.Context, filePath string, deletedAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, err := s.db.ExecContext(ctx,
		`INSERT OR REPLACE INTO pending_gc(file_path, deleted_at) VALUES (?, ?)`,
		filePath, deletedAt.UTC().Format(time.RFC3339),
	)
	if err != nil {
		return fmt.Errorf("enqueue gc: %w", err)
	}
	return nil
}

// ListPendingGCBefore returns file paths queued for GC with deleted_at <= before.
func (s *Store) ListPendingGCBefore(ctx context.Context, before time.Time) ([]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.QueryContext(ctx,
		`SELECT file_path FROM pending_gc WHERE deleted_at <= ? ORDER BY deleted_at`,
		before.UTC().Format(time.RFC3339),
	)
	if err != nil {
		return nil, fmt.Errorf("list pending gc: %w", err)
	}
	defer rows.Close()

	var paths []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		paths = append(paths, p)
	}
	return paths, rows.Err()
}

// DequeueGC removes a path from the GC queue after physical deletion.
func (s *Store) DequeueGC(ctx context.Context, filePath string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	_, err := s.db.ExecContext(ctx, `DELETE FROM pending_gc WHERE file_path = ?`, filePath)
	if err != nil {
		return fmt.Errorf("dequeue gc: %w", err)
	}
	return nil
}

// PendingGCCount returns the number of files waiting for physical GC.
func (s *Store) PendingGCCount(ctx context.Context) (int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM pending_gc`).Scan(&n)
	return n, err
}
