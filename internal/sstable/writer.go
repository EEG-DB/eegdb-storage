package sstable

import (
	"fmt"
	"hash/crc32"
	"os"
	"sync"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb-codec/pkg/wire"
	"github.com/eegdb/eegdb-storage/internal/domain"
	"github.com/eegdb/eegdb-storage/internal/logging"
	"github.com/eegdb/eegdb-storage/internal/sstable/blockseg"
)

var writerLogger = logging.L("sstable.writer")

// Writer writes SSTable files
type Writer struct {
	path                          string
	file                          *os.File
	header                        FileHeader
	channels                      []domain.ChannelDef
	blockEntries                  []BlockIndexEntry
	channelEntries                []ChannelIndexEntry
	blockChannels                 map[int][]uint16 // block index → channel IDs present
	blockCount                    int
	firstBlockOffset              int64
	currentOffset                 int64
	blockCodec                    eegcodec.BlockCodec
	lossyCodec                    eegcodec.LossyCodec
	lossyParams                   eegcodec.LossyParams
	segmentDurationSec            float64
	adaptiveSelector              *eegcodec.AdaptiveSelector
	chunkAdaptiveSelectors        map[uint16]*lockedAdaptiveSelector
	sharedHuffmanFrameDurationSec float64
	sharedHuffmanModels           map[uint16]sharedHuffmanModelEntry
	sharedHuffmanModelsMu         sync.Mutex
	sharedHuffmanModelsUsed       map[uint32]bool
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
		path:                    path,
		file:                    file,
		blockEntries:            make([]BlockIndexEntry, 0),
		channelEntries:          make([]ChannelIndexEntry, 0),
		blockChannels:           make(map[int][]uint16),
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
	if w.channels != nil {
		return fmt.Errorf("channel directory already written")
	}
	w.channels = channels
	for _, channel := range channels {
		if eegcodec.IsAdaptiveBlockCodec(w.blockCodec) {
			w.chunkAdaptiveSelectors[channel.ChannelID] = &lockedAdaptiveSelector{
				selector: eegcodec.NewAdaptiveSelector(w.segmentDurationSec, w.blockCodec),
			}
		}
	}
	w.header.NumChannels = uint16(len(channels))
	w.header.ChannelDirOffset = uint64(w.currentOffset)

	for _, ch := range channels {
		data := SerializeChannelDef(ch)
		if _, err := w.file.Write(data); err != nil {
			writerLogger.Error("write channel def failed", "label", ch.Label, "err", err)
			return fmt.Errorf("write channel def: %w", err)
		}
		w.currentOffset += int64(len(data))
	}

	w.header.DataBlocksOffset = uint64(w.currentOffset)
	w.firstBlockOffset = w.currentOffset

	// Initialize channel index entries
	for _, ch := range channels {
		w.channelEntries = append(w.channelEntries, ChannelIndexEntry{
			ChannelID:     ch.ChannelID,
			FirstBlockIdx: 0,
			NumBlocks:     0,
			TotalSamples:  0,
			DataSize:      0,
		})
	}

	writerLogger.Debug("channel directory written", "channels", len(channels))
	return nil
}

// WriteBlock writes one physical block for a storage window.
// windowStartOffsetUS is the window start relative to Study T0, in microseconds.
func (w *Writer) WriteBlock(windowStartOffsetUS int64, chunks []domain.ColumnChunk) error {
	if w.channels == nil {
		return fmt.Errorf("channel directory must be written before blocks")
	}

	blockOffset := w.currentOffset
	numChunks := uint32(len(chunks))

	// Build dynamic chunk bitmap: supports 64/128/256+ channels.
	bitmapBytes := (len(w.channels) + 7) / 8
	chunkBitmap := make([]byte, bitmapBytes)
	for _, chunk := range chunks {
		bit := int(chunk.ChannelID)
		if bit < bitmapBytes*8 {
			chunkBitmap[bit/8] |= 1 << uint(bit%8)
		}
	}

	// Prepare block data (header + chunks [+ optional bundle] + footer)
	blockData := make([]byte, 0, 4096)

	blockBody, hasBundle, err := w.assembleBlockData(windowStartOffsetUS, chunks)
	if err != nil {
		writerLogger.Error("assemble block failed", "window_start_offset_us", windowStartOffsetUS, "err", err)
		return fmt.Errorf("assemble block: %w", err)
	}

	blockHeader := BlockHeader{
		WindowStartOffsetUS: windowStartOffsetUS,
		WindowDurationMs:    w.header.WindowDurationMs,
		NumChunks:           numChunks,
		ChunkBitmapBytes:    uint16(len(chunkBitmap)),
		BlockDataSize:       uint32(len(blockBody)),
	}
	if hasBundle {
		blockHeader.Reserved2 = blockFlagHasBundle
	}

	// Serialize block header + body (bitmap, chunks, optional bundle)
	blockData = append(blockData, blockHeader.Serialize()...)
	blockData = append(blockData, blockBody...)

	// Block footer: CRC32 + padding
	blockCRC := crc32.ChecksumIEEE(blockData)
	footerBuf := make([]byte, 8)
	writeUint32(footerBuf[0:4], blockCRC)
	// Padding already zero
	blockData = append(blockData, footerBuf...)

	// Write block
	if _, err := w.file.Write(blockData); err != nil {
		writerLogger.Error("write block failed", "window_start_offset_us", windowStartOffsetUS, "err", err)
		return fmt.Errorf("write block: %w", err)
	}

	blockSize := len(blockData)
	w.currentOffset += int64(blockSize)

	// Compute the per-channel sample-index coverage of this block. For
	// time-aligned files the physical block key is time, not a sample index.
	minIndex := ^uint64(0)
	var maxIndex uint64
	for _, chunk := range chunks {
		if n := domain.ColumnChunkCount(chunk); n > 0 {
			if chunk.StartIndex < minIndex {
				minIndex = chunk.StartIndex
			}
			chunkEnd := chunk.StartIndex + uint64(n)
			if chunkEnd > maxIndex {
				maxIndex = chunkEnd
			}
		}
	}

	// Record block index entry
	w.blockEntries = append(w.blockEntries, BlockIndexEntry{
		MinSampleIndex: minIndex,
		MaxSampleIndex: maxIndex,
		Offset:         uint64(blockOffset),
		Size:           uint32(blockSize),
	})

	blockChIDs := make([]uint16, 0, len(chunks))
	for _, chunk := range chunks {
		blockChIDs = append(blockChIDs, chunk.ChannelID)
	}
	w.blockChannels[w.blockCount] = blockChIDs

	// Update channel index entries
	for _, chunk := range chunks {
		for i := range w.channelEntries {
			if w.channelEntries[i].ChannelID == chunk.ChannelID {
				if w.channelEntries[i].NumBlocks == 0 {
					w.channelEntries[i].FirstBlockIdx = uint32(w.blockCount)
					w.channelEntries[i].MinSampleIndex = chunk.StartIndex
				}
				w.channelEntries[i].NumBlocks++
				w.channelEntries[i].TotalSamples += uint64(domain.ColumnChunkCount(chunk))
				chunkEnd := chunk.StartIndex + uint64(domain.ColumnChunkCount(chunk))
				if chunkEnd > w.channelEntries[i].MaxSampleIndex {
					w.channelEntries[i].MaxSampleIndex = chunkEnd
				}
				// DataSize will be updated later with actual compressed size
				break
			}
		}
	}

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
	codec := w.blockCodec
	scale, offset := w.floatMappingForChannel(chunk.ChannelID)
	selector := w.adaptiveSelector
	if channelSelector, ok := w.chunkAdaptiveSelectors[chunk.ChannelID]; ok {
		channelSelector.mu.Lock()
		defer channelSelector.mu.Unlock()
		selector = channelSelector.selector
	}
	compressed, algo, numSamples, uncompressedSize, profile, err := encodeChunkPayloadAdaptive(
		chunk, codec, w.sampleRateForChannel(chunk.ChannelID), w.segmentDurationSec, w.unitForChannel(chunk.ChannelID), w.lossyCodec, w.lossyParams, selector, uint64(chunk.ChannelID), scale, offset,
	)
	if err != nil {
		return nil, nil, eegcodec.AdaptiveProfile{}, err
	}
	if w.sharedHuffmanFrameDurationSec > 0 {
		candidate, candidateAlgo, encodeErr := w.trySharedHuffman(chunk)
		if encodeErr != nil {
			return nil, nil, eegcodec.AdaptiveProfile{}, encodeErr
		}
		candidateCost := len(candidate)
		if candidate != nil && candidateAlgo == wire.AlgoSharedHuffmanRef {
			modelID, idErr := eegcodec.ReferencedSharedHuffmanModelID(candidate)
			if idErr != nil {
				return nil, nil, eegcodec.AdaptiveProfile{}, idErr
			}
			w.sharedHuffmanModelsMu.Lock()
			used := w.sharedHuffmanModelsUsed[modelID]
			w.sharedHuffmanModelsMu.Unlock()
			if !used {
				if entry, ok := w.sharedHuffmanModels[chunk.ChannelID]; ok {
					candidateCost += len(entry.data) + 24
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
		UncompressedSize:          uncompressedSize,
		SampleStartOffsetInWindow: sampleStartOffsetInWindow,
		TimestampEncoding:         0, // implicit timestamps
	}

	// Compute CRC16 of header + data
	data := append(header.Serialize(), compressed...)
	header.ChunkCRC16 = uint16(crc32.ChecksumIEEE(data) & 0xFFFF)

	return header.Serialize(), compressed, profile, nil
}

func (w *Writer) sampleStartOffsetInWindow(chunk domain.ColumnChunk, windowStartOffsetUS int64) (uint32, error) {
	if windowStartOffsetUS < 0 {
		return 0, fmt.Errorf("negative window start offset: %d", windowStartOffsetUS)
	}
	base := blockseg.FirstSampleAtOrAfterTime(uint64(windowStartOffsetUS), w.sampleRateForChannel(chunk.ChannelID))
	if chunk.StartIndex < base {
		return 0, fmt.Errorf("chunk %d starts before block base %d", chunk.ChannelID, base)
	}
	offset := chunk.StartIndex - base
	if offset > uint64(^uint32(0)) {
		return 0, fmt.Errorf("chunk %d start offset %d exceeds uint32", chunk.ChannelID, offset)
	}
	return uint32(offset), nil
}

func (w *Writer) sampleRateForChannel(channelID uint16) float64 {
	for _, ch := range w.channels {
		if ch.ChannelID == channelID {
			return ch.SampleRate
		}
	}
	return 0
}

func (w *Writer) unitForChannel(channelID uint16) string {
	for _, ch := range w.channels {
		if ch.ChannelID == channelID {
			return ch.Unit
		}
	}
	return "uV"
}

func (w *Writer) floatMappingForChannel(channelID uint16) (float64, float64) {
	for _, channel := range w.channels {
		if channel.ChannelID == channelID {
			return channel.ScaleFactor, channel.Offset
		}
	}
	return 0, 0
}

// Close finalizes the SSTable file by writing indexes and footer
func (w *Writer) Close() error {
	defer logging.StartTimer(writerLogger, "finalize", "path", w.path)()
	if w.file == nil {
		return nil
	}

	writerLogger.Debug("finalizing sstable", "path", w.path, "blocks", w.blockCount)

	// Write Block Index
	blockIndexOffset := w.currentOffset
	for _, entry := range w.blockEntries {
		if _, err := w.file.Write(entry.Serialize()); err != nil {
			writerLogger.Error("write block index failed", "err", err)
			return fmt.Errorf("write block index: %w", err)
		}
		w.currentOffset += BlockIndexEntrySize
	}

	// Write Channel Index
	channelIndexOffset := w.currentOffset
	for _, entry := range w.channelEntries {
		if _, err := w.file.Write(entry.Serialize()); err != nil {
			writerLogger.Error("write channel index failed", "err", err)
			return fmt.Errorf("write channel index: %w", err)
		}
		w.currentOffset += ChannelIndexEntrySize
	}

	// Write per-channel Bloom filters
	modelOffset := uint64(0)
	usedModels := make(map[uint16]sharedHuffmanModelEntry)
	for channelID, entry := range w.sharedHuffmanModels {
		if w.sharedHuffmanModelsUsed[entry.id] {
			usedModels[channelID] = entry
		}
	}
	if modelData, err := serializeSharedHuffmanModels(usedModels); err != nil {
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
	bloomTable := buildChannelBloomTable(w.blockEntries, w.channelEntries, w.blockChannels)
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

	// Update and rewrite header
	w.header.NumBlocks = uint32(len(w.blockEntries))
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
	return w.file.Close()
}

// Path returns the file path
func (w *Writer) Path() string {
	return w.path
}

// BlockCount returns number of blocks written
func (w *Writer) BlockCount() int {
	return w.blockCount
}

// EstimatedSize returns bytes written so far, excluding final indexes/footer.
func (w *Writer) EstimatedSize() int64 {
	return w.currentOffset
}

func writeUint32(buf []byte, v uint32) {
	buf[0] = byte(v)
	buf[1] = byte(v >> 8)
	buf[2] = byte(v >> 16)
	buf[3] = byte(v >> 24)
}
