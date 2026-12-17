package db

import (
	"context"
	"fmt"

	"github.com/EEG-DB/eegdb-storage/internal/query"
)

func (db *Database) QueryChannelFloat32Range(ctx context.Context, studyID string, channelID uint16, startTime, endTime int64) ([]float32, error) {
	channel, err := db.store.GetChannelDefinition(ctx, studyID, channelID)
	if err != nil {
		return nil, err
	}
	startIndex, endIndex, err := channel.TimeRange(startTime, endTime)
	if err != nil {
		return nil, err
	}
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
	startIndex, endIndex, err := channel.TimeRange(startTime, endTime)
	if err != nil {
		return nil, err
	}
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
	startIndex, endIndex, err := channel.TimeRange(startTime, endTime)
	if err != nil {
		return nil, err
	}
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
	if factor < 1 {
		return nil, 0, fmt.Errorf("downsample factor must be positive")
	}
	spans, err := db.QueryChannelSpansByIndex(ctx, studyID, channelID, startIndex, endIndex)
	if err != nil {
		return nil, 0, err
	}
	if len(spans) > 1 || len(spans) == 1 && spans[0].StartIndex != startIndex {
		return nil, 0, fmt.Errorf("cannot downsample across missing samples")
	}
	var samples []int16
	if len(spans) > 0 {
		samples = spans[0].Values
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
