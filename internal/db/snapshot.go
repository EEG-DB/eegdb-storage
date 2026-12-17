package db

import (
	"context"
	"fmt"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/query"
)

// ChannelSignalSnapshot contains one channel's samples with gaps preserved.
// Exactly one typed span field is populated for each supported channel type.
type ChannelSignalSnapshot struct {
	ChannelID uint16                       `json:"channel_id"`
	DataType  uint8                        `json:"data_type"`
	Int16     []domain.SampleSpan[int16]   `json:"int16,omitempty"`
	Int24     []domain.SampleSpan[int32]   `json:"int24,omitempty"`
	Float32   []domain.SampleSpan[float32] `json:"float32,omitempty"`
	Float64   []domain.SampleSpan[float64] `json:"float64,omitempty"`
	Int64     []domain.SampleSpan[int64]   `json:"int64,omitempty"`
}

// StudySignalSnapshot is a point-in-time view across all channels in one Study.
type StudySignalSnapshot struct {
	StudyID    string                  `json:"study_id"`
	StartIndex uint64                  `json:"start_index"`
	EndIndex   uint64                  `json:"end_index"`
	Channels   []ChannelSignalSnapshot `json:"channels"`
}

// QueryStudySignalSnapshot reads every channel in [startIndex,endIndex) under
// the database operation lock. Writes, compaction, deletion, and storage GC
// cannot change the selected data generations until the snapshot is complete.
func (db *Database) QueryStudySignalSnapshot(ctx context.Context, studyID string, startIndex, endIndex uint64) (*StudySignalSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if studyID == "" {
		return nil, fmt.Errorf("study ID is required")
	}
	if endIndex < startIndex {
		return nil, fmt.Errorf("end index must be greater than or equal to start index")
	}
	db.opMu.Lock()
	defer db.opMu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	study, err := db.store.GetStudyMetadata(ctx, studyID)
	if err != nil {
		return nil, err
	}
	snapshot := &StudySignalSnapshot{
		StudyID: studyID, StartIndex: startIndex, EndIndex: endIndex,
		Channels: make([]ChannelSignalSnapshot, 0, len(study.Channels)),
	}
	for _, channel := range study.Channels {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		chunks, err := db.signalReads.collectChannelChunks(ctx, studyID, channel.ChannelID, startIndex, endIndex)
		if err != nil {
			return nil, fmt.Errorf("snapshot channel %d: %w", channel.ChannelID, err)
		}
		dataType := channel.DataType
		if dataType == 0 {
			dataType = domain.DataTypeADC_RAW_INT16
		}
		for _, chunk := range chunks {
			if chunk.DataType != dataType {
				return nil, fmt.Errorf("snapshot channel %d data type mismatch: metadata=%d data=%d", channel.ChannelID, dataType, chunk.DataType)
			}
		}
		entry := ChannelSignalSnapshot{ChannelID: channel.ChannelID, DataType: dataType}
		switch dataType {
		case domain.DataTypeADC_RAW_INT16:
			entry.Int16 = query.MergeChunkSpans(chunks, startIndex, endIndex, func(c domain.ColumnChunk) []int16 { return c.Samples })
		case domain.DataTypeADC_RAW_INT24:
			entry.Int24 = query.MergeChunkSpans(chunks, startIndex, endIndex, func(c domain.ColumnChunk) []int32 { return c.Samples24 })
		case domain.DataTypeFLOAT32:
			entry.Float32 = query.MergeChunkSpans(chunks, startIndex, endIndex, func(c domain.ColumnChunk) []float32 { return c.Float32 })
		case domain.DataTypeFLOAT64:
			entry.Float64 = query.MergeChunkSpans(chunks, startIndex, endIndex, func(c domain.ColumnChunk) []float64 { return c.Float64 })
		case domain.DataTypeINT64:
			entry.Int64 = query.MergeChunkSpans(chunks, startIndex, endIndex, func(c domain.ColumnChunk) []int64 { return c.Int64 })
		default:
			return nil, fmt.Errorf("channel %d has unsupported signal data type %d", channel.ChannelID, channel.DataType)
		}
		snapshot.Channels = append(snapshot.Channels, entry)
	}
	return snapshot, nil
}
