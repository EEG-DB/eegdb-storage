package engine

import (
	"fmt"
	"sort"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
)

const typedBatchSkipListMaxLevel = 16

type typedBatchNode struct {
	start   uint64
	order   uint64
	buffer  *TypedChannelBuffer
	forward []*typedBatchNode
}

// TypedBatchSkipList indexes independently uploaded typed batches by their
// start index. A retry may replace a fully covered batch. The write
// order is retained so overlapping ranges can be resolved with last-write-wins
// semantics when the batches are materialized for reads or flushes.
type TypedBatchSkipList struct {
	head     *typedBatchNode
	level    int
	dataType uint8
	order    uint64
}

func NewTypedBatchSkipList() *TypedBatchSkipList {
	return &TypedBatchSkipList{
		head:  &typedBatchNode{forward: make([]*typedBatchNode, typedBatchSkipListMaxLevel)},
		level: 1,
	}
}

func typedBatchLevel(key uint64) int {
	// Deterministic mixing avoids a random source while retaining a geometric
	// level distribution for sequential sample indices.
	x := key + 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	x ^= x >> 31
	level := 1
	for level < typedBatchSkipListMaxLevel && x&1 == 0 {
		level++
		x >>= 1
	}
	return level
}

func (s *TypedBatchSkipList) Insert(startIndex uint64, dataType uint8, data interface{}) (oldBytes, newBytes int64, err error) {
	return s.insert(startIndex, dataType, data, 0)
}

// insertAtOrder inserts a batch using the MemTable-wide write order. This lets
// scalar and typed writes participate in the same last-write-wins ordering.
func (s *TypedBatchSkipList) insertAtOrder(startIndex uint64, dataType uint8, data interface{}, order uint64) (oldBytes, newBytes int64, err error) {
	return s.insert(startIndex, dataType, data, order)
}

func (s *TypedBatchSkipList) insert(startIndex uint64, dataType uint8, data interface{}, order uint64) (oldBytes, newBytes int64, err error) {
	if s.dataType != 0 && s.dataType != dataType {
		return 0, 0, fmt.Errorf("data type mismatch: have %d got %d", s.dataType, dataType)
	}
	buffer := &TypedChannelBuffer{}
	if err := buffer.WriteContinuous(startIndex, dataType, data); err != nil {
		return 0, 0, err
	}
	update := make([]*typedBatchNode, typedBatchSkipListMaxLevel)
	current := s.head
	for i := s.level - 1; i >= 0; i-- {
		for current.forward[i] != nil && current.forward[i].start < startIndex {
			current = current.forward[i]
		}
		update[i] = current
	}
	if order == 0 {
		s.order++
		order = s.order
	} else if order > s.order {
		s.order = order
	}
	// Keep a longer batch at its original order. Inserting the shorter
	// retry ahead of it charges both buffers and preserves intervening writes
	// in the tail, even when the tail starts at another batch's exact key.
	if existing := current.forward[0]; existing != nil && existing.start == startIndex && existing.buffer.count() <= buffer.count() {
		oldBytes = existing.buffer.approxBytes()
		existing.buffer = buffer
		existing.order = order
		s.dataType = dataType
		return oldBytes, buffer.approxBytes(), nil
	}
	level := typedBatchLevel(startIndex)
	if level > s.level {
		for i := s.level; i < level; i++ {
			update[i] = s.head
		}
		s.level = level
	}
	node := &typedBatchNode{start: startIndex, order: order, buffer: buffer, forward: make([]*typedBatchNode, level)}
	for i := 0; i < level; i++ {
		node.forward[i] = update[i].forward[i]
		update[i].forward[i] = node
	}
	s.dataType = dataType
	return 0, buffer.approxBytes(), nil
}

func (s *TypedBatchSkipList) buffersByWriteOrder() []*typedBatchNode {
	var nodes []*typedBatchNode
	for node := s.head.forward[0]; node != nil; node = node.forward[0] {
		nodes = append(nodes, node)
	}
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].order < nodes[j].order })
	return nodes
}

func (s *TypedBatchSkipList) count() int {
	total := 0
	for _, run := range s.materialize() {
		total += run.count()
	}
	return total
}

func (s *TypedBatchSkipList) approxBytes() int64 {
	var total int64
	for node := s.head.forward[0]; node != nil; node = node.forward[0] {
		total += node.buffer.approxBytes()
	}
	return total
}

// materialize applies batches in arrival order, then groups the resulting
// samples into sorted contiguous runs. This is deliberately deferred until a
// read or flush, keeping insertion at skip-list cost.
func (s *TypedBatchSkipList) materialize() []*TypedChannelBuffer {
	switch s.dataType {
	case domain.DataTypeADC_RAW_INT16:
		return materializeTyped[int16](s, func(b *TypedChannelBuffer) []int16 { return b.Int16 }, func(b *TypedChannelBuffer, v []int16) { b.Int16 = v })
	case domain.DataTypeADC_RAW_INT24:
		return materializeTyped[int32](s, func(b *TypedChannelBuffer) []int32 { return b.Int24 }, func(b *TypedChannelBuffer, v []int32) { b.Int24 = v })
	case domain.DataTypeFLOAT32:
		return materializeTyped[float32](s, func(b *TypedChannelBuffer) []float32 { return b.Float32 }, func(b *TypedChannelBuffer, v []float32) { b.Float32 = v })
	case domain.DataTypeFLOAT64:
		return materializeTyped[float64](s, func(b *TypedChannelBuffer) []float64 { return b.Float64 }, func(b *TypedChannelBuffer, v []float64) { b.Float64 = v })
	case domain.DataTypeINT64:
		return materializeTyped[int64](s, func(b *TypedChannelBuffer) []int64 { return b.Int64 }, func(b *TypedChannelBuffer, v []int64) { b.Int64 = v })
	default:
		return nil
	}
}

func materializeTyped[T any](s *TypedBatchSkipList, values func(*TypedChannelBuffer) []T, set func(*TypedChannelBuffer, []T)) []*TypedChannelBuffer {
	// Ordered, disjoint batches need only a linear copy. For overlaps
	// retain the write-order merge below, including retransmissions.
	ordered := true
	var end uint64
	for n := s.head.forward[0]; n != nil; n = n.forward[0] {
		if n.start < end {
			ordered = false
			break
		}
		end = n.start + uint64(len(values(n.buffer)))
	}
	if ordered {
		var runs []*TypedChannelBuffer
		for first := s.head.forward[0]; first != nil; {
			next := first.forward[0]
			count := len(values(first.buffer))
			for next != nil && next.start == first.start+uint64(count) {
				count += len(values(next.buffer))
				next = next.forward[0]
			}
			if count > 0 {
				data := make([]T, 0, count)
				for n := first; n != next; n = n.forward[0] {
					data = append(data, values(n.buffer)...)
				}
				run := &TypedChannelBuffer{DataType: s.dataType, StartIndex: first.start}
				set(run, data)
				runs = append(runs, run)
			}
			first = next
		}
		return runs
	}
	byIndex := make(map[uint64]T)
	for _, node := range s.buffersByWriteOrder() {
		for i, value := range values(node.buffer) {
			byIndex[node.start+uint64(i)] = value
		}
	}
	indices := make([]uint64, 0, len(byIndex))
	for index := range byIndex {
		indices = append(indices, index)
	}
	sort.Slice(indices, func(i, j int) bool { return indices[i] < indices[j] })
	var runs []*TypedChannelBuffer
	for i := 0; i < len(indices); {
		start := indices[i]
		end := i + 1
		for end < len(indices) && indices[end] == indices[end-1]+1 {
			end++
		}
		out := &TypedChannelBuffer{DataType: s.dataType, StartIndex: start}
		runValues := make([]T, end-i)
		for j := i; j < end; j++ {
			runValues[j-i] = byIndex[indices[j]]
		}
		set(out, runValues)
		runs = append(runs, out)
		i = end
	}
	return runs
}

// TypedChannelBuffer holds a contiguous typed sample run for one channel.
type TypedChannelBuffer struct {
	DataType   uint8
	StartIndex uint64
	Int16      []int16
	Int24      []int32
	Float32    []float32
	Float64    []float64
	Int64      []int64
}

func (b *TypedChannelBuffer) count() int {
	switch b.DataType {
	case domain.DataTypeADC_RAW_INT16:
		return len(b.Int16)
	case domain.DataTypeADC_RAW_INT24:
		return len(b.Int24)
	case domain.DataTypeFLOAT32:
		return len(b.Float32)
	case domain.DataTypeFLOAT64:
		return len(b.Float64)
	case domain.DataTypeINT64:
		return len(b.Int64)
	default:
		return 0
	}
}

func (b *TypedChannelBuffer) approxBytes() int64 {
	n := b.count()
	switch b.DataType {
	case domain.DataTypeADC_RAW_INT16:
		return int64(n * 2)
	case domain.DataTypeADC_RAW_INT24:
		return int64(n * 4)
	case domain.DataTypeFLOAT32:
		return int64(n * 4)
	case domain.DataTypeFLOAT64, domain.DataTypeINT64:
		return int64(n * 8)
	default:
		return 0
	}
}

// WriteContinuous appends contiguous samples starting at startIndex.
func (b *TypedChannelBuffer) WriteContinuous(startIndex uint64, dataType uint8, data interface{}) error {
	if b.DataType == 0 {
		b.DataType = dataType
		b.StartIndex = startIndex
	} else if b.DataType != dataType {
		return fmt.Errorf("data type mismatch: have %d got %d", b.DataType, dataType)
	}

	expected := b.StartIndex + uint64(b.count())
	if startIndex != expected {
		return fmt.Errorf("non-contiguous write: expected index %d got %d", expected, startIndex)
	}

	switch dataType {
	case domain.DataTypeADC_RAW_INT16:
		v, ok := data.([]int16)
		if !ok {
			return fmt.Errorf("expected []int16")
		}
		b.Int16 = append(b.Int16, v...)
	case domain.DataTypeADC_RAW_INT24:
		v, ok := data.([]int32)
		if !ok {
			return fmt.Errorf("expected []int32")
		}
		b.Int24 = append(b.Int24, v...)
	case domain.DataTypeFLOAT32:
		v, ok := data.([]float32)
		if !ok {
			return fmt.Errorf("expected []float32")
		}
		b.Float32 = append(b.Float32, v...)
	case domain.DataTypeFLOAT64:
		v, ok := data.([]float64)
		if !ok {
			return fmt.Errorf("expected []float64")
		}
		b.Float64 = append(b.Float64, v...)
	case domain.DataTypeINT64:
		v, ok := data.([]int64)
		if !ok {
			return fmt.Errorf("expected []int64")
		}
		b.Int64 = append(b.Int64, v...)
	default:
		return fmt.Errorf("unsupported typed data type: %d", dataType)
	}
	return nil
}

func (b *TypedChannelBuffer) toColumnChunk(channelID uint16) domain.ColumnChunk {
	chunk := domain.ColumnChunk{
		ChannelID:  channelID,
		DataType:   b.DataType,
		StartIndex: b.StartIndex,
	}
	switch b.DataType {
	case domain.DataTypeADC_RAW_INT16:
		chunk.Samples = b.Int16
	case domain.DataTypeADC_RAW_INT24:
		chunk.Samples24 = b.Int24
	case domain.DataTypeFLOAT32:
		chunk.Float32 = b.Float32
	case domain.DataTypeFLOAT64:
		chunk.Float64 = b.Float64
	case domain.DataTypeINT64:
		chunk.Int64 = b.Int64
	}
	return chunk
}

// ReadFloat32ByIndex returns float32 samples in [startIndex, endIndex) from buffer.
func (b *TypedChannelBuffer) ReadFloat32ByIndex(startIndex, endIndex uint64) []float32 {
	if b.DataType != domain.DataTypeFLOAT32 || len(b.Float32) == 0 {
		return nil
	}
	blockStart := b.StartIndex
	blockEnd := blockStart + uint64(len(b.Float32))
	if blockEnd <= startIndex || blockStart >= endIndex {
		return nil
	}
	from := uint64(0)
	if startIndex > blockStart {
		from = startIndex - blockStart
	}
	to := uint64(len(b.Float32))
	if endIndex < blockEnd {
		to = endIndex - blockStart
	}
	if from >= to {
		return nil
	}
	out := make([]float32, to-from)
	copy(out, b.Float32[from:to])
	return out
}

// ReadInt24ByIndex returns int24 samples in [startIndex, endIndex) from buffer.
func (b *TypedChannelBuffer) ReadInt24ByIndex(startIndex, endIndex uint64) []int32 {
	if b.DataType != domain.DataTypeADC_RAW_INT24 || len(b.Int24) == 0 {
		return nil
	}
	blockStart := b.StartIndex
	blockEnd := blockStart + uint64(len(b.Int24))
	if blockEnd <= startIndex || blockStart >= endIndex {
		return nil
	}
	from := uint64(0)
	if startIndex > blockStart {
		from = startIndex - blockStart
	}
	to := uint64(len(b.Int24))
	if endIndex < blockEnd {
		to = endIndex - blockStart
	}
	if from >= to {
		return nil
	}
	out := make([]int32, to-from)
	copy(out, b.Int24[from:to])
	return out
}

// ReadFloat64ByIndex returns float64 samples in [startIndex, endIndex) from buffer.
func (b *TypedChannelBuffer) ReadFloat64ByIndex(startIndex, endIndex uint64) []float64 {
	if b.DataType != domain.DataTypeFLOAT64 || len(b.Float64) == 0 {
		return nil
	}
	blockStart := b.StartIndex
	blockEnd := blockStart + uint64(len(b.Float64))
	if blockEnd <= startIndex || blockStart >= endIndex {
		return nil
	}
	from := uint64(0)
	if startIndex > blockStart {
		from = startIndex - blockStart
	}
	to := uint64(len(b.Float64))
	if endIndex < blockEnd {
		to = endIndex - blockStart
	}
	if from >= to {
		return nil
	}
	out := make([]float64, to-from)
	copy(out, b.Float64[from:to])
	return out
}

// ReadInt64ByIndex returns int64 samples in [startIndex, endIndex) from buffer.
func (b *TypedChannelBuffer) ReadInt64ByIndex(startIndex, endIndex uint64) []int64 {
	if b.DataType != domain.DataTypeINT64 || len(b.Int64) == 0 {
		return nil
	}
	blockStart := b.StartIndex
	blockEnd := blockStart + uint64(len(b.Int64))
	if blockEnd <= startIndex || blockStart >= endIndex {
		return nil
	}
	from := uint64(0)
	if startIndex > blockStart {
		from = startIndex - blockStart
	}
	to := uint64(len(b.Int64))
	if endIndex < blockEnd {
		to = endIndex - blockStart
	}
	if from >= to {
		return nil
	}
	out := make([]int64, to-from)
	copy(out, b.Int64[from:to])
	return out
}

// ReadInt16ByIndex returns int16 samples in range from buffer.
func (b *TypedChannelBuffer) ReadInt16ByIndex(startIndex, endIndex uint64) []int16 {
	if b.DataType != domain.DataTypeADC_RAW_INT16 || len(b.Int16) == 0 {
		return nil
	}
	blockStart := b.StartIndex
	blockEnd := blockStart + uint64(len(b.Int16))
	if blockEnd <= startIndex || blockStart >= endIndex {
		return nil
	}
	from := uint64(0)
	if startIndex > blockStart {
		from = startIndex - blockStart
	}
	to := uint64(len(b.Int16))
	if endIndex < blockEnd {
		to = endIndex - blockStart
	}
	if from >= to {
		return nil
	}
	out := make([]int16, to-from)
	copy(out, b.Int16[from:to])
	return out
}
