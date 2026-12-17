package meta

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/errdefs"
)

func (s *Store) AppendEvents(ctx context.Context, studyID string, events []domain.Event) error {
	return s.mutateEvents(ctx, studyID, "", nil, events)
}

// ReplaceEvents atomically replaces every event attached to a study.
func (s *Store) ReplaceEvents(ctx context.Context, studyID string, events []domain.Event) error {
	return s.mutateEvents(ctx, studyID, `1 = 1`, nil, events)
}

func (s *Store) ReplaceEventsBySource(ctx context.Context, studyID, source string, events []domain.Event) error {
	if source == "" {
		return errdefs.InvalidArgument("source is required")
	}
	return s.mutateEvents(ctx, studyID, `source = ?`, []any{source}, events)
}

func (s *Store) ReplaceEventsBySourceAlgorithm(ctx context.Context, studyID, source, algorithm, version string, events []domain.Event) error {
	if source == "" || algorithm == "" || version == "" {
		return errdefs.InvalidArgument("source, algorithm, and version are required")
	}
	return s.mutateEvents(
		ctx,
		studyID,
		`source = ? AND json_extract(attributes_json, '$.algorithm') = ? AND json_extract(attributes_json, '$.algorithm_version') = ?`,
		[]any{source, algorithm, version},
		events,
	)
}

func (s *Store) mutateEvents(ctx context.Context, studyID, deletePredicate string, deleteArgs []any, events []domain.Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	return s.db.Update(ctx, func(tx *sql.Tx) error {
		exists, err := studyExists(ctx, tx, studyID)
		if err != nil {
			return fmt.Errorf("check study exists: %w", err)
		}
		if !exists {
			return errdefs.NotFound("study", studyID)
		}
		if deletePredicate != "" {
			args := append([]any{studyID}, deleteArgs...)
			if _, err := tx.ExecContext(ctx, `DELETE FROM study_events WHERE study_id = ? AND `+deletePredicate, args...); err != nil {
				return fmt.Errorf("replace study events: %w", err)
			}
		}
		return insertStudyEventsTx(ctx, tx, studyID, events)
	})
}
