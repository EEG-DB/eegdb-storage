// Package storage provides an embedded, transport-free API for EEGDB data.
//
// It opens the same local database directory and .edb format used by the
// EEGDB server, without starting a network listener.
package storage

import (
	"context"
	"errors"
	"sync"

	"github.com/eegdb/eegdb-storage/pkg/db"
	"github.com/eegdb/eegdb-storage/pkg/domain"
	"github.com/eegdb/eegdb-storage/pkg/ingest"
	"github.com/eegdb/eegdb-storage/pkg/maintenance"
	"github.com/eegdb/eegdb-storage/pkg/quality"
)

type Study = domain.Study
type Channel = domain.ChannelDef
type Event = domain.Event
type SampleBatch = domain.SampleBatch
type QueryEventsFilter = domain.QueryEventsFilter
type ExportResult = ingest.ExportResult
type IntegrityCheckResult = maintenance.CheckResult
type QualityAnnotation = domain.QualityAnnotation
type QualityFilter = domain.QueryQualityFilter
type QualitySummary = domain.QualitySummary
type QualityScore = domain.QualityScore
type QualityScanReport = domain.QualityScanReport
type QualityDetectorOptions = quality.DetectorOptions
type ChannelSignalSnapshot = db.ChannelSignalSnapshot
type StudySignalSnapshot = db.StudySignalSnapshot
type Database = db.Database
type Options = db.Options
type DatabaseOptions = db.Options
type ColdStorageOptions = db.ColdStorageOptions
type DatabaseRuntime = db.Runtime
type BackupManifest = db.BackupManifest

type QualityOverview struct {
	Annotations []QualityAnnotation `json:"annotations"`
	Summaries   []QualitySummary    `json:"summaries"`
}

// Store owns one local EEGDB data directory. Close releases all resources.
type Store struct {
	mu     sync.RWMutex
	core   *db.Database
	closed bool
}

var ErrClosed = errors.New("eegdb storage is closed")

// DefaultDatabaseOptions returns defaults for a server-managed database.
// Standalone embedders should prefer Open and Store.
func DefaultDatabaseOptions() DatabaseOptions { return db.DefaultOptions() }

// OpenDatabase opens the low-level database handle used by the EEGDB server.
// It is exposed for server integration while the standalone Store API remains
// the supported application-facing interface for embedded users.
func OpenDatabase(options DatabaseOptions) (*Database, error) { return db.Open(options) }

// RestoreBackup restores a backup into a new data directory.
func RestoreBackup(ctx context.Context, backupDir, destDataDir string) (*BackupManifest, error) {
	return db.RestoreBackup(ctx, backupDir, destDataDir)
}

// ReadBackupManifest reads backup metadata without restoring its contents.
func ReadBackupManifest(backupDir string) (*BackupManifest, error) {
	return db.ReadBackupManifest(backupDir)
}

func use[T any](s *Store, fn func(*db.Database) (T, error)) (T, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.closed {
		var zero T
		return zero, ErrClosed
	}
	return fn(s.core)
}

func useErr(s *Store, fn func(*db.Database) error) error {
	_, err := use(s, func(core *db.Database) (struct{}, error) { return struct{}{}, fn(core) })
	return err
}

// Open opens or creates a local database directory without starting a server.
func Open(path string) (*Store, error) {
	opts := db.DefaultOptions()
	opts.DataDir = path
	core, err := db.Open(opts)
	if err != nil {
		return nil, err
	}
	return &Store{core: core}, nil
}

func (s *Store) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil
	}
	s.closed = true
	return s.core.Close()
}

func (s *Store) CreateStudy(ctx context.Context, study *Study) error {
	return useErr(s, func(core *db.Database) error { return core.CreateStudy(ctx, study) })
}

// ImportEDF imports an EDF/BDF recording as a new study.
func (s *Store) ImportEDF(ctx context.Context, path string, attrs domain.StudyAttrs) (*Study, error) {
	return use(s, func(core *db.Database) (*Study, error) {
		return core.Imports().ImportEDF(ctx, path, attrs)
	})
}

// ExportEDF writes a Study to EDF/BDF using its source file format.
func (s *Store) ExportEDF(ctx context.Context, studyID, outputPath string) (*ExportResult, error) {
	return use(s, func(core *db.Database) (*ExportResult, error) {
		return core.ExportEDF(ctx, studyID, outputPath)
	})
}

// CheckIntegrity inspects metadata and SSTables without modifying the database.
// Quick skips SSTable block reads and checksum verification.
func (s *Store) CheckIntegrity(ctx context.Context, quick bool) (*IntegrityCheckResult, error) {
	return use(s, func(core *db.Database) (*IntegrityCheckResult, error) {
		return core.Maintenance().CheckWithOptions(ctx, maintenance.CheckOptions{Quick: quick})
	})
}

// ScanQuality detects supported artifacts, replaces the current automatic
// detector output, mirrors it into events, and returns refreshed summaries.
func (s *Store) ScanQuality(ctx context.Context, studyID string, options QualityDetectorOptions) (*QualityScanReport, error) {
	return use(s, func(core *db.Database) (*QualityScanReport, error) {
		report, err := core.Quality().ScanQuality(ctx, studyID, options)
		return &report, err
	})
}

// AddQualityAnnotation stores a manual or imported quality annotation.
func (s *Store) AddQualityAnnotation(ctx context.Context, annotation QualityAnnotation) (*QualityAnnotation, error) {
	return use(s, func(core *db.Database) (*QualityAnnotation, error) {
		stored, err := core.Quality().AddQualityAnnotation(ctx, annotation)
		return &stored, err
	})
}

// UpdateQualityAnnotation updates a reviewed quality annotation.
func (s *Store) UpdateQualityAnnotation(ctx context.Context, annotation QualityAnnotation) (*QualityAnnotation, error) {
	return use(s, func(core *db.Database) (*QualityAnnotation, error) {
		stored, err := core.Quality().UpdateQualityAnnotation(ctx, annotation)
		return &stored, err
	})
}

// DeleteQualityAnnotation removes one annotation and updates mirrored auto events.
func (s *Store) DeleteQualityAnnotation(ctx context.Context, studyID string, annotationID int64) error {
	return useErr(s, func(core *db.Database) error {
		return core.Quality().DeleteQualityAnnotation(ctx, studyID, annotationID)
	})
}

// QueryQualityAnnotations returns annotations matching filter.
func (s *Store) QueryQualityAnnotations(ctx context.Context, filter QualityFilter) ([]QualityAnnotation, error) {
	return use(s, func(core *db.Database) ([]QualityAnnotation, error) {
		return core.Quality().QueryQualityAnnotations(ctx, filter)
	})
}

// QueryQualityOverview returns matching annotations and persisted rollups.
func (s *Store) QueryQualityOverview(ctx context.Context, filter QualityFilter) (*QualityOverview, error) {
	return use(s, func(core *db.Database) (*QualityOverview, error) {
		annotations, summaries, err := core.Quality().QueryQualityOverview(ctx, filter)
		if err != nil {
			return nil, err
		}
		return &QualityOverview{Annotations: annotations, Summaries: summaries}, nil
	})
}

// QualitySummaries returns study and channel quality rollups.
func (s *Store) QualitySummaries(ctx context.Context, studyID string) ([]QualitySummary, error) {
	return use(s, func(core *db.Database) ([]QualitySummary, error) {
		return core.Quality().QualitySummaries(ctx, studyID)
	})
}

// QualityScore computes the current score for a study/channel/range filter.
func (s *Store) QualityScore(ctx context.Context, filter QualityFilter) (*QualityScore, error) {
	return use(s, func(core *db.Database) (*QualityScore, error) {
		score, err := core.Quality().QualityScore(ctx, filter)
		return &score, err
	})
}

// QueryStudySignalSnapshot returns a stable multi-channel signal view for an
// explicit index interval, preserving sparse gaps and per-channel data types.
func (s *Store) QueryStudySignalSnapshot(ctx context.Context, studyID string, startIndex, endIndex uint64) (*StudySignalSnapshot, error) {
	return use(s, func(core *db.Database) (*StudySignalSnapshot, error) {
		return core.QueryStudySignalSnapshot(ctx, studyID, startIndex, endIndex)
	})
}

// ResumeEDFImport continues an incomplete EDF/BDF import using its resume job ID.
func (s *Store) ResumeEDFImport(ctx context.Context, jobID string) (*Study, error) {
	return use(s, func(core *db.Database) (*Study, error) {
		return core.Imports().ImportEDFResume(ctx, jobID)
	})
}

// ListEDFImportJobs lists resumable EDF/BDF imports, without exposing local file paths.
func (s *Store) ListEDFImportJobs(ctx context.Context) ([]db.ImportJobStatus, error) {
	return use(s, func(core *db.Database) ([]db.ImportJobStatus, error) {
		return core.Imports().ListImportJobs(ctx)
	})
}

// CancelEDFImport cancels a pending import and schedules its partial Study data for cleanup.
func (s *Store) CancelEDFImport(ctx context.Context, jobID string) error {
	return useErr(s, func(core *db.Database) error {
		return core.Imports().CancelImport(ctx, jobID)
	})
}

func (s *Store) GetStudy(ctx context.Context, studyID string) (*Study, error) {
	return use(s, func(core *db.Database) (*Study, error) { return core.GetStudy(ctx, studyID) })
}

func (s *Store) UpdateStudy(ctx context.Context, study *Study) error {
	return useErr(s, func(core *db.Database) error { return core.UpdateStudy(ctx, study) })
}

func (s *Store) DeleteStudy(ctx context.Context, studyID string) error {
	return useErr(s, func(core *db.Database) error { return core.DeleteStudy(ctx, studyID) })
}

func (s *Store) ListStudies(ctx context.Context) ([]string, error) {
	return use(s, func(core *db.Database) ([]string, error) { return core.ListStudies(ctx) })
}

func (s *Store) AppendEvents(ctx context.Context, studyID string, events []Event) error {
	return useErr(s, func(core *db.Database) error { return core.Events().AppendEvents(ctx, studyID, events) })
}

func (s *Store) QueryEvents(ctx context.Context, studyID string, filter QueryEventsFilter) ([]Event, error) {
	return use(s, func(core *db.Database) ([]Event, error) { return core.Events().QueryEvents(ctx, studyID, filter) })
}

func (s *Store) WriteContinuousBatch(ctx context.Context, studyID string, channelID uint16, startIndex uint64, batch SampleBatch) (int, error) {
	return use(s, func(core *db.Database) (int, error) {
		return core.WriteContinuousBatch(ctx, studyID, channelID, startIndex, batch)
	})
}

func (s *Store) ReadInt16ByIndex(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]int16, error) {
	return use(s, func(core *db.Database) ([]int16, error) {
		return core.QueryChannelByIndex(ctx, studyID, channelID, startIndex, endIndex)
	})
}

func (s *Store) ReadFloat32ByIndex(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]float32, error) {
	return use(s, func(core *db.Database) ([]float32, error) {
		return core.QueryChannelFloat32ByIndex(ctx, studyID, channelID, startIndex, endIndex)
	})
}

func (s *Store) ReadInt24ByIndex(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]int32, error) {
	return use(s, func(core *db.Database) ([]int32, error) {
		return core.QueryChannelInt24ByIndex(ctx, studyID, channelID, startIndex, endIndex)
	})
}

func (s *Store) ReadFloat64ByIndex(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]float64, error) {
	return use(s, func(core *db.Database) ([]float64, error) {
		return core.QueryChannelFloat64ByIndex(ctx, studyID, channelID, startIndex, endIndex)
	})
}

func (s *Store) ReadInt64ByIndex(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]int64, error) {
	return use(s, func(core *db.Database) ([]int64, error) {
		return core.QueryChannelInt64ByIndex(ctx, studyID, channelID, startIndex, endIndex)
	})
}

func (s *Store) Flush(ctx context.Context, studyID string) error {
	return useErr(s, func(core *db.Database) error { return core.FlushMemTable(ctx, studyID) })
}
