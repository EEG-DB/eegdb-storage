package sstable

import (
	"fmt"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb-storage/internal/domain"
	"github.com/eegdb/eegdb-storage/internal/sstable/blockseg"
)

const (
	tileMs      = 250
	minimumMs   = 1000
	targetBytes = 256 << 10
)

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
	var span uint64
	for i, c := range chunks {
		if c.DataType == domain.DataTypeEVENT {
			return w.writePhysicalBlock(start, uint32(capMs), chunks)
		}
		rates[i] = w.channelDefinition(c.ChannelID).SampleRate
		n := domain.ColumnChunkCount(c)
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
		return min(domain.ColumnChunkCount(c), int(max(idx, c.StartIndex)-c.StartIndex))
	}
	prev := make([]eegcodec.SignalTile, len(chunks))
	w.localCuts = make(map[uint16][]uint64)
	defer func() { w.localCuts = nil }()
	emit := func(a, b uint64) error {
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
		if len(group) == 0 {
			return nil
		}
		return w.writePhysicalBlock(start+int64(a*1000), uint32(b-a), group)
	}
	var begin uint64
	cost := 0
	for t := uint64(0); t < span; {
		end := min(t+tileMs, begin+capMs, span)
		var e eegcodec.WindowEvidence
		done := true
		for i, c := range chunks {
			lo, hi := at(i, t), at(i, end)
			if hi < domain.ColumnChunkCount(c) {
				done = false
			}
			cur := measure(subChunk(c, lo, hi))
			if e.Add(prev[i], cur) && t-begin >= minimumMs {
				w.localCuts[c.ChannelID] = append(w.localCuts[c.ChannelID], c.StartIndex+uint64(lo))
			}
			prev[i] = cur
		}
		if t-begin >= minimumMs && span-t >= minimumMs && e.RecommendBoundary(cost, targetBytes) {
			if err := emit(begin, t); err != nil {
				return err
			}
			begin, cost = t, 0
			clear(w.localCuts)
		}
		cost += e.EstimatedBytes
		if done {
			end = min(begin+capMs, span)
		}
		if end == begin+capMs || end == span {
			if err := emit(begin, end); err != nil {
				return err
			}
			if done {
				return nil
			}
			clear(prev)
			clear(w.localCuts)
			begin, cost = end, 0
		}
		t = end
	}
	return nil
}
