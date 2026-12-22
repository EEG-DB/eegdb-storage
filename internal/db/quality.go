package db

import (
	"context"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
)

// AddQualityAnnotation stores a manual/imported quality annotation.
func (s *Quality) AddQualityAnnotation(ctx context.Context, annotation domain.QualityAnnotation) (domain.QualityAnnotation, error) {
	if err := ctx.Err(); err != nil {
		return domain.QualityAnnotation{}, err
	}
	s.operationMu.RLock()
	defer s.operationMu.RUnlock()
	stored, err := s.store.AddQualityAnnotation(ctx, annotation)
	if err != nil {
		return domain.QualityAnnotation{}, err
	}
	s.transferTokens.Delete(annotation.StudyID)
	return stored, nil
}

func (s *Quality) UpdateQualityAnnotation(ctx context.Context, annotation domain.QualityAnnotation) (domain.QualityAnnotation, error) {
	s.operationMu.RLock()
	defer s.operationMu.RUnlock()
	stored, err := s.store.UpdateQualityAnnotation(ctx, annotation)
	if err != nil {
		return domain.QualityAnnotation{}, err
	}
	s.transferTokens.Delete(annotation.StudyID)
	return stored, nil
}

func (s *Quality) DeleteQualityAnnotation(ctx context.Context, studyID string, annotationID int64) error {
	s.operationMu.RLock()
	defer s.operationMu.RUnlock()
	if err := s.store.DeleteQualityAnnotation(ctx, studyID, annotationID); err != nil {
		return err
	}
	s.transferTokens.Delete(studyID)
	return nil
}

// QueryQualityAnnotations returns quality annotations for a study/range.
func (s *Quality) QueryQualityAnnotations(ctx context.Context, filter domain.QueryQualityFilter) ([]domain.QualityAnnotation, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := s.store.RequireStudy(ctx, filter.StudyID); err != nil {
		return nil, err
	}
	return s.store.QueryQualityAnnotations(ctx, filter)
}

// QualitySummaries returns study-level and channel-level quality rollups.
func (s *Quality) QualitySummaries(ctx context.Context, studyID string) ([]domain.QualitySummary, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := s.store.RequireStudy(ctx, studyID); err != nil {
		return nil, err
	}
	return s.store.QualitySummaries(ctx, studyID)
}

// QueryQualityOverview returns annotations and rollups from one metadata snapshot.
func (s *Quality) QueryQualityOverview(ctx context.Context, filter domain.QueryQualityFilter) ([]domain.QualityAnnotation, []domain.QualitySummary, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if err := s.store.RequireStudy(ctx, filter.StudyID); err != nil {
		return nil, nil, err
	}
	return s.store.QueryQualityOverview(ctx, filter)
}
