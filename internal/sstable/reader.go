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
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/logging"
	"github.com/EEG-DB/eegdb-storage/internal/sstable/blockseg"
)

const mmapThresholdBytes = 256 * 1024 // Avoid copying the entire file on each range query.

var readerLogger = logging.L("sstable.reader")

// Reader reads SSTable files
type Reader struct {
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
	return parseFileHeader(headerBytes, path)
}

func parseFileHeader(data []byte, path string) (FileHeader, error) {
	var header FileHeader
	if err := header.Deserialize(data); err != nil {
		return FileHeader{}, fmt.Errorf("parse header: %w", err)
	}
	if err := header.Validate(); err != nil {
		return FileHeader{}, err
	}
	expectedCRC := header.HeaderCRC32
	header.HeaderCRC32 = 0
	if computedCRC := header.ComputeCRC(); computedCRC != expectedCRC {
		return FileHeader{}, fmt.Errorf("header CRC mismatch: expected %x, got %x", expectedCRC, computedCRC)
	}
	header.HeaderCRC32 = expectedCRC
	if header.Flags&domain.FileFlagTombstone != 0 {
		return FileHeader{}, fmt.Errorf("sstable is tombstoned: %s", path)
	}
	return header, nil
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

	r.header, parseErr = parseFileHeader(r.data[:headerSize], path)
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
			r.channelSlots[entry.ChannelID] = i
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
		if len(blockData) < BlockHeaderSize+BlockFooterSize {
			return i, fmt.Errorf("block %d too small", i)
		}
		footerStart := len(blockData) - BlockFooterSize
		blockBody := blockData[0:footerStart]
		blockCRC := crc32.ChecksumIEEE(blockBody)
		storedCRC := binary.LittleEndian.Uint32(blockData[footerStart:])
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

// A batch checks each block once. Only descriptors for identical local
// sample intervals may share reconstruction, even within a single bundle.
func (r *Reader) readBlockChunks(blockOffset uint64, blockSize uint32, single uint16, queryStart, queryEnd uint64, ranges map[uint16]domain.IndexRange, coverage map[uint16][]domain.IndexRange) ([]domain.ColumnChunk, error) {
	if blockOffset > uint64(len(r.data)) || uint64(blockSize) > uint64(len(r.data))-blockOffset {
		return nil, fmt.Errorf("block out of bounds: offset=%d size=%d", blockOffset, blockSize)
	}
	blockData := r.data[blockOffset : blockOffset+uint64(blockSize)]
	if len(blockData) < BlockHeaderSize+BlockFooterSize {
		return nil, fmt.Errorf("block too short: got %d bytes, want at least %d", len(blockData), BlockHeaderSize+BlockFooterSize)
	}

	var bh BlockHeader
	if err := bh.Deserialize(blockData[0:BlockHeaderSize]); err != nil {
		return nil, fmt.Errorf("parse block header: %w", err)
	}

	footerStart := len(blockData) - BlockFooterSize
	blockBody := blockData[0:footerStart]
	blockCRC := crc32.ChecksumIEEE(blockBody)
	storedCRC := binary.LittleEndian.Uint32(blockData[footerStart:])
	if blockCRC != storedCRC {
		return nil, fmt.Errorf("block CRC mismatch")
	}

	if uint64(bh.BlockDataSize) != uint64(footerStart-BlockHeaderSize) {
		return nil, fmt.Errorf("block data size mismatch")
	}
	offset := uint32(BlockHeaderSize) + uint32(bh.ChunkBitmapBytes)
	if offset > uint32(footerStart) {
		return nil, fmt.Errorf("chunk bitmap truncated")
	}
	if slot := int(single) / 8; ranges == nil && coverage == nil && slot < int(bh.ChunkBitmapBytes) &&
		blockData[BlockHeaderSize+slot]&(1<<uint(single%8)) == 0 {
		return nil, nil
	}
	var chunks []domain.ColumnChunk
	var groups map[riceRange]*riceRequest
	for i := uint32(0); i < bh.NumChunks; i++ {
		if offset+ChunkHeaderSize > uint32(footerStart) {
			return nil, fmt.Errorf("chunk header truncated")
		}

		var ch ChunkHeader
		if err := ch.Deserialize(blockData[offset : offset+ChunkHeaderSize]); err != nil {
			return nil, fmt.Errorf("parse chunk header: %w", err)
		}

		chunkDataStart := offset + ChunkHeaderSize
		if ch.CompressedSize > uint32(footerStart)-chunkDataStart {
			return nil, fmt.Errorf("chunk data truncated")
		}
		chunkDataEnd := chunkDataStart + ch.CompressedSize

		dataOffset := offset
		offset = chunkDataEnd
		channelID := ch.ChannelID
		if ranges != nil {
			span, ok := ranges[channelID]
			if !ok || span.Start >= span.End {
				continue
			}
			queryStart, queryEnd = span.Start, span.End
		}
		if coverage != nil || ranges != nil || channelID == single {
			var header [ChunkHeaderSize]byte
			copy(header[:], blockData[dataOffset:dataOffset+chunkCRCOffset])
			compressed := blockData[chunkDataStart:chunkDataEnd]
			computedCRC := uint16(crc32.Update(crc32.ChecksumIEEE(header[:]), crc32.IEEETable, compressed))
			if computedCRC != ch.ChunkCRC16 {
				return nil, fmt.Errorf("chunk CRC mismatch")
			}

			if bh.WindowStartOffsetUS < 0 {
				return nil, fmt.Errorf("negative window start offset")
			}
			chunkAbsStart := blockseg.FirstSampleAtOrAfterTime(uint64(bh.WindowStartOffsetUS), r.channelRates[channelID]) + uint64(ch.SampleStartOffsetInWindow)
			chunkAbsEnd := chunkAbsStart + uint64(ch.NumSamples)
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

			var chunk domain.ColumnChunk
			var err error
			if ch.CompressAlgo == domain.CompressMultiChannelFLAC || ch.CompressAlgo == domain.CompressMultiChannelRice || ch.CompressAlgo == domain.CompressGraphRice {
				desc, parseErr := eegcodec.ParseBundleChannelDesc(compressed)
				if parseErr != nil {
					return nil, fmt.Errorf("parse bundle reference: %w", parseErr)
				}
				if ranges != nil && (ch.CompressAlgo == domain.CompressGraphRice || ch.CompressAlgo == domain.CompressMultiChannelRice) {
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
				bundleData, bundleErr := extractBlockBundleAt(blockData, bh, desc.BundleDataOffset)
				if bundleErr != nil {
					return nil, fmt.Errorf("parse bundle: %w", bundleErr)
				}
				chunk, err = decodeBundleChunkPayload(ch, compressed, bundleData, sampleStart, sampleEnd)
			} else {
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
			chunks = append(chunks, chunk)
			if ranges == nil {
				return chunks, nil
			}
		}
	}
	for key, g := range groups {
		data, err := extractBlockBundleAt(blockData, bh, key.offset)
		if err != nil {
			return nil, err
		}
		switch key.kind {
		case domain.DataTypeADC_RAW_INT16:
			decode := eegcodec.DecodeGraphRiceInt16Channels
			if key.algo == domain.CompressMultiChannelRice {
				decode = eegcodec.DecodeMCRiceInt16Channels
			}
			v, err := decode(data, g.indices, key.lo, key.hi)
			if err != nil {
				return nil, err
			}
			for j, slot := range g.slots {
				chunks[slot].Samples = v[j]
			}
		case domain.DataTypeADC_RAW_INT24:
			decode := eegcodec.DecodeGraphRiceInt24Channels
			if key.algo == domain.CompressMultiChannelRice {
				decode = eegcodec.DecodeMCRiceInt24Channels
			}
			v, err := decode(data, g.indices, key.lo, key.hi)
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

// AppendCoverage inspects verified chunk headers without reconstructing samples.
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
