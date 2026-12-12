package db

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb-storage/internal/coldstorage"
	"github.com/eegdb/eegdb-storage/internal/domain"
	"github.com/eegdb/eegdb-storage/internal/engine"
	"github.com/eegdb/eegdb-storage/internal/ingest"
	"github.com/eegdb/eegdb-storage/internal/logging"
	"github.com/eegdb/eegdb-storage/internal/meta"
	"github.com/eegdb/eegdb-storage/internal/sstable"
)

var dbLog = logging.L("db")

// Database is the top-level database handle.
//
// Database coordinates the metadata and signal-storage core. File imports, events,
// quality analysis, maintenance, and process operations are exposed through
// dedicated services.
type Database struct {
	dataDir      string
	opts         Options
	store        *meta.Store
	coldStore    coldstorage.Backend
	wal          *engine.WAL
	memtables    *engine.MemTableManager
	edfImporter  *ingest.EDFImporter
	sstableFiles sstable.FileStore
	logger       *slog.Logger
	opMu         sync.RWMutex
	// sstableReadMu prevents GC, deletion, or close from unlinking files used by readers.
	sstableReadMu    sync.RWMutex
	closeOnce        sync.Once
	closeErr         error
	skipFlushOnClose bool
	background       backgroundWorkers
	runtime          *Runtime
	maintenance      *Maintenance
	events           *Events
	quality          *Quality
	imports          *Imports
	signalReads      *signalReadEngine
}

// Open opens or creates a database at the given path.
//
// Call chain overview:
//   - create/open data directories
//   - open SQLite metadata store and indexes
//   - open WAL and MemTable manager for streaming writes
//   - create SSTable importer for file import paths
//   - recover WAL-backed hot data
//   - start optional flush, GC, and compaction loops
func Open(opts Options) (result *Database, err error) {
	defer logging.StartTimer(dbLog, "open", "data_dir", opts.DataDir)()

	applyOptionsDefaults(&opts)
	if opts.MemTableCount < 2 {
		return nil, fmt.Errorf("memtable count must be at least 2")
	}
	if opts.ImportSharedHuffman && (opts.ImportLossyCodec != eegcodec.LossyCodecNone || !eegcodec.IsAdaptiveBlockCodec(opts.ImportBlockCodec)) {
		return nil, fmt.Errorf("shared Huffman import requires lossless adaptive compression")
	}
	if err := os.MkdirAll(opts.DataDir, 0755); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}

	metaDir := filepath.Join(opts.DataDir, "meta")
	walDir := filepath.Join(opts.DataDir, "wal")
	sstableDir := filepath.Join(opts.DataDir, "sstables")

	for _, dir := range []string{metaDir, walDir, sstableDir} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return nil, fmt.Errorf("create subdir: %w", err)
		}
	}

	store, err := meta.NewStore(metaDir)
	if err != nil {
		return nil, fmt.Errorf("open meta store: %w", err)
	}

	wal, err := engine.NewWAL(walDir)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("open wal: %w", err), store.Close())
	}

	db := &Database{
		dataDir: opts.DataDir,
		opts:    opts,
		store:   store,
		wal:     wal,
		// Streaming flush settings are independent from file-import settings.
		memtables: engine.NewMemTableManager(
			wal,
			sstableDir,
			opts.MemTableSize,
			opts.WindowDurationMs,
			opts.FlushBlockCodec,
			eegcodec.LossyCodecNone,
			eegcodec.DefaultLossyParams(),
			opts.MemTableCount,
		).WithSegmentDuration(opts.SegmentDurationSec).WithAutoWindowDuration(opts.FlushAutoWindowDuration),
		edfImporter:  ingest.NewEDFImporter(sstableDir, opts.ImportWindowDurationMs, opts.ImportBlockCodec, opts.ImportLossyCodec, opts.ImportLossyParams).WithSegmentDuration(opts.SegmentDurationSec).WithAutoWindowDuration(opts.ImportAutoWindowDuration).WithSharedHuffman(opts.ImportSharedHuffman),
		logger:       dbLog,
		sstableFiles: sstable.FileStore{},
		background:   newBackgroundWorkers(),
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, db.closeResources(false))
		}
	}()
	db.signalReads = &signalReadEngine{
		sstableReadMu: &db.sstableReadMu,
		snapshotMemory: func(studyID string, channelID uint16) []domain.ColumnChunk {
			var chunks []domain.ColumnChunk
			for _, table := range db.memtables.GetMemTables(studyID) {
				chunks = append(chunks, table.SnapshotChannelChunks(channelID)...)
			}
			return chunks
		},
		loadSSTableRefs: func(ctx context.Context, studyID string) ([]domain.SSTableRef, bool, error) {
			manifest, loadErr := db.store.GetSignalManifest(ctx, studyID)
			if loadErr != nil {
				return nil, false, loadErr
			}
			mixedRates := false
			for i := 1; i < len(manifest.Channels); i++ {
				if manifest.Channels[i].SampleRate != manifest.Channels[0].SampleRate {
					mixedRates = true
					break
				}
			}
			return manifest.SSTableFiles, mixedRates, nil
		},
		openSSTableReader: func(ctx context.Context, ref domain.SSTableRef) (channelChunkReader, error) {
			return db.openSSTableReader(ctx, ref)
		},
	}
	db.runtime = &Runtime{
		databaseID: opts.DatabaseID,
		dataDir:    db.dataDir,
		store:      store,
		memtables:  db.memtables,
		auditLog:   opts.AuditLogger,
	}
	db.events = &Events{store: store, operationMu: &db.opMu}
	db.quality = &Quality{
		store:               store,
		operationMu:         &db.opMu,
		queryChannelByIndex: db.QueryChannelByIndex,
	}
	db.imports = &Imports{
		dataDir:      db.dataDir,
		store:        store,
		memtables:    db.memtables,
		importer:     db.edfImporter,
		sstableFiles: db.sstableFiles,
		logger:       db.logger,
		operationMu:  &db.opMu,
		createStudy:  db.createStudy,
		deleteStudy:  db.DeleteStudy,
	}
	db.maintenance = &Maintenance{
		dataDir:                           db.dataDir,
		store:                             store,
		memtables:                         db.memtables,
		sstableFiles:                      db.sstableFiles,
		logger:                            db.logger,
		operationMu:                       &db.opMu,
		sstableReadMu:                     &db.sstableReadMu,
		gcGracePeriod:                     opts.GCGracePeriod,
		retentionDays:                     opts.RetentionDays,
		compactBlockCodec:                 opts.CompactBlockCodec,
		compactL2BlockCodec:               opts.CompactL2BlockCodec,
		compactL2SharedHuffman:            opts.CompactL2SharedHuffman,
		compactL2HuffmanFrameDurationSec:  opts.CompactL2HuffmanFrameDurationSec,
		compactL2ModelTrainingDurationSec: opts.CompactL2ModelTrainingDurationSec,
		compactL2Columnar:                 opts.CompactL2Columnar,
		compactL2ColumnarBitPlanes:        opts.CompactL2ColumnarBitPlanes,
		compactL2ColumnarFrameDurationSec: opts.CompactL2ColumnarFrameDurationSec,

		compactL2WindowDurationMs: opts.CompactL2WindowDurationMs,
		compactionTargetFileSize:  opts.CompactionTargetFileSize,
		segmentDurationSec:        opts.SegmentDurationSec,
		flushMemTable:             db.FlushMemTable,
		deleteStudy:               db.DeleteStudy,
		maybeOffload:              db.maybeOffloadSSTable,
		deleteOffloaded: func(ctx context.Context, key string) error {
			if db.coldStore == nil || key == "" {
				return nil
			}
			return db.coldStore.Delete(ctx, key)
		},
		ensureSSTableLocal: db.ensureSSTableLocal,
		audit:              db.runtime.Audit,
	}

	if err := db.initColdStorage(opts.ColdStorage); err != nil {
		return nil, fmt.Errorf("cold storage: %w", err)
	}

	// When a MemTable flush writes a new SSTable file, Database must attach that file
	// to the study metadata; otherwise later reads cannot discover the chunk.
	db.memtables.SetFlushCallback(func(studyID string, path string, maxWriteSequence uint64) error {
		return db.onMemTableFlushed(studyID, path, maxWriteSequence)
	})

	// Recover WAL data for all existing studies
	if err := db.recoverAllStudies(); err != nil {
		return nil, fmt.Errorf("recover WAL: %w", err)
	}
	if err := db.resumeStudyDeletions(context.Background()); err != nil {
		dbLog.Warn("resume study deletions failed", "err", err)
	}

	// Start background flush if interval is set
	if opts.FlushInterval > 0 {
		db.memtables.StartBackgroundFlush(opts.FlushInterval)
	}

	if opts.GCInterval > 0 {
		db.startBackgroundGC(opts.GCInterval)
	}

	if opts.CompactionInterval > 0 {
		db.startBackgroundCompaction(opts.CompactionInterval)
	}

	db.logger.Info("database opened", "data_dir", opts.DataDir)
	db.logger.Debug("database config",
		"memtable_size", opts.MemTableSize,
		"memtable_count", opts.MemTableCount,
		"window_duration_ms", opts.WindowDurationMs,
		"flush_interval", opts.FlushInterval)
	return db, nil
}

// Close closes the database and returns every flush or resource-release error.
func (db *Database) Close() error {
	if db == nil {
		return nil
	}
	db.closeOnce.Do(func() {
		db.closeErr = db.closeResources(true)
	})
	return db.closeErr
}

func (db *Database) closeResources(flush bool) error {
	db.logger.Info("closing database")

	db.stopBackgroundGC()
	db.stopBackgroundCompaction()

	db.opMu.Lock()
	defer db.opMu.Unlock()
	db.sstableReadMu.Lock()
	defer db.sstableReadMu.Unlock()

	if db.memtables != nil {
		db.memtables.StopBackgroundFlush()
	}

	var errs []error
	if flush && !db.skipFlushOnClose && db.memtables != nil {
		db.logger.Info("flushing all memtables before close")
		studyIDs := db.memtables.GetAllStudyIDs()
		for _, studyID := range studyIDs {
			if err := db.FlushMemTable(context.Background(), studyID); err != nil {
				db.logger.Warn("flush on close failed", "study_id", studyID, "err", err)
				errs = append(errs, fmt.Errorf("flush study %s: %w", studyID, err))
			}
		}
	}

	if db.wal != nil {
		if err := db.wal.Close(); err != nil {
			db.logger.Warn("wal close error", "err", err)
			errs = append(errs, fmt.Errorf("close WAL: %w", err))
		}
	}
	if db.store != nil {
		if err := db.store.Close(); err != nil {
			db.logger.Warn("meta store close error", "err", err)
			errs = append(errs, fmt.Errorf("close metadata store: %w", err))
		}
	}
	db.logger.Info("database closed")
	return errors.Join(errs...)
}

// QueryChannel reads all samples for a channel from a study's SSTables and memtable
func (db *Database) QueryChannel(ctx context.Context, studyID string, channelID uint16) ([]int16, error) {
	db.logger.Debug("query channel", "study_id", studyID, "channel_id", channelID)
	manifest, err := db.store.GetSignalManifest(ctx, studyID)
	if err != nil {
		return nil, err
	}

	endIndex := manifest.EndIndex
	if endIndex == 0 {
		endIndex = ^uint64(0)
	}
	return db.QueryChannelByIndex(ctx, studyID, channelID, manifest.StartIndex, endIndex)
}

// QueryChannelByIndex reads samples for a channel within a sample index range [startIndex, endIndex).
func (db *Database) QueryChannelByIndex(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]int16, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return db.signalReads.queryMergedInt16(ctx, studyID, channelID, startIndex, endIndex)
}

// QueryChannelRange reads samples for a channel within a time range (in microseconds).
// Converts time to sample index using the channel's sample rate, then delegates to QueryChannelByIndex.
func (db *Database) QueryChannelRange(ctx context.Context, studyID string, channelID uint16, startTime, endTime int64) ([]int16, error) {
	db.logger.Debug("query channel range",
		"study_id", studyID,
		"channel_id", channelID,
		"start_time", startTime,
		"end_time", endTime)
	channel, err := db.store.GetChannelDefinition(ctx, studyID, channelID)
	if err != nil {
		return nil, err
	}

	// Convert time range to index range using sample rate
	sampleRate := channel.SampleRate
	if sampleRate <= 0 {
		sampleRate = 512
	}
	startIndex := uint64(float64(startTime) * sampleRate / 1e6)
	endIndex := uint64(float64(endTime) * sampleRate / 1e6)

	return db.QueryChannelByIndex(ctx, studyID, channelID, startIndex, endIndex)
}

// QueryChannelInt24 reads all int24 samples for a channel.
func (db *Database) QueryChannelInt24(ctx context.Context, studyID string, channelID uint16) ([]int32, error) {
	manifest, err := db.store.GetSignalManifest(ctx, studyID)
	if err != nil {
		return nil, err
	}
	endIndex := manifest.EndIndex
	if endIndex == 0 {
		endIndex = ^uint64(0)
	}
	return db.QueryChannelInt24ByIndex(ctx, studyID, channelID, manifest.StartIndex, endIndex)
}

// QueryChannelInt24ByIndex reads int24 samples in sample index range [startIndex, endIndex).
func (db *Database) QueryChannelInt24ByIndex(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]int32, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return db.signalReads.queryMergedInt24(ctx, studyID, channelID, startIndex, endIndex)
}

// QueryChannelInt24Range reads int24 samples in a time range (microseconds).
func (db *Database) QueryChannelInt24Range(ctx context.Context, studyID string, channelID uint16, startTime, endTime int64) ([]int32, error) {
	channel, err := db.store.GetChannelDefinition(ctx, studyID, channelID)
	if err != nil {
		return nil, err
	}
	sampleRate := channel.SampleRate
	if sampleRate <= 0 {
		sampleRate = 512
	}
	startIndex := uint64(float64(startTime) * sampleRate / 1e6)
	endIndex := uint64(float64(endTime) * sampleRate / 1e6)
	return db.QueryChannelInt24ByIndex(ctx, studyID, channelID, startIndex, endIndex)
}
