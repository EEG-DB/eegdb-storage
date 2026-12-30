package db

import (
	"time"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/audit"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/meta"
)

// Options configures the database.
type Options struct {
	Catalog                           *meta.Catalog // optional shared identity registry, owned by the caller
	DataDir                           string
	DatabaseID                        string              // logical database identifier for audit and metrics
	MemTableSize                      int64               // max memtable size in bytes
	MemTableCount                     int                 // mutable plus immutable MemTables per study
	MaxBlockDurationSec               float64             // physical block cap in seconds
	FlushInterval                     time.Duration       // automatic flush interval (0 = disabled)
	GCInterval                        time.Duration       // background physical GC interval (0 = disabled)
	GCGracePeriod                     time.Duration       // delay after tombstone before os.Remove
	RetentionDays                     int                 // delete studies older than this (0 = disabled)
	CompactionInterval                time.Duration       // background L0→L1 compaction (0 = disabled)
	FlushBlockCodec                   eegcodec.BlockCodec // memtable flush (default LZ4)
	CompactBlockCodec                 eegcodec.BlockCodec // L0→L1 compaction (default Zstd)
	CompactL2BlockCodec               eegcodec.BlockCodec // L1→L2 archival compaction (default smallest)
	CompactL2SharedHuffman            bool                // enable shared Huffman for lossless adaptive L2 archives
	CompactL2HuffmanFrameDurationSec  float64             // maximum Huffman decode span; 0 derives a cap from the inherited window
	CompactL2ModelTrainingDurationSec float64             // per-output-file training prefix, max 60s / 32768 samples per channel
	CompactL2Columnar                 bool                // enable measured discrete/shuffle archive trials (default false)
	CompactL2ColumnarBitPlanes        bool                // also try bit-plane shuffle (requires Columnar)
	CompactL2ColumnarFrameDurationSec float64             // shuffle decode span; defaults to 1s, capped at 2048 samples
	CompactL2WindowDurationMs         uint32              // optional L2 cap override (0 uses the live database cap)
	CompactionTargetFileSize          int64               // split compacted SSTables near this size
	ColdOffloadLevel                  int                 // offload SSTables at this level+ (0 = disabled)
	ColdStorage                       ColdStorageOptions
	AuditLogger                       *audit.Logger
}

// DefaultOptions returns sensible defaults.
func DefaultOptions() Options {
	return Options{
		DataDir:                           "./data",
		MemTableSize:                      64 * 1024 * 1024,
		MemTableCount:                     2,
		MaxBlockDurationSec:               domain.DefaultMaxBlockDurationSec,
		FlushInterval:                     5 * time.Minute,
		GCInterval:                        time.Hour,
		GCGracePeriod:                     24 * time.Hour,
		FlushBlockCodec:                   eegcodec.BlockCodecLZ4,
		CompactBlockCodec:                 eegcodec.BlockCodecZstd,
		CompactL2BlockCodec:               eegcodec.BlockCodecSmallest,
		CompactL2WindowDurationMs:         0,
		CompactL2SharedHuffman:            false,
		CompactL2HuffmanFrameDurationSec:  0,
		CompactL2ModelTrainingDurationSec: 16,
		CompactionTargetFileSize:          domain.DefaultCompactionTargetFileSize,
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
	if opts.MaxBlockDurationSec == 0 {
		opts.MaxBlockDurationSec = def.MaxBlockDurationSec
	}
	if opts.CompactionTargetFileSize == 0 {
		opts.CompactionTargetFileSize = def.CompactionTargetFileSize
	}
}
