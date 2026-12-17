// Package storage provides an embedded, transport-free API for EEGDB data.
//
// It opens the same local database directory and .edb format used by the
// EEGDB server, without starting a network listener.
package storage

import (
	"context"
	"errors"
	"sync"

	"github.com/EEG-DB/eegdb-storage/internal/db"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/ingest"
	"github.com/EEG-DB/eegdb-storage/internal/maintenance"
	"github.com/EEG-DB/eegdb-storage/internal/quality"
)

type Study = domain.Study
type AcquisitionMetadata = domain.AcquisitionMetadata
type AcquisitionSensor = domain.AcquisitionSensor
type CoordinateTransform = domain.CoordinateTransform
type DigitizationPoint = domain.DigitizationPoint
type Channel = domain.ChannelDef
type Event = domain.Event
type ChannelDef = domain.ChannelDef
type StudyAttrs = domain.StudyAttrs
type StudyMetadata = domain.StudyMetadata
type StudyMetadataUpdate = domain.StudyMetadataUpdate
type SourceFileMetadata = domain.SourceFileMetadata
type SourceFileProvenance = domain.SourceFileProvenance
type Trial = domain.Trial
type QueryTrialsFilter = domain.QueryTrialsFilter
type SampleBatch = domain.SampleBatch

// IndexRange is a half-open interval on one channel’s sample clock.
type IndexRange = domain.IndexRange
type QueryEventsFilter = domain.QueryEventsFilter
type RuntimeStats = domain.RuntimeStats
type StorageStats = domain.StorageStats
type MemTableStats = domain.MemTableStats
type ExportResult = ingest.ExportResult
type IntegrityCheckResult = maintenance.CheckResult
type QualityAnnotation = domain.QualityAnnotation
type QualityFilter = domain.QueryQualityFilter
type QueryQualityFilter = domain.QueryQualityFilter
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

const (
	DataTypeADC_RAW_INT16           = domain.DataTypeADC_RAW_INT16
	DataTypeADC_RAW_INT24           = domain.DataTypeADC_RAW_INT24
	DataTypeFLOAT32                 = domain.DataTypeFLOAT32
	DataTypeFLOAT64                 = domain.DataTypeFLOAT64
	DataTypeINT64                   = domain.DataTypeINT64
	EventTypeStimulus               = domain.EventTypeStimulus
	EventTypeResponse               = domain.EventTypeResponse
	EventTypeArtifact               = domain.EventTypeArtifact
	EventTypeMarker                 = domain.EventTypeMarker
	CompressNone                    = domain.CompressNone
	CompressDeltaBitPack            = domain.CompressDeltaBitPack
	CompressDeltaOfDeltaS8b         = domain.CompressDeltaOfDeltaS8b
	CompressGorillaXOR              = domain.CompressGorillaXOR
	CompressRLE                     = domain.CompressRLE
	CompressFrameBitPack            = domain.CompressFrameBitPack
	CompressLZ4                     = domain.CompressLZ4
	CompressZstd                    = domain.CompressZstd
	CompressFLAC                    = domain.CompressFLAC
	CompressWavPack                 = domain.CompressWavPack
	CompressMultiChannelFLAC        = domain.CompressMultiChannelFLAC
	CompressDWTLossy                = domain.CompressDWTLossy
	CompressDCTLossy                = domain.CompressDCTLossy
	CompressPredictiveRice          = domain.CompressPredictiveRice
	CompressMultiChannelRice        = domain.CompressMultiChannelRice
	CompressGraphRice               = domain.CompressGraphRice
	CompressUVQuantize              = domain.CompressUVQuantize
	CompressAdaptivePCM             = domain.CompressAdaptivePCM
	CompressLPCRice                 = domain.CompressLPCRice
	CompressSharedHuffman           = domain.CompressSharedHuffman
	DefaultWindowDurationMs         = domain.DefaultWindowDurationMs
	DefaultImportWindowDurationMs   = domain.DefaultImportWindowDurationMs
	DefaultSegmentDurationSec       = domain.DefaultSegmentDurationSec
	DefaultCompactionTargetFileSize = domain.DefaultCompactionTargetFileSize
	EEGDBVersion                    = domain.EEGDBVersion
	QualityTypeEyeBlink             = domain.QualityTypeEyeBlink
	QualityTypeFlatline             = domain.QualityTypeFlatline
	QualityTypeLineNoise            = domain.QualityTypeLineNoise
	QualityTypeSpike                = domain.QualityTypeSpike
	QualitySeverityBad              = domain.QualitySeverityBad
	QualitySeverityInfo             = domain.QualitySeverityInfo
	QualitySeverityUnusable         = domain.QualitySeverityUnusable
	QualitySeverityWarning          = domain.QualitySeverityWarning
	QualitySourceAuto               = domain.QualitySourceAuto
	QualitySourceManual             = domain.QualitySourceManual
)

func NewSampleBatch(dataType uint8, values any) (SampleBatch, error) {
	return domain.NewSampleBatch(dataType, values)
}

func ValidateEvents(events []Event) ([]Event, error) { return domain.ValidateEvents(events) }
func NormalizeQualityAnnotation(annotation QualityAnnotation) QualityAnnotation {
	return domain.NormalizeQualityAnnotation(annotation)
}
func ValidateQualityAnnotation(annotation QualityAnnotation) error {
	return domain.ValidateQualityAnnotation(annotation)
}
func ValidateQualityFilter(filter QualityFilter) error { return domain.ValidateQualityFilter(filter) }
func Int16SamplesToPhysical(samples []int16, physMin, physMax float64) []float64 {
	return domain.Int16SamplesToPhysical(samples, physMin, physMax)
}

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

// ArchiveStudy tries to losslessly recompress the study's single active L0
// or L1 file with the L2 policy. A false result with no error means there was
// no eligible file or no net space saving. This does not flush pending writes.
func (s *Store) ArchiveStudy(ctx context.Context, studyID string) (bool, error) {
	return use(s, func(core *db.Database) (bool, error) {
		return core.Maintenance().ArchiveStudy(ctx, studyID)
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

// SignalCoverage returns sorted half-open sample ranges per channel.
func (s *Store) SignalCoverage(ctx context.Context, studyID string) (map[uint16][]IndexRange, error) {
	return use(s, func(core *db.Database) (map[uint16][]IndexRange, error) { return core.SignalCoverage(ctx, studyID) })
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

// ReadChannelsByIndex reads half-open ranges on each channel's own sample
// clock. Gaps are skipped and channels without matching samples are omitted.
func (s *Store) ReadChannelsByIndex(ctx context.Context, studyID string, ranges map[uint16]IndexRange) (map[uint16]SampleBatch, error) {
	return use(s, func(core *db.Database) (map[uint16]SampleBatch, error) {
		return core.QueryChannelsByIndex(ctx, studyID, ranges)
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

// TransferToken changes on logical writes and database reopen.
func (s *Store) TransferToken(ctx context.Context, studyID string) (string, error) {
	return use(s, func(core *db.Database) (string, error) { return core.TransferToken(ctx, studyID) })
}
