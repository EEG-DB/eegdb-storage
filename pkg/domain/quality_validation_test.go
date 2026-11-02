package domain

import "testing"

func TestValidateQualityAnnotation(t *testing.T) {
	valid := NormalizeQualityAnnotation(QualityAnnotation{
		StudyID: "study", StartIndex: 1, EndIndex: 2, Type: QualityTypeFlatline,
	})
	if err := ValidateQualityAnnotation(valid); err != nil {
		t.Fatalf("valid annotation: %v", err)
	}
	tests := []QualityAnnotation{
		{StudyID: "study", StartIndex: 1, EndIndex: 2, Type: "invalid", Severity: QualitySeverityBad, Source: QualitySourceManual, Confidence: 1},
		{StudyID: "study", StartIndex: 1, EndIndex: 2, Type: QualityTypeFlatline, Severity: "invalid", Source: QualitySourceManual, Confidence: 1},
		{StudyID: "study", StartIndex: 1, EndIndex: 2, Type: QualityTypeFlatline, Severity: QualitySeverityBad, Source: "invalid", Confidence: 1},
		{StudyID: "study", StartIndex: 2, EndIndex: 1, Type: QualityTypeFlatline, Severity: QualitySeverityBad, Source: QualitySourceManual, Confidence: 1},
		{StudyID: "study", StartIndex: 1, EndIndex: 2, Type: QualityTypeFlatline, Severity: QualitySeverityBad, Source: QualitySourceManual, Confidence: 2},
	}
	for i, annotation := range tests {
		if err := ValidateQualityAnnotation(annotation); err == nil {
			t.Fatalf("case %d: expected validation error", i)
		}
	}
}
