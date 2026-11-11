package sstable

import (
	"fmt"
	"hash/crc32"
	"math"
	"runtime"
	"sync"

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
func bundleEligibleGroups(chunks []domain.ColumnChunk, channels []domain.ChannelDef) [][]int {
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
			rateBits: math.Float64bits(sampleRateForChannelDef(channels, chunk.ChannelID)),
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

func sampleRateForChannelDef(channels []domain.ChannelDef, channelID uint16) float64 {
	for _, ch := range channels {
		if ch.ChannelID == channelID {
			return ch.SampleRate
		}
	}
	return 0
}

type selectedBundle struct {
	payload []byte
	algo    wire.Algo
	members []int
}

type bundleMemberRef struct {
	bundleIndex int
	memberIndex int
}

func (w *Writer) assembleBlockData(windowStartOffsetUS int64, chunks []domain.ColumnChunk) ([]byte, bool, error) {
	separate := make([]encodedChunkResult, len(chunks))
	separateReady := make([]bool, len(chunks))
	encodeSeparate := func(index int) error {
		if separateReady[index] {
			return nil
		}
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
		separateReady[index] = true
		return nil
	}

	var bundles []selectedBundle
	bundleMembers := make(map[int]bundleMemberRef)
	if w.lossyCodec == eegcodec.LossyCodecNone && bundleCodecEnabled(w.blockCodec) {
		for _, group := range bundleEligibleGroups(chunks, w.channels) {
			ids := make([]uint16, len(group))
			var best eegcodec.BundleEncoding
			var decided bool
			var err error
			first := chunks[group[0]]
			switch first.DataType {
			case domain.DataTypeADC_RAW_INT16:
				values := make([][]int16, len(group))
				profiles := make([]eegcodec.AdaptiveProfile, len(group))
				for i, index := range group {
					ids[i], values[i] = chunks[index].ChannelID, chunks[index].Samples
				}
				if eegcodec.IsAdaptiveBlockCodec(w.blockCodec) {
					maxEncodedBytes, encodeErr := encodeSeparateGroup(group, separate, encodeSeparate)
					if encodeErr != nil {
						return nil, false, encodeErr
					}
					for i, index := range group {
						profiles[i] = separate[index].profile
					}
					best, decided, err = w.adaptiveSelector.TryCachedBundleInt16WithProfiles(ids, values, profiles, w.sampleRateForChannel(first.ChannelID), maxEncodedBytes)
					if err == nil && !decided {
						best, err = w.adaptiveSelector.ExploreBundleInt16WithProfiles(ids, values, profiles, w.sampleRateForChannel(first.ChannelID), maxEncodedBytes)
					}
				} else {
					maxEncodedBytes, encodeErr := encodeSeparateGroup(group, separate, encodeSeparate)
					if encodeErr != nil {
						return nil, false, encodeErr
					}
					best, err = eegcodec.EncodeAdaptiveBundleInt16(values, ids, w.sampleRateForChannel(first.ChannelID), w.blockCodec, 0, false, maxEncodedBytes)
				}
			case domain.DataTypeADC_RAW_INT24:
				values := make([][]int32, len(group))
				profiles := make([]eegcodec.AdaptiveProfile, len(group))
				for i, index := range group {
					ids[i], values[i] = chunks[index].ChannelID, chunks[index].Samples24
				}
				if eegcodec.IsAdaptiveBlockCodec(w.blockCodec) {
					maxEncodedBytes, encodeErr := encodeSeparateGroup(group, separate, encodeSeparate)
					if encodeErr != nil {
						return nil, false, encodeErr
					}
					for i, index := range group {
						profiles[i] = separate[index].profile
					}
					best, decided, err = w.adaptiveSelector.TryCachedBundleInt24WithProfiles(ids, values, profiles, w.sampleRateForChannel(first.ChannelID), maxEncodedBytes)
					if err == nil && !decided {
						best, err = w.adaptiveSelector.ExploreBundleInt24WithProfiles(ids, values, profiles, w.sampleRateForChannel(first.ChannelID), maxEncodedBytes)
					}
				} else {
					maxEncodedBytes, encodeErr := encodeSeparateGroup(group, separate, encodeSeparate)
					if encodeErr != nil {
						return nil, false, encodeErr
					}
					best, err = eegcodec.EncodeAdaptiveBundleInt24(values, ids, w.sampleRateForChannel(first.ChannelID), w.blockCodec, 0, false, maxEncodedBytes)
				}
			}
			if err != nil {
				return nil, false, err
			}
			if best.Used {
				bundleIndex := len(bundles)
				bundles = append(bundles, selectedBundle{payload: best.Payload, algo: best.Algo, members: group})
				for memberIndex, chunkIndex := range group {
					bundleMembers[chunkIndex] = bundleMemberRef{bundleIndex: bundleIndex, memberIndex: memberIndex}
				}
			}
		}
	}
	remaining := make([]int, 0, len(chunks))
	for index := range chunks {
		if _, bundled := bundleMembers[index]; !bundled {
			remaining = append(remaining, index)
		}
	}
	if err := encodeSeparateIndices(remaining, encodeSeparate); err != nil {
		return nil, false, err
	}
	useBundle := len(bundles) > 0
	separateTotal := 0
	for index, encoded := range separate {
		if _, bundled := bundleMembers[index]; !bundled {
			separateTotal += encoded.totalBytes
		}
	}

	// Build block body without header/footer.
	bitmapBytes := (len(w.channels) + 7) / 8
	chunkBitmap := make([]byte, bitmapBytes)
	for _, chunk := range chunks {
		bit := int(chunk.ChannelID)
		if bit < bitmapBytes*8 {
			chunkBitmap[bit/8] |= 1 << uint(bit%8)
		}
	}

	body := make([]byte, 0, separateTotal+256)
	body = append(body, chunkBitmap...)

	bundleOffsets := make([]uint32, len(bundles))
	nextBundleOffset := uint32(BlockHeaderSize + bitmapBytes)
	for index, encoded := range separate {
		if _, bundled := bundleMembers[index]; bundled {
			nextBundleOffset += uint32(ChunkHeaderSize + eegcodec.BundleChannelDescSize)
		} else {
			nextBundleOffset += uint32(encoded.totalBytes)
		}
	}
	for index, bundle := range bundles {
		bundleOffsets[index] = nextBundleOffset
		nextBundleOffset += uint32(len(bundle.payload))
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

	return body, useBundle, nil
}

func encodeSeparateGroup(group []int, separate []encodedChunkResult, encode func(int) error) (int, error) {
	if err := encodeSeparateIndices(group, encode); err != nil {
		return 0, err
	}
	total := 0
	for _, index := range group {
		total += separate[index].totalBytes
	}
	return total - len(group)*ChunkHeaderSize, nil
}

func encodeSeparateIndices(indices []int, encode func(int) error) error {
	if len(indices) == 0 {
		return nil
	}
	workers := min(len(indices), runtime.GOMAXPROCS(0), 8)
	if workers <= 1 {
		for _, index := range indices {
			if err := encode(index); err != nil {
				return err
			}
		}
		return nil
	}

	jobs := make(chan int)
	errs := make([]error, len(indices))
	positions := make(map[int]int, len(indices))
	for position, index := range indices {
		positions[index] = position
	}
	var wg sync.WaitGroup
	wg.Add(workers)
	for worker := 0; worker < workers; worker++ {
		go func() {
			defer wg.Done()
			for index := range jobs {
				errs[positions[index]] = encode(index)
			}
		}()
	}
	for _, index := range indices {
		jobs <- index
	}
	close(jobs)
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
	data := append(header.Serialize(), desc...)
	header.ChunkCRC16 = uint16(crc32.ChecksumIEEE(data) & 0xFFFF)
	return header.Serialize(), desc, nil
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
