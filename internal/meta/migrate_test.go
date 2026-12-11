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

func TestFileOrderingUsesManifestIndex(t *testing.T) {
	ctx := context.Background()
	db, err := sqliteinfra.Open(ctx, filepath.Join(t.TempDir(), "meta.db"), sqliteinfra.Options{})
	require.NoError(t, err)
	defer db.Close()
	require.NoError(t, initializeSchema(ctx, db))

	var detail string
	var id, parent, unused int
	err = db.QueryRowContext(ctx, `EXPLAIN QUERY PLAN
		SELECT file_path, shard_id FROM study_sstable_files WHERE study_id = ?
		ORDER BY max_write_sequence, created_at, file_path`, "study").Scan(&id, &parent, &unused, &detail)
	require.NoError(t, err)
	assert.Contains(t, detail, "idx_study_sstable_files_study_sequence")
}

func TestInitializeSchemaUpgradesV1Studies(t *testing.T) {
	ctx := context.Background()
	db, err := sqliteinfra.Open(ctx, filepath.Join(t.TempDir(), "meta.db"), sqliteinfra.Options{})
	require.NoError(t, err)
	defer db.Close()

	_, err = db.ExecContext(ctx, currentSchema)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `PRAGMA user_version = 1`)
	require.NoError(t, err)
	_, err = db.ExecContext(ctx, `INSERT INTO studies(study_id, created_at, updated_at) VALUES ('existing', '', '')`)
	require.NoError(t, err)

	require.NoError(t, initializeSchema(ctx, db))
	var id string
	require.NoError(t, db.QueryRowContext(ctx, `SELECT study_id FROM studies`).Scan(&id))
	require.Equal(t, "existing", id)
	metadata, err := loadStudyAcquisition(ctx, db, id)
	require.NoError(t, err)
	require.Nil(t, metadata)
}
