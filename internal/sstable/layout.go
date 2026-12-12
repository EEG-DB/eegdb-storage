package sstable

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"math"
	"unsafe"

	"github.com/eegdb/eegdb-storage/internal/domain"
)

// FileHeader is the 64-byte SSTable file header
type FileHeader struct {
	Magic            [4]byte
	Version          uint8
	Flags            uint8
	Reserved1        uint16
	MinSampleIndex   uint64 // Minimum per-channel sample index across all blocks
	MaxSampleIndex   uint64 // Exclusive maximum per-channel sample index across all blocks
	NumChannels      uint16
	Reserved2        uint16
	NumBlocks        uint32
	NumEventBlocks   uint32
	WindowDurationMs uint32 // Nominal storage-window duration in milliseconds
	ChannelDirOffset uint64
	DataBlocksOffset uint64
	HeaderCRC32      uint32
	Reserved3        uint32
}

// Size returns the size of FileHeader in bytes
func (h *FileHeader) Size() int {
	return int(unsafe.Sizeof(*h))
}

// Validate checks magic and version
func (h *FileHeader) Validate() error {
	if string(h.Magic[:]) != domain.SSTableMagic {
		return fmt.Errorf("invalid magic: %s", string(h.Magic[:]))
	}
	if h.Version != domain.SSTableVersion {
		return fmt.Errorf("unsupported version: %d", h.Version)
	}
	return nil
}

// ComputeCRC calculates CRC32 of header excluding the CRC field itself
func (h *FileHeader) ComputeCRC() uint32 {
	// Create a copy with CRC field zeroed
	tmp := *h
	tmp.HeaderCRC32 = 0
	data := (*[unsafe.Sizeof(tmp)]byte)(unsafe.Pointer(&tmp))[:]
	return crc32.ChecksumIEEE(data)
}

// Serialize writes header to byte slice
func (h *FileHeader) Serialize() []byte {
	buf := make([]byte, h.Size())
	copy(buf[0:4], h.Magic[:])
	buf[4] = h.Version
	buf[5] = h.Flags
	binary.LittleEndian.PutUint16(buf[6:8], h.Reserved1)
	binary.LittleEndian.PutUint64(buf[8:16], h.MinSampleIndex)
	binary.LittleEndian.PutUint64(buf[16:24], h.MaxSampleIndex)
	binary.LittleEndian.PutUint16(buf[24:26], h.NumChannels)
	binary.LittleEndian.PutUint16(buf[26:28], h.Reserved2)
	binary.LittleEndian.PutUint32(buf[28:32], h.NumBlocks)
	binary.LittleEndian.PutUint32(buf[32:36], h.NumEventBlocks)
	binary.LittleEndian.PutUint32(buf[36:40], h.WindowDurationMs)
	binary.LittleEndian.PutUint64(buf[40:48], h.ChannelDirOffset)
	binary.LittleEndian.PutUint64(buf[48:56], h.DataBlocksOffset)
	binary.LittleEndian.PutUint32(buf[56:60], h.HeaderCRC32)
	binary.LittleEndian.PutUint32(buf[60:64], h.Reserved3)
	return buf
}

// Deserialize reads header from byte slice
func (h *FileHeader) Deserialize(data []byte) error {
	if len(data) < 64 {
		return fmt.Errorf("header data too short: %d bytes", len(data))
	}
	copy(h.Magic[:], data[0:4])
	h.Version = data[4]
	h.Flags = data[5]
	h.Reserved1 = binary.LittleEndian.Uint16(data[6:8])
	h.MinSampleIndex = binary.LittleEndian.Uint64(data[8:16])
	h.MaxSampleIndex = binary.LittleEndian.Uint64(data[16:24])
	h.NumChannels = binary.LittleEndian.Uint16(data[24:26])
	h.Reserved2 = binary.LittleEndian.Uint16(data[26:28])
	h.NumBlocks = binary.LittleEndian.Uint32(data[28:32])
	h.NumEventBlocks = binary.LittleEndian.Uint32(data[32:36])
	h.WindowDurationMs = binary.LittleEndian.Uint32(data[36:40])
	h.ChannelDirOffset = binary.LittleEndian.Uint64(data[40:48])
	h.DataBlocksOffset = binary.LittleEndian.Uint64(data[48:56])
	h.HeaderCRC32 = binary.LittleEndian.Uint32(data[56:60])
	h.Reserved3 = binary.LittleEndian.Uint32(data[60:64])
	return nil
}

// ChannelDirectoryEntrySize is 256 bytes per channel
const ChannelDirectoryEntrySize = 256

// SerializeChannelDef serializes a ChannelDef to 256 bytes
func SerializeChannelDef(ch domain.ChannelDef) []byte {
	buf := make([]byte, ChannelDirectoryEntrySize)
	copy(buf[0:16], padRight(ch.Label, 16))
	copy(buf[16:32], padRight(ch.Type, 16))
	copy(buf[32:40], padRight(ch.Unit, 8))
	binary.LittleEndian.PutUint16(buf[40:42], ch.ChannelID)
	buf[42] = ch.DataType
	buf[43] = ch.Reserved1
	binary.LittleEndian.PutUint16(buf[44:46], ch.Reserved2)
	// [46:48] is reserved for alignment.
	binary.LittleEndian.PutUint64(buf[48:56], math.Float64bits(ch.SampleRate))
	binary.LittleEndian.PutUint64(buf[56:64], math.Float64bits(ch.PhysicalMin))
	binary.LittleEndian.PutUint64(buf[64:72], math.Float64bits(ch.PhysicalMax))
	binary.LittleEndian.PutUint32(buf[72:76], uint32(ch.DigitalMin))
	binary.LittleEndian.PutUint32(buf[76:80], uint32(ch.DigitalMax))
	binary.LittleEndian.PutUint64(buf[80:88], math.Float64bits(ch.ScaleFactor))
	binary.LittleEndian.PutUint64(buf[88:96], math.Float64bits(ch.Offset))
	copy(buf[96:176], padRight(ch.Transducer, 80))
	copy(buf[176:256], padRight(ch.Prefilter, 80))
	return buf
}

// DeserializeChannelDef reads a ChannelDef from 256 bytes
func DeserializeChannelDef(data []byte) (domain.ChannelDef, error) {
	if len(data) < ChannelDirectoryEntrySize {
		return domain.ChannelDef{}, fmt.Errorf("channel def too short: %d bytes", len(data))
	}
	return domain.ChannelDef{
		Label:       trimNull(data[0:16]),
		Type:        trimNull(data[16:32]),
		Unit:        trimNull(data[32:40]),
		ChannelID:   binary.LittleEndian.Uint16(data[40:42]),
		DataType:    data[42],
		Reserved1:   data[43],
		Reserved2:   binary.LittleEndian.Uint16(data[44:46]),
		SampleRate:  math.Float64frombits(binary.LittleEndian.Uint64(data[48:56])),
		PhysicalMin: math.Float64frombits(binary.LittleEndian.Uint64(data[56:64])),
		PhysicalMax: math.Float64frombits(binary.LittleEndian.Uint64(data[64:72])),
		DigitalMin:  int32(binary.LittleEndian.Uint32(data[72:76])),
		DigitalMax:  int32(binary.LittleEndian.Uint32(data[76:80])),
		ScaleFactor: math.Float64frombits(binary.LittleEndian.Uint64(data[80:88])),
		Offset:      math.Float64frombits(binary.LittleEndian.Uint64(data[88:96])),
		Transducer:  trimNull(data[96:176]),
		Prefilter:   trimNull(data[176:256]),
	}, nil
}

// BlockHeader is 32 bytes
type BlockHeader struct {
	WindowStartOffsetUS int64  // Storage-window start relative to Study T0, in microseconds
	WindowDurationMs    uint32 // Nominal storage-window duration in milliseconds
	NumChunks           uint32
	ChunkBitmapBytes    uint16
	Reserved            uint16
	BlockDataSize       uint32
	BlockCRC32          uint32
	Reserved2           uint32
}

const BlockHeaderSize = 32

func (bh *BlockHeader) Serialize() []byte {
	buf := make([]byte, BlockHeaderSize)
	bh.serializeInto(buf)
	return buf
}

func (bh *BlockHeader) serializeInto(buf []byte) {
	binary.LittleEndian.PutUint64(buf[0:8], uint64(bh.WindowStartOffsetUS))
	binary.LittleEndian.PutUint32(buf[8:12], bh.WindowDurationMs)
	binary.LittleEndian.PutUint32(buf[12:16], bh.NumChunks)
	binary.LittleEndian.PutUint16(buf[16:18], bh.ChunkBitmapBytes)
	binary.LittleEndian.PutUint16(buf[18:20], bh.Reserved)
	binary.LittleEndian.PutUint32(buf[20:24], bh.BlockDataSize)
	binary.LittleEndian.PutUint32(buf[24:28], bh.BlockCRC32)
	binary.LittleEndian.PutUint32(buf[28:32], bh.Reserved2)
}

func (bh *BlockHeader) Deserialize(data []byte) error {
	if len(data) < BlockHeaderSize {
		return fmt.Errorf("block header too short: %d bytes", len(data))
	}
	bh.WindowStartOffsetUS = int64(binary.LittleEndian.Uint64(data[0:8]))
	bh.WindowDurationMs = binary.LittleEndian.Uint32(data[8:12])
	bh.NumChunks = binary.LittleEndian.Uint32(data[12:16])
	bh.ChunkBitmapBytes = binary.LittleEndian.Uint16(data[16:18])
	bh.Reserved = binary.LittleEndian.Uint16(data[18:20])
	bh.BlockDataSize = binary.LittleEndian.Uint32(data[20:24])
	bh.BlockCRC32 = binary.LittleEndian.Uint32(data[24:28])
	bh.Reserved2 = binary.LittleEndian.Uint32(data[28:32])
	return nil
}

// ChunkHeader is 24 bytes
type ChunkHeader struct {
	ChannelID                 uint16
	DataType                  uint8
	CompressAlgo              uint8
	NumSamples                uint32
	CompressedSize            uint32
	UncompressedSize          uint32
	SampleStartOffsetInWindow uint32 // Sample offset from this channel's window-base sample
	TimestampEncoding         uint16
	ChunkCRC16                uint16
}

const ChunkHeaderSize = 24

func (ch *ChunkHeader) Serialize() []byte {
	buf := make([]byte, ChunkHeaderSize)
	binary.LittleEndian.PutUint16(buf[0:2], ch.ChannelID)
	buf[2] = ch.DataType
	buf[3] = ch.CompressAlgo
	binary.LittleEndian.PutUint32(buf[4:8], ch.NumSamples)
	binary.LittleEndian.PutUint32(buf[8:12], ch.CompressedSize)
	binary.LittleEndian.PutUint32(buf[12:16], ch.UncompressedSize)
	binary.LittleEndian.PutUint32(buf[16:20], ch.SampleStartOffsetInWindow)
	binary.LittleEndian.PutUint16(buf[20:22], ch.TimestampEncoding)
	binary.LittleEndian.PutUint16(buf[22:24], ch.ChunkCRC16)
	return buf
}

func (ch *ChunkHeader) Deserialize(data []byte) error {
	if len(data) < ChunkHeaderSize {
		return fmt.Errorf("chunk header too short: %d bytes", len(data))
	}
	ch.ChannelID = binary.LittleEndian.Uint16(data[0:2])
	ch.DataType = data[2]
	ch.CompressAlgo = data[3]
	ch.NumSamples = binary.LittleEndian.Uint32(data[4:8])
	ch.CompressedSize = binary.LittleEndian.Uint32(data[8:12])
	ch.UncompressedSize = binary.LittleEndian.Uint32(data[12:16])
	ch.SampleStartOffsetInWindow = binary.LittleEndian.Uint32(data[16:20])
	ch.TimestampEncoding = binary.LittleEndian.Uint16(data[20:22])
	ch.ChunkCRC16 = binary.LittleEndian.Uint16(data[22:24])
	return nil
}

// BlockIndexEntry is 32 bytes
type BlockIndexEntry struct {
	MinSampleIndex uint64 // Minimum per-channel sample index in the physical block
	MaxSampleIndex uint64 // Exclusive maximum per-channel sample index in the physical block
	Offset         uint64
	Size           uint32
	Reserved       uint32 // Window ordinal or start milliseconds according to file index flags
}

const BlockIndexEntrySize = 32

func (bie *BlockIndexEntry) Serialize() []byte {
	buf := make([]byte, BlockIndexEntrySize)
	bie.serializeInto(buf)
	return buf
}

func (bie *BlockIndexEntry) serializeInto(buf []byte) {
	binary.LittleEndian.PutUint64(buf[0:8], bie.MinSampleIndex)
	binary.LittleEndian.PutUint64(buf[8:16], bie.MaxSampleIndex)
	binary.LittleEndian.PutUint64(buf[16:24], bie.Offset)
	binary.LittleEndian.PutUint32(buf[24:28], bie.Size)
	binary.LittleEndian.PutUint32(buf[28:32], bie.Reserved)
}

func (bie *BlockIndexEntry) Deserialize(data []byte) error {
	if len(data) < BlockIndexEntrySize {
		return fmt.Errorf("block index entry too short")
	}
	bie.MinSampleIndex = binary.LittleEndian.Uint64(data[0:8])
	bie.MaxSampleIndex = binary.LittleEndian.Uint64(data[8:16])
	bie.Offset = binary.LittleEndian.Uint64(data[16:24])
	bie.Size = binary.LittleEndian.Uint32(data[24:28])
	bie.Reserved = binary.LittleEndian.Uint32(data[28:32])
	return nil
}

// ChannelIndexEntry is 48 bytes
type ChannelIndexEntry struct {
	ChannelID      uint16
	Reserved       uint16
	FirstBlockIdx  uint32
	NumBlocks      uint32
	Reserved2      uint32
	TotalSamples   uint64
	DataSize       uint64
	MinSampleIndex uint64 // Minimum sample index for this channel
	MaxSampleIndex uint64 // Exclusive maximum sample index for this channel
}

const ChannelIndexEntrySize = 48

func (cie *ChannelIndexEntry) Serialize() []byte {
	buf := make([]byte, ChannelIndexEntrySize)
	cie.serializeInto(buf)
	return buf
}

func (cie *ChannelIndexEntry) serializeInto(buf []byte) {
	binary.LittleEndian.PutUint16(buf[0:2], cie.ChannelID)
	binary.LittleEndian.PutUint16(buf[2:4], cie.Reserved)
	binary.LittleEndian.PutUint32(buf[4:8], cie.FirstBlockIdx)
	binary.LittleEndian.PutUint32(buf[8:12], cie.NumBlocks)
	binary.LittleEndian.PutUint32(buf[12:16], cie.Reserved2)
	binary.LittleEndian.PutUint64(buf[16:24], cie.TotalSamples)
	binary.LittleEndian.PutUint64(buf[24:32], cie.DataSize)
	binary.LittleEndian.PutUint64(buf[32:40], cie.MinSampleIndex)
	binary.LittleEndian.PutUint64(buf[40:48], cie.MaxSampleIndex)
}

func (cie *ChannelIndexEntry) Deserialize(data []byte) error {
	if len(data) < ChannelIndexEntrySize {
		return fmt.Errorf("channel index entry too short")
	}
	cie.ChannelID = binary.LittleEndian.Uint16(data[0:2])
	cie.Reserved = binary.LittleEndian.Uint16(data[2:4])
	cie.FirstBlockIdx = binary.LittleEndian.Uint32(data[4:8])
	cie.NumBlocks = binary.LittleEndian.Uint32(data[8:12])
	cie.Reserved2 = binary.LittleEndian.Uint32(data[12:16])
	cie.TotalSamples = binary.LittleEndian.Uint64(data[16:24])
	cie.DataSize = binary.LittleEndian.Uint64(data[24:32])
	cie.MinSampleIndex = binary.LittleEndian.Uint64(data[32:40])
	cie.MaxSampleIndex = binary.LittleEndian.Uint64(data[40:48])
	return nil
}

// FileFooter is 32 bytes
type FileFooter struct {
	BlockIndexOffset   uint64
	ChannelIndexOffset uint64
	EventIndexOffset   uint64
	BloomFilterOffset  uint64
}

const FileFooterSize = 32

func (ff *FileFooter) Serialize() []byte {
	buf := make([]byte, FileFooterSize)
	binary.LittleEndian.PutUint64(buf[0:8], ff.BlockIndexOffset)
	binary.LittleEndian.PutUint64(buf[8:16], ff.ChannelIndexOffset)
	binary.LittleEndian.PutUint64(buf[16:24], ff.EventIndexOffset)
	binary.LittleEndian.PutUint64(buf[24:32], ff.BloomFilterOffset)
	return buf
}

func (ff *FileFooter) Deserialize(data []byte) error {
	if len(data) < FileFooterSize {
		return fmt.Errorf("footer too short")
	}
	ff.BlockIndexOffset = binary.LittleEndian.Uint64(data[0:8])
	ff.ChannelIndexOffset = binary.LittleEndian.Uint64(data[8:16])
	ff.EventIndexOffset = binary.LittleEndian.Uint64(data[16:24])
	ff.BloomFilterOffset = binary.LittleEndian.Uint64(data[24:32])
	return nil
}

// Helper functions

func padRight(s string, length int) []byte {
	buf := make([]byte, length)
	copy(buf, s)
	for i := len(s); i < length; i++ {
		buf[i] = ' '
	}
	return buf
}

func trimNull(data []byte) string {
	for i := len(data) - 1; i >= 0; i-- {
		if data[i] != 0 && data[i] != ' ' {
			return string(data[:i+1])
		}
	}
	return ""
}

// ComputeCRC32 computes CRC32 of data
func ComputeCRC32(data []byte) uint32 {
	return crc32.ChecksumIEEE(data)
}
