package db

import (
	"context"
	"fmt"

	"github.com/eegdb/eegdb-storage/internal/coldstorage"
)

// ColdStorageOptions configures optional cold tier offload.
type ColdStorageOptions struct {
	Enabled      bool
	Provider     string // local | s3
	LocalDir     string
	OffloadLevel int
	S3           coldstorage.S3Config
}

func (db *Database) initColdStorage(opts ColdStorageOptions) error {
	if !opts.Enabled {
		return nil
	}
	if opts.OffloadLevel <= 0 {
		opts.OffloadLevel = 2
	}
	db.opts.ColdOffloadLevel = opts.OffloadLevel
	store, err := coldstorage.OpenBackend(context.Background(), opts.Provider, opts.LocalDir, opts.S3)
	if err != nil {
		return err
	}
	db.coldStore = store
	db.logger.Info("cold storage enabled", "provider", opts.Provider, "offload_level", opts.OffloadLevel)
	return nil
}

func (db *Database) writeInt16Direct(studyID string, channelID uint16, startIndex uint64, values []int16) error {
	if len(values) == 0 {
		return nil
	}
	indices := make([]uint64, len(values))
	for i := range indices {
		indices[i] = startIndex + uint64(i)
	}
	if _, err := db.memtables.WriteBatch(studyID, channelID, indices, values); err != nil {
		return fmt.Errorf("ringbuf write: %w", err)
	}
	return nil
}
