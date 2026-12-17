package compaction

import (
	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestArchiveTrainingCollectsAcrossShortWindowsAndStopsAtGap(t *testing.T) {
	channels := []domain.ChannelDef{{ChannelID: 0, SampleRate: 160, DataType: domain.DataTypeADC_RAW_INT16}}
	makeWindows := func(gap bool) (map[uint64][]domain.ColumnChunk, []uint64) {
		windows := map[uint64][]domain.ColumnChunk{}
		var starts []uint64
		for second := 0; second < 8; second++ {
			values := make([]int16, 160)
			for i := range values {
				values[i] = int16((i+second*160)%17*300 - 2000)
			}
			start := uint64(second) * 1e6
			index := uint64(second * 160)
			if gap && second >= 2 {
				index += 160
			}
			windows[start] = []domain.ColumnChunk{{ChannelID: 0, DataType: domain.DataTypeADC_RAW_INT16, StartIndex: index, Samples: values}}
			starts = append(starts, start)
		}
		return windows, starts
	}
	for _, gap := range []bool{false, true} {
		o := newOutputSet("test", t.TempDir(), 2, channels, 1000, eegcodec.BlockCodecSmallest, 0, 1, 1)
		o.huffmanFrameSec = 1
		o.modelTrainingSec = 8
		o.huffmanModels = map[uint16]*eegcodec.SharedHuffmanModel{}
		windows, starts := makeWindows(gap)
		require.NoError(t, o.trainWindowModels(windows, starts))
		if gap {
			require.Nil(t, o.huffmanModels[0])
		} else {
			require.NotNil(t, o.huffmanModels[0])
		}
	}
}
