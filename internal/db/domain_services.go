package db

import (
	"context"
	"log/slog"
	"sync"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/engine"
	"github.com/EEG-DB/eegdb-storage/internal/ingest"
	"github.com/EEG-DB/eegdb-storage/internal/meta"
	"github.com/EEG-DB/eegdb-storage/internal/sstable"
	"github.com/EEG-DB/eegdb-storage/internal/storage"
)

// Events owns event persistence and derived trial queries.
type Events struct {
	transferTokens *sync.Map
	store          *meta.Store
	operationMu    *sync.RWMutex
}

// Events returns the event service associated with this Database.
func (db *Database) Events() *Events {
	return db.events
}

// Quality owns quality annotations, scoring, and detector execution.
type Quality struct {
	store          *meta.Store
	operationMu    *sync.RWMutex
	transferTokens *sync.Map
	querySpans     func(context.Context, string, uint16, uint64, uint64) ([]domain.SampleSpan[int16], error)
}

// Quality returns the quality service associated with this Database.
func (db *Database) Quality() *Quality {
	return db.quality
}

// Imports owns file ingestion and resumable import jobs.
type Imports struct {
	transferTokens *sync.Map
	dataDir        string
	store          *meta.Store
	memtables      *engine.MemTableManager
	importer       *ingest.EDFImporter
	sstableFiles   sstable.FileStore
	logger         *slog.Logger
	operationMu    *sync.RWMutex
	jobMu          sync.Mutex
	createStudy    func(context.Context, *storage.StudyRecord) error
	deleteStudy    func(context.Context, string) error
}

// Imports returns the ingestion service associated with this Database.
func (db *Database) Imports() *Imports {
	return db.imports
}
