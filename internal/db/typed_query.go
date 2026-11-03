package db

import (
	"context"

	"github.com/eegdb/eegdb-storage/internal/query"
)

func (db *Database) QueryChannelFloat32Range(ctx context.Context, studyID string, channelID uint16, startTime, endTime int64) ([]float32, error) {
	channel, err := db.store.GetChannelDefinition(ctx, studyID, channelID)
	if err != nil {
		return nil, err
	}
	sampleRate := channel.SampleRate
	if sampleRate <= 0 {
		sampleRate = 512
	}
	startIndex := uint64(float64(startTime) * sampleRate / 1e6)
	endIndex := uint64(float64(endTime) * sampleRate / 1e6)
	return db.QueryChannelFloat32ByIndex(ctx, studyID, channelID, startIndex, endIndex)
}

// QueryChannelFloat32ByIndex reads float32 samples in [startIndex, endIndex).
func (db *Database) QueryChannelFloat32ByIndex(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]float32, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return db.signalReads.queryMergedFloat32(ctx, studyID, channelID, startIndex, endIndex)
}

// QueryChannelFloat64Range reads float64 samples in a time range (microseconds).
func (db *Database) QueryChannelFloat64Range(ctx context.Context, studyID string, channelID uint16, startTime, endTime int64) ([]float64, error) {
	channel, err := db.store.GetChannelDefinition(ctx, studyID, channelID)
	if err != nil {
		return nil, err
	}
	sampleRate := channel.SampleRate
	if sampleRate <= 0 {
		sampleRate = 512
	}
	startIndex := uint64(float64(startTime) * sampleRate / 1e6)
	endIndex := uint64(float64(endTime) * sampleRate / 1e6)
	return db.QueryChannelFloat64ByIndex(ctx, studyID, channelID, startIndex, endIndex)
}

// QueryChannelFloat64ByIndex reads float64 samples in [startIndex, endIndex).
func (db *Database) QueryChannelFloat64ByIndex(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]float64, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return db.signalReads.queryMergedFloat64(ctx, studyID, channelID, startIndex, endIndex)
}

// QueryChannelInt64Range reads int64 samples in a time range (microseconds).
func (db *Database) QueryChannelInt64Range(ctx context.Context, studyID string, channelID uint16, startTime, endTime int64) ([]int64, error) {
	channel, err := db.store.GetChannelDefinition(ctx, studyID, channelID)
	if err != nil {
		return nil, err
	}
	sampleRate := channel.SampleRate
	if sampleRate <= 0 {
		sampleRate = 512
	}
	startIndex := uint64(float64(startTime) * sampleRate / 1e6)
	endIndex := uint64(float64(endTime) * sampleRate / 1e6)
	return db.QueryChannelInt64ByIndex(ctx, studyID, channelID, startIndex, endIndex)
}

// QueryChannelInt64ByIndex reads int64 samples in [startIndex, endIndex).
func (db *Database) QueryChannelInt64ByIndex(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]int64, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return db.signalReads.queryMergedInt64(ctx, studyID, channelID, startIndex, endIndex)
}

// QueryChannelDownsample returns downsampled int16 channel data.
func (db *Database) QueryChannelDownsample(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64, factor int, method string) ([]int16, float64, error) {
	samples, err := db.QueryChannelByIndex(ctx, studyID, channelID, startIndex, endIndex)
	if err != nil {
		return nil, 0, err
	}
	out, err := query.DownsampleInt16(samples, factor, method)
	if err != nil {
		return nil, 0, err
	}
	channel, err := db.store.GetChannelDefinition(ctx, studyID, channelID)
	if err != nil {
		return nil, 0, err
	}
	rate := channel.SampleRate
	if rate <= 0 {
		rate = 512
	}
	effective := rate / float64(factor)
	return out, effective, nil
}

// AppendEvents merges events into study metadata.
