package meta

import (
	"context"
	"path/filepath"

	sqliteinfra "github.com/EEG-DB/eegdb-storage/internal/sqlite"
)

const metaDBFile = "meta.db"

func metaDBPath(basePath string) string {
	return filepath.Join(basePath, metaDBFile)
}

func openMetaDB(basePath, catalogID string) (*sqliteinfra.Handle, error) {
	ctx := context.Background()
	dbPath := metaDBPath(basePath)

	db, err := sqliteinfra.Open(ctx, dbPath, sqliteinfra.Options{ForeignKeys: true})
	if err != nil {
		return nil, err
	}

	if err := initializeSchema(ctx, db, catalogID); err != nil {
		db.Close()
		return nil, err
	}

	return db, nil
}

func studyCount(ctx context.Context, db studyExecutor) (int, error) {
	var count int
	err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM studies WHERE deletion_state = 'active'`).Scan(&count)
	return count, err
}

// WriteSetting updates one embedded write default atomically. nil removes it.
func (s *Store) WriteSetting(key string, value *string) error {
	ctx := context.Background()
	if value == nil {
		_, err := s.db.ExecContext(ctx, "DELETE FROM meta_kv WHERE key=?", key)
		return err
	}
	_, err := s.db.ExecContext(ctx, "INSERT INTO meta_kv(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", key, *value)
	return err
}

func (s *Store) ReadSetting(key string) (string, error) {
	var value string
	err := s.db.QueryRowContext(context.Background(), "SELECT COALESCE((SELECT value FROM meta_kv WHERE key=?),'')", key).Scan(&value)
	return value, err
}
