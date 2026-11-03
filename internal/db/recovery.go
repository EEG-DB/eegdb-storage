package db

import (
	"context"
	"fmt"
	"time"

	"github.com/eegdb/eegdb-storage/internal/domain"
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
		if len(study.Channels) > 0 {
			db.memtables.SetStudyChannels(study.StudyID, study.Channels)
			if db.ringbuf != nil {
				ids := make([]uint16, 0, len(study.Channels))
				for _, ch := range study.Channels {
					if ch.DataType == domain.DataTypeADC_RAW_INT16 {
						ids = append(ids, ch.ChannelID)
					}
				}
				db.ringbuf.RegisterStudy(study.StudyID, ids)
			}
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
	if reader, err := db.sstableFiles.Open(path); err == nil {
		header := reader.Header()
		ref.IndexRange = domain.IndexRange{Start: header.MinSampleIndex, End: header.MaxSampleIndex}
		ref.NumBlocks = reader.BlockCount()
		reader.Close()
	}
	if size, err := db.sstableFiles.Size(path); err == nil {
		ref.DataSize = size
	}

	if err := db.store.PublishSSTable(ctx, studyID, ref, ref.IndexRange.End, int64(ref.IndexRange.End)); err != nil {
		dbLog.Error("flush callback: update study failed", "study_id", studyID, "err", err)
		return err
	}
	dbLog.Info("flush callback: updated study", "study_id", studyID, "sstable_path", path)
	return nil
}
