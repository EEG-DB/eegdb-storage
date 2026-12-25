package engine

import (
	"encoding/binary"
	"fmt"
	"math"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
)

// High-bit length separates WB01 from scalar frames. Little endian:
// length, magic, first sequence, first index, channel, type, flags,
// count, study ID length, ID, optional explicit indices, values, CRC32.
const (
	batchFlag     uint32 = 1 << 31
	batchHeader          = 34
	batchLimit           = 65536
	maxBatchBytes        = batchHeader + 1024 + 10*batchLimit + 4
	indexed              = 1
	sparse               = 2
	moreFrames           = 4
)

type walBatch struct {
	first, start uint64
	study        string
	channel      uint16
	indices      []uint64
	samples      domain.SampleBatch
	more         bool
}

func batchWidth(kind uint8) int {
	switch kind {
	case domain.DataTypeADC_RAW_INT16:
		return 2
	case domain.DataTypeADC_RAW_INT24:
		return 3
	case domain.DataTypeFLOAT32:
		return 4
	case domain.DataTypeFLOAT64, domain.DataTypeINT64:
		return 8
	}
	return 0
}

func (w *WAL) appendBatch(study string, ch uint16, start uint64, indices []uint64, b domain.SampleBatch) (uint64, error) {
	count := b.Count()
	if count == 0 {
		return 0, nil
	}
	if indices == nil {
		if err := (domain.ChannelWrite{StartIndex: start, Samples: b}).Validate(); err != nil {
			return 0, err
		}
	}
	return w.appendChannels(study, []domain.ChannelWrite{{ChannelID: ch, StartIndex: start, Samples: b}}, indices)
}

// appendChannels preserves WB01 frame boundaries so recovery can replay a
// complete prefix of an interrupted window. Only single-channel calls use indices.
func (w *WAL) appendChannels(study string, writes []domain.ChannelWrite, indices []uint64) (uint64, error) {
	if len(study) > 1024 {
		return 0, fmt.Errorf("WAL study ID too long")
	}
	total := 0
	for _, ch := range writes {
		n := ch.Samples.Count()
		if n > math.MaxInt-total {
			return 0, fmt.Errorf("WAL sample count overflow")
		}
		total += n
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	wf, last, err := w.prepareLocked(study, total)
	if err != nil {
		return 0, err
	}
	for _, ch := range writes {
		last, err = w.writeFramesLocked(wf, study, last, ch, indices)
		if err != nil {
			return 0, err
		}
	}
	if err := w.commitLocked(study, wf); err != nil {
		return 0, err
	}
	return last, nil
}

func (w *WAL) writeFramesLocked(wf *walFile, study string, last uint64, write domain.ChannelWrite, indices []uint64) (uint64, error) {
	ch, start, b := write.ChannelID, write.StartIndex, write.Samples
	count := b.Count()
	for off := 0; off < count; {
		n := min(batchLimit, count-off)
		flags := byte(0)
		pos := start + uint64(off)
		width := batchWidth(b.DataType)
		if indices != nil {
			pos = indices[off]
			flags = indexed
			for i, x := range indices[off : off+n] {
				if x != pos+uint64(i) || x < pos {
					flags |= sparse
					width += 8
					break
				}
			}
		}
		if off+n < count {
			flags |= moreFrames
		}
		size := batchHeader + len(study) + width*n + 4
		if cap(wf.scratch) < size {
			wf.scratch = make([]byte, size)
		}
		buf := wf.scratch[:size]
		le := binary.LittleEndian
		le.PutUint32(buf, uint32(size)|batchFlag)
		copy(buf[4:8], "WB01")
		le.PutUint64(buf[8:], last+1)
		le.PutUint64(buf[16:], pos)
		le.PutUint16(buf[24:], ch)
		buf[26], buf[27] = b.DataType, flags
		le.PutUint32(buf[28:], uint32(n))
		le.PutUint16(buf[32:], uint16(len(study)))
		copy(buf[batchHeader:], study)
		data := buf[batchHeader+len(study) : size-4]
		if flags&sparse != 0 {
			for i, v := range indices[off : off+n] {
				le.PutUint64(data[8*i:], v)
			}
			data = data[8*n:]
		}
		switch b.DataType {
		case domain.DataTypeADC_RAW_INT16:
			for i, v := range b.Int16[off : off+n] {
				le.PutUint16(data[i*2:], uint16(v))
			}
		case domain.DataTypeADC_RAW_INT24:
			for i, v := range b.Int24[off : off+n] {
				data[3*i], data[3*i+1], data[3*i+2] = byte(v), byte(v>>8), byte(v>>16)
			}
		case domain.DataTypeFLOAT32:
			for i, v := range b.Float32[off : off+n] {
				le.PutUint32(data[i*4:], math.Float32bits(v))
			}
		case domain.DataTypeFLOAT64:
			for i, v := range b.Float64[off : off+n] {
				le.PutUint64(data[i*8:], math.Float64bits(v))
			}
		case domain.DataTypeINT64:
			for i, v := range b.Int64[off : off+n] {
				le.PutUint64(data[i*8:], uint64(v))
			}
		}
		le.PutUint32(buf[size-4:], walChecksum(buf[:size-4]))
		if _, err := wf.writer.Write(buf); err != nil {
			return 0, fmt.Errorf("write WAL batch: %w", err)
		}
		wf.size += int64(size)
		last += uint64(n)
		w.lastSeq[study] = last
		off += n
	}
	return last, nil
}

// A checkpoint may fall inside a frame. Validate the entire frame before
// slicing off the checkpointed prefix. Scans need only the last sequence.
func decodeBatch(buf []byte, studyID string, checkpoint uint64, visit func(walBatch)) (uint64, error) {
	le := binary.LittleEndian
	size := len(buf)
	if size < batchHeader+4 || string(buf[4:8]) != "WB01" {
		return 0, fmt.Errorf("invalid WAL batch header")
	}
	if err := validateWALChecksum(buf[:size-4], le.Uint32(buf[size-4:])); err != nil {
		return 0, err
	}
	first, start := le.Uint64(buf[8:]), le.Uint64(buf[16:])
	kind, flags := buf[26], buf[27]&^moreFrames
	count, idLen := int(le.Uint32(buf[28:])), int(le.Uint16(buf[32:]))
	width := batchWidth(kind)
	if count <= 0 || count > batchLimit || idLen > 1024 || width == 0 || first == 0 || uint64(count-1) > math.MaxUint64-first ||
		(flags != 0 && (kind != domain.DataTypeADC_RAW_INT16 || (flags != indexed && flags != indexed|sparse))) {
		return 0, fmt.Errorf("invalid WAL batch fields")
	}
	stride := width
	if flags&sparse != 0 {
		stride += 8
	} else if uint64(count-1) > math.MaxUint64-start {
		return 0, fmt.Errorf("WAL index overflow")
	}
	if size != batchHeader+idLen+stride*count+4 {
		return 0, fmt.Errorf("invalid WAL batch size")
	}
	if string(buf[batchHeader:batchHeader+idLen]) != studyID {
		return 0, fmt.Errorf("WAL study mismatch: expected %q", studyID)
	}
	last := first + uint64(count-1)
	if visit == nil || last <= checkpoint {
		return last, nil
	}
	skip := 0
	if first <= checkpoint {
		skip = int(checkpoint - first + 1)
	}
	b := walBatch{more: buf[27]&moreFrames != 0, first: first + uint64(skip), start: start + uint64(skip), study: string(buf[batchHeader : batchHeader+idLen]), channel: le.Uint16(buf[24:])}
	data := buf[batchHeader+idLen : size-4]
	n := count - skip
	if flags&indexed != 0 {
		b.indices = make([]uint64, n)
		for i := range b.indices {
			if flags&sparse != 0 {
				b.indices[i] = le.Uint64(data[8*(i+skip):])
			} else {
				b.indices[i] = b.start + uint64(i)
			}
		}
		if flags&sparse != 0 {
			data = data[count*8:]
		}
	}
	data = data[skip*width:]
	s := &b.samples
	s.DataType = kind
	switch kind {
	case domain.DataTypeADC_RAW_INT16:
		s.Int16 = make([]int16, n)
		for i := range s.Int16 {
			s.Int16[i] = int16(le.Uint16(data[i*2:]))
		}
	case domain.DataTypeADC_RAW_INT24:
		s.Int24 = make([]int32, n)
		for i := range s.Int24 {
			s.Int24[i] = int32(data[3*i]) | int32(data[3*i+1])<<8 | int32(int8(data[3*i+2]))<<16
		}
	case domain.DataTypeFLOAT32:
		s.Float32 = make([]float32, n)
		for i := range s.Float32 {
			s.Float32[i] = math.Float32frombits(le.Uint32(data[i*4:]))
		}
	case domain.DataTypeFLOAT64:
		s.Float64 = make([]float64, n)
		for i := range s.Float64 {
			s.Float64[i] = math.Float64frombits(le.Uint64(data[i*8:]))
		}
	case domain.DataTypeINT64:
		s.Int64 = make([]int64, n)
		for i := range s.Int64 {
			s.Int64[i] = int64(le.Uint64(data[i*8:]))
		}
	}
	visit(b)
	return last, nil
}

func singleBatch(rec WALRecord) walBatch {
	b := walBatch{first: rec.Sequence, start: rec.SampleIndex, study: rec.StudyID, channel: rec.ChannelID}
	s := &b.samples
	s.DataType = rec.DataType
	switch rec.DataType {
	case domain.DataTypeADC_RAW_INT16:
		s.Int16 = []int16{rec.Value}
		b.indices = []uint64{rec.SampleIndex}
	case domain.DataTypeADC_RAW_INT24:
		s.Int24 = []int32{int32(rec.RawValue)}
	case domain.DataTypeFLOAT32:
		s.Float32 = []float32{math.Float32frombits(uint32(rec.RawValue))}
	case domain.DataTypeFLOAT64:
		s.Float64 = []float64{math.Float64frombits(rec.RawValue)}
	case domain.DataTypeINT64:
		s.Int64 = []int64{int64(rec.RawValue)}
	}
	return b
}

func (w *WAL) prepareLocked(study string, count int) (*walFile, uint64, error) {
	last, ok := w.lastSeq[study]
	if !ok {
		var err error
		last, err = w.maxSequenceLocked(study)
		if err != nil {
			return nil, 0, err
		}
	}
	if uint64(count) > math.MaxUint64-last {
		return nil, 0, fmt.Errorf("WAL sequence overflow")
	}
	wf := w.files[study]
	if wf == nil {
		var err error
		wf, err = w.openWalFile(study)
		if err != nil {
			return nil, 0, err
		}
		w.files[study] = wf
	}
	return wf, last, nil
}

// Reassemble a split call before inserting into the typed skip list.
// Otherwise an internal frame boundary could replace an earlier run at
// the same index, changing overlap semantics after a restart.
func (b *walBatch) extend(next walBatch) error {
	n := uint64(b.samples.Count())
	if b.first+n != next.first || b.channel != next.channel || b.study != next.study || b.samples.DataType != next.samples.DataType ||
		(b.indices == nil) != (next.indices == nil) || (b.indices == nil && b.start+n != next.start) {
		return fmt.Errorf("inconsistent WAL batch continuation")
	}
	b.indices = append(b.indices, next.indices...)
	b.samples.Int16 = append(b.samples.Int16, next.samples.Int16...)
	b.samples.Int24 = append(b.samples.Int24, next.samples.Int24...)
	b.samples.Float32 = append(b.samples.Float32, next.samples.Float32...)
	b.samples.Float64 = append(b.samples.Float64, next.samples.Float64...)
	b.samples.Int64 = append(b.samples.Int64, next.samples.Int64...)
	b.more = next.more
	return nil
}
