package sstable

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"os"
	"sync"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/logging"
	"github.com/EEG-DB/eegdb-storage/internal/sstable/blockseg"
)

var writerLogger = logging.L("sstable.writer")

// Writer writes SSTable files
type Writer struct {
	localCuts                     map[uint16][]uint64
	path                          string
	file                          *os.File
	header                        FileHeader
	channels                      []domain.ChannelDef
	blockEntries                  []BlockIndexEntry
	channelEntries                []ChannelIndexEntry
	channelSlots                  map[uint16]int
	channelRuns                   [][]domain.IndexRange
	blockCount                    int
	canIndexBlockTime             bool
	currentOffset                 int64
	blockCodec                    eegcodec.BlockCodec
	lossyCodec                    eegcodec.LossyCodec
	lossyParams                   eegcodec.LossyParams
	segmentDurationSec            float64
	adaptiveSelector              *eegcodec.AdaptiveSelector
	bundleHistory                 map[bundleHistoryKey]bundleObservation
	chunkAdaptiveSelectors        map[uint16]*lockedAdaptiveSelector
	columnarFrameDurationSec      float64
	columnarBitPlanes             bool
	sharedHuffmanFrameDurationSec float64
	sharedHuffmanModels           map[uint16]sharedHuffmanModelEntry
	sharedHuffmanModelsUsed       map[uint32]bool
	modelBatch                    []encodedBlock
	batchBytes                    int
	writeErr                      error
}

type lockedAdaptiveSelector struct {
	mu       sync.Mutex
	selector *eegcodec.AdaptiveSelector
}

// NewWriter creates a new SSTable writer with balanced adaptive compression.
func NewWriter(path string, windowDurationMs uint32) (*Writer, error) {
	return NewWriterWithCodec(path, windowDurationMs, eegcodec.BlockCodecBalanced)
}

// NewWriterWithCodec creates a writer using the given fixed or adaptive codec mode.
func NewWriterWithCodec(path string, windowDurationMs uint32, codec eegcodec.BlockCodec) (*Writer, error) {
	return NewWriterWithCodecAndLossy(path, windowDurationMs, codec, eegcodec.LossyCodecNone)
}

// NewWriterWithCodecAndLossy creates a writer with optional transform-based lossy encoding (DWT/DCT/UV).
func NewWriterWithCodecAndLossy(path string, windowDurationMs uint32, codec eegcodec.BlockCodec, lossy eegcodec.LossyCodec) (*Writer, error) {
	return NewWriterWithCodecLossyParams(path, windowDurationMs, codec, lossy, eegcodec.DefaultLossyParams())
}

// NewWriterWithCodecLossyParams creates a writer with explicit lossy parameters (e.g. UVPrecision).
func NewWriterWithCodecLossyParams(path string, windowDurationMs uint32, codec eegcodec.BlockCodec, lossy eegcodec.LossyCodec, params eegcodec.LossyParams) (*Writer, error) {
	return NewWriterWithCodecLossyParamsAndSegmentDuration(path, windowDurationMs, codec, lossy, params, domain.DefaultSegmentDurationSec)
}

func NewWriterWithCodecLossyParamsAndSegmentDuration(path string, windowDurationMs uint32, codec eegcodec.BlockCodec, lossy eegcodec.LossyCodec, params eegcodec.LossyParams, segmentDurationSec float64) (*Writer, error) {
	return newWriter(path, windowDurationMs, codec, lossy, params, segmentDurationSec)
}

func newWriter(path string, windowDurationMs uint32, codec eegcodec.BlockCodec, lossy eegcodec.LossyCodec, params eegcodec.LossyParams, segmentDurationSec float64) (*Writer, error) {
	writerLogger.Debug("creating sstable writer", "path", path)
	file, err := os.Create(path)
	if err != nil {
		writerLogger.Error("create sstable file failed", "path", path, "err", err)
		return nil, fmt.Errorf("create sstable file: %w", err)
	}

	if params == (eegcodec.LossyParams{}) {
		params = eegcodec.DefaultLossyParams()
	}
	if segmentDurationSec <= 0 {
		segmentDurationSec = domain.DefaultSegmentDurationSec
	}
	var selector *eegcodec.AdaptiveSelector
	if eegcodec.IsAdaptiveBlockCodec(codec) {
		selector = eegcodec.NewAdaptiveSelector(segmentDurationSec, codec)
	}
	w := &Writer{
		canIndexBlockTime:       true,
		path:                    path,
		file:                    file,
		blockEntries:            make([]BlockIndexEntry, 0),
		channelEntries:          make([]ChannelIndexEntry, 0),
		blockCodec:              codec,
		lossyCodec:              lossy,
		lossyParams:             params,
		segmentDurationSec:      segmentDurationSec,
		adaptiveSelector:        selector,
		chunkAdaptiveSelectors:  make(map[uint16]*lockedAdaptiveSelector),
		sharedHuffmanModels:     make(map[uint16]sharedHuffmanModelEntry),
		sharedHuffmanModelsUsed: make(map[uint32]bool),
	}
	w.header.MinSampleIndex = ^uint64(0) // sentinel: first block may start at sample index 0

	// Reserve space for header (will be rewritten at close)
	w.header.WindowDurationMs = windowDurationMs
	if w.header.WindowDurationMs == 0 {
		w.header.WindowDurationMs = domain.DefaultWindowDurationMs
	}
	copy(w.header.Magic[:], domain.SSTableMagic)
	w.header.Version = domain.SSTableVersion
	headerBuf := w.header.Serialize()
	if _, err := file.Write(headerBuf); err != nil {
		file.Close()
		writerLogger.Error("write header failed", "path", path, "err", err)
		return nil, fmt.Errorf("write header: %w", err)
	}
	w.currentOffset = int64(len(headerBuf))

	return w, nil
}

// WriteChannelDirectory writes the channel definition directory
func (w *Writer) WriteChannelDirectory(channels []domain.ChannelDef) error {
	if w.file == nil {
		return os.ErrClosed
	}
	if w.channels != nil {
		return fmt.Errorf("channel directory already written")
	}
	w.channels = channels
	w.channelSlots = make(map[uint16]int, len(channels))
	w.channelEntries = make([]ChannelIndexEntry, len(channels))
	w.channelRuns = make([][]domain.IndexRange, len(channels))
	directory := make([]byte, 0, len(channels)*ChannelDirectoryEntrySize)
	for i, channel := range channels {
		w.channelSlots[channel.ChannelID] = i
		w.channelEntries[i].ChannelID = channel.ChannelID
		if w.adaptiveSelector != nil {
			w.chunkAdaptiveSelectors[channel.ChannelID] = &lockedAdaptiveSelector{
				selector: eegcodec.NewAdaptiveSelector(w.segmentDurationSec, w.blockCodec),
			}
		}
		directory = append(directory, SerializeChannelDef(channel)...)
	}
	w.header.NumChannels = uint16(len(channels))
	w.header.ChannelDirOffset = uint64(w.currentOffset)
	if _, err := w.file.Write(directory); err != nil {
		return fmt.Errorf("write channel directory: %w", err)
	}
	w.currentOffset += int64(len(directory))
	w.header.DataBlocksOffset = uint64(w.currentOffset)

	writerLogger.Debug("channel directory written", "channels", len(channels))
	return nil
}

// WriteBlock writes a planning interval as one or more physical blocks.
// windowStartOffsetUS is the window start relative to Study T0, in microseconds.
func (w *Writer) WriteBlock(windowStartOffsetUS int64, chunks []domain.ColumnChunk) error {
	if w.file == nil {
		return os.ErrClosed
	}
	if w.channels == nil {
		return fmt.Errorf("channel directory must be written before blocks")
	}

	if w.header.Flags&domain.FileFlagDynamicWindows != 0 {
		return w.writeDynamic(windowStartOffsetUS, chunks)
	}
	return w.writePhysicalBlock(windowStartOffsetUS, w.header.WindowDurationMs, chunks)
}

func (w *Writer) writePhysicalBlock(start int64, duration uint32, chunks []domain.ColumnChunk) error {
	prior := w.bundleHistory
	data, err := w.encodeBlock(start, duration, chunks)
	if err != nil {
		return err
	}
	if err = w.appendBlock(start, chunks, data); err != nil {
		w.bundleHistory = prior
	}
	return err
}

func (w *Writer) encodeBlock(windowStartOffsetUS int64, duration uint32, chunks []domain.ColumnChunk) (encodedBlock, error) {
	var block encodedBlock
	numChunks := uint32(len(chunks))
	blockData, hasBundle, err := w.assembleBlockWithOffers(windowStartOffsetUS, chunks, &block.offers)
	if err != nil {
		return encodedBlock{}, fmt.Errorf("assemble block: %w", err)
	}
	blockHeader := BlockHeader{
		WindowStartOffsetUS: windowStartOffsetUS,
		WindowDurationMs:    duration,
		NumChunks:           numChunks,
		ChunkBitmapBytes:    uint16((len(w.channels) + 7) / 8),
		BlockDataSize:       uint32(len(blockData) - BlockHeaderSize),
	}
	if hasBundle {
		blockHeader.Flags = blockFlagHasBundle
	}
	blockHeader.serializeInto(blockData[:BlockHeaderSize])
	var footer [BlockFooterSize]byte
	binary.LittleEndian.PutUint32(footer[:], crc32.ChecksumIEEE(blockData))
	blockData = append(blockData, footer[:]...)

	block.data = blockData
	return block, nil
}

func (w *Writer) appendBlock(windowStartOffsetUS int64, chunks []domain.ColumnChunk, block encodedBlock) error {
	if err := w.queueModelBlock(block); err != nil {
		return err
	}
	blockData := block.data
	blockOffset := w.currentOffset
	numChunks := uint32(len(chunks))
	blockSize := len(blockData)
	w.currentOffset += int64(blockSize)

	// Compute the per-channel sample-index coverage of this block. For
	// time-aligned files the physical block key is time, not a sample index.
	minIndex := ^uint64(0)
	var maxIndex uint64
	windowUS := uint64(w.header.WindowDurationMs) * 1000
	timeOffset := uint64(windowStartOffsetUS)
	unit := windowUS
	if w.header.Flags&domain.FileFlagDynamicWindows != 0 {
		unit = 1000
	}
	ordinal := timeOffset / unit
	if w.canIndexBlockTime && (windowStartOffsetUS < 0 || timeOffset%unit != 0 || ordinal > uint64(^uint32(0)) ||
		(w.blockCount > 0 && ordinal < uint64(w.blockEntries[w.blockCount-1].Reserved))) {
		w.canIndexBlockTime = false
	}
	for _, chunk := range chunks {
		n := uint64(domain.ColumnChunkCount(chunk))
		end := chunk.StartIndex + n
		if n > 0 {
			minIndex = min(minIndex, chunk.StartIndex)
			maxIndex = max(maxIndex, end)
		}

		slot, ok := w.channelSlots[chunk.ChannelID]
		if !ok {
			w.canIndexBlockTime = false
			continue
		}
		if w.canIndexBlockTime && end > blockseg.FirstSampleAtOrAfterTime(timeOffset+windowUS, w.channels[slot].SampleRate) {
			w.canIndexBlockTime = false
		}
		entry := &w.channelEntries[slot]
		if entry.NumBlocks == 0 {
			entry.FirstBlockIdx = uint32(w.blockCount)
			entry.MinSampleIndex = chunk.StartIndex
		}
		entry.NumBlocks++
		entry.TotalSamples += n
		entry.MinSampleIndex = min(entry.MinSampleIndex, chunk.StartIndex)
		entry.MaxSampleIndex = max(entry.MaxSampleIndex, end)
		if n > 0 {
			w.channelRuns[slot] = appendCoverage(w.channelRuns[slot], domain.IndexRange{Start: chunk.StartIndex, End: end})
		}
	}

	var windowOrdinal uint32
	if w.canIndexBlockTime {
		windowOrdinal = uint32(ordinal)
	}
	w.blockEntries = append(w.blockEntries, BlockIndexEntry{
		MinSampleIndex: minIndex,
		MaxSampleIndex: maxIndex,
		Offset:         uint64(blockOffset),
		Size:           uint32(blockSize),
		Reserved:       windowOrdinal,
	})

	w.blockCount++

	// Update file header min/max index
	if minIndex < w.header.MinSampleIndex {
		w.header.MinSampleIndex = minIndex
	}
	if maxIndex > w.header.MaxSampleIndex {
		w.header.MaxSampleIndex = maxIndex
	}

	writerLogger.Debug("block written", "window_start_offset_us", windowStartOffsetUS, "chunks", numChunks, "size", blockSize)
	return nil
}

func (w *Writer) encodeChunk(chunk domain.ColumnChunk, windowStartOffsetUS int64) ([]byte, []byte, eegcodec.AdaptiveProfile, error) {
	return w.encodeChunkWithOffer(chunk, windowStartOffsetUS, nil)
}

func (w *Writer) encodeChunkWithOffer(chunk domain.ColumnChunk, windowStartOffsetUS int64, offer *[]byte) ([]byte, []byte, eegcodec.AdaptiveProfile, error) {
	codec := w.blockCodec
	definition := w.channelDefinition(chunk.ChannelID)
	selector := w.adaptiveSelector
	if channelSelector, ok := w.chunkAdaptiveSelectors[chunk.ChannelID]; ok {
		channelSelector.mu.Lock()
		defer channelSelector.mu.Unlock()
		selector = channelSelector.selector
	}
	compressed, algo, numSamples, _, profile, err := encodeChunkPayloadAdaptive(
		chunk, codec, definition.SampleRate, w.segmentDurationSec, definition.Unit, w.lossyCodec, w.lossyParams, selector, uint64(chunk.ChannelID), definition.ScaleFactor, definition.Offset,
	)
	if err != nil {
		return nil, nil, eegcodec.AdaptiveProfile{}, err
	}
	if cuts := w.localCuts[chunk.ChannelID]; len(cuts) > 0 && w.lossyCodec == eegcodec.LossyCodecNone {
		if candidate := w.encodeSegments(chunk, definition, cuts, len(compressed)); candidate != nil {
			compressed, algo = candidate, segmentedAlgo
		}
	}
	if w.columnarFrameDurationSec > 0 {
		candidate, candidateErr := w.tryColumnar(chunk)
		if candidateErr != nil {
			return nil, nil, eegcodec.AdaptiveProfile{}, candidateErr
		}
		if candidate != nil && len(candidate) < len(compressed) {
			compressed, algo = candidate, wire.AlgoColumnar
		}
	}
	if w.sharedHuffmanFrameDurationSec > 0 {
		candidate, candidateAlgo, encodeErr := w.trySharedHuffman(chunk)
		if encodeErr != nil {
			return nil, nil, eegcodec.AdaptiveProfile{}, encodeErr
		}
		candidateCost := len(candidate)
		if candidate != nil && candidateAlgo == wire.AlgoSharedHuffmanRef {
			entry := w.sharedHuffmanModels[chunk.ChannelID]
			// Usage changes only after all parallel chunk encoders finish.
			if !w.sharedHuffmanModelsUsed[entry.id] {
				candidateCost += modelEntryBytes + len(entry.data)
				if len(w.sharedHuffmanModelsUsed) == 0 {
					candidateCost += modelTableBytes
				}
				if offer != nil && len(candidate) < len(compressed) && candidateCost >= len(compressed) {
					*offer = candidate
				}
			}
		}
		if candidate != nil && candidateCost < len(compressed) {
			compressed, algo = candidate, candidateAlgo
		}
	}

	// Store the chunk's sample offset relative to this channel's first sample in
	// the storage window so mixed-rate or sparse data can recover StartIndex.
	sampleStartOffsetInWindow, err := w.sampleStartOffsetInWindow(chunk, windowStartOffsetUS)
	if err != nil {
		return nil, nil, eegcodec.AdaptiveProfile{}, err
	}

	header := ChunkHeader{
		ChannelID:                 chunk.ChannelID,
		DataType:                  chunk.DataType,
		CompressAlgo:              uint8(algo),
		NumSamples:                numSamples,
		CompressedSize:            uint32(len(compressed)),
		SampleStartOffsetInWindow: sampleStartOffsetInWindow,
	}

	return sealChunkHeader(header, compressed), compressed, profile, nil
}

func (w *Writer) sampleStartOffsetInWindow(chunk domain.ColumnChunk, windowStartOffsetUS int64) (uint32, error) {
	if windowStartOffsetUS < 0 {
		return 0, fmt.Errorf("negative window start offset: %d", windowStartOffsetUS)
	}
	base := blockseg.FirstSampleAtOrAfterTime(uint64(windowStartOffsetUS), w.sampleRateForChannel(chunk.ChannelID))
	if chunk.StartIndex < base {
		return 0, fmt.Errorf("chunk %d starts before block base %d", chunk.ChannelID, base)
	}
	if uint64(domain.ColumnChunkCount(chunk)) > ^uint64(0)-chunk.StartIndex {
		return 0, fmt.Errorf("chunk %d sample range exceeds uint64", chunk.ChannelID)
	}
	offset := chunk.StartIndex - base
	if offset > uint64(^uint32(0)) {
		return 0, fmt.Errorf("chunk %d start offset %d exceeds uint32", chunk.ChannelID, offset)
	}
	return uint32(offset), nil
}

func (w *Writer) sampleRateForChannel(channelID uint16) float64 {
	return w.channelDefinition(channelID).SampleRate
}

func (w *Writer) channelDefinition(channelID uint16) domain.ChannelDef {
	if slot, ok := w.channelSlots[channelID]; ok {
		return w.channels[slot]
	}
	return domain.ChannelDef{Unit: "uV"}
}

func sealChunkHeader(header ChunkHeader, payload []byte) []byte {
	data := header.Serialize()
	checksum := crc32.Update(crc32.ChecksumIEEE(data), crc32.IEEETable, payload)
	binary.LittleEndian.PutUint16(data[chunkCRCOffset:], uint16(checksum))
	return data
}

// Close finalizes the SSTable file by writing indexes and footer
func (w *Writer) Close() (err error) {
	defer logging.StartTimer(writerLogger, "finalize", "path", w.path)()
	if w.file == nil {
		return nil
	}

	// Closing is terminal even if an index write or sync fails.
	defer func() {
		closeErr := w.file.Close()
		w.file = nil
		if err == nil {
			err = closeErr
		}
	}()
	if err := w.flushModelBatch(); err != nil {
		return err
	}
	writerLogger.Debug("finalizing sstable", "path", w.path, "blocks", w.blockCount)

	indexBytes := len(w.blockEntries)*BlockIndexEntrySize + len(w.channelEntries)*ChannelIndexEntrySize
	indexWriter := bufio.NewWriterSize(w.file, min(64<<10, max(indexBytes, 1)))
	blockIndexOffset := w.currentOffset
	var blockIndexBuf [BlockIndexEntrySize]byte
	for i := range w.blockEntries {
		w.blockEntries[i].serializeInto(blockIndexBuf[:])
		if _, err := indexWriter.Write(blockIndexBuf[:]); err != nil {
			return fmt.Errorf("write block index: %w", err)
		}
		w.currentOffset += BlockIndexEntrySize
	}

	channelIndexOffset := w.currentOffset
	var channelIndexBuf [ChannelIndexEntrySize]byte
	for i := range w.channelEntries {
		w.channelEntries[i].serializeInto(channelIndexBuf[:])
		if _, err := indexWriter.Write(channelIndexBuf[:]); err != nil {
			return fmt.Errorf("write channel index: %w", err)
		}
		w.currentOffset += ChannelIndexEntrySize
	}
	if err := indexWriter.Flush(); err != nil {
		return fmt.Errorf("flush indexes: %w", err)
	}

	modelOffset := uint64(0)
	if modelData, err := w.modelDirectory(); err != nil {
		return fmt.Errorf("serialize shared Huffman models: %w", err)
	} else if len(modelData) > 0 {
		modelOffset = uint64(w.currentOffset)
		if _, err := w.file.Write(modelData); err != nil {
			return fmt.Errorf("write shared Huffman models: %w", err)
		}
		w.currentOffset += int64(len(modelData))
		w.header.Flags |= domain.FileFlagExtendedMeta
	}

	// Write per-channel Bloom filters
	bloomOffset := uint64(0)
	bloomTable := buildChannelBloomTable(w.channelEntries, w.channelRuns)
	if bloomData := serializeChannelBloomTable(bloomTable); len(bloomData) > 0 {
		bloomOffset = uint64(w.currentOffset)
		if _, err := w.file.Write(bloomData); err != nil {
			writerLogger.Error("write bloom filters failed", "err", err)
			return fmt.Errorf("write bloom filters: %w", err)
		}
		w.currentOffset += int64(len(bloomData))
	}

	// Write Footer
	footer := FileFooter{
		BlockIndexOffset:   uint64(blockIndexOffset),
		ChannelIndexOffset: uint64(channelIndexOffset),
		EventIndexOffset:   modelOffset,
		BloomFilterOffset:  bloomOffset,
	}
	if _, err := w.file.Write(footer.Serialize()); err != nil {
		writerLogger.Error("write footer failed", "err", err)
		return fmt.Errorf("write footer: %w", err)
	}
	w.currentOffset += FileFooterSize

	// Update and rewrite header
	w.header.NumBlocks = uint32(len(w.blockEntries))
	if w.canIndexBlockTime && w.blockCount > 0 {
		if w.header.Flags&domain.FileFlagDynamicWindows != 0 {
			w.header.Flags |= domain.FileFlagMillisecondIndex
		} else {
			w.header.Flags |= domain.FileFlagBlockTimeIndex
		}
	}
	w.header.HeaderCRC32 = w.header.ComputeCRC()

	if _, err := w.file.Seek(0, 0); err != nil {
		writerLogger.Error("seek to header failed", "err", err)
		return fmt.Errorf("seek to header: %w", err)
	}
	if _, err := w.file.Write(w.header.Serialize()); err != nil {
		writerLogger.Error("rewrite header failed", "err", err)
		return fmt.Errorf("rewrite header: %w", err)
	}

	if err := w.file.Sync(); err != nil {
		writerLogger.Error("sync file failed", "path", w.path, "err", err)
		return fmt.Errorf("sync file: %w", err)
	}

	writerLogger.Info("sstable finalized", "path", w.path, "blocks", w.blockCount, "channels", len(w.channels), "size", w.currentOffset)
	return nil
}

// Path returns the file path
func (w *Writer) Path() string {
	return w.path
}

// BlockCount returns number of blocks written
func (w *Writer) BlockCount() int {
	return w.blockCount
}

// EstimatedSize includes pending model trials at their baseline size, excluding indexes/footer.
func (w *Writer) EstimatedSize() int64 {
	return w.currentOffset
}

func (w *Writer) modelDirectory() ([]byte, error) {
	usedModels := make(map[uint16]sharedHuffmanModelEntry)
	for channelID, entry := range w.sharedHuffmanModels {
		if w.sharedHuffmanModelsUsed[entry.id] {
			usedModels[channelID] = entry
		}
	}
	return serializeSharedHuffmanModels(usedModels)
}
