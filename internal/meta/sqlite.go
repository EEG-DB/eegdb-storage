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
