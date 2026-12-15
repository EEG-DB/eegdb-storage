package sqlite

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestOpenAppliesConnectionPragmasToPool(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "pool.db"), Options{
		BusyTimeout: 2750 * time.Millisecond,
	})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })

	first, err := db.db.Conn(ctx)
	require.NoError(t, err)
	defer first.Close()
	second, err := db.db.Conn(ctx)
	require.NoError(t, err)
	defer second.Close()

	for _, conn := range []*sql.Conn{first, second} {
		var foreignKeys int
		require.NoError(t, conn.QueryRowContext(ctx, `PRAGMA foreign_keys`).Scan(&foreignKeys))
		require.Zero(t, foreignKeys)

		var busyTimeout int
		require.NoError(t, conn.QueryRowContext(ctx, `PRAGMA busy_timeout`).Scan(&busyTimeout))
		require.Equal(t, 2750, busyTimeout)
	}
}

func TestInTxCommitsAndRollsBack(t *testing.T) {
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "tx.db"), Options{})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	_, err = db.ExecContext(ctx, `CREATE TABLE records (value TEXT NOT NULL)`)
	require.NoError(t, err)

	require.NoError(t, db.Update(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO records(value) VALUES ('committed')`)
		return err
	}))
	require.Error(t, db.Update(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO records(value) VALUES ('rolled-back')`)
		require.NoError(t, err)
		return context.Canceled
	}))

	var count int
	require.NoError(t, db.QueryRowContext(ctx, `SELECT COUNT(*) FROM records`).Scan(&count))
	require.Equal(t, 1, count)
}

func TestLocalFileReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "记录 #1.db")
	for i := 0; i < 2; i++ {
		h, err := Open(context.Background(), path, Options{})
		require.NoError(t, err)
		if i == 0 {
			_, err = h.db.Exec("PRAGMA user_version=7")
			require.NoError(t, err)
		}
		var v int
		require.NoError(t, h.db.QueryRow("PRAGMA user_version").Scan(&v))
		require.Equal(t, 7, v)
		require.NoError(t, h.Close())
		require.FileExists(t, path)
	}
}
