package sstable

import (
	"fmt"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/sstable/blockseg"
)

const (
	tileMs      = 250
	minimumMs   = 1000
	targetBytes = 256 << 10
)

type windowPolicy uint8

const (
	archiveWindows windowPolicy = iota
	flushWindows
	compactionWindows
)

// EnableFlushWindows uses measured output sizes for adaptive lossless PCM.
// L0 never encodes both a whole block and its proposed subdivisions.
func (w *Writer) EnableFlushWindows() {
	if flushPlanner == "fixed" {
		return
	}
	w.EnableDynamicWindows()
	w.windowPolicy = flushWindows
}

// EnableCompactionWindows limits short-read amplification on L1 while
// retaining exact comparison for cuts proposed only by signal changes.
func (w *Writer) EnableCompactionWindows() {
	w.EnableDynamicWindows()
	w.windowPolicy = compactionWindows
}

// EnableDynamicWindows must precede the first block.
func (w *Writer) EnableDynamicWindows() { w.header.Flags |= domain.FileFlagDynamicWindows }

func subChunk(c domain.ColumnChunk, i, j int) domain.ColumnChunk {
	c.StartIndex += uint64(i)
	switch c.DataType {
	case domain.DataTypeADC_RAW_INT16:
		c.Samples = c.Samples[i:j:j]
	case domain.DataTypeADC_RAW_INT24:
		c.Samples24 = c.Samples24[i:j:j]
	case domain.DataTypeFLOAT32:
		c.Float32 = c.Float32[i:j:j]
	case domain.DataTypeFLOAT64:
		c.Float64 = c.Float64[i:j:j]
	case domain.DataTypeINT64:
		c.Int64 = c.Int64[i:j:j]
	}
	return c
}

func measure(c domain.ColumnChunk) eegcodec.SignalTile {
	switch c.DataType {
	case domain.DataTypeADC_RAW_INT16:
		return eegcodec.MeasureSignalTile(c.Samples)
	case domain.DataTypeADC_RAW_INT24:
		return eegcodec.MeasureSignalTile(c.Samples24)
	case domain.DataTypeFLOAT32:
		return eegcodec.MeasureSignalTile(c.Float32)
	case domain.DataTypeFLOAT64:
		return eegcodec.MeasureSignalTile(c.Float64)
	default:
		return eegcodec.MeasureSignalTile(c.Int64)
	}
}

func (w *Writer) writeDynamic(start int64, chunks []domain.ColumnChunk) error {
	if start < 0 {
		return fmt.Errorf("negative dynamic window start")
	}
	capMs := uint64(w.header.WindowDurationMs)
	rates := make([]float64, len(chunks))
	counts := make([]int, len(chunks))
	var span uint64
	for i, c := range chunks {
		if c.DataType == domain.DataTypeEVENT {
			err := w.writePhysicalBlock(start, uint32(capMs), chunks)
			if err == nil {
				w.flushHistory = flushHistory{}
			}
			return err
		}
		rates[i] = w.channelDefinition(c.ChannelID).SampleRate
		n := domain.ColumnChunkCount(c)
		counts[i] = n
		if n == 0 {
			continue
		}
		end := blockseg.SampleTimeUS(c.StartIndex+uint64(n), rates[i])
		if end <= uint64(start) {
			return fmt.Errorf("channel %d ends before window", c.ChannelID)
		}
		span = max(span, (end-uint64(start)+999)/1000)
	}
	// EDF records can be longer than the cap. Stop as soon as all channels
	// are exhausted, even if a slow clock's next sample is much later.
	at := func(i int, ms uint64) int {
		c := chunks[i]
		idx := blockseg.FirstSampleAtOrAfterTime(uint64(start)+ms*1000, rates[i])
		return int(min(uint64(counts[i]), max(idx, c.StartIndex)-c.StartIndex))
	}
	interval := func(a, b uint64) blockInterval {
		group := make([]domain.ColumnChunk, 0, len(chunks))
		for i, c := range chunks {
			lo, hi := at(i, a), at(i, b)
			if a == 0 {
				lo = 0
			}
			if hi > lo {
				group = append(group, subChunk(c, lo, hi))
			}
		}
		return blockInterval{start: start + int64(a*1000), duration: uint32(b - a), chunks: group}
	}
	if span == 0 {
		return nil
	}
	if plan := w.planFlush(start, span, chunks, rates, counts); plan.raw > 0 {
		return w.writeFlushGroup(plan, chunks, rates, interval)
	}
	// Each tile begins where the previous one ended, including across caps.
	positions := make([]int, len(chunks))
	if start != 0 {
		for i := range chunks {
			positions[i] = at(i, 0)
		}
	}
	prev := make([]eegcodec.SignalTile, len(chunks))
	w.localCuts = make(map[uint16][]uint64)
	defer func() { w.localCuts = nil }()
	var parts []blockInterval
	var base, begin uint64
	// A byte threshold is a short-read tradeoff. Archives only need
	// candidates from signal changes or changing cross-channel correlation.
	target := targetBytes
	if w.windowPolicy == archiveWindows {
		target = 0
	} else if eegcodec.IsAdaptiveBlockCodec(w.blockCodec) {
		// The scalar delta estimate omits inter-channel prediction. Give
		// bundled encoders room to amortize their shared setup.
		target *= 2
	}
	cost := 0
	bytePressure := false
	for t := uint64(0); t < span; {
		limit := min(base+capMs, span)
		end := min(t+tileMs, limit)
		var e eegcodec.WindowEvidence
		done := true
		for i, c := range chunks {
			lo, hi := positions[i], at(i, end)
			positions[i] = hi
			if hi < counts[i] {
				done = false
			}
			if limit-base <= minimumMs {
				continue
			}
			cur := measure(subChunk(c, lo, hi))
			if e.Add(prev[i], cur) && w.windowPolicy != flushWindows && t-base >= minimumMs {
				w.localCuts[c.ChannelID] = append(w.localCuts[c.ChannelID], c.StartIndex+uint64(lo))
			}
			prev[i] = cur
		}
		if t-begin >= minimumMs && limit-t >= minimumMs && e.RecommendBoundary(cost, target) {
			if w.windowPolicy == flushWindows {
				reason := "signal"
				if target > 0 && cost >= target {
					reason = "estimated-bytes"
				}
				traceFlush(start+int64(t*1000), reason, 0, 0)
			}
			bytePressure = bytePressure || (target > 0 && cost >= target)
			parts = append(parts, interval(begin, t))
			begin, cost = t, 0
		}
		cost += e.EstimatedBytes
		if done || end == limit {
			whole := interval(base, limit)
			if len(parts) > 0 {
				parts = append(parts, interval(begin, limit))
			} else if w.windowPolicy == archiveWindows {
				if cut := w.jointBoundary(whole); cut != 0 {
					parts = append(parts, interval(base, base+cut), interval(base+cut, limit))
				}
			}
			if err := w.writePlannedWindow(whole, parts, bytePressure); err != nil {
				return err
			}
			if done {
				w.flushHistory = flushHistory{}
				return nil
			}
			clear(prev)
			clear(w.localCuts)
			parts = parts[:0]
			bytePressure = false
			base, begin, cost = end, end, 0
		}
		t = end
	}
	return nil
}

func (w *Writer) writePlannedWindow(whole blockInterval, parts []blockInterval, bytePressure bool) error {
	if len(whole.chunks) == 0 {
		return nil
	}
	if len(parts) == 0 || w.windowPolicy == archiveWindows || (w.windowPolicy == compactionWindows && !bytePressure) {
		return w.chooseLayout(whole, parts)
	}
	for _, part := range parts {
		if len(part.chunks) == 0 {
			continue
		}
		if err := w.writePhysicalBlock(part.start, part.duration, part.chunks); err != nil {
			return err
		}
	}
	return nil
}
