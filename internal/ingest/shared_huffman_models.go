package ingest

import (
	"context"
	"fmt"
	"math"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/go-edflib"
)

func trainEDFSharedHuffmanModels(ctx context.Context, path string, hdr edflib.Header, fromRecord, endRecord, limit int) (map[uint16]*eegcodec.SharedHuffmanModel, error) {
	reader, err := edflib.OpenRead(path, true)
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	bdf := edflib.IsBDF(hdr.FileType)
	values16 := make([][]int16, hdr.NumSignals)
	values24 := make([][]int32, hdr.NumSignals)
	targets := make([]int, hdr.NumSignals)
	for signal := range targets {
		targets[signal] = min(limit, max(1, int(math.Ceil(256*hdr.Signals[signal].SampleRate))))
	}
	for record := 0; record < endRecord; record++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		done := record >= fromRecord
		for signal := 0; signal < hdr.NumSignals; signal++ {
			if bdf {
				values, readErr := readRecordSamplesInt24(reader, hdr, signal)
				if readErr != nil {
					return nil, fmt.Errorf("record %d signal %d: %w", record, signal, readErr)
				}
				if record >= fromRecord && len(values24[signal]) < targets[signal] {
					remaining := targets[signal] - len(values24[signal])
					values24[signal] = append(values24[signal], values[:min(remaining, len(values))]...)
				}
				done = done && len(values24[signal]) >= targets[signal]
			} else {
				values, readErr := readRecordSamples(reader, hdr, signal)
				if readErr != nil {
					return nil, fmt.Errorf("record %d signal %d: %w", record, signal, readErr)
				}
				if record >= fromRecord && len(values16[signal]) < targets[signal] {
					remaining := targets[signal] - len(values16[signal])
					values16[signal] = append(values16[signal], values[:min(remaining, len(values))]...)
				}
				done = done && len(values16[signal]) >= targets[signal]
			}
		}
		if done {
			break
		}
	}
	models := make(map[uint16]*eegcodec.SharedHuffmanModel)
	for signal := 0; signal < hdr.NumSignals; signal++ {
		// Very short chunks cannot select shared Huffman and should not pay for
		// an unused dictionary entry.
		needed := int(math.Ceil(16 * hdr.Signals[signal].SampleRate))
		if (!bdf && len(values16[signal]) < needed) || (bdf && len(values24[signal]) < needed) {
			continue
		}
		var model *eegcodec.SharedHuffmanModel
		if bdf {
			model, err = eegcodec.TrainInt24SharedHuffmanModel(values24[signal], targets[signal])
		} else {
			model, err = eegcodec.TrainInt16SharedHuffmanModel(values16[signal], targets[signal])
		}
		if err != nil {
			return nil, err
		}
		models[uint16(signal)] = model
	}
	return models, nil
}
