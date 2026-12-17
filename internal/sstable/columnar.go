package sstable

import (
	"fmt"
	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"math"
)

// EnableColumnar enables measured offline trials. Range decoding touches only
// intersecting shuffle frames, capped at 2048 samples. Discrete candidates are
// already available in ordinary adaptive PCM; this option adds shuffle trials.
func (w *Writer) EnableColumnar(frameDurationSec float64, bitPlanes bool) error {
	if w.blockCount != 0 || w.channels != nil {
		return fmt.Errorf("columnar coding must be configured before the channel directory")
	}
	if math.IsNaN(frameDurationSec) || math.IsInf(frameDurationSec, 0) || frameDurationSec <= 0 {
		return fmt.Errorf("invalid columnar frame duration")
	}
	if w.lossyCodec != eegcodec.LossyCodecNone || !eegcodec.IsAdaptiveBlockCodec(w.blockCodec) {
		return fmt.Errorf("columnar coding requires lossless adaptive compression")
	}
	w.columnarFrameDurationSec = frameDurationSec
	w.columnarBitPlanes = bitPlanes
	return nil
}
func (w *Writer) tryColumnar(chunk domain.ColumnChunk) ([]byte, error) {
	if domain.ColumnChunkCount(chunk) < 1 || domain.ColumnChunkCount(chunk) > 1<<20 {
		return nil, nil
	}
	frame := math.Round(w.sampleRateForChannel(chunk.ChannelID) * w.columnarFrameDurationSec)
	if math.IsNaN(frame) || math.IsInf(frame, 0) || frame < 1 {
		return nil, nil
	}
	options := eegcodec.ColumnarOptions{FrameSamples: int(min(frame, 2048)), BitPlanes: w.columnarBitPlanes}
	switch chunk.DataType {
	case domain.DataTypeADC_RAW_INT16:
		return eegcodec.EncodeInt16Columnar(chunk.Samples, options)
	case domain.DataTypeADC_RAW_INT24:
		return eegcodec.EncodeInt24Columnar(chunk.Samples24, options)
	}
	return nil, nil
}
