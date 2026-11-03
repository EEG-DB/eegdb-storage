package db

import (
	"context"
	"fmt"
	"testing"

	"github.com/eegdb/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	scaleNumChannels = 32
	scaleSampleRate  = 512
)

func scale32ChannelDefs() []domain.ChannelDef {
	channels := make([]domain.ChannelDef, scaleNumChannels)
	for i := range channels {
		channels[i] = domain.ChannelDef{
			ChannelID:   uint16(i),
			Label:       fmt.Sprintf("EEG_CH%02d", i),
			DataType:    domain.DataTypeADC_RAW_INT16,
			SampleRate:  scaleSampleRate,
			PhysicalMin: -500,
			PhysicalMax: 500,
			DigitalMin:  -32768,
			DigitalMax:  32767,
		}
	}
	return channels
}

func scaleSampleValue(sampleIdx int, channelID uint16) int16 {
	return int16((sampleIdx + int(channelID)*7) % 300)
}

// TestDBWrite32Channels512Hz verifies MVP acceptance: 32ch × 512Hz write → flush → query.
func TestDBWrite32Channels512Hz(t *testing.T) {
	db := openTestDB(t)

	const samplesPerChannel = scaleSampleRate // 1 second per channel

	study := mustCreateStudy(t, db, &domain.Study{
		Name:     "scale-32ch-512hz",
		Channels: scale32ChannelDefs(),
	})

	indices := make([]uint64, samplesPerChannel)
	values := make([]int16, samplesPerChannel)
	for i := 0; i < samplesPerChannel; i++ {
		indices[i] = uint64(i)
	}

	for ch := uint16(0); ch < scaleNumChannels; ch++ {
		for i := 0; i < samplesPerChannel; i++ {
			values[i] = scaleSampleValue(i, ch)
		}
		n, err := db.WriteSampleBatch(context.Background(), study.StudyID, ch, indices, values)
		require.NoError(t, err)
		assert.Equal(t, samplesPerChannel, n)
	}

	require.NoError(t, db.FlushMemTable(context.Background(), study.StudyID))

	got, err := db.GetStudyRecord(context.Background(), study.StudyID)
	require.NoError(t, err)
	require.Len(t, got.SSTableFiles, 1)
	assert.EqualValues(t, samplesPerChannel, got.NumSamples)

	for ch := uint16(0); ch < scaleNumChannels; ch++ {
		samples, err := db.QueryChannelByIndex(context.Background(), study.StudyID, ch, 0, samplesPerChannel)
		require.NoError(t, err, "channel %d", ch)
		require.Len(t, samples, samplesPerChannel)
		assert.Equal(t, scaleSampleValue(0, ch), samples[0])
		assert.Equal(t, scaleSampleValue(samplesPerChannel-1, ch), samples[samplesPerChannel-1])
	}
}

func BenchmarkDBWrite32Channels512Hz1Sec(b *testing.B) {
	dir := b.TempDir()
	db, err := Open(Options{
		DataDir:       dir,
		MemTableSize:  256 * 1024 * 1024,
		FlushInterval: 0,
	})
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()

	study := &domain.Study{Name: "bench-32ch", Channels: scale32ChannelDefs()}
	if err := db.CreateStudy(context.Background(), study); err != nil {
		b.Fatal(err)
	}

	const n = scaleSampleRate
	indices := make([]uint64, n)
	values := make([]int16, n)
	for i := 0; i < n; i++ {
		indices[i] = uint64(i)
	}

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for ch := uint16(0); ch < scaleNumChannels; ch++ {
			for j := 0; j < n; j++ {
				values[j] = scaleSampleValue(j, ch)
			}
			if _, err := db.WriteSampleBatch(context.Background(), study.StudyID, ch, indices, values); err != nil {
				b.Fatal(err)
			}
		}
	}
}
