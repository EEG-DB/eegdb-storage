package db

import (
	"context"
	"sync"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
)

// One worker per database. A slow merge never blocks a flush notification.
// The periodic scan covers an overflowing queue and retries failed merges.
type compactQueue struct {
	ready  chan string
	queued sync.Map
}

func (q *compactQueue) offer(id string) {
	if q.ready == nil {
		return
	}
	if _, exists := q.queued.LoadOrStore(id, struct{}{}); exists {
		return
	}
	select {
	case q.ready <- id:
	default:
		q.queued.Delete(id)
	}
}

func needsL0Merge(refs []domain.SSTableRef, target int64) bool {
	var bytes int64
	count := 0
	for _, ref := range refs {
		if ref.Tombstone || ref.Level != 0 {
			continue
		}
		count++
		bytes += ref.DataSize
		if count >= 4 || (count >= 2 && target > 0 && bytes >= target) {
			return true
		}
	}
	return false
}

// Catch up one batch at a time, returning to the queue between batches.
// L1 promotion stays on the periodic schedule.
func (db *Database) drainL0(id string) error {
	m := db.maintenance
	lock := m.compactionLock(id)
	lock.Lock()
	defer lock.Unlock()
	m.operationMu.RLock()
	defer m.operationMu.RUnlock()
	ctx := context.Background()
	refs, _, err := m.store.SignalReadRefs(ctx, id)
	if err != nil || !needsL0Merge(refs, m.compactionTargetFileSize) {
		return err
	}
	if err = m.compactStudyAtLevel(ctx, id, 0); err != nil {
		return err
	}
	after, _, err := m.store.SignalReadRefs(ctx, id)
	if err == nil && activeFilesAtLevel(after, 0) < activeFilesAtLevel(refs, 0) && needsL0Merge(after, m.compactionTargetFileSize) {
		db.background.queue.offer(id)
	}
	return err
}
