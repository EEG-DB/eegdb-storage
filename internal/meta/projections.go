package meta

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/errdefs"
)

// SignalManifest is the storage projection needed by channel readers. It
// intentionally excludes events, attributes, and source-file provenance.
type SignalManifest struct {
	StartIndex   uint64
	EndIndex     uint64
	NumSamples   int64
	Channels     []domain.ChannelDef
	SSTableFiles []domain.SSTableRef
}

// GetStudyMetadata loads only the public catalog projection.
func (s *Store) GetStudyMetadata(ctx context.Context, studyID string) (*domain.StudyMetadata, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	study, err := loadStudyBase(ctx, s.db, studyID, true)
	if err != nil {
		return nil, projectionNotFound(err, "study", studyID)
	}
	study.Attributes, err = loadStudyAttrs(ctx, s.db, studyID)
	if err != nil {
		return nil, err
	}
	study.Channels, err = loadStudyChannels(ctx, s.db, studyID)
	if err != nil {
		return nil, err
	}
	study.SourceFile, err = loadStudySourceFile(ctx, s.db, studyID)
	if err != nil {
		return nil, err
	}
	err = loadSpatialRow(ctx, s.db, study.Study)
	if err != nil {
		return nil, err
	}
	return study.Metadata(), nil
}

// Protected by Store.mu. Writers invalidate the study under the same lock
// as publication, so a racing miss cannot repopulate an obsolete generation.
const (
	maxSignalStudies       = 128
	maxSignalFilesPerStudy = 128
	maxIndexedFiles        = 4096
	maxCachedFiles         = maxSignalFilesPerStudy * maxSignalStudies
)

type signalReadEntry struct {
	intervals []fileInterval
	refs      []domain.SSTableRef
	mixed     bool
}

// SignalReadRefs returns the current files and whether channel indices use
// different time scales. Range reads need no other channel metadata.
func (s *Store) SignalReadRefs(ctx context.Context, studyID string) ([]domain.SSTableRef, bool, error) {
	entry, err := s.signalEntry(ctx, studyID, maxSignalFilesPerStudy)
	return slices.Clone(entry.refs), entry.mixed, err
}

func (s *Store) signalEntry(ctx context.Context, studyID string, limit int) (signalReadEntry, error) {
	if err := ctx.Err(); err != nil {
		return signalReadEntry{}, err
	}
	s.mu.RLock()
	entry, hit := s.signalRefs[studyID]
	s.mu.RUnlock()
	if hit {
		return entry, nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if entry, hit := s.signalRefs[studyID]; hit {
		return entry, nil
	}
	var mixed bool
	err := s.db.QueryRowContext(ctx, `
 SELECT (SELECT COALESCE(MIN(sample_rate) <> MAX(sample_rate), 0)
         FROM study_channels c WHERE c.study_id = s.study_id)
 FROM studies s WHERE s.study_id = ? AND s.deletion_state = 'active'`, studyID).Scan(&mixed)
	if err != nil {
		return signalReadEntry{}, projectionNotFound(err, "study", studyID)
	}
	refs, err := loadSSTableRefs(ctx, s.db, studyID, true)
	if err != nil {
		return signalReadEntry{}, err
	}
	entry = signalReadEntry{refs: refs, mixed: mixed}
	if len(refs) > limit {
		return entry, nil
	}
	entry.intervals = indexFiles(refs, mixed)
	if s.signalRefs == nil {
		s.signalRefs = make(map[string]signalReadEntry)
	}
	// Let range reads cache long recordings without increasing the total
	// file-reference budget. Full scans alone do not evict the working set.
	total := len(refs)
	for _, prior := range s.signalRefs {
		total += len(prior.refs)
	}
	for id, prior := range s.signalRefs {
		if len(s.signalRefs) < maxSignalStudies && total <= maxCachedFiles {
			break
		}
		total -= len(prior.refs)
		delete(s.signalRefs, id)
	}
	s.signalRefs[studyID] = entry
	return entry, nil
}

// GetSignalManifest loads only channel schema, bounds, and physical storage references.
func (s *Store) GetSignalManifest(ctx context.Context, studyID string) (*SignalManifest, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	study, err := loadStudyBase(ctx, s.db, studyID, true)
	if err != nil {
		return nil, projectionNotFound(err, "study", studyID)
	}
	channels, err := loadStudyChannels(ctx, s.db, studyID)
	if err != nil {
		return nil, err
	}
	refs, err := loadStudySSTableFiles(ctx, s.db, studyID)
	if err != nil {
		return nil, err
	}
	return &SignalManifest{
		StartIndex: study.StartIndex, EndIndex: study.EndIndex, NumSamples: study.NumSamples,
		Channels: channels, SSTableFiles: refs,
	}, nil
}

// GetChannelDefinition loads one channel without hydrating its Study aggregate.
func (s *Store) GetChannelDefinition(ctx context.Context, studyID string, channelID uint16) (domain.ChannelDef, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var channel domain.ChannelDef
	err := s.db.QueryRowContext(ctx, `
		SELECT c.label, c.type, c.unit, c.channel_id, c.data_type, c.sample_rate,
		       c.samples_per_record, c.physical_min, c.physical_max, c.digital_min,
		       c.digital_max, c.scale_factor, c.offset, c.transducer, c.prefilter
		FROM study_channels c
		JOIN studies s ON s.study_id = c.study_id
		WHERE c.study_id = ? AND c.channel_id = ? AND s.deletion_state = 'active'
		ORDER BY c.id LIMIT 1`,
		studyID, channelID,
	).Scan(
		&channel.Label, &channel.Type, &channel.Unit, &channel.ChannelID, &channel.DataType,
		&channel.SampleRate, &channel.SamplesPerRecord, &channel.PhysicalMin, &channel.PhysicalMax,
		&channel.DigitalMin, &channel.DigitalMax, &channel.ScaleFactor, &channel.Offset,
		&channel.Transducer, &channel.Prefilter,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ChannelDef{}, errdefs.NotFound("channel", fmt.Sprintf("%s/%d", studyID, channelID))
	}
	return channel, err
}

// RequireStudy verifies that an active study exists without loading child rows.
func (s *Store) RequireStudy(ctx context.Context, studyID string) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var exists int
	err := s.db.QueryRowContext(ctx,
		`SELECT 1 FROM studies WHERE study_id = ? AND deletion_state = 'active'`,
		studyID,
	).Scan(&exists)
	return projectionNotFound(err, "study", studyID)
}

func projectionNotFound(err error, entity, id string) error {
	if errors.Is(err, sql.ErrNoRows) {
		return errdefs.NotFound(entity, id)
	}
	return err
}

// RecoveryStudy contains only metadata required to rebuild in-memory state.
type RecoveryStudy struct {
	MaxWriteSequence uint64
	StudyID          string
	Channels         []domain.ChannelDef
}

// StorageStats is an aggregate projection over SSTable references.
type StorageStats struct {
	Referenced  int
	Tombstoned  int
	RemoteOnly  int
	ActiveBytes int64
}

// ListStudiesBefore returns active study IDs created before cutoff.
func (s *Store) ListStudiesBefore(ctx context.Context, cutoff time.Time) ([]string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rows, err := s.db.QueryContext(ctx, `
		SELECT study_id
		FROM studies
		WHERE deletion_state = ? AND created_at < ?
		ORDER BY created_at, study_id`,
		DeletionActive, cutoff.UTC().Format(time.RFC3339Nano),
	)
	if err != nil {
		return nil, fmt.Errorf("list retention candidates: %w", err)
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// ListRecoveryStudies loads active study IDs and channels in two queries.
func (s *Store) ListRecoveryStudies(ctx context.Context) ([]RecoveryStudy, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.QueryContext(ctx, `
		SELECT study_id, (SELECT COALESCE(MAX(f.max_write_sequence), 0)
			FROM study_sstable_files f WHERE f.study_id = studies.study_id)
		FROM studies
		WHERE deletion_state = ?
		ORDER BY created_at, study_id`, DeletionActive)
	if err != nil {
		return nil, fmt.Errorf("list recovery studies: %w", err)
	}
	var studies []RecoveryStudy
	index := make(map[string]int)
	for rows.Next() {
		var id string
		var seq uint64
		if err := rows.Scan(&id, &seq); err != nil {
			rows.Close()
			return nil, err
		}
		index[id] = len(studies)
		studies = append(studies, RecoveryStudy{StudyID: id, MaxWriteSequence: seq})
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	rows, err = s.db.QueryContext(ctx, `
		SELECT c.study_id, c.label, c.type, c.unit, c.channel_id, c.data_type,
		       c.sample_rate, c.samples_per_record, c.physical_min, c.physical_max,
		       c.digital_min, c.digital_max, c.scale_factor, c.offset,
		       c.transducer, c.prefilter
		FROM study_channels c
		JOIN studies s ON s.study_id = c.study_id
		WHERE s.deletion_state = ?
		ORDER BY c.study_id, c.channel_id, c.id`, DeletionActive)
	if err != nil {
		return nil, fmt.Errorf("list recovery channels: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var studyID string
		var channel domain.ChannelDef
		if err := rows.Scan(
			&studyID, &channel.Label, &channel.Type, &channel.Unit,
			&channel.ChannelID, &channel.DataType, &channel.SampleRate,
			&channel.SamplesPerRecord, &channel.PhysicalMin, &channel.PhysicalMax,
			&channel.DigitalMin, &channel.DigitalMax, &channel.ScaleFactor,
			&channel.Offset, &channel.Transducer, &channel.Prefilter,
		); err != nil {
			return nil, err
		}
		if position, ok := index[studyID]; ok {
			studies[position].Channels = append(studies[position].Channels, channel)
		}
	}
	return studies, rows.Err()
}

// SSTableStats returns aggregate storage-reference statistics.
func (s *Store) SSTableStats(ctx context.Context) (StorageStats, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var stats StorageStats
	err := s.db.QueryRowContext(ctx, `
		SELECT
			COALESCE(SUM(CASE WHEN tombstone = 0 THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN tombstone != 0 THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN tombstone = 0 AND remote_key != '' THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN tombstone = 0 THEN data_size ELSE 0 END), 0)
		FROM study_sstable_files`,
	).Scan(&stats.Referenced, &stats.Tombstoned, &stats.RemoteOnly, &stats.ActiveBytes)
	if err != nil {
		return StorageStats{}, fmt.Errorf("aggregate sstable stats: %w", err)
	}
	return stats, nil
}

// WriteSchema is immutable after publication. File rotation does not change it.
type WriteSchema struct{ types map[uint16]uint8 }

func (w WriteSchema) Type(id uint16) (uint8, bool) {
	kind, ok := w.types[id]
	return kind, ok
}

func (s *Store) WriteSchema(ctx context.Context, id string) (WriteSchema, error) {
	if err := ctx.Err(); err != nil {
		return WriteSchema{}, err
	}
	s.mu.RLock()
	entry, ok := s.writeSchemas[id]
	s.mu.RUnlock()
	if ok {
		return entry, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if entry, ok := s.writeSchemas[id]; ok {
		return entry, nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT c.channel_id,c.data_type FROM studies s
 LEFT JOIN study_channels c ON c.study_id=s.study_id
 WHERE s.study_id=? AND s.deletion_state='active'`, id)
	if err != nil {
		return WriteSchema{}, err
	}
	defer rows.Close()
	var types map[uint16]uint8
	for rows.Next() {
		var channel *uint16
		var kind *uint8
		if err := rows.Scan(&channel, &kind); err != nil {
			return WriteSchema{}, err
		}
		if types == nil {
			types = make(map[uint16]uint8)
		}
		if channel != nil && kind != nil {
			types[*channel] = *kind
		}
	}
	if err := rows.Err(); err != nil {
		return WriteSchema{}, err
	}
	if types == nil {
		return WriteSchema{}, errdefs.NotFound("study", id)
	}
	if s.writeSchemas == nil {
		s.writeSchemas = make(map[string]WriteSchema)
	}
	if len(s.writeSchemas) >= maxSignalStudies {
		for key := range s.writeSchemas {
			delete(s.writeSchemas, key)
			break
		}
	}
	entry = WriteSchema{types}
	s.writeSchemas[id] = entry
	return entry, nil
}
