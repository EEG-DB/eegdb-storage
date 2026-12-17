package sstable

import (
	"encoding/binary"
	"hash/crc32"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
)

const (
	modelTableBytes = 12 // magic, count and CRC
	modelEntryBytes = 12
	maxModelBlocks  = 8
	maxModelBytes   = 4 << 20
)

type encodedBlock struct {
	data   []byte
	offers []modelOffer
}

// A referenced payload that beats the baseline but cannot pay for its
// dictionary in a single chunk. Offsets include the original chunk header.
type modelOffer struct {
	start, end int
	channel    uint16
	payload    []byte
}

// Only defer writes when there are offers to amortize. Both alternatives
// own their bytes, so the caller may immediately reuse all input samples.
func (w *Writer) queueModelBlock(b encodedBlock) error {
	if w.writeErr != nil {
		return w.writeErr
	}
	cost := cap(b.data)
	for _, o := range b.offers {
		cost += cap(o.payload)
	}
	if len(w.modelBatch) >= maxModelBlocks || cost > maxModelBytes-w.batchBytes {
		if err := w.flushModelBatch(); err != nil {
			return err
		}
	}
	if cost > maxModelBytes || (len(w.modelBatch) == 0 && len(b.offers) == 0) {
		_, w.writeErr = w.file.Write(b.data)
		return w.writeErr
	}
	w.modelBatch = append(w.modelBatch, b)
	w.batchBytes += cost
	return nil
}

func (w *Writer) flushModelBatch() error {
	if w.writeErr != nil || len(w.modelBatch) == 0 {
		return w.writeErr
	}
	savings := make(map[uint16]int)
	for _, b := range w.modelBatch {
		for _, o := range b.offers {
			savings[o.channel] += o.end - o.start - ChunkHeaderSize - len(o.payload)
		}
	}
	net := 0
	for ch, saved := range savings {
		entry := w.sharedHuffmanModels[ch]
		if w.sharedHuffmanModelsUsed[entry.id] || saved <= modelEntryBytes+len(entry.data) {
			delete(savings, ch)
			continue
		}
		net += saved - modelEntryBytes - len(entry.data)
	}
	if len(w.sharedHuffmanModelsUsed) > 0 || net > modelTableBytes {
		for ch := range savings {
			w.sharedHuffmanModelsUsed[w.sharedHuffmanModels[ch].id] = true
		}
	}

	first := len(w.blockEntries) - len(w.modelBatch)
	offset := w.blockEntries[first].Offset
	for i, b := range w.modelBatch {
		data, err := w.applyModelOffers(b)
		if err == nil {
			_, err = w.file.Write(data)
		}
		if err != nil {
			w.writeErr = err
			return err
		}
		entry := &w.blockEntries[first+i]
		entry.Offset, entry.Size = offset, uint32(len(data))
		offset += uint64(len(data))
	}
	w.currentOffset = int64(offset)
	clear(w.modelBatch)
	w.modelBatch = w.modelBatch[:0]
	w.batchBytes = 0
	return nil
}

// Offers occur in ascending order, only on blocks without bundle offsets.
// Each accepted payload is strictly shorter so compaction is safe in place.
func (w *Writer) applyModelOffers(b encodedBlock) ([]byte, error) {
	data := b.data
	src, dst := 0, 0
	for _, o := range b.offers {
		if !w.sharedHuffmanModelsUsed[w.sharedHuffmanModels[o.channel].id] {
			continue
		}
		var h ChunkHeader
		if err := h.Deserialize(data[o.start : o.start+ChunkHeaderSize]); err != nil {
			return nil, err
		}
		h.CompressAlgo = domain.CompressSharedHuffmanRef
		h.CompressedSize = uint32(len(o.payload))
		h.ChunkCRC16 = 0
		dst += copy(data[dst:], data[src:o.start])
		dst += copy(data[dst:], sealChunkHeader(h, o.payload))
		dst += copy(data[dst:], o.payload)
		src = o.end
	}
	if src == 0 {
		return data, nil
	}
	dst += copy(data[dst:], data[src:len(data)-BlockFooterSize])
	data = data[:dst+BlockFooterSize]
	var h BlockHeader
	if err := h.Deserialize(data); err != nil {
		return nil, err
	}
	h.BlockDataSize = uint32(dst - BlockHeaderSize)
	h.serializeInto(data)
	binary.LittleEndian.PutUint32(data[dst:], crc32.ChecksumIEEE(data[:dst]))
	return data, nil
}
