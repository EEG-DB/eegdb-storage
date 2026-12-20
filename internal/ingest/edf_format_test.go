package ingest

import (
	"testing"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/eegdb/go-edflib"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRequireSourceFileType_FromStudy(t *testing.T) {
	study := &domain.Study{SourceFileFormat: FormatBDFPlus}
	ft, err := RequireSourceFileType(study)
	require.NoError(t, err)
	assert.Equal(t, edflib.FileTypeBDFPlus, ft)
}

func TestUploadedSourceFormat(t *testing.T) {
	study := &domain.Study{SourceFile: &domain.SourceFileMetadata{OriginalName: "wrong.edf", Format: "bdf"}}
	ft, err := RequireSourceFileType(study)
	require.NoError(t, err)
	assert.Equal(t, edflib.FileTypeBDF, ft)
	study.SourceFileFormat = FormatEDFPlus
	ft, err = RequireSourceFileType(study)
	require.NoError(t, err)
	assert.Equal(t, edflib.FileTypeEDFPlus, ft)
	study.SourceFileFormat = ""
	study.SourceFile.Format = "fif"
	_, err = RequireSourceFileType(study)
	require.Error(t, err)
}

func TestRequireSourceFileType_Missing(t *testing.T) {
	_, err := RequireSourceFileType(&domain.Study{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "source_file_format")
}

func TestRequireSourceFileType_Invalid(t *testing.T) {
	_, err := RequireSourceFileType(&domain.Study{SourceFileFormat: "unknown"})
	require.Error(t, err)
}

func TestExportFileExtension(t *testing.T) {
	assert.Equal(t, ".bdf", ExportFileExtension(edflib.FileTypeBDFPlus))
	assert.Equal(t, ".edf", ExportFileExtension(edflib.FileTypeEDFPlus))
}
