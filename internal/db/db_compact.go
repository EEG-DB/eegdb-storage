package db

import (
	"context"
	"time"
)

func (db *Database) startBackgroundCompaction(interval time.Duration) {
	db.background.compaction.wg.Add(1)
	db.logger.Info("background compaction started", "interval", interval)
	go func() {
		defer db.background.compaction.wg.Done()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		if ids, err := db.store.L0Candidates(context.Background()); err != nil {
			db.logger.Warn("list pending L0 studies", "err", err)
		} else {
			for _, id := range ids {
				db.background.queue.offer(id)
			}
		}

		for {
			select {
			case id := <-db.background.queue.ready:
				db.background.queue.queued.Delete(id)
				select {
				case <-db.background.compaction.stop:
					return
				default:
				}
				if err := db.drainL0(id); err != nil {
					db.logger.Warn("background L0 merge failed", "study_id", id, "err", err)
				}
			case <-ticker.C:
				if err := db.maintenance.RunCompactionAll(context.Background()); err != nil {
					db.logger.Warn("background compaction failed", "err", err)
				}
			case <-db.background.compaction.stop:
				db.logger.Info("background compaction stopped")
				return
			}
		}
	}()
}

func (db *Database) stopBackgroundCompaction() {
	db.background.compaction.stopAndWait()
}

// RunCompactionAll compacts SSTables (L0→L1, then L1→L2) for every study.
func (m *Maintenance) RunCompactionAll(ctx context.Context) error {
	studyIDs, err := m.store.List(ctx)
	if err != nil {
		return err
	}
	for _, studyID := range studyIDs {
		if err := m.CompactStudy(ctx, studyID); err != nil {
			m.logger.Warn("compact study failed", "study_id", studyID, "err", err)
		}
	}
	return nil
}
