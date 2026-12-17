package storage

import (
	"io"
	"log/slog"
	"time"

	eegcodec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	coreaudit "github.com/EEG-DB/eegdb-storage/internal/audit"
	"github.com/EEG-DB/eegdb-storage/internal/coldstorage"
	"github.com/EEG-DB/eegdb-storage/internal/db"
	"github.com/EEG-DB/eegdb-storage/internal/errdefs"
	"github.com/EEG-DB/eegdb-storage/internal/idgen"
	"github.com/EEG-DB/eegdb-storage/internal/ingest"
	"github.com/EEG-DB/eegdb-storage/internal/logging"
	"github.com/EEG-DB/eegdb-storage/internal/maintenance"
	"github.com/EEG-DB/eegdb-storage/internal/quality"
	"github.com/EEG-DB/eegdb-storage/internal/query"
	"github.com/EEG-DB/eegdb-storage/internal/sstable"
	"github.com/eegdb/go-edflib"
)

// Advanced storage types used by applications that compose server services.
type (
	SampleValues          = query.SampleValues
	ChannelResult         = query.ChannelResult
	PSDResult             = query.PSDResult
	FrequencyBand         = query.Band
	IntegrityCheckOptions = maintenance.CheckOptions
	IntegrityCheckIssue   = maintenance.CheckIssue
	ImportJobStatus       = db.ImportJobStatus
	EDFImporter           = ingest.EDFImporter
	EDFExporter           = ingest.EDFExporter
	IncompleteImportError = ingest.IncompleteError
	SSTableReader         = sstable.Reader
	S3Config              = coldstorage.S3Config
	AuditAction           = coreaudit.Action
	AuditEvent            = coreaudit.Event
	AuditRecord           = coreaudit.Record
	AuditLogger           = coreaudit.Logger
	LogConfig             = logging.LogConfig
	LogSettings           = logging.LogSettings
	FileWriter            = logging.FileWriter
)

const (
	AuditActionCreateStudy        = coreaudit.ActionCreateStudy
	AuditActionUpdateStudy        = coreaudit.ActionUpdateStudy
	AuditActionDeleteStudy        = coreaudit.ActionDeleteStudy
	AuditActionListStudies        = coreaudit.ActionListStudies
	AuditActionGetStudy           = coreaudit.ActionGetStudy
	AuditActionSearchStudies      = coreaudit.ActionSearchStudies
	AuditActionQueryChannel       = coreaudit.ActionQueryChannel
	AuditActionQueryChannels      = coreaudit.ActionQueryChannels
	AuditActionQueryEvents        = coreaudit.ActionQueryEvents
	AuditActionWriteEvents        = coreaudit.ActionWriteEvents
	AuditActionReplaceEvents      = coreaudit.ActionReplaceEvents
	AuditActionWriteSamples       = coreaudit.ActionWriteSamples
	AuditActionFlushStudy         = coreaudit.ActionFlushStudy
	AuditActionCompactStudy       = coreaudit.ActionCompactStudy
	AuditActionQueryTrials        = coreaudit.ActionQueryTrials
	AuditActionQueryEpochs        = coreaudit.ActionQueryEpochs
	AuditActionQueryERP           = coreaudit.ActionQueryERP
	AuditActionQueryPSD           = coreaudit.ActionQueryPSD
	AuditActionQueryQuality       = coreaudit.ActionQueryQuality
	AuditActionQueryQualityScore  = coreaudit.ActionQueryQualityScore
	AuditActionQueryQualityScores = coreaudit.ActionQueryQualityScores
	AuditActionExportArrow        = coreaudit.ActionExportArrow
	AuditActionExportEDF          = coreaudit.ActionExportEDF
	AuditActionImportEDF          = coreaudit.ActionImportEDF
	AuditActionAddQuality         = coreaudit.ActionAddQuality
	AuditActionUpdateQuality      = coreaudit.ActionUpdateQuality
	AuditActionDeleteQuality      = coreaudit.ActionDeleteQuality
	AuditActionScanQuality        = coreaudit.ActionScanQuality
	AuditActionRetentionDelete    = coreaudit.ActionRetentionDelete
)

var (
	ErrNotFound        = errdefs.ErrNotFound
	ErrAlreadyExists   = errdefs.ErrAlreadyExists
	ErrConflict        = errdefs.ErrConflict
	ErrInvalidArgument = errdefs.ErrInvalidArgument
	ErrBusy            = errdefs.ErrBusy
	ErrLimitExceeded   = errdefs.ErrLimitExceeded
)

func NotFound(resource, id string) error          { return errdefs.NotFound(resource, id) }
func AlreadyExists(resource, id string) error     { return errdefs.AlreadyExists(resource, id) }
func InvalidArgument(message string) error        { return errdefs.InvalidArgument(message) }
func Conflict(message string) error               { return errdefs.Conflict(message) }
func Busy(message string) error                   { return errdefs.Busy(message) }
func LimitExceeded(message string) error          { return errdefs.LimitExceeded(message) }
func Int16Values(values []int16) SampleValues     { return query.Int16Values(values) }
func Int24Values(values []int32) SampleValues     { return query.Int24Values(values) }
func Float32Values(values []float32) SampleValues { return query.Float32Values(values) }
func Float64Values(values []float64) SampleValues { return query.Float64Values(values) }
func Int64Values(values []int64) SampleValues     { return query.Int64Values(values) }
func WelchPSD(samples []float64, rate, window, overlap, fmin, fmax float64) (PSDResult, error) {
	return query.WelchPSD(samples, rate, window, overlap, fmin, fmax)
}
func DownsampleInt16(samples []int16, factor int, method string) ([]int16, error) {
	return query.DownsampleInt16(samples, factor, method)
}
func DefaultQualityDetectorOptions() QualityDetectorOptions { return quality.DefaultDetectorOptions() }
func NewEDFImporter(dir string, window uint32, block eegcodec.BlockCodec, lossy eegcodec.LossyCodec, params eegcodec.LossyParams) *EDFImporter {
	return ingest.NewEDFImporter(dir, window, block, lossy, params)
}
func NewEDFExporter() *EDFExporter { return ingest.NewEDFExporter() }
func RequireSourceFileType(study *Study) (edflib.FileType, error) {
	return ingest.RequireSourceFileType(study)
}
func ExportFileExtension(fileType edflib.FileType) string {
	return ingest.ExportFileExtension(fileType)
}
func ExportFileExtensionForStudy(study *Study) (string, error) {
	fileType, err := ingest.RequireSourceFileType(study)
	if err != nil {
		return "", err
	}
	return ingest.ExportFileExtension(fileType), nil
}
func OpenSSTableReader(path string) (*SSTableReader, error) { return sstable.NewReader(path) }
func InitStudyIDGenerator(nodeID int64) error               { return idgen.InitIDGenerator(nodeID) }

func NewAuditLogger(output io.Writer) *AuditLogger { return coreaudit.NewLogger(output) }
func NewAuditLoggerWithLogID(output io.Writer, logID string) *AuditLogger {
	return coreaudit.NewLoggerWithLogID(output, logID)
}

func InitLogging(cfg LogConfig)                           { logging.Init(cfg) }
func NewLogger(cfg LogConfig) *slog.Logger                { return logging.NewLogger(cfg) }
func ProcessLogID() string                                { return logging.ProcessLogID() }
func NewTraceID() string                                  { return logging.NewTraceID() }
func ParseLogLevel(value string) slog.Level               { return logging.ParseLevel(value) }
func LogLevelString(level slog.Level) string              { return logging.LevelString(level) }
func ParseLogLevelString(value string) (slog.Level, bool) { return logging.ParseLevelString(value) }
func ComponentLogger(component string) *slog.Logger       { return logging.L(component) }
func DefaultLogSettings() LogSettings                     { return logging.DefaultLogSettings() }
func GetLogSettings() LogSettings                         { return logging.GetLogSettings() }
func ApplyLogSettings(settings LogSettings)               { logging.ApplyLogSettings(settings) }
func ApplyLogSettingsJSON(data []byte) error              { return logging.ApplyLogSettingsJSON(data) }
func SetSlowThreshold(d time.Duration)                    { logging.SetSlowThreshold(d) }
func SlowThreshold() time.Duration                        { return logging.SlowThreshold() }
func CurrentLogLevel() slog.Level                         { return logging.Level() }
func SetLogLevel(level slog.Level)                        { logging.SetLevel(level) }
func DebugEnabled() bool                                  { return logging.DebugEnabled() }
func PerfEnabled() bool                                   { return logging.PerfEnabled() }
func PerfVerbose() bool                                   { return logging.PerfVerbose() }
func SetPerfEnabled(enabled bool)                         { logging.SetPerfEnabled(enabled) }
func SetPerfVerbose(verbose bool)                         { logging.SetPerfVerbose(verbose) }
func StartTimer(log *slog.Logger, op string, attrs ...any) func() {
	return logging.StartTimer(log, op, attrs...)
}
func Trace(log *slog.Logger, op string, fn func() error, attrs ...any) error {
	return logging.Trace(log, op, fn, attrs...)
}
func ObserveOperation(name string, elapsed time.Duration) { logging.ObserveOperation(name, elapsed) }
func OperationMetrics() (map[string]uint64, map[string]time.Duration) {
	return logging.OperationMetrics()
}
func OpenLogFileWriter(path string, maxSizeMB int64, maxBackups int) (*FileWriter, error) {
	return logging.OpenFileWriter(path, maxSizeMB, maxBackups)
}
