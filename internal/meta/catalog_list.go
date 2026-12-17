package meta

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"strings"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
)

const catalogPageSize = 256

// ListStudyMetadata uses one catalog read and four child queries per page.
// Hold the same lock across all pages so concurrent publication or deletion
// cannot mix different catalog generations in one response.
func (s *Store) ListStudyMetadata(ctx context.Context, attrs map[string]string) ([]*domain.StudyMetadata, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	query := studyBaseSelect + " WHERE deletion_state = 'active'"
	var args []any
	if len(attrs) > 0 {
		filter, values := buildStudyFilter(attrs)
		query += " AND study_id IN (" + filter + ") ORDER BY study_id"
		args = values
	} else {
		query += " ORDER BY created_at, study_id"
	}
	var studies []*domain.Study
	err := readCatalogRows(ctx, s.db, query, args, func(rows *sql.Rows) error {
		record, err := scanStudyBase(rows)
		if err != nil {
			return err
		}
		studies = append(studies, record.Study)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list catalog: %w", err)
	}
	result := make([]*domain.StudyMetadata, 0, len(studies))
	for page := range slices.Chunk(studies, catalogPageSize) {
		if err := loadCatalogPage(ctx, s.db, page); err != nil {
			return nil, fmt.Errorf("load catalog metadata: %w", err)
		}
		for i, study := range page {
			result = append(result, study.Metadata())
			page[i] = nil
		}
	}
	return result, nil
}

func readCatalogRows(ctx context.Context, q studyExecutor, query string, args []any, scan func(*sql.Rows) error) error {
	rows, err := q.QueryContext(ctx, query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

func loadCatalogPage(ctx context.Context, q studyExecutor, page []*domain.Study) error {
	index := make(map[string]*domain.Study, len(page))
	args := make([]any, len(page))
	for i, study := range page {
		index[study.StudyID] = study
		args[i] = study.StudyID
	}
	where := " WHERE study_id IN (" + strings.Repeat("?,", len(page)-1) + "?)"
	if err := readCatalogRows(ctx, q, "SELECT study_id, attr_key, attr_value FROM study_attrs"+where, args, func(rows *sql.Rows) error {
		var id, key, value string
		if err := rows.Scan(&id, &key, &value); err != nil {
			return err
		}
		setStudyAttr(&index[id].Attributes, key, value)
		return nil
	}); err != nil {
		return err
	}
	if err := readCatalogRows(ctx, q, studyChannelSelect+where+" ORDER BY study_id, channel_id, id", args, func(rows *sql.Rows) error {
		var id string
		ch, err := scanStudyChannel(rows, &id)
		if err != nil {
			return err
		}
		index[id].Channels = append(index[id].Channels, ch)
		return nil
	}); err != nil {
		return err
	}
	if err := readCatalogRows(ctx, q, studySourceSelect+where, args, func(rows *sql.Rows) error {
		var id string
		source, _, err := scanStudySource(rows, &id)
		if err != nil {
			return err
		}
		index[id].SourceFile = source
		return nil
	}); err != nil {
		return err
	}
	return readCatalogRows(ctx, q, "SELECT study_id, metadata FROM study_acquisition"+where, args, func(rows *sql.Rows) error {
		var id, data string
		if err := rows.Scan(&id, &data); err != nil {
			return err
		}
		metadata, err := decodeAcquisition(data)
		if err != nil {
			return err
		}
		index[id].AcquisitionMetadata = metadata
		return nil
	})
}
