package domain

import "fmt"

// NormalizeQualityAnnotation applies defaults shared by every annotation
// producer before persistence.
func NormalizeQualityAnnotation(annotation QualityAnnotation) QualityAnnotation {
	if annotation.Severity == "" {
		annotation.Severity = QualitySeverityWarning
	}
	if annotation.Source == "" {
		annotation.Source = QualitySourceManual
	}
	if annotation.Confidence == 0 {
		annotation.Confidence = 1
	}
	return annotation
}

func ValidateQualityAnnotation(annotation QualityAnnotation) error {
	if annotation.StudyID == "" {
		return fmt.Errorf("study_id is required")
	}
	if !IsQualityType(annotation.Type) {
		return fmt.Errorf("unsupported quality type %q", annotation.Type)
	}
	if !IsQualitySeverity(annotation.Severity) {
		return fmt.Errorf("unsupported quality severity %q", annotation.Severity)
	}
	if !IsQualitySource(annotation.Source) {
		return fmt.Errorf("unsupported quality source %q", annotation.Source)
	}
	if annotation.Confidence < 0 || annotation.Confidence > 1 {
		return fmt.Errorf("quality confidence must be between 0 and 1")
	}
	hasIndexRange := annotation.StartIndex != 0 || annotation.EndIndex != 0
	hasTimeRange := annotation.StartTimeUS != 0 || annotation.EndTimeUS != 0
	if !hasIndexRange && !hasTimeRange {
		return fmt.Errorf("quality annotation requires an index or time range")
	}
	if hasIndexRange && annotation.EndIndex <= annotation.StartIndex {
		return fmt.Errorf("quality end_index must be greater than start_index")
	}
	if hasTimeRange && annotation.EndTimeUS <= annotation.StartTimeUS {
		return fmt.Errorf("quality end_time_us must be greater than start_time_us")
	}
	return nil
}

func ValidateQualityFilter(filter QueryQualityFilter) error {
	if filter.StudyID == "" {
		return fmt.Errorf("study_id is required")
	}
	if filter.Type != "" && !IsQualityType(filter.Type) {
		return fmt.Errorf("unsupported quality type %q", filter.Type)
	}
	if filter.Severity != "" && !IsQualitySeverity(filter.Severity) {
		return fmt.Errorf("unsupported quality severity %q", filter.Severity)
	}
	if filter.Source != "" && !IsQualitySource(filter.Source) {
		return fmt.Errorf("unsupported quality source %q", filter.Source)
	}
	if filter.StartIndex != nil && filter.EndIndex != nil && *filter.EndIndex <= *filter.StartIndex {
		return fmt.Errorf("quality end_index must be greater than start_index")
	}
	if filter.StartTimeUS != nil && filter.EndTimeUS != nil && *filter.EndTimeUS <= *filter.StartTimeUS {
		return fmt.Errorf("quality end_time_us must be greater than start_time_us")
	}
	return nil
}

func IsQualityType(value string) bool {
	switch value {
	case QualityTypeBadChannel, QualityTypeFlatline, QualityTypeSaturation,
		QualityTypeDropout, QualityTypeHighAmplitude, QualityTypeSpike,
		QualityTypeLineNoise, QualityTypeHighFreqNoise, QualityTypeLowCorrelation,
		QualityTypeMotionArtifact, QualityTypeEyeBlink, QualityTypeUnknownArtifact:
		return true
	default:
		return false
	}
}

func IsQualitySeverity(value string) bool {
	switch value {
	case QualitySeverityInfo, QualitySeverityWarning, QualitySeverityBad, QualitySeverityUnusable:
		return true
	default:
		return false
	}
}

func IsQualitySource(value string) bool {
	switch value {
	case QualitySourceAuto, QualitySourceManual, QualitySourceImported:
		return true
	default:
		return false
	}
}
