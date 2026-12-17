package domain

import "github.com/EEG-DB/eegdb-codec/pkg/wire"

// Magic numbers
const (
	SSTableMagic   = "EEGS"
	SSTableVersion = 0x02
	SSTableFileExt = ".edb" // on-disk SSTable filename extension
)

const EEGDBVersion = "v1"

// DataType encodings
const (
	DataTypeADC_RAW_INT16 = 0x01
	DataTypeADC_RAW_INT24 = 0x02
	DataTypeFLOAT32       = 0x03
	DataTypeFLOAT64       = 0x04
	DataTypeINT64         = 0x05
	DataTypeEVENT         = 0xFF
)

// Compression algorithms
const (
	CompressNone             = uint8(wire.AlgoNone)
	CompressDeltaBitPack     = uint8(wire.AlgoDeltaBitPack)
	CompressDeltaOfDeltaS8b  = uint8(wire.AlgoDeltaOfDeltaS8b)
	CompressGorillaXOR       = uint8(wire.AlgoGorillaXOR)
	CompressRLE              = uint8(wire.AlgoRLE)
	CompressFrameBitPack     = uint8(wire.AlgoFrameBitPack)
	CompressLZ4              = uint8(wire.AlgoLZ4)
	CompressZstd             = uint8(wire.AlgoZstd)
	CompressFLAC             = uint8(wire.AlgoFLAC)
	CompressWavPack          = uint8(wire.AlgoWavPack)
	CompressMultiChannelFLAC = uint8(wire.AlgoMultiChannelFLAC)
	CompressDWTLossy         = uint8(wire.AlgoDWTLossy)
	CompressDCTLossy         = uint8(wire.AlgoDCTLossy)
	CompressPredictiveRice   = uint8(wire.AlgoPredictiveRice)
	CompressMultiChannelRice = uint8(wire.AlgoMultiChannelRice)
	CompressGraphRice        = uint8(wire.AlgoGraphRice)
	CompressUVQuantize       = uint8(wire.AlgoUVQuantize)
	CompressAdaptivePCM      = uint8(wire.AlgoAdaptivePCM)
	CompressLPCRice          = uint8(wire.AlgoLPCRice)
	CompressColumnar         = uint8(wire.AlgoColumnar)
	CompressSharedHuffman    = uint8(wire.AlgoSharedHuffman)
	CompressSharedHuffmanRef = uint8(wire.AlgoSharedHuffmanRef)
)

// Block duration defaults
const (
	DefaultWindowDurationMs               = 1000  // realtime flush: 1-second storage window
	DefaultImportWindowDurationMs         = 10000 // EDF import: max 10-second storage window
	DefaultSegmentDurationSec             = 1.0   // delta+bitpack window (seconds of signal per segment)
	DefaultCompactionTargetFileSize int64 = 256 * 1024 * 1024
	MaxChannels                           = 64
)

// Time precision: microseconds
const (
	TimePrecision = int64(1000) // 1ms = 1000us, but we store us
)
