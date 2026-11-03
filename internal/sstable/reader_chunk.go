package sstable

import (
	"fmt"

	"github.com/eegdb/eegdb-storage/internal/domain"
)

func (r *Reader) readAllChunks(channelID uint16) ([]domain.ColumnChunk, error) {
	var cie *ChannelIndexEntry
	for i := range r.channelEntries {
		if r.channelEntries[i].ChannelID == channelID {
			cie = &r.channelEntries[i]
			break
		}
	}
	if cie == nil {
		return nil, fmt.Errorf("channel %d not found", channelID)
	}
	if cie.NumBlocks == 0 {
		return nil, nil
	}

	var chunks []domain.ColumnChunk
	// Channel blocks are not necessarily contiguous in the global block index:
	// gaps and mixed sample rates can interleave blocks from other channels.
	for blockIdx := range r.blockEntries {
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
	found := false
	for i := range r.channelEntries {
		if r.channelEntries[i].ChannelID == channelID {
			found = true
			if r.channelEntries[i].NumBlocks == 0 {
				return nil, nil
			}
			break
		}
	}
	if !found {
		return nil, fmt.Errorf("channel %d not found", channelID)
	}

	startBlockIdx := r.findBlockIndexByIndex(startIndex)
	if startBlockIdx < 0 {
		startBlockIdx = 0
	}
	var chunks []domain.ColumnChunk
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

func sampleRateForChannel(channels []domain.ChannelDef, channelID uint16) float64 {
	for _, ch := range channels {
		if ch.ChannelID == channelID {
			return ch.SampleRate
		}
	}
	return 0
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
	sampleRate := sampleRateForChannel(r.channels, channelID)
	if sampleRate <= 0 {
		sampleRate = 512
	}
	startIndex := uint64(float64(startTime) * sampleRate / 1e6)
	endIndex := uint64(float64(endTime) * sampleRate / 1e6)
	return r.ReadChannelInt24ByIndex(channelID, startIndex, endIndex)
}
