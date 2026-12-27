# Go API

[中文说明](../zh-CN/reference/go.md) · [English](../en/reference/go.md)

## Store

- `func Open(path string) (*Store, error)`
- `func OpenWithCatalog(path string, catalog *Catalog) (*Store, error)`
- `func OpenWithOptions(path string, options EmbeddedOptions) (*Store, error)`
- `func (s *Store) AddAnnotation(ctx context.Context, study, id string, l Annotation) (Annotation, error)`
- `func (s *Store) AddQualityAnnotation(ctx context.Context, annotation QualityAnnotation) (*QualityAnnotation, error)`
- `func (s *Store) AnnotationHistory(ctx context.Context, study, id string) ([]AnnotationRevision, error)`
- `func (s *Store) AppendEvents(ctx context.Context, studyID string, events []Event) error`
- `func (s *Store) ArchiveStudy(ctx context.Context, studyID string) (bool, error)`
- `func (s *Store) Backup(ctx context.Context, dest string) (*BackupManifest, error)`
- `func (s *Store) BatchAddAnnotations(ctx context.Context, study, id string, labels []Annotation) ([]Annotation, error)`
- `func (s *Store) CheckDataset(ctx context.Context, snapshot string) (LeakageReport, error)`
- `func (s *Store) CheckDuplicates(ctx context.Context, ids []string, mode string, limit int) (DuplicateReport, error)`
- `func (s *Store) CheckIntegrity(ctx context.Context, quick bool) (*IntegrityCheckResult, error)`
- `func (s *Store) Close() error`
- `func (s *Store) Collect(ctx context.Context) error`
- `func (s *Store) CreateAnnotationSet(ctx context.Context, study string, info AnnotationSetInfo, labels []Annotation) (AnnotationRevision, error)`
- `func (s *Store) CreateStudy(ctx context.Context, study *Study) error`
- `func (s *Store) DeleteAnnotation(ctx context.Context, study, id, labelID string) error`
- `func (s *Store) DeleteAnnotationSet(ctx context.Context, study, id string) error`
- `func (s *Store) DeleteDataset(ctx context.Context, id string) error`
- `func (s *Store) DeleteQualityAnnotation(ctx context.Context, studyID string, annotationID int64) error`
- `func (s *Store) DeleteStudy(ctx context.Context, studyID string) error`
- `func (s *Store) Fingerprint(ctx context.Context, id string) (StudyFingerprint, error)`
- `func (s *Store) Flush(ctx context.Context, studyID string) error`
- `func (s *Store) Freeze(ctx context.Context, operator string, req DatasetRequest, limit int) (*Dataset, error)`
- `func (s *Store) GetAnnotationRevision(ctx context.Context, study, id string, revision int64) (AnnotationRevision, error)`
- `func (s *Store) GetConfig() (map[string]any, error)`
- `func (s *Store) GetStudy(ctx context.Context, studyID string) (*Study, error)`
- `func (s *Store) Identity() (DatabaseIdentity, error)`
- `func (s *Store) IngestState(ctx context.Context, studyID string) (string, string, error)`
- `func (s *Store) ListAnnotationSets(ctx context.Context, study string) ([]AnnotationSet, error)`
- `func (s *Store) ListDatasets(ctx context.Context) ([]DatasetSummary, error)`
- `func (s *Store) ListStudies(ctx context.Context) ([]string, error)`
- `func (s *Store) Manifest(ctx context.Context, snapshot string) (Dataset, error)`
- `func (s *Store) People() *People`
- `func (s *Store) QualitySummaries(ctx context.Context, studyID string) ([]QualitySummary, error)`
- `func (s *Store) QueryAnnotations(ctx context.Context, study, id string, f AnnotationFilter) ([]Annotation, error)`
- `func (s *Store) QueryEvents(ctx context.Context, studyID string, filter QueryEventsFilter) ([]Event, error)`
- `func (s *Store) QueryQualityAnnotations(ctx context.Context, filter QualityFilter) ([]QualityAnnotation, error)`
- `func (s *Store) QueryQualityOverview(ctx context.Context, filter QualityFilter) (*QualityOverview, error)`
- `func (s *Store) QueryStudySignalSnapshot(ctx context.Context, studyID string, startIndex, endIndex uint64) (*StudySignalSnapshot, error)`
- `func (s *Store) ReadChannelsByIndex(ctx context.Context, studyID string, ranges map[uint16]IndexRange) (map[uint16]SampleBatch, error)`
- `func (s *Store) ReadFloat32ByIndex(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]float32, error)`
- `func (s *Store) ReadFloat64ByIndex(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]float64, error)`
- `func (s *Store) ReadInt16ByIndex(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]int16, error)`
- `func (s *Store) ReadInt24ByIndex(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]int32, error)`
- `func (s *Store) ReadInt64ByIndex(ctx context.Context, studyID string, channelID uint16, startIndex, endIndex uint64) ([]int64, error)`
- `func (s *Store) ReadWindows(ctx context.Context, snapshot string, windows []SignalWindow, maxSamples, maxReadSamples int) ([]WindowResult, error)`
- `func (s *Store) ResetConfig(key string, persist bool) error`
- `func (s *Store) RestoreAnnotationRevision(ctx context.Context, study, id string, base, revision int64) (AnnotationRevision, error)`
- `func (s *Store) Reviews(study, actor string) Reviews`
- `func (s *Store) SaveAnnotationRevision(ctx context.Context, study, id string, base int64, labels []Annotation) (AnnotationRevision, error)`
- `func (s *Store) SetConfig(key string, value any, persist bool) error`
- `func (s *Store) SetIngestState(ctx context.Context, studyID, state, detail string) error`
- `func (s *Store) SignalCoverage(ctx context.Context, studyID string) (map[uint16][]IndexRange, error)`
- `func (s *Store) TransferToken(ctx context.Context, studyID string) (string, error)`
- `func (s *Store) UpdateAnnotation(ctx context.Context, study, id string, l Annotation) error`
- `func (s *Store) UpdateAnnotationSet(ctx context.Context, study, id string, info AnnotationSetInfo) error`
- `func (s *Store) UpdateQualityAnnotation(ctx context.Context, annotation QualityAnnotation) (*QualityAnnotation, error)`
- `func (s *Store) UpdateStudy(ctx context.Context, study *Study) error`
- `func (s *Store) UpdateStudyMetadata(ctx context.Context, id string, patch StudyMetadataUpdate) (*StudyMetadata, error)`
- `func (s *Store) WindowCost(ctx context.Context, snapshot string, windows []SignalWindow) (uint64, error)`
- `func (s *Store) WriteChannels(ctx context.Context, studyID string, writes []ChannelWrite) error`
- `func (s *Store) WriteContinuousBatch(ctx context.Context, studyID string, channelID uint16, startIndex uint64, batch SampleBatch) (int, error)`

## EDBReader

- `func OpenEDB(path string) (*EDBReader, error)`
- `func (r *EDBReader) Channels() []domain.ChannelDef`
- `func (r *EDBReader) Close() error`
- `func (r *EDBReader) ReadFloat32(channel uint16, start, end uint64) ([]float32, error)`
- `func (r *EDBReader) ReadFloat64(channel uint16, start, end uint64) ([]float64, error)`
- `func (r *EDBReader) ReadInt16(channel uint16, start, end uint64) ([]int16, error)`
- `func (r *EDBReader) ReadInt24(channel uint16, start, end uint64) ([]int32, error)`
- `func (r *EDBReader) ReadInt64(channel uint16, start, end uint64) ([]int64, error)`
