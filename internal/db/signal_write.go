package db

import (
	"context"
	"fmt"

	"github.com/eegdb/eegdb-storage/internal/domain"
	"github.com/eegdb/eegdb-storage/internal/errdefs"
)

func (db *Database) validateWriteTarget(ctx context.Context, studyID string, channelID uint16, dataType uint8) error {
	channel, err := db.store.GetChannelDefinition(ctx, studyID, channelID)
	if err != nil {
		return err
	}
	if channel.DataType != 0 && dataType != 0 && channel.DataType != dataType {
		return errdefs.Conflict(fmt.Sprintf("channel %d data type mismatch: study has %d, write has %d", channelID, channel.DataType, dataType))
	}
	return nil
}

func isContiguousIndices(indices []uint64) bool {
	for i := 1; i < len(indices); i++ {
		if indices[i] != indices[i-1]+1 {
			return false
		}
	}
	return true
}

// WriteSample writes one int16 sample.
func (db *Database) WriteSample(ctx context.Context, studyID string, channelID uint16, sampleIndex uint64, value int16) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	db.opMu.RLock()
	defer db.opMu.RUnlock()
	if err := db.validateWriteTarget(ctx, studyID, channelID, domain.DataTypeADC_RAW_INT16); err != nil {
		return err
	}
	if db.ringbuf != nil {
		if err := db.ringbuf.WriteInt16(studyID, channelID, sampleIndex, []int16{value}); err != nil {
			return err
		}
	} else if err := db.memtables.Write(studyID, channelID, sampleIndex, value); err != nil {
		db.logger.Error("write sample failed", "study_id", studyID, "channel_id", channelID, "err", err)
		return err
	}
	db.logger.Debug("sample written", "study_id", studyID, "channel_id", channelID, "sample_index", sampleIndex)
	return nil
}

// WriteSampleBatch writes int16 samples with explicit indices.
func (db *Database) WriteSampleBatch(ctx context.Context, studyID string, channelID uint16, sampleIndices []uint64, values []int16) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	db.opMu.RLock()
	defer db.opMu.RUnlock()
	if len(sampleIndices) != len(values) {
		return 0, errdefs.InvalidArgument("sample indices and values length mismatch")
	}
	if err := db.validateWriteTarget(ctx, studyID, channelID, domain.DataTypeADC_RAW_INT16); err != nil {
		return 0, err
	}
	if db.ringbuf != nil && len(sampleIndices) > 0 && isContiguousIndices(sampleIndices) {
		return len(values), db.ringbuf.WriteInt16(studyID, channelID, sampleIndices[0], values)
	}
	return db.memtables.WriteBatch(studyID, channelID, sampleIndices, values)
}

// WriteContinuousBatch writes a contiguous typed sample block.
func (db *Database) WriteContinuousBatch(ctx context.Context, studyID string, channelID uint16, startIndex uint64, batch domain.SampleBatch) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	db.opMu.RLock()
	defer db.opMu.RUnlock()
	if err := batch.Validate(); err != nil {
		return 0, errdefs.InvalidArgument(err.Error())
	}
	if err := db.validateWriteTarget(ctx, studyID, channelID, batch.DataType); err != nil {
		return 0, err
	}
	if batch.DataType == domain.DataTypeADC_RAW_INT16 {
		values := batch.Int16
		if db.ringbuf != nil {
			return len(values), db.ringbuf.WriteInt16(studyID, channelID, startIndex, values)
		}
		// TCP/continuous batches retain their start-index boundary in the
		// MemTable skip list so retries and out-of-order batches can be merged
		// deterministically at read/flush time.
		return db.memtables.WriteContinuousBatch(studyID, channelID, startIndex, batch.DataType, values)
	}
	// 非 int16 类型共用 typed WAL/MemTable 路径，具体编码延迟到 flush 写 SSTable 时完成。
	values := batch.Values()
	n, err := db.memtables.WriteContinuousBatch(studyID, channelID, startIndex, batch.DataType, values)
	if err == nil {
		db.logger.Debug("continuous batch written", "study_id", studyID, "channel_id", channelID, "count", n, "data_type", batch.DataType)
	}
	return n, err
}
