package sstable

import (
	"math/rand"
	"testing"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/require"
)

func TestCompetitionAuditAndReset(t *testing.T) {
	const n = 512
	rng := rand.New(rand.NewSource(99))
	w := &Writer{channelSlots: map[uint16]int{0: 0, 1: 1}, channels: make([]domain.ChannelDef, 2)}
	streams := make([]encodedChunkResult, 2)
	chunks := make([]domain.ColumnChunk, 2)
	for i := range chunks {
		w.channels[i].SampleRate = n
		x := make([]int16, n)
		for j := range x {
			x[j] = int16(rng.Intn(2000))
		}
		chunks[i] = domain.ColumnChunk{ChannelID: uint16(i), DataType: domain.DataTypeADC_RAW_INT16, Samples: x}
		streams[i].data = make([]byte, 200)
	}
	for step := range bundleWinsRequired + bundleAuditInterval {
		for i := range chunks {
			chunks[i].StartIndex = uint64(step * n)
		}
		next := w.nextCompetition(chunks, streams)
		skipped := next.skip(w.competition)
		require.Equal(t, step >= bundleWinsRequired && step < bundleWinsRequired+bundleAuditInterval-1, skipped)
		if !skipped {
			next.observe(true)
		}
		w.competition = next
	}
	for i := range chunks {
		chunks[i].StartIndex += n
	}
	w.competition.strict = eegcodec.NewAdaptiveSelector(eegcodec.BlockCodecSmallest)
	next := w.nextCompetition(chunks, streams)
	require.Same(t, w.competition.strict, next.strict)
	require.NotSame(t, w.competition.strict, w.trialEncoder().competition.strict)
	next.observe(false)
	require.Zero(t, next.misses)
	require.Equal(t, bundleWinsRequired, w.competition.misses)
	reset := func() {
		c := w.nextCompetition(chunks, streams)
		require.Zero(t, c.misses)
		require.Nil(t, c.strict)
	}
	chunks[0].StartIndex++
	reset()
	chunks[0].StartIndex--
	w.channels[0].SampleRate++
	reset()
	w.channels[0].SampleRate--
	streams[0].data = streams[0].data[:100]
	reset()
	streams[0].data = streams[0].data[:200]
	chunks[1].Samples = chunks[0].Samples
	reset()
}

func TestBundleGroupResultsMatchOrderedMembers(t *testing.T) {
	for _, used := range []bool{false, true} {
		cached := eegcodec.BundleEncoding{Used: used}
		if used {
			cached.Payload = []byte{1, 2, 3}
		}
		results := groupResults{2: {slots: []int{2, 1, 0}, encoding: cached}}
		got, ok := results.lookup([]int{2, 1, 0})
		require.True(t, ok)
		require.Equal(t, cached, got)
		for _, other := range [][]int{{2, 0, 1}, {1, 2, 0}, {2, 1}} {
			_, ok = results.lookup(other)
			require.False(t, ok)
		}
	}
}
