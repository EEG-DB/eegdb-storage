// Package storage provides an embedded, transport-free API for EEGDB data.
//
// It opens the same local database directory and .edb format used by the
// EEGDB server, without starting a network listener.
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
type QueryEventsFilter = domain.QueryEventsFilter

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

func (s *Store) UpdateStudy(ctx context.Context, study *Study) error {
	return s.core.UpdateStudy(ctx, study)
}

func (s *Store) DeleteStudy(ctx context.Context, studyID string) error {
	return s.core.DeleteStudy(ctx, studyID)
}

func (s *Store) ListStudies(ctx context.Context) ([]string, error) {
	return s.core.ListStudies(ctx)
}

func (s *Store) AppendEvents(ctx context.Context, studyID string, events []Event) error {
	return s.core.Events().AppendEvents(ctx, studyID, events)
}

func (s *Store) QueryEvents(ctx context.Context, studyID string, filter QueryEventsFilter) ([]Event, error) {
	return s.core.Events().QueryEvents(ctx, studyID, filter)
}

func (s *Store) WriteContinuousBatch(ctx context.Context, studyID string, channelID uint16, startIndex uint64, batch SampleBatch) (int, error) {
	return s.core.WriteContinuousBatch(ctx, studyID, channelID, startIndex, batch)
}

func (s *Store) ReadInt16ByIndex(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]int16, error) {
	return s.core.QueryChannelByIndex(ctx, studyID, channelID, startIndex, endIndex)
}

func (s *Store) ReadFloat32ByIndex(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]float32, error) {
	return s.core.QueryChannelFloat32ByIndex(ctx, studyID, channelID, startIndex, endIndex)
}

func (s *Store) ReadInt24ByIndex(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]int32, error) {
	return s.core.QueryChannelInt24ByIndex(ctx, studyID, channelID, startIndex, endIndex)
}

func (s *Store) ReadFloat64ByIndex(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]float64, error) {
	return s.core.QueryChannelFloat64ByIndex(ctx, studyID, channelID, startIndex, endIndex)
}

func (s *Store) ReadInt64ByIndex(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]int64, error) {
	return s.core.QueryChannelInt64ByIndex(ctx, studyID, channelID, startIndex, endIndex)
}

func (s *Store) Flush(ctx context.Context, studyID string) error {
	return s.core.FlushMemTable(ctx, studyID)
}
