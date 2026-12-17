package meta

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
)

func insertStudyAcquisition(ctx context.Context, tx *sql.Tx, study *domain.Study) error {
	if study.AcquisitionMetadata == nil {
		return nil
	}
	data, err := json.Marshal(study.AcquisitionMetadata)
	if err != nil {
		return fmt.Errorf("encode acquisition metadata: %w", err)
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO study_acquisition(study_id, metadata) VALUES (?, ?)`, study.StudyID, string(data))
	return err
}

func loadStudyAcquisition(ctx context.Context, q studyExecutor, id string) (*domain.AcquisitionMetadata, error) {
	var data string
	err := q.QueryRowContext(ctx, `SELECT metadata FROM study_acquisition WHERE study_id = ?`, id).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return decodeAcquisition(data)
}

func decodeAcquisition(data string) (*domain.AcquisitionMetadata, error) {
	var metadata domain.AcquisitionMetadata
	if err := json.Unmarshal([]byte(data), &metadata); err != nil {
		return nil, fmt.Errorf("decode acquisition metadata: %w", err)
	}
	return &metadata, nil
}
