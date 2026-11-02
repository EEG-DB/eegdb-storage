package meta

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	sqliteinfra "github.com/eegdb/eegdb-storage/internal/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestInitializeSchemaCreatesCurrentSchema(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "meta.db")

	db, err := sqliteinfra.Open(context.Background(), dbPath, sqliteinfra.Options{})
	require.NoError(t, err)
	defer db.Close()

	require.NoError(t, initializeSchema(context.Background(), db))

	var version int
	require.NoError(t, db.QueryRowContext(context.Background(), `PRAGMA user_version`).Scan(&version))
	assert.Equal(t, schemaVersion, version)

	var tableCount int
	require.NoError(t, db.QueryRowContext(context.Background(),
		`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name IN (
			'studies','study_attrs','study_channels','study_sstable_files','study_source_files',
			'meta_kv','pending_gc','study_events','quality_annotations','quality_summaries'
		)`,
	).Scan(&tableCount))
	assert.Equal(t, 10, tableCount)
	var accountTableCount int
	require.NoError(t, db.QueryRowContext(context.Background(),
		`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name IN ('users','auth_settings')`,
	).Scan(&accountTableCount))
	assert.Equal(t, 0, accountTableCount)

	var studyColumnCount int
	require.NoError(t, db.QueryRowContext(context.Background(),
		`SELECT COUNT(*) FROM pragma_table_info('studies')
		 WHERE name IN (
			'study_id','name','created_at','updated_at','start_index','end_index',
			'num_samples','subject_id','patient_id','data_record_dur_sec',
			'record_start_time','source_file_format','source_format_warning','deletion_state'
		)`,
	).Scan(&studyColumnCount))
	assert.Equal(t, 14, studyColumnCount)

	var payloadColumnCount int
	require.NoError(t, db.QueryRowContext(context.Background(),
		`SELECT COUNT(*) FROM pragma_table_info('studies') WHERE name = 'payload'`,
	).Scan(&payloadColumnCount))
	assert.Equal(t, 0, payloadColumnCount)

	var eventColumnCount int
	require.NoError(t, db.QueryRowContext(context.Background(),
		`SELECT COUNT(*) FROM pragma_table_info('study_events')
		 WHERE name IN ('event_id','event_type','trial_id','source','confidence','attributes_json')`,
	).Scan(&eventColumnCount))
	assert.Equal(t, 6, eventColumnCount)

	var sequenceColumnCount int
	require.NoError(t, db.QueryRowContext(context.Background(),
		`SELECT COUNT(*) FROM pragma_table_info('study_sstable_files') WHERE name = 'max_write_sequence'`,
	).Scan(&sequenceColumnCount))
	assert.Equal(t, 1, sequenceColumnCount)

	var foreignKeyCount int
	require.NoError(t, db.QueryRowContext(context.Background(),
		`SELECT COUNT(*) FROM pragma_foreign_key_list('quality_annotations')`,
	).Scan(&foreignKeyCount))
	assert.Equal(t, 0, foreignKeyCount)
	require.NoError(t, db.QueryRowContext(context.Background(),
		`SELECT COUNT(*) FROM pragma_foreign_key_list('quality_summaries')`,
	).Scan(&foreignKeyCount))
	assert.Equal(t, 0, foreignKeyCount)

	require.NoError(t, initializeSchema(context.Background(), db))
}

func TestInitializeSchemaRejectsExistingSchemaVersion(t *testing.T) {
	db, err := sqliteinfra.Open(context.Background(), filepath.Join(t.TempDir(), "meta.db"), sqliteinfra.Options{})
	require.NoError(t, err)
	defer db.Close()

	_, err = db.ExecContext(context.Background(), `PRAGMA user_version = 99`)
	require.NoError(t, err)

	err = initializeSchema(context.Background(), db)
	require.ErrorContains(t, err, "unsupported metadata schema version 99")
}

func TestNewStoreInitializesSchema(t *testing.T) {
	dir := t.TempDir()
	store := newStoreForTest(t, dir)

	_, err := os.Stat(filepath.Join(dir, "meta.db"))
	require.NoError(t, err)
	count, err := store.Count(context.Background())
	require.NoError(t, err)
	assert.Equal(t, 0, count)
}

func TestAccountStoreSecuresFilesAndEnforcesForeignKeys(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "accounts")
	store, err := NewAccountStore(dir)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })

	dirInfo, err := os.Stat(dir)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o700), dirInfo.Mode().Perm())
	dbInfo, err := os.Stat(filepath.Join(dir, metaDBFile))
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o600), dbInfo.Mode().Perm())

	_, err = store.db.ExecContext(context.Background(), `
INSERT INTO database_permissions(user_id, database_id, permission, created_at, updated_at)
VALUES (999, 'missing', 'read', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`)
	require.Error(t, err)
}

func TestAccountStoreMigratesLegacyRoleColumn(t *testing.T) {
	dir := t.TempDir()
	db, err := sqliteinfra.Open(context.Background(), filepath.Join(dir, metaDBFile), sqliteinfra.Options{})
	require.NoError(t, err)
	_, err = db.ExecContext(context.Background(), `
CREATE TABLE users (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 username TEXT NOT NULL UNIQUE,
 password_hash TEXT NOT NULL,
 role TEXT NOT NULL,
 created_at TEXT NOT NULL,
 disabled_at TEXT
);
CREATE INDEX idx_users_active ON users(disabled_at);
CREATE TABLE auth_settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
INSERT INTO users(username,password_hash,role,created_at) VALUES
 ('old-admin','hash','admin','2026-01-01T00:00:00Z'),
 ('old-reader','hash','read','2026-01-01T00:00:00Z');`)
	require.NoError(t, err)
	require.NoError(t, db.Close())

	store, err := NewAccountStore(dir)
	require.NoError(t, err)
	defer store.Close()
	var admin, reader bool
	require.NoError(t, store.db.QueryRowContext(context.Background(), `SELECT is_admin FROM users WHERE username='old-admin'`).Scan(&admin))
	require.NoError(t, store.db.QueryRowContext(context.Background(), `SELECT is_admin FROM users WHERE username='old-reader'`).Scan(&reader))
	require.True(t, admin)
	require.False(t, reader)
	var oldRoleColumn, permissionsTable int
	require.NoError(t, store.db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM pragma_table_info('users') WHERE name='role'`).Scan(&oldRoleColumn))
	require.NoError(t, store.db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='database_permissions'`).Scan(&permissionsTable))
	require.Zero(t, oldRoleColumn)
	require.Equal(t, 1, permissionsTable)
}

func TestAccountStoreAddsTokenVersionToCurrentUsers(t *testing.T) {
	dir := t.TempDir()
	db, err := sqliteinfra.Open(context.Background(), filepath.Join(dir, metaDBFile), sqliteinfra.Options{})
	require.NoError(t, err)
	_, err = db.ExecContext(context.Background(), `
CREATE TABLE users (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 username TEXT NOT NULL UNIQUE,
 password_hash TEXT NOT NULL,
 is_admin INTEGER NOT NULL DEFAULT 0,
 created_at TEXT NOT NULL,
 disabled_at TEXT
);
CREATE TABLE auth_settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);`)
	require.NoError(t, err)
	require.NoError(t, db.Close())

	store, err := NewAccountStore(dir)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, store.Close()) })
	var tokenVersionColumn int
	require.NoError(t, store.db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM pragma_table_info('users') WHERE name='token_version'`).Scan(&tokenVersionColumn))
	require.Equal(t, 1, tokenVersionColumn)
	var version int
	require.NoError(t, store.db.QueryRowContext(context.Background(), `PRAGMA user_version`).Scan(&version))
	require.Equal(t, accountSchemaVersion, version)
	var sessionsTable int
	require.NoError(t, store.db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='account_sessions'`).Scan(&sessionsTable))
	require.Equal(t, 1, sessionsTable)
}
