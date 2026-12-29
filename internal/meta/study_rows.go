package meta

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/errdefs"
	"github.com/EEG-DB/eegdb-storage/internal/storage"
)

type studyExecutor interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

var errStudyNotFound = fmt.Errorf("study not found")

func studyExists(ctx context.Context, q studyExecutor, studyID string) (bool, error) {
	var exists int
	err := q.QueryRowContext(ctx, `SELECT 1 FROM studies WHERE study_id = ?`, studyID).Scan(&exists)
	switch {
	case err == nil:
		return true, nil
	case err == sql.ErrNoRows:
		return false, nil
	default:
		return false, err
	}
}

func insertStudyTx(ctx context.Context, tx *sql.Tx, study *storage.StudyRecord) error {
	createdAt := study.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO studies(
			study_id, name, created_at, updated_at, start_index, end_index, num_samples,
			subject_id, patient_id, data_record_dur_sec, record_start_time,
			source_file_format, source_format_warning, ingest_state
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		study.StudyID,
		study.Name,
		createdAt.UTC().Format(time.RFC3339Nano),
		createdAt.UTC().Format(time.RFC3339Nano),
		study.StartIndex,
		study.EndIndex,
		study.NumSamples,
		study.SubjectID,
		study.PatientID,
		study.DataRecordDurSec,
		formatStudyTime(study.RecordStartTime),
		study.SourceFileFormat,
		study.SourceFormatWarning,
		func() string {
			if study.IngestState == "" {
				return "ready"
			}
			return study.IngestState
		}(),
	); err != nil {
		return fmt.Errorf("insert study: %w", err)
	}

	if err := replaceStudyAttrsTx(ctx, tx, study.StudyID, study.Attributes.ToMap()); err != nil {
		return err
	}
	if err := replaceStudyChannelsTx(ctx, tx, study.StudyID, study.Channels); err != nil {
		return err
	}
	if err := replaceStudyEventsTx(ctx, tx, study.StudyID, study.Events); err != nil {
		return err
	}
	if err := replaceStudySSTableFilesTx(ctx, tx, study.StudyID, study.SSTableFiles); err != nil {
		return err
	}
	if err := replaceStudySourceFileTx(ctx, tx, study.StudyID, study.SourceFile, study.SourceStoredPath); err != nil {
		return err
	}
	return insertSpatialRow(ctx, tx, study.Study)
}

func updateStudyTx(ctx context.Context, tx *sql.Tx, study *storage.StudyRecord) error {
	if err := updateStudyBaseTx(ctx, tx, study.Study); err != nil {
		return err
	}
	// Only storage mutations may advance or replace the published signal bounds.
	if _, err := tx.ExecContext(ctx, "UPDATE studies SET start_index=?, end_index=?, num_samples=? WHERE study_id=?", study.StartIndex, study.EndIndex, study.NumSamples, study.StudyID); err != nil {
		return fmt.Errorf("update study bounds: %w", err)
	}
	if err := replaceStudyAttrsTx(ctx, tx, study.StudyID, study.Attributes.ToMap()); err != nil {
		return err
	}
	if err := replaceStudyChannelsTx(ctx, tx, study.StudyID, study.Channels); err != nil {
		return err
	}
	if err := replaceStudyEventsTx(ctx, tx, study.StudyID, study.Events); err != nil {
		return err
	}
	if err := replaceStudySSTableFilesTx(ctx, tx, study.StudyID, study.SSTableFiles); err != nil {
		return err
	}
	if err := replaceSpatialRow(ctx, tx, study.Study); err != nil {
		return err
	}
	return replaceStudySourceFileTx(ctx, tx, study.StudyID, study.SourceFile, study.SourceStoredPath)
}

func updateStudyBaseTx(ctx context.Context, tx *sql.Tx, study *domain.Study) error {
	res, err := tx.ExecContext(ctx,
		`UPDATE studies SET
			name = ?,
			updated_at = ?,
			subject_id = ?,
			patient_id = ?,
			data_record_dur_sec = ?,
			record_start_time = ?,
			source_file_format = ?,
			source_format_warning = ?
		WHERE study_id = ?`,
		study.Name,
		time.Now().UTC().Format(time.RFC3339Nano),
		study.SubjectID,
		study.PatientID,
		study.DataRecordDurSec,
		formatStudyTime(study.RecordStartTime),
		study.SourceFileFormat,
		study.SourceFormatWarning,
		study.StudyID,
	)
	if err != nil {
		return fmt.Errorf("update study: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("rows affected: %w", err)
	}
	if n == 0 {
		return errStudyNotFound
	}
	return nil
}

func deleteStudyTx(ctx context.Context, tx *sql.Tx, studyID string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM study_acquisition WHERE study_id = ?`, studyID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM study_source_files WHERE study_id = ?`, studyID); err != nil {
		return fmt.Errorf("delete study source file: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM study_sstable_files WHERE study_id = ?`, studyID); err != nil {
		return fmt.Errorf("delete study sstable files: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM study_events WHERE study_id = ?`, studyID); err != nil {
		return fmt.Errorf("delete study events: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM study_channels WHERE study_id = ?`, studyID); err != nil {
		return fmt.Errorf("delete study channels: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM study_attrs WHERE study_id = ?`, studyID); err != nil {
		return fmt.Errorf("delete attrs: %w", err)
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM studies WHERE study_id = ?`, studyID)
	if err != nil {
		return fmt.Errorf("delete study: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errdefs.NotFound("study", studyID)
	}
	return nil
}

func loadStudy(ctx context.Context, q studyExecutor, studyID string) (*storage.StudyRecord, error) {
	return loadStudyWithState(ctx, q, studyID, true)
}

func loadStudyWithState(ctx context.Context, q studyExecutor, studyID string, activeOnly bool) (*storage.StudyRecord, error) {
	study, err := loadStudyBase(ctx, q, studyID, activeOnly)
	if err != nil {
		return nil, err
	}

	attrs, err := loadStudyAttrs(ctx, q, studyID)
	if err != nil {
		return nil, err
	}
	study.Attributes = attrs

	channels, err := loadStudyChannels(ctx, q, studyID)
	if err != nil {
		return nil, err
	}
	study.Channels = channels

	events, err := loadStudyEvents(ctx, q, studyID)
	if err != nil {
		return nil, err
	}
	study.Events = events

	refs, err := loadStudySSTableFiles(ctx, q, studyID)
	if err != nil {
		return nil, err
	}
	study.SSTableFiles = refs

	sourceFile, storedPath, err := loadStudySourceFileRecord(ctx, q, studyID)
	if err != nil {
		return nil, err
	}
	study.SourceFile = sourceFile
	study.SourceStoredPath = storedPath
	err = loadSpatialRow(ctx, q, study.Study)
	if err != nil {
		return nil, err
	}

	return study, nil
}

const studyBaseSelect = `
		SELECT study_id, name, created_at, start_index, end_index, num_samples,
		       subject_id, patient_id, data_record_dur_sec, record_start_time,
		       source_file_format, source_format_warning, ingest_state, signal_revision
		FROM studies`

type studyScanner interface{ Scan(...any) error }

func loadStudyBase(ctx context.Context, q studyExecutor, studyID string, activeOnly bool) (*storage.StudyRecord, error) {
	query := studyBaseSelect + " WHERE study_id = ?"
	if activeOnly {
		query += " AND deletion_state = 'active'"
	}
	return scanStudyBase(q.QueryRowContext(ctx, query, studyID))
}

func scanStudyBase(row studyScanner) (*storage.StudyRecord, error) {
	var studyID string
	var (
		name                string
		createdAt           string
		startIndex          uint64
		endIndex            uint64
		numSamples          int64
		subjectID           string
		patientID           string
		dataRecordDurSec    float64
		recordStartTime     string
		sourceFileFormat    string
		sourceFormatWarning string
		ingestState         string
		signalRevision      int64
	)
	err := row.Scan(&studyID,
		&name, &createdAt, &startIndex, &endIndex, &numSamples,
		&subjectID, &patientID, &dataRecordDurSec, &recordStartTime,
		&sourceFileFormat, &sourceFormatWarning, &ingestState, &signalRevision,
	)
	if err != nil {
		return nil, err
	}

	created, err := parseStudyTime(createdAt)
	if err != nil {
		return nil, fmt.Errorf("parse study created_at: %w", err)
	}
	recordTime, err := parseStudyTime(recordStartTime)
	if err != nil {
		return nil, fmt.Errorf("parse study record_start_time: %w", err)
	}

	return &storage.StudyRecord{Study: &domain.Study{
		StudyID: studyID, Name: name, CreatedAt: created,
		StartIndex: startIndex, EndIndex: endIndex, NumSamples: numSamples,
		SubjectID: subjectID, PatientID: patientID, DataRecordDurSec: dataRecordDurSec,
		RecordStartTime: recordTime, SourceFileFormat: sourceFileFormat,
		SourceFormatWarning: sourceFormatWarning,
		IngestState:         ingestState,
		SignalRevision:      signalRevision,
	}}, nil
}

func loadStudySourceFile(ctx context.Context, q studyExecutor, studyID string) (*domain.SourceFileMetadata, error) {
	source, _, err := loadStudySourceFileRecord(ctx, q, studyID)
	return source, err
}

const studySourceSelect = `
		SELECT study_id, original_name, source_uri, stored_path, format, sha256,
		       size_bytes, modified_at, imported_at, imported_by, software_version
		FROM study_source_files`

func loadStudySourceFileRecord(ctx context.Context, q studyExecutor, studyID string) (*domain.SourceFileMetadata, string, error) {
	return scanStudySource(q.QueryRowContext(ctx, studySourceSelect+" WHERE study_id = ?", studyID), &studyID)
}

func scanStudySource(row studyScanner, id *string) (*domain.SourceFileMetadata, string, error) {
	var (
		originalName    string
		sourceURI       string
		storedPath      string
		format          string
		sha256          string
		sizeBytes       int64
		modifiedAt      string
		importedAt      string
		importedBy      string
		softwareVersion string
	)
	err := row.Scan(id,
		&originalName, &sourceURI, &storedPath, &format, &sha256,
		&sizeBytes, &modifiedAt, &importedAt, &importedBy, &softwareVersion,
	)
	if err == sql.ErrNoRows {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}

	modified, err := parseStudyTime(modifiedAt)
	if err != nil {
		return nil, "", err
	}
	imported, err := parseStudyTime(importedAt)
	if err != nil {
		return nil, "", err
	}

	return &domain.SourceFileMetadata{
		OriginalName: originalName, SourceURI: sourceURI, Format: format, SHA256: sha256,
		SizeBytes: sizeBytes, ModifiedAt: modified, ImportedAt: imported,
		ImportedBy: importedBy, SoftwareVersion: softwareVersion,
	}, storedPath, nil
}

func loadStudyAttrs(ctx context.Context, q studyExecutor, studyID string) (domain.StudyAttrs, error) {
	rows, err := q.QueryContext(ctx, `SELECT attr_key, attr_value FROM study_attrs WHERE study_id = ?`, studyID)
	if err != nil {
		return domain.StudyAttrs{}, err
	}
	defer rows.Close()

	var attrs domain.StudyAttrs
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return domain.StudyAttrs{}, err
		}
		setStudyAttr(&attrs, key, value)
	}
	return attrs, rows.Err()
}

func setStudyAttr(attrs *domain.StudyAttrs, key, value string) {
	switch key {
	case "lab":
		attrs.Lab = value
	case "pi":
		attrs.PrincipalInvestigator = value
	case "device_type":
		attrs.DeviceType = value
	case "device_serial":
		attrs.DeviceSerial = value
	case "sampling_rate":
		attrs.SamplingRate = value
	case "paradigm":
		attrs.Paradigm = value
	case "population":
		attrs.Population = value
	case "condition":
		attrs.Condition = value
	case "session":
		attrs.Session = value
	case "ethics_approval":
		attrs.EthicsApproval = value
	default:
		if attrs.Custom == nil {
			attrs.Custom = make(map[string]string)
		}
		attrs.Custom[key] = value
	}
}

const studyChannelSelect = `
		SELECT study_id, label, type, unit, channel_id, data_type, sample_rate,
		       samples_per_record, physical_min, physical_max, digital_min,
		       digital_max, scale_factor, offset, transducer, prefilter
		FROM study_channels`

func loadStudyChannels(ctx context.Context, q studyExecutor, studyID string) ([]domain.ChannelDef, error) {
	rows, err := q.QueryContext(ctx, studyChannelSelect+" WHERE study_id = ? ORDER BY channel_id, id", studyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var channels []domain.ChannelDef
	for rows.Next() {
		ch, err := scanStudyChannel(rows, &studyID)
		if err != nil {
			return nil, err
		}
		channels = append(channels, ch)
	}
	return channels, rows.Err()
}

func scanStudyChannel(row studyScanner, id *string) (domain.ChannelDef, error) {
	var ch domain.ChannelDef
	err := row.Scan(id,
		&ch.Label, &ch.Type, &ch.Unit, &ch.ChannelID, &ch.DataType,
		&ch.SampleRate, &ch.SamplesPerRecord, &ch.PhysicalMin, &ch.PhysicalMax,
		&ch.DigitalMin, &ch.DigitalMax, &ch.ScaleFactor, &ch.Offset,
		&ch.Transducer, &ch.Prefilter,
	)
	return ch, err
}

func loadStudyEvents(ctx context.Context, q studyExecutor, studyID string) ([]domain.Event, error) {
	rows, err := q.QueryContext(ctx, `
		SELECT onset_us, channel_id, code, duration_us, description,
		       event_id, event_type, trial_id, source, confidence, attributes_json
		FROM study_events WHERE study_id = ? ORDER BY onset_us, id`, studyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var events []domain.Event
	for rows.Next() {
		var e domain.Event
		var attrsJSON string
		if err := rows.Scan(
			&e.Onset, &e.ChannelID, &e.Code, &e.Duration, &e.Description,
			&e.EventID, &e.Type, &e.TrialID, &e.Source, &e.Confidence, &attrsJSON,
		); err != nil {
			return nil, err
		}
		if attrsJSON != "" && attrsJSON != "{}" {
			if err := json.Unmarshal([]byte(attrsJSON), &e.Attributes); err != nil {
				return nil, fmt.Errorf("unmarshal event attributes: %w", err)
			}
		}
		events = append(events, e)
	}
	return events, rows.Err()
}

func loadStudySSTableFiles(ctx context.Context, q studyExecutor, studyID string) ([]domain.SSTableRef, error) {
	return loadSSTableRefs(ctx, q, studyID, false)
}

func loadSSTableRefs(ctx context.Context, q studyExecutor, studyID string, activeOnly bool) ([]domain.SSTableRef, error) {
	query := `SELECT file_path, shard_id, start_index, end_index, num_blocks,
 data_size, level, remote_key, max_write_sequence, created_at, tombstone
 FROM study_sstable_files WHERE study_id = ?`
	if activeOnly {
		query += " AND tombstone = 0"
	}
	rows, err := q.QueryContext(ctx, query+" ORDER BY max_write_sequence, created_at, file_path", studyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var refs []domain.SSTableRef
	for rows.Next() {
		var (
			ref        domain.SSTableRef
			startIndex uint64
			endIndex   uint64
			createdAt  string
			tombstone  int
		)
		if err := rows.Scan(
			&ref.FilePath, &ref.ShardID, &startIndex, &endIndex, &ref.NumBlocks,
			&ref.DataSize, &ref.Level, &ref.RemoteKey, &ref.MaxWriteSequence, &createdAt, &tombstone,
		); err != nil {
			return nil, err
		}
		ref.IndexRange.Start = startIndex
		ref.IndexRange.End = endIndex
		ref.CreatedAt, _ = parseStudyTime(createdAt)
		ref.Tombstone = tombstone != 0
		refs = append(refs, ref)
	}
	return refs, rows.Err()
}

func replaceStudyAttrsTx(ctx context.Context, tx *sql.Tx, studyID string, attrs map[string]string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM study_attrs WHERE study_id = ?`, studyID); err != nil {
		return fmt.Errorf("delete attrs: %w", err)
	}
	for k, v := range attrs {
		if err := ValidateAttrKey(k); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO study_attrs(study_id, attr_key, attr_value) VALUES (?, ?, ?)`,
			studyID, k, v,
		); err != nil {
			return fmt.Errorf("insert attr %s=%s: %w", k, v, err)
		}
	}
	return nil
}

func replaceStudyChannelsTx(ctx context.Context, tx *sql.Tx, studyID string, channels []domain.ChannelDef) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM study_channels WHERE study_id = ?`, studyID); err != nil {
		return fmt.Errorf("delete study channels: %w", err)
	}
	for _, ch := range channels {
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO study_channels(
				study_id, channel_id, label, type, unit, data_type, sample_rate,
				samples_per_record, physical_min, physical_max, digital_min, digital_max,
				scale_factor, offset, transducer, prefilter
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			studyID, ch.ChannelID, ch.Label, ch.Type, ch.Unit, ch.DataType, ch.SampleRate,
			ch.SamplesPerRecord, ch.PhysicalMin, ch.PhysicalMax, ch.DigitalMin, ch.DigitalMax,
			ch.ScaleFactor, ch.Offset, ch.Transducer, ch.Prefilter,
		); err != nil {
			return fmt.Errorf("insert study channel %d: %w", ch.ChannelID, err)
		}
	}
	return nil
}

func replaceStudyEventsTx(ctx context.Context, tx *sql.Tx, studyID string, events []domain.Event) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM study_events WHERE study_id = ?`, studyID); err != nil {
		return fmt.Errorf("delete study events: %w", err)
	}
	return insertStudyEventsTx(ctx, tx, studyID, events)
}

func insertStudyEventsTx(ctx context.Context, tx *sql.Tx, studyID string, events []domain.Event) error {
	stmt, err := tx.PrepareContext(ctx, `
		INSERT INTO study_events(
			study_id, onset_us, channel_id, code, duration_us, description,
			event_id, event_type, trial_id, source, confidence, attributes_json
		)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	for _, e := range events {
		e = e.Normalize()
		attrsJSON := "{}"
		if len(e.Attributes) > 0 {
			b, err := json.Marshal(e.Attributes)
			if err != nil {
				return fmt.Errorf("marshal event attributes: %w", err)
			}
			attrsJSON = string(b)
		}
		if _, err := stmt.ExecContext(ctx,
			studyID, e.Onset, e.ChannelID, e.Code, e.Duration, e.Description,
			e.EventID, e.Type, e.TrialID, e.Source, e.Confidence, attrsJSON,
		); err != nil {
			return fmt.Errorf("insert event: %w", err)
		}
	}
	return nil
}

func replaceStudySSTableFilesTx(ctx context.Context, tx *sql.Tx, studyID string, refs []domain.SSTableRef) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM study_sstable_files WHERE study_id = ?`, studyID); err != nil {
		return fmt.Errorf("delete study sstable files: %w", err)
	}
	for _, ref := range refs {
		createdAt := ref.CreatedAt
		if createdAt.IsZero() {
			createdAt = time.Now().UTC()
		}
		tombstone := 0
		if ref.Tombstone {
			tombstone = 1
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT INTO study_sstable_files(
				study_id, file_path, shard_id, start_index, end_index,
				num_blocks, data_size, level, remote_key, max_write_sequence, created_at, tombstone
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			studyID, ref.FilePath, ref.ShardID, ref.IndexRange.Start, ref.IndexRange.End,
			ref.NumBlocks, ref.DataSize, ref.Level, ref.RemoteKey, ref.MaxWriteSequence, createdAt.UTC().Format(time.RFC3339Nano), tombstone,
		); err != nil {
			return fmt.Errorf("insert study sstable file %s: %w", ref.FilePath, err)
		}
	}
	return nil
}

func replaceStudySourceFileTx(ctx context.Context, tx *sql.Tx, studyID string, source *domain.SourceFileMetadata, storedPath string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM study_source_files WHERE study_id = ?`, studyID); err != nil {
		return fmt.Errorf("delete study source file: %w", err)
	}
	if source == nil {
		return nil
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO study_source_files(
			study_id, original_name, source_uri, stored_path, format, sha256,
			size_bytes, modified_at, imported_at, imported_by, software_version
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		studyID,
		source.OriginalName,
		source.SourceURI,
		storedPath,
		source.Format,
		source.SHA256,
		source.SizeBytes,
		formatStudyTime(source.ModifiedAt),
		formatStudyTime(source.ImportedAt),
		source.ImportedBy,
		source.SoftwareVersion,
	); err != nil {
		return fmt.Errorf("insert study source file: %w", err)
	}
	return nil
}

func touchStudyTx(ctx context.Context, tx *sql.Tx, studyID string) error {
	if _, err := tx.ExecContext(ctx, `UPDATE studies SET updated_at = ? WHERE study_id = ?`,
		time.Now().UTC().Format(time.RFC3339Nano), studyID,
	); err != nil {
		return fmt.Errorf("touch study: %w", err)
	}
	return nil
}

func formatStudyTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

func parseStudyTime(value string) (time.Time, error) {
	if value == "" {
		return time.Time{}, nil
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05",
	}
	var lastErr error
	for _, layout := range layouts {
		parsed, err := time.Parse(layout, value)
		if err == nil {
			return parsed, nil
		}
		lastErr = err
	}
	return time.Time{}, lastErr
}
