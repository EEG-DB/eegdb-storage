package db

import (
	"github.com/EEG-DB/eegdb-storage/internal/coldstorage"
)

// ColdStorageOptions configures optional cold tier offload.
type ColdStorageOptions struct {
	Enabled      bool
	Provider     string // local
	LocalDir     string
	OffloadLevel int
}

func (db *Database) initColdStorage(opts ColdStorageOptions) error {
	if !opts.Enabled {
		return nil
	}
	if opts.OffloadLevel <= 0 {
		opts.OffloadLevel = 2
	}
	db.opts.ColdOffloadLevel = opts.OffloadLevel
	store, err := coldstorage.OpenBackend(opts.Provider, opts.LocalDir)
	if err != nil {
		return err
	}
	db.coldStore = store
	db.logger.Info("cold storage enabled", "provider", opts.Provider, "offload_level", opts.OffloadLevel)
	return nil
}
