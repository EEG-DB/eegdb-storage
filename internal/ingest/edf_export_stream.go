package ingest

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math"
	"os"
	"sort"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/sstable"
	"github.com/EEG-DB/eegdb-storage/internal/storage"
	"github.com/eegdb/go-edflib"
)

const maxSpoolOffset uint64 = 1<<63 - 1

type exportSpool struct {
	file     *os.File
	dataType uint8
	end      uint64
	spans    []domain.IndexRange
}

func (exp *EDFExporter) exportStreaming(ctx context.Context, study *storage.StudyRecord, outputPath string, fileType edflib.FileType, bdf bool) (_ *ExportResult, resultErr error) {
	if err := validateStudyForExport(study.Study); err != nil {
		return nil, err
	}
	duration := study.DataRecordDurSec
	recordDur10us := int(math.Round(duration * 100000))
	if recordDur10us < 1 || math.Abs(duration*100000-float64(recordDur10us)) > 1e-7 {
		return nil, fmt.Errorf("study: invalid data_record_dur_sec %.6g (requires whole 10-us ticks)", duration)
	}
	spools := make(map[uint16]*exportSpool, len(study.Channels))
	cleanup := func() {
		for _, spool := range spools {
			name := spool.file.Name()
			_ = spool.file.Close()
			_ = os.Remove(name)
		}
	}
	defer cleanup()
	for _, channel := range study.Channels {
		if !bdf && channel.DataType == domain.DataTypeADC_RAW_INT24 {
			return nil, fmt.Errorf("channel %d: int24 samples require BDF output", channel.ChannelID)
		}
		if bdf {
			if err := validateChannelDefForBDFExport(channel, duration); err != nil {
				return nil, err
			}
		} else if err := validateChannelDefForEDFExport(channel, duration); err != nil {
			return nil, err
		}
		if channel.DataType != domain.DataTypeADC_RAW_INT16 && channel.DataType != domain.DataTypeADC_RAW_INT24 {
			return nil, fmt.Errorf("channel %d: EDF export supports int16 and int24 samples, got data type %d", channel.ChannelID, channel.DataType)
		}
		file, err := os.CreateTemp("", "eegdb-edf-export-*.samples")
		if err != nil {
			return nil, fmt.Errorf("create sample spool: %w", err)
		}
		spools[channel.ChannelID] = &exportSpool{file: file, dataType: channel.DataType}
	}

	refs := append([]domain.SSTableRef(nil), study.SSTableFiles...)
	sort.SliceStable(refs, func(i, j int) bool { return domain.SSTableRefLess(refs[i], refs[j]) })
	var spooled uint64
	reportExportProgress(ctx, ExportProgress{Stage: "spooling"})
	for _, ref := range refs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if ref.Tombstone {
			continue
		}
		reader, err := sstable.NewReader(ref.FilePath)
		if err != nil {
			return nil, fmt.Errorf("open sstable %s: %w", ref.FilePath, err)
		}
		ranges := make(map[uint16]domain.IndexRange, len(spools))
		for id := range spools {
			ranges[id] = domain.IndexRange{End: ^uint64(0)}
		}
		readErr := reader.WalkChannels(ctx, ranges, func(chunk domain.ColumnChunk) error {
			spool := spools[chunk.ChannelID]
			if err := spool.writeChunk(chunk); err != nil {
				return fmt.Errorf("spool channel %d: %w", chunk.ChannelID, err)
			}
			count := uint64(domain.ColumnChunkCount(chunk))
			end := chunk.StartIndex + count
			spool.end = max(spool.end, end)
			spool.spans = append(spool.spans, domain.IndexRange{Start: chunk.StartIndex, End: end})
			spooled += count
			return nil
		})
		if readErr != nil {
			_ = reader.Close()
			return nil, fmt.Errorf("read %s: %w", ref.FilePath, readErr)
		}
		reportExportProgress(ctx, ExportProgress{Stage: "spooling", Completed: spooled})
		if err := reader.Close(); err != nil {
			return nil, fmt.Errorf("close sstable %s: %w", ref.FilePath, err)
		}
	}

	signals := make([]edflib.SignalHeader, len(study.Channels))
	numRecords := uint64(0)
	for i, channel := range study.Channels {
		spool := spools[channel.ChannelID]
		if spool.end == 0 {
			return nil, fmt.Errorf("channel %d (%s): no samples in SSTable", channel.ChannelID, channel.Label)
		}
		sort.Slice(spool.spans, func(i, j int) bool { return spool.spans[i].Start < spool.spans[j].Start })
		var cursor uint64
		for _, span := range spool.spans {
			if span.Start > cursor {
				return nil, fmt.Errorf("channel %d: gap [%d,%d) cannot be exported to continuous EDF/BDF", channel.ChannelID, cursor, span.Start)
			}
			cursor = max(cursor, span.End)
		}
		spr, err := samplesPerRecordForExport(channel, duration)
		if err != nil {
			return nil, err
		}
		channelRecords := spool.end / uint64(spr)
		if spool.end%uint64(spr) != 0 || i > 0 && channelRecords != numRecords {
			return nil, fmt.Errorf("channel %d: incomplete or unaligned EDF records", channel.ChannelID)
		}
		numRecords = channelRecords
		sampleRate := channel.SampleRate
		if sampleRate <= 0 {
			sampleRate = float64(spr) / duration
		}
		signals[i] = edflib.SignalHeader{
			Label: channel.Label, Transducer: channel.Transducer, PhysicalDim: channel.Unit,
			PhysicalMin: channel.PhysicalMin, PhysicalMax: channel.PhysicalMax,
			DigitalMin: int(channel.DigitalMin), DigitalMax: int(channel.DigitalMax),
			SamplesPerRecord: spr, SampleRate: sampleRate, Prefilter: channel.Prefilter,
		}
	}
	if numRecords == 0 || numRecords > uint64(int(^uint(0)>>1)) {
		return nil, fmt.Errorf("invalid EDF record count %d", numRecords)
	}
	if numRecords > uint64(1<<63-1)/uint64(signals[0].SamplesPerRecord) {
		return nil, fmt.Errorf("exported sample count exceeds int64 range")
	}
	reportExportProgress(ctx, ExportProgress{Stage: "writing", Total: numRecords})
	w, err := edflib.CreateWriter(outputPath, fileType, len(study.Channels))
	if err != nil {
		return nil, fmt.Errorf("create writer: %w", err)
	}
	closed := false
	defer func() {
		if !closed {
			if closeErr := w.Close(); resultErr == nil && closeErr != nil {
				resultErr = closeErr
			}
		}
	}()
	if err := w.SetDataRecordDuration(recordDur10us); err != nil {
		return nil, err
	}
	startTime := study.RecordStartTime.UTC()
	if err := w.SetStartTime(startTime); err != nil {
		return nil, err
	}
	if study.PatientID != "" {
		_ = w.SetPatientCode(study.PatientID)
	}
	_ = w.SetRecordingAdditional(study.StudyID)
	for i, signal := range signals {
		if err := w.ConfigureSignal(i, signal); err != nil {
			return nil, fmt.Errorf("configure signal %d: %w", i, err)
		}
	}

	for record := uint64(0); record < numRecords; record++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if bdf {
			for i, channel := range study.Channels {
				start := record * uint64(signals[i].SamplesPerRecord)
				digital, err := spools[channel.ChannelID].readBDFRecord(start, signals[i].SamplesPerRecord, channel, signals[i])
				if err != nil {
					return nil, fmt.Errorf("read BDF record %d channel %d: %w", record, i, err)
				}
				if err := checkRecordRange(channel, start, digital); err != nil {
					return nil, err
				}
				if err := w.WriteDigital(digital); err != nil {
					return nil, fmt.Errorf("write BDF data record %d signal %d: %w", record, i, err)
				}
			}
			reportExportProgress(ctx, ExportProgress{Stage: "writing", Completed: record + 1, Total: numRecords})
			continue
		}
		recordSamples := make([][]int16, len(study.Channels))
		for i, channel := range study.Channels {
			start := record * uint64(signals[i].SamplesPerRecord)
			recordSamples[i], err = spools[channel.ChannelID].readInt16Record(start, signals[i].SamplesPerRecord)
			if err != nil {
				return nil, fmt.Errorf("read EDF record %d channel %d: %w", record, i, err)
			}
			if err := checkRecordRange(channel, start, recordSamples[i]); err != nil {
				return nil, err
			}
		}
		if err := w.WriteRecord(recordSamples); err != nil {
			return nil, fmt.Errorf("write data record %d: %w", record, err)
		}
		reportExportProgress(ctx, ExportProgress{Stage: "writing", Completed: record + 1, Total: numRecords})
	}

	reportExportProgress(ctx, ExportProgress{Stage: "finalizing", Completed: numRecords, Total: numRecords})
	startUS := startTime.UnixMicro()
	for _, event := range study.Events {
		onsetUS := event.Onset - startUS
		if onsetUS < 0 {
			onsetUS = 0
		}
		description := event.Description
		if description == "" {
			description = event.Code
		}
		if description == "" {
			continue
		}
		if err := w.WriteAnnotation(onsetUS, event.Duration, description); err != nil {
			return nil, fmt.Errorf("write annotation: %w", err)
		}
	}
	if err := w.Close(); err != nil {
		closed = true
		return nil, fmt.Errorf("finalize file: %w", err)
	}
	closed = true
	return &ExportResult{
		OutputPath: outputPath, NumChannels: len(study.Channels), NumRecords: int(numRecords),
		NumSamples: int64(numRecords) * int64(signals[0].SamplesPerRecord), SourceFileFormat: FileTypeName(fileType),
	}, nil
}

func (s *exportSpool) writeChunk(chunk domain.ColumnChunk) error {
	if chunk.DataType != s.dataType {
		return fmt.Errorf("sample type mismatch: spool has %d, chunk has %d", s.dataType, chunk.DataType)
	}
	sampleSize := uint64(2)
	if s.dataType == domain.DataTypeADC_RAW_INT24 {
		sampleSize = 4
	}
	if chunk.StartIndex > maxSpoolOffset/sampleSize {
		return fmt.Errorf("sample offset exceeds file range")
	}
	var valueCount int
	switch s.dataType {
	case domain.DataTypeADC_RAW_INT16:
		valueCount = len(chunk.Samples)
	case domain.DataTypeADC_RAW_INT24:
		valueCount = len(chunk.Samples24)
	default:
		return fmt.Errorf("unsupported sample type %d", s.dataType)
	}
	if uint64(valueCount) > maxSpoolOffset/sampleSize-chunk.StartIndex {
		return fmt.Errorf("sample range exceeds file offset range")
	}
	data := make([]byte, valueCount*int(sampleSize))
	if s.dataType == domain.DataTypeADC_RAW_INT16 {
		for i, value := range chunk.Samples {
			binary.LittleEndian.PutUint16(data[i*2:], uint16(value))
		}
	} else {
		for i, value := range chunk.Samples24 {
			binary.LittleEndian.PutUint32(data[i*4:], uint32(value))
		}
	}
	if len(data) == 0 {
		return nil
	}
	n, err := s.file.WriteAt(data, int64(chunk.StartIndex*sampleSize))
	if err != nil {
		return err
	}
	if n != len(data) {
		return io.ErrShortWrite
	}
	return nil
}

func (s *exportSpool) readInt16Record(start uint64, count int) ([]int16, error) {
	if s.dataType != domain.DataTypeADC_RAW_INT16 {
		return nil, fmt.Errorf("expected int16 spool, got data type %d", s.dataType)
	}
	if start > maxSpoolOffset/2 {
		return nil, fmt.Errorf("record offset exceeds file range")
	}
	data := make([]byte, count*2)
	_, err := s.file.ReadAt(data, int64(start*2))
	if err != nil {
		return nil, err
	}
	values := make([]int16, count)
	for i := range values {
		values[i] = int16(binary.LittleEndian.Uint16(data[i*2:]))
	}
	return values, nil
}

func (s *exportSpool) readBDFRecord(start uint64, count int, channel domain.ChannelDef, signal edflib.SignalHeader) ([]int32, error) {
	if s.dataType == domain.DataTypeADC_RAW_INT24 {
		if start > maxSpoolOffset/4 {
			return nil, fmt.Errorf("record offset exceeds file range")
		}
		data := make([]byte, count*4)
		_, err := s.file.ReadAt(data, int64(start*4))
		if err != nil {
			return nil, err
		}
		values := make([]int32, count)
		for i := range values {
			values[i] = int32(binary.LittleEndian.Uint32(data[i*4:]))
		}
		return values, nil
	}
	values, err := s.readInt16Record(start, count)
	if err != nil {
		return nil, err
	}
	digital := make([]int32, count)
	for i, value := range values {
		digital[i] = int32(value)
		if signal.DigitalMin < math.MinInt16 || signal.DigitalMax > math.MaxInt16 {
			digital[i] = storageInt16ToBDFDigital(value, channel.PhysicalMin, channel.PhysicalMax, signal.DigitalMin, signal.DigitalMax)
		}
	}
	return digital, nil
}

// EDFlib silently clips samples outside the declared range. Validate the
// final overlay, so a corrected sample in a newer table can still export.
func checkRecordRange[T int16 | int32](ch domain.ChannelDef, start uint64, values []T) error {
	for i, v := range values {
		if int32(v) < ch.DigitalMin || int32(v) > ch.DigitalMax {
			return fmt.Errorf("channel %d index %d: digital sample %d outside declared range [%d,%d]", ch.ChannelID, start+uint64(i), v, ch.DigitalMin, ch.DigitalMax)
		}
	}
	return nil
}
