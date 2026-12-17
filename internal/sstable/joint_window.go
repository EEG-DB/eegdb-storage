package sstable

import (
	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/sstable/blockseg"
)

// jointBoundary proposes one extra layout when marginal channel statistics
// stay stable but cross-channel prediction switches on or off. The existing
// exact comparison includes block headers, descriptors and directory costs.
func (w *Writer) jointBoundary(whole blockInterval) uint64 {
	if len(whole.chunks) < 2 || whole.duration < 4*minimumMs || w.lossyCodec != eegcodec.LossyCodecNone ||
		(w.blockCodec != eegcodec.BlockCodecBalanced && w.blockCodec != eegcodec.BlockCodecSmallest) ||
		w.columnarFrameDurationSec != 0 || w.sharedHuffmanFrameDurationSec != 0 {
		return 0
	}
	var best uint64
	var bestBytes float64
	for _, group := range w.bundleEligibleGroups(whole.chunks) {
		first := whole.chunks[group[0]]
		rate := w.sampleRateForChannel(first.ChannelID)
		if rate < 17 {
			continue
		}
		var gain [4]float64
		valid := 0
		// Use the aligned first channel as the common MC/Graph reference.
		for t := uint64(0); t+minimumMs <= uint64(whole.duration); t += minimumMs {
			start := uint64(whole.start) + t*1000
			lo := blockseg.FirstSampleAtOrAfterTime(start, rate)
			hi := blockseg.FirstSampleAtOrAfterTime(start+minimumMs*1000, rate)
			if hi > first.StartIndex+uint64(domain.ColumnChunkCount(first)) {
				break
			}
			if lo < first.StartIndex || hi <= lo || hi-lo < 17 {
				valid = 0
				continue
			}
			a, b := lo-first.StartIndex, hi-first.StartIndex
			var total float64
			for _, index := range group[1:] {
				ch := whole.chunks[index]
				if first.DataType == domain.DataTypeADC_RAW_INT16 {
					total += eegcodec.ReferenceGain(ch.Samples[a:b], first.Samples[a:b])
				} else {
					total += eegcodec.ReferenceGain(ch.Samples24[a:b], first.Samples24[a:b])
				}
			}
			gain = [4]float64{gain[1], gain[2], gain[3], total / float64(len(group)-1)}
			valid++
			if valid < len(gain) {
				continue
			}
			// Require two consecutive observations on each side. Ignore
			// changes between two already profitable reference regimes.
			strong, weak := min(gain[0], gain[1]), max(gain[2], gain[3])
			if gain[0] < gain[3] {
				strong, weak = min(gain[2], gain[3]), max(gain[0], gain[1])
			}
			if weak > .25 || strong-weak < 1 {
				continue
			}
			cut := t - minimumMs
			bytes := (strong - weak) * float64(len(group)-1) * rate * float64(min(cut, uint64(whole.duration)-cut)) / 8000
			if bytes > bestBytes {
				best, bestBytes = cut, bytes
			}
		}
	}
	if bestBytes < float64(BlockIndexEntrySize+BlockHeaderSize+BlockFooterSize+(len(w.channels)+7)/8+len(whole.chunks)*ChunkHeaderSize) {
		return 0
	}
	return best
}
