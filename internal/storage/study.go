// Package storage defines database-internal records that connect domain study
// data to physical signal files.
package storage

import (
	"github.com/EEG-DB/eegdb-storage/internal/domain"
)

// StudyRecord combines a domain study with database-local storage state.
// Physical file paths never belong to the public domain representation.
type StudyRecord struct {
	*domain.Study
	SSTableFiles     []domain.SSTableRef
	SourceStoredPath string
}

func NewStudyRecord(study *domain.Study) *StudyRecord {
	return &StudyRecord{Study: study}
}

func (r *StudyRecord) Metadata() *domain.StudyMetadata {
	if r == nil || r.Study == nil {
		return nil
	}
	return r.Study.Metadata()
}
