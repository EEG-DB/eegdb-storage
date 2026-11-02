package db

import (
	"time"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb-storage/pkg/audit"
	"github.com/eegdb/eegdb-storage/pkg/domain"
)

// Options configures the database.
type Options struct {
	DataDir                  string
	DatabaseID               string              // logical database identifier for audit and metrics
	MemTableSize             int64               // max memtable size in bytes
	MemTableCount            int                 // mutable plus immutable MemTables per study
	WindowDurationMs         uint32              // realtime storage-window duration/cap in milliseconds
	ImportWindowDurationMs   uint32              // EDF import storage-window duration/cap in milliseconds
	ImportAutoWindowDuration bool                // choose 10/30/60-second EDF windows from file characteristics
	FlushInterval            time.Duration       // automatic flush interval (0 = disabled)
	SkipFlushOnClose         bool                // test hook: leave WAL data for recovery on next open
	GCInterval               time.Duration       // background physical GC interval (0 = disabled)
	GCGracePeriod            time.Duration       // delay after tombstone before os.Remove
	RetentionDays            int                 // delete studies older than this (0 = disabled)
	CompactionInterval       time.Duration       // background L0→L1 compaction (0 = disabled)
	FlushBlockCodec          eegcodec.BlockCodec // memtable flush (default LZ4)
	ImportBlockCodec         eegcodec.BlockCodec // EDF import (default balanced)
	ImportLossyCodec         eegcodec.LossyCodec // EDF/TCP import lossy (none|dwt|dct|uv*)
	ImportLossyParams        eegcodec.LossyParams
	CompactBlockCodec        eegcodec.BlockCodec // L0→L1 compaction (default Zstd)
	CompactL2BlockCodec      eegcodec.BlockCodec // L1→L2 archival compaction (default smallest)
	CompactionTargetFileSize int64               // split compacted SSTables near this size
	SegmentDurationSec       float64             // delta+bitpack window in seconds (default 1s)
	RingBufferWindowMs       int                 // multi-channel align window (0 = disabled)
	ColdOffloadLevel         int                 // offload SSTables at this level+ (0 = disabled)
	ColdStorage              ColdStorageOptions
	AuthEnabled              bool
	AuthTokenTTL             time.Duration
	AuditLogger              *audit.Logger
}

// DefaultOptions returns sensible defaults.
func DefaultOptions() Options {
	return Options{
		DataDir:                  "./data",
		MemTableSize:             64 * 1024 * 1024,
		MemTableCount:            2,
		WindowDurationMs:         domain.DefaultWindowDurationMs,
		ImportWindowDurationMs:   domain.DefaultImportWindowDurationMs,
		ImportAutoWindowDuration: true,
		FlushInterval:            5 * time.Minute,
		GCInterval:               time.Hour,
		GCGracePeriod:            24 * time.Hour,
		FlushBlockCodec:          eegcodec.BlockCodecLZ4,
		ImportBlockCodec:         eegcodec.BlockCodecBalanced,
		ImportLossyCodec:         eegcodec.LossyCodecNone,
		ImportLossyParams:        eegcodec.DefaultLossyParams(),
		CompactBlockCodec:        eegcodec.BlockCodecZstd,
		CompactL2BlockCodec:      eegcodec.BlockCodecSmallest,
		CompactionTargetFileSize: domain.DefaultCompactionTargetFileSize,
		SegmentDurationSec:       domain.DefaultSegmentDurationSec,
		AuthTokenTTL:             15 * time.Minute,
	}
}

func applyOptionsDefaults(opts *Options) {
	def := DefaultOptions()
	if opts.DataDir == "" {
		opts.DataDir = def.DataDir
	}
	if opts.DatabaseID == "" {
		opts.DatabaseID = "default"
	}
	if opts.MemTableSize == 0 {
		opts.MemTableSize = def.MemTableSize
	}
	if opts.MemTableCount == 0 {
		opts.MemTableCount = def.MemTableCount
	}
	if opts.WindowDurationMs == 0 {
		opts.WindowDurationMs = def.WindowDurationMs
	}
	if opts.ImportWindowDurationMs == 0 {
		opts.ImportWindowDurationMs = def.ImportWindowDurationMs
	}
	if opts.CompactionTargetFileSize == 0 {
		opts.CompactionTargetFileSize = def.CompactionTargetFileSize
	}
	if opts.SegmentDurationSec <= 0 {
		opts.SegmentDurationSec = def.SegmentDurationSec
	}
	if opts.AuthTokenTTL <= 0 {
		opts.AuthTokenTTL = def.AuthTokenTTL
	}
}
