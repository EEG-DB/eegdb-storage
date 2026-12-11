package sstable

import (
	"encoding/binary"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb-codec/pkg/wire"
	"github.com/eegdb/eegdb-storage/internal/domain"
)

const (
	bundleWinsRequired  = 2
	bundleAuditInterval = 8
)

type bundleHistoryKey struct {
	channelIDs string
	dataType   uint8
	samples    int
	rate       float64
}

type bundleObservation struct {
	algo          wire.Algo
	separateBytes int
	wins          uint8
	unchecked     uint8
}

func (o bundleObservation) reuseBudget() int {
	if o.wins < bundleWinsRequired || o.unchecked >= bundleAuditInterval {
		return 0
	}
	// Leave 20% headroom for the independent encoding to improve between audits.
	return o.separateBytes - o.separateBytes/5
}

func (o bundleObservation) confirm(algo wire.Algo, bundleBytes, separateBytes int) bundleObservation {
	// Establish history only when an actual comparison saves at least 25%.
	if bundleBytes > separateBytes-separateBytes/4 {
		return bundleObservation{}
	}
	wins := uint8(1)
	change := max(separateBytes-o.separateBytes, o.separateBytes-separateBytes)
	if algo == o.algo && o.wins > 0 && change <= o.separateBytes/8 {
		wins = min(o.wins+1, bundleWinsRequired)
		separateBytes = min(separateBytes, o.separateBytes)
	}
	return bundleObservation{algo: algo, separateBytes: separateBytes, wins: wins}
}

type bundleGroup struct {
	key             bundleHistoryKey
	indices         []int
	ids             []uint16
	values16        [][]int16
	values24        [][]int32
	reused          bool
	retryComparison bool
}

func (w *Writer) planBundleGroups(chunks []domain.ColumnChunk) []bundleGroup {
	if w.lossyCodec != eegcodec.LossyCodecNone || !bundleCodecEnabled(w.blockCodec) {
		return nil
	}
	groups := w.bundleEligibleGroups(chunks)
	plans := make([]bundleGroup, 0, len(groups))
	for _, indices := range groups {
		first := chunks[indices[0]]
		group := bundleGroup{indices: indices, ids: make([]uint16, len(indices))}
		var keyIDs []byte
		if w.adaptiveSelector != nil && w.sharedHuffmanFrameDurationSec == 0 && w.columnarFrameDurationSec == 0 {
			keyIDs = make([]byte, 0, 2*len(indices))
		}
		if first.DataType == domain.DataTypeADC_RAW_INT16 {
			group.values16 = make([][]int16, len(indices))
		} else {
			group.values24 = make([][]int32, len(indices))
		}
		for i, index := range indices {
			chunk := chunks[index]
			group.ids[i] = chunk.ChannelID
			if keyIDs != nil {
				keyIDs = binary.LittleEndian.AppendUint16(keyIDs, chunk.ChannelID)
			}
			if group.values16 != nil {
				group.values16[i] = chunk.Samples
			} else {
				group.values24[i] = chunk.Samples24
			}
		}
		group.key = bundleHistoryKey{
			channelIDs: string(keyIDs),
			dataType:   first.DataType,
			samples:    domain.ColumnChunkCount(first),
			rate:       w.sampleRateForChannel(first.ChannelID),
		}
		plans = append(plans, group)
	}
	return plans
}

func (g bundleGroup) encodedBytes(bundle eegcodec.BundleEncoding) int {
	return len(bundle.Payload) + len(g.ids)*eegcodec.BundleChannelDescSize
}

func (g bundleGroup) tryCached(selector *eegcodec.AdaptiveSelector, budget int) (eegcodec.BundleEncoding, bool, error) {
	if g.values16 != nil {
		return selector.TryCachedBundleInt16(g.ids, g.values16, g.key.rate, budget)
	}
	return selector.TryCachedBundleInt24(g.ids, g.values24, g.key.rate, budget)
}

func (g bundleGroup) selectWithReference(w *Writer, separate []encodedChunkResult, budget int, audit bool) (eegcodec.BundleEncoding, error) {
	if w.adaptiveSelector == nil {
		if g.values16 != nil {
			return eegcodec.EncodeAdaptiveBundleInt16(g.values16, g.ids, g.key.rate, w.blockCodec, 0, false, budget)
		}
		return eegcodec.EncodeAdaptiveBundleInt24(g.values24, g.ids, g.key.rate, w.blockCodec, 0, false, budget)
	}
	profiles := make([]eegcodec.AdaptiveProfile, len(g.indices))
	for i, index := range g.indices {
		profiles[i] = separate[index].profile
	}
	if g.values16 != nil {
		if !audit {
			result, decided, err := w.adaptiveSelector.TryCachedBundleInt16WithProfiles(g.ids, g.values16, profiles, g.key.rate, budget)
			if decided || err != nil {
				return result, err
			}
		}
		return w.adaptiveSelector.ExploreBundleInt16WithProfiles(g.ids, g.values16, profiles, g.key.rate, budget)
	}
	if !audit {
		result, decided, err := w.adaptiveSelector.TryCachedBundleInt24WithProfiles(g.ids, g.values24, profiles, g.key.rate, budget)
		if decided || err != nil {
			return result, err
		}
	}
	return w.adaptiveSelector.ExploreBundleInt24WithProfiles(g.ids, g.values24, profiles, g.key.rate, budget)
}

// Low-cardinality channels keep their measured scalar coding rather than
// weakening the budget/reference choice for a waveform bundle.
func (g bundleGroup) withoutDiscreteMembers(separate []encodedChunkResult) bundleGroup {
	out := bundleGroup{key: g.key}
	for member, index := range g.indices {
		var header ChunkHeader
		data := separate[index].data
		if header.Deserialize(separate[index].header) == nil && header.CompressAlgo == uint8(wire.AlgoColumnar) && len(data) >= 2 && data[1] <= 1 {
			continue
		}
		out.indices = append(out.indices, index)
		out.ids = append(out.ids, g.ids[member])
		if g.values16 != nil {
			out.values16 = append(out.values16, g.values16[member])
		} else {
			out.values24 = append(out.values24, g.values24[member])
		}
	}
	return out
}
