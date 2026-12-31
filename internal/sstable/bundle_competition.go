package sstable

import (
	"math"
	"slices"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
)

// Writer-local feedback never retains samples. Only a measured loss of
// BOTH layouts to independent streams can suppress another comparison.
type bundleCompetition struct {
	channels        []competitionChannel
	misses, skipped int
	correlation     float64
	strict          *eegcodec.AdaptiveSelector
}

type competitionChannel struct {
	flushChannel
	end            uint64
	samples, bytes int
}

// A montage can become correlated without changing scalar sizes. Sample
// adjacent channels on the same clock using the grouping probe positions.
func (w *Writer) montageCorrelation(chunks []domain.ColumnChunk) float64 {
	var prev bundleProbe
	var total float64
	pairs := 0
	for i, c := range chunks {
		var cur bundleProbe
		if domain.ColumnChunkCount(c) >= 64 {
			switch c.DataType {
			case domain.DataTypeADC_RAW_INT16:
				probeTransitions(&cur, c.Samples)
			case domain.DataTypeADC_RAW_INT24:
				probeTransitions(&cur, c.Samples24)
			}
		}
		if i > 0 && prev.norm > 0 && cur.norm > 0 && c.StartIndex == chunks[i-1].StartIndex &&
			w.sampleRateForChannel(c.ChannelID) == w.sampleRateForChannel(chunks[i-1].ChannelID) &&
			domain.ColumnChunkCount(c) == domain.ColumnChunkCount(chunks[i-1]) {
			total += math.Abs(probeDot(prev.delta[:], cur.delta[:])) / (prev.norm * cur.norm)
			pairs++
		}
		prev = cur
	}
	return total / float64(max(1, pairs))
}

func (w *Writer) nextCompetition(chunks []domain.ColumnChunk, streams []encodedChunkResult) bundleCompetition {
	prev := w.competition
	next := bundleCompetition{channels: make([]competitionChannel, len(chunks)), correlation: w.montageCorrelation(chunks)}
	stable := len(prev.channels) == len(chunks) && math.Abs(prev.correlation-next.correlation) <= 0.25
	for i, c := range chunks {
		n := domain.ColumnChunkCount(c)
		ch := competitionChannel{
			flushChannel: flushChannel{c.ChannelID, c.DataType, w.sampleRateForChannel(c.ChannelID)},
			end:          c.StartIndex + uint64(n), samples: n, bytes: len(streams[i].data),
		}
		next.channels[i] = ch
		if stable {
			old := prev.channels[i]
			stable = old.flushChannel == ch.flushChannel && old.end == c.StartIndex && old.samples == n &&
				old.bytes > 0 && max(old.bytes-ch.bytes, ch.bytes-old.bytes) <= old.bytes/4
		}
	}
	if stable {
		next.misses, next.skipped, next.strict = prev.misses, prev.skipped, prev.strict
	}
	return next
}

func (c *bundleCompetition) skip(prev bundleCompetition) bool {
	if c.misses < bundleWinsRequired || c.skipped >= bundleAuditInterval-1 {
		return false
	}
	// Keep the last measured baseline through the skipped interval.
	c.correlation = prev.correlation
	for i := range c.channels {
		c.channels[i].bytes = prev.channels[i].bytes
	}
	c.skipped++
	return true
}

func (c *bundleCompetition) observe(independent bool) {
	c.skipped = 0
	if independent {
		c.misses = min(c.misses+1, bundleWinsRequired)
	} else {
		c.misses = 0
	}
}

// Within one block the ordered slots uniquely identify input, reference
// channel and budget. Share negative decisions as well as winning payloads.
type groupResult struct {
	slots    []int
	encoding eegcodec.BundleEncoding
}
type groupResults map[int]groupResult

func (r groupResults) lookup(slots []int) (eegcodec.BundleEncoding, bool) {
	v, ok := r[slots[0]]
	return v.encoding, ok && slices.Equal(v.slots, slots)
}
