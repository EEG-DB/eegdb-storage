package sstable

import (
	"context"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"sort"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/logging"
	"github.com/EEG-DB/eegdb-storage/internal/sstable/blockseg"
)

const mmapThresholdBytes = 256 * 1024 // Avoid copying the entire file on each range query.

var readerLogger = logging.L("sstable.reader")

// Reader reads SSTable files
type Reader struct {
	indexes             rangeIndexes
	path                string
	info                os.FileInfo
	data                []byte // mmap or read into memory
	header              FileHeader
	channels            []domain.ChannelDef
	blockEntries        []BlockIndexEntry
	blockMaxPrefix      []uint64
	blockMinSuffix      []uint64
	channelEntries      []ChannelIndexEntry
	channelSlots        map[uint16]int
	channelRates        map[uint16]float64
	channelBlooms       channelBloomTable
	sharedHuffmanModels map[uint32]sharedHuffmanModelEntry
	footer              FileFooter
	useMmap             bool
}

// FileInfo is the identity and size observed on the open file descriptor.
func (r *Reader) FileInfo() os.FileInfo { return r.info }

// ReadHeader reads and validates file metadata without loading any data blocks.
func ReadHeader(path string) (FileHeader, error) {
	file, err := os.Open(path)
	if err != nil {
		return FileHeader{}, fmt.Errorf("open sstable: %w", err)
	}
	defer file.Close()

	headerBytes := make([]byte, (&FileHeader{}).Size())
	if _, err := io.ReadFull(file, headerBytes); err != nil {
		return FileHeader{}, fmt.Errorf("read sstable header: %w", err)
	}
	return parseFileHeader(headerBytes, path, true)
}

func parseFileHeader(data []byte, path string, verify bool) (FileHeader, error) {
	var header FileHeader
	if err := header.Deserialize(data); err != nil {
		return FileHeader{}, fmt.Errorf("parse header: %w", err)
	}
	if err := header.Validate(); err != nil {
		return FileHeader{}, err
	}
	if verify && header.ComputeCRC() != header.HeaderCRC32 {
		return FileHeader{}, fmt.Errorf("header CRC mismatch")
	}
	if header.Flags&domain.FileFlagTombstone != 0 {
		return FileHeader{}, fmt.Errorf("sstable is tombstoned: %s", path)
	}
	return header, nil
}

// NewReader validates the file and dictionary checksums on open. Maintenance
// callers additionally verify every data block before consuming the table.
func NewReader(path string) (*Reader, error) { return newReader(path, true) }

// NewQueryReader checks structure and bounds without computing EDB checksums.
func NewQueryReader(path string) (*Reader, error) { return newReader(path, false) }

func newReader(path string, verify bool) (*Reader, error) {
	defer logging.StartTimer(readerLogger, "open", "path", path)()
	readerLogger.Debug("opening sstable", "path", path)
	file, err := os.Open(path)
	if err != nil {
		readerLogger.Error("open sstable failed", "path", path, "err", err)
		return nil, fmt.Errorf("open sstable: %w", err)
	}

	var parseErr error
	// All subsequent reads use the owned image or read-only mapping.
	defer file.Close()
	r := &Reader{path: path}
	defer func() {
		if parseErr != nil {
			_ = r.Close()
		}
	}()

	info, err := file.Stat()
	if err != nil {
		parseErr = fmt.Errorf("stat sstable: %w", err)
		readerLogger.Error("stat sstable failed", "path", path, "err", err)
		return nil, parseErr
	}

	r.info = info
	fileSize := info.Size()
	headerSize := (&FileHeader{}).Size()
	if fileSize < int64(headerSize) {
		parseErr = fmt.Errorf("sstable header truncated: got %d bytes, want at least %d", fileSize, headerSize)
		return nil, parseErr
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

	r.header, parseErr = parseFileHeader(r.data[:headerSize], path, verify)
	if parseErr != nil {
		return nil, parseErr
	}

	// Parse channel directory
	if r.header.NumChannels > 0 {
		offset := r.header.ChannelDirOffset
		if offset > uint64(len(r.data)) || uint64(r.header.NumChannels) > (uint64(len(r.data))-offset)/ChannelDirectoryEntrySize {
			parseErr = fmt.Errorf("channel directory truncated")
			return nil, parseErr
		}
		r.channels = make([]domain.ChannelDef, 0, r.header.NumChannels)
		r.channelRates = make(map[uint16]float64, r.header.NumChannels)
		for i := 0; i < int(r.header.NumChannels); i++ {
			start := offset + uint64(i*ChannelDirectoryEntrySize)
			end := start + uint64(ChannelDirectoryEntrySize)

			ch, err := DeserializeChannelDef(r.data[start:end])
			if err != nil {
				parseErr = fmt.Errorf("parse channel %d: %w", i, err)
				return nil, parseErr
			}
			r.channels = append(r.channels, ch)
			r.channelRates[ch.ChannelID] = ch.SampleRate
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

	// Counts must agree with the directory boundaries even on the query path.
	if r.header.NumBlocks > 0 && (r.footer.BlockIndexOffset == 0 || r.header.WindowDurationMs == 0) ||
		r.header.NumChannels > 0 && r.footer.ChannelIndexOffset == 0 ||
		r.footer.ChannelIndexOffset < r.footer.BlockIndexOffset ||
		r.footer.ChannelIndexOffset-r.footer.BlockIndexOffset != uint64(r.header.NumBlocks)*BlockIndexEntrySize {
		parseErr = fmt.Errorf("invalid SSTable index layout")
		return nil, parseErr
	}

	// Parse block index
	if r.footer.BlockIndexOffset > 0 && r.header.NumBlocks > 0 {
		offset := r.footer.BlockIndexOffset
		if offset > uint64(len(r.data)) || uint64(r.header.NumBlocks) > (uint64(len(r.data))-offset)/BlockIndexEntrySize {
			parseErr = fmt.Errorf("block index truncated")
			return nil, parseErr
		}
		blockOffset := r.header.DataBlocksOffset
		r.blockEntries = make([]BlockIndexEntry, 0, r.header.NumBlocks)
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
			if entry.Size < BlockHeaderSize+BlockFooterSize || blockOffset > offset || uint64(entry.Size) > offset-blockOffset {
				parseErr = fmt.Errorf("invalid size of block %d", i)
				return nil, parseErr
			}
			entry.Offset = blockOffset
			blockOffset += uint64(entry.Size)
			r.blockEntries = append(r.blockEntries, entry)
		}
		if blockOffset != offset {
			parseErr = fmt.Errorf("block sizes do not cover data region")
			return nil, parseErr
		}
		if r.header.Flags&(domain.FileFlagBlockTimeIndex|domain.FileFlagMillisecondIndex) == 0 {
			r.prepareBlockBounds()
		}
	}

	// Parse channel index
	if r.footer.ChannelIndexOffset > 0 && r.header.NumChannels > 0 {
		offset := r.footer.ChannelIndexOffset
		if offset > uint64(len(r.data)) || uint64(r.header.NumChannels) > (uint64(len(r.data))-offset)/ChannelIndexEntrySize {
			parseErr = fmt.Errorf("channel index truncated")
			return nil, parseErr
		}
		r.channelEntries = make([]ChannelIndexEntry, 0, r.header.NumChannels)
		r.channelSlots = make(map[uint16]int, r.header.NumChannels)
		for i := 0; i < int(r.header.NumChannels); i++ {
			start := offset + uint64(i*ChannelIndexEntrySize)
			end := start + uint64(ChannelIndexEntrySize)

			var entry ChannelIndexEntry
			if err := entry.Deserialize(r.data[start:end]); err != nil {
				parseErr = fmt.Errorf("parse channel index %d: %w", i, err)
				return nil, parseErr
			}
			if entry.ChannelID != r.channels[i].ChannelID || (entry.NumBlocks > 0 && entry.FirstBlockIdx >= r.header.NumBlocks) {
				parseErr = fmt.Errorf("invalid channel index %d", i)
				return nil, parseErr
			}
			r.channelSlots[entry.ChannelID] = i
			r.channelEntries = append(r.channelEntries, entry)
		}
	}

	// Parse shared Huffman dictionaries (optional)
	if r.header.Flags&domain.FileFlagExtendedMeta != 0 {
		start := int(r.footer.EventIndexOffset)
		end := len(r.data) - FileFooterSize
		if r.footer.BloomFilterOffset > r.footer.EventIndexOffset {
			end = int(r.footer.BloomFilterOffset)
		}
		if start <= 0 || start >= end || end > len(r.data)-FileFooterSize {
			parseErr = fmt.Errorf("invalid extended metadata offset")
			return nil, parseErr
		}
		models, err := parseSharedHuffmanModels(r.data[start:end], verify)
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
		if bloomStart < 0 || bloomStart > bloomEnd {
			parseErr = fmt.Errorf("invalid bloom filter offset")
			return nil, parseErr
		}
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
	coverage, ok := r.ChannelIndexRange(channelID)
	if !ok {
		return false
	}
	if endIndex == 0 || endIndex > coverage.End {
		endIndex = coverage.End
	}
	startIndex = max(startIndex, coverage.Start)
	return startIndex < endIndex && r.channelBlooms.maybeHasRange(channelID, startIndex, endIndex)
}

// ChannelIndexRange returns the per-channel sample-index coverage recorded in
// the file's channel index.
func (r *Reader) ChannelIndexRange(channelID uint16) (domain.IndexRange, bool) {
	if slot, ok := r.channelSlots[channelID]; ok {
		entry := r.channelEntries[slot]
		if entry.NumBlocks > 0 {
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

// VerifyBlockCRCs verifies each physical block and its individual chunks.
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
		data, err := r.blockBytes(entry.Offset, entry.Size)
		if err != nil {
			return i, fmt.Errorf("block %d: %w", i, err)
		}
		body := data[:len(data)-BlockFooterSize]
		if crc32.ChecksumIEEE(body) != binary.LittleEndian.Uint32(data[len(body):]) {
			return i, fmt.Errorf("block %d CRC mismatch", i)
		}
		bh, rest, err := parseBlockBody(body)
		if err != nil {
			return i, fmt.Errorf("block %d: %w", i, err)
		}
		for k := uint32(0); k < bh.NumChunks; k++ {
			h, payload, next, err := parseChunk(rest)
			if err != nil {
				return i, fmt.Errorf("block %d chunk %d: %w", i, k, err)
			}
			var header [ChunkHeaderSize]byte
			copy(header[:], rest[:chunkCRCOffset])
			if uint16(crc32.Update(crc32.ChecksumIEEE(header[:]), crc32.IEEETable, payload)) != h.ChunkCRC16 {
				return i, fmt.Errorf("block %d chunk %d CRC mismatch", i, k)
			}
			rest = next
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
	sampleRate := r.channelRates[channelID]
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
	if _, ok := r.channelSlots[channelID]; !ok {
		return nil, nil
	}
	chunks, err := r.ReadChannelChunksByIndex(channelID, startIndex, endIndex)
	if err != nil {
		return nil, err
	}
	return appendChunksInt16(chunks)
}

// Physical blocks follow time, and sample indices across channels with
// different rates can move backward. Monotone bounds allow safe binary search
// of the original block order, preserving last-write-wins for overlaps.
func (r *Reader) prepareBlockBounds() {
	entries := r.blockEntries
	if !sort.SliceIsSorted(entries, func(i, j int) bool {
		return entries[i].MaxSampleIndex < entries[j].MaxSampleIndex
	}) {
		r.blockMaxPrefix = make([]uint64, len(entries))
		var largest uint64
		for i, entry := range entries {
			largest = max(largest, entry.MaxSampleIndex)
			r.blockMaxPrefix[i] = largest
		}
	}
	if !sort.SliceIsSorted(entries, func(i, j int) bool {
		return entries[i].MinSampleIndex < entries[j].MinSampleIndex
	}) {
		r.blockMinSuffix = make([]uint64, len(entries))
		smallest := ^uint64(0)
		for i := len(entries) - 1; i >= 0; i-- {
			smallest = min(smallest, entries[i].MinSampleIndex)
			r.blockMinSuffix[i] = smallest
		}
	}
}

func (r *Reader) findBlockIndexByIndex(startIndex uint64) int {
	return sort.Search(len(r.blockEntries), func(i int) bool {
		if r.blockMaxPrefix != nil {
			return r.blockMaxPrefix[i] > startIndex
		}
		return r.blockEntries[i].MaxSampleIndex > startIndex
	})
}

func (r *Reader) findBlockEndByIndex(endIndex uint64) int {
	return sort.Search(len(r.blockEntries), func(i int) bool {
		if r.blockMinSuffix != nil {
			return r.blockMinSuffix[i] >= endIndex
		}
		return r.blockEntries[i].MinSampleIndex >= endIndex
	})
}

// timeIndexedBlockRange uses the queried channel's sample clock to search
// physically aligned blocks, even when aggregate sample bounds are very wide.
func (r *Reader) timeIndexedBlockRange(channelID uint16, startIndex, endIndex uint64) (first, end int) {
	if r.header.Flags&(domain.FileFlagBlockTimeIndex|domain.FileFlagMillisecondIndex) == 0 {
		return r.findBlockIndexByIndex(startIndex), r.findBlockEndByIndex(endIndex)
	}
	rate := r.channelRates[channelID]
	windowUS := uint64(r.header.WindowDurationMs) * 1000
	unit := windowUS
	if r.header.Flags&domain.FileFlagMillisecondIndex != 0 {
		unit = 1000
	}
	first = sort.Search(len(r.blockEntries), func(i int) bool {
		endUS := uint64(r.blockEntries[i].Reserved)*unit + windowUS
		if r.header.Flags&domain.FileFlagMillisecondIndex != 0 && i+1 < len(r.blockEntries) {
			endUS = min(endUS, uint64(r.blockEntries[i+1].Reserved)*unit)
		}
		return blockseg.FirstSampleAtOrAfterTime(endUS, rate) > startIndex
	})
	end = sort.Search(len(r.blockEntries), func(i int) bool {
		startUS := uint64(r.blockEntries[i].Reserved) * unit
		return blockseg.FirstSampleAtOrAfterTime(startUS, rate) >= endIndex
	})
	return first, end
}

func (r *Reader) readBlockChannelChunk(blockOffset uint64, blockSize uint32, channelID uint16, queryStart, queryEnd uint64) (*domain.ColumnChunk, error) {
	chunks, err := r.readBlockChunks(blockOffset, blockSize, channelID, queryStart, queryEnd, nil, nil)
	if err != nil || len(chunks) == 0 {
		return nil, err
	}
	return &chunks[0], nil
}

type riceRange struct {
	algo   uint8
	offset uint32
	kind   uint8
	lo, hi int
}
type riceRequest struct{ indices, slots []int }

func (r *Reader) blockBytes(offset uint64, size uint32) ([]byte, error) {
	if offset > uint64(len(r.data)) || uint64(size) > uint64(len(r.data))-offset {
		return nil, fmt.Errorf("block out of bounds: offset=%d size=%d", offset, size)
	}
	if size < BlockHeaderSize+BlockFooterSize {
		return nil, fmt.Errorf("block too short: %d bytes", size)
	}
	return r.data[offset : offset+uint64(size)], nil
}

func parseBlockBody(body []byte) (BlockHeader, []byte, error) {
	var bh BlockHeader
	if err := bh.Deserialize(body); err != nil {
		return bh, nil, fmt.Errorf("parse block header: %w", err)
	}
	if bh.WindowStartOffsetUS < 0 {
		return bh, nil, fmt.Errorf("negative window start offset")
	}
	if uint64(bh.BlockDataSize) != uint64(len(body)-BlockHeaderSize) {
		return bh, nil, fmt.Errorf("block data size mismatch")
	}
	start := BlockHeaderSize + int(bh.ChunkBitmapBytes)
	if start > len(body) {
		return bh, nil, fmt.Errorf("chunk bitmap truncated")
	}
	if uint64(bh.NumChunks) > uint64((len(body)-start)/ChunkHeaderSize) {
		return bh, nil, fmt.Errorf("chunk header truncated")
	}
	return bh, body[start:], nil
}

// Keep framing checks identical for queries and offline verification.
func parseChunk(rest []byte) (ChunkHeader, []byte, []byte, error) {
	var h ChunkHeader
	if err := h.Deserialize(rest); err != nil {
		return h, nil, nil, fmt.Errorf("parse chunk header: %w", err)
	}
	rest = rest[ChunkHeaderSize:]
	if uint64(h.CompressedSize) > uint64(len(rest)) {
		return h, nil, nil, fmt.Errorf("chunk data truncated")
	}
	return h, rest[:h.CompressedSize], rest[h.CompressedSize:], nil
}

// Queries validate framing and codec data. CRC scans belong to maintenance.
// Only descriptors for identical local ranges may share reconstruction.
func (r *Reader) readBlockChunks(blockOffset uint64, blockSize uint32, single uint16, queryStart, queryEnd uint64, ranges map[uint16]domain.IndexRange, coverage map[uint16][]domain.IndexRange) ([]domain.ColumnChunk, error) {
	blockData, err := r.blockBytes(blockOffset, blockSize)
	if err != nil {
		return nil, err
	}
	bh, rest, err := parseBlockBody(blockData[:len(blockData)-BlockFooterSize])
	if err != nil {
		return nil, err
	}
	if slot := int(single) / 8; ranges == nil && coverage == nil && slot < int(bh.ChunkBitmapBytes) &&
		blockData[BlockHeaderSize+slot]&(1<<uint(single%8)) == 0 {
		return nil, nil
	}
	var chunks []domain.ColumnChunk
	if ranges != nil {
		chunks = make([]domain.ColumnChunk, 0, min(len(ranges), int(bh.NumChunks)))
	}
	var groups map[riceRange]*riceRequest
	var tasks []rangeTask
	for i := uint32(0); i < bh.NumChunks; i++ {
		// An absolute payload offset uniquely identifies a chunk in this file.
		pos := blockOffset + uint64(len(blockData)-BlockFooterSize-len(rest)+ChunkHeaderSize)
		ch, compressed, next, err := parseChunk(rest)
		if err != nil {
			return nil, err
		}
		rest = next
		channelID := ch.ChannelID
		if ranges != nil {
			span, ok := ranges[channelID]
			if !ok || span.Start >= span.End {
				continue
			}
			queryStart, queryEnd = span.Start, span.End
		}
		if coverage != nil || ranges != nil || channelID == single {
			rate, known := r.channelRates[channelID]
			if !known {
				return nil, fmt.Errorf("unknown chunk channel %d", channelID)
			}
			base := blockseg.FirstSampleAtOrAfterTime(uint64(bh.WindowStartOffsetUS), rate)
			chunkAbsStart := base + uint64(ch.SampleStartOffsetInWindow)
			if chunkAbsStart < base {
				return nil, fmt.Errorf("sample offset overflow")
			}
			chunkAbsEnd := chunkAbsStart + uint64(ch.NumSamples)
			slot, ok := r.channelSlots[channelID]
			if !ok || uint64(ch.NumSamples) > r.channelEntries[slot].TotalSamples {
				return nil, fmt.Errorf("invalid chunk sample count for channel %d", channelID)
			}
			if chunkAbsEnd < chunkAbsStart {
				return nil, fmt.Errorf("sample interval overflow")
			}
			if coverage != nil {
				if chunkAbsStart < chunkAbsEnd {
					coverage[channelID] = append(coverage[channelID], domain.IndexRange{Start: chunkAbsStart, End: chunkAbsEnd})
				}
				continue
			}
			if queryEnd > 0 && chunkAbsStart >= queryEnd {
				continue
			}
			if queryStart > 0 && chunkAbsEnd <= queryStart {
				continue
			}
			sampleStart := 0
			if queryStart > chunkAbsStart {
				sampleStart = int(queryStart - chunkAbsStart)
			}
			sampleEnd := int(ch.NumSamples)
			if queryEnd > 0 && queryEnd < chunkAbsEnd {
				sampleEnd = int(queryEnd - chunkAbsStart)
			}

			if (sampleStart > 0 || sampleEnd < int(ch.NumSamples)) && indexablePCM(ch.CompressAlgo) {
				idx, err := r.indexes.get(pos, ch, compressed)
				if err != nil {
					return nil, err
				}
				if idx != nil {
					task := rangeTask{len(chunks), idx, sampleStart, sampleEnd}
					chunks = append(chunks, domain.ColumnChunk{ChannelID: channelID, DataType: ch.DataType, StartIndex: chunkAbsStart + uint64(sampleStart)})
					// Short Delta frames cost less than dispatching a worker.
					if ranges == nil || (ch.CompressAlgo == domain.CompressDeltaBitPack && sampleEnd-sampleStart <= 1024) {
						if err := task.decode(&chunks[task.slot]); err != nil {
							return nil, err
						}
						if ranges == nil {
							return chunks, nil
						}
						continue
					}
					tasks = append(tasks, task)
					continue
				}
			}
			var chunk domain.ColumnChunk
			var err error
			switch ch.CompressAlgo {
			case domain.CompressMultiChannelFLAC, domain.CompressMultiChannelRice, domain.CompressGraphRice:
				desc, parseErr := eegcodec.ParseBundleChannelDesc(compressed)
				if parseErr != nil {
					return nil, fmt.Errorf("parse bundle reference: %w", parseErr)
				}
				if ch.CompressAlgo == domain.CompressMultiChannelFLAC {
					bundle, e := extractBlockBundleAt(blockData, bh, desc.BundleDataOffset)
					if e != nil {
						return nil, e
					}
					chunk, err = decodeStoredFLAC(ch, bundle, int(desc.ChannelIndex), sampleStart, sampleEnd)
				} else {
					if groups == nil {
						groups = make(map[riceRange]*riceRequest)
					}
					key := riceRange{ch.CompressAlgo, desc.BundleDataOffset, ch.DataType, sampleStart, sampleEnd}
					g := groups[key]
					if g == nil {
						g = &riceRequest{}
						groups[key] = g
					}
					g.indices = append(g.indices, int(desc.ChannelIndex))
					g.slots = append(g.slots, len(chunks))
					chunks = append(chunks, domain.ColumnChunk{ChannelID: channelID, DataType: ch.DataType, StartIndex: chunkAbsStart + uint64(sampleStart)})
					continue
				}
			case domain.CompressSharedHuffmanRef:
				id, e := eegcodec.StoredHuffmanModelID(compressed)
				if e != nil {
					return nil, e
				}
				chunk, err = decodeStoredHuffman(ch, compressed, r.sharedHuffmanModels[id], sampleStart, sampleEnd)
			default:
				chunk, err = decodeChunkPayload(ch, compressed, sampleStart, sampleEnd)
			}
			if err != nil {
				return nil, err
			}
			chunk.StartIndex = chunkAbsStart + uint64(sampleStart)
			chunks = append(chunks, chunk)
			if ranges == nil {
				return chunks, nil
			}
		}
	}
	if len(tasks) > 0 {
		if err := decodeRanges(tasks, chunks); err != nil {
			return nil, err
		}
	}
	for key, g := range groups {
		data, err := extractBlockBundleAt(blockData, bh, key.offset)
		if err != nil {
			return nil, err
		}
		switch key.kind {
		case domain.DataTypeADC_RAW_INT16:
			v, err := eegcodec.ReadStoredRice[int16](data, wire.Algo(key.algo), g.indices, key.lo, key.hi)
			if err != nil {
				return nil, err
			}
			for j, slot := range g.slots {
				chunks[slot].Samples = v[j]
			}
		case domain.DataTypeADC_RAW_INT24:
			v, err := eegcodec.ReadStoredRice[int32](data, wire.Algo(key.algo), g.indices, key.lo, key.hi)
			if err != nil {
				return nil, err
			}
			for j, slot := range g.slots {
				chunks[slot].Samples24 = v[j]
			}
		default:
			return nil, fmt.Errorf("rice bundle: unsupported data type %d", key.kind)
		}
	}
	return chunks, nil
}

// Close closes the reader
func (r *Reader) Close() error {
	readerLogger.Debug("closing sstable reader", "path", r.path)
	r.indexes.entries = nil
	r.indexes.bytes = 0
	if r.useMmap && len(r.data) > 0 {
		if err := unmapFile(r.data); err != nil {
			readerLogger.Warn("unmap sstable failed", "path", r.path, "err", err)
		}
		r.data = nil
	}
	return nil
}

// BlockCount returns number of blocks
func (r *Reader) BlockCount() int {
	return len(r.blockEntries)
}

// AppendCoverage inspects chunk headers without reconstructing samples.
func (r *Reader) AppendCoverage(ctx context.Context, coverage map[uint16][]domain.IndexRange) error {
	for _, b := range r.blockEntries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, err := r.readBlockChunks(b.Offset, b.Size, 0, 0, 0, nil, coverage); err != nil {
			return err
		}
	}
	return nil
}

// WalkChannels visits selected samples in file order, decoding one physical
// block at a time. Empty gaps cost no reads, regardless of their duration.
func (r *Reader) WalkChannels(ctx context.Context, ranges map[uint16]domain.IndexRange, visit func(domain.ColumnChunk) error) error {
	if len(ranges) == 0 {
		return nil
	}
	for i, entry := range r.blockEntries {
		if err := ctx.Err(); err != nil {
			return err
		}
		chunks, err := r.readBlockChunks(entry.Offset, entry.Size, 0, 0, 0, ranges, nil)
		if err != nil {
			return fmt.Errorf("read block %d: %w", i, err)
		}
		for _, chunk := range chunks {
			if err := visit(chunk); err != nil {
				return err
			}
		}
	}
	return nil
}
