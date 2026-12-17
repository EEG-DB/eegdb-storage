package sstable

import (
	"encoding/binary"
	"fmt"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
)

// Storage-only container. Each lossless segment stores its algorithm byte,
// sample count and payload length (little-endian uint32), then its payload.
const segmentedAlgo = 0xfa

func (w *Writer) encodeSegments(c domain.ColumnChunk, d domain.ChannelDef, cuts []uint64, limit int) []byte {
	// Every split needs at least two 9-byte headers and two non-empty payloads.
	if limit <= 2*(9+1) {
		return nil
	}
	n := domain.ColumnChunkCount(c)
	minSamples := max(1, int(d.SampleRate*minimumMs/1000))
	if n < 2*minSamples {
		return nil
	}
	var out []byte
	lo := 0
	for k := 0; k <= len(cuts); k++ {
		hi := n
		if k < len(cuts) {
			if cuts[k] <= c.StartIndex || cuts[k] >= c.StartIndex+uint64(n) {
				continue
			}
			hi = int(cuts[k] - c.StartIndex)
			if hi-lo < minSamples || n-hi < minSamples {
				continue
			}
		} else if lo == 0 {
			return nil
		}
		part := subChunk(c, lo, hi)
		// Price the remaining tail against actual bytes already spent.
		if len(out)+9 >= limit || hi == n && w.blockCodec == eegcodec.BlockCodecBalanced && w.payloadBudget(part, d.SampleRate) >= limit-len(out)-9 {
			return nil
		}
		data, algo, _, _, err := encodeChunkPayloadWithFloatMapping(part, w.blockCodec, d.SampleRate, w.segmentDurationSec, d.Unit, w.lossyCodec, w.lossyParams, d.ScaleFactor, d.Offset)
		if err != nil || len(out)+9+len(data) >= limit {
			return nil
		}
		out = append(out, byte(algo))
		out = binary.LittleEndian.AppendUint32(out, uint32(hi-lo))
		out = binary.LittleEndian.AppendUint32(out, uint32(len(data)))
		out = append(out, data...)
		lo = hi
	}
	return out
}

func decodeSegments(h ChunkHeader, p []byte, from, to int) (domain.ColumnChunk, error) {
	out := domain.ColumnChunk{ChannelID: h.ChannelID, DataType: h.DataType}
	pos := 0
	for len(p) > 0 {
		if len(p) < 9 || p[0] == segmentedAlgo || h.DataType == domain.DataTypeEVENT {
			return out, fmt.Errorf("invalid segment header")
		}
		inner := h
		inner.CompressAlgo = p[0]
		inner.NumSamples = binary.LittleEndian.Uint32(p[1:])
		inner.CompressedSize = binary.LittleEndian.Uint32(p[5:])
		p = p[9:]
		n, size := int(inner.NumSamples), int(inner.CompressedSize)
		if n <= 0 || n > int(h.NumSamples)-pos || size <= 0 || size > len(p) {
			return out, fmt.Errorf("invalid segment length")
		}
		if a, b := max(pos, from), min(pos+n, to); a < b {
			part, err := decodeChunkPayload(inner, p[:size], a-pos, b-pos)
			if err != nil {
				return out, err
			}
			out.Samples = append(out.Samples, part.Samples...)
			out.Samples24 = append(out.Samples24, part.Samples24...)
			out.Float32 = append(out.Float32, part.Float32...)
			out.Float64 = append(out.Float64, part.Float64...)
			out.Int64 = append(out.Int64, part.Int64...)
		}
		pos += n
		p = p[size:]
	}
	if pos != int(h.NumSamples) {
		return out, fmt.Errorf("segment coverage mismatch")
	}
	return out, nil
}
