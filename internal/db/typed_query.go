package db

import (
	"context"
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

// AppendEvents merges events into study metadata.
