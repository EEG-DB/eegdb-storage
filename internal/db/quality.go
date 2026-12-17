package db

import (
	"context"
	"fmt"
	"math"
	"sort"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/quality"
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

// QualityScore computes a quality score for a study, channel, or index range.
func (s *Quality) QualityScore(ctx context.Context, filter domain.QueryQualityFilter) (domain.QualityScore, error) {
	if err := ctx.Err(); err != nil {
		return domain.QualityScore{}, err
	}
	study, err := s.store.GetStudyMetadata(ctx, filter.StudyID)
	if err != nil {
		return domain.QualityScore{}, err
	}
	annotations, err := s.store.QueryQualityAnnotations(ctx, filter)
	if err != nil {
		return domain.QualityScore{}, err
	}
	span := scoreSpan(study, filter)
	if span == 0 {
		span = 1
	}
	score := domain.QualityScore{
		StudyID:         filter.StudyID,
		ChannelID:       filter.ChannelID,
		AnnotationCount: len(annotations),
		IssueBreakdown:  map[string]float64{},
	}
	if filter.StartIndex != nil {
		score.StartIndex = *filter.StartIndex
	}
	if filter.EndIndex != nil {
		score.EndIndex = *filter.EndIndex
	}

	badSpan := uint64(0)
	unusableSpan := uint64(0)
	artifactSpan := uint64(0)
	issueSpan := map[string]uint64{}
	for _, annotation := range annotations {
		overlap := annotationOverlapSpan(annotation, score.StartIndex, score.EndIndex)
		if overlap == 0 {
			continue
		}
		issueSpan[annotation.Type] += overlap
		switch annotation.Severity {
		case domain.QualitySeverityUnusable:
			unusableSpan += overlap
			artifactSpan += overlap
		case domain.QualitySeverityBad:
			badSpan += overlap
			artifactSpan += overlap
		case domain.QualitySeverityWarning:
			artifactSpan += overlap / 2
		}
	}
	score.BadSampleRatio = clampRatio(float64(badSpan) / float64(span))
	score.UnusableSampleRatio = clampRatio(float64(unusableSpan) / float64(span))
	score.ArtifactOverlapRatio = clampRatio(float64(artifactSpan) / float64(span))
	for issue, count := range issueSpan {
		score.IssueBreakdown[issue] = clampRatio(float64(count) / float64(span))
	}
	score.Score = computeQualityScore(score.BadSampleRatio, score.UnusableSampleRatio, score.ArtifactOverlapRatio, score.IssueBreakdown)
	score.Grade = qualityGrade(score.Score)
	score.DominantIssues = dominantIssues(score.IssueBreakdown, 3)
	return score, nil
}

// ScanQuality runs the built-in conservative detector over int16 channels.
//
// Call chain:
//   - normalize and validate detector options
//   - read every supported channel as separate contiguous intervals
//   - quality.DetectInt16Channel creates quality annotations
//   - ReplaceQualityScan replaces only this algorithm/version output
//   - mirrored artifact events are merged and written through event versioning
//
// The raw EEG samples are never modified. Quality state is stored as metadata
// and mirrored artifacts, so analysis code can decide whether to reject or mark.
func (s *Quality) ScanQuality(ctx context.Context, studyID string, opts quality.DetectorOptions) (domain.QualityScanReport, error) {
	if err := ctx.Err(); err != nil {
		return domain.QualityScanReport{}, err
	}
	opts = opts.Normalize()
	if err := opts.Validate(); err != nil {
		return domain.QualityScanReport{}, err
	}
	s.operationMu.RLock()
	defer s.operationMu.RUnlock()

	study, err := s.store.GetStudyMetadata(ctx, studyID)
	if err != nil {
		return domain.QualityScanReport{}, err
	}
	var annotations []domain.QualityAnnotation
	scanned := 0
	for _, channel := range study.Channels {
		if err := ctx.Err(); err != nil {
			return domain.QualityScanReport{}, err
		}
		if channel.DataType != 0 && channel.DataType != domain.DataTypeADC_RAW_INT16 {
			continue
		}
		spans, err := s.querySpans(ctx, studyID, channel.ChannelID, 0, ^uint64(0))
		if err != nil {
			return domain.QualityScanReport{}, fmt.Errorf("scan channel %d: %w", channel.ChannelID, err)
		}
		if len(spans) == 0 {
			continue
		}
		scanned++
		for _, span := range spans {
			annotations = append(annotations, quality.DetectInt16Channel(studyID, channel, span.StartIndex, span.Values, opts)...)
		}
	}

	if err := ctx.Err(); err != nil {
		return domain.QualityScanReport{}, err
	}
	s.transferTokens.Delete(studyID)
	if err := s.store.ReplaceQualityScan(
		ctx,
		studyID,
		quality.BasicDetectorAlgorithm,
		quality.BasicDetectorVersion,
		annotations,
	); err != nil {
		return domain.QualityScanReport{}, err
	}
	summaries, err := s.store.QualitySummaries(ctx, studyID)
	if err != nil {
		return domain.QualityScanReport{}, err
	}
	return domain.QualityScanReport{
		StudyID:          studyID,
		Algorithm:        quality.BasicDetectorAlgorithm,
		AlgorithmVersion: quality.BasicDetectorVersion,
		DetectorOptions:  opts,
		ScannedChannels:  scanned,
		Annotations:      annotations,
		Summaries:        summaries,
	}, nil
}

func scoreSpan(study *domain.StudyMetadata, filter domain.QueryQualityFilter) uint64 {
	if filter.StartIndex != nil && filter.EndIndex != nil && *filter.EndIndex > *filter.StartIndex {
		return *filter.EndIndex - *filter.StartIndex
	}
	if study.EndIndex > study.StartIndex {
		return study.EndIndex - study.StartIndex
	}
	return uint64(study.NumSamples)
}

func annotationOverlapSpan(annotation domain.QualityAnnotation, start, end uint64) uint64 {
	aStart, aEnd := annotation.StartIndex, annotation.EndIndex
	if end == 0 || end < start {
		end = aEnd
	}
	if aEnd <= start || aStart >= end {
		return 0
	}
	if aStart < start {
		aStart = start
	}
	if aEnd > end {
		aEnd = end
	}
	if aEnd <= aStart {
		return 0
	}
	return aEnd - aStart
}

func computeQualityScore(badRatio, unusableRatio, artifactRatio float64, issues map[string]float64) float64 {
	score := 100.0
	score -= unusableRatio * 80
	score -= badRatio * 50
	score -= artifactRatio * 20
	for issue, ratio := range issues {
		switch issue {
		case domain.QualityTypeFlatline, domain.QualityTypeSaturation, domain.QualityTypeBadChannel:
			score -= ratio * 30
		case domain.QualityTypeLineNoise, domain.QualityTypeHighFreqNoise, domain.QualityTypeEyeBlink:
			score -= ratio * 18
		case domain.QualityTypeSpike, domain.QualityTypeHighAmplitude:
			score -= ratio * 10
		}
	}
	return math.Round(math.Max(0, math.Min(100, score))*10) / 10
}

func qualityGrade(score float64) string {
	switch {
	case score >= 90:
		return "excellent"
	case score >= 75:
		return "good"
	case score >= 60:
		return "fair"
	case score >= 40:
		return "poor"
	default:
		return "bad"
	}
}

func dominantIssues(issues map[string]float64, limit int) []string {
	type item struct {
		name  string
		ratio float64
	}
	items := make([]item, 0, len(issues))
	for name, ratio := range issues {
		if ratio > 0 {
			items = append(items, item{name: name, ratio: ratio})
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].ratio == items[j].ratio {
			return items[i].name < items[j].name
		}
		return items[i].ratio > items[j].ratio
	})
	if len(items) > limit {
		items = items[:limit]
	}
	out := make([]string, len(items))
	for i, item := range items {
		out[i] = item.name
	}
	return out
}

func clampRatio(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
