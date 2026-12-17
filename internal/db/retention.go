package db

import (
	"context"
	"time"

	"github.com/EEG-DB/eegdb-storage/internal/audit"
)

// RunRetentionPolicy deletes studies older than RetentionDays.
func (m *Maintenance) RunRetentionPolicy(ctx context.Context) error {
	if m.retentionDays <= 0 {
		return nil
	}
	cutoff := time.Now().UTC().AddDate(0, 0, -m.retentionDays)
	expired, err := m.store.ListStudiesBefore(ctx, cutoff)
	if err != nil {
		return err
	}
	for _, studyID := range expired {
		if err := m.deleteStudy(ctx, studyID); err != nil {
			m.logger.Warn("retention delete failed", "study_id", studyID, "err", err)
			continue
		}
		m.audit(audit.Event{Action: audit.ActionRetentionDelete, StudyID: studyID})
	}
	return nil
}
