package compaction

import (
	"math"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
)

// Collect a bounded prefix across physical windows before opening the file.
// Discontinuities end a prefix: models never learn synthetic gap transitions.
func (o *outputSet) trainWindowModels(windows map[uint64][]domain.ColumnChunk, starts []uint64) error {
	prefixes := map[uint16]domain.ColumnChunk{}
	stopped := map[uint16]bool{}
	limits := map[uint16]int{}
	for _, ch := range o.channels {
		limits[ch.ChannelID] = int(min(32768, math.Max(1, math.Round(ch.SampleRate*o.modelTrainingSec))))
	}
	end := starts[0] + uint64(o.modelTrainingSec*1e6)
	for _, start := range starts {
		if start >= end {
			break
		}
		for _, chunk := range windows[start] {
			id := chunk.ChannelID
			if stopped[id] || o.huffmanModels[id] != nil {
				continue
			}
			prior, exists := prefixes[id]
			if exists && chunk.StartIndex != prior.StartIndex+uint64(domain.ColumnChunkCount(prior)) {
				stopped[id] = true
				continue
			}
			limit := limits[id] - domain.ColumnChunkCount(prior)
			if limit <= 0 {
				continue
			}
			if !exists {
				prior = domain.ColumnChunk{ChannelID: id, StartIndex: chunk.StartIndex, DataType: chunk.DataType}
			}
			count := min(limit, domain.ColumnChunkCount(chunk))
			if prior.DataType == domain.DataTypeADC_RAW_INT16 {
				prior.Samples = append(prior.Samples, chunk.Samples[:count]...)
			} else if prior.DataType == domain.DataTypeADC_RAW_INT24 {
				prior.Samples24 = append(prior.Samples24, chunk.Samples24[:count]...)
			}
			prefixes[id] = prior
		}
	}
	chunks := make([]domain.ColumnChunk, 0, len(prefixes))
	for _, ch := range o.channels {
		if prefix, ok := prefixes[ch.ChannelID]; ok {
			chunks = append(chunks, prefix)
		}
	}
	return o.trainHuffmanModels(chunks)
}
