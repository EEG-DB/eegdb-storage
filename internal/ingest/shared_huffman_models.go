package ingest

import (
	"context"
	"fmt"
	"math"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/eegdb/go-edflib"
)

func trainEDFSharedHuffmanModels(ctx context.Context, reader *digitalRecords, hdr edflib.Header, fromRecord, endRecord, limit int) (map[uint16]*eegcodec.SharedHuffmanModel, error) {
	var err error
	bdf := edflib.IsBDF(hdr.FileType)
	values16 := make([][]int16, hdr.NumSignals)
	values24 := make([][]int32, hdr.NumSignals)
	targets := make([]int, hdr.NumSignals)
	for signal := range targets {
		targets[signal] = min(limit, max(1, int(math.Ceil(256*hdr.Signals[signal].SampleRate))))
	}
	for record := fromRecord; record < endRecord; record++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := reader.read(record); err != nil {
			return nil, fmt.Errorf("record %d: %w", record, err)
		}
		done := true
		for signal, sh := range hdr.Signals {
			if bdf {
				count := min(sh.SamplesPerRecord, targets[signal]-len(values24[signal]))
				values24[signal] = reader.append24(values24[signal], signal, count)
				done = done && len(values24[signal]) >= targets[signal]
			} else {
				count := min(sh.SamplesPerRecord, targets[signal]-len(values16[signal]))
				values16[signal] = reader.append16(values16[signal], signal, count)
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
