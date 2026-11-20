package sstable

import (
	"fmt"
	"math"
	"runtime"
	"sync"
	"sync/atomic"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb-codec/pkg/wire"
	"github.com/eegdb/eegdb-storage/internal/domain"
)

const blockFlagHasBundle uint32 = 1

func bundleCodecEnabled(codec eegcodec.BlockCodec) bool {
	return codec == eegcodec.BlockCodecBalanced || codec == eegcodec.BlockCodecSmallest || codec == eegcodec.BlockCodecFLAC
}

type encodedChunkResult struct {
	header     []byte
	data       []byte
	totalBytes int
	profile    eegcodec.AdaptiveProfile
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
	groups := make(map[bundleGroupKey][]int)
	order := make([]bundleGroupKey, 0)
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
		if _, exists := groups[key]; !exists {
			order = append(order, key)
		}
		groups[key] = append(groups[key], index)
	}
	out := make([][]int, 0, len(order))
	for _, key := range order {
		if len(groups[key]) >= 2 {
			out = append(out, groups[key])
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
	separate := make([]encodedChunkResult, len(chunks))
	if err := encodeSeparateChunks(len(chunks), func(index int) error {
		chunk := chunks[index]
		hdr, data, profile, err := w.encodeChunk(chunk, windowStartOffsetUS)
		if err != nil {
			return err
		}
		separate[index] = encodedChunkResult{
			header:     hdr,
			data:       data,
			totalBytes: len(hdr) + len(data),
			profile:    profile,
		}
		return nil
	}); err != nil {
		return nil, false, err
	}

	var bundles []selectedBundle
	bundleMembers := make(map[int]bundleMemberRef)
	if w.lossyCodec == eegcodec.LossyCodecNone && bundleCodecEnabled(w.blockCodec) {
		for _, group := range w.bundleEligibleGroups(chunks) {
			ids := make([]uint16, len(group))
			var best eegcodec.BundleEncoding
			var decided bool
			var err error
			first := chunks[group[0]]
			rate := w.sampleRateForChannel(first.ChannelID)
			maxEncodedBytes := 0
			for _, index := range group {
				maxEncodedBytes += len(separate[index].data)
			}
			if maxEncodedBytes <= len(group)*eegcodec.BundleChannelDescSize {
				continue
			}
			switch first.DataType {
			case domain.DataTypeADC_RAW_INT16:
				values := make([][]int16, len(group))
				profiles := make([]eegcodec.AdaptiveProfile, len(group))
				for i, index := range group {
					ids[i], values[i] = chunks[index].ChannelID, chunks[index].Samples
				}
				if eegcodec.IsAdaptiveBlockCodec(w.blockCodec) {
					for i, index := range group {
						profiles[i] = separate[index].profile
					}
					best, decided, err = w.adaptiveSelector.TryCachedBundleInt16WithProfiles(ids, values, profiles, rate, maxEncodedBytes)
					if err == nil && !decided {
						best, err = w.adaptiveSelector.ExploreBundleInt16WithProfiles(ids, values, profiles, rate, maxEncodedBytes)
					}
				} else {
					best, err = eegcodec.EncodeAdaptiveBundleInt16(values, ids, rate, w.blockCodec, 0, false, maxEncodedBytes)
				}
			case domain.DataTypeADC_RAW_INT24:
				values := make([][]int32, len(group))
				profiles := make([]eegcodec.AdaptiveProfile, len(group))
				for i, index := range group {
					ids[i], values[i] = chunks[index].ChannelID, chunks[index].Samples24
				}
				if eegcodec.IsAdaptiveBlockCodec(w.blockCodec) {
					for i, index := range group {
						profiles[i] = separate[index].profile
					}
					best, decided, err = w.adaptiveSelector.TryCachedBundleInt24WithProfiles(ids, values, profiles, rate, maxEncodedBytes)
					if err == nil && !decided {
						best, err = w.adaptiveSelector.ExploreBundleInt24WithProfiles(ids, values, profiles, rate, maxEncodedBytes)
					}
				} else {
					best, err = eegcodec.EncodeAdaptiveBundleInt24(values, ids, rate, w.blockCodec, 0, false, maxEncodedBytes)
				}
			}
			if err != nil {
				return nil, false, err
			}
			if best.Used {
				bundleIndex := len(bundles)
				bundles = append(bundles, selectedBundle{payload: best.Payload, algo: best.Algo})
				for memberIndex, chunkIndex := range group {
					bundleMembers[chunkIndex] = bundleMemberRef{bundleIndex: bundleIndex, memberIndex: memberIndex}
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
	if uint64(nextBundleOffset) > math.MaxUint32-8 {
		return nil, false, fmt.Errorf("block exceeds wire size limit")
	}
	body := make([]byte, BlockHeaderSize+bitmapBytes, nextBundleOffset+8)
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
			w.sharedHuffmanModelsMu.Lock()
			w.sharedHuffmanModelsUsed[id] = true
			w.sharedHuffmanModelsMu.Unlock()
		}
	}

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
	var uncompressed uint32
	switch chunk.DataType {
	case domain.DataTypeADC_RAW_INT16:
		uncompressed = numSamples * 2
	case domain.DataTypeADC_RAW_INT24:
		uncompressed = numSamples * 3
	default:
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
		UncompressedSize:          uncompressed,
		SampleStartOffsetInWindow: sampleStartOffsetInWindow,
		TimestampEncoding:         0,
	}
	return sealChunkHeader(header, desc), desc, nil
}

func blockHasBundle(hdr BlockHeader) bool {
	return hdr.Reserved2&blockFlagHasBundle != 0
}

func extractBlockBundleAt(blockData []byte, hdr BlockHeader, bundleOffset uint32) ([]byte, error) {
	if !blockHasBundle(hdr) {
		return nil, nil
	}
	footerStart := len(blockData) - 8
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
