package ingest

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/EEG-DB/eegdb-storage/internal/storage"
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

// ExportProgress describes the current export stage. Total is zero when the
// stage has no known total (for example while spooling SSTable windows).
type ExportProgress struct {
	Stage     string `json:"stage"`
	Completed uint64 `json:"completed"`
	Total     uint64 `json:"total"`
}

type exportProgressKey struct{}

// WithExportProgress attaches a progress callback to an export context.
func WithExportProgress(ctx context.Context, callback func(ExportProgress)) context.Context {
	return context.WithValue(ctx, exportProgressKey{}, callback)
}

func reportExportProgress(ctx context.Context, progress ExportProgress) {
	if callback, ok := ctx.Value(exportProgressKey{}).(func(ExportProgress)); ok && callback != nil {
		callback(progress)
	}
}

// Export writes a study to disk using the format detected at import (go-edflib FileType), not the filename.
func (exp *EDFExporter) Export(study *storage.StudyRecord, outputPath string) (*ExportResult, error) {
	return exp.ExportContext(context.Background(), study, outputPath)
}

// ExportContext streams sample windows from SSTables and checks cancellation between windows.
func (exp *EDFExporter) ExportContext(ctx context.Context, study *storage.StudyRecord, outputPath string) (*ExportResult, error) {
	reportExportProgress(ctx, ExportProgress{Stage: "preparing"})
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if outputPath == "" {
		return nil, fmt.Errorf("output path is required")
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
	temp, err := os.CreateTemp(filepath.Dir(outputPath), "."+filepath.Base(outputPath)+".tmp-*")
	if err != nil {
		return nil, fmt.Errorf("create temporary export file: %w", err)
	}
	tempPath := temp.Name()
	if err := temp.Close(); err != nil {
		_ = os.Remove(tempPath)
		return nil, fmt.Errorf("close temporary export file: %w", err)
	}
	if err := os.Remove(tempPath); err != nil {
		return nil, fmt.Errorf("prepare temporary export path: %w", err)
	}
	defer os.Remove(tempPath)
	var result *ExportResult
	if edflib.IsBDF(source) {
		result, err = exp.exportStreaming(ctx, study, tempPath, WriterFileType(source), true)
	} else {
		result, err = exp.exportStreaming(ctx, study, tempPath, WriterFileType(source), false)
	}
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := os.Rename(tempPath, outputPath); err != nil {
		return nil, fmt.Errorf("publish EDF/BDF export: %w", err)
	}
	result.OutputPath = outputPath
	reportExportProgress(ctx, ExportProgress{Stage: "completed", Completed: uint64(result.NumRecords), Total: uint64(result.NumRecords)})
	return result, nil
}
