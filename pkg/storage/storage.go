// Package storage provides an embedded, transport-free API for EEGDB data.
//
// It opens the same local database directory and .edb format used by the
// EEGDB server, without starting a network listener.
package storage

import (
	"context"
	"sync"

	"github.com/EEG-DB/eegdb-storage/internal/db"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/errdefs"
	"github.com/EEG-DB/eegdb-storage/internal/maintenance"
)

type Study = domain.Study
type Geometry = domain.Geometry
type ChannelLocation = domain.ChannelLocation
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
type SampleBatch = domain.SampleBatch

// IndexRange is a half-open interval on one channel’s sample clock.
type IndexRange = domain.IndexRange
type QueryEventsFilter = domain.QueryEventsFilter
type RuntimeStats = domain.RuntimeStats
type StorageStats = domain.StorageStats
type MemTableStats = domain.MemTableStats
type IntegrityCheckResult = maintenance.CheckResult
type QualityAnnotation = domain.QualityAnnotation
type QualityFilter = domain.QueryQualityFilter
type QueryQualityFilter = domain.QueryQualityFilter
type QualitySummary = domain.QualitySummary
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
	DefaultMaxBlockDurationSec      = domain.DefaultMaxBlockDurationSec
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

var ErrClosed = errdefs.ErrClosed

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

// IngestState returns importing, ready or failed, plus a safe status detail.
func (s *Store) IngestState(ctx context.Context, studyID string) (string, string, error) {
	type result struct{ state, detail string }
	r, err := use(s, func(core *db.Database) (result, error) {
		a, b, e := core.IngestState(ctx, studyID)
		return result{a, b}, e
	})
	return r.state, r.detail, err
}
func (s *Store) SetIngestState(ctx context.Context, studyID, state, detail string) error {
	return useErr(s, func(core *db.Database) error { return core.SetIngestState(ctx, studyID, state, detail) })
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

// Open creates a standalone store or reopens an existing database. When
// reopening a shared store without its catalog, People returns ErrCatalogUnavailable
// on identity operations. Use OpenWithCatalog to enable the shared registry.
func Open(path string) (*Store, error) {
	return openStore(path, nil)
}

func openStore(path string, catalog *Catalog) (*Store, error) {
	return OpenWithOptions(path, EmbeddedOptions{Catalog: catalog})
}

type EmbeddedOptions = db.EmbeddedOptions

// OpenWithOptions applies explicit overrides to local write defaults.
func OpenWithOptions(path string, options EmbeddedOptions) (*Store, error) {
	core, err := db.OpenEmbedded(path, options)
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

// ArchiveStudy tries to losslessly recompress the study's single active L0
// or L1 file with the L2 policy. A false result with no error means there was
// no eligible file or no net space saving. This does not flush pending writes.
func (s *Store) ArchiveStudy(ctx context.Context, studyID string) (bool, error) {
	return use(s, func(core *db.Database) (bool, error) {
		return core.Maintenance().ArchiveStudy(ctx, studyID)
	})
}

// CheckIntegrity inspects metadata and SSTables without modifying the database.
// Quick skips SSTable block reads and checksum verification.
func (s *Store) CheckIntegrity(ctx context.Context, quick bool) (*IntegrityCheckResult, error) {
	return use(s, func(core *db.Database) (*IntegrityCheckResult, error) {
		return core.Maintenance().CheckWithOptions(ctx, maintenance.CheckOptions{Quick: quick})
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

// QueryStudySignalSnapshot returns a stable multi-channel signal view for an
// explicit index interval, preserving sparse gaps and per-channel data types.
func (s *Store) QueryStudySignalSnapshot(ctx context.Context, studyID string, startIndex, endIndex uint64) (*StudySignalSnapshot, error) {
	return use(s, func(core *db.Database) (*StudySignalSnapshot, error) {
		return core.QueryStudySignalSnapshot(ctx, studyID, startIndex, endIndex)
	})
}

func (s *Store) GetStudy(ctx context.Context, studyID string) (*Study, error) {
	return use(s, func(core *db.Database) (*Study, error) { return core.GetStudy(ctx, studyID) })
}

// SignalCoverage returns sorted half-open sample ranges per channel.
func (s *Store) SignalCoverage(ctx context.Context, studyID string) (map[uint16][]IndexRange, error) {
	return use(s, func(core *db.Database) (map[uint16][]IndexRange, error) { return core.SignalCoverage(ctx, studyID) })
}

// UpdateStudyMetadata edits descriptive fields without rewriting channels or samples.
func (s *Store) UpdateStudyMetadata(ctx context.Context, id string, patch StudyMetadataUpdate) (*StudyMetadata, error) {
	return use(s, func(core *db.Database) (*StudyMetadata, error) {
		return core.UpdateStudyMetadata(ctx, id, patch)
	})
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

type ChannelWrite = domain.ChannelWrite

// WriteChannels validates all channels before writing and syncs the WAL once.
// After an I/O failure, check coverage before resuming the interrupted window.
func (s *Store) WriteChannels(ctx context.Context, studyID string, writes []ChannelWrite) error {
	return useErr(s, func(core *db.Database) error { return core.WriteChannels(ctx, studyID, writes) })
}

// GetConfig returns a snapshot of the effective embedded settings.
func (s *Store) GetConfig() (map[string]any, error) {
	return use(s, func(core *db.Database) (map[string]any, error) { return core.EmbeddedSettings() })
}

// SetConfig changes subsequent flushes and optionally saves the setting.
func (s *Store) SetConfig(key string, value any, persist bool) error {
	return useErr(s, func(core *db.Database) error { return core.ChangeSetting(key, value, persist, false) })
}

// ResetConfig restores the engine default and optionally deletes the saved setting.
func (s *Store) ResetConfig(key string, persist bool) error {
	return useErr(s, func(core *db.Database) error { return core.ChangeSetting(key, nil, persist, true) })
}

// ValidateBlockDuration validates the public block cap in seconds.
func ValidateBlockDuration(blockSec float64) error {
	return db.ValidateBlockDuration(blockSec)
}
