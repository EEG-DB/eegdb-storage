package sstable

import (
	"maps"

	"github.com/eegdb/eegdb-storage/internal/domain"
)

type blockInterval struct {
	start    int64
	duration uint32
	chunks   []domain.ColumnChunk
}

// trialEncoder shares only immutable configuration, signal slices and
// trained models. No file handle or index is available to speculative writes.
func (w *Writer) trialEncoder() *Writer {
	trial := &Writer{
		channels:                      w.channels,
		channelSlots:                  w.channelSlots,
		localCuts:                     w.localCuts,
		blockCodec:                    w.blockCodec,
		lossyCodec:                    w.lossyCodec,
		lossyParams:                   w.lossyParams,
		segmentDurationSec:            w.segmentDurationSec,
		columnarFrameDurationSec:      w.columnarFrameDurationSec,
		columnarBitPlanes:             w.columnarBitPlanes,
		sharedHuffmanFrameDurationSec: w.sharedHuffmanFrameDurationSec,
		sharedHuffmanModels:           w.sharedHuffmanModels,
		sharedHuffmanModelsUsed:       maps.Clone(w.sharedHuffmanModelsUsed),
		bundleHistory:                 w.bundleHistory, // assembleBlockData builds a new map for each block.
	}
	if w.adaptiveSelector != nil {
		trial.adaptiveSelector = w.adaptiveSelector.Clone()
		trial.chunkAdaptiveSelectors = make(map[uint16]*lockedAdaptiveSelector, len(w.chunkAdaptiveSelectors))
		for id, selector := range w.chunkAdaptiveSelectors {
			trial.chunkAdaptiveSelectors[id] = &lockedAdaptiveSelector{selector: selector.selector.Clone()}
		}
	}
	return trial
}

// chooseLayout compares two encodings of exactly the same bounded interval.
// Channel directories, channel indexes and coverage runs are invariant.
// The serialized block includes bitmap, chunk headers, bundles and footer.
// Charge the model directory once per layout, including any first-use models.
func (w *Writer) chooseLayout(whole blockInterval, parts []blockInterval) error {
	if len(parts) < 2 {
		return w.writePhysicalBlock(whole.start, whole.duration, whole.chunks)
	}
	trial := w.trialEncoder()
	single, err := w.encodeBlock(whole.start, whole.duration, whole.chunks)
	if err != nil {
		return err
	}
	models, err := w.modelDirectory()
	if err != nil {
		return err
	}
	budget := len(single) + BlockIndexEntrySize + len(models)
	keepWhole := func() error { return w.appendBlock(whole.start, whole.chunks, single) }
	if w.screenSplit(parts, budget) {
		return keepWhole()
	}
	encoded := make([][]byte, len(parts))
	for i, p := range parts {
		if len(p.chunks) == 0 {
			continue
		}
		data, err := trial.encodeBlock(p.start, p.duration, p.chunks)
		if err != nil {
			return keepWhole()
		}
		budget -= len(data) + BlockIndexEntrySize
		if budget <= 0 {
			return keepWhole()
		}
		encoded[i] = data
	}
	splitModels, err := trial.modelDirectory()
	if err != nil || len(splitModels) >= budget {
		return keepWhole()
	}
	// Commit the actual winning bytes without running the adaptive codec again.
	w.adaptiveSelector = trial.adaptiveSelector
	w.chunkAdaptiveSelectors = trial.chunkAdaptiveSelectors
	w.bundleHistory = trial.bundleHistory
	w.sharedHuffmanModelsUsed = trial.sharedHuffmanModelsUsed
	for i, data := range encoded {
		if data != nil {
			if err := w.appendBlock(parts[i].start, parts[i].chunks, data); err != nil {
				return err
			}
		}
	}
	return nil
}
