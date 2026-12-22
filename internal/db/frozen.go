package db

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/errdefs"
	"github.com/EEG-DB/eegdb-storage/internal/meta"
	"github.com/EEG-DB/eegdb-storage/internal/sstable"
)

type archiveSource struct {
	members map[string]meta.Member
	paths   map[string]string
}

func (a archiveSource) GetStudyMetadata(ctx context.Context, id string) (*domain.StudyMetadata, error) {
	m, ok := a.members[id]
	if !ok {
		return nil, errdefs.NotFound("dataset member", id)
	}
	return frozenStudy(m), ctx.Err()
}
func (a archiveSource) TransferToken(ctx context.Context, id string) (string, error) {
	return a.members[id].SignalSHA, ctx.Err()
}
func (a archiveSource) SignalCoverage(ctx context.Context, id string) (map[uint16][]domain.IndexRange, error) {
	r, err := sstable.NewReader(a.paths[id])
	if err != nil {
		return nil, err
	}
	defer r.Close()
	out := map[uint16][]domain.IndexRange{}
	if err := r.AppendCoverage(ctx, out); err != nil {
		return nil, err
	}
	mergeCoverage(out)
	return out, nil
}
func (a archiveSource) QueryChannelsByIndex(ctx context.Context, id string, ranges map[uint16]domain.IndexRange) (map[uint16]domain.SampleBatch, error) {
	r, err := sstable.NewReader(a.paths[id])
	if err != nil {
		return nil, err
	}
	defer r.Close()
	chunks, err := r.ReadChannelsByIndex(ranges)
	if err != nil {
		return nil, err
	}
	return mergeBatches(ctx, chunks, ranges)
}
func verifyArchive(ctx context.Context, path string, m meta.Member) error {
	src := archiveSource{map[string]meta.Member{m.StudyID: m}, map[string]string{m.StudyID: path}}
	fp, err := Fingerprint(ctx, src, m.StudyID, nil)
	if err != nil {
		return err
	}
	if fp.SignalSHA256 != m.SignalSHA {
		return fmt.Errorf("archive digest mismatch for %s", m.SignalSHA)
	}
	return nil
}

type windowSource interface {
	StudyMetadataReader
	BatchSignalReader
}

func (d *Database) windowSource(ctx context.Context, id string) (windowSource, error) {
	if id == "" {
		return d, nil
	}
	data, err := d.Manifest(ctx, id)
	if err != nil {
		return nil, err
	}
	a := archiveSource{map[string]meta.Member{}, map[string]string{}}
	for _, m := range data.Members {
		a.members[m.StudyID] = m
		a.paths[m.StudyID] = filepath.Join(d.dataDir, "snapshots", m.SignalSHA+".edb")
	}
	return a, nil
}
func (d *Database) WindowCost(ctx context.Context, snapshot string, windows []SignalWindow) (uint64, error) {
	src, err := d.windowSource(ctx, snapshot)
	if err != nil {
		return 0, err
	}
	_, cost, err := PlanWindows(ctx, src, windows, 0, 0)
	return cost, err
}
func (d *Database) ReadWindows(ctx context.Context, snapshot string, windows []SignalWindow, maxSamples, maxReadSamples int) ([]WindowResult, error) {
	if snapshot != "" {
		d.sstableReadMu.RLock()
		defer d.sstableReadMu.RUnlock()
	}
	src, err := d.windowSource(ctx, snapshot)
	if err != nil {
		return nil, err
	}
	return QueryWindows(ctx, src, NewMultiSignalQueryService(src, src), windows, maxSamples, maxReadSamples)
}

func checkArchives(ctx context.Context, s *meta.Store, root string, quick bool) error {
	list, err := s.DatasetList(ctx)
	if err != nil {
		return err
	}
	checked := map[string]bool{}
	for _, v := range list {
		d, err := s.Manifest(ctx, v.SnapshotID)
		if err != nil {
			return err
		}
		for _, m := range d.Members {
			if checked[m.SignalSHA] {
				continue
			}
			path := filepath.Join(root, "snapshots", m.SignalSHA+".edb")
			if quick {
				_, err = os.Stat(path)
			} else {
				err = verifyArchive(ctx, path, m)
			}
			if err != nil {
				return fmt.Errorf("snapshot %s study %s archive %s: %w", d.SnapshotID, m.StudyID, m.SignalSHA, err)
			}
			checked[m.SignalSHA] = true
		}
	}
	return nil
}
