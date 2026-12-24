package storage

import (
	"context"
	"github.com/EEG-DB/eegdb-storage/internal/db"
)

const MaxWindows = db.MaxWindows
const FingerprintVersion = db.FingerprintVersion

var ErrStudyChanged = db.ErrStudyChanged

type SignalWindow = db.SignalWindow
type WindowResult = db.WindowResult
type StudyFingerprint = db.StudyFingerprint
type DuplicateReport = db.DuplicateReport
type DuplicateGroup = db.DuplicateGroup
type QueryLimitError = db.QueryLimitError
type SignalQuery = db.SignalQuery
type SignalQueryResult = db.SignalQueryResult
type SignalQueryService = db.SignalQueryService
type MultiSignalQuery = db.MultiSignalQuery
type MultiSignalQueryResult = db.MultiSignalQueryResult
type MultiSignalQueryService = db.MultiSignalQueryService
type BatchSignalReader = db.BatchSignalReader
type CoverageReader = db.CoverageReader
type StudyMetadataReader = db.StudyMetadataReader
type FingerprintSource = db.FingerprintSource

func NewSignalQueryService(studies StudyMetadataReader, signals BatchSignalReader) SignalQueryService {
	return db.NewSignalQueryService(studies, signals)
}
func NewMultiSignalQueryService(studies StudyMetadataReader, signals BatchSignalReader) MultiSignalQueryService {
	return db.NewMultiSignalQueryService(studies, signals)
}
func FindChannel(study *StudyMetadata, id uint16) (ChannelDef, bool) {
	return db.FindChannel(study, id)
}
func SignalEnd(ctx context.Context, reader StudyMetadataReader, study *StudyMetadata, ids []uint16) (uint64, error) {
	return db.SignalEnd(ctx, reader, study, ids)
}
func QueryWindows(ctx context.Context, studies StudyMetadataReader, signals MultiSignalQueryService, windows []SignalWindow, maxSamples, maxReadSamples int) ([]WindowResult, error) {
	return db.QueryWindows(ctx, studies, signals, windows, maxSamples, maxReadSamples)
}
func Fingerprint(ctx context.Context, src FingerprintSource, id string, visit func(uint16, uint64, SampleBatch) error) (StudyFingerprint, error) {
	return db.Fingerprint(ctx, src, id, visit)
}
func CheckDuplicates(ctx context.Context, src FingerprintSource, ids []string, mode string, limit int) (DuplicateReport, error) {
	return db.CheckDuplicates(ctx, src, ids, mode, limit)
}
func (s *Store) CheckDuplicates(ctx context.Context, ids []string, mode string, limit int) (DuplicateReport, error) {
	return use(s, func(d *db.Database) (DuplicateReport, error) { return CheckDuplicates(ctx, d, ids, mode, limit) })
}
func (s *Store) Fingerprint(ctx context.Context, id string) (StudyFingerprint, error) {
	return use(s, func(d *db.Database) (StudyFingerprint, error) { return Fingerprint(ctx, d, id, nil) })
}
