package bench_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/idgen"
	"github.com/EEG-DB/eegdb-storage/internal/meta"
	"github.com/EEG-DB/eegdb-storage/internal/storage"
	"github.com/EEG-DB/eegdb-storage/test/bench/internal/ingest"
)

// directImport writes only to a fresh benchmark catalog. Close it before opening
// the database for verification. Neither open nor close is part of the timer.
type directImport struct {
	catalog  *meta.Store
	importer *ingest.EDFImporter
}

func newDirectImport(t testing.TB, dir string, mode codec.BlockCodec, window uint32, auto, shared bool) directImport {
	t.Helper()
	check(t, os.MkdirAll(dir, 0700))
	check(t, os.Mkdir(filepath.Join(dir, "sstables"), 0700))
	metaDir := filepath.Join(dir, "meta")
	check(t, os.Mkdir(metaDir, 0700))
	catalog, err := meta.NewStore(metaDir)
	check(t, err)
	importer := ingest.NewEDFImporter(filepath.Join(dir, "sstables"), window, mode, codec.LossyCodecNone, codec.DefaultLossyParams()).WithAutoWindowDuration(auto).WithSharedHuffman(shared)
	return directImport{catalog, importer}
}

func (d directImport) run(ctx context.Context, filePath string) (*domain.Study, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	studyID, err := idgen.GenerateStudyID()
	if err != nil {
		return nil, err
	}
	result, err := d.importer.ImportWithSHA256(ctx, filePath, studyID, domain.StudyAttrs{})
	if err != nil {
		if result != nil && result.SSTablePath != "" {
			err = errors.Join(err, os.Remove(result.SSTablePath))
		}
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, errors.Join(err, os.Remove(result.SSTablePath))
	}
	sourceMeta := sourceFileMetadata(filePath, result.SourceSHA256)
	sourceMeta.Format = result.SourceFileFormat
	info, err := os.Stat(result.SSTablePath)
	if err != nil {
		return nil, err
	}
	study := &storage.StudyRecord{Study: &domain.Study{
		StudyID: studyID, Name: studyID, PatientID: result.PatientID,
		CreatedAt: time.Now().UTC(), Attributes: domain.StudyAttrs{}, Channels: result.Channels,
		Events: result.Events, DataRecordDurSec: result.DataRecordDurSec,
		RecordStartTime: result.StartTime, SourceFileFormat: result.SourceFileFormat,
		SourceFormatWarning: result.SourceFormatWarning, SourceFile: sourceMeta,
		StartIndex: result.StartIndex, EndIndex: result.EndIndex, NumSamples: result.NumSamples,
	}, SSTableFiles: []domain.SSTableRef{{
		FilePath: result.SSTablePath, IndexRange: domain.IndexRange{Start: result.StartIndex, End: result.EndIndex},
		NumBlocks: result.NumBlocks, DataSize: info.Size(),
	}},
	}

	study.SourceStoredPath = filePath
	study.Channels, err = domain.NormalizeChannelDefinitions(study.Channels)
	if err == nil {
		err = d.catalog.CreateRecord(ctx, study)
	}
	if err != nil {
		return nil, errors.Join(err, os.Remove(result.SSTablePath))
	}
	return study.Study, nil
}

func sourceFileMetadata(path, sha string) *domain.SourceFileMetadata {
	source := &domain.SourceFileMetadata{OriginalName: filepath.Base(path), ImportedAt: time.Now().UTC(), SoftwareVersion: domain.EEGDBVersion, SHA256: sha}
	if info, err := os.Stat(path); err == nil {
		source.SizeBytes = info.Size()
		source.ModifiedAt = info.ModTime().UTC()
	}
	return source
}
