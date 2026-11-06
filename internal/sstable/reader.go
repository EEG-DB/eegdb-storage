package sstable

import (
	"context"
	"fmt"
	"hash/crc32"
	"io"
	"os"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb-storage/internal/domain"
	"github.com/eegdb/eegdb-storage/internal/logging"
	"github.com/eegdb/eegdb-storage/internal/sstable/blockseg"
)

const mmapThresholdBytes = 64 * 1024 * 1024 // 64MB

var readerLogger = logging.L("sstable.reader")

// Reader reads SSTable files
type Reader struct {
	path                string
	file                *os.File
	data                []byte // mmap or read into memory
	header              FileHeader
	channels            []domain.ChannelDef
	blockEntries        []BlockIndexEntry
	channelEntries      []ChannelIndexEntry
	channelBlooms       channelBloomTable
	sharedHuffmanModels map[uint32]sharedHuffmanModelEntry
	footer              FileFooter
	useMmap             bool
}

// NewReader opens an SSTable file for reading
func NewReader(path string) (*Reader, error) {
	defer logging.StartTimer(readerLogger, "open", "path", path)()
	readerLogger.Debug("opening sstable", "path", path)
	file, err := os.Open(path)
	if err != nil {
		readerLogger.Error("open sstable failed", "path", path, "err", err)
		return nil, fmt.Errorf("open sstable: %w", err)
	}

	// Ensure the fd is closed on any parse/validation error.
	var parseErr error
	defer func() {
		if parseErr != nil {
			file.Close()
		}
	}()

	info, err := file.Stat()
	if err != nil {
		parseErr = fmt.Errorf("stat sstable: %w", err)
		readerLogger.Error("stat sstable failed", "path", path, "err", err)
		return nil, parseErr
	}

	fileSize := info.Size()
	headerSize := (&FileHeader{}).Size()
	if fileSize < int64(headerSize) {
		parseErr = fmt.Errorf("sstable header truncated: got %d bytes, want at least %d", fileSize, headerSize)
		return nil, parseErr
	}
	r := &Reader{
		path: path,
		file: file,
	}

	if fileSize >= mmapThresholdBytes {
		data, err := mapFileReadOnly(file, fileSize)
		if err != nil {
			parseErr = fmt.Errorf("mmap sstable: %w", err)
			readerLogger.Error("mmap sstable failed", "path", path, "err", err)
			return nil, parseErr
		}
		r.data = data
		r.useMmap = true
		readerLogger.Debug("sstable mapped with mmap", "path", path, "size", fileSize)
	} else {
		r.data = make([]byte, fileSize)
		if _, err := io.ReadFull(file, r.data); err != nil {
			parseErr = fmt.Errorf("read sstable: %w", err)
			readerLogger.Error("read sstable failed", "path", path, "err", err)
			return nil, parseErr
		}
	}

	// Parse header
	if err := r.header.Deserialize(r.data[:headerSize]); err != nil {
		parseErr = fmt.Errorf("parse header: %w", err)
		return nil, parseErr
	}

	if err := r.header.Validate(); err != nil {
		readerLogger.Error("validate sstable header failed", "path", path, "err", err)
		parseErr = err
		return nil, parseErr
	}

	// Verify header CRC
	expectedCRC := r.header.HeaderCRC32
	r.header.HeaderCRC32 = 0
	computedCRC := r.header.ComputeCRC()
	if computedCRC != expectedCRC {
		parseErr = fmt.Errorf("header CRC mismatch: expected %x, got %x", expectedCRC, computedCRC)
		return nil, parseErr
	}
	r.header.HeaderCRC32 = expectedCRC // restore

	if r.header.Flags&domain.FileFlagTombstone != 0 {
		parseErr = fmt.Errorf("sstable is tombstoned: %s", path)
		readerLogger.Debug("reject tombstoned sstable", "path", path)
		return nil, parseErr
	}

	// Parse channel directory
	if r.header.NumChannels > 0 {
		offset := r.header.ChannelDirOffset
		for i := 0; i < int(r.header.NumChannels); i++ {
			start := offset + uint64(i*ChannelDirectoryEntrySize)
			end := start + uint64(ChannelDirectoryEntrySize)
			if end > uint64(len(r.data)) {
				parseErr = fmt.Errorf("channel directory truncated")
				return nil, parseErr
			}
			ch, err := DeserializeChannelDef(r.data[start:end])
			if err != nil {
				parseErr = fmt.Errorf("parse channel %d: %w", i, err)
				return nil, parseErr
			}
			r.channels = append(r.channels, ch)
		}
	}

	// Parse footer
	if len(r.data) >= FileFooterSize {
		footerStart := len(r.data) - FileFooterSize
		if err := r.footer.Deserialize(r.data[footerStart:]); err != nil {
			parseErr = fmt.Errorf("parse footer: %w", err)
			return nil, parseErr
		}
	}

	// Parse block index
	if r.footer.BlockIndexOffset > 0 && r.header.NumBlocks > 0 {
		offset := r.footer.BlockIndexOffset
		for i := 0; i < int(r.header.NumBlocks); i++ {
			start := offset + uint64(i*BlockIndexEntrySize)
			end := start + uint64(BlockIndexEntrySize)
			if end > uint64(len(r.data)) {
				parseErr = fmt.Errorf("block index truncated")
				return nil, parseErr
			}
			var entry BlockIndexEntry
			if err := entry.Deserialize(r.data[start:end]); err != nil {
				parseErr = fmt.Errorf("parse block index %d: %w", i, err)
				return nil, parseErr
			}
			r.blockEntries = append(r.blockEntries, entry)
		}
	}

	// Parse channel index
	if r.footer.ChannelIndexOffset > 0 && r.header.NumChannels > 0 {
		offset := r.footer.ChannelIndexOffset
		for i := 0; i < int(r.header.NumChannels); i++ {
			start := offset + uint64(i*ChannelIndexEntrySize)
			end := start + uint64(ChannelIndexEntrySize)
			if end > uint64(len(r.data)) {
				parseErr = fmt.Errorf("channel index truncated")
				return nil, parseErr
			}
			var entry ChannelIndexEntry
			if err := entry.Deserialize(r.data[start:end]); err != nil {
				parseErr = fmt.Errorf("parse channel index %d: %w", i, err)
				return nil, parseErr
			}
			r.channelEntries = append(r.channelEntries, entry)
		}
	}

	// Parse bloom filters (optional)
	if r.header.Flags&domain.FileFlagExtendedMeta != 0 {
		start := int(r.footer.EventIndexOffset)
		end := len(r.data) - FileFooterSize
		if r.footer.BloomFilterOffset > r.footer.EventIndexOffset {
			end = int(r.footer.BloomFilterOffset)
		}
		if start <= 0 || start >= end {
			parseErr = fmt.Errorf("invalid extended metadata offset")
			return nil, parseErr
		}
		models, err := parseSharedHuffmanModels(r.data[start:end])
		if err != nil {
			parseErr = err
			return nil, parseErr
		}
		r.sharedHuffmanModels = models
	}

	// Parse bloom filters (optional)
	if r.footer.BloomFilterOffset > 0 {
		bloomStart := int(r.footer.BloomFilterOffset)
		bloomEnd := len(r.data) - FileFooterSize
		if bloomStart < bloomEnd {
			table, err := parseChannelBloomTable(r.data[bloomStart:bloomEnd])
			if err != nil {
				parseErr = fmt.Errorf("parse bloom filters: %w", err)
				return nil, parseErr
			}
			r.channelBlooms = table
		}
	}

	readerLogger.Debug("sstable opened", "path", path, "channels", r.header.NumChannels, "blocks", r.header.NumBlocks, "size", fileSize)
	return r, nil
}

// MaybeHasChannelData returns false when the channel cannot contain samples in [startIndex, endIndex).
func (r *Reader) MaybeHasChannelData(channelID uint16, startIndex, endIndex uint64) bool {
	for _, ce := range r.channelEntries {
		if ce.ChannelID != channelID {
			continue
		}
		if ce.NumBlocks == 0 {
			return false
		}
		if endIndex > 0 && ce.MinSampleIndex >= endIndex {
			return false
		}
		if ce.MaxSampleIndex <= startIndex {
			return false
		}
		return r.channelBlooms.maybeHasRange(channelID, startIndex, endIndex)
	}
	return false
}

// ChannelIndexRange returns the per-channel sample-index coverage recorded in
// the file's channel index.
func (r *Reader) ChannelIndexRange(channelID uint16) (domain.IndexRange, bool) {
	for _, entry := range r.channelEntries {
		if entry.ChannelID == channelID && entry.NumBlocks > 0 {
			return domain.IndexRange{Start: entry.MinSampleIndex, End: entry.MaxSampleIndex}, true
		}
	}
	return domain.IndexRange{}, false
}

// Channels returns channel definitions
func (r *Reader) Channels() []domain.ChannelDef {
	return r.channels
}

// Header returns file header
func (r *Reader) Header() FileHeader {
	return r.header
}

// BlockIndexEntries returns a copy of the parsed block index.
func (r *Reader) BlockIndexEntries() []BlockIndexEntry {
	out := make([]BlockIndexEntry, len(r.blockEntries))
	copy(out, r.blockEntries)
	return out
}

// VerifyBlockCRCs verifies every indexed block body against its stored CRC32.
func (r *Reader) VerifyBlockCRCs() (int, error) {
	return r.VerifyBlockCRCsContext(context.Background())
}

// VerifyBlockCRCsContext verifies every indexed block and checks cancellation
// between blocks.
func (r *Reader) VerifyBlockCRCsContext(ctx context.Context) (int, error) {
	for i, entry := range r.blockEntries {
		if err := ctx.Err(); err != nil {
			return i, err
		}
		if entry.Offset+uint64(entry.Size) > uint64(len(r.data)) {
			return i, fmt.Errorf("block %d out of bounds", i)
		}
		blockData := r.data[entry.Offset : entry.Offset+uint64(entry.Size)]
		if len(blockData) < BlockHeaderSize+8 {
			return i, fmt.Errorf("block %d too small", i)
		}
		footerStart := len(blockData) - 8
		blockBody := blockData[0:footerStart]
		blockCRC := crc32.ChecksumIEEE(blockBody)
		storedCRC := uint32(blockData[footerStart]) |
			uint32(blockData[footerStart+1])<<8 |
			uint32(blockData[footerStart+2])<<16 |
			uint32(blockData[footerStart+3])<<24
		if blockCRC != storedCRC {
			return i, fmt.Errorf("block %d CRC mismatch", i)
		}
	}
	return len(r.blockEntries), nil
}

// ReadChannel reads all int16 ADC samples for a channel across all blocks.
func (r *Reader) ReadChannel(channelID uint16) ([]int16, error) {
	defer logging.StartTimer(readerLogger, "read_channel", "channel_id", channelID, "path", r.path)()
	readerLogger.Debug("read channel", "channel_id", channelID, "path", r.path)
	chunks, err := r.readAllChunks(channelID)
	if err != nil {
		readerLogger.Warn("read channel failed", "channel_id", channelID, "path", r.path, "err", err)
		return nil, err
	}
	allSamples, err := appendChunksInt16(chunks)
	if err != nil {
		return nil, err
	}
	readerLogger.Debug("read channel complete", "channel_id", channelID, "samples", len(allSamples))
	return allSamples, nil
}

// ReadChannelRange reads a channel for a specific time range (in microseconds).
// Converts time to sample index using the channel's sample rate, then delegates to ReadChannelByIndex.
func (r *Reader) ReadChannelRange(channelID uint16, startTime, endTime int64) ([]int16, error) {
	// Find channel sample rate
	sampleRate := sampleRateForChannel(r.channels, channelID)
	if sampleRate <= 0 {
		sampleRate = 512
	}

	// Convert time (microseconds) to sample index
	startIndex := uint64(float64(startTime) * sampleRate / 1e6)
	endIndex := uint64(float64(endTime) * sampleRate / 1e6)

	return r.ReadChannelByIndex(channelID, startIndex, endIndex)
}

// ReadChannelByIndex reads a channel for a specific sample index range [startIndex, endIndex).
func (r *Reader) ReadChannelByIndex(channelID uint16, startIndex, endIndex uint64) ([]int16, error) {
	// Binary search for starting block
	startBlockIdx := r.findBlockIndexByIndex(startIndex)
	if startBlockIdx < 0 {
		startBlockIdx = 0
	}

	var allSamples []int16

	for i := startBlockIdx; i < len(r.blockEntries); i++ {
		entry := r.blockEntries[i]
		if entry.MinSampleIndex >= endIndex {
			break
		}
		if entry.MaxSampleIndex <= startIndex {
			continue
		}
		chunk, err := r.readBlockChannelChunk(entry.Offset, entry.Size, channelID, startIndex, endIndex)
		if err != nil {
			return nil, fmt.Errorf("read block %d: %w", i, err)
		}
		if chunk == nil || len(chunk.Samples) == 0 {
			continue
		}
		allSamples = append(allSamples, chunk.Samples...)
	}

	return allSamples, nil
}

func (r *Reader) findBlockIndexByIndex(targetIndex uint64) int {
	left, right := 0, len(r.blockEntries)
	for left < right {
		mid := (left + right) / 2
		if r.blockEntries[mid].MaxSampleIndex <= targetIndex {
			left = mid + 1
		} else {
			right = mid
		}
	}
	return left
}

func (r *Reader) readBlockChannelChunk(blockOffset uint64, blockSize uint32, channelID uint16, queryStart, queryEnd uint64) (*domain.ColumnChunk, error) {
	if blockOffset > uint64(len(r.data)) || uint64(blockSize) > uint64(len(r.data))-blockOffset {
		return nil, fmt.Errorf("block out of bounds: offset=%d size=%d", blockOffset, blockSize)
	}
	blockData := r.data[blockOffset : blockOffset+uint64(blockSize)]
	if len(blockData) < BlockHeaderSize+8 {
		return nil, fmt.Errorf("block too short: got %d bytes, want at least %d", len(blockData), BlockHeaderSize+8)
	}

	var bh BlockHeader
	if err := bh.Deserialize(blockData[0:BlockHeaderSize]); err != nil {
		return nil, fmt.Errorf("parse block header: %w", err)
	}

	footerStart := len(blockData) - 8
	blockBody := blockData[0:footerStart]
	blockCRC := crc32.ChecksumIEEE(blockBody)
	storedCRC := uint32(blockData[footerStart]) |
		uint32(blockData[footerStart+1])<<8 |
		uint32(blockData[footerStart+2])<<16 |
		uint32(blockData[footerStart+3])<<24
	if blockCRC != storedCRC {
		return nil, fmt.Errorf("block CRC mismatch")
	}

	offset := uint32(BlockHeaderSize) + uint32(bh.ChunkBitmapBytes)
	footerSize := uint32(8)
	for i := uint32(0); i < bh.NumChunks; i++ {
		if offset+ChunkHeaderSize > uint32(len(blockData))-footerSize {
			return nil, fmt.Errorf("chunk header truncated")
		}

		var ch ChunkHeader
		if err := ch.Deserialize(blockData[offset : offset+ChunkHeaderSize]); err != nil {
			return nil, fmt.Errorf("parse chunk header: %w", err)
		}

		chunkDataStart := offset + ChunkHeaderSize
		chunkDataEnd := chunkDataStart + ch.CompressedSize
		if chunkDataEnd > uint32(len(blockData))-footerSize {
			return nil, fmt.Errorf("chunk data truncated")
		}

		if ch.ChannelID == channelID {
			chunkCopy := make([]byte, chunkDataEnd-offset)
			copy(chunkCopy, blockData[offset:chunkDataEnd])
			chunkCopy[22] = 0
			chunkCopy[23] = 0
			computedCRC := uint16(crc32.ChecksumIEEE(chunkCopy) & 0xFFFF)
			if computedCRC != ch.ChunkCRC16 {
				return nil, fmt.Errorf("chunk CRC mismatch")
			}

			if bh.WindowStartOffsetUS < 0 {
				return nil, fmt.Errorf("negative window start offset")
			}
			chunkAbsStart := blockseg.FirstSampleAtOrAfterTime(uint64(bh.WindowStartOffsetUS), sampleRateForChannel(r.channels, channelID)) + uint64(ch.SampleStartOffsetInWindow)
			chunkAbsEnd := chunkAbsStart + uint64(ch.NumSamples)
			if queryEnd > 0 && chunkAbsStart >= queryEnd {
				return nil, nil
			}
			if queryStart > 0 && chunkAbsEnd <= queryStart {
				return nil, nil
			}
			sampleStart := 0
			if queryStart > chunkAbsStart {
				sampleStart = int(queryStart - chunkAbsStart)
			}
			sampleEnd := int(ch.NumSamples)
			if queryEnd > 0 && queryEnd < chunkAbsEnd {
				sampleEnd = int(queryEnd - chunkAbsStart)
			}

			var chunk domain.ColumnChunk
			var err error
			if ch.CompressAlgo == domain.CompressMultiChannelFLAC || ch.CompressAlgo == domain.CompressMultiChannelRice || ch.CompressAlgo == domain.CompressGraphRice {
				compressed := blockData[chunkDataStart:chunkDataEnd]
				desc, parseErr := eegcodec.ParseBundleChannelDesc(compressed)
				if parseErr != nil {
					return nil, fmt.Errorf("parse bundle reference: %w", parseErr)
				}
				bundleData, bundleErr := extractBlockBundleAt(blockData, bh, desc.BundleDataOffset)
				if bundleErr != nil {
					return nil, fmt.Errorf("parse bundle: %w", bundleErr)
				}
				chunk, err = decodeBundleChunkPayload(ch, compressed, bundleData, sampleStart, sampleEnd)
			} else {
				compressed := blockData[chunkDataStart:chunkDataEnd]
				if ch.CompressAlgo == domain.CompressSharedHuffmanRef {
					modelID, modelErr := eegcodec.ReferencedSharedHuffmanModelID(compressed)
					if modelErr != nil {
						return nil, modelErr
					}
					model, ok := r.sharedHuffmanModels[modelID]
					if !ok {
						return nil, fmt.Errorf("shared Huffman model %d not found", modelID)
					}
					chunk, err = decodeReferencedSharedHuffmanChunk(ch, compressed, model, sampleStart, sampleEnd)
				} else {
					chunk, err = decodeChunkPayload(ch, compressed, sampleStart, sampleEnd)
				}
			}
			if err != nil {
				return nil, err
			}
			chunk.StartIndex = chunkAbsStart + uint64(sampleStart)
			return &chunk, nil
		}

		offset = chunkDataEnd
	}

	return nil, nil
}

// Close closes the reader
func (r *Reader) Close() error {
	readerLogger.Debug("closing sstable reader", "path", r.path)
	if r.useMmap && len(r.data) > 0 {
		if err := unmapFile(r.data); err != nil {
			readerLogger.Warn("unmap sstable failed", "path", r.path, "err", err)
		}
		r.data = nil
	}
	if r.file != nil {
		return r.file.Close()
	}
	return nil
}

// BlockCount returns number of blocks
func (r *Reader) BlockCount() int {
	return len(r.blockEntries)
}
