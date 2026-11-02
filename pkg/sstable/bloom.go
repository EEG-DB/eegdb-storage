package sstable

import (
	"encoding/binary"
	"fmt"
	"hash/fnv"
	"math"
)

const bloomMagic = "BBLM"

// BloomFilter is a compact set membership sketch (no false negatives when keys are Add'd).
type BloomFilter struct {
	bits uint64
	data []byte
	seed uint64
}

// NewBloomFilter creates a filter sized for expected entries at the given false-positive rate.
func NewBloomFilter(expectedEntries int, falsePositiveRate float64) *BloomFilter {
	if expectedEntries < 1 {
		expectedEntries = 1
	}
	if falsePositiveRate <= 0 || falsePositiveRate >= 1 {
		falsePositiveRate = 0.01
	}
	m := bloomBitCount(expectedEntries, falsePositiveRate)
	byteLen := (m + 7) / 8
	return &BloomFilter{
		bits: m,
		data: make([]byte, byteLen),
		seed: 0xcbf29ce484222325,
	}
}

func bloomBitCount(n int, p float64) uint64 {
	m := -float64(n) * math.Log(p) / (math.Ln2 * math.Ln2)
	if m < 64 {
		return 64
	}
	return uint64(m)
}

func bloomK(m uint64) uint64 {
	if m == 0 {
		return 1
	}
	k := uint64(float64(m) / float64(64) * math.Ln2)
	if k < 1 {
		return 1
	}
	if k > 16 {
		return 16
	}
	return k
}

// Add inserts key into the filter.
func (b *BloomFilter) Add(key uint64) {
	if b == nil || len(b.data) == 0 {
		return
	}
	h1, h2 := bloomHashes(key, b.seed)
	k := bloomK(b.bits)
	for i := uint64(0); i < k; i++ {
		pos := (h1 + i*h2) % b.bits
		b.data[pos/8] |= 1 << (pos % 8)
	}
}

// MaybeContains reports whether key might be in the set (false positives allowed).
func (b *BloomFilter) MaybeContains(key uint64) bool {
	if b == nil || len(b.data) == 0 {
		return true
	}
	h1, h2 := bloomHashes(key, b.seed)
	k := bloomK(b.bits)
	for i := uint64(0); i < k; i++ {
		pos := (h1 + i*h2) % b.bits
		if b.data[pos/8]&(1<<(pos%8)) == 0 {
			return false
		}
	}
	return true
}

func bloomHashes(key, seed uint64) (uint64, uint64) {
	h := fnv.New64a()
	var buf [8]byte
	binary.LittleEndian.PutUint64(buf[:], key^seed)
	_, _ = h.Write(buf[:])
	h1 := h.Sum64()
	binary.LittleEndian.PutUint64(buf[:], key^seed^0x9e3779b97f4a7c15)
	_, _ = h.Write(buf[:])
	h2 := h.Sum64()
	if h2 == 0 {
		h2 = 1
	}
	return h1, h2
}

func bloomChannelKey(channelID uint16, sampleIndex uint64) uint64 {
	return (uint64(channelID) << 48) | (sampleIndex & 0x0000FFFFFFFFFFFF)
}

// Serialize writes bloom filter payload (without per-channel header).
func (b *BloomFilter) Serialize() []byte {
	if b == nil {
		return nil
	}
	out := make([]byte, 8+len(b.data))
	copy(out[0:4], bloomMagic)
	binary.LittleEndian.PutUint32(out[4:8], uint32(b.bits))
	copy(out[8:], b.data)
	return out
}

// DeserializeBloom parses bloom filter payload.
func DeserializeBloom(data []byte) (*BloomFilter, error) {
	if len(data) < 8 {
		return nil, fmt.Errorf("bloom data too short")
	}
	if string(data[0:4]) != bloomMagic {
		return nil, fmt.Errorf("invalid bloom magic")
	}
	bits := uint64(binary.LittleEndian.Uint32(data[4:8]))
	payload := data[8:]
	return &BloomFilter{bits: bits, data: append([]byte(nil), payload...), seed: 0xcbf29ce484222325}, nil
}

// channelBloomTable is the on-disk per-channel bloom section.
type channelBloomTable map[uint16]*BloomFilter

func serializeChannelBloomTable(table channelBloomTable) []byte {
	if len(table) == 0 {
		return nil
	}
	var out []byte
	countBuf := make([]byte, 4)
	binary.LittleEndian.PutUint32(countBuf, uint32(len(table)))
	out = append(out, countBuf...)
	for chID, bf := range table {
		hdr := make([]byte, 4)
		binary.LittleEndian.PutUint16(hdr[0:2], chID)
		payload := bf.Serialize()
		binary.LittleEndian.PutUint16(hdr[2:4], 0)
		out = append(out, hdr...)
		lenBuf := make([]byte, 4)
		binary.LittleEndian.PutUint32(lenBuf, uint32(len(payload)))
		out = append(out, lenBuf...)
		out = append(out, payload...)
	}
	return out
}

func parseChannelBloomTable(data []byte) (channelBloomTable, error) {
	if len(data) == 0 {
		return nil, nil
	}
	if len(data) < 4 {
		return nil, fmt.Errorf("channel bloom table truncated")
	}
	n := int(binary.LittleEndian.Uint32(data[0:4]))
	table := make(channelBloomTable, n)
	off := 4
	for i := 0; i < n; i++ {
		if off+8 > len(data) {
			return nil, fmt.Errorf("channel bloom entry truncated")
		}
		chID := binary.LittleEndian.Uint16(data[off : off+2])
		off += 4
		payloadLen := int(binary.LittleEndian.Uint32(data[off : off+4]))
		off += 4
		if off+payloadLen > len(data) {
			return nil, fmt.Errorf("channel bloom payload truncated")
		}
		bf, err := DeserializeBloom(data[off : off+payloadLen])
		if err != nil {
			return nil, err
		}
		table[chID] = bf
		off += payloadLen
	}
	return table, nil
}

const bloomBucketSamples = 512

func buildChannelBloomTable(blockEntries []BlockIndexEntry, channelEntries []ChannelIndexEntry, blockChannels map[int][]uint16) channelBloomTable {
	table := make(channelBloomTable)
	for _, ce := range channelEntries {
		if ce.NumBlocks == 0 {
			continue
		}
		expected := int(ce.NumBlocks)*4 + 8
		bf := NewBloomFilter(expected, 0.01)
		for blockIndex, entry := range blockEntries {
			channels := blockChannels[blockIndex]
			hasChannel := false
			for _, cid := range channels {
				if cid == ce.ChannelID {
					hasChannel = true
					break
				}
			}
			if !hasChannel {
				continue
			}
			for idx := entry.MinSampleIndex / bloomBucketSamples * bloomBucketSamples; idx < entry.MaxSampleIndex; idx += bloomBucketSamples {
				bf.Add(bloomChannelKey(ce.ChannelID, idx))
			}
		}
		table[ce.ChannelID] = bf
	}
	return table
}

func (table channelBloomTable) maybeHasRange(channelID uint16, startIndex, endIndex uint64) bool {
	if table == nil {
		return true
	}
	bf, ok := table[channelID]
	if !ok {
		return false
	}
	if endIndex == 0 {
		endIndex = ^uint64(0)
	}
	startBucket := startIndex / bloomBucketSamples * bloomBucketSamples
	for idx := startBucket; idx < endIndex; idx += bloomBucketSamples {
		if bf.MaybeContains(bloomChannelKey(channelID, idx)) {
			return true
		}
	}
	return false
}
