package ingest

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/eegdb/eegdb-storage/internal/domain"
	"github.com/eegdb/eegdb-storage/internal/logging"
	"github.com/eegdb/eegdb-storage/internal/sstable"
	"github.com/eegdb/go-edflib"
)

// ImportFromRecord continues an EDF import from the given data record index.
// Writes remaining records to a new L0 SSTable file.
func (imp *EDFImporter) ImportFromRecord(filePath, studyID string, attrs domain.StudyAttrs, fromRecord int, _ string) (*ImportResult, error) {
	return imp.ImportFromRecordContext(context.Background(), filePath, studyID, attrs, fromRecord, "")
}

func (imp *EDFImporter) ImportFromRecordContext(ctx context.Context, filePath, studyID string, attrs domain.StudyAttrs, fromRecord int, _ string) (*ImportResult, error) {
	return imp.importRecords(ctx, filePath, studyID, attrs, fromRecord, 0)
}

// ImportWithMaxRecords imports at most maxRecords data records (for checkpoint/resume).
func (imp *EDFImporter) ImportWithMaxRecords(filePath, studyID string, attrs domain.StudyAttrs, maxRecords int) (*ImportResult, error) {
	return imp.importRecords(context.Background(), filePath, studyID, attrs, 0, maxRecords)
}

func (imp *EDFImporter) importRecords(ctx context.Context, filePath, studyID string, attrs domain.StudyAttrs, fromRecord, maxRecords int) (*ImportResult, error) {
	defer logging.StartTimer(ingestLogger, "import_records", "file_path", filePath, "study_id", studyID, "from_record", fromRecord)()
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	reader, hdr, err := openDigitalRecords(ctx, filePath)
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
	if imp.autoWindowDuration {
		writer.EnableDynamicWindows()
	}
	if imp.sharedHuffman {
		// Four-second frames amortize SHF1's directory and warmup cost while
		// keeping bounded range decoding inside the existing storage window.
		if err := writer.EnableSharedHuffman(4); err != nil {
			writer.Close()
			return nil, fmt.Errorf("configure shared Huffman: %w", err)
		}
		models, modelErr := trainEDFSharedHuffmanModels(ctx, reader, hdr, fromRecord, endRecord, 32768)
		if modelErr != nil {
			writer.Close()
			return nil, fmt.Errorf("train shared Huffman models: %w", modelErr)
		}

		for channelID, model := range models {
			dataType := domain.DataTypeADC_RAW_INT16
			if edflib.IsBDF(hdr.FileType) {
				dataType = domain.DataTypeADC_RAW_INT24
			}
			if err := writer.SetSharedHuffmanModel(channelID, uint8(dataType), model); err != nil {
				writer.Close()
				return nil, fmt.Errorf("configure shared Huffman model: %w", err)
			}
		}
	}

	channels := edfHeaderToChannels(hdr)
	if err := writer.WriteChannelDirectory(channels); err != nil {
		writer.Close()
		return nil, fmt.Errorf("write channel directory: %w", err)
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
	blockBuffers16 := make([][]int16, hdr.NumSignals)
	blockBuffers24 := make([][]int32, hdr.NumSignals)
	blockRecordStart := fromRecord
	lastWrittenRecord := fromRecord

	makeResult := func(lastRec int, completed bool, w *sstable.Writer) *ImportResult {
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
		numBlocks := 0
		if w != nil {
			numBlocks = w.BlockCount()
		}
		return &ImportResult{
			StudyID:             studyID,
			PatientID:           patientID,
			NumChannels:         hdr.NumSignals,
			NumSamples:          int64(fullEndIndex),
			NumBlocks:           numBlocks,
			Duration:            time.Duration(float64(lastRec-fromRecord)*durRec) * time.Second,
			SSTablePath:         outputPath,
			Channels:            channels,
			Events:              events,
			StartIndex:          partStartIndex,
			EndIndex:            partEndIndex,
			StartTime:           hdr.StartTime,
			DataRecordDurSec:    durRec,
			SourceFileFormat:    FileTypeName(hdr.FileType),
			SourceFormatWarning: ExtensionMismatchMessage(filePath, hdr.FileType),
			Completed:           completed,
			LastRecord:          lastRec,
			WindowDurationMs:    windowDurationMs,
		}
	}

	flushPendingBlock := func(upToRecord int) error {
		var chunks []domain.ColumnChunk
		for sig := 0; sig < hdr.NumSignals; sig++ {
			startIndex := uint64(blockRecordStart * hdr.Signals[sig].SamplesPerRecord)
			if bdf {
				if len(blockBuffers24[sig]) == 0 {
					continue
				}
				chunks = append(chunks, domain.ColumnChunk{
					ChannelID:  uint16(sig),
					DataType:   domain.DataTypeADC_RAW_INT24,
					Samples24:  append([]int32(nil), blockBuffers24[sig]...),
					StartIndex: startIndex,
				})
				continue
			}
			if len(blockBuffers16[sig]) == 0 {
				continue
			}
			chunks = append(chunks, domain.ColumnChunk{
				ChannelID:  uint16(sig),
				DataType:   domain.DataTypeADC_RAW_INT16,
				Samples:    append([]int16(nil), blockBuffers16[sig]...),
				StartIndex: startIndex,
			})
		}
		if len(chunks) == 0 {
			return nil
		}
		windowStartOffsetUS := int64(math.Round(float64(blockRecordStart) * durRec * 1_000_000))
		if err := writer.WriteBlock(windowStartOffsetUS, chunks); err != nil {
			return err
		}
		lastWrittenRecord = upToRecord
		for sig := 0; sig < hdr.NumSignals; sig++ {
			blockBuffers16[sig] = blockBuffers16[sig][:0]
			blockBuffers24[sig] = blockBuffers24[sig][:0]
		}
		blockRecordStart = upToRecord
		return nil
	}

	failPartial := func(rec int, cause error) (*ImportResult, error) {
		_ = flushPendingBlock(rec)
		_ = writer.Close()
		if lastWrittenRecord <= fromRecord {
			return nil, cause
		}
		return makeResult(lastWrittenRecord, false, writer), cause
	}

	for rec := fromRecord; rec < endRecord; rec++ {
		if err := ctx.Err(); err != nil {
			return failPartial(rec, err)
		}
		if err := reader.read(rec); err != nil {
			return failPartial(rec, fmt.Errorf("read record %d: %w", rec, err))
		}
		for sig, sh := range hdr.Signals {
			if bdf {
				blockBuffers24[sig] = reader.append24(blockBuffers24[sig], sig, sh.SamplesPerRecord)
			} else {
				blockBuffers16[sig] = reader.append16(blockBuffers16[sig], sig, sh.SamplesPerRecord)
			}
		}

		blockRecordCount := (rec - blockRecordStart) + 1
		isLastRecord := rec == endRecord-1
		if blockRecordCount < maxRecordsPerBlock && !isLastRecord {
			continue
		}

		var chunks []domain.ColumnChunk
		for sig := 0; sig < hdr.NumSignals; sig++ {
			startIndex := uint64(blockRecordStart * hdr.Signals[sig].SamplesPerRecord)
			if bdf {
				if len(blockBuffers24[sig]) == 0 {
					continue
				}
				chunks = append(chunks, domain.ColumnChunk{
					ChannelID:  uint16(sig),
					DataType:   domain.DataTypeADC_RAW_INT24,
					Samples24:  append([]int32(nil), blockBuffers24[sig]...),
					StartIndex: startIndex,
				})
				continue
			}
			if len(blockBuffers16[sig]) == 0 {
				continue
			}
			chunks = append(chunks, domain.ColumnChunk{
				ChannelID:  uint16(sig),
				DataType:   domain.DataTypeADC_RAW_INT16,
				Samples:    append([]int16(nil), blockBuffers16[sig]...),
				StartIndex: startIndex,
			})
		}
		if len(chunks) > 0 {
			windowStartOffsetUS := int64(math.Round(float64(blockRecordStart) * durRec * 1_000_000))
			if err := writer.WriteBlock(windowStartOffsetUS, chunks); err != nil {
				return failPartial(rec, fmt.Errorf("write block: %w", err))
			}
			lastWrittenRecord = rec + 1
		}
		for sig := 0; sig < hdr.NumSignals; sig++ {
			blockBuffers16[sig] = blockBuffers16[sig][:0]
			blockBuffers24[sig] = blockBuffers24[sig][:0]
		}
		blockRecordStart = rec + 1
	}

	if err := writer.Close(); err != nil {
		if lastWrittenRecord > fromRecord {
			return makeResult(lastWrittenRecord, false, writer), fmt.Errorf("close writer: %w", err)
		}
		return nil, fmt.Errorf("close writer: %w", err)
	}

	completed := endRecord >= numRecords
	return makeResult(endRecord, completed, writer), nil
}
