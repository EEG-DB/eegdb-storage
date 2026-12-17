package db

import (
	"context"

	"github.com/EEG-DB/eegdb-storage/internal/audit"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/engine"
	"github.com/EEG-DB/eegdb-storage/internal/meta"
)

// Runtime exposes process-facing database capabilities without adding
// operational concerns to the storage facade.
type Runtime struct {
	databaseID string
	dataDir    string
	store      *meta.Store
	memtables  *engine.MemTableManager
	auditLog   *audit.Logger
}

// Runtime returns the operational view associated with this database.
func (db *Database) Runtime() *Runtime {
	return db.runtime
}

// Audit records a caller-facing operation. Protocol and command adapters own
// these records so one user request produces exactly one audit event.
func (r *Runtime) Audit(event audit.Event) {
	enriched := make(map[string]interface{}, len(event.Detail)+1)
	for key, value := range event.Detail {
		enriched[key] = value
	}
	if _, ok := enriched["database_id"]; !ok {
		enriched["database_id"] = r.databaseID
	}
	event.Detail = enriched
	r.auditLog.Log(event)
}

// DataDir returns the database data directory.
func (r *Runtime) DataDir() string {
	return r.dataDir
}

// Stats returns database statistics.
func (r *Runtime) Stats(ctx context.Context) (domain.RuntimeStats, error) {
	studies, err := r.store.Count(ctx)
	if err != nil {
		return domain.RuntimeStats{}, err
	}
	indexStats, err := r.store.IndexStats(ctx)
	if err != nil {
		return domain.RuntimeStats{}, err
	}
	storageStats, err := r.StorageStats(ctx)
	if err != nil {
		return domain.RuntimeStats{}, err
	}
	return domain.RuntimeStats{
		Studies: studies, IndexStats: indexStats, StorageStats: storageStats, DataDir: r.dataDir,
	}, nil
}

// StorageStats returns lightweight SSTable reference statistics from metadata.
func (r *Runtime) StorageStats(ctx context.Context) (domain.StorageStats, error) {
	stats, err := r.store.SSTableStats(ctx)
	if err != nil {
		return domain.StorageStats{}, err
	}
	return domain.StorageStats{
		ReferencedSSTables: stats.Referenced,
		TombstonedSSTables: stats.Tombstoned,
		RemoteOnlySSTables: stats.RemoteOnly,
		ReferencedBytes:    stats.ActiveBytes,
	}, nil
}

// MemTableStats returns memtable statistics for all studies.
func (r *Runtime) MemTableStats() domain.MemTableStats {
	studyIDs := r.memtables.GetAllStudyIDs()
	sizes := make(map[string]int64)
	records := make(map[string]int64)
	for _, id := range studyIDs {
		sizes[id] = r.memtables.GetMemTableSize(id)
		records[id] = r.memtables.GetMemTableRecordCount(id)
	}
	return domain.MemTableStats{StudyCount: len(studyIDs), Sizes: sizes, Records: records}
}
