package sstable

import (
	"encoding/binary"
	"fmt"
	"math"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb-codec/pkg/wire"
	"github.com/eegdb/eegdb-storage/internal/domain"
)

func encodeChunkPayload(chunk domain.ColumnChunk, codec eegcodec.BlockCodec, sampleRate, segmentDurationSec float64, unit string, lossy eegcodec.LossyCodec, lossyParams eegcodec.LossyParams) (compressed []byte, algo wire.Algo, numSamples uint32, uncompressedSize uint32, err error) {
	return encodeChunkPayloadWithFloatMapping(chunk, codec, sampleRate, segmentDurationSec, unit, lossy, lossyParams, 0, 0)
}

func encodeChunkPayloadWithFloatMapping(chunk domain.ColumnChunk, codec eegcodec.BlockCodec, sampleRate, segmentDurationSec float64, unit string, lossy eegcodec.LossyCodec, lossyParams eegcodec.LossyParams, scale, offset float64) (compressed []byte, algo wire.Algo, numSamples uint32, uncompressedSize uint32, err error) {
	count := domain.ColumnChunkCount(chunk)
	if count == 0 && chunk.DataType != domain.DataTypeEVENT {
		return nil, 0, 0, 0, fmt.Errorf("empty chunk for channel %d data type %d", chunk.ChannelID, chunk.DataType)
	}

	switch chunk.DataType {
	case domain.DataTypeADC_RAW_INT16:
		if len(chunk.Samples) == 0 {
			return nil, 0, 0, 0, fmt.Errorf("empty int16 samples for channel %d", chunk.ChannelID)
		}
		if lossy.IsUV() {
			return nil, 0, 0, 0, fmt.Errorf("uv lossy compression requires FLOAT data type, channel %d is INT16", chunk.ChannelID)
		}
		if lossy != eegcodec.LossyCodecNone {
			compressed, algo, err = eegcodec.EncodeLossyInt16(chunk.Samples, lossy, sampleRate, lossyParams)
		} else {
			compressed, algo, err = eegcodec.EncodeInt16SamplesWithCodec(chunk.Samples, codec, sampleRate, segmentDurationSec)
		}
		if err != nil {
			return nil, 0, 0, 0, err
		}
		numSamples = uint32(len(chunk.Samples))
		uncompressedSize = numSamples * 2

	case domain.DataTypeADC_RAW_INT24:
		if len(chunk.Samples24) == 0 {
			return nil, 0, 0, 0, fmt.Errorf("empty int24 samples for channel %d", chunk.ChannelID)
		}
		if lossy.IsUV() {
			return nil, 0, 0, 0, fmt.Errorf("uv lossy compression requires FLOAT data type, channel %d is INT24", chunk.ChannelID)
		}
		if lossy != eegcodec.LossyCodecNone {
			compressed, algo, err = eegcodec.EncodeLossyInt32(chunk.Samples24, lossy, sampleRate, lossyParams)
			if err != nil {
				return nil, 0, 0, 0, err
			}
			numSamples = uint32(len(chunk.Samples24))
			uncompressedSize = numSamples * 3
			return compressed, algo, numSamples, uncompressedSize, nil
		}
		compressed, algo, err = eegcodec.EncodeInt32SamplesWithCodec(chunk.Samples24, codec, sampleRate, segmentDurationSec)
		if err != nil {
			return nil, 0, 0, 0, err
		}
		numSamples = uint32(len(chunk.Samples24))
		uncompressedSize = numSamples * 3

	case domain.DataTypeFLOAT32:
		if len(chunk.Float32) == 0 {
			return nil, 0, 0, 0, fmt.Errorf("empty float32 samples for channel %d", chunk.ChannelID)
		}
		if lossy.IsUV() {
			compressed, algo, err = eegcodec.EncodeLossyFloat32(chunk.Float32, lossy, sampleRate, segmentDurationSec, lossyParams, unit, codec)
		} else if lossy != eegcodec.LossyCodecNone {
			return nil, 0, 0, 0, fmt.Errorf("FLOAT32 only supports uv lossy compression, got %s", lossy.String())
		} else {
			compressed, algo, err = eegcodec.EncodeFloat32SamplesAuto(chunk.Float32, eegcodec.FloatEncodingOptions{BlockCodec: codec, SampleRate: sampleRate, SegmentDurationSec: segmentDurationSec, Scale: scale, Offset: offset})
		}
		if err != nil {
			return nil, 0, 0, 0, err
		}
		numSamples = uint32(len(chunk.Float32))
		uncompressedSize = numSamples * 4

	case domain.DataTypeFLOAT64:
		if len(chunk.Float64) == 0 {
			return nil, 0, 0, 0, fmt.Errorf("empty float64 samples for channel %d", chunk.ChannelID)
		}
		if lossy.IsUV() {
			compressed, algo, err = eegcodec.EncodeLossyFloat64(chunk.Float64, lossy, sampleRate, segmentDurationSec, lossyParams, unit, codec)
		} else if lossy != eegcodec.LossyCodecNone {
			return nil, 0, 0, 0, fmt.Errorf("FLOAT64 only supports uv lossy compression, got %s", lossy.String())
		} else {
			compressed, algo, err = eegcodec.EncodeFloat64SamplesAuto(chunk.Float64, eegcodec.FloatEncodingOptions{BlockCodec: codec, SampleRate: sampleRate, SegmentDurationSec: segmentDurationSec, Scale: scale, Offset: offset})
		}
		if err != nil {
			return nil, 0, 0, 0, err
		}
		numSamples = uint32(len(chunk.Float64))
		uncompressedSize = numSamples * 8

	case domain.DataTypeINT64:
		if len(chunk.Int64) == 0 {
			return nil, 0, 0, 0, fmt.Errorf("empty int64 samples for channel %d", chunk.ChannelID)
		}
		compressed, algo, err = eegcodec.EncodeInt64SamplesWithCodec(chunk.Int64, codec)
		if err != nil {
			return nil, 0, 0, 0, err
		}
		numSamples = uint32(len(chunk.Int64))
		uncompressedSize = numSamples * 8

	case domain.DataTypeEVENT:
		if len(chunk.Events) == 0 {
			return nil, 0, 0, 0, fmt.Errorf("empty events for channel %d", chunk.ChannelID)
		}
		codecEvents := toCodecEvents(chunk.Events)
		compressed, algo, err = eegcodec.EncodeEventsWithCodec(codecEvents, codec)
		if err != nil {
			return nil, 0, 0, 0, err
		}
		rawSize, sizeErr := eegcodec.EventsRawSize(codecEvents)
		if sizeErr != nil {
			return nil, 0, 0, 0, sizeErr
		}
		if uint64(rawSize) > uint64(^uint32(0)) {
			return nil, 0, 0, 0, fmt.Errorf("event raw payload too large: %d", rawSize)
		}
		numSamples = uint32(len(chunk.Events))
		uncompressedSize = uint32(rawSize)

	default:
		return nil, 0, 0, 0, fmt.Errorf("unsupported data type: %d", chunk.DataType)
	}

	// Fixed lossless codecs may expand small or high entropy blocks.
	if lossy == eegcodec.LossyCodecNone && (codec == eegcodec.BlockCodecLZ4 || codec == eegcodec.BlockCodecZstd) && algo != wire.AlgoNone && len(compressed) >= int(uncompressedSize) && chunk.DataType != domain.DataTypeEVENT {
		switch chunk.DataType {
		case domain.DataTypeADC_RAW_INT16:
			compressed = compressed[:uncompressedSize]
			for i, v := range chunk.Samples {
				binary.LittleEndian.PutUint16(compressed[i*2:], uint16(v))
			}
		case domain.DataTypeADC_RAW_INT24:
			compressed = compressed[:uncompressedSize]
			for i, v := range chunk.Samples24 {
				if v < -8388608 || v > 8388607 {
					return nil, 0, 0, 0, fmt.Errorf("sample outside INT24 range: %d", v)
				}
				compressed[i*3], compressed[i*3+1], compressed[i*3+2] = byte(v), byte(v>>8), byte(v>>16)
			}
		case domain.DataTypeFLOAT32:
			compressed = encodeFloat32Raw(chunk.Float32)
		case domain.DataTypeFLOAT64:
			compressed = encodeFloat64Raw(chunk.Float64)
		case domain.DataTypeINT64:
			compressed = encodeInt64Raw(chunk.Int64)
		}
		algo = wire.AlgoNone
	}
	return compressed, algo, numSamples, uncompressedSize, nil
}

func encodeChunkPayloadAdaptive(chunk domain.ColumnChunk, codec eegcodec.BlockCodec, sampleRate, segmentDurationSec float64, unit string, lossy eegcodec.LossyCodec, lossyParams eegcodec.LossyParams, selector *eegcodec.AdaptiveSelector, streamKey uint64, scale, offset float64) (compressed []byte, algo wire.Algo, numSamples uint32, uncompressedSize uint32, profile eegcodec.AdaptiveProfile, err error) {
	if !eegcodec.IsAdaptiveBlockCodec(codec) || lossy != eegcodec.LossyCodecNone || selector == nil {
		compressed, algo, numSamples, uncompressedSize, err = encodeChunkPayloadWithFloatMapping(chunk, codec, sampleRate, segmentDurationSec, unit, lossy, lossyParams, scale, offset)
		return
	}
	switch chunk.DataType {
	case domain.DataTypeADC_RAW_INT16:
		result, encodeErr := selector.EncodeInt16(streamKey, chunk.Samples, sampleRate)
		compressed, algo, profile, err = result.Payload, result.Algo, result.Profile, encodeErr
		numSamples = uint32(len(chunk.Samples))
		uncompressedSize = numSamples * 2
	case domain.DataTypeADC_RAW_INT24:
		result, encodeErr := selector.EncodeInt24(streamKey, chunk.Samples24, sampleRate)
		compressed, algo, profile, err = result.Payload, result.Algo, result.Profile, encodeErr
		numSamples = uint32(len(chunk.Samples24))
		uncompressedSize = numSamples * 3
	default:
		compressed, algo, numSamples, uncompressedSize, err = encodeChunkPayloadWithFloatMapping(chunk, codec, sampleRate, segmentDurationSec, unit, lossy, lossyParams, scale, offset)
		return
	}
	return
}

func decodeChunkPayload(header ChunkHeader, compressed []byte, sampleStart, sampleEnd int) (domain.ColumnChunk, error) {
	chunk := domain.ColumnChunk{
		ChannelID: header.ChannelID,
		DataType:  header.DataType,
	}
	n := int(header.NumSamples)
	if sampleStart < 0 {
		sampleStart = 0
	}
	if sampleEnd <= 0 || sampleEnd > n {
		sampleEnd = n
	}
	if sampleStart > sampleEnd {
		return chunk, fmt.Errorf("invalid decode range [%d:%d) for %d samples", sampleStart, sampleEnd, n)
	}

	if header.CompressAlgo == segmentedAlgo {
		return decodeSegments(header, compressed, sampleStart, sampleEnd)
	}
	switch header.DataType {
	case domain.DataTypeADC_RAW_INT16:
		var samples []int16
		var err error
		switch header.CompressAlgo {
		case domain.CompressDWTLossy, domain.CompressDCTLossy:
			samples, err = eegcodec.DecodeLossyInt16Range(compressed, wire.Algo(header.CompressAlgo), n, sampleStart, sampleEnd)
		case domain.CompressNone, domain.CompressDeltaBitPack, domain.CompressLZ4, domain.CompressZstd, domain.CompressFLAC, domain.CompressWavPack, domain.CompressPredictiveRice, domain.CompressAdaptivePCM, domain.CompressLPCRice, domain.CompressSharedHuffman, domain.CompressColumnar:
			samples, err = eegcodec.DecodeInt16SamplesRange(compressed, wire.Algo(header.CompressAlgo), n, sampleStart, sampleEnd)
		default:
			return chunk, fmt.Errorf("unsupported compression for int16: %d", header.CompressAlgo)
		}
		if err != nil {
			return chunk, err
		}
		chunk.Samples = samples

	case domain.DataTypeADC_RAW_INT24:
		var samples []int32
		var err error
		switch header.CompressAlgo {
		case domain.CompressDWTLossy, domain.CompressDCTLossy:
			samples, err = eegcodec.DecodeLossyInt32Range(compressed, wire.Algo(header.CompressAlgo), n, sampleStart, sampleEnd)
		case domain.CompressNone, domain.CompressDeltaBitPack, domain.CompressLZ4, domain.CompressZstd, domain.CompressFLAC, domain.CompressWavPack, domain.CompressPredictiveRice, domain.CompressAdaptivePCM, domain.CompressLPCRice, domain.CompressSharedHuffman, domain.CompressColumnar:
			samples, err = eegcodec.DecodeInt32SamplesRange(compressed, wire.Algo(header.CompressAlgo), n, sampleStart, sampleEnd)
		case domain.CompressFrameBitPack:
			samples, err = eegcodec.FrameBitPackDecompressInt32Range(compressed, n, sampleStart, sampleEnd)
		default:
			return chunk, fmt.Errorf("unsupported compression for int24: %d", header.CompressAlgo)
		}
		if err != nil {
			return chunk, err
		}
		chunk.Samples24 = samples

	case domain.DataTypeFLOAT32:
		var samples []float32
		var err error
		switch header.CompressAlgo {
		case domain.CompressUVQuantize:
			samples, err = eegcodec.DecodeFloat32QuantizedRange(compressed, n, sampleStart, sampleEnd)
		case domain.CompressGorillaXOR, domain.CompressLZ4, domain.CompressZstd, domain.CompressNone:
			samples, err = eegcodec.DecodeFloat32SamplesRange(compressed, wire.Algo(header.CompressAlgo), n, sampleStart, sampleEnd)
		default:
			return chunk, fmt.Errorf("unsupported compression for float32: %d", header.CompressAlgo)
		}
		if err != nil {
			return chunk, err
		}
		chunk.Float32 = samples

	case domain.DataTypeFLOAT64:
		var samples []float64
		var err error
		switch header.CompressAlgo {
		case domain.CompressUVQuantize:
			samples, err = eegcodec.DecodeFloat64QuantizedRange(compressed, n, sampleStart, sampleEnd)
		case domain.CompressGorillaXOR, domain.CompressLZ4, domain.CompressZstd, domain.CompressNone:
			samples, err = eegcodec.DecodeFloat64SamplesRange(compressed, wire.Algo(header.CompressAlgo), n, sampleStart, sampleEnd)
		default:
			return chunk, fmt.Errorf("unsupported compression for float64: %d", header.CompressAlgo)
		}
		if err != nil {
			return chunk, err
		}
		chunk.Float64 = samples

	case domain.DataTypeINT64:
		samples, err := decodeInt64Payload(header.CompressAlgo, compressed, n)
		if err != nil {
			return chunk, err
		}
		chunk.Int64 = samples[sampleStart:sampleEnd]

	case domain.DataTypeEVENT:
		events, err := eegcodec.DecodeEvents(compressed, wire.Algo(header.CompressAlgo), n)
		if err != nil {
			return chunk, err
		}
		chunk.Events = fromCodecEvents(events)

	default:
		return chunk, fmt.Errorf("unsupported data type: %d", header.DataType)
	}

	return chunk, nil
}

func decodeReferencedSharedHuffmanChunk(header ChunkHeader, compressed []byte, model sharedHuffmanModelEntry, sampleStart, sampleEnd int) (domain.ColumnChunk, error) {
	if model.channelID != header.ChannelID || model.dataType != header.DataType {
		return domain.ColumnChunk{}, fmt.Errorf("shared Huffman model does not match chunk")
	}
	reader, err := eegcodec.NewReferencedSharedHuffmanReader(compressed, wire.DataType(header.DataType), int(header.NumSamples), model.model, model.id)
	if err != nil {
		return domain.ColumnChunk{}, err
	}
	values, err := reader.ReadRange(sampleStart, sampleEnd)
	if err != nil {
		return domain.ColumnChunk{}, err
	}
	chunk := domain.ColumnChunk{ChannelID: header.ChannelID, DataType: header.DataType}
	if header.DataType == domain.DataTypeADC_RAW_INT16 {
		chunk.Samples = make([]int16, len(values))
		for i, value := range values {
			chunk.Samples[i] = int16(value)
		}
		return chunk, nil
	}
	if header.DataType == domain.DataTypeADC_RAW_INT24 {
		chunk.Samples24 = values
		return chunk, nil
	}
	return domain.ColumnChunk{}, fmt.Errorf("referenced shared Huffman requires integer PCM")
}

func toCodecEvents(events []domain.Event) []wire.Event {
	out := make([]wire.Event, len(events))
	for i, e := range events {
		out[i] = wire.Event{
			Onset:       e.Onset,
			Duration:    e.Duration,
			ChannelID:   e.ChannelID,
			Code:        e.Code,
			Description: e.Description,
		}
	}
	return out
}

func fromCodecEvents(events []wire.Event) []domain.Event {
	out := make([]domain.Event, len(events))
	for i, e := range events {
		out[i] = domain.Event{
			Onset:       e.Onset,
			Duration:    e.Duration,
			ChannelID:   e.ChannelID,
			Code:        e.Code,
			Description: e.Description,
		}
	}
	return out
}

func decodeBundleChunkPayload(header ChunkHeader, descWire []byte, bundle []byte, sampleStart, sampleEnd int) (domain.ColumnChunk, error) {
	desc, err := eegcodec.ParseBundleChannelDesc(descWire)
	if err != nil {
		return domain.ColumnChunk{}, err
	}
	if int(desc.ChannelIndex) < 0 {
		return domain.ColumnChunk{}, fmt.Errorf("invalid bundle channel index %d", desc.ChannelIndex)
	}
	chunk := domain.ColumnChunk{
		ChannelID: header.ChannelID,
		DataType:  header.DataType,
	}
	switch header.DataType {
	case domain.DataTypeADC_RAW_INT16:
		var samples []int16
		switch header.CompressAlgo {
		case domain.CompressMultiChannelFLAC:
			samples, err = eegcodec.DecodeMCFBInt16Channel(bundle, int(desc.ChannelIndex), sampleStart, sampleEnd)
		case domain.CompressMultiChannelRice:
			samples, err = eegcodec.DecodeMCRiceInt16Channel(bundle, int(desc.ChannelIndex), sampleStart, sampleEnd)
		case domain.CompressGraphRice:
			samples, err = eegcodec.DecodeGraphRiceInt16Channel(bundle, int(desc.ChannelIndex), sampleStart, sampleEnd)
		default:
			return chunk, fmt.Errorf("bundle decode unsupported algo %d for int16", header.CompressAlgo)
		}
		if err != nil {
			return chunk, err
		}
		chunk.Samples = samples
	case domain.DataTypeADC_RAW_INT24:
		var samples []int32
		switch header.CompressAlgo {
		case domain.CompressMultiChannelFLAC:
			samples, err = eegcodec.DecodeMCFBInt24Channel(bundle, int(desc.ChannelIndex), sampleStart, sampleEnd)
		case domain.CompressMultiChannelRice:
			samples, err = eegcodec.DecodeMCRiceInt24Channel(bundle, int(desc.ChannelIndex), sampleStart, sampleEnd)
		case domain.CompressGraphRice:
			samples, err = eegcodec.DecodeGraphRiceInt24Channel(bundle, int(desc.ChannelIndex), sampleStart, sampleEnd)
		default:
			return chunk, fmt.Errorf("bundle decode unsupported algo %d for int24", header.CompressAlgo)
		}
		if err != nil {
			return chunk, err
		}
		chunk.Samples24 = samples
	default:
		return chunk, fmt.Errorf("bundle decode unsupported data type %d", header.DataType)
	}
	return chunk, nil
}

func encodeFloat32Raw(samples []float32) []byte {
	out := make([]byte, len(samples)*4)
	for i, v := range samples {
		binary.LittleEndian.PutUint32(out[i*4:], math.Float32bits(v))
	}
	return out
}

func decodeFloat32Raw(data []byte, n int) ([]float32, error) {
	want := n * 4
	if len(data) != want {
		return nil, fmt.Errorf("float32 raw size mismatch: expected %d, got %d", want, len(data))
	}
	out := make([]float32, n)
	for i := 0; i < n; i++ {
		out[i] = math.Float32frombits(binary.LittleEndian.Uint32(data[i*4:]))
	}
	return out, nil
}

func encodeFloat64Raw(samples []float64) []byte {
	out := make([]byte, len(samples)*8)
	for i, v := range samples {
		binary.LittleEndian.PutUint64(out[i*8:], math.Float64bits(v))
	}
	return out
}

func decodeFloat64Raw(data []byte, n int) ([]float64, error) {
	want := n * 8
	if len(data) != want {
		return nil, fmt.Errorf("float64 raw size mismatch: expected %d, got %d", want, len(data))
	}
	out := make([]float64, n)
	for i := 0; i < n; i++ {
		out[i] = math.Float64frombits(binary.LittleEndian.Uint64(data[i*8:]))
	}
	return out, nil
}

func encodeInt64Raw(samples []int64) []byte {
	out := make([]byte, len(samples)*8)
	for i, v := range samples {
		binary.LittleEndian.PutUint64(out[i*8:], uint64(v))
	}
	return out
}

func decodeInt64Raw(data []byte, n int) ([]int64, error) {
	want := n * 8
	if len(data) != want {
		return nil, fmt.Errorf("int64 raw size mismatch: expected %d, got %d", want, len(data))
	}
	out := make([]int64, n)
	for i := 0; i < n; i++ {
		out[i] = int64(binary.LittleEndian.Uint64(data[i*8:]))
	}
	return out, nil
}

func decodeInt64Payload(algo uint8, compressed []byte, n int) ([]int64, error) {
	switch algo {
	case domain.CompressNone:
		return decodeInt64Raw(compressed, n)
	case domain.CompressDeltaOfDeltaS8b, domain.CompressLZ4, domain.CompressZstd:
		return eegcodec.DecodeInt64Samples(compressed, wire.Algo(algo), n)
	default:
		return nil, fmt.Errorf("unsupported compression for int64: %d", algo)
	}
}
