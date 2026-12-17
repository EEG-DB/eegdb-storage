package meta

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strconv"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
)

// ReplaceQualityScan atomically replaces detector annotations, their rollups,
// and the mirrored artifact events for one algorithm version.
func (s *Store) ReplaceQualityScan(
	ctx context.Context,
	studyID, algorithm, version string,
	annotations []domain.QualityAnnotation,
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
		return refreshQualityTx(ctx, tx, studyID, algorithm, version)
	})
}

// Derive both projections from the same transaction, including persisted IDs
// and the recording origin. Detector timestamps are recording-relative.
func refreshQualityTx(ctx context.Context, tx *sql.Tx, studyID, algorithm, version string) error {
	if err := rebuildQualitySummariesTx(ctx, tx, studyID, algorithm, version); err != nil {
		return err
	}
	study, err := loadStudyBase(ctx, tx, studyID, true)
	if err != nil {
		return err
	}
	annotations, err := queryQualityAnnotations(ctx, tx, domain.QueryQualityFilter{StudyID: studyID, Source: domain.QualitySourceAuto})
	if err != nil {
		return err
	}
	events := mergeArtifactEvents(qualityAnnotationsToArtifactEvents(annotations), 100_000)
	if !study.RecordStartTime.IsZero() {
		for i := range events {
			events[i].Onset += study.RecordStartTime.UnixMicro()
		}
	}
	if _, err := tx.ExecContext(ctx, "DELETE FROM study_events WHERE study_id=? AND source=?", studyID, domain.EventSourceFromQuality); err != nil {
		return err
	}
	return insertStudyEventsTx(ctx, tx, studyID, events)
}

func qualityAnnotationsToArtifactEvents(annotations []domain.QualityAnnotation) []domain.Event {
	events := make([]domain.Event, 0, len(annotations))
	for _, annotation := range annotations {
		if annotation.StartTimeUS == 0 && annotation.EndTimeUS == 0 {
			continue
		}
		duration := annotation.EndTimeUS - annotation.StartTimeUS
		if duration <= 0 {
			continue
		}
		channelID := uint16(0xFFFF)
		if annotation.ChannelID != nil {
			channelID = *annotation.ChannelID
		}
		attrs := map[string]string{
			"quality_type":      annotation.Type,
			"quality_severity":  annotation.Severity,
			"algorithm":         annotation.Algorithm,
			"algorithm_version": annotation.AlgorithmVersion,
			"start_index":       strconv.FormatUint(annotation.StartIndex, 10),
			"end_index":         strconv.FormatUint(annotation.EndIndex, 10),
		}
		if annotation.ID > 0 {
			attrs["quality_annotation_id"] = strconv.FormatInt(annotation.ID, 10)
		}
		events = append(events, domain.Event{
			EventID:     fmt.Sprintf("quality:%s:%s:%d:%d:%d", annotation.Algorithm, annotation.Type, channelID, annotation.StartIndex, annotation.EndIndex),
			Type:        domain.EventTypeArtifact,
			Onset:       annotation.StartTimeUS,
			Duration:    duration,
			ChannelID:   channelID,
			Code:        annotation.Type,
			Description: annotation.Severity,
			Source:      domain.EventSourceFromQuality,
			Confidence:  annotation.Confidence,
			Attributes:  attrs,
		})
	}
	return events
}

func mergeArtifactEvents(events []domain.Event, maxGapUS int64) []domain.Event {
	if len(events) < 2 {
		return events
	}
	sort.Slice(events, func(i, j int) bool {
		for _, key := range []string{"algorithm", "algorithm_version"} {
			if a, b := events[i].Attributes[key], events[j].Attributes[key]; a != b {
				return a < b
			}
		}
		if events[i].ChannelID == events[j].ChannelID {
			if events[i].Code == events[j].Code {
				return events[i].Onset < events[j].Onset
			}
			return events[i].Code < events[j].Code
		}
		return events[i].ChannelID < events[j].ChannelID
	})
	out := make([]domain.Event, 0, len(events))
	for _, event := range events {
		if len(out) == 0 {
			out = append(out, event)
			continue
		}
		last := &out[len(out)-1]
		if last.ChannelID == event.ChannelID && last.Code == event.Code && last.Source == event.Source && last.Attributes["algorithm"] == event.Attributes["algorithm"] && last.Attributes["algorithm_version"] == event.Attributes["algorithm_version"] && event.Onset <= last.EndUS()+maxGapUS {
			end := event.EndUS()
			if end > last.EndUS() {
				last.Duration = end - last.Onset
			}
			if event.Confidence > last.Confidence {
				last.Confidence = event.Confidence
			}
			last.Attributes["merged_count"] = strconv.Itoa(atoiDefault(last.Attributes["merged_count"], 1) + 1)
			continue
		}
		out = append(out, event)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Onset < out[j].Onset
	})
	return out
}

func atoiDefault(value string, fallback int) int {
	if value == "" {
		return fallback
	}
	n, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}
	return n
}
