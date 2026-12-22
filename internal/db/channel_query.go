package db

import (
	"context"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/errdefs"
)

// ChunkIterator walks a channel in fixed-size overlapping windows for ML training.
type ChunkIterator struct {
	db            *Database
	studyID       string
	channelID     uint16
	windowSamples int
	stride        int
	nextIndex     uint64
	endIndex      uint64
}

// NewChunkIterator creates a sliding-window iterator over int16 channel data.
func NewChunkIterator(database *Database, studyID string, channelID uint16, startIndex, endIndex uint64, windowSamples, stride int) (*ChunkIterator, error) {
	if windowSamples <= 0 {
		return nil, errdefs.InvalidArgument("window_samples must be > 0")
	}
	if stride <= 0 {
		stride = windowSamples
	}
	if endIndex == 0 {
		endIndex = ^uint64(0)
	}
	return &ChunkIterator{
		db:            database,
		studyID:       studyID,
		channelID:     channelID,
		windowSamples: windowSamples,
		stride:        stride,
		nextIndex:     startIndex,
		endIndex:      endIndex,
	}, nil
}

// Chunk holds one window of samples.
type Chunk struct {
	StartIndex uint64
	Samples    []int16
}

// Next returns the next chunk or ok=false at end.
func (it *ChunkIterator) Next(ctx context.Context) (Chunk, bool, error) {
	if it.nextIndex >= it.endIndex {
		return Chunk{}, false, nil
	}
	chunkEnd := it.nextIndex + uint64(it.windowSamples)
	if chunkEnd > it.endIndex {
		chunkEnd = it.endIndex
	}
	if chunkEnd <= it.nextIndex {
		return Chunk{}, false, nil
	}
	samples, err := it.db.QueryChannelByIndex(ctx, it.studyID, it.channelID, it.nextIndex, chunkEnd)
	if err != nil {
		return Chunk{}, false, err
	}
	if len(samples) == 0 {
		return Chunk{}, false, nil
	}
	start := it.nextIndex
	it.nextIndex += uint64(it.stride)
	return Chunk{StartIndex: start, Samples: samples}, true, nil
}

func findChannelDef(channels []domain.ChannelDef, channelID uint16) (domain.ChannelDef, bool) {
	for _, ch := range channels {
		if ch.ChannelID == channelID {
			return ch, true
		}
	}
	return domain.ChannelDef{}, false
}
