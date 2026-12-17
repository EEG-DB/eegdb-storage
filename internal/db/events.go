package db

import (
	"context"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/errdefs"
)

func (s *Events) AppendEvents(ctx context.Context, studyID string, events []domain.Event) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.operationMu.RLock()
	defer s.operationMu.RUnlock()
	s.transferTokens.Delete(studyID)
	return s.store.AppendEvents(ctx, studyID, events)
}

// ReplaceEvents atomically replaces all events for a study.
func (s *Events) ReplaceEvents(ctx context.Context, studyID string, events []domain.Event) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.operationMu.RLock()
	defer s.operationMu.RUnlock()
	s.transferTokens.Delete(studyID)
	return s.store.ReplaceEvents(ctx, studyID, events)
}

// ReplaceEventsBySource replaces events for a study that match an exact source.
func (s *Events) ReplaceEventsBySource(ctx context.Context, studyID, source string, events []domain.Event) error {
	if source == "" {
		return errdefs.InvalidArgument("source is required")
	}
	s.operationMu.RLock()
	defer s.operationMu.RUnlock()
	s.transferTokens.Delete(studyID)
	return s.store.ReplaceEventsBySource(ctx, studyID, source, events)
}

// ReplaceEventsBySourceAlgorithm replaces automatic events matching source,
// algorithm, and algorithm_version attributes.
func (s *Events) ReplaceEventsBySourceAlgorithm(ctx context.Context, studyID, source, algorithm, version string, events []domain.Event) error {
	if source == "" || algorithm == "" || version == "" {
		return errdefs.InvalidArgument("source, algorithm, and version are required")
	}
	s.operationMu.RLock()
	defer s.operationMu.RUnlock()
	s.transferTokens.Delete(studyID)
	return s.store.ReplaceEventsBySourceAlgorithm(ctx, studyID, source, algorithm, version, events)
}

// QueryEvents returns study events matching filter.
func (s *Events) QueryEvents(ctx context.Context, studyID string, filter domain.QueryEventsFilter) ([]domain.Event, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.operationMu.RLock()
	defer s.operationMu.RUnlock()
	if err := s.store.RequireStudy(ctx, studyID); err != nil {
		return nil, err
	}
	return s.store.QueryEvents(ctx, studyID, filter)
}

// CompactStudy merges SSTables for a study: L0→L1 then L1→L2 when each level has ≥2 files.
