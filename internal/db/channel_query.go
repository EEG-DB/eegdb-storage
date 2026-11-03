package db

import (
	"context"
	"fmt"

	"github.com/eegdb/eegdb-storage/internal/domain"
	"github.com/eegdb/eegdb-storage/internal/errdefs"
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

// QueryChannelRereferenceByIndex returns target channel physical values after
// subtracting the average physical value of one or more reference channels.
func (db *Database) QueryChannelRereferenceByIndex(ctx context.Context, studyID string, channelID uint16, referenceIDs []uint16, startIndex, endIndex uint64) ([]float64, string, error) {
	if len(referenceIDs) == 0 {
		return nil, "", errdefs.InvalidArgument("at least one reference channel is required")
	}
	study, err := db.GetStudyMetadata(ctx, studyID)
	if err != nil {
		return nil, "", err
	}
	targetDef, ok := findChannelDef(study.Channels, channelID)
	if !ok {
		return nil, "", errdefs.NotFound("channel", fmt.Sprintf("%s/%d", studyID, channelID))
	}
	if targetDef.DataType != domain.DataTypeADC_RAW_INT16 {
		return nil, "", errdefs.InvalidArgument(fmt.Sprintf("rereference requires int16 channel %d", channelID))
	}

	targetRaw, err := db.QueryChannelByIndex(ctx, studyID, channelID, startIndex, endIndex)
	if err != nil {
		return nil, "", err
	}
	targetPhys := domain.Int16SamplesToPhysical(targetRaw, targetDef.PhysicalMin, targetDef.PhysicalMax)
	minLen := len(targetPhys)
	refPhys := make([][]float64, 0, len(referenceIDs))
	for _, refID := range referenceIDs {
		if err := ctx.Err(); err != nil {
			return nil, "", err
		}
		refDef, ok := findChannelDef(study.Channels, refID)
		if !ok {
			return nil, "", errdefs.NotFound("reference channel", fmt.Sprintf("%s/%d", studyID, refID))
		}
		if refDef.DataType != domain.DataTypeADC_RAW_INT16 {
			return nil, "", errdefs.InvalidArgument(fmt.Sprintf("rereference requires int16 reference channel %d", refID))
		}
		raw, err := db.QueryChannelByIndex(ctx, studyID, refID, startIndex, endIndex)
		if err != nil {
			return nil, "", err
		}
		phys := domain.Int16SamplesToPhysical(raw, refDef.PhysicalMin, refDef.PhysicalMax)
		if len(phys) < minLen {
			minLen = len(phys)
		}
		refPhys = append(refPhys, phys)
	}

	out := make([]float64, minLen)
	for i := 0; i < minLen; i++ {
		refSum := 0.0
		for _, ref := range refPhys {
			refSum += ref[i]
		}
		out[i] = targetPhys[i] - refSum/float64(len(refPhys))
	}
	unit := targetDef.Unit
	if unit == "" {
		unit = "uV"
	}
	return out, unit, nil
}

// QueryChannelRereferenceRange reads a time range in microseconds and applies
// query-time re-referencing.
func (db *Database) QueryChannelRereferenceRange(ctx context.Context, studyID string, channelID uint16, referenceIDs []uint16, startTime, endTime int64) ([]float64, string, error) {
	study, err := db.GetStudyMetadata(ctx, studyID)
	if err != nil {
		return nil, "", err
	}
	targetDef, ok := findChannelDef(study.Channels, channelID)
	if !ok {
		return nil, "", errdefs.NotFound("channel", fmt.Sprintf("%s/%d", studyID, channelID))
	}
	sampleRate := targetDef.SampleRate
	if sampleRate <= 0 {
		sampleRate = 512
	}
	startIndex := uint64(float64(startTime) * sampleRate / 1e6)
	endIndex := uint64(float64(endTime) * sampleRate / 1e6)
	return db.QueryChannelRereferenceByIndex(ctx, studyID, channelID, referenceIDs, startIndex, endIndex)
}

func findChannelDef(channels []domain.ChannelDef, channelID uint16) (domain.ChannelDef, bool) {
	for _, ch := range channels {
		if ch.ChannelID == channelID {
			return ch, true
		}
	}
	return domain.ChannelDef{}, false
}
