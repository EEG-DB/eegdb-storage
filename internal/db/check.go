package db

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/maintenance"
	"github.com/EEG-DB/eegdb-storage/internal/sstable"
	"github.com/EEG-DB/eegdb-storage/internal/storage"
)

// Check validates metadata references and local SSTable readability.
func (m *Maintenance) Check(ctx context.Context) (*maintenance.CheckResult, error) {
	return m.CheckWithOptions(ctx, maintenance.CheckOptions{})
}

// CheckWithOptions validates metadata references and optionally local SSTable readability.
func (m *Maintenance) CheckWithOptions(ctx context.Context, opts maintenance.CheckOptions) (*maintenance.CheckResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if m.sstableReadMu != nil {
		m.sstableReadMu.RLock()
		defer m.sstableReadMu.RUnlock()
	}
	res := &maintenance.CheckResult{OK: true}
	if err := checkArchives(ctx, m.store, m.dataDir, opts.Quick); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		res.AddIssue("error", "", "snapshots", err.Error())
		return res, nil
	}
	referenced := make(map[string]struct{})

	studies, err := m.store.GetAll(ctx)
	if err != nil {
		return nil, err
	}
	res.Studies = len(studies)

	for _, study := range studies {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		m.checkStudyMetadata(study.Study, res)
		var activeRefs []domain.SSTableRef
		for _, ref := range study.SSTableFiles {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if ref.Tombstone {
				continue
			}
			activeRefs = append(activeRefs, ref)
			m.checkSSTableRefMetadata(study.StudyID, ref, res)
			res.ReferencedSSTables++
			path := m.resolveSSTablePath(ref.FilePath)
			if path != "" {
				referenced[path] = struct{}{}
			}

			if path == "" {
				res.AddIssue("error", study.StudyID, "", "sstable reference has empty file_path")
				res.MissingSSTables++
				continue
			}

			size, err := m.sstableFiles.Size(path)
			if err != nil {
				if ref.RemoteKey != "" {
					res.RemoteOnlySSTables++
					res.AddIssue("warning", study.StudyID, path, "sstable is not local but has remote_key")
				} else {
					res.MissingSSTables++
					res.AddIssue("error", study.StudyID, path, fmt.Sprintf("sstable missing: %v", err))
				}
				continue
			}
			if ref.DataSize > 0 && size != ref.DataSize {
				res.AddIssue("warning", study.StudyID, path,
					fmt.Sprintf("metadata data_size=%d but file size=%d", ref.DataSize, size))
			}

			if !opts.Quick {
				r, err := m.sstableFiles.Open(path)
				if err != nil {
					res.CorruptSSTables++
					res.AddIssue("error", study.StudyID, path, fmt.Sprintf("sstable unreadable: %v", err))
					continue
				}
				header := r.Header()
				if ref.NumBlocks > 0 && int(header.NumBlocks) != ref.NumBlocks {
					res.AddIssue("warning", study.StudyID, path,
						fmt.Sprintf("metadata num_blocks=%d but file header num_blocks=%d", ref.NumBlocks, header.NumBlocks))
				}
				if len(study.Channels) > 0 && int(header.NumChannels) != len(study.Channels) {
					res.IndexRangeMismatches++
					res.AddIssue("warning", study.StudyID, path,
						fmt.Sprintf("study channels=%d but file header channels=%d", len(study.Channels), header.NumChannels))
				}
				m.checkSSTableHeader(study.StudyID, path, ref, header, res)
				checkErr := m.checkSSTableBlocks(ctx, study.StudyID, path, r, res)
				_ = r.Close()
				if checkErr != nil {
					return nil, checkErr
				}
				res.CheckedSSTables++
			}
		}
		m.checkStudySSTableCoverage(study, activeRefs, res)
	}

	if err := m.findOrphanSSTables(ctx, referenced, res); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	res.OK = res.OK && res.MissingSSTables == 0 && res.CorruptSSTables == 0
	return res, nil
}

func (m *Maintenance) checkStudyMetadata(study *domain.Study, res *maintenance.CheckResult) {
	if study.StudyID == "" {
		res.InvalidStudies++
		res.AddIssue("error", "", "", "study has empty study_id")
	}
	if study.EndIndex < study.StartIndex {
		res.InvalidStudies++
		res.AddIssue("error", study.StudyID, "", fmt.Sprintf("study end_index=%d before start_index=%d", study.EndIndex, study.StartIndex))
	}
	if study.EndIndex > study.StartIndex {
		expected := int64(study.EndIndex - study.StartIndex)
		if study.NumSamples > 0 && study.NumSamples != expected {
			res.IndexRangeMismatches++
			res.AddIssue("warning", study.StudyID, "", fmt.Sprintf("study num_samples=%d but index span=%d", study.NumSamples, expected))
		}
	}
	seen := make(map[uint16]struct{}, len(study.Channels))
	for _, channel := range study.Channels {
		if _, ok := seen[channel.ChannelID]; ok {
			res.InvalidChannels++
			res.AddIssue("error", study.StudyID, "", fmt.Sprintf("duplicate channel_id=%d", channel.ChannelID))
		}
		seen[channel.ChannelID] = struct{}{}
		if channel.SampleRate <= 0 {
			res.InvalidChannels++
			res.AddIssue("error", study.StudyID, "", fmt.Sprintf("channel %d sample_rate must be > 0", channel.ChannelID))
		}
		if channel.DataType == 0 {
			res.InvalidChannels++
			res.AddIssue("warning", study.StudyID, "", fmt.Sprintf("channel %d data_type is unset", channel.ChannelID))
		}
		if channel.DigitalMax != 0 || channel.DigitalMin != 0 {
			if channel.DigitalMax <= channel.DigitalMin {
				res.InvalidChannels++
				res.AddIssue("error", study.StudyID, "", fmt.Sprintf("channel %d digital_max must be > digital_min", channel.ChannelID))
			}
		}
		if channel.PhysicalMax != 0 || channel.PhysicalMin != 0 {
			if channel.PhysicalMax <= channel.PhysicalMin {
				res.InvalidChannels++
				res.AddIssue("error", study.StudyID, "", fmt.Sprintf("channel %d physical_max must be > physical_min", channel.ChannelID))
			}
		}
	}
}

func (m *Maintenance) checkSSTableRefMetadata(studyID string, ref domain.SSTableRef, res *maintenance.CheckResult) {
	if ref.IndexRange.End != 0 && ref.IndexRange.End <= ref.IndexRange.Start {
		res.IndexRangeMismatches++
		res.AddIssue("error", studyID, ref.FilePath, fmt.Sprintf("sstable ref index range is invalid: [%d,%d)", ref.IndexRange.Start, ref.IndexRange.End))
	}
	if ref.NumBlocks < 0 {
		res.AddIssue("error", studyID, ref.FilePath, fmt.Sprintf("sstable ref num_blocks=%d is invalid", ref.NumBlocks))
	}
	if ref.DataSize < 0 {
		res.AddIssue("error", studyID, ref.FilePath, fmt.Sprintf("sstable ref data_size=%d is invalid", ref.DataSize))
	}
}

func (m *Maintenance) checkSSTableHeader(studyID, path string, ref domain.SSTableRef, header sstable.FileHeader, res *maintenance.CheckResult) {
	if header.NumBlocks > 0 && header.MaxSampleIndex <= header.MinSampleIndex {
		res.IndexRangeMismatches++
		res.AddIssue("error", studyID, path, fmt.Sprintf("sstable header index range is invalid: [%d,%d)", header.MinSampleIndex, header.MaxSampleIndex))
	}
	if ref.IndexRange.End > 0 {
		if ref.IndexRange.Start != header.MinSampleIndex || ref.IndexRange.End != header.MaxSampleIndex {
			res.IndexRangeMismatches++
			res.AddIssue("warning", studyID, path,
				fmt.Sprintf("metadata index_range=[%d,%d) but file header=[%d,%d)", ref.IndexRange.Start, ref.IndexRange.End, header.MinSampleIndex, header.MaxSampleIndex))
		}
	}
}

func (m *Maintenance) checkSSTableBlocks(ctx context.Context, studyID, path string, r *sstable.Reader, res *maintenance.CheckResult) error {
	entries := r.BlockIndexEntries()
	res.CheckedBlocks += len(entries)
	if checked, err := r.VerifyBlockCRCsContext(ctx); err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return err
		}
		res.CorruptSSTables++
		res.AddIssue("error", studyID, path, fmt.Sprintf("sstable block checksum failed after %d block(s): %v", checked, err))
	} else {
		res.VerifiedChecksumBlocks += checked
	}
	for i, entry := range entries {
		if entry.MaxSampleIndex <= entry.MinSampleIndex {
			res.IndexRangeMismatches++
			res.AddIssue("error", studyID, path, fmt.Sprintf("block %d has invalid index range [%d,%d)", i, entry.MinSampleIndex, entry.MaxSampleIndex))
			continue
		}
		if i == 0 {
			continue
		}
		prev := entries[i-1]
		if entry.MinSampleIndex < prev.MaxSampleIndex {
			res.BlockIndexOverlaps++
			res.AddIssue("warning", studyID, path, fmt.Sprintf("block %d overlaps previous block: prev_end=%d start=%d", i, prev.MaxSampleIndex, entry.MinSampleIndex))
		} else if entry.MinSampleIndex > prev.MaxSampleIndex {
			res.BlockIndexGaps++
			res.AddIssue("warning", studyID, path, fmt.Sprintf("block %d has index gap from previous block: prev_end=%d start=%d", i, prev.MaxSampleIndex, entry.MinSampleIndex))
		}
	}
	return nil
}

func (m *Maintenance) checkStudySSTableCoverage(study *storage.StudyRecord, refs []domain.SSTableRef, res *maintenance.CheckResult) {
	if len(refs) == 0 {
		if study.EndIndex > study.StartIndex || study.NumSamples > 0 {
			res.IndexRangeMismatches++
			res.AddIssue("warning", study.StudyID, "", "study has sample range metadata but no active sstable refs")
		}
		return
	}
	sort.Slice(refs, func(i, j int) bool {
		if refs[i].IndexRange.Start == refs[j].IndexRange.Start {
			return refs[i].IndexRange.End < refs[j].IndexRange.End
		}
		return refs[i].IndexRange.Start < refs[j].IndexRange.Start
	})
	var minStart, maxEnd uint64
	for i, ref := range refs {
		if ref.IndexRange.End == 0 && ref.IndexRange.Start == 0 {
			continue
		}
		if i == 0 || ref.IndexRange.Start < minStart {
			minStart = ref.IndexRange.Start
		}
		if ref.IndexRange.End > maxEnd {
			maxEnd = ref.IndexRange.End
		}
	}
	if maxEnd == 0 {
		return
	}
	if study.StartIndex != minStart {
		res.IndexRangeMismatches++
		res.AddIssue("warning", study.StudyID, "", fmt.Sprintf("study start_index=%d but sstable coverage starts at %d", study.StartIndex, minStart))
	}
	if study.EndIndex != 0 && study.EndIndex != maxEnd {
		res.IndexRangeMismatches++
		res.AddIssue("warning", study.StudyID, "", fmt.Sprintf("study end_index=%d but sstable coverage ends at %d", study.EndIndex, maxEnd))
	}
}

func (m *Maintenance) resolveSSTablePath(path string) string {
	if path == "" {
		return ""
	}
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Clean(filepath.Join(m.dataDir, path))
}

func (m *Maintenance) findOrphanSSTables(ctx context.Context, referenced map[string]struct{}, res *maintenance.CheckResult) error {
	root := filepath.Join(m.dataDir, "sstables")
	if _, err := os.Stat(root); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	return filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if err != nil {
			return err
		}
		if d.IsDir() || filepath.Ext(path) != ".edb" {
			return nil
		}
		clean := filepath.Clean(path)
		if _, ok := referenced[clean]; ok {
			return nil
		}
		res.OrphanSSTables++
		res.AddIssue("warning", "", clean, "sstable file is not referenced by any active study")
		return nil
	})
}
