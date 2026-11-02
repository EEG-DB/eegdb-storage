package domain

import "time"

// QualityAnnotation marks a channel or study time range that should be treated
// carefully by analysis and training jobs. It never mutates the underlying EEG
// samples.
type QualityAnnotation struct {
	ID               int64                  `json:"id,omitempty"`
	StudyID          string                 `json:"study_id"`
	ChannelID        *uint16                `json:"channel_id,omitempty"`
	StartIndex       uint64                 `json:"start_index"`
	EndIndex         uint64                 `json:"end_index"`
	StartTimeUS      int64                  `json:"start_time_us,omitempty"`
	EndTimeUS        int64                  `json:"end_time_us,omitempty"`
	Type             string                 `json:"type"`
	Severity         string                 `json:"severity"`
	Confidence       float64                `json:"confidence"`
	Source           string                 `json:"source"`
	Algorithm        string                 `json:"algorithm,omitempty"`
	AlgorithmVersion string                 `json:"algorithm_version,omitempty"`
	Metrics          map[string]interface{} `json:"metrics,omitempty"`
	CreatedAt        time.Time              `json:"created_at,omitempty"`
	UpdatedAt        time.Time              `json:"updated_at,omitempty"`
	ReviewedBy       string                 `json:"reviewed_by,omitempty"`
	ReviewNote       string                 `json:"review_note,omitempty"`
}

// Quality annotation types.
const (
	QualityTypeBadChannel      = "bad_channel"
	QualityTypeFlatline        = "flatline"
	QualityTypeSaturation      = "saturation"
	QualityTypeDropout         = "dropout"
	QualityTypeHighAmplitude   = "high_amplitude"
	QualityTypeSpike           = "spike"
	QualityTypeLineNoise       = "line_noise"
	QualityTypeHighFreqNoise   = "high_frequency_noise"
	QualityTypeLowCorrelation  = "low_correlation"
	QualityTypeMotionArtifact  = "motion_artifact"
	QualityTypeEyeBlink        = "eye_blink"
	QualityTypeUnknownArtifact = "unknown_artifact"
)

// Quality annotation severities ordered from lowest to highest impact.
const (
	QualitySeverityInfo     = "info"
	QualitySeverityWarning  = "warning"
	QualitySeverityBad      = "bad"
	QualitySeverityUnusable = "unusable"
)

// Quality annotation sources.
const (
	QualitySourceAuto     = "auto"
	QualitySourceManual   = "manual"
	QualitySourceImported = "imported"
)

// QueryQualityFilter filters quality annotations by study, range, and metadata.
type QueryQualityFilter struct {
	StudyID     string  `json:"study_id"`
	ChannelID   *uint16 `json:"channel_id,omitempty"`
	StartIndex  *uint64 `json:"start_index,omitempty"`
	EndIndex    *uint64 `json:"end_index,omitempty"`
	StartTimeUS *int64  `json:"start_time_us,omitempty"`
	EndTimeUS   *int64  `json:"end_time_us,omitempty"`
	Type        string  `json:"type,omitempty"`
	Severity    string  `json:"severity,omitempty"`
	Source      string  `json:"source,omitempty"`
}

// QualitySummary is a precomputed rollup for a study or channel.
type QualitySummary struct {
	StudyID             string    `json:"study_id"`
	ChannelID           *uint16   `json:"channel_id,omitempty"`
	AnnotationCount     int       `json:"annotation_count"`
	BadCount            int       `json:"bad_count"`
	UnusableCount       int       `json:"unusable_count"`
	BadSampleCount      uint64    `json:"bad_sample_count"`
	UnusableSampleCount uint64    `json:"unusable_sample_count"`
	WorstSeverity       string    `json:"worst_severity,omitempty"`
	LastQualityScanAt   time.Time `json:"last_quality_scan_at,omitempty"`
	Algorithm           string    `json:"algorithm,omitempty"`
	AlgorithmVersion    string    `json:"algorithm_version,omitempty"`
	UpdatedAt           time.Time `json:"updated_at,omitempty"`
}

// QualityScore is a computed quality view for a study, channel, or range.
type QualityScore struct {
	StudyID              string             `json:"study_id"`
	ChannelID            *uint16            `json:"channel_id,omitempty"`
	StartIndex           uint64             `json:"start_index,omitempty"`
	EndIndex             uint64             `json:"end_index,omitempty"`
	Score                float64            `json:"score"`
	Grade                string             `json:"grade"`
	AnnotationCount      int                `json:"annotation_count"`
	BadSampleRatio       float64            `json:"bad_sample_ratio"`
	UnusableSampleRatio  float64            `json:"unusable_sample_ratio"`
	ArtifactOverlapRatio float64            `json:"artifact_overlap_ratio"`
	IssueBreakdown       map[string]float64 `json:"issue_breakdown,omitempty"`
	DominantIssues       []string           `json:"dominant_issues,omitempty"`
}

// QualityScanReport summarizes a detector run.
type QualityScanReport struct {
	StudyID          string              `json:"study_id"`
	Algorithm        string              `json:"algorithm"`
	AlgorithmVersion string              `json:"algorithm_version"`
	DetectorOptions  interface{}         `json:"detector_options,omitempty"`
	ScannedChannels  int                 `json:"scanned_channels"`
	Annotations      []QualityAnnotation `json:"annotations"`
	Summaries        []QualitySummary    `json:"summaries,omitempty"`
}
