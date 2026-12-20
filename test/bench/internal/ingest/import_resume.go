package ingest

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"math"
	"os"
	"path/filepath"
	"time"

	codec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	edf "github.com/EEG-DB/eegdb-storage/test/bench/internal/edf"
	"github.com/EEG-DB/eegdb-storage/internal/logging"
	"github.com/EEG-DB/eegdb-storage/internal/sstable"
	"github.com/eegdb/go-edflib"
)

// ImportFromRecord continues an EDF import from the given data record index.
// Writes remaining records to a new L0 SSTable file.
func (imp *EDFImporter) ImportFromRecord(filePath, studyID string, attrs domain.StudyAttrs, fromRecord int, _ string) (*ImportResult, error) {
	return imp.ImportFromRecordContext(context.Background(), filePath, studyID, attrs, fromRecord, "")
}

func (imp *EDFImporter) ImportFromRecordContext(ctx context.Context, filePath, studyID string, attrs domain.StudyAttrs, fromRecord int, _ string) (*ImportResult, error) {
	return imp.importRecords(ctx, filePath, studyID, attrs, fromRecord, 0, nil)
}

// ImportWithMaxRecords imports at most maxRecords data records (for checkpoint/resume).
func (imp *EDFImporter) ImportWithMaxRecords(filePath, studyID string, attrs domain.StudyAttrs, maxRecords int) (*ImportResult, error) {
	return imp.importRecords(context.Background(), filePath, studyID, attrs, 0, maxRecords, nil)
}

func (imp *EDFImporter) importRecords(ctx context.Context, filePath, studyID string, attrs domain.StudyAttrs, fromRecord, maxRecords int, sourceHash hash.Hash) (*ImportResult, error) {
	defer logging.StartTimer(ingestLogger, "import_records", "file_path", filePath, "study_id", studyID, "from_record", fromRecord)()
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if imp.sharedHuffman && (imp.lossyCodec != codec.LossyCodecNone || !codec.IsAdaptiveBlockCodec(imp.blockCodec)) {
		return nil, fmt.Errorf("shared Huffman import requires lossless adaptive compression")
	}
	reader, hdr, err := openDigitalRecords(ctx, filePath, sourceHash)
	if err != nil {
		return nil, fmt.Errorf("open edf: %w", err)
	}
	defer reader.file.Close()
	if err := validateEDFFileHeader(hdr); err != nil {
		return nil, fmt.Errorf("invalid edf parameters: %w", err)
	}

	numRecords := int(hdr.DataRecords)
	if numRecords <= 0 {
		return nil, fmt.Errorf("edf file has no data records")
	}
	if fromRecord < 0 || fromRecord >= numRecords {
		return nil, fmt.Errorf("from_record %d >= total records %d", fromRecord, numRecords)
	}
	windowDurationMs := imp.maxWindowDurationMs
	endRecord := numRecords
	if maxRecords > 0 {
		endRecord = fromRecord + maxRecords
		if endRecord > numRecords {
			endRecord = numRecords
		}
	}

	if err := os.MkdirAll(imp.outputDir, 0755); err != nil {
		return nil, fmt.Errorf("create output dir: %w", err)
	}

	var outputPath string
	if fromRecord == 0 && maxRecords == 0 {
		outputPath = filepath.Join(imp.outputDir, studyID+domain.SSTableFileExt)
	} else if fromRecord > 0 {
		outputPath = filepath.Join(imp.outputDir, fmt.Sprintf("%s_r%d%s", studyID, fromRecord, domain.SSTableFileExt))
	} else {
		outputPath = filepath.Join(imp.outputDir, fmt.Sprintf("%s_part%s", studyID, domain.SSTableFileExt))
	}

	writer, err := sstable.NewWriterWithCodecLossyParamsAndSegmentDuration(outputPath, windowDurationMs, imp.blockCodec, imp.lossyCodec, imp.lossyParams, imp.segmentDurationSec)
	if err != nil {
		return nil, fmt.Errorf("create sstable writer: %w", err)
	}
	// A failed WriteBlock may already have written part of a dynamic window.
	// Never retry that window in the same file or publish an invalid checkpoint.
	abortWrite := func(cause error) (*ImportResult, error) {
		return nil, errors.Join(cause, writer.Close(), os.Remove(outputPath))
	}
	if imp.autoWindowDuration {
		writer.EnableDynamicWindows()
	}
	if imp.sharedHuffman {
		// Four-second frames amortize SHF1's directory and warmup cost while
		// keeping bounded range decoding inside the existing storage window.
		if err := writer.EnableSharedHuffman(4); err != nil {
			return abortWrite(fmt.Errorf("configure shared Huffman: %w", err))
		}
		models, modelErr := trainEDFSharedHuffmanModels(ctx, reader, hdr, fromRecord, endRecord, 32768)
		if modelErr != nil {
			return abortWrite(fmt.Errorf("train shared Huffman models: %w", modelErr))
		}

		for channelID, model := range models {
			dataType := domain.DataTypeADC_RAW_INT16
			if edflib.IsBDF(hdr.FileType) {
				dataType = domain.DataTypeADC_RAW_INT24
			}
			if err := writer.SetSharedHuffmanModel(channelID, uint8(dataType), model); err != nil {
				return abortWrite(fmt.Errorf("configure shared Huffman model: %w", err))
			}
		}
	}

	channels := edfHeaderToChannels(hdr)
	if err := writer.WriteChannelDirectory(channels); err != nil {
		return abortWrite(fmt.Errorf("write channel directory: %w", err))
	}

	durRec := hdr.DataRecordDurSec
	if durRec <= 0 {
		durRec = 1.0
	}
	maxWindowSec := float64(windowDurationMs) / 1000.0
	maxRecordsPerBlock := int(math.Ceil(maxWindowSec / durRec))
	if imp.autoWindowDuration {
		maxRecordsPerBlock = int(math.Floor(maxWindowSec / durRec))
	}
	if maxRecordsPerBlock < 1 {
		maxRecordsPerBlock = 1
	}

	bdf := edflib.IsBDF(hdr.FileType)
	// Each channel owns one reusable PCM buffer. Cap the initial allocation for
	// unusually long configured windows. Larger windows can grow as records arrive.
	initialRecords := min(maxRecordsPerBlock, endRecord-fromRecord)
	initialRecords = min(initialRecords, max(1, (4<<20)/len(reader.data)))
	chunks := make([]domain.ColumnChunk, hdr.NumSignals)
	for i, sig := range hdr.Signals {
		chunk := &chunks[i]
		chunk.ChannelID = uint16(i)
		chunk.DataType = channels[i].DataType
		chunk.StartIndex = uint64(fromRecord) * uint64(sig.SamplesPerRecord)
		if bdf {
			chunk.Samples24 = make([]int32, 0, initialRecords*sig.SamplesPerRecord)
		} else {
			chunk.Samples = make([]int16, 0, initialRecords*sig.SamplesPerRecord)
		}
	}
	blockRecordStart := fromRecord

	makeResult := func(lastRec int, completed bool) *ImportResult {
		fullEndIndex := uint64(0)
		partStartIndex := uint64(0)
		partEndIndex := uint64(0)
		if hdr.NumSignals > 0 {
			spr := hdr.Signals[0].SamplesPerRecord
			fullEndIndex = uint64(numRecords * spr)
			partStartIndex = uint64(fromRecord * spr)
			partEndIndex = uint64(lastRec * spr)
		}
		var events []domain.Event
		if completed {
			events = edfAnnotationsToEvents(hdr.Annotations, hdr.StartTime)
		}
		patientID := hdr.PatientCode
		if patientID == "" {
			patientID = hdr.Patient
		}
		return &ImportResult{
			StudyID:             studyID,
			PatientID:           patientID,
			NumChannels:         hdr.NumSignals,
			NumSamples:          int64(fullEndIndex),
			NumBlocks:           writer.BlockCount(),
			Duration:            time.Duration(float64(lastRec-fromRecord)*durRec) * time.Second,
			SSTablePath:         outputPath,
			Channels:            channels,
			Events:              events,
			StartIndex:          partStartIndex,
			EndIndex:            partEndIndex,
			StartTime:           hdr.StartTime,
			DataRecordDurSec:    durRec,
			SourceFileFormat:    edf.FileTypeName(hdr.FileType),
			SourceFormatWarning: extensionMismatchMessage(filePath, hdr.FileType),
			Completed:           completed,
			LastRecord:          lastRec,
			WindowDurationMs:    windowDurationMs,
		}
	}

	flushPendingBlock := func(upToRecord int) error {
		if upToRecord == blockRecordStart {
			return nil
		}
		windowStartOffsetUS := int64(math.Round(float64(blockRecordStart) * durRec * 1_000_000))
		if err := writer.WriteBlock(windowStartOffsetUS, chunks); err != nil {
			return fmt.Errorf("write block: %w", err)
		}
		// WriteBlock waits for all encoders and retains only encoded bytes and
		// index information. It is safe to reuse the borrowed samples now.
		for i := range chunks {
			chunk := &chunks[i]
			chunk.StartIndex = uint64(upToRecord) * uint64(hdr.Signals[i].SamplesPerRecord)
			chunk.Samples = chunk.Samples[:0]
			chunk.Samples24 = chunk.Samples24[:0]
		}
		blockRecordStart = upToRecord
		return nil
	}

	failPartial := func(rec int, cause error) (*ImportResult, error) {
		if err := flushPendingBlock(rec); err != nil {
			return abortWrite(errors.Join(cause, err))
		}
		if blockRecordStart <= fromRecord {
			return abortWrite(cause)
		}
		if err := writer.Close(); err != nil {
			return nil, errors.Join(cause, err, os.Remove(outputPath))
		}
		return makeResult(blockRecordStart, false), cause
	}

	for rec := fromRecord; rec < endRecord; rec++ {
		if err := ctx.Err(); err != nil {
			return failPartial(rec, err)
		}
		if err := reader.read(rec); err != nil {
			return failPartial(rec, fmt.Errorf("read record %d: %w", rec, err))
		}
		if sourceHash != nil {
			// Include annotation bytes once, excluding all training reads.
			sourceHash.Write(reader.data)
		}
		for sig, sh := range hdr.Signals {
			chunk := &chunks[sig]
			if bdf {
				chunk.Samples24 = reader.append24(chunk.Samples24, sig, sh.SamplesPerRecord)
			} else {
				chunk.Samples = reader.append16(chunk.Samples, sig, sh.SamplesPerRecord)
			}
		}

		if rec+1-blockRecordStart >= maxRecordsPerBlock || rec+1 == endRecord {
			if err := flushPendingBlock(rec + 1); err != nil {
				return abortWrite(err)
			}
		}
	}

	if err := writer.Close(); err != nil {
		return nil, errors.Join(fmt.Errorf("close writer: %w", err), os.Remove(outputPath))
	}

	completed := endRecord >= numRecords
	result := makeResult(endRecord, completed)
	if sourceHash != nil && completed && fromRecord == 0 && reader.completeSource(endRecord) {
		result.SourceSHA256 = hex.EncodeToString(sourceHash.Sum(nil))
	}
	return result, nil
}
