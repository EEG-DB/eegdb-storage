package sstable

import (
	"fmt"
	"math"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb-codec/pkg/wire"
	"github.com/eegdb/eegdb-storage/internal/domain"
)

// EnableSharedHuffman opts this writer into self-contained shared-model PCM
// chunks. Call before any WriteBlock. Callers still determine block/chunk
// boundaries: no samples are buffered across WriteBlock calls. At least four
// frames in one channel chunk are needed to try the candidate. Reader versions
// supporting AlgoSharedHuffman must be deployed before enabling this option.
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
		return nil, 0, fmt.Errorf("shared Huffman frame size out of range for channel %d", chunk.ChannelID)
	}
	count := domain.ColumnChunkCount(chunk)
	if count < int(frame)*4 || count > 1<<20 {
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
	if chunk.DataType == domain.DataTypeADC_RAW_INT16 {
		return eegcodec.EncodeInt16SharedHuffman(chunk.Samples, options)
	}
	return eegcodec.EncodeInt24SharedHuffman(chunk.Samples24, options)
}
