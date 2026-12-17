package sstable

import (
	"encoding/binary"
	"fmt"
	"hash/fnv"
	"math"
	"sort"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
)

const (
	bloomMagic      = "BBL2"
	bloomHeaderSize = 9
	maxBloomProbes  = 16
)

// BloomFilter is a compact set membership sketch (no false negatives when keys are Add'd).
type BloomFilter struct {
	bits   uint64
	probes uint8
	data   []byte
}

// NewBloomFilter creates a filter sized for expected entries at the given false-positive rate.
func NewBloomFilter(expectedEntries int, falsePositiveRate float64) *BloomFilter {
	if expectedEntries < 1 {
		expectedEntries = 1
	}
	if math.IsNaN(falsePositiveRate) || falsePositiveRate <= 0 || falsePositiveRate >= 1 {
		falsePositiveRate = 0.01
	}
	m := bloomBitCount(expectedEntries, falsePositiveRate)
	byteLen := (m + 7) / 8
	probes := int(math.Round(float64(m) / float64(expectedEntries) * math.Ln2))
	return &BloomFilter{
		bits:   m,
		probes: uint8(max(1, min(probes, maxBloomProbes))),
		data:   make([]byte, byteLen),
	}
}

func bloomBitCount(n int, p float64) uint64 {
	m := -float64(n) * math.Log(p) / (math.Ln2 * math.Ln2)
	if m < 64 {
		return 64
	}
	return uint64(math.Ceil(m))
}

// Add inserts key into the filter.
func (b *BloomFilter) Add(key uint64) {
	if b == nil || len(b.data) == 0 {
		return
	}
	h1, h2 := bloomHashes(key)
	for i := uint64(0); i < uint64(b.probes); i++ {
		pos := (h1 + i*h2) % b.bits
		b.data[pos/8] |= 1 << (pos % 8)
	}
}

// MaybeContains reports whether key might be in the set (false positives allowed).
func (b *BloomFilter) MaybeContains(key uint64) bool {
	if b == nil || len(b.data) == 0 {
		return true
	}
	h1, h2 := bloomHashes(key)
	for i := uint64(0); i < uint64(b.probes); i++ {
		pos := (h1 + i*h2) % b.bits
		if b.data[pos/8]&(1<<(pos%8)) == 0 {
			return false
		}
	}
	return true
}

func bloomHashes(key uint64) (uint64, uint64) {
	const seed = 0xcbf29ce484222325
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
	out := make([]byte, bloomHeaderSize+len(b.data))
	copy(out[0:4], bloomMagic)
	binary.LittleEndian.PutUint32(out[4:8], uint32(b.bits))
	out[8] = b.probes
	copy(out[bloomHeaderSize:], b.data)
	return out
}

// DeserializeBloom parses bloom filter payload.
func DeserializeBloom(data []byte) (*BloomFilter, error) {
	if len(data) < bloomHeaderSize {
		return nil, fmt.Errorf("bloom data too short")
	}
	if string(data[0:4]) != bloomMagic {
		return nil, fmt.Errorf("invalid bloom magic")
	}
	bits := uint64(binary.LittleEndian.Uint32(data[4:8]))
	probes := data[8]
	payload := data[bloomHeaderSize:]
	if bits < 64 || probes == 0 || probes > maxBloomProbes || uint64(len(payload)) != (bits+7)/8 {
		return nil, fmt.Errorf("invalid bloom filter dimensions")
	}
	return &BloomFilter{bits: bits, probes: probes, data: append([]byte(nil), payload...)}, nil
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

// appendCoverage coalesces incoming ranges ordered by start. Disordered
// ranges are retained and sorted before filters are serialized.
func appendCoverage(runs []domain.IndexRange, next domain.IndexRange) []domain.IndexRange {
	if len(runs) > 0 {
		last := &runs[len(runs)-1]
		if next.Start >= last.Start && next.Start <= last.End {
			last.End = max(last.End, next.End)
			return runs
		}
	}
	return append(runs, next)
}

func buildChannelBloomTable(entries []ChannelIndexEntry, coverage [][]domain.IndexRange) channelBloomTable {
	table := make(channelBloomTable)
	for i, runs := range coverage {
		if len(runs) <= 1 {
			continue
		}
		sort.Slice(runs, func(i, j int) bool { return runs[i].Start < runs[j].Start })
		buckets := runs[:0]
		for _, run := range runs {
			buckets = appendCoverage(buckets, domain.IndexRange{
				Start: run.Start / bloomBucketSamples,
				End:   (run.End-1)/bloomBucketSamples + 1,
			})
		}
		// Within the channel's min/max, a single bucket run cannot filter.
		if len(buckets) <= 1 {
			continue
		}
		var count uint64
		for _, run := range buckets {
			count += run.End - run.Start
		}
		// Bound filter size and build work for very large sparse channels.
		if count > 1<<20 {
			continue
		}
		channelID := entries[i].ChannelID
		bf := NewBloomFilter(int(count), 0.01)
		for _, run := range buckets {
			for bucket := run.Start; bucket < run.End; bucket++ {
				bf.Add(bloomChannelKey(channelID, bucket*bloomBucketSamples))
			}
		}
		table[channelID] = bf
	}
	return table
}

func (table channelBloomTable) maybeHasRange(channelID uint16, startIndex, endIndex uint64) bool {
	if startIndex >= endIndex {
		return false
	}
	bf := table[channelID]
	if bf == nil {
		return true
	}
	for bucket := startIndex / bloomBucketSamples; bucket <= (endIndex-1)/bloomBucketSamples; bucket++ {
		if bf.MaybeContains(bloomChannelKey(channelID, bucket*bloomBucketSamples)) {
			return true
		}
	}
	return false
}
