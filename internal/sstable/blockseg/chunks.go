package blockseg

import (
	"sort"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
)

// GroupByUniqueChannel partitions chunks so one physical block contains at
// most one chunk for a channel. Multiple groups may retain the same unified
// time-window key when a channel has gaps inside that window.
func GroupByUniqueChannel(chunks []domain.ColumnChunk) [][]domain.ColumnChunk {
	ordered := append([]domain.ColumnChunk(nil), chunks...)
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].ChannelID != ordered[j].ChannelID {
			return ordered[i].ChannelID < ordered[j].ChannelID
		}
		return ordered[i].StartIndex < ordered[j].StartIndex
	})
	occurrences := make(map[uint16]int)
	var groups [][]domain.ColumnChunk
	for _, chunk := range ordered {
		groupIndex := occurrences[chunk.ChannelID]
		occurrences[chunk.ChannelID]++
		for len(groups) <= groupIndex {
			groups = append(groups, nil)
		}
		groups[groupIndex] = append(groups[groupIndex], chunk)
	}
	return groups
}
