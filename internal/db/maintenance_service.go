package db

import (
	"context"
	"log/slog"
	"sync"
	"time"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/audit"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/engine"
	"github.com/EEG-DB/eegdb-storage/internal/meta"
	"github.com/EEG-DB/eegdb-storage/internal/sstable"
)

// Maintenance owns administrative operations that inspect or rewrite database
// storage. Keeping it separate prevents routine data access from depending on
// destructive or process-level capabilities.
type Maintenance struct {
	freezeMu                          *sync.Mutex
	dataDir                           string
	store                             *meta.Store
	memtables                         *engine.MemTableManager
	sstableFiles                      sstable.FileStore
	logger                            *slog.Logger
	operationMu                       *sync.RWMutex
	sstableReadMu                     *sync.RWMutex
	readers                           *readerCache
	compactionMu                      sync.Mutex
	studyCompactionLocks              map[string]*sync.Mutex
	gcGracePeriod                     time.Duration
	retentionDays                     int
	compactBlockCodec                 eegcodec.BlockCodec
	compactL2BlockCodec               eegcodec.BlockCodec
	compactL2SharedHuffman            bool
	compactL2HuffmanFrameDurationSec  float64
	compactL2ModelTrainingDurationSec float64
	compactL2Columnar                 bool
	compactL2ColumnarBitPlanes        bool
	compactL2ColumnarFrameDurationSec float64
	compactL2WindowDurationMs         uint32
	compactionTargetFileSize          int64
	segmentDurationSec                float64
	flushMemTable                     func(context.Context, string) error
	deleteStudy                       func(context.Context, string) error
	maybeOffload                      func(context.Context, string, *domain.SSTableRef) error
	deleteOffloaded                   func(context.Context, string) error
	ensureSSTableLocal                func(context.Context, domain.SSTableRef) (string, error)
	audit                             func(audit.Event)
}

// Maintenance returns the administrative service associated with this Database.
func (db *Database) Maintenance() *Maintenance {
	return db.maintenance
}
