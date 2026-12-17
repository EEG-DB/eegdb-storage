package storage

import (
	"testing"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/stretchr/testify/assert"
)

func TestStudyRecordKeepsPhysicalStateOutsideDomainStudy(t *testing.T) {
	study := &domain.Study{StudyID: "study"}
	record := NewStudyRecord(study)
	record.SSTableFiles = []domain.SSTableRef{{FilePath: "/private/data.edb"}}
	record.SourceStoredPath = "/private/source.edf"

	assert.Equal(t, "study", record.Metadata().StudyID)
	assert.Equal(t, "/private/data.edb", record.SSTableFiles[0].FilePath)
	assert.Equal(t, "/private/source.edf", record.SourceStoredPath)
}
