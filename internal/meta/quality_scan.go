package meta

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/eegdb/eegdb-storage/internal/domain"
)

// ReplaceQualityScan atomically replaces detector annotations, their rollups,
// and the mirrored artifact events for one algorithm version.
func (s *Store) ReplaceQualityScan(
	ctx context.Context,
	studyID, algorithm, version string,
	annotations []domain.QualityAnnotation,
	artifactEvents []domain.Event,
) error {
	if studyID == "" || algorithm == "" || version == "" {
		return fmt.Errorf("study ID, algorithm, and version are required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.db.Update(ctx, func(tx *sql.Tx) error {
		exists, err := studyExists(ctx, tx, studyID)
		if err != nil {
			return fmt.Errorf("check study exists: %w", err)
		}
		if !exists {
			return fmt.Errorf("study %q does not exist", studyID)
		}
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
		if err := rebuildQualitySummariesTx(ctx, tx, studyID, algorithm, version); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM study_events
			WHERE study_id = ? AND source = ?
			AND json_extract(attributes_json, '$.algorithm') = ?
			AND json_extract(attributes_json, '$.algorithm_version') = ?`,
			studyID, domain.EventSourceFromQuality, algorithm, version,
		); err != nil {
			return fmt.Errorf("delete previous quality events: %w", err)
		}
		return insertStudyEventsTx(ctx, tx, studyID, artifactEvents)
	})
}
