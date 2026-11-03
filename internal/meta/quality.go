package meta

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"github.com/eegdb/eegdb-storage/internal/domain"
	"github.com/eegdb/eegdb-storage/internal/errdefs"
)

const studyLevelChannelKey int64 = -1

// AddQualityAnnotation stores a single quality annotation and refreshes
// rollups for the affected study.
func (s *Store) AddQualityAnnotation(ctx context.Context, annotation domain.QualityAnnotation) (domain.QualityAnnotation, error) {
	if annotation.StudyID == "" {
		return domain.QualityAnnotation{}, fmt.Errorf("study ID is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	var stored domain.QualityAnnotation
	err := s.db.Update(ctx, func(tx *sql.Tx) error {
		var err error
		stored, err = insertQualityAnnotationTx(ctx, tx, annotation)
		if err != nil {
			return err
		}
		return rebuildQualitySummariesTx(ctx, tx, annotation.StudyID, annotation.Algorithm, annotation.AlgorithmVersion)
	})
	if err != nil {
		return domain.QualityAnnotation{}, err
	}
	return stored, nil
}

// UpdateQualityAnnotation replaces one annotation and refreshes rollups.
func (s *Store) UpdateQualityAnnotation(ctx context.Context, annotation domain.QualityAnnotation) (domain.QualityAnnotation, error) {
	if annotation.ID <= 0 || annotation.StudyID == "" {
		return domain.QualityAnnotation{}, errdefs.InvalidArgument("annotation ID and study ID are required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	annotation.UpdatedAt = time.Now().UTC()
	metrics, err := json.Marshal(annotation.Metrics)
	if err != nil {
		return domain.QualityAnnotation{}, fmt.Errorf("marshal quality metrics: %w", err)
	}
	var channel any
	if annotation.ChannelID != nil {
		channel = *annotation.ChannelID
	}
	err = s.db.Update(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE quality_annotations SET
			channel_id=?, start_index=?, end_index=?, start_time_us=?, end_time_us=?,
			type=?, severity=?, confidence=?, source=?, algorithm=?, algorithm_version=?,
			metrics_json=?, updated_at=?, reviewed_by=?, review_note=?
			WHERE id=? AND study_id=?`,
			channel, annotation.StartIndex, annotation.EndIndex, annotation.StartTimeUS, annotation.EndTimeUS,
			annotation.Type, annotation.Severity, annotation.Confidence, annotation.Source,
			annotation.Algorithm, annotation.AlgorithmVersion, string(metrics),
			annotation.UpdatedAt.Format(time.RFC3339Nano), annotation.ReviewedBy, annotation.ReviewNote,
			annotation.ID, annotation.StudyID)
		if err != nil {
			return err
		}
		count, _ := res.RowsAffected()
		if count == 0 {
			return errdefs.NotFound("quality annotation", fmt.Sprint(annotation.ID))
		}
		return rebuildQualitySummariesTx(ctx, tx, annotation.StudyID, annotation.Algorithm, annotation.AlgorithmVersion)
	})
	return annotation, err
}

// DeleteQualityAnnotation deletes one annotation and refreshes rollups.
func (s *Store) DeleteQualityAnnotation(ctx context.Context, studyID string, annotationID int64) error {
	if annotationID <= 0 || studyID == "" {
		return errdefs.InvalidArgument("annotation ID and study ID are required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.db.Update(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM quality_annotations WHERE id=? AND study_id=?`, annotationID, studyID)
		if err != nil {
			return err
		}
		count, _ := res.RowsAffected()
		if count == 0 {
			return errdefs.NotFound("quality annotation", fmt.Sprint(annotationID))
		}
		return rebuildQualitySummariesTx(ctx, tx, studyID, "", "")
	})
}

// ReplaceAutoQualityAnnotations replaces automatic detector output for a study
// and algorithm version. Manual and imported annotations are preserved.
func (s *Store) ReplaceAutoQualityAnnotations(ctx context.Context, studyID, algorithm, version string, annotations []domain.QualityAnnotation) error {
	if studyID == "" {
		return fmt.Errorf("study ID is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.db.Update(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx,
			`DELETE FROM quality_annotations WHERE study_id = ? AND source = ? AND algorithm = ? AND algorithm_version = ?`,
			studyID, domain.QualitySourceAuto, algorithm, version,
		); err != nil {
			return fmt.Errorf("delete previous quality annotations: %w", err)
		}
		for _, annotation := range annotations {
			annotation.StudyID = studyID
			annotation.Source = domain.QualitySourceAuto
			annotation.Algorithm = algorithm
			annotation.AlgorithmVersion = version
			if _, err := insertQualityAnnotationTx(ctx, tx, annotation); err != nil {
				return err
			}
		}
		return rebuildQualitySummariesTx(ctx, tx, studyID, algorithm, version)
	})
}

// QueryQualityAnnotations returns quality annotations matching the filter.
func (s *Store) QueryQualityAnnotations(ctx context.Context, filter domain.QueryQualityFilter) ([]domain.QualityAnnotation, error) {
	if filter.StudyID == "" {
		return nil, fmt.Errorf("study ID is required")
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return queryQualityAnnotations(ctx, s.db, filter)
}

func queryQualityAnnotations(ctx context.Context, q studyExecutor, filter domain.QueryQualityFilter) ([]domain.QualityAnnotation, error) {
	query := `SELECT id, study_id, channel_id, start_index, end_index, start_time_us, end_time_us,
		type, severity, confidence, source, algorithm, algorithm_version, metrics_json,
		created_at, updated_at, reviewed_by, review_note
		FROM quality_annotations WHERE study_id = ?`
	args := []interface{}{filter.StudyID}
	if filter.ChannelID != nil {
		query += ` AND (channel_id = ? OR channel_id IS NULL)`
		args = append(args, *filter.ChannelID)
	}
	if filter.StartIndex != nil {
		query += ` AND end_index > ?`
		args = append(args, *filter.StartIndex)
	}
	if filter.EndIndex != nil {
		query += ` AND start_index < ?`
		args = append(args, *filter.EndIndex)
	}
	if filter.StartTimeUS != nil {
		query += ` AND end_time_us > ?`
		args = append(args, *filter.StartTimeUS)
	}
	if filter.EndTimeUS != nil {
		query += ` AND start_time_us < ?`
		args = append(args, *filter.EndTimeUS)
	}
	if filter.Type != "" {
		query += ` AND type = ?`
		args = append(args, filter.Type)
	}
	if filter.Severity != "" {
		query += ` AND severity = ?`
		args = append(args, filter.Severity)
	}
	if filter.Source != "" {
		query += ` AND source = ?`
		args = append(args, filter.Source)
	}
	query += ` ORDER BY start_index, channel_id, id`

	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []domain.QualityAnnotation
	for rows.Next() {
		annotation, err := scanQualityAnnotation(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, annotation)
	}
	return out, rows.Err()
}

// QualitySummaries returns study-level and channel-level quality rollups.
func (s *Store) QualitySummaries(ctx context.Context, studyID string) ([]domain.QualitySummary, error) {
	if studyID == "" {
		return nil, fmt.Errorf("study ID is required")
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return queryQualitySummaries(ctx, s.db, studyID)
}

func queryQualitySummaries(ctx context.Context, q studyExecutor, studyID string) ([]domain.QualitySummary, error) {
	rows, err := q.QueryContext(ctx, `SELECT study_id, channel_id, annotation_count, bad_count, unusable_count,
		bad_sample_count, unusable_sample_count, worst_severity, last_quality_scan_at,
		algorithm, algorithm_version, updated_at
		FROM quality_summaries WHERE study_id = ? ORDER BY channel_id`, studyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []domain.QualitySummary
	for rows.Next() {
		summary, err := scanQualitySummary(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, summary)
	}
	return out, rows.Err()
}

// QueryQualityOverview returns annotations and summaries from one read snapshot.
func (s *Store) QueryQualityOverview(ctx context.Context, filter domain.QueryQualityFilter) ([]domain.QualityAnnotation, []domain.QualitySummary, error) {
	if filter.StudyID == "" {
		return nil, nil, fmt.Errorf("study ID is required")
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	var annotations []domain.QualityAnnotation
	var summaries []domain.QualitySummary
	err := s.db.View(ctx, func(tx *sql.Tx) error {
		var err error
		annotations, err = queryQualityAnnotations(ctx, tx, filter)
		if err != nil {
			return err
		}
		summaries, err = queryQualitySummaries(ctx, tx, filter.StudyID)
		return err
	})
	return annotations, summaries, err
}

// DeleteStudyQuality removes all quality metadata for a study.
func (s *Store) DeleteStudyQuality(ctx context.Context, studyID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.db.ExecContext(ctx, `DELETE FROM quality_annotations WHERE study_id = ?`, studyID)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `DELETE FROM quality_summaries WHERE study_id = ?`, studyID)
	return err
}

func insertQualityAnnotationTx(ctx context.Context, tx *sql.Tx, annotation domain.QualityAnnotation) (domain.QualityAnnotation, error) {
	now := time.Now().UTC()
	if annotation.CreatedAt.IsZero() {
		annotation.CreatedAt = now
	}
	if annotation.UpdatedAt.IsZero() {
		annotation.UpdatedAt = annotation.CreatedAt
	}
	metrics := annotation.Metrics
	if metrics == nil {
		metrics = map[string]interface{}{}
	}
	metricsJSON, err := json.Marshal(metrics)
	if err != nil {
		return domain.QualityAnnotation{}, fmt.Errorf("marshal quality metrics: %w", err)
	}

	var channel any
	if annotation.ChannelID != nil {
		channel = *annotation.ChannelID
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO quality_annotations(
		study_id, channel_id, start_index, end_index, start_time_us, end_time_us,
		type, severity, confidence, source, algorithm, algorithm_version, metrics_json,
		created_at, updated_at, reviewed_by, review_note)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		annotation.StudyID, channel, annotation.StartIndex, annotation.EndIndex,
		annotation.StartTimeUS, annotation.EndTimeUS, annotation.Type, annotation.Severity,
		annotation.Confidence, annotation.Source, annotation.Algorithm, annotation.AlgorithmVersion,
		string(metricsJSON), annotation.CreatedAt.Format(time.RFC3339Nano),
		annotation.UpdatedAt.Format(time.RFC3339Nano), annotation.ReviewedBy, annotation.ReviewNote,
	)
	if err != nil {
		return domain.QualityAnnotation{}, fmt.Errorf("insert quality annotation: %w", err)
	}
	annotation.ID, _ = res.LastInsertId()
	return annotation, nil
}

func rebuildQualitySummariesTx(ctx context.Context, tx *sql.Tx, studyID, algorithm, version string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM quality_summaries WHERE study_id = ?`, studyID); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT channel_id, severity, start_index, end_index FROM quality_annotations WHERE study_id = ?`, studyID)
	if err != nil {
		return err
	}
	defer rows.Close()

	summaries := map[int64]*domain.QualitySummary{
		studyLevelChannelKey: {StudyID: studyID, Algorithm: algorithm, AlgorithmVersion: version},
	}
	for rows.Next() {
		var channel sql.NullInt64
		var severity string
		var startIndex, endIndex uint64
		if err := rows.Scan(&channel, &severity, &startIndex, &endIndex); err != nil {
			return err
		}
		keys := []int64{studyLevelChannelKey}
		if channel.Valid {
			keys = append(keys, channel.Int64)
		}
		for _, key := range keys {
			summary := summaries[key]
			if summary == nil {
				summary = &domain.QualitySummary{StudyID: studyID, Algorithm: algorithm, AlgorithmVersion: version}
				if key != studyLevelChannelKey {
					ch := uint16(key)
					summary.ChannelID = &ch
				}
				summaries[key] = summary
			}
			var span uint64
			if endIndex >= startIndex {
				span = endIndex - startIndex
			}
			summary.AnnotationCount++
			if severityRank(severity) > severityRank(summary.WorstSeverity) {
				summary.WorstSeverity = severity
			}
			switch severity {
			case domain.QualitySeverityBad:
				summary.BadCount++
				summary.BadSampleCount += span
			case domain.QualitySeverityUnusable:
				summary.UnusableCount++
				summary.UnusableSampleCount += span
			}
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}

	now := time.Now().UTC().Format(time.RFC3339Nano)
	for key, summary := range summaries {
		if summary.AnnotationCount == 0 {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO quality_summaries(
			study_id, channel_id, annotation_count, bad_count, unusable_count,
			bad_sample_count, unusable_sample_count, worst_severity, last_quality_scan_at,
			algorithm, algorithm_version, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			studyID, key, summary.AnnotationCount, summary.BadCount, summary.UnusableCount,
			summary.BadSampleCount, summary.UnusableSampleCount, summary.WorstSeverity, now,
			algorithm, version, now,
		); err != nil {
			return fmt.Errorf("insert quality summary: %w", err)
		}
	}
	return nil
}

func scanQualityAnnotation(rows interface {
	Scan(dest ...any) error
}) (domain.QualityAnnotation, error) {
	var annotation domain.QualityAnnotation
	var channel sql.NullInt64
	var metricsJSON, createdAt, updatedAt string
	if err := rows.Scan(
		&annotation.ID, &annotation.StudyID, &channel, &annotation.StartIndex, &annotation.EndIndex,
		&annotation.StartTimeUS, &annotation.EndTimeUS, &annotation.Type, &annotation.Severity,
		&annotation.Confidence, &annotation.Source, &annotation.Algorithm, &annotation.AlgorithmVersion,
		&metricsJSON, &createdAt, &updatedAt, &annotation.ReviewedBy, &annotation.ReviewNote,
	); err != nil {
		return domain.QualityAnnotation{}, err
	}
	if channel.Valid {
		ch := uint16(channel.Int64)
		annotation.ChannelID = &ch
	}
	if metricsJSON != "" {
		_ = json.Unmarshal([]byte(metricsJSON), &annotation.Metrics)
	}
	annotation.CreatedAt, _ = time.Parse(time.RFC3339Nano, createdAt)
	annotation.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updatedAt)
	return annotation, nil
}

func scanQualitySummary(rows interface {
	Scan(dest ...any) error
}) (domain.QualitySummary, error) {
	var summary domain.QualitySummary
	var channel int64
	var lastScan, updatedAt string
	if err := rows.Scan(
		&summary.StudyID, &channel, &summary.AnnotationCount, &summary.BadCount,
		&summary.UnusableCount, &summary.BadSampleCount, &summary.UnusableSampleCount,
		&summary.WorstSeverity, &lastScan, &summary.Algorithm, &summary.AlgorithmVersion, &updatedAt,
	); err != nil {
		return domain.QualitySummary{}, err
	}
	if channel != studyLevelChannelKey {
		ch := uint16(channel)
		summary.ChannelID = &ch
	}
	summary.LastQualityScanAt, _ = time.Parse(time.RFC3339Nano, lastScan)
	summary.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updatedAt)
	return summary, nil
}

func severityRank(severity string) int {
	switch severity {
	case domain.QualitySeverityInfo:
		return 1
	case domain.QualitySeverityWarning:
		return 2
	case domain.QualitySeverityBad:
		return 3
	case domain.QualitySeverityUnusable:
		return 4
	default:
		return 0
	}
}
