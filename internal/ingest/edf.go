package ingest

import (
	"context"
	"strings"
	"time"

	eegcodec "github.com/eegdb/eegdb-codec/pkg/codec"
	"github.com/eegdb/eegdb-storage/internal/domain"
	"github.com/eegdb/eegdb-storage/internal/logging"
	"github.com/eegdb/go-edflib"
)

var ingestLogger = logging.L("ingest")

// EDFImporter imports EDF/BDF files into EEGDB via Teuniz EDFlib.
type EDFImporter struct {
	outputDir           string
	maxWindowDurationMs uint32 // nominal cap for one import storage window
	blockCodec          eegcodec.BlockCodec
	lossyCodec          eegcodec.LossyCodec
	lossyParams         eegcodec.LossyParams
	segmentDurationSec  float64
	autoWindowDuration  bool
	sharedHuffman       bool
}

// WithSharedHuffman enables shared-model PCM chunks. EDF imports pretrain and
// persist one bounded model per selected channel in the SSTable dictionary.
func (imp *EDFImporter) WithSharedHuffman(enabled bool) *EDFImporter {
	imp.sharedHuffman = enabled
	return imp
}

// WithAutoWindowDuration enables deterministic 10/30/60-second EDF window
// selection from the file header. When disabled, maxWindowDurationMs is used.
func (imp *EDFImporter) WithAutoWindowDuration(enabled bool) *EDFImporter {
	imp.autoWindowDuration = enabled
	return imp
}

func adaptiveImportWindowDurationMs(hdr edflib.Header) uint32 {
	durationSec := float64(hdr.DataRecords) * hdr.DataRecordDurSec
	if durationSec <= 10 || hdr.NumSignals <= 0 {
		return 10_000
	}
	maxRate := 0.0
	for _, signal := range hdr.Signals {
		if signal.SampleRate > maxRate {
			maxRate = signal.SampleRate
		}
	}
	switch {
	case hdr.NumSignals >= 32 && durationSec >= 60:
		return 60_000
	case hdr.NumSignals <= 8 && maxRate >= 500 && durationSec >= 30:
		return 30_000
	case durationSec >= 30:
		return 30_000
	default:
		return 10_000
	}
}

// NewEDFImporter creates a new EDF importer.
// maxWindowDurationMs is the nominal maximum import storage-window span.
func NewEDFImporter(outputDir string, maxWindowDurationMs uint32, blockCodec eegcodec.BlockCodec, lossyCodec eegcodec.LossyCodec, lossyParams eegcodec.LossyParams) *EDFImporter {
	if maxWindowDurationMs == 0 {
		maxWindowDurationMs = domain.DefaultImportWindowDurationMs
	}
	if !eegcodec.ValidBlockCodec(blockCodec) {
		blockCodec = eegcodec.BlockCodecBalanced
	}
	if lossyParams == (eegcodec.LossyParams{}) {
		lossyParams = eegcodec.DefaultLossyParams()
	}
	return &EDFImporter{
		outputDir:           outputDir,
		maxWindowDurationMs: maxWindowDurationMs,
		blockCodec:          blockCodec,
		lossyCodec:          lossyCodec,
		lossyParams:         lossyParams,
		segmentDurationSec:  domain.DefaultSegmentDurationSec,
	}
}

func (imp *EDFImporter) WithSegmentDuration(seconds float64) *EDFImporter {
	if seconds > 0 {
		imp.segmentDurationSec = seconds
	}
	return imp
}

// ImportResult contains the result of an import operation.
type ImportResult struct {
	StudyID             string
	NumChannels         int
	NumSamples          int64
	NumBlocks           int
	Duration            time.Duration
	SSTablePath         string
	Channels            []domain.ChannelDef
	Events              []domain.Event
	StartIndex          uint64
	EndIndex            uint64
	StartTime           time.Time
	DataRecordDurSec    float64
	SourceFileFormat    string
	SourceFormatWarning string
	PatientID           string
	Completed           bool
	LastRecord          int
	WindowDurationMs    uint32
}

// Import reads an EDF/BDF file and produces an SSTable + Study metadata.
func (imp *EDFImporter) Import(filePath string, studyID string, attrs domain.StudyAttrs) (*ImportResult, error) {
	return imp.ImportContext(context.Background(), filePath, studyID, attrs)
}

func (imp *EDFImporter) ImportContext(ctx context.Context, filePath string, studyID string, attrs domain.StudyAttrs) (*ImportResult, error) {
	return imp.importRecords(ctx, filePath, studyID, attrs, 0, 0)
}

// readRecordSamples reads one data record for a signal. BDF 24-bit samples are normalized to SSTable int16 storage.
func readRecordSamples(reader *edflib.Reader, hdr edflib.Header, sig int) ([]int16, error) {
	return reader.ReadRecordDigital(sig)
}

// readRecordSamplesInt24 reads one BDF data record as full-width digital int32 values.
func readRecordSamplesInt24(reader *edflib.Reader, hdr edflib.Header, sig int) ([]int32, error) {
	sh := hdr.Signals[sig]
	return reader.ReadDigital(sig, sh.SamplesPerRecord)
}

func edfHeaderToChannels(hdr edflib.Header) []domain.ChannelDef {
	channels := make([]domain.ChannelDef, hdr.NumSignals)
	for i, sig := range hdr.Signals {
		ch := domain.ChannelDef{
			Label:            strings.TrimSpace(sig.Label),
			Type:             "EEG",
			Unit:             strings.TrimSpace(sig.PhysicalDim),
			ChannelID:        uint16(i),
			DataType:         domain.DataTypeADC_RAW_INT16,
			SampleRate:       sig.SampleRate,
			SamplesPerRecord: sig.SamplesPerRecord,
			PhysicalMin:      sig.PhysicalMin,
			PhysicalMax:      sig.PhysicalMax,
			DigitalMin:       int32(sig.DigitalMin),
			DigitalMax:       int32(sig.DigitalMax),
			Transducer:       strings.TrimSpace(sig.Transducer),
			Prefilter:        strings.TrimSpace(sig.Prefilter),
		}
		digSpan := sig.DigitalMax - sig.DigitalMin
		ch.ScaleFactor = (sig.PhysicalMax - sig.PhysicalMin) / float64(digSpan)
		ch.Offset = sig.PhysicalMin - ch.ScaleFactor*float64(sig.DigitalMin)
		if edflib.IsBDF(hdr.FileType) {
			ch.DataType = domain.DataTypeADC_RAW_INT24
		}
		channels[i] = ch
	}
	return channels
}

func edfAnnotationsToEvents(annots []edflib.Annotation, start time.Time) []domain.Event {
	if len(annots) == 0 {
		return nil
	}
	startUs := start.UnixMicro()
	events := make([]domain.Event, 0, len(annots))
	for _, a := range annots {
		text := a.Text
		if text == "" {
			continue
		}
		events = append(events, domain.Event{
			Type:        domain.EventTypeMarker,
			Onset:       startUs + a.OnsetUs,
			Duration:    a.DurationUs,
			ChannelID:   0xFFFF,
			Code:        text,
			Description: text,
		})
	}
	return events
}
