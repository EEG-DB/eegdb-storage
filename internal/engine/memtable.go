package engine

import (
	"cmp"
	"fmt"
	"slices"
	"sort"
	"sync"
	"time"
	"unsafe"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/logging"
	"github.com/EEG-DB/eegdb-storage/internal/sstable"
	"github.com/EEG-DB/eegdb-storage/internal/sstable/blockseg"
)

var memtableLogger = logging.L("memtable")

// MemTableRecord is a single sample in memory.
// Uses SampleIndex (per-channel, 0-based) instead of Timestamp for positioning.
type MemTableRecord struct {
	ChannelID   uint16
	SampleIndex uint64 // per-channel sample index (0-based)
	Value       int16
	writeOrder  uint64
}

const memTableRecordBytes = int64(unsafe.Sizeof(MemTableRecord{}))

// MemTable holds in-memory data before flushing to SSTable
type MemTable struct {
	studyID    string
	records    map[uint16][]MemTableRecord // channelID -> sorted records
	typed      map[uint16]*TypedBatchSkipList
	mu         sync.RWMutex
	size       int64 // approximate size in bytes
	maxSize    int64
	createdAt  time.Time
	minIndex   uint64
	maxIndex   uint64
	hasData    bool
	nextIndex  map[uint16]uint64 // channelID -> next expected sample index
	writeOrder uint64
}

// NewMemTable creates a new MemTable for a study
func NewMemTable(studyID string, maxSize int64) *MemTable {
	memtableLogger.Debug("creating memtable", "study_id", studyID, "max_size", maxSize)
	return &MemTable{
		studyID:   studyID,
		records:   make(map[uint16][]MemTableRecord),
		typed:     make(map[uint16]*TypedBatchSkipList),
		maxSize:   maxSize,
		createdAt: time.Now(),
		minIndex:  0,
		maxIndex:  0,
		nextIndex: make(map[uint16]uint64),
	}
}

// Write adds a single sample at an explicit zero-based index.
func (mt *MemTable) Write(channelID uint16, sampleIndex uint64, value int16) {
	mt.mu.Lock()
	defer mt.mu.Unlock()
	mt.writeAtLocked(channelID, sampleIndex, value)
}

func (mt *MemTable) writeAtLocked(channelID uint16, sampleIndex uint64, value int16) {
	mt.writeOrder++
	mt.nextIndex[channelID] = sampleIndex + 1

	rec := MemTableRecord{
		ChannelID:   channelID,
		SampleIndex: sampleIndex,
		Value:       value,
		writeOrder:  mt.writeOrder,
	}

	records := mt.records[channelID]
	mt.records[channelID] = append(records, rec)
	mt.size += int64(cap(mt.records[channelID])-cap(records)) * memTableRecordBytes

	if !mt.hasData || sampleIndex < mt.minIndex {
		mt.minIndex = sampleIndex
	}
	if sampleIndex > mt.maxIndex {
		mt.maxIndex = sampleIndex
	}
	mt.hasData = true
}

// WriteBatch adds multiple samples with explicit indices.
func (mt *MemTable) WriteBatch(channelID uint16, sampleIndices []uint64, values []int16) error {
	if len(sampleIndices) != len(values) {
		return fmt.Errorf("sampleIndices and values length mismatch")
	}

	mt.mu.Lock()
	defer mt.mu.Unlock()

	if len(sampleIndices) == 0 {
		return nil
	}
	records := mt.records[channelID]
	grown := slices.Grow(records, len(values))
	mt.size += int64(cap(grown)-cap(records)) * memTableRecordBytes
	for i := range sampleIndices {
		mt.writeOrder++
		rec := MemTableRecord{
			ChannelID:   channelID,
			SampleIndex: sampleIndices[i],
			Value:       values[i],
			writeOrder:  mt.writeOrder,
		}
		grown = append(grown, rec)

		if !mt.hasData || sampleIndices[i] < mt.minIndex {
			mt.minIndex = sampleIndices[i]
		}
		if sampleIndices[i] > mt.maxIndex {
			mt.maxIndex = sampleIndices[i]
		}
		mt.hasData = true
	}

	mt.records[channelID] = grown
	lastIdx := sampleIndices[len(sampleIndices)-1]
	if lastIdx+1 > mt.nextIndex[channelID] {
		mt.nextIndex[channelID] = lastIdx + 1
	}

	return nil
}

// WriteTypedContinuous appends a contiguous typed batch (float32 etc.).
func (mt *MemTable) WriteTypedContinuous(channelID uint16, startIndex uint64, dataType uint8, data interface{}) error {
	mt.mu.Lock()
	defer mt.mu.Unlock()

	return mt.writeTypedLocked(channelID, startIndex, dataType, data)
}

func (mt *MemTable) writeTypedLocked(channelID uint16, startIndex uint64, dataType uint8, data any) error {
	tb, ok := mt.typed[channelID]
	if !ok {
		tb = NewTypedBatchSkipList()
		mt.typed[channelID] = tb
	}
	mt.writeOrder++
	oldBytes, newBytes, err := tb.insertAtOrder(startIndex, dataType, data, mt.writeOrder)
	if err != nil {
		return err
	}
	mt.size += newBytes - oldBytes
	added := typedValueCount(dataType, data)
	last := startIndex + uint64(added) - 1
	if last > mt.maxIndex {
		mt.maxIndex = last
	}
	if !mt.hasData || startIndex < mt.minIndex {
		mt.minIndex = startIndex
	}
	if added > 0 && startIndex+uint64(added) > mt.nextIndex[channelID] {
		mt.nextIndex[channelID] = startIndex + uint64(added)
	}
	mt.hasData = true
	return nil
}

// ReadTypedFloat32Range reads float32 from in-memory typed buffer.
func (mt *MemTable) ReadTypedFloat32Range(channelID uint16, startIndex, endIndex uint64) []float32 {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	return readTypedRuns(mt.typed[channelID], startIndex, endIndex, func(b *TypedChannelBuffer, start, end uint64) []float32 { return b.ReadFloat32ByIndex(start, end) })
}

// ReadTypedInt24Range reads int24 from in-memory typed buffer.
func (mt *MemTable) ReadTypedInt24Range(channelID uint16, startIndex, endIndex uint64) []int32 {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	return readTypedRuns(mt.typed[channelID], startIndex, endIndex, func(b *TypedChannelBuffer, start, end uint64) []int32 { return b.ReadInt24ByIndex(start, end) })
}

// ReadTypedFloat64Range reads float64 from in-memory typed buffer.
func (mt *MemTable) ReadTypedFloat64Range(channelID uint16, startIndex, endIndex uint64) []float64 {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	return readTypedRuns(mt.typed[channelID], startIndex, endIndex, func(b *TypedChannelBuffer, start, end uint64) []float64 { return b.ReadFloat64ByIndex(start, end) })
}

// ReadTypedInt64Range reads int64 from in-memory typed buffer.
func (mt *MemTable) ReadTypedInt64Range(channelID uint16, startIndex, endIndex uint64) []int64 {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	return readTypedRuns(mt.typed[channelID], startIndex, endIndex, func(b *TypedChannelBuffer, start, end uint64) []int64 { return b.ReadInt64ByIndex(start, end) })
}

// ReadTypedInt16Range reads int16 continuous-upload batches from the skip list.
func (mt *MemTable) ReadTypedInt16Range(channelID uint16, startIndex, endIndex uint64) []int16 {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	return readTypedRuns(mt.typed[channelID], startIndex, endIndex, func(b *TypedChannelBuffer, start, end uint64) []int16 {
		return b.ReadInt16ByIndex(start, end)
	})
}

func readTypedRuns[T any](list *TypedBatchSkipList, startIndex, endIndex uint64, read func(*TypedChannelBuffer, uint64, uint64) []T) []T {
	if list == nil || startIndex >= endIndex {
		return nil
	}
	for _, run := range list.materialize() {
		runEnd := run.StartIndex + uint64(run.count())
		if startIndex >= run.StartIndex && startIndex < runEnd {
			return read(run, startIndex, endIndex)
		}
	}
	return nil
}

// ReadChannel reads all records for a channel
func (mt *MemTable) ReadChannel(channelID uint16) []MemTableRecord {
	mt.mu.RLock()
	defer mt.mu.RUnlock()

	return append([]MemTableRecord(nil), mt.records[channelID]...)
}

// ReadChannelRange reads records for a channel in a sample index range [start, end).
func (mt *MemTable) ReadChannelRange(channelID uint16, start, end uint64) []MemTableRecord {
	mt.mu.RLock()
	defer mt.mu.RUnlock()

	indexed := make(map[uint64]MemTableRecord)
	for _, record := range mt.records[channelID] {
		if record.SampleIndex >= start && record.SampleIndex < end {
			indexed[record.SampleIndex] = record
		}
	}
	out := make([]MemTableRecord, 0, len(indexed))
	for _, record := range indexed {
		out = append(out, record)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].SampleIndex < out[j].SampleIndex })
	return out
}

// SnapshotChannelRange returns clipped, owned batches in write order. The
// query merger applies them after older generations, preserving gaps.
// A batch starting before lo can cover the entire requested interval.
func (mt *MemTable) SnapshotChannelRange(id uint16, lo, hi uint64) []domain.ColumnChunk {
	if lo >= hi {
		return nil
	}
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	type entry struct {
		order uint64
		chunk domain.ColumnChunk
	}
	var entries []entry
	if list := mt.typed[id]; list != nil {
		for node := list.head.forward[0]; node != nil && node.start < hi; node = node.forward[0] {
			n := uint64(node.buffer.count())
			start := max(lo, node.start)
			if start-node.start >= n {
				continue
			}
			stop := min(hi-node.start, n)
			chunk := sliceMemTableChunk(node.buffer.toColumnChunk(id), int(start-node.start), int(stop))
			chunk.StartIndex = start
			// Writable views must never leave the table's read lock.
			switch chunk.DataType {
			case domain.DataTypeADC_RAW_INT16:
				chunk.Samples = slices.Clone(chunk.Samples)
			case domain.DataTypeADC_RAW_INT24:
				chunk.Samples24 = slices.Clone(chunk.Samples24)
			case domain.DataTypeFLOAT32:
				chunk.Float32 = slices.Clone(chunk.Float32)
			case domain.DataTypeFLOAT64:
				chunk.Float64 = slices.Clone(chunk.Float64)
			case domain.DataTypeINT64:
				chunk.Int64 = slices.Clone(chunk.Int64)
			}
			entries = append(entries, entry{node.order, chunk})
		}
	}
	// Coalesce adjacent scalar writes, but never across an intervening batch.
	for _, rec := range mt.records[id] {
		if rec.SampleIndex < lo || rec.SampleIndex >= hi {
			continue
		}
		if len(entries) > 0 {
			last := &entries[len(entries)-1]
			if last.order+1 == rec.writeOrder && last.chunk.StartIndex+uint64(len(last.chunk.Samples)) == rec.SampleIndex {
				last.chunk.Samples = append(last.chunk.Samples, rec.Value)
				last.order = rec.writeOrder
				continue
			}
		}
		entries = append(entries, entry{rec.writeOrder, domain.ColumnChunk{ChannelID: id, DataType: domain.DataTypeADC_RAW_INT16, StartIndex: rec.SampleIndex, Samples: []int16{rec.Value}}})
	}
	slices.SortFunc(entries, func(a, b entry) int { return cmp.Compare(a.order, b.order) })
	chunks := make([]domain.ColumnChunk, len(entries))
	for i, v := range entries {
		chunks[i] = v.chunk
	}
	return chunks
}

// SnapshotChannelChunks returns this generation's channel data with sample
// indices preserved. Sparse int16 records are grouped into contiguous chunks;
// typed upload batches are already materialized with last-write-wins semantics.
func (mt *MemTable) SnapshotChannelChunks(channelID uint16) []domain.ColumnChunk {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	return mt.snapshotChannelChunksLocked(channelID)
}

func (mt *MemTable) snapshotChannelChunksLocked(channelID uint16) []domain.ColumnChunk {
	var chunks []domain.ColumnChunk
	if records := mt.records[channelID]; len(records) > 0 {
		type orderedValue struct {
			value int16
			order uint64
		}
		indexed := make(map[uint64]orderedValue, len(records))
		for _, record := range records {
			indexed[record.SampleIndex] = orderedValue{record.Value, record.writeOrder}
		}
		if batches := mt.typed[channelID]; batches != nil && batches.dataType == domain.DataTypeADC_RAW_INT16 {
			for _, node := range batches.buffersByWriteOrder() {
				for i, value := range node.buffer.Int16 {
					index := node.start + uint64(i)
					if current, ok := indexed[index]; !ok || node.order > current.order {
						indexed[index] = orderedValue{value, node.order}
					}
				}
			}
		}
		indices := make([]uint64, 0, len(indexed))
		for index := range indexed {
			indices = append(indices, index)
		}
		sort.Slice(indices, func(i, j int) bool { return indices[i] < indices[j] })
		for i := 0; i < len(indices); {
			end := i + 1
			for end < len(indices) && indices[end] == indices[end-1]+1 {
				end++
			}
			values := make([]int16, end-i)
			for j := i; j < end; j++ {
				values[j-i] = indexed[indices[j]].value
			}
			chunks = append(chunks, domain.ColumnChunk{ChannelID: channelID, DataType: domain.DataTypeADC_RAW_INT16, StartIndex: indices[i], Samples: values})
			i = end
		}
	}
	if batches := mt.typed[channelID]; batches != nil && (len(mt.records[channelID]) == 0 || batches.dataType != domain.DataTypeADC_RAW_INT16) {
		for _, run := range batches.materialize() {
			chunks = append(chunks, run.toColumnChunk(channelID))
		}
	}
	return chunks
}

// Size returns approximate size in bytes
func (mt *MemTable) Size() int64 {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	return mt.size
}

// RecordCount returns the total number of samples currently held in memory.
func (mt *MemTable) RecordCount() int64 {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	var count int64
	for _, records := range mt.records {
		count += int64(len(records))
	}
	for _, typed := range mt.typed {
		count += int64(typed.count())
	}
	return count
}

// IsFull checks if memtable has reached max size
func (mt *MemTable) IsFull() bool {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	return mt.size >= mt.maxSize
}

// IndexRange returns the sample index range of data in memtable
func (mt *MemTable) IndexRange() (uint64, uint64) {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	var minIndex, maxIndex uint64
	hasData := false
	for _, records := range mt.records {
		for _, record := range records {
			if !hasData || record.SampleIndex < minIndex {
				minIndex = record.SampleIndex
			}
			if !hasData || record.SampleIndex > maxIndex {
				maxIndex = record.SampleIndex
			}
			hasData = true
		}
	}
	for _, batches := range mt.typed {
		for node := batches.head.forward[0]; node != nil; node = node.forward[0] {
			count := node.buffer.count()
			if count == 0 {
				continue
			}
			end := node.start + uint64(count) - 1
			if !hasData || node.start < minIndex {
				minIndex = node.start
			}
			if !hasData || end > maxIndex {
				maxIndex = end
			}
			hasData = true
		}
	}
	return minIndex, maxIndex
}

// NextIndex returns the next expected sample index for a channel
func (mt *MemTable) NextIndex(channelID uint16) uint64 {
	mt.mu.RLock()
	defer mt.mu.RUnlock()
	return mt.nextIndex[channelID]
}

// Flush writes memtable data to an SSTable file and returns the output path.
// Data is grouped by fixed-duration storage windows on the Study time axis.
func (mt *MemTable) Flush(outputPath string, channels []domain.ChannelDef, windowDurationMs uint32, blockCodec eegcodec.BlockCodec, lossyCodec eegcodec.LossyCodec, lossyParams eegcodec.LossyParams) (string, error) {
	defer logging.StartTimer(memtableLogger, "flush", "study_id", mt.studyID, "output_path", outputPath)()
	mt.mu.Lock()
	defer mt.mu.Unlock()

	if len(mt.records) == 0 && len(mt.typed) == 0 {
		memtableLogger.Debug("flush skipped: empty memtable", "study_id", mt.studyID)
		return "", fmt.Errorf("empty memtable")
	}

	memtableLogger.Info("flushing memtable", "study_id", mt.studyID, "output_path", outputPath)
	writer, err := sstable.NewWriterWithCodecLossyParams(outputPath, windowDurationMs, blockCodec, lossyCodec, lossyParams)
	if err != nil {
		memtableLogger.Error("create sstable writer failed", "output_path", outputPath, "err", err)
		return "", fmt.Errorf("create sstable writer: %w", err)
	}

	writer.EnableFlushWindows()
	if err := writer.WriteChannelDirectory(channels); err != nil {
		writer.Close()
		memtableLogger.Error("write channel directory failed", "err", err)
		return "", fmt.Errorf("write channel directory: %w", err)
	}

	sampleRates := make(map[uint16]float64, len(channels))
	for _, ch := range channels {
		rate := ch.SampleRate
		if rate <= 0 {
			rate = 512
		}
		sampleRates[ch.ChannelID] = rate
	}

	chunkMap := make(map[uint64][]domain.ColumnChunk)
	channelIDs := make(map[uint16]struct{}, len(mt.records)+len(mt.typed))
	for chID := range mt.records {
		channelIDs[chID] = struct{}{}
	}
	for chID := range mt.typed {
		channelIDs[chID] = struct{}{}
	}
	for chID := range channelIDs {
		for _, chunk := range mt.snapshotChannelChunksLocked(chID) {
			appendChunkByTime(chunkMap, chunk, sampleRates[chID], windowDurationMs)
		}
	}

	var windowStarts []uint64
	for bs := range chunkMap {
		windowStarts = append(windowStarts, bs)
	}
	sort.Slice(windowStarts, func(i, j int) bool { return windowStarts[i] < windowStarts[j] })

	for _, windowStartUS := range windowStarts {
		for _, chunks := range blockseg.GroupByUniqueChannel(chunkMap[windowStartUS]) {
			if err := writer.WriteBlock(int64(windowStartUS), chunks); err != nil {
				writer.Close()
				memtableLogger.Error("write block failed", "window_start_offset_us", windowStartUS, "err", err)
				return "", fmt.Errorf("write block: %w", err)
			}
		}
	}

	if err := writer.Close(); err != nil {
		memtableLogger.Error("close sstable writer failed", "err", err)
		return "", fmt.Errorf("close writer: %w", err)
	}

	memtableLogger.Info("memtable flushed", "study_id", mt.studyID, "blocks", writer.BlockCount(), "output_path", outputPath)
	return outputPath, nil
}

func appendChunkByTime(chunkMap map[uint64][]domain.ColumnChunk, chunk domain.ColumnChunk, sampleRate float64, windowDurationMs uint32) {
	total := domain.ColumnChunkCount(chunk)
	for _, timed := range blockseg.TimeSpansFromRange(chunk.StartIndex, total, windowDurationMs, sampleRate) {
		off := int(timed.Start - chunk.StartIndex)
		part := sliceMemTableChunk(chunk, off, off+int(timed.Count))
		part.StartIndex = timed.Start
		chunkMap[timed.WindowStartUS] = append(chunkMap[timed.WindowStartUS], part)
	}
}

func sliceMemTableChunk(chunk domain.ColumnChunk, from, to int) domain.ColumnChunk {
	out := domain.ColumnChunk{ChannelID: chunk.ChannelID, DataType: chunk.DataType}
	switch chunk.DataType {
	case domain.DataTypeADC_RAW_INT16:
		out.Samples = chunk.Samples[from:to:to]
	case domain.DataTypeADC_RAW_INT24:
		out.Samples24 = chunk.Samples24[from:to:to]
	case domain.DataTypeFLOAT32:
		out.Float32 = chunk.Float32[from:to:to]
	case domain.DataTypeFLOAT64:
		out.Float64 = chunk.Float64[from:to:to]
	case domain.DataTypeINT64:
		out.Int64 = chunk.Int64[from:to:to]
	}
	return out
}

// Clear resets the memtable
func (mt *MemTable) Clear() {
	mt.mu.Lock()
	defer mt.mu.Unlock()

	memtableLogger.Debug("clearing memtable", "study_id", mt.studyID)
	mt.records = make(map[uint16][]MemTableRecord)
	mt.typed = make(map[uint16]*TypedBatchSkipList)
	mt.size = 0
	mt.minIndex = 0
	mt.maxIndex = 0
	mt.hasData = false
	// Note: nextIndex is preserved across flushes to maintain continuity
}

// The manager pins the generation while we install the entire WAL batch.
func (mt *MemTable) writeChannels(writes []domain.ChannelWrite) error {
	mt.mu.Lock()
	defer mt.mu.Unlock()
	for _, ch := range writes {
		if err := mt.writeTypedLocked(ch.ChannelID, ch.StartIndex, ch.Samples.DataType, ch.Samples.Values()); err != nil {
			return err
		}
	}
	return nil
}
