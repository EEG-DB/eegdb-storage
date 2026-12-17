package db

import "context"

import "github.com/EEG-DB/eegdb-storage/internal/domain"

// GetChannelDataType returns the DataType for a channel in a study.
func (db *Database) GetChannelDataType(ctx context.Context, studyID string, channelID uint16) (uint8, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	channel, err := db.store.GetChannelDefinition(ctx, studyID, channelID)
	if err != nil {
		return 0, err
	}
	return channel.DataType, nil
}

// sortSSTableRefs sorts SSTable refs by their start index in ascending order.
func sortSSTableRefs(refs []domain.SSTableRef) {
	for i := 1; i < len(refs); i++ {
		for j := i; j > 0 && refs[j].IndexRange.Start < refs[j-1].IndexRange.Start; j-- {
			refs[j], refs[j-1] = refs[j-1], refs[j]
		}
	}
}
