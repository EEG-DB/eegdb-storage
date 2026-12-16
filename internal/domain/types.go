package domain

import (
	"fmt"
	"strings"
	"time"
)

// ChannelDef defines a single channel (256 bytes, EDF-compatible)
type ChannelDef struct {
	Label            string  `json:"label"`                        // 16 bytes
	Type             string  `json:"type"`                         // 16 bytes
	Unit             string  `json:"unit"`                         // 8 bytes
	ChannelID        uint16  `json:"channel_id"`                   // 2 bytes
	DataType         uint8   `json:"data_type"`                    // 1 byte
	Reserved1        uint8   `json:"-"`                            // 1 byte
	Reserved2        uint16  `json:"-"`                            // 2 bytes
	SampleRate       float64 `json:"sample_rate"`                  // Hz
	SamplesPerRecord int     `json:"samples_per_record,omitempty"` // EDF samples per data record
	PhysicalMin      float64 `json:"physical_min"`                 // 8 bytes
	PhysicalMax      float64 `json:"physical_max"`                 // 8 bytes
	DigitalMin       int32   `json:"digital_min"`                  // 4 bytes
	DigitalMax       int32   `json:"digital_max"`                  // 4 bytes
	ScaleFactor      float64 `json:"scale_factor"`                 // 8 bytes
	Offset           float64 `json:"offset"`                       // 8 bytes
	Transducer       string  `json:"transducer"`                   // 80 bytes
	Prefilter        string  `json:"prefilter"`                    // 80 bytes
}

// IndexRange represents a sample index interval
type IndexRange struct {
	Start uint64 `json:"start"`
	End   uint64 `json:"end"`
}

// SampleCount calculates expected samples for a channel
type SampleCount struct {
	ChannelID  uint16
	NumSamples int
}

// ColumnChunk represents uncompressed data for a channel in a block.
// Set the slice field that matches DataType.
type ColumnChunk struct {
	ChannelID  uint16
	DataType   uint8
	StartIndex uint64 // Starting sample index for this chunk (first sample's index)

	Samples   []int16   // DataTypeADC_RAW_INT16
	Samples24 []int32   // DataTypeADC_RAW_INT24 (24-bit values, sign-extended in int32)
	Float32   []float32 // DataTypeFLOAT32
	Float64   []float64 // DataTypeFLOAT64
	Int64     []int64   // DataTypeINT64
	Events    []Event   // DataTypeEVENT
}

// ColumnChunkCount returns the number of elements in the chunk for index accounting.
func ColumnChunkCount(chunk ColumnChunk) int {
	switch chunk.DataType {
	case DataTypeADC_RAW_INT16:
		return len(chunk.Samples)
	case DataTypeADC_RAW_INT24:
		return len(chunk.Samples24)
	case DataTypeFLOAT32:
		return len(chunk.Float32)
	case DataTypeFLOAT64:
		return len(chunk.Float64)
	case DataTypeINT64:
		return len(chunk.Int64)
	case DataTypeEVENT:
		return len(chunk.Events)
	default:
		return 0
	}
}

const (
	EventTypeStimulus = "stimulus"
	EventTypeResponse = "response"
	EventTypeArtifact = "artifact"
	EventTypeMarker   = "marker"
)

// Event represents a study event or annotation.
type Event struct {
	EventID     string            `json:"event_id,omitempty"`
	Type        string            `json:"type"`
	Onset       int64             `json:"onset_us"`              // us since epoch
	Duration    int64             `json:"duration_us,omitempty"` // us, 0 = instantaneous
	ChannelID   uint16            `json:"channel_id"`            // 0xFFFF = global
	Code        string            `json:"code"`
	Description string            `json:"description,omitempty"`
	TrialID     string            `json:"trial_id,omitempty"`
	Source      string            `json:"source,omitempty"`
	Confidence  float64           `json:"confidence,omitempty"`
	Attributes  map[string]string `json:"attributes,omitempty"`
}

// EndUS returns the exclusive end time for the event interval.
func (e Event) EndUS() int64 {
	if e.Duration <= 0 {
		return e.Onset
	}
	return e.Onset + e.Duration
}

// Normalize canonicalizes textual event fields before validation and storage.
func (e Event) Normalize() Event {
	e.Type = strings.ToLower(strings.TrimSpace(e.Type))
	e.Code = strings.TrimSpace(e.Code)
	e.Source = strings.TrimSpace(e.Source)
	e.TrialID = strings.TrimSpace(e.TrialID)
	return e
}

// Validate checks the standard EEGDB event schema.
func (e Event) Validate() error {
	e = e.Normalize()
	switch e.Type {
	case EventTypeStimulus, EventTypeResponse, EventTypeArtifact, EventTypeMarker:
	default:
		return fmt.Errorf("invalid event type %q", e.Type)
	}
	if e.Code == "" {
		return fmt.Errorf("event code is required")
	}
	if e.Duration < 0 {
		return fmt.Errorf("event duration_us must be >= 0")
	}
	if e.Confidence < 0 || e.Confidence > 1 {
		return fmt.Errorf("event confidence must be between 0 and 1")
	}
	if e.Type == EventTypeArtifact && e.Duration == 0 {
		return fmt.Errorf("artifact event duration_us is required")
	}
	return nil
}

// ValidateEvents validates and normalizes a batch.
func ValidateEvents(events []Event) ([]Event, error) {
	out := make([]Event, len(events))
	for i, e := range events {
		e = e.Normalize()
		if err := e.Validate(); err != nil {
			return nil, fmt.Errorf("event[%d]: %w", i, err)
		}
		out[i] = e
	}
	return out, nil
}

// StudyAttrs holds searchable attributes
type StudyAttrs struct {
	Lab                   string            `json:"lab,omitempty"`
	PrincipalInvestigator string            `json:"pi,omitempty"`
	DeviceType            string            `json:"device_type,omitempty"`
	DeviceSerial          string            `json:"device_serial,omitempty"`
	SamplingRate          string            `json:"sampling_rate,omitempty"`
	Paradigm              string            `json:"paradigm,omitempty"`
	Population            string            `json:"population,omitempty"`
	Condition             string            `json:"condition,omitempty"`
	Session               string            `json:"session,omitempty"`
	EthicsApproval        string            `json:"ethics_approval,omitempty"`
	Custom                map[string]string `json:"custom,omitempty"`
}

// ToMap flattens StudyAttrs to a single map
func (sa StudyAttrs) ToMap() map[string]string {
	m := make(map[string]string)
	if sa.Lab != "" {
		m["lab"] = sa.Lab
	}
	if sa.PrincipalInvestigator != "" {
		m["pi"] = sa.PrincipalInvestigator
	}
	if sa.DeviceType != "" {
		m["device_type"] = sa.DeviceType
	}
	if sa.DeviceSerial != "" {
		m["device_serial"] = sa.DeviceSerial
	}
	if sa.SamplingRate != "" {
		m["sampling_rate"] = sa.SamplingRate
	}
	if sa.Paradigm != "" {
		m["paradigm"] = sa.Paradigm
	}
	if sa.Population != "" {
		m["population"] = sa.Population
	}
	if sa.Condition != "" {
		m["condition"] = sa.Condition
	}
	if sa.Session != "" {
		m["session"] = sa.Session
	}
	if sa.EthicsApproval != "" {
		m["ethics_approval"] = sa.EthicsApproval
	}
	for k, v := range sa.Custom {
		m[k] = v
	}
	return m
}

// SSTableRef references a physical SSTable file
type SSTableRef struct {
	FilePath   string     `json:"file_path"`
	ShardID    string     `json:"shard_id"`
	IndexRange IndexRange `json:"index_range"`
	NumBlocks  int        `json:"num_blocks"`
	DataSize   int64      `json:"data_size"`
	Level      int        `json:"level"`                // 0=L0 flush, 1=L1 compact, ...
	RemoteKey  string     `json:"remote_key,omitempty"` // cold tier object key (S3/local cold dir)
	// MaxWriteSequence is the highest logical WAL write sequence represented by
	// this file. Compaction carries the maximum of its inputs forward; it must
	// never be replaced with the output file's wall-clock creation time.
	MaxWriteSequence uint64    `json:"max_write_sequence,omitempty"`
	CreatedAt        time.Time `json:"created_at,omitempty"`
	Tombstone        bool      `json:"tombstone,omitempty"`
}

// SSTableRefLess orders immutable generations from oldest to newest.
func SSTableRefLess(a, b SSTableRef) bool {
	if a.MaxWriteSequence != b.MaxWriteSequence {
		return a.MaxWriteSequence < b.MaxWriteSequence
	}
	if !a.CreatedAt.Equal(b.CreatedAt) {
		return a.CreatedAt.Before(b.CreatedAt)
	}
	if a.IndexRange.Start != b.IndexRange.Start {
		return a.IndexRange.Start < b.IndexRange.Start
	}
	return a.FilePath < b.FilePath
}

// SampleSpan is a contiguous run of samples whose first value is located at
// StartIndex. Multiple spans preserve gaps without allocating placeholder
// samples for missing indices.
type SampleSpan[T any] struct {
	StartIndex uint64 `json:"start_index"`
	Values     []T    `json:"values"`
}

// SourceFileMetadata records provenance for an imported source file.
type SourceFileMetadata struct {
	OriginalName    string    `json:"original_name,omitempty"`
	SourceURI       string    `json:"source_uri,omitempty"`
	Format          string    `json:"format,omitempty"`
	SHA256          string    `json:"sha256,omitempty"`
	SizeBytes       int64     `json:"size_bytes,omitempty"`
	ModifiedAt      time.Time `json:"modified_at,omitempty"`
	ImportedAt      time.Time `json:"imported_at,omitempty"`
	ImportedBy      string    `json:"imported_by,omitempty"`
	SoftwareVersion string    `json:"software_version,omitempty"`
}

// QueryEventsFilter filters study events by time/channel/code.
type QueryEventsFilter struct {
	// Limit zero returns all matches. Offset counts rows after filtering.
	Limit      uint32
	Offset     uint64
	StartUS    int64
	EndUS      int64
	ChannelID  *uint16
	CodePrefix string
	Type       string
	TrialID    string
	Source     string
}

// EventSourceFromQuality identifies artifact events mirrored from quality scans.
const EventSourceFromQuality = "quality_detector"

// Trial groups all events that share a trial_id into an experiment trial view.
type Trial struct {
	TrialID        string            `json:"trial_id"`
	StartUS        int64             `json:"start_us"`
	EndUS          int64             `json:"end_us"`
	Stimulus       *Event            `json:"stimulus,omitempty"`
	Response       *Event            `json:"response,omitempty"`
	Markers        []Event           `json:"markers,omitempty"`
	Artifacts      []Event           `json:"artifacts,omitempty"`
	Events         []Event           `json:"events"`
	ReactionTimeUS *int64            `json:"reaction_time_us,omitempty"`
	Correct        *bool             `json:"correct,omitempty"`
	Condition      string            `json:"condition,omitempty"`
	Attributes     map[string]string `json:"attributes,omitempty"`
}

// QueryTrialsFilter filters computed trials.
type QueryTrialsFilter struct {
	TrialID      string
	StartUS      int64
	EndUS        int64
	StimulusCode string
	ResponseCode string
	Condition    string
	Correct      *bool
	HasArtifact  *bool
}

// Study represents a single EEG recording entity
type Study struct {
	AcquisitionMetadata *AcquisitionMetadata `json:"acquisition_metadata,omitempty"`
	StudyID             string               `json:"study_id"`
	Name                string               `json:"name"`
	CreatedAt           time.Time            `json:"created_at"`
	Attributes          StudyAttrs           `json:"attributes"`
	StartIndex          uint64               `json:"start_index"`
	EndIndex            uint64               `json:"end_index"`
	NumSamples          int64                `json:"num_samples"`
	SubjectID           string               `json:"subject_id"`
	PatientID           string               `json:"patient_id"`
	Channels            []ChannelDef         `json:"channels"`
	Events              []Event              `json:"events,omitempty"`
	DataRecordDurSec    float64              `json:"data_record_dur_sec,omitempty"`   // EDF data record duration (seconds)
	RecordStartTime     time.Time            `json:"record_start_time,omitempty"`     // EDF recording start (UTC)
	SourceFileFormat    string               `json:"source_file_format,omitempty"`    // edf|edfplus|bdf|bdfplus (from EDFlib, not extension)
	SourceFormatWarning string               `json:"source_format_warning,omitempty"` // set when extension mismatches content
	SourceFile          *SourceFileMetadata  `json:"source_file,omitempty"`
}
