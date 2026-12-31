package sstable

import (
	"math"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/sstable/blockseg"
)

const (
	flushRawTarget     = 2 << 20
	flushSplitTrigger  = 768 << 10
	flushEncodedTarget = 512 << 10
)

// Keep only the identity and output density of the last complete group.
// Never retain sample slices across windows.
type flushChannel struct {
	id   uint16
	kind uint8
	rate float64
}

type flushHistory struct {
	channels []flushChannel
	codec    eegcodec.BlockCodec
	nextUS   uint64
	ratio    float64
}

func (h *flushHistory) matches(start uint64, codec eegcodec.BlockCodec, chunks []domain.ColumnChunk, rates []float64) bool {
	if h.ratio == 0 || start != h.nextUS || h.codec != codec || len(h.channels) != len(chunks) {
		return false
	}
	for i, c := range chunks {
		if h.channels[i] != (flushChannel{c.ChannelID, c.DataType, rates[i]}) {
			return false
		}
	}
	return true
}

func (h *flushHistory) observe(next uint64, codec eegcodec.BlockCodec, chunks []domain.ColumnChunk, rates []float64, prior, observed float64) {
	if prior == 0 {
		h.channels = h.channels[:0]
		for i, c := range chunks {
			h.channels = append(h.channels, flushChannel{c.ChannelID, c.DataType, rates[i]})
		}
		h.codec = codec
		h.ratio = observed
	} else {
		h.ratio = (3*prior + observed) / 4
	}
	h.nextUS = next
}

// Targets are soft. Even a subsecond window has room for one block.
func flushParts(raw, spanMS uint64, ratio float64) (uint64, string) {
	if raw == 0 || spanMS == 0 {
		return 0, "empty"
	}
	parts := 1 + (raw-1)/flushRawTarget
	reason := "whole"
	if parts > 1 {
		reason = "raw"
	}
	if expected := float64(raw) * ratio; expected > flushSplitTrigger {
		if n := uint64(math.Ceil(expected / flushEncodedTarget)); n > parts {
			parts, reason = n, "feedback"
		}
	}
	if limit := max(uint64(1), spanMS/minimumMs); parts > limit {
		return limit, "duration"
	}
	return parts, reason
}

// spanMS is bounded by the uint32 file cap. Each boundary is relative
// to the same origin, so rounding cannot accumulate across parts.
func flushBoundary(spanMS, i, parts uint64) uint64 { return i * spanMS / parts }

type flushPlan struct {
	startUS  int64
	spanMS   uint64
	raw      uint64
	prior    float64
	complete bool
}

// A zero raw size sends the group to the general scanner. Compare indices
// at the cap: with fractional rates the next sample can be beyond the cap
// even when all samples fit in the window.
func (w *Writer) planFlush(start int64, span uint64, chunks []domain.ColumnChunk, rates []float64, counts []int) flushPlan {
	if w.windowPolicy != flushWindows || flushPlanner != "feedback" || !eegcodec.IsAdaptiveBlockCodec(w.blockCodec) ||
		w.lossyCodec != eegcodec.LossyCodecNone || w.sharedHuffmanFrameDurationSec != 0 || w.columnarFrameDurationSec != 0 {
		return flushPlan{}
	}
	capMS := uint64(w.header.WindowDurationMs)
	end := uint64(start) + capMS*1000
	plan := flushPlan{startUS: start, spanMS: min(span, capMS), complete: true}
	aligned := true
	for i, c := range chunks {
		n := uint64(counts[i])
		if n == 0 {
			return flushPlan{}
		}
		switch c.DataType {
		case domain.DataTypeADC_RAW_INT16:
			plan.raw += n * 2
		case domain.DataTypeADC_RAW_INT24:
			plan.raw += n * 3
		default:
			return flushPlan{}
		}
		first := blockseg.FirstSampleAtOrAfterTime(uint64(start), rates[i])
		limit := blockseg.FirstSampleAtOrAfterTime(end, rates[i])
		if c.StartIndex < first || c.StartIndex >= limit || n > limit-c.StartIndex {
			return flushPlan{}
		}
		aligned = aligned && c.StartIndex == first
		plan.complete = plan.complete && c.StartIndex == first && c.StartIndex+n == limit
	}
	// An aligned tail can use the preceding estimate, but cannot train it.
	if aligned && w.flushHistory.matches(uint64(start), w.blockCodec, chunks, rates) {
		plan.prior = w.flushHistory.ratio
	}
	return plan
}

func (w *Writer) writeFlushGroup(p flushPlan, chunks []domain.ColumnChunk, rates []float64, interval func(uint64, uint64) blockInterval) error {
	parts, reason := flushParts(p.raw, p.spanMS, p.prior)
	traceFlush(p.startUS, reason, parts, p.prior)
	before := w.currentOffset
	if parts == 1 {
		if err := w.writePhysicalBlock(p.startUS, uint32(p.spanMS), chunks); err != nil {
			return err
		}
	} else {
		var lo uint64
		for i := uint64(1); i <= parts; i++ {
			hi := flushBoundary(p.spanMS, i, parts)
			part := interval(lo, hi)
			lo = hi
			if len(part.chunks) == 0 {
				continue
			}
			if err := w.writePhysicalBlock(part.start, part.duration, part.chunks); err != nil {
				return err
			}
		}
	}
	// Update once after all physical blocks succeed, including headers and CRCs.
	if p.complete {
		observed := float64(w.currentOffset-before) / float64(p.raw)
		w.flushHistory.observe(uint64(p.startUS)+p.spanMS*1000, w.blockCodec, chunks, rates, p.prior, observed)
	} else {
		w.flushHistory = flushHistory{}
	}
	return nil
}
