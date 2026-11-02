// Package storage provides an embedded, transport-free API for EEGDB data.
//
// This first migration stage delegates to EEGDB's existing storage core so
// existing data directories and .edb files remain compatible. The core will
// move into this module in later stages without changing this public API.
package storage

import (
	"context"

	"github.com/eegdb/eegdb-storage/pkg/db"
	"github.com/eegdb/eegdb-storage/pkg/domain"
)

type Study = domain.Study
type Channel = domain.ChannelDef
type Event = domain.Event
type SampleBatch = domain.SampleBatch

// Store owns one local EEGDB data directory. Close releases all resources.
type Store struct {
	core *db.Database
}

// Open opens or creates a local database directory without starting a server.
func Open(path string) (*Store, error) {
	opts := db.DefaultOptions()
	opts.DataDir = path
	core, err := db.Open(opts)
	if err != nil {
		return nil, err
	}
	return &Store{core: core}, nil
}

func (s *Store) Close() error { return s.core.Close() }

func (s *Store) CreateStudy(ctx context.Context, study *Study) error {
	return s.core.CreateStudy(ctx, study)
}

func (s *Store) GetStudy(ctx context.Context, studyID string) (*Study, error) {
	return s.core.GetStudy(ctx, studyID)
}

func (s *Store) WriteContinuousBatch(ctx context.Context, studyID string, channelID uint16, startIndex uint64, batch SampleBatch) (int, error) {
	return s.core.WriteContinuousBatch(ctx, studyID, channelID, startIndex, batch)
}

func (s *Store) ReadInt16ByIndex(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]int16, error) {
	return s.core.QueryChannelByIndex(ctx, studyID, channelID, startIndex, endIndex)
}

func (s *Store) Flush(ctx context.Context, studyID string) error {
	return s.core.FlushMemTable(ctx, studyID)
}
