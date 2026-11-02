package ingest

import (
	"context"
	"fmt"

	"github.com/eegdb/eegdb-storage/pkg/storage"
	"github.com/eegdb/go-edflib"
)

// EDFExporter exports Study data to EDF/BDF via Teuniz EDFlib (format from SourceFileFormat).
type EDFExporter struct{}

// NewEDFExporter creates a new exporter.
func NewEDFExporter() *EDFExporter {
	return &EDFExporter{}
}

// ExportResult contains the result of an export operation.
type ExportResult struct {
	OutputPath       string `json:"output_path"`
	NumChannels      int    `json:"num_channels"`
	NumRecords       int    `json:"num_records"`
	NumSamples       int64  `json:"num_samples"`
	SourceFileFormat string `json:"source_file_format"` // format written (edfplus|bdfplus|...)
}

// Export writes a study to disk using the format detected at import (go-edflib FileType), not the filename.
func (exp *EDFExporter) Export(study *storage.StudyRecord, outputPath string) (*ExportResult, error) {
	return exp.ExportContext(context.Background(), study, outputPath)
}

// ExportContext streams sample windows from SSTables and checks cancellation between windows.
func (exp *EDFExporter) ExportContext(ctx context.Context, study *storage.StudyRecord, outputPath string) (*ExportResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if study == nil || study.Study == nil {
		return nil, fmt.Errorf("study is required")
	}
	if len(study.Channels) == 0 {
		return nil, fmt.Errorf("study has no channels")
	}
	if len(study.SSTableFiles) == 0 {
		return nil, fmt.Errorf("study has no SSTable files")
	}
	source, err := RequireSourceFileType(study.Study)
	if err != nil {
		return nil, err
	}
	if edflib.IsBDF(source) {
		return exp.exportStreaming(ctx, study, outputPath, WriterFileType(source), true)
	}
	return exp.exportStreaming(ctx, study, outputPath, WriterFileType(source), false)
}
