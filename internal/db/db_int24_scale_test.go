package db

import (
	"context"
	"fmt"
	"math/rand"
	"testing"
	"time"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestInt24FlushScale67Channels(t *testing.T) {
	if testing.Short() {
		t.Skip("scale test")
	}
	if raceDetectorEnabled {
		t.Skip("performance threshold is not meaningful under the race detector")
	}
	const (
		numChannels     = 67
		samplesPerBlock = 10000
		numBlocks       = 4
		sampleRate      = 1000.0
	)
	db := openTestDB(t)

	channels := make([]domain.ChannelDef, numChannels)
	for i := 0; i < numChannels; i++ {
		channels[i] = domain.ChannelDef{
			ChannelID:  uint16(i),
			Label:      fmt.Sprintf("ch%d", i),
			DataType:   domain.DataTypeADC_RAW_INT24,
			SampleRate: sampleRate,
		}
	}
	study := mustCreateStudy(t, db, &domain.Study{
		Name:     "int24-scale",
		Channels: channels,
	})

	makeBlock := func() []int32 {
		s := make([]int32, samplesPerBlock)
		x := rand.Uint32()
		for i := range s {
			x = x*1664525 + 1013904223
			s[i] = int32((x>>8)&0xFFFFFF) - 8388608
		}
		return s
	}

	t0 := time.Now()
	for block := 0; block < numBlocks; block++ {
		start := uint64(block * samplesPerBlock)
		blockStart := time.Now()
		for ch := 0; ch < numChannels; ch++ {
			_, err := db.WriteContinuousBatch(context.Background(), study.StudyID, uint16(ch), start, domain.SampleBatch{
				DataType: domain.DataTypeADC_RAW_INT24, Int24: makeBlock(),
			})
			require.NoError(t, err)
		}
		t.Logf("upload block %d: %v", block, time.Since(blockStart))
	}
	uploadElapsed := time.Since(t0)

	flushStart := time.Now()
	require.NoError(t, db.FlushMemTable(context.Background(), study.StudyID))
	flushElapsed := time.Since(flushStart)
	t.Logf("upload %d blocks: %v; flush: %v", numBlocks, uploadElapsed, flushElapsed)

	const fullBlocks = 64 // 633700/10000 for CDT
	est := flushElapsed * fullBlocks / numBlocks
	t.Logf("estimated CDT int24 flush (~%d blocks): %v", fullBlocks, est)
	require.Less(t, flushElapsed, 30*time.Second, "4-block flush should complete quickly after optimization")
}
