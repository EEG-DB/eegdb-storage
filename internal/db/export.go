package db

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/EEG-DB/eegdb-storage/internal/ingest"
	"github.com/EEG-DB/eegdb-storage/internal/storage"
)

// ExportEDF flushes pending samples and writes a streaming EDF/BDF export.
func (db *Database) ExportEDF(ctx context.Context, studyID, outputPath string) (*ingest.ExportResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	studyLock := db.maintenance.compactionLock(studyID)
	studyLock.Lock()
	defer studyLock.Unlock()
	// Export uses a stable SSTable set and excludes writes for its duration.
	db.opMu.Lock()
	defer db.opMu.Unlock()
	db.sstableReadMu.RLock()
	defer db.sstableReadMu.RUnlock()
	if err := db.FlushMemTable(ctx, studyID); err != nil {
		return nil, fmt.Errorf("flush before export: %w", err)
	}
	study, err := db.GetStudyRecord(ctx, studyID)
	if err != nil {
		return nil, err
	}
	for i := range study.SSTableFiles {
		if study.SSTableFiles[i].Tombstone {
			continue
		}
		path, err := db.ensureSSTableLocal(ctx, study.SSTableFiles[i])
		if err != nil {
			return nil, fmt.Errorf("prepare SSTable for export: %w", err)
		}
		study.SSTableFiles[i].FilePath = path
	}
	if err := validateExportPath(outputPath, study); err != nil {
		return nil, err
	}
	return ingest.NewEDFExporter().ExportContext(ctx, study, outputPath)
}

func validateExportPath(outputPath string, study *storage.StudyRecord) error {
	target, err := filepath.Abs(outputPath)
	if err != nil {
		return fmt.Errorf("resolve export path: %w", err)
	}
	targetInfo, targetStatErr := os.Stat(target)
	paths := make([]string, 0, len(study.SSTableFiles)+1)
	if study.SourceStoredPath != "" {
		paths = append(paths, study.SourceStoredPath)
	}
	for _, ref := range study.SSTableFiles {
		if ref.FilePath != "" {
			paths = append(paths, ref.FilePath)
		}
	}
	for _, path := range paths {
		candidate, err := filepath.Abs(path)
		if err != nil {
			return fmt.Errorf("resolve source path %s: %w", path, err)
		}
		if candidate == target {
			return fmt.Errorf("export path would overwrite database source %s", path)
		}
		if targetStatErr == nil {
			if sourceInfo, err := os.Stat(candidate); err == nil && os.SameFile(targetInfo, sourceInfo) {
				return fmt.Errorf("export path refers to database source %s", path)
			}
		}
	}
	return nil
}
