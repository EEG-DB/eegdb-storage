package sstable

import (
	"encoding/binary"
	"math"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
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
	return w.planGroups(chunks, w.blockCodec == eegcodec.BlockCodecSmallest)
}
func (w *Writer) planGroups(chunks []domain.ColumnChunk, archive bool) []bundleGroup {
	if w.lossyCodec != eegcodec.LossyCodecNone || !bundleCodecEnabled(w.blockCodec) {
		return nil
	}
	groups := w.bundleEligibleGroups(chunks)
	if w.adaptiveSelector != nil {
		var correlated [][]int
		for _, indices := range groups {
			correlated = appendCorrelatedGroups(correlated, chunks, indices, archive)
		}
		groups = correlated
	}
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

// Probe a few contiguous runs so offsets between electrodes do not dominate
// grouping. The probe only proposes trials. Final selection compares encoded
// bytes, including descriptors, against the scalar encodings or reuse budget.
const (
	probeRuns   = 6
	probeWidth  = 8
	probePrefix = 4 * probeWidth
)

type bundleProbe struct {
	delta                  [probeRuns * probeWidth]float64
	energy, norm, tailNorm float64
	group                  int
	rows                   []int
	joint                  bool
}

func probeDot(x, y []float64) float64 {
	var sum float64
	for i, d := range x {
		sum += d * y[i]
	}
	return sum
}

func probeTransitions[T int16 | int32](p *bundleProbe, x []T) {
	var prefixEnergy float64
	for k := range probeRuns {
		start := k * (len(x) - probeWidth - 1) / (probeRuns - 1)
		if k*probeWidth == probePrefix {
			prefixEnergy = p.energy
		}
		for j := range probeWidth {
			d := float64(x[start+j+1]) - float64(x[start+j])
			p.delta[k*probeWidth+j] = d
			p.energy += d * d
		}
	}
	p.norm = math.Sqrt(p.energy)
	p.tailNorm = math.Sqrt(p.energy - prefixEnergy)
}

// A derived channel such as A-B can be the only link between its parents.
// Probe a second singleton only when forming a new archive group. Avoid
// joining existing groups or expanding one on weak evidence.
func jointParent(probes []bundleProbe, i, first int) int {
	p := &probes[i]
	a := &probes[p.group]
	ap := probeDot(a.delta[:], p.delta[:]) / (a.norm * p.norm)
	if ap*ap >= .90 {
		return -1
	}
	for j := first; j < i; j++ {
		b := &probes[j]
		if j == p.group || b.energy == 0 || b.group != j || len(b.rows) != 0 {
			continue
		}
		bp := probeDot(b.delta[:], p.delta[:]) / (b.norm * p.norm)
		if math.Abs(bp) < .48 {
			continue
		}
		ab := probeDot(a.delta[:], b.delta[:]) / (a.norm * b.norm)
		if math.Abs(ab) < .35 && ap*ap+bp*bp-2*ap*bp*ab > .90*(1-ab*ab) {
			return j
		}
	}
	return -1
}

func appendCorrelatedGroups(dst [][]int, chunks []domain.ColumnChunk, indices []int, archive bool) [][]int {
	if domain.ColumnChunkCount(chunks[indices[0]]) < 64 {
		return append(dst, indices)
	}
	// Bound the search on wide montages. An inverted parent also works for
	// Graph Rice, so score absolute correlation of the sampled differences.
	window, minCorrelation := 16, math.Sqrt(.40)
	if archive {
		window, minCorrelation = 64, .5
	}
	// Typical montages need no heap scratch. Allocate member lists only
	// for groups that have at least one correlated pair.
	var local [64]bundleProbe
	probes := local[:]
	if len(indices) > len(probes) {
		probes = make([]bundleProbe, len(indices))
	}
	probes = probes[:len(indices)]
	for i, idx := range indices {
		c, p := &chunks[idx], &probes[i]
		if c.DataType == domain.DataTypeADC_RAW_INT16 {
			probeTransitions(p, c.Samples)
		} else {
			probeTransitions(p, c.Samples24)
		}
		if p.energy == 0 {
			continue
		}
		p.group = i
		best := minCorrelation * p.norm
		for j := max(0, i-window); j < i; j++ {
			q := &probes[j]
			if q.energy == 0 {
				continue
			}
			dot := probeDot(p.delta[:probePrefix], q.delta[:probePrefix])
			// Cauchy-Schwarz bounds the contribution of the remaining runs.
			if math.Abs(dot)+p.tailNorm*q.tailNorm <= best*q.norm {
				continue
			}
			score := math.Abs(dot + probeDot(p.delta[probePrefix:], q.delta[probePrefix:]))
			if score > best*q.norm {
				best = score / q.norm
				p.group = q.group
			}
		}
		if archive && p.group != i && len(probes[p.group].rows) == 0 {
			if other := jointParent(probes, i, max(0, i-window)); other >= 0 {
				g, h := min(other, p.group), max(other, p.group)
				p.group, probes[h].group = g, g
				probes[g].joint = true
				probes[g].rows = []int{g, h, i}
				continue
			}
		}
		if g := p.group; g != i {
			rows := probes[g].rows
			if len(rows) == 0 {
				rows = append(rows, g)
			}
			probes[g].rows = append(rows, i)
		}
	}
	for i := range probes {
		rows := probes[i].rows
		if len(rows) < 2 {
			continue
		}
		// Keep the two references before the dependent channel.
		if probes[i].joint {
			for j, row := range rows {
				rows[j] = indices[row]
			}
			dst = append(dst, rows)
			continue
		}
		// Prefer the channel with minimum total unit-reference residual
		// energy. Keep the original order on near-ties for stable reuse keys.
		var sum bundleProbe
		for _, row := range rows {
			p := &probes[row]
			sum.energy += p.energy
			for j := range p.delta {
				sum.delta[j] += p.delta[j]
			}
		}
		first := &probes[rows[0]]
		n := float64(len(rows))
		limit := .95 * (sum.energy + n*first.energy - 2*probeDot(first.delta[:], sum.delta[:]))
		ref := 0
		for i, row := range rows {
			p := &probes[row]
			if cost := sum.energy + n*p.energy - 2*probeDot(p.delta[:], sum.delta[:]); cost < limit {
				limit, ref = cost, i
			}
			rows[i] = indices[row]
		}
		id := rows[ref]
		copy(rows[1:ref+1], rows[:ref])
		rows[0] = id
		dst = append(dst, rows)
	}
	return dst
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

func (g bundleGroup) selectWithReference(w *Writer, selector *eegcodec.AdaptiveSelector, separate []encodedChunkResult, budget int, audit bool) (eegcodec.BundleEncoding, error) {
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
		return selector.SelectBundleInt16WithProfiles(g.ids, g.values16, profiles, g.key.rate, budget, audit)
	}
	return selector.SelectBundleInt24WithProfiles(g.ids, g.values24, profiles, g.key.rate, budget, audit)
}

// Low-cardinality channels keep their measured scalar coding rather than
// weakening the budget/reference choice for a waveform bundle.
func (g bundleGroup) withoutDiscreteMembers(separate []encodedChunkResult) bundleGroup {
	// The plan owns these slices. Compact in place and avoid allocating a
	// second copy when all channels use waveform codecs.
	kept := 0
	for member, index := range g.indices {
		header, data := separate[index].header, separate[index].data
		if len(header) >= ChunkHeaderSize && header[3] == uint8(wire.AlgoColumnar) && len(data) >= 2 && data[1] <= 1 {
			continue
		}
		if kept != member {
			g.indices[kept], g.ids[kept] = index, g.ids[member]
			if g.values16 != nil {
				g.values16[kept] = g.values16[member]
			} else {
				g.values24[kept] = g.values24[member]
			}
		}
		kept++
	}
	if kept != len(g.indices) {
		g.indices, g.ids = g.indices[:kept], g.ids[:kept]
		if g.values16 != nil {
			g.values16 = g.values16[:kept]
		} else {
			g.values24 = g.values24[:kept]
		}
		// A budget measured on a subset must never train the original key.
		g.key.channelIDs = ""
	}
	return g
}
