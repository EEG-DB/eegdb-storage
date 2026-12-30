package db

import (
	"context"
	"path/filepath"
	"sync"
	"time"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/engine/compaction"
	"github.com/EEG-DB/eegdb-storage/internal/storage"
)

// CompactStudy merges eligible SSTables for one study.
func (m *Maintenance) CompactStudy(ctx context.Context, studyID string) error {
	studyLock := m.compactionLock(studyID)
	studyLock.Lock()
	defer studyLock.Unlock()

	m.operationMu.RLock()
	defer m.operationMu.RUnlock()

	initialManifest, err := m.store.GetSignalManifest(ctx, studyID)
	if err != nil {
		return err
	}
	compactL1 := activeFilesAtLevel(initialManifest.SSTableFiles, 1) > 0
	if err := m.compactStudyAtLevel(ctx, studyID, 0); err != nil {
		return err
	}
	// Do not immediately re-compact a set of L1 parts produced from an otherwise
	// empty level. If L1 already contained data, let the normal eligibility check
	// include the newly compacted output so the existing promotion behavior stays
	// intact.
	if !compactL1 {
		return nil
	}
	return m.compactStudyAtLevel(ctx, studyID, 1)
}

// ArchiveStudy attempts lossless L2 encoding when a study has exactly one
// active L0 or L1 file. It returns true only after publishing a smaller
// replacement. Pending writes stay in memory until a normal flush.
func (m *Maintenance) ArchiveStudy(ctx context.Context, studyID string) (bool, error) {
	if err := ctx.Err(); err != nil {
		return false, err
	}
	studyLock := m.compactionLock(studyID)
	studyLock.Lock()
	defer studyLock.Unlock()
	m.operationMu.RLock()
	defer m.operationMu.RUnlock()

	manifest, err := m.store.GetSignalManifest(ctx, studyID)
	if err != nil {
		return false, err
	}
	var input *domain.SSTableRef
	for i := range manifest.SSTableFiles {
		ref := &manifest.SSTableFiles[i]
		if ref.Tombstone {
			continue
		}
		if input != nil || (ref.Level != 0 && ref.Level != 1) {
			return false, nil
		}
		input = ref
	}
	if input == nil {
		return false, nil
	}
	path, err := m.ensureSSTableLocal(ctx, *input)
	if err != nil {
		return false, err
	}
	study := &storage.StudyRecord{
		Study:        &domain.Study{StudyID: studyID, Channels: manifest.Channels},
		SSTableFiles: []domain.SSTableRef{*input},
	}
	study.SSTableFiles[0].FilePath = path
	window, _ := m.memtables.FlushPolicy()
	result, err := compaction.ArchiveSingle(ctx, study, filepath.Join(m.dataDir, "sstables"),
		m.compactL2BlockCodec, m.compactionTargetFileSize, m.archiveOptions(window))
	if err != nil || len(result.NewRefs) == 0 {
		return false, err
	}
	err = m.publishCompaction(ctx, studyID, result)
	return err == nil, err
}

func (m *Maintenance) archiveOptions(window uint32) compaction.ArchiveOptions {
	if m.compactL2WindowDurationMs != 0 {
		window = m.compactL2WindowDurationMs
	}
	return compaction.ArchiveOptions{
		WindowDurationMs:         window,
		SharedHuffman:            m.compactL2SharedHuffman,
		HuffmanFrameDurationSec:  m.compactL2HuffmanFrameDurationSec,
		ModelTrainingDurationSec: m.compactL2ModelTrainingDurationSec,
		Columnar:                 m.compactL2Columnar,
		ColumnarBitPlanes:        m.compactL2ColumnarBitPlanes,
		ColumnarFrameDurationSec: m.compactL2ColumnarFrameDurationSec,
	}
}

func (m *Maintenance) compactionLock(studyID string) *sync.Mutex {
	m.compactionMu.Lock()
	defer m.compactionMu.Unlock()
	if m.studyCompactionLocks == nil {
		m.studyCompactionLocks = make(map[string]*sync.Mutex)
	}
	if m.studyCompactionLocks[studyID] == nil {
		m.studyCompactionLocks[studyID] = &sync.Mutex{}
	}
	return m.studyCompactionLocks[studyID]
}

func activeFilesAtLevel(refs []domain.SSTableRef, level int) int {
	count := 0
	for _, ref := range refs {
		if !ref.Tombstone && ref.Level == level {
			count++
		}
	}
	return count
}

func (m *Maintenance) compactStudyAtLevel(ctx context.Context, studyID string, sourceLevel int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	manifest, err := m.store.GetSignalManifest(ctx, studyID)
	if err != nil {
		return err
	}
	study := &storage.StudyRecord{
		Study:        &domain.Study{StudyID: studyID, Channels: manifest.Channels},
		SSTableFiles: append([]domain.SSTableRef(nil), manifest.SSTableFiles...),
	}
	for i := range study.SSTableFiles {
		ref := &study.SSTableFiles[i]
		if ref.Tombstone || ref.Level != sourceLevel {
			continue
		}
		path, localErr := m.ensureSSTableLocal(ctx, *ref)
		if localErr != nil {
			return localErr
		}
		ref.FilePath = path
	}
	window, _ := m.memtables.FlushPolicy()
	var result compaction.Result
	if sourceLevel >= 1 {
		result, err = compaction.CompactArchive(study, filepath.Join(m.dataDir, "sstables"), m.compactL2BlockCodec, m.compactionTargetFileSize, m.archiveOptions(window))
	} else {
		result, err = compaction.CompactL0(study, filepath.Join(m.dataDir, "sstables"), m.compactBlockCodec, m.compactionTargetFileSize, window)
	}
	if err != nil {
		return err
	}
	if len(result.NewRefs) == 0 {
		return nil
	}
	return m.publishCompaction(ctx, studyID, result)
}

func (m *Maintenance) publishCompaction(ctx context.Context, studyID string, result compaction.Result) error {
	committed := false
	defer func() {
		if !committed {
			m.cleanupCompactionOutputs(result.NewRefs)
		}
	}()
	if err := ctx.Err(); err != nil {
		return err
	}
	for i := range result.NewRefs {
		if err := m.maybeOffload(ctx, studyID, &result.NewRefs[i]); err != nil {
			return err
		}
	}
	// Drain readers of the old manifest only for publication and retirement.
	if m.sstableReadMu != nil {
		m.sstableReadMu.Lock()
		defer m.sstableReadMu.Unlock()
	}
	deletedAt := time.Now().UTC()
	if err := m.store.CommitCompactionFiles(ctx, studyID, result.NewRefs, result.Removed, deletedAt); err != nil {
		return err
	}
	committed = true
	for _, p := range result.Removed {
		m.readers.evict(p)
		if err := m.sstableFiles.Retire(p); err != nil {
			m.logger.Warn("defer compacted sstable tombstone to gc", "path", p, "err", err)
		}
	}
	return nil
}

func (m *Maintenance) cleanupCompactionOutputs(refs []domain.SSTableRef) {
	for _, ref := range refs {
		if ref.RemoteKey != "" && m.deleteOffloaded != nil {
			if err := m.deleteOffloaded(context.Background(), ref.RemoteKey); err != nil {
				m.logger.Warn("remove unpublished cold sstable failed", "key", ref.RemoteKey, "err", err)
			}
		}
		if ref.FilePath != "" {
			if err := m.sstableFiles.Remove(ref.FilePath); err != nil {
				m.logger.Warn("remove unpublished sstable failed", "path", ref.FilePath, "err", err)
			}
		}
	}
}
