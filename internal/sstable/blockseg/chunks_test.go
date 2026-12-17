package blockseg

import (
	"testing"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGroupByUniqueChannelPreservesGaps(t *testing.T) {
	groups := GroupByUniqueChannel([]domain.ColumnChunk{
		{ChannelID: 0, StartIndex: 10},
		{ChannelID: 1, StartIndex: 0},
		{ChannelID: 0, StartIndex: 0},
	})
	require.Len(t, groups, 2)
	assert.Equal(t, []uint16{0, 1}, []uint16{groups[0][0].ChannelID, groups[0][1].ChannelID})
	assert.Equal(t, uint64(0), groups[0][0].StartIndex)
	assert.Equal(t, uint64(10), groups[1][0].StartIndex)
}
