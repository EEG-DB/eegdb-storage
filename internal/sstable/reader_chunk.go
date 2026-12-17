package sstable

import (
	"fmt"
	"sort"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
)

func (r *Reader) readAllChunks(channelID uint16) ([]domain.ColumnChunk, error) {
	slot, ok := r.channelSlots[channelID]
	if !ok {
		return nil, fmt.Errorf("channel %d not found", channelID)
	}
	entry := r.channelEntries[slot]
	if entry.NumBlocks == 0 {
		return nil, nil
	}

	var chunks []domain.ColumnChunk
	// Channel blocks are not necessarily contiguous in the global block index:
	// gaps and mixed sample rates can interleave blocks from other channels.
	for blockIdx := int(entry.FirstBlockIdx); blockIdx < len(r.blockEntries); blockIdx++ {
		entry := r.blockEntries[blockIdx]
		chunk, err := r.readBlockChannelChunk(entry.Offset, entry.Size, channelID, 0, 0)
		if err != nil {
			return nil, fmt.Errorf("read block %d: %w", blockIdx, err)
		}
		if chunk != nil {
			chunks = append(chunks, *chunk)
		}
	}
	return chunks, nil
}

// ReadChannelChunks returns decoded chunks with their original sample indices.
// Unlike the typed convenience readers, it preserves gaps between chunks.
func (r *Reader) ReadChannelChunks(channelID uint16) ([]domain.ColumnChunk, error) {
	return r.readAllChunks(channelID)
}

// ReadChannelChunksByIndex decodes only blocks overlapping [startIndex,
// endIndex) and preserves the original sample indices and gaps.
func (r *Reader) ReadChannelChunksByIndex(channelID uint16, startIndex, endIndex uint64) ([]domain.ColumnChunk, error) {
	if startIndex >= endIndex {
		return nil, nil
	}
	slot, ok := r.channelSlots[channelID]
	if !ok {
		return nil, fmt.Errorf("channel %d not found", channelID)
	}
	channel := r.channelEntries[slot]
	if channel.NumBlocks == 0 || channel.MaxSampleIndex <= startIndex {
		return nil, nil
	}

	firstBlock, endBlock := r.timeIndexedBlockRange(channelID, startIndex, endIndex)
	firstBlock = max(firstBlock, int(channel.FirstBlockIdx))
	var chunks []domain.ColumnChunk
	for i := firstBlock; i < endBlock; i++ {
		entry := r.blockEntries[i]
		if entry.MinSampleIndex >= endIndex || entry.MaxSampleIndex <= startIndex {
			continue
		}
		chunk, err := r.readBlockChannelChunk(entry.Offset, entry.Size, channelID, startIndex, endIndex)
		if err != nil {
			return nil, fmt.Errorf("read block %d: %w", i, err)
		}
		if chunk != nil && domain.ColumnChunkCount(*chunk) > 0 {
			chunks = append(chunks, *chunk)
		}
	}
	return chunks, nil
}

func appendChunksInt16(chunks []domain.ColumnChunk) ([]int16, error) {
	var out []int16
	for _, c := range chunks {
		out = append(out, c.Samples...)
	}
	return out, nil
}

func appendChunksInt24(chunks []domain.ColumnChunk) ([]int32, error) {
	var out []int32
	for _, c := range chunks {
		out = append(out, c.Samples24...)
	}
	return out, nil
}

func appendChunksFloat32(chunks []domain.ColumnChunk) ([]float32, error) {
	var out []float32
	for _, c := range chunks {
		out = append(out, c.Float32...)
	}
	return out, nil
}

func appendChunksFloat64(chunks []domain.ColumnChunk) ([]float64, error) {
	var out []float64
	for _, c := range chunks {
		out = append(out, c.Float64...)
	}
	return out, nil
}

func appendChunksInt64(chunks []domain.ColumnChunk) ([]int64, error) {
	var out []int64
	for _, c := range chunks {
		out = append(out, c.Int64...)
	}
	return out, nil
}

func appendChunksEvents(chunks []domain.ColumnChunk) ([]domain.Event, error) {
	var out []domain.Event
	for _, c := range chunks {
		out = append(out, c.Events...)
	}
	return out, nil
}

// ReadChannelInt24 reads all 24-bit ADC samples for a channel.
func (r *Reader) ReadChannelInt24(channelID uint16) ([]int32, error) {
	chunks, err := r.readAllChunks(channelID)
	if err != nil {
		return nil, err
	}
	return appendChunksInt24(chunks)
}

// ReadChannelFloat32 reads all float32 samples for a channel.
func (r *Reader) ReadChannelFloat32(channelID uint16) ([]float32, error) {
	chunks, err := r.readAllChunks(channelID)
	if err != nil {
		return nil, err
	}
	return appendChunksFloat32(chunks)
}

// ReadChannelFloat64 reads all float64 samples for a channel.
func (r *Reader) ReadChannelFloat64(channelID uint16) ([]float64, error) {
	chunks, err := r.readAllChunks(channelID)
	if err != nil {
		return nil, err
	}
	return appendChunksFloat64(chunks)
}

// ReadChannelInt64 reads all int64 samples for a channel.
func (r *Reader) ReadChannelInt64(channelID uint16) ([]int64, error) {
	chunks, err := r.readAllChunks(channelID)
	if err != nil {
		return nil, err
	}
	return appendChunksInt64(chunks)
}

// ReadChannelEvents reads all events stored in channel chunks.
func (r *Reader) ReadChannelEvents(channelID uint16) ([]domain.Event, error) {
	chunks, err := r.readAllChunks(channelID)
	if err != nil {
		return nil, err
	}
	return appendChunksEvents(chunks)
}

// ReadChannelInt24ByIndex reads int24 samples in sample index range [startIndex, endIndex).
func (r *Reader) ReadChannelInt24ByIndex(channelID uint16, startIndex, endIndex uint64) ([]int32, error) {
	chunks, err := r.ReadChannelChunksByIndex(channelID, startIndex, endIndex)
	if err != nil {
		return nil, err
	}
	return appendChunksInt24(chunks)
}

// ReadChannelFloat64ByIndex reads float64 samples in sample index range [startIndex, endIndex).
func (r *Reader) ReadChannelFloat64ByIndex(channelID uint16, startIndex, endIndex uint64) ([]float64, error) {
	chunks, err := r.ReadChannelChunksByIndex(channelID, startIndex, endIndex)
	if err != nil {
		return nil, err
	}
	return appendChunksFloat64(chunks)
}

// ReadChannelFloat32ByIndex reads float32 samples in sample index range [startIndex, endIndex).
func (r *Reader) ReadChannelFloat32ByIndex(channelID uint16, startIndex, endIndex uint64) ([]float32, error) {
	chunks, err := r.ReadChannelChunksByIndex(channelID, startIndex, endIndex)
	if err != nil {
		return nil, err
	}
	return appendChunksFloat32(chunks)
}

// ReadChannelInt64ByIndex reads int64 samples in sample index range [startIndex, endIndex).
func (r *Reader) ReadChannelInt64ByIndex(channelID uint16, startIndex, endIndex uint64) ([]int64, error) {
	chunks, err := r.ReadChannelChunksByIndex(channelID, startIndex, endIndex)
	if err != nil {
		return nil, err
	}
	return appendChunksInt64(chunks)
}

// ReadChannelInt24Range reads int24 samples in a time range (microseconds).
func (r *Reader) ReadChannelInt24Range(channelID uint16, startTime, endTime int64) ([]int32, error) {
	sampleRate := r.channelRates[channelID]
	if sampleRate <= 0 {
		sampleRate = 512
	}
	startIndex := uint64(float64(startTime) * sampleRate / 1e6)
	endIndex := uint64(float64(endTime) * sampleRate / 1e6)
	return r.ReadChannelInt24ByIndex(channelID, startIndex, endIndex)
}

// ReadChannelsByIndex visits the union of the selected channels' block ranges.
func (r *Reader) ReadChannelsByIndex(ranges map[uint16]domain.IndexRange) ([]domain.ColumnChunk, error) {
	type interval struct{ first, end int }
	spans := make([]interval, 0, len(ranges))
	for id, span := range ranges {
		if span.Start >= span.End {
			continue
		}
		slot, ok := r.channelSlots[id]
		if !ok {
			return nil, fmt.Errorf("channel %d not found", id)
		}
		ch := r.channelEntries[slot]
		if ch.NumBlocks == 0 || ch.MaxSampleIndex <= span.Start {
			continue
		}
		a, b := r.timeIndexedBlockRange(id, span.Start, span.End)
		a = max(a, int(ch.FirstBlockIdx))
		if a < b {
			spans = append(spans, interval{a, b})
		}
	}
	var out []domain.ColumnChunk
	sort.Slice(spans, func(i, j int) bool { return spans[i].first < spans[j].first })
	next := 0
	for _, span := range spans {
		for i := max(next, span.first); i < span.end; i++ {
			e := r.blockEntries[i]
			chunks, err := r.readBlockChunks(e.Offset, e.Size, 0, 0, 0, ranges, nil)
			if err != nil {
				return nil, fmt.Errorf("read block %d: %w", i, err)
			}
			out = append(out, chunks...)
		}
		next = max(next, span.end)
	}
	return out, nil
}
