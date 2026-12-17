package ingest

import (
	"fmt"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
)

// IncompleteError reports a resumable import failure.
type IncompleteError struct {
	Study *domain.Study
	JobID string
	Cause error
}

func (e *IncompleteError) Error() string {
	return fmt.Sprintf("import incomplete (resume_job_id=%s): %v", e.JobID, e.Cause)
}

func (e *IncompleteError) Unwrap() error { return e.Cause }

func (e *IncompleteError) PartialStudy() *domain.Study { return e.Study }
func (e *IncompleteError) ResumeJobID() string         { return e.JobID }
