package db

import (
	"context"
	"fmt"
	"time"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/sstable"
)

// recoverAllStudies recovers WAL data for all existing studies.
func (db *Database) recoverAllStudies() error {
	studies, err := db.store.ListRecoveryStudies(context.Background())
	if err != nil {
		return err
	}
	if len(studies) == 0 {
		return nil
	}
	dbLog.Info("recovering WAL", "study_count", len(studies))
	for _, study := range studies {
		if err := db.wal.EnsureCheckpoint(study.StudyID, study.MaxWriteSequence); err != nil {
			return fmt.Errorf("restore checkpoint for study %s: %w", study.StudyID, err)
		}
		if len(study.Channels) > 0 {
			db.memtables.SetStudyChannels(study.StudyID, study.Channels)
		}
		if err := db.memtables.Recover(study.StudyID, study.Channels); err != nil {
			return fmt.Errorf("recover study %s: %w", study.StudyID, err)
		}
	}
	return nil
}

// onMemTableFlushed records the SSTable created by a memtable flush.
func (db *Database) onMemTableFlushed(studyID string, path string, maxWriteSequence uint64) error {
	ctx := context.Background()
	ref := domain.SSTableRef{FilePath: path, Level: 0, MaxWriteSequence: maxWriteSequence, CreatedAt: time.Now().UTC()}
	header, err := sstable.ReadHeader(path)
	if err != nil {
		return fmt.Errorf("read flushed SSTable metadata: %w", err)
	}
	ref.IndexRange = domain.IndexRange{Start: header.MinSampleIndex, End: header.MaxSampleIndex}
	ref.NumBlocks = int(header.NumBlocks)
	if size, err := db.sstableFiles.Size(path); err == nil {
		ref.DataSize = size
	}

	if err := db.store.PublishSSTable(ctx, studyID, ref, ref.IndexRange.End, int64(ref.IndexRange.End)); err != nil {
		dbLog.Error("flush callback: update study failed", "study_id", studyID, "err", err)
		return err
	}
	db.background.queue.offer(studyID)
	dbLog.Info("flush callback: updated study", "study_id", studyID, "sstable_path", path)
	return nil
}
