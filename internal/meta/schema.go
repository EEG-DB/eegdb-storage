package meta

import (
	"context"
	"database/sql"
	"fmt"

	sqliteinfra "github.com/EEG-DB/eegdb-storage/internal/sqlite"
)

const schemaVersion = 8

const currentSchema = `
CREATE TABLE database_identity (
    singleton INTEGER PRIMARY KEY CHECK(singleton=1),
    instance_id TEXT NOT NULL CHECK(length(instance_id)>0),
    catalog_id TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS studies (
    generation TEXT NOT NULL DEFAULT (hex(randomblob(16))),
    study_id    TEXT PRIMARY KEY NOT NULL,
    name        TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL,
    start_index INTEGER NOT NULL DEFAULT 0,
    end_index   INTEGER NOT NULL DEFAULT 0,
    num_samples INTEGER NOT NULL DEFAULT 0,
    subject_id  TEXT NOT NULL DEFAULT '',
    patient_id  TEXT NOT NULL DEFAULT '',
    data_record_dur_sec REAL NOT NULL DEFAULT 0,
    record_start_time   TEXT NOT NULL DEFAULT '',
    source_file_format   TEXT NOT NULL DEFAULT '',
    source_format_warning TEXT NOT NULL DEFAULT '',
    deletion_state TEXT NOT NULL DEFAULT 'active',
    ingest_state TEXT NOT NULL DEFAULT 'ready' CHECK(ingest_state IN ('importing','ready','failed')),
    ingest_error TEXT NOT NULL DEFAULT '',
    signal_revision INTEGER NOT NULL DEFAULT 0 CHECK(signal_revision >= 0)
);


CREATE TABLE IF NOT EXISTS study_acquisition (
    study_id TEXT PRIMARY KEY NOT NULL REFERENCES studies(study_id) ON DELETE CASCADE,
    metadata TEXT NOT NULL CHECK (json_valid(metadata))
);

CREATE INDEX IF NOT EXISTS idx_studies_created_at ON studies(created_at);

CREATE TABLE IF NOT EXISTS study_attrs (
    study_id    TEXT NOT NULL,
    attr_key    TEXT NOT NULL,
    attr_value  TEXT NOT NULL,
    PRIMARY KEY (study_id, attr_key)
);

CREATE INDEX IF NOT EXISTS idx_study_attrs_kv ON study_attrs(attr_key, attr_value, study_id);

CREATE TABLE IF NOT EXISTS study_channels (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    study_id            TEXT NOT NULL,
    channel_id          INTEGER NOT NULL,
    label               TEXT NOT NULL,
    type                TEXT NOT NULL,
    unit                TEXT NOT NULL DEFAULT '',
    data_type           INTEGER NOT NULL,
    sample_rate         REAL NOT NULL,
    samples_per_record   INTEGER NOT NULL DEFAULT 0,
    physical_min        REAL NOT NULL,
    physical_max        REAL NOT NULL,
    digital_min         INTEGER NOT NULL,
    digital_max         INTEGER NOT NULL,
    scale_factor        REAL NOT NULL,
    offset              REAL NOT NULL,
    transducer          TEXT NOT NULL DEFAULT '',
    prefilter           TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_study_channels_study ON study_channels(study_id, channel_id, id);

CREATE TABLE IF NOT EXISTS meta_kv (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS pending_gc (
    file_path   TEXT PRIMARY KEY NOT NULL,
    deleted_at  TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_pending_gc_deleted_at ON pending_gc(deleted_at);

CREATE TABLE IF NOT EXISTS study_events (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    event_id     TEXT NOT NULL DEFAULT '',
    study_id     TEXT NOT NULL,
    event_type   TEXT NOT NULL DEFAULT '',
    onset_us     INTEGER NOT NULL,
    channel_id   INTEGER NOT NULL,
    code         TEXT NOT NULL,
    duration_us  INTEGER NOT NULL DEFAULT 0,
    description  TEXT NOT NULL DEFAULT '',
    trial_id     TEXT NOT NULL DEFAULT '',
    source       TEXT NOT NULL DEFAULT '',
    confidence   REAL NOT NULL DEFAULT 0,
    attributes_json TEXT NOT NULL DEFAULT '{}'
);

CREATE INDEX IF NOT EXISTS idx_study_events_study_onset ON study_events(study_id, onset_us);
CREATE INDEX IF NOT EXISTS idx_study_events_study_code ON study_events(study_id, code);
CREATE INDEX IF NOT EXISTS idx_study_events_study_type ON study_events(study_id, event_type, onset_us);
CREATE INDEX IF NOT EXISTS idx_study_events_study_trial ON study_events(study_id, trial_id, onset_us);

CREATE TABLE IF NOT EXISTS study_sstable_files (
    study_id    TEXT NOT NULL,
    file_path   TEXT NOT NULL,
    shard_id    TEXT NOT NULL DEFAULT '',
    start_index INTEGER NOT NULL DEFAULT 0,
    end_index   INTEGER NOT NULL DEFAULT 0,
    num_blocks  INTEGER NOT NULL DEFAULT 0,
    data_size   INTEGER NOT NULL DEFAULT 0,
    level       INTEGER NOT NULL DEFAULT 0,
    remote_key  TEXT NOT NULL DEFAULT '',
    max_write_sequence INTEGER NOT NULL DEFAULT 0,
    created_at  TEXT NOT NULL,
    tombstone   INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (study_id, file_path)
);

CREATE INDEX IF NOT EXISTS idx_study_sstable_files_study_sequence
    ON study_sstable_files(study_id, max_write_sequence, created_at, file_path);

CREATE TABLE IF NOT EXISTS study_source_files (
    study_id        TEXT PRIMARY KEY NOT NULL,
    original_name   TEXT NOT NULL DEFAULT '',
    source_uri      TEXT NOT NULL DEFAULT '',
    stored_path     TEXT NOT NULL DEFAULT '',
    format          TEXT NOT NULL DEFAULT '',
    sha256          TEXT NOT NULL DEFAULT '',
    size_bytes      INTEGER NOT NULL DEFAULT 0,
    modified_at     TEXT NOT NULL DEFAULT '',
    imported_at     TEXT NOT NULL DEFAULT '',
    imported_by     TEXT NOT NULL DEFAULT '',
    software_version TEXT NOT NULL DEFAULT ''
);

CREATE TABLE annotation_sets (
    set_id TEXT PRIMARY KEY NOT NULL,
    study_id TEXT NOT NULL REFERENCES studies(study_id) ON DELETE CASCADE,
    name TEXT NOT NULL, description TEXT NOT NULL, source TEXT NOT NULL,
    attributes TEXT NOT NULL, created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
    revision INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX annotation_scope ON annotation_sets(study_id,set_id);

-- Working labels are edited independently. Only an explicit save snapshots them.
CREATE TABLE annotations (
    set_id TEXT NOT NULL REFERENCES annotation_sets(set_id) ON DELETE CASCADE,
    label_id TEXT NOT NULL, label TEXT NOT NULL,
    start_us INTEGER NOT NULL, end_us INTEGER NOT NULL, channel_id INTEGER,
    payload TEXT NOT NULL CHECK(json_valid(payload)),
    UNIQUE(set_id,label_id)
);
CREATE INDEX annotation_window ON annotations(set_id,start_us,end_us);
CREATE INDEX annotation_label ON annotations(set_id,label,channel_id);
CREATE TABLE annotation_revisions (
    set_id TEXT NOT NULL REFERENCES annotation_sets(set_id) ON DELETE CASCADE,
    revision INTEGER NOT NULL CHECK(revision > 0),
    created_at TEXT NOT NULL,
    signal_revision INTEGER NOT NULL CHECK(signal_revision >= 0),
    metadata TEXT NOT NULL CHECK(json_valid(metadata)), labels TEXT NOT NULL CHECK(json_type(labels)='array'),
    PRIMARY KEY(set_id,revision)
);

CREATE TABLE IF NOT EXISTS quality_annotations (
    id                 INTEGER PRIMARY KEY AUTOINCREMENT,
    study_id           TEXT NOT NULL,
    channel_id         INTEGER,
    start_index        INTEGER NOT NULL DEFAULT 0,
    end_index          INTEGER NOT NULL DEFAULT 0,
    start_time_us      INTEGER NOT NULL DEFAULT 0,
    end_time_us        INTEGER NOT NULL DEFAULT 0,
    type               TEXT NOT NULL,
    severity           TEXT NOT NULL,
    confidence         REAL NOT NULL DEFAULT 1.0,
    source             TEXT NOT NULL,
    algorithm          TEXT NOT NULL DEFAULT '',
    algorithm_version  TEXT NOT NULL DEFAULT '',
    metrics_json       TEXT NOT NULL DEFAULT '{}',
    created_at         TEXT NOT NULL,
    updated_at         TEXT NOT NULL,
    reviewed_by        TEXT NOT NULL DEFAULT '',
    review_note        TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_quality_annotations_study_range
    ON quality_annotations(study_id, start_index, end_index);
CREATE INDEX IF NOT EXISTS idx_quality_annotations_channel_range
    ON quality_annotations(study_id, channel_id, start_index, end_index);
CREATE INDEX IF NOT EXISTS idx_quality_annotations_type
    ON quality_annotations(study_id, type, severity, source);

CREATE TABLE IF NOT EXISTS quality_summaries (
    study_id                  TEXT NOT NULL,
    channel_id                INTEGER NOT NULL DEFAULT -1,
    annotation_count          INTEGER NOT NULL DEFAULT 0,
    bad_count                 INTEGER NOT NULL DEFAULT 0,
    unusable_count            INTEGER NOT NULL DEFAULT 0,
    bad_sample_count          INTEGER NOT NULL DEFAULT 0,
    unusable_sample_count     INTEGER NOT NULL DEFAULT 0,
    worst_severity            TEXT NOT NULL DEFAULT '',
    last_quality_scan_at      TEXT NOT NULL DEFAULT '',
    algorithm                 TEXT NOT NULL DEFAULT '',
    algorithm_version         TEXT NOT NULL DEFAULT '',
    updated_at                TEXT NOT NULL,
    PRIMARY KEY(study_id, channel_id)
);

CREATE INDEX IF NOT EXISTS idx_quality_summaries_study
    ON quality_summaries(study_id);
`

const layerSchema = `
CREATE TABLE IF NOT EXISTS annotation_layers (
 study_id TEXT NOT NULL REFERENCES studies(study_id) ON DELETE CASCADE,
 layer_id TEXT NOT NULL, definition TEXT NOT NULL CHECK(json_valid(definition)),
 PRIMARY KEY(study_id,layer_id)
);
CREATE TABLE IF NOT EXISTS annotation_layer_sets (
 set_id TEXT PRIMARY KEY REFERENCES annotation_sets(set_id) ON DELETE CASCADE,
 study_id TEXT NOT NULL, layer_id TEXT NOT NULL,
 FOREIGN KEY(study_id,layer_id) REFERENCES annotation_layers(study_id,layer_id) ON DELETE CASCADE
);`

func initializeSchema(ctx context.Context, db *sqliteinfra.Handle, catalogID string) error {
	var userVersion int
	if err := db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&userVersion); err != nil {
		return fmt.Errorf("read user_version: %w", err)
	}

	if userVersion == schemaVersion {
		return nil
	}
	if userVersion != 0 {
		return fmt.Errorf("unsupported metadata schema version %d; expected %d", userVersion, schemaVersion)
	}

	return db.Update(ctx, func(tx *sql.Tx) error {
		var tables int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%'`).Scan(&tables); err != nil {
			return err
		}
		if tables != 0 {
			return fmt.Errorf("cannot initialize a nonempty unversioned database")
		}
		if _, err := tx.ExecContext(ctx, currentSchema+layerSchema+reviewSchema+datasetSchema); err != nil {
			return fmt.Errorf("initialize metadata schema: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO database_identity VALUES(1,hex(randomblob(16)),?)`, catalogID); err != nil {
			return err
		}
		if catalogID == "" {
			if err := createRegistry(ctx, tx); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version = %d`, schemaVersion)); err != nil {
			return fmt.Errorf("set metadata schema version: %w", err)
		}
		return nil
	})
}
