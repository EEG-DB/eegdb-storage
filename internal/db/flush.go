package db

import (
	"context"
	"fmt"

	"github.com/eegdb/eegdb-storage/internal/logging"
)

// FlushMemTable flushes a study's memtable to SSTable.
func (db *Database) FlushMemTable(ctx context.Context, studyID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	defer logging.StartTimer(db.logger, "flush_memtable", "study_id", studyID)()

	if db.ringbuf != nil {
		if err := db.ringbuf.Flush(studyID); err != nil {
			return fmt.Errorf("ringbuf flush: %w", err)
		}
	}

	db.logger.Info("flushing memtable", "study_id", studyID)
	manifest, err := db.store.GetSignalManifest(ctx, studyID)
	if err != nil {
		return err
	}
	// Flush 先生成不可变 SSTable，再通过回调原子发布元数据引用；发布成功后
	// MemTable/WAL 才能被安全清理，避免 catalog 指向半成品文件。
	path, err := db.memtables.Flush(studyID, manifest.Channels, func(studyID string, path string, maxWriteSequence uint64) error {
		return db.onMemTableFlushed(studyID, path, maxWriteSequence)
	})
	if err != nil {
		db.logger.Error("flush memtable failed", "study_id", studyID, "err", err)
		return fmt.Errorf("flush memtable: %w", err)
	}
	if path != "" {
		db.logger.Info("memtable flushed", "study_id", studyID, "path", path)
	} else {
		db.logger.Debug("memtable flush skipped (empty)", "study_id", studyID)
	}
	return nil
}
