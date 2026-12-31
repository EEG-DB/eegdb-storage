package meta

import (
	"context"
	"database/sql"
)

// RelocateFiles rewrites both live and retired references before recovery can run.
func (s *Store) RelocateFiles(ctx context.Context, relocate func(string) (string, error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.signalRefs = nil
	s.writeSchemas = nil
	return s.db.Update(ctx, func(tx *sql.Tx) error {
		rows, err := tx.QueryContext(ctx, "SELECT file_path FROM study_sstable_files UNION SELECT file_path FROM pending_gc")
		if err != nil {
			return err
		}
		defer rows.Close()
		var paths []string
		for rows.Next() {
			var path string
			if err := rows.Scan(&path); err != nil {
				return err
			}
			paths = append(paths, path)
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for _, path := range paths {
			target, err := relocate(path)
			if err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "UPDATE study_sstable_files SET file_path=? WHERE file_path=?", target, path); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "UPDATE pending_gc SET file_path=? WHERE file_path=?", target, path); err != nil {
				return err
			}
		}
		return nil
	})
}
