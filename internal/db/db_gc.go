package db

import (
	"context"
	"fmt"
	"time"

	"github.com/EEG-DB/eegdb-storage/internal/sstable"
)

func (db *Database) startBackgroundGC(interval time.Duration) {
	db.background.gc.wg.Add(1)
	db.logger.Info("background storage GC started", "interval", interval, "grace", db.opts.GCGracePeriod)
	go func() {
		defer db.background.gc.wg.Done()
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for {
			select {
			case <-ticker.C:
				if err := db.maintenance.RunStorageGC(context.Background()); err != nil {
					db.logger.Warn("storage GC failed", "err", err)
				}
				if err := db.maintenance.RunRetentionPolicy(context.Background()); err != nil {
					db.logger.Warn("retention policy failed", "err", err)
				}
			case <-db.background.gc.stop:
				db.logger.Info("background storage GC stopped")
				return
			}
		}
	}()
}

func (db *Database) stopBackgroundGC() {
	db.background.gc.stopAndWait()
}

// RunStorageGC removes tombstoned SSTable files whose grace period has elapsed.
func (m *Maintenance) RunStorageGC(ctx context.Context) error {
	if m.operationMu != nil {
		m.operationMu.Lock()
		defer m.operationMu.Unlock()
	}
	if m.sstableReadMu != nil {
		m.sstableReadMu.Lock()
		defer m.sstableReadMu.Unlock()
	}
	if m.freezeMu != nil && m.freezeMu.TryLock() {
		err := collectArchives(ctx, m.store, m.dataDir)
		m.freezeMu.Unlock()
		if err != nil {
			return err
		}
	}
	cutoff := time.Now().UTC().Add(-m.gcGracePeriod)
	paths, err := m.store.ListPendingGCBefore(ctx, cutoff)
	if err != nil {
		return err
	}
	for _, path := range paths {
		m.readers.evict(path)
		state, err := m.sstableFiles.State(path)
		if err != nil {
			m.logger.Warn("check sstable tombstone failed", "path", path, "err", err)
			continue
		}
		if state == sstable.FileMissing {
			if err := m.store.DequeueGC(ctx, path); err != nil {
				return fmt.Errorf("dequeue missing gc %s: %w", path, err)
			}
			continue
		}
		if state == sstable.FileActive {
			retired, err := m.store.IsSSTableRetired(ctx, path)
			if err != nil {
				return err
			}
			if !retired {
				m.logger.Warn("skip gc for active sstable", "path", path)
				continue
			}
			if err := m.sstableFiles.Retire(path); err != nil {
				m.logger.Warn("mark pending gc sstable tombstone failed", "path", path, "err", err)
				continue
			}
		}
		if err := m.sstableFiles.Remove(path); err != nil {
			m.logger.Warn("remove sstable failed", "path", path, "err", err)
			continue
		}
		if err := m.store.DequeueGC(ctx, path); err != nil {
			return fmt.Errorf("dequeue gc %s: %w", path, err)
		}
		m.logger.Debug("sstable physically removed", "path", path)
	}
	return m.store.FinalizeStudyDeletions(ctx)
}
