package meta

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/errdefs"
	"github.com/EEG-DB/eegdb-storage/internal/logging"
)

var indexLog = logging.L("meta.index")

// FindStudies returns study IDs matching ALL given attributes (AND semantics).
func (s *Store) FindStudies(ctx context.Context, attrs map[string]string) ([]string, error) {
	if len(attrs) == 0 {
		return nil, nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	query, args := buildStudyFilter(attrs)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		indexLog.Error("find studies failed", "err", err)
		return nil, fmt.Errorf("find studies: %w", err)
	}
	defer rows.Close()

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan study ID: %w", err)
		}
		ids = append(ids, id)
	}
	sort.Strings(ids)
	if len(ids) == 0 {
		return nil, rows.Err()
	}
	return ids, rows.Err()
}

// FindStudiesByAttr finds studies by a single attribute.
func (s *Store) FindStudiesByAttr(ctx context.Context, key, value string) ([]string, error) {
	return s.FindStudies(ctx, map[string]string{key: value})
}

// IndexStats returns attribute-index statistics.
func (s *Store) IndexStats(ctx context.Context) (domain.AttributeIndexStats, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var numStudies int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(DISTINCT study_id) FROM study_attrs`).Scan(&numStudies); err != nil {
		return domain.AttributeIndexStats{}, fmt.Errorf("count indexed studies: %w", err)
	}

	var numPostings int
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM (SELECT DISTINCT attr_key, attr_value FROM study_attrs)`,
	).Scan(&numPostings); err != nil {
		return domain.AttributeIndexStats{}, fmt.Errorf("count index postings: %w", err)
	}

	return domain.AttributeIndexStats{NumStudies: numStudies, NumPostings: numPostings}, nil
}

func insertStudyAttrsTx(ctx context.Context, tx *sql.Tx, studyID string, attrs map[string]string) error {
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

func deleteStudyAttrsTx(ctx context.Context, tx *sql.Tx, studyID string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM study_attrs WHERE study_id = ?`, studyID)
	if err != nil {
		return fmt.Errorf("delete attrs for %s: %w", studyID, err)
	}
	return nil
}

func buildFindStudiesQuery(attrs map[string]string) (string, []any) {
	n := len(attrs)
	parts := make([]string, 0, n)
	args := make([]any, 0, n*2+1)

	for k, v := range attrs {
		parts = append(parts, `(attr_key = ? AND attr_value = ?)`)
		args = append(args, k, v)
	}

	query := fmt.Sprintf(`
SELECT study_id
FROM study_attrs
WHERE %s
GROUP BY study_id
HAVING COUNT(*) = ?`, strings.Join(parts, " OR "))
	args = append(args, n)
	return query, args
}

func ValidateAttrKey(key string) error {
	if key == "" {
		return errdefs.InvalidArgument("attribute key cannot be empty")
	}
	if strings.Contains(key, "=") {
		return errdefs.InvalidArgument("attribute key cannot contain '='")
	}
	return nil
}

func buildStudyFilter(attrs map[string]string) (string, []any) {
	query, args := buildFindStudiesQuery(attrs)
	if modality, ok := attrs["acquisition_modality"]; ok {
		remaining := make(map[string]string, len(attrs)-1)
		for key, value := range attrs {
			if key != "acquisition_modality" {
				remaining[key] = value
			}
		}
		const filter = `SELECT a.study_id FROM study_acquisition a
			WHERE EXISTS (
				SELECT 1 FROM json_each(a.metadata, '$.modalities') WHERE value = ?
			)`
		query, args = filter, []any{modality}
		if len(remaining) != 0 {
			attrQuery, attrArgs := buildFindStudiesQuery(remaining)
			query = filter + " INTERSECT " + attrQuery
			args = append(args, attrArgs...)
		}
	}
	return query, args
}
