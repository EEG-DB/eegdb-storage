package sstable

import (
	"fmt"
	"math"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-codec/pkg/wire"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
)

// EnableSharedHuffman opts this writer into self-contained shared-model PCM
// chunks. Call before any WriteBlock. Callers still determine block/chunk
// boundaries. Only encoded bytes can be staged across calls. Self-contained
// models require four frames per chunk; dictionary-referenced chunks may contain
// a single frame.
func (w *Writer) EnableSharedHuffman(frameDurationSec float64) error {
	if w.blockCount != 0 {
		return fmt.Errorf("shared Huffman must be configured before writing blocks")
	}
	if math.IsNaN(frameDurationSec) || math.IsInf(frameDurationSec, 0) || frameDurationSec <= 0 {
		return fmt.Errorf("invalid shared Huffman frame duration")
	}
	if w.lossyCodec != eegcodec.LossyCodecNone || !eegcodec.IsAdaptiveBlockCodec(w.blockCodec) {
		return fmt.Errorf("shared Huffman requires lossless adaptive compression")
	}
	w.sharedHuffmanFrameDurationSec = frameDurationSec
	return nil
}

// SetSharedHuffmanModel installs a container-managed model for one channel.
// Referenced chunks remain independently addressable through the SSTable model
// dictionary and never depend on decoding an earlier data block.
func (w *Writer) SetSharedHuffmanModel(channelID uint16, dataType uint8, model *eegcodec.SharedHuffmanModel) error {
	if w.blockCount != 0 || w.channels != nil {
		return fmt.Errorf("shared Huffman models must be configured before the channel directory")
	}
	if dataType != domain.DataTypeADC_RAW_INT16 && dataType != domain.DataTypeADC_RAW_INT24 {
		return fmt.Errorf("shared Huffman model requires INT16 or INT24")
	}
	data, err := model.MarshalBinary()
	if err != nil {
		return err
	}
	dt := wire.DataType(dataType)
	validated, err := eegcodec.ParseSharedHuffmanModel(data, dt)
	if err != nil {
		return err
	}
	w.sharedHuffmanModels[channelID] = sharedHuffmanModelEntry{id: uint32(channelID) + 1, channelID: channelID, dataType: dataType, model: validated, data: data}
	return nil
}

func (w *Writer) trySharedHuffman(chunk domain.ColumnChunk) ([]byte, wire.Algo, error) {
	if chunk.DataType != domain.DataTypeADC_RAW_INT16 && chunk.DataType != domain.DataTypeADC_RAW_INT24 {
		return nil, 0, nil
	}
	rate := w.sampleRateForChannel(chunk.ChannelID)
	frame := math.Round(rate * w.sharedHuffmanFrameDurationSec)
	if frame < 1 || frame > 65536 || math.IsNaN(frame) {
		return nil, 0, nil
	}
	count := domain.ColumnChunkCount(chunk)
	if count < 1 || count > 1<<20 {
		return nil, 0, nil
	}
	options := eegcodec.SharedHuffmanOptions{FrameSamples: int(frame), SampleRate: rate, SegmentDurationSec: w.segmentDurationSec, BlockCodec: w.blockCodec}
	if entry, ok := w.sharedHuffmanModels[chunk.ChannelID]; ok && entry.dataType == chunk.DataType {
		var payload []byte
		var err error
		if chunk.DataType == domain.DataTypeADC_RAW_INT16 {
			payload, err = eegcodec.EncodeInt16SharedHuffmanReferenced(chunk.Samples, options, entry.model, entry.id)
		} else {
			payload, err = eegcodec.EncodeInt24SharedHuffmanReferenced(chunk.Samples24, options, entry.model, entry.id)
		}
		return payload, wire.AlgoSharedHuffmanRef, err
	}
	if count < 4*int(frame) {
		return nil, 0, nil
	}
	// The baseline has already been selected, including any columnar or local cuts.
	var payload []byte
	var err error
	if chunk.DataType == domain.DataTypeADC_RAW_INT16 {
		payload, _, err = eegcodec.EncodeInt16SamplesPreferred(chunk.Samples, wire.AlgoSharedHuffman, rate, w.sharedHuffmanFrameDurationSec)
	} else {
		payload, _, err = eegcodec.EncodeInt32SamplesPreferred(chunk.Samples24, wire.AlgoSharedHuffman, rate, w.sharedHuffmanFrameDurationSec)
	}
	if err != nil {
		return nil, 0, nil
	}
	return payload, wire.AlgoSharedHuffman, nil
}
