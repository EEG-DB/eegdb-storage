package domain

import (
	"time"
)

// StudyMetadata is the public catalog representation of a study. It excludes
// physical storage references, persisted event rows, and server-local paths.
type StudyMetadata struct {
	Modalities          []string  `json:"modalities,omitempty"`
	FirstSample         int64     `json:"first_sample,omitempty"`
	MeasurementTime     string    `json:"measurement_time,omitempty"`
	Geometry            *Geometry `json:"geometry,omitempty"`
	StudyID             string
	Name                string
	CreatedAt           time.Time
	Attributes          StudyAttrs
	StartIndex          uint64
	EndIndex            uint64
	NumSamples          int64
	SubjectID           string
	PatientID           string
	Channels            []ChannelDef
	DataRecordDurSec    float64
	RecordStartTime     time.Time
	IngestState         string
	SignalRevision      int64
	SourceFileFormat    string
	SourceFormatWarning string
	SourceFile          *SourceFileProvenance
}

// SourceFileProvenance contains safe source provenance without a local path.
type SourceFileProvenance struct {
	OriginalName    string
	SourceURI       string
	Format          string
	SHA256          string
	SizeBytes       int64
	ModifiedAt      time.Time
	ImportedAt      time.Time
	ImportedBy      string
	SoftwareVersion string
}

// StudyMetadataUpdate contains the user-managed fields that may be changed.
// Channels are intentionally absent because signal schemas are immutable.
type StudyMetadataUpdate struct {
	Name       *string     `json:"name,omitempty"`
	SubjectID  *string     `json:"subject_id,omitempty"`
	PatientID  *string     `json:"patient_id,omitempty"`
	Attributes *StudyAttrs `json:"attributes,omitempty"`
}

// Metadata returns a detached public catalog projection.
func (s *Study) Metadata() *StudyMetadata {
	if s == nil {
		return nil
	}
	metadata := &StudyMetadata{
		Modalities: append([]string(nil), s.Modalities...), FirstSample: s.FirstSample, MeasurementTime: s.MeasurementTime, Geometry: s.Geometry.clone(), StudyID: s.StudyID, Name: s.Name, CreatedAt: s.CreatedAt,
		Attributes: s.Attributes, StartIndex: s.StartIndex, EndIndex: s.EndIndex,
		NumSamples: s.NumSamples, SubjectID: s.SubjectID, PatientID: s.PatientID,
		Channels:         cloneChannels(s.Channels),
		DataRecordDurSec: s.DataRecordDurSec, RecordStartTime: s.RecordStartTime,
		SourceFileFormat: s.SourceFileFormat, SourceFormatWarning: s.SourceFormatWarning,
		IngestState:    s.IngestState,
		SignalRevision: s.SignalRevision,
	}
	if s.SourceFile != nil {
		metadata.SourceFile = &SourceFileProvenance{
			OriginalName: s.SourceFile.OriginalName, SourceURI: s.SourceFile.SourceURI,
			Format: s.SourceFile.Format, SHA256: s.SourceFile.SHA256, SizeBytes: s.SourceFile.SizeBytes,
			ModifiedAt: s.SourceFile.ModifiedAt, ImportedAt: s.SourceFile.ImportedAt,
			ImportedBy: s.SourceFile.ImportedBy, SoftwareVersion: s.SourceFile.SoftwareVersion,
		}
	}
	if s.Attributes.Custom != nil {
		metadata.Attributes.Custom = cloneStringMap(s.Attributes.Custom)
	}
	return metadata
}

func cloneStringMap(values map[string]string) map[string]string {
	cloned := make(map[string]string, len(values))
	for key, value := range values {
		cloned[key] = value
	}
	return cloned
}
