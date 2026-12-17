package sstable

import (
	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
)

// This is a screening estimate, not a lower bound. Leave a 15% allowance
// for model error and stream history. Passing a screen never approves a split.
func (w *Writer) payloadBudget(c domain.ColumnChunk, rate float64) int {
	var n int
	switch c.DataType {
	case domain.DataTypeADC_RAW_INT16:
		_, n = eegcodec.EstimateBalancedPCM(c.Samples, rate, w.segmentDurationSec)
	case domain.DataTypeADC_RAW_INT24:
		_, n = eegcodec.EstimateBalancedPCM(c.Samples24, rate, w.segmentDurationSec)
	}
	return n - n*15/100
}

func (w *Writer) screenSplit(parts []blockInterval, budget int) bool {
	if w.blockCodec != eegcodec.BlockCodecBalanced || w.lossyCodec != eegcodec.LossyCodecNone || w.columnarFrameDurationSec != 0 || w.sharedHuffmanFrameDurationSec != 0 {
		return false
	}
	for _, p := range parts {
		if len(p.chunks) == 0 {
			continue
		}
		// A scalar estimate cannot price inter-channel prediction.
		for _, indices := range w.bundleEligibleGroups(p.chunks) {
			if len(w.localCuts) > 0 || len(appendCorrelatedGroups(nil, p.chunks, indices, false)) != 0 {
				return false
			}
		}
		budget -= w.framingCost(p)
		for _, c := range p.chunks {
			if len(w.localCuts[c.ChannelID]) > 0 {
				continue
			}
			budget -= w.payloadBudget(c, w.sampleRateForChannel(c.ChannelID))
		}
	}
	return budget <= 0
}
