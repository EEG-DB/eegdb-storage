package ingest

import (
	"fmt"
	"math"

	"github.com/eegdb/eegdb-storage/pkg/domain"
	"github.com/eegdb/eegdb-storage/pkg/sstable"
	"github.com/eegdb/eegdb-storage/pkg/storage"
	"github.com/eegdb/go-edflib"
)

// EDFExporter exports Study data to EDF/BDF via Teuniz EDFlib (format from SourceFileFormat).
type EDFExporter struct{}

// NewEDFExporter creates a new exporter.
func NewEDFExporter() *EDFExporter {
	return &EDFExporter{}
}

// ExportResult contains the result of an export operation.
type ExportResult struct {
	OutputPath       string
	NumChannels      int
	NumRecords       int
	NumSamples       int64
	SourceFileFormat string // format written (edfplus|bdfplus|...)
}

// Export writes a study to disk using the format detected at import (go-edflib FileType), not the filename.
func (exp *EDFExporter) Export(study *storage.StudyRecord, outputPath string) (*ExportResult, error) {
	if len(study.Channels) == 0 {
		return nil, fmt.Errorf("study has no channels")
	}
	if len(study.SSTableFiles) == 0 {
		return nil, fmt.Errorf("study has no SSTable files")
	}
	source, err := RequireSourceFileType(study.Study)
	if err != nil {
		return nil, err
	}
	if edflib.IsBDF(source) {
		return exp.exportWithWriter(study, outputPath, WriterFileType(source), true)
	}
	return exp.exportWithWriter(study, outputPath, WriterFileType(source), false)
}

func (exp *EDFExporter) exportWithWriter(study *storage.StudyRecord, outputPath string, fileType edflib.FileType, bdf bool) (*ExportResult, error) {
	if err := validateStudyForExport(study.Study); err != nil {
		return nil, err
	}

	channelSamples16, channelSamples24, err := loadStudySamples(study)
	if err != nil {
		return nil, err
	}

	durSec := study.DataRecordDurSec
	recordDur10us := int(math.Round(durSec * 100000))
	if recordDur10us < 1 {
		return nil, fmt.Errorf("study: invalid data_record_dur_sec %.6g (EDFlib duration units overflow)", durSec)
	}

	signals, numRecords, err := buildExportSignals(study, channelSamples16, channelSamples24, durSec, bdf)
	if err != nil {
		return nil, err
	}
	if numRecords == 0 {
		return nil, fmt.Errorf("no samples found for export")
	}

	w, err := edflib.CreateWriter(outputPath, fileType, len(study.Channels))
	if err != nil {
		return nil, fmt.Errorf("create writer: %w", err)
	}
	defer w.Close()

	if err := w.SetDataRecordDuration(recordDur10us); err != nil {
		return nil, fmt.Errorf("set data record duration: %w", err)
	}

	startTime := study.RecordStartTime.UTC()
	if err := w.SetStartTime(startTime); err != nil {
		return nil, fmt.Errorf("set start time: %w", err)
	}
	if study.PatientID != "" {
		_ = w.SetPatientCode(study.PatientID)
	}
	_ = w.SetRecordingAdditional(study.StudyID)

	for i, sig := range signals {
		if err := w.ConfigureSignal(i, sig); err != nil {
			return nil, fmt.Errorf("configure signal %d: %w", i, err)
		}
	}

	recStartUs := startTime.UnixMicro()
	for rec := 0; rec < numRecords; rec++ {
		if bdf {
			for i, ch := range study.Channels {
				spr := signals[i].SamplesPerRecord
				start := rec * spr
				end := start + spr
				raw16 := channelSamples16[ch.ChannelID]
				raw24 := channelSamples24[ch.ChannelID]
				dig := make([]int32, spr)
				for j := 0; j < spr; j++ {
					srcIdx := start + j
					if srcIdx < end {
						switch ch.DataType {
						case domain.DataTypeADC_RAW_INT24:
							if srcIdx < len(raw24) {
								dig[j] = raw24[srcIdx]
							}
						default:
							if srcIdx < len(raw16) {
								dig[j] = storageInt16ToBDFDigital(raw16[srcIdx], ch.PhysicalMin, ch.PhysicalMax, signals[i].DigitalMin, signals[i].DigitalMax)
							}
						}
					}
				}
				if err := w.WriteDigital(dig); err != nil {
					return nil, fmt.Errorf("write BDF data record %d signal %d: %w", rec, i, err)
				}
			}
			continue
		}
		record := make([][]int16, len(study.Channels))
		for i, ch := range study.Channels {
			spr := signals[i].SamplesPerRecord
			start := rec * spr
			end := start + spr
			samples := channelSamples16[ch.ChannelID]
			slice := make([]int16, spr)
			if start < len(samples) {
				if end > len(samples) {
					end = len(samples)
				}
				copy(slice, samples[start:end])
			}
			record[i] = slice
		}
		if err := w.WriteRecord(record); err != nil {
			return nil, fmt.Errorf("write data record %d: %w", rec, err)
		}
	}

	for _, evt := range study.Events {
		onsetUs := evt.Onset - recStartUs
		if onsetUs < 0 {
			onsetUs = 0
		}
		desc := evt.Description
		if desc == "" {
			desc = evt.Code
		}
		if desc == "" {
			continue
		}
		if err := w.WriteAnnotation(onsetUs, evt.Duration, desc); err != nil {
			return nil, fmt.Errorf("write annotation: %w", err)
		}
	}

	if err := w.Close(); err != nil {
		return nil, fmt.Errorf("finalize file: %w", err)
	}

	return &ExportResult{
		OutputPath:       outputPath,
		NumChannels:      len(study.Channels),
		NumRecords:       numRecords,
		NumSamples:       int64(numRecords * signals[0].SamplesPerRecord),
		SourceFileFormat: FileTypeName(fileType),
	}, nil
}

func buildExportSignals(study *storage.StudyRecord, channelSamples16 map[uint16][]int16, channelSamples24 map[uint16][]int32, durSec float64, bdf bool) ([]edflib.SignalHeader, int, error) {
	signals := make([]edflib.SignalHeader, len(study.Channels))
	numRecords := 0
	for i, ch := range study.Channels {
		if bdf {
			if err := validateChannelDefForBDFExport(ch, durSec); err != nil {
				return nil, 0, err
			}
		} else if err := validateChannelDefForEDFExport(ch, durSec); err != nil {
			return nil, 0, err
		}

		n := sampleCountForChannel(ch, channelSamples16, channelSamples24)
		if n == 0 {
			return nil, 0, fmt.Errorf("channel %d (%s): no samples in SSTable", ch.ChannelID, ch.Label)
		}

		spr, err := samplesPerRecordForExport(ch, durSec)
		if err != nil {
			return nil, 0, err
		}
		if recs := (n + spr - 1) / spr; recs > numRecords {
			numRecords = recs
		}

		sampleRate := ch.SampleRate
		if sampleRate <= 0 {
			sampleRate = float64(spr) / durSec
		}

		digMin, digMax := int(ch.DigitalMin), int(ch.DigitalMax)

		signals[i] = edflib.SignalHeader{
			Label:            ch.Label,
			Transducer:       ch.Transducer,
			PhysicalDim:      ch.Unit,
			PhysicalMin:      ch.PhysicalMin,
			PhysicalMax:      ch.PhysicalMax,
			DigitalMin:       digMin,
			DigitalMax:       digMax,
			SamplesPerRecord: spr,
			SampleRate:       sampleRate,
			Prefilter:        ch.Prefilter,
		}
	}
	return signals, numRecords, nil
}

func loadStudySamples(study *storage.StudyRecord) (map[uint16][]int16, map[uint16][]int32, error) {
	channelSamples16 := make(map[uint16][]int16)
	channelSamples24 := make(map[uint16][]int32)

	for _, ref := range study.SSTableFiles {
		reader, err := sstable.NewReader(ref.FilePath)
		if err != nil {
			return nil, nil, fmt.Errorf("open sstable %s: %w", ref.FilePath, err)
		}
		for _, ch := range study.Channels {
			switch ch.DataType {
			case domain.DataTypeADC_RAW_INT24:
				samples24, err := reader.ReadChannelInt24(ch.ChannelID)
				if err != nil {
					reader.Close()
					return nil, nil, fmt.Errorf("read int24 channel %d: %w", ch.ChannelID, err)
				}
				channelSamples24[ch.ChannelID] = append(channelSamples24[ch.ChannelID], samples24...)
			default:
				samples16, err := reader.ReadChannel(ch.ChannelID)
				if err != nil {
					reader.Close()
					return nil, nil, fmt.Errorf("read channel %d: %w", ch.ChannelID, err)
				}
				channelSamples16[ch.ChannelID] = append(channelSamples16[ch.ChannelID], samples16...)
			}
		}
		reader.Close()
	}

	for _, ch := range study.Channels {
		if sampleCountForChannel(ch, channelSamples16, channelSamples24) == 0 {
			return nil, nil, fmt.Errorf("channel %d (%s): no samples in SSTable", ch.ChannelID, ch.Label)
		}
	}
	return channelSamples16, channelSamples24, nil
}

func sampleCountForChannel(ch domain.ChannelDef, samples16 map[uint16][]int16, samples24 map[uint16][]int32) int {
	switch ch.DataType {
	case domain.DataTypeADC_RAW_INT24:
		return len(samples24[ch.ChannelID])
	default:
		return len(samples16[ch.ChannelID])
	}
}
