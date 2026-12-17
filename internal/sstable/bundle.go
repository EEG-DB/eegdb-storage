package sstable

import (
	"fmt"
	"math"
	"runtime"
	"sync"
	"sync/atomic"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
)

const blockFlagHasBundle uint16 = 1

func bundleCodecEnabled(codec eegcodec.BlockCodec) bool {
	return codec == eegcodec.BlockCodecBalanced || codec == eegcodec.BlockCodecSmallest || codec == eegcodec.BlockCodecFLAC
}

type encodedChunkResult struct {
	header     []byte
	data       []byte
	totalBytes int
	profile    eegcodec.AdaptiveProfile
	offer      []byte
}

type bundleGroupKey struct {
	dataType uint8
	count    int
	start    uint64
	rateBits uint64
}

// bundleEligibleGroups returns every aligned sampling cohort, rather than only
// the cohort matching the first signal. This lets EEG/EOG/status channels with
// different rates form independent bundles inside the same physical block.
func (w *Writer) bundleEligibleGroups(chunks []domain.ColumnChunk) [][]int {
	if len(chunks) < 2 {
		return nil
	}
	// Most EDF windows have one aligned cohort. Keep that cohort in slot
	// zero and allocate a lookup table only if another sample clock occurs.
	var first bundleGroupKey
	var groups [][]int
	var slots map[bundleGroupKey]int
	for index, chunk := range chunks {
		if chunk.DataType != domain.DataTypeADC_RAW_INT16 && chunk.DataType != domain.DataTypeADC_RAW_INT24 {
			continue
		}
		count := domain.ColumnChunkCount(chunk)
		if count == 0 {
			continue
		}
		key := bundleGroupKey{
			dataType: chunk.DataType,
			count:    count,
			start:    chunk.StartIndex,
			rateBits: math.Float64bits(w.sampleRateForChannel(chunk.ChannelID)),
		}
		if len(groups) == 0 {
			first = key
			groups = append(groups, make([]int, 0, len(chunks)))
		}
		slot := 0
		if key != first {
			if slots == nil {
				slots = make(map[bundleGroupKey]int)
			}
			slot = slots[key]
			if slot == 0 {
				slot = len(groups)
				slots[key] = slot
				groups = append(groups, nil)
			}
		}
		groups[slot] = append(groups[slot], index)
	}
	out := groups[:0]
	for _, group := range groups {
		if len(group) >= 2 {
			out = append(out, group)
		}
	}
	return out
}

type selectedBundle struct {
	payload []byte
	algo    wire.Algo
}

type bundleMemberRef struct {
	bundleIndex int
	memberIndex int
}

func (w *Writer) assembleBlockData(windowStartOffsetUS int64, chunks []domain.ColumnChunk) ([]byte, bool, error) {
	return w.assembleBlockWithOffers(windowStartOffsetUS, chunks, nil)
}

func (w *Writer) assembleBlockWithOffers(windowStartOffsetUS int64, chunks []domain.ColumnChunk, offers *[]modelOffer) ([]byte, bool, error) {
	groups := w.planBundleGroups(chunks)
	var bundles []selectedBundle
	bundleMembers := make(map[int]bundleMemberRef)
	addBundle := func(group []int, selected eegcodec.BundleEncoding) {
		bundleIndex := len(bundles)
		bundles = append(bundles, selectedBundle{payload: selected.Payload, algo: selected.Algo})
		for memberIndex, chunkIndex := range group {
			bundleMembers[chunkIndex] = bundleMemberRef{bundleIndex: bundleIndex, memberIndex: memberIndex}
		}
	}

	var nextHistory map[bundleHistoryKey]bundleObservation
	if w.adaptiveSelector != nil && w.sharedHuffmanFrameDurationSec == 0 && w.columnarFrameDurationSec == 0 && len(groups) > 0 {
		nextHistory = make(map[bundleHistoryKey]bundleObservation, len(groups))
		for i := range groups {
			group := &groups[i]
			// An archive candidate can beat a previously dominant bundle.
			// Measure this block's independent payloads before reusing it.
			if w.blockCodec == eegcodec.BlockCodecSmallest && group.values16 != nil {
				continue
			}
			prior := w.bundleHistory[group.key]
			budget := prior.reuseBudget()
			if budget == 0 {
				continue
			}
			result, decided, err := group.tryCached(w.adaptiveSelector, budget)
			if err == nil && decided && result.Used && result.Algo == prior.algo && group.encodedBytes(result) < budget {
				addBundle(group.indices, result)
				group.reused = true
				prior.unchecked++
				nextHistory[group.key] = prior
			} else {
				group.retryComparison = true
			}
		}
	}

	separate := make([]encodedChunkResult, len(chunks))
	count := len(chunks)
	var independent []int
	if len(bundleMembers) > 0 {
		independent = make([]int, 0, count-len(bundleMembers))
		for index := range chunks {
			if _, bundled := bundleMembers[index]; !bundled {
				independent = append(independent, index)
			}
		}
		count = len(independent)
	}
	if err := encodeSeparateChunks(count, func(index int) error {
		if independent != nil {
			index = independent[index]
		}
		var offer []byte
		hdr, data, profile, err := w.encodeChunkWithOffer(chunks[index], windowStartOffsetUS, &offer)
		if err != nil {
			return err
		}
		separate[index] = encodedChunkResult{
			offer:      offer,
			header:     hdr,
			data:       data,
			totalBytes: len(hdr) + len(data),
			profile:    profile,
		}
		return nil
	}); err != nil {
		return nil, false, err
	}

	for _, group := range groups {
		if group.reused {
			continue
		}
		if w.adaptiveSelector != nil {
			group = group.withoutDiscreteMembers(separate)
			if len(group.indices) < 2 {
				continue
			}
		}
		budget := 0
		for _, index := range group.indices {
			budget += len(separate[index].data)
			if separate[index].header[3] == domain.CompressSharedHuffmanRef {
				entry := w.sharedHuffmanModels[chunks[index].ChannelID]
				if !w.sharedHuffmanModelsUsed[entry.id] {
					budget += modelEntryBytes + len(entry.data)
				}
			}
		}
		if budget <= len(group.indices)*eegcodec.BundleChannelDescSize {
			continue
		}
		prior := w.bundleHistory[group.key]
		audit := group.retryComparison || prior.unchecked > 0
		selected, err := group.selectWithReference(w, separate, budget, audit)
		if err != nil {
			return nil, false, err
		}
		if selected.Used {
			addBundle(group.indices, selected)
			if nextHistory != nil && group.key.channelIDs != "" {
				if group.retryComparison {
					prior = bundleObservation{}
				}
				if observation := prior.confirm(selected.Algo, group.encodedBytes(selected), budget); observation.wins > 0 {
					nextHistory[group.key] = observation
				}
			}
		}
	}

	bitmapBytes := (len(w.channels) + 7) / 8
	bundleOffsets := make([]uint32, len(bundles))
	nextBundleOffset := BlockHeaderSize + bitmapBytes
	for index, encoded := range separate {
		if _, bundled := bundleMembers[index]; bundled {
			nextBundleOffset += ChunkHeaderSize + eegcodec.BundleChannelDescSize
		} else {
			nextBundleOffset += encoded.totalBytes
		}
	}
	for index, bundle := range bundles {
		bundleOffsets[index] = uint32(nextBundleOffset)
		nextBundleOffset += len(bundle.payload)
	}

	// Reserve room for the block header and footer so the writer can seal this
	// same buffer without copying the assembled payload.
	if uint64(nextBundleOffset) > math.MaxUint32-BlockFooterSize {
		return nil, false, fmt.Errorf("block exceeds wire size limit")
	}
	body := make([]byte, BlockHeaderSize+bitmapBytes, nextBundleOffset+BlockFooterSize)
	bitmap := body[BlockHeaderSize:]
	for _, chunk := range chunks {
		bit := int(chunk.ChannelID)
		if bit < len(bitmap)*8 {
			bitmap[bit/8] |= 1 << uint(bit%8)
		}
	}

	for i, ec := range separate {
		if ref, ok := bundleMembers[i]; ok {
			bundle := bundles[ref.bundleIndex]
			hdr, desc, err := w.encodeBundleRefChunk(chunks[i], windowStartOffsetUS, ref.memberIndex, bundleOffsets[ref.bundleIndex], bundle.algo)
			if err != nil {
				return nil, false, err
			}
			body = append(body, hdr...)
			body = append(body, desc...)
		} else {
			// Bundle descriptors contain absolute offsets within the block.
			// Keep these blocks immutable after layout selection.
			if len(bundles) == 0 && offers != nil && ec.offer != nil {
				*offers = append(*offers, modelOffer{start: len(body), end: len(body) + ec.totalBytes, channel: chunks[i].ChannelID, payload: ec.offer})
			}
			body = append(body, ec.header...)
			body = append(body, ec.data...)
		}
	}
	for _, bundle := range bundles {
		body = append(body, bundle.payload...)
	}
	// Only the final block layout can establish which model references survive
	// bundle selection. Commit usage after all encoding succeeds.
	for index, encoded := range separate {
		if _, bundled := bundleMembers[index]; bundled || len(encoded.header) < ChunkHeaderSize {
			continue
		}
		if encoded.header[3] == domain.CompressSharedHuffmanRef {
			id, err := eegcodec.ReferencedSharedHuffmanModelID(encoded.data)
			if err != nil {
				return nil, false, err
			}
			w.sharedHuffmanModelsUsed[id] = true
		}
	}

	w.bundleHistory = nextHistory
	return body, len(bundles) > 0, nil
}

func encodeSeparateChunks(count int, encode func(int) error) error {
	workers := min(count, runtime.GOMAXPROCS(0), 8)
	if workers <= 1 {
		for index := 0; index < count; index++ {
			if err := encode(index); err != nil {
				return err
			}
		}
		return nil
	}

	errs := make([]error, count)
	var next atomic.Int64
	var wg sync.WaitGroup
	for worker := 0; worker < workers; worker++ {
		wg.Go(func() {
			for index := int(next.Add(1)) - 1; index < count; index = int(next.Add(1)) - 1 {
				errs[index] = encode(index)
			}
		})
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

func (w *Writer) encodeBundleRefChunk(chunk domain.ColumnChunk, windowStartOffsetUS int64, bundleChannelIndex int, bundleOffset uint32, algo wire.Algo) ([]byte, []byte, error) {
	numSamples := uint32(domain.ColumnChunkCount(chunk))
	if chunk.DataType != domain.DataTypeADC_RAW_INT16 && chunk.DataType != domain.DataTypeADC_RAW_INT24 {
		return nil, nil, fmt.Errorf("bundle ref: unsupported data type %d", chunk.DataType)
	}
	sampleStartOffsetInWindow, err := w.sampleStartOffsetInWindow(chunk, windowStartOffsetUS)
	if err != nil {
		return nil, nil, err
	}
	desc := eegcodec.SerializeBundleChannelDesc(eegcodec.BundleChannelDesc{
		ChannelIndex:     uint16(bundleChannelIndex),
		BundleDataOffset: bundleOffset,
	})
	header := ChunkHeader{
		ChannelID:                 chunk.ChannelID,
		DataType:                  chunk.DataType,
		CompressAlgo:              uint8(algo),
		NumSamples:                numSamples,
		CompressedSize:            uint32(len(desc)),
		SampleStartOffsetInWindow: sampleStartOffsetInWindow,
	}
	return sealChunkHeader(header, desc), desc, nil
}

func blockHasBundle(hdr BlockHeader) bool {
	return hdr.Flags&blockFlagHasBundle != 0
}

func extractBlockBundleAt(blockData []byte, hdr BlockHeader, bundleOffset uint32) ([]byte, error) {
	if !blockHasBundle(hdr) {
		return nil, nil
	}
	footerStart := len(blockData) - BlockFooterSize
	if footerStart < BlockHeaderSize {
		return nil, fmt.Errorf("bundle: block too short")
	}
	// Walk references to locate the next bundle. Bundle payloads are appended in
	// ascending offset order, so [bundleOffset,nextOffset) is self-contained.
	offset := BlockHeaderSize + int(hdr.ChunkBitmapBytes)
	nextBundleOffset := uint32(footerStart)
	for i := uint32(0); i < hdr.NumChunks; i++ {
		if offset+ChunkHeaderSize > footerStart {
			return nil, fmt.Errorf("bundle: chunk header truncated")
		}
		var ch ChunkHeader
		if err := ch.Deserialize(blockData[offset : offset+ChunkHeaderSize]); err != nil {
			return nil, err
		}
		dataStart := offset + ChunkHeaderSize
		dataEnd := dataStart + int(ch.CompressedSize)
		if dataEnd > footerStart {
			return nil, fmt.Errorf("bundle: chunk data truncated")
		}
		if ch.CompressAlgo == domain.CompressMultiChannelFLAC || ch.CompressAlgo == domain.CompressMultiChannelRice || ch.CompressAlgo == domain.CompressGraphRice {
			desc, err := eegcodec.ParseBundleChannelDesc(blockData[dataStart:dataEnd])
			if err != nil {
				return nil, err
			}
			if desc.BundleDataOffset > bundleOffset && desc.BundleDataOffset < nextBundleOffset {
				nextBundleOffset = desc.BundleDataOffset
			}
		}
		offset = dataEnd
	}
	if bundleOffset < uint32(offset) || bundleOffset >= uint32(footerStart) || nextBundleOffset > uint32(footerStart) || nextBundleOffset <= bundleOffset {
		return nil, fmt.Errorf("bundle: invalid payload span [%d:%d)", bundleOffset, nextBundleOffset)
	}
	return blockData[bundleOffset:nextBundleOffset], nil
}
