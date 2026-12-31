package db

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/errdefs"
	"github.com/EEG-DB/eegdb-storage/internal/meta"
	"github.com/EEG-DB/eegdb-storage/internal/sstable"
)

type archiveSource struct {
	snapshot string
	members  map[string]meta.Member
	paths    map[string]string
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
func (a archiveSource) readError(id string, err error) error {
	var fileErr *os.PathError
	if errors.As(err, &fileErr) {
		err = fileErr.Err
	}
	return fmt.Errorf("%w: snapshot %s study %s archive %s: %w", errdefs.ErrConflict, a.snapshot, id, a.members[id].SignalSHA, err)
}

func (a archiveSource) open(id string) (*sstable.Reader, error) {
	r, err := sstable.NewQueryReader(a.paths[id])
	if err != nil {
		return nil, a.readError(id, err)
	}
	if r.ArchiveID() != a.members[id].SignalSHA {
		r.Close()
		return nil, a.readError(id, errors.New("archive identity mismatch"))
	}
	return r, nil
}

func (a archiveSource) SignalCoverage(ctx context.Context, id string) (map[uint16][]domain.IndexRange, error) {
	r, err := a.open(id)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	out := map[uint16][]domain.IndexRange{}
	if err := r.AppendCoverage(ctx, out); err != nil {
		return nil, err
	}
	mergeCoverage(out)
	for _, ch := range a.members[id].Channels {
		var end uint64
		if spans := out[ch.ChannelID]; len(spans) > 0 {
			end = spans[len(spans)-1].End
		}
		if end != ch.End {
			return nil, fmt.Errorf("channel %d ends at %d, expected %d", ch.ChannelID, end, ch.End)
		}
	}
	return out, nil
}
func (a archiveSource) QueryChannelsByIndex(ctx context.Context, id string, ranges map[uint16]domain.IndexRange) (map[uint16]domain.SampleBatch, error) {
	r, err := a.open(id)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	chunks, err := r.ReadChannelsByIndex(ranges)
	if err != nil {
		return nil, a.readError(id, err)
	}
	batches, err := mergeBatches(ctx, chunks, ranges)
	if err != nil && ctx.Err() == nil {
		return nil, a.readError(id, err)
	}
	return batches, err
}
func verifyArchive(ctx context.Context, snapshot, path string, m meta.Member, quick bool) error {
	src := archiveSource{snapshot, map[string]meta.Member{m.StudyID: m}, map[string]string{m.StudyID: path}}
	r, err := sstable.NewReader(path)
	if err != nil {
		return src.readError(m.StudyID, err)
	}
	if r.ArchiveID() != m.SignalSHA {
		err = errors.New("archive identity mismatch")
	} else if !quick {
		_, err = r.VerifyBlockCRCsContext(ctx)
	}
	if err = errors.Join(err, r.Close()); err != nil {
		return src.readError(m.StudyID, err)
	}
	if quick {
		return nil
	}
	fp, err := Fingerprint(ctx, src, m.StudyID, nil)
	if err != nil {
		if errors.Is(err, errdefs.ErrConflict) || ctx.Err() != nil {
			return err
		}
		return src.readError(m.StudyID, err)
	}
	if fp.SignalSHA256 != m.SignalSHA {
		return src.readError(m.StudyID, errors.New("archive digest mismatch"))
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
	a := archiveSource{id, map[string]meta.Member{}, map[string]string{}}
	for _, m := range data.Members {
		a.members[m.StudyID] = m
		a.paths[m.StudyID] = filepath.Join(d.dataDir, "snapshots", m.SignalSHA+".edb")
	}
	return &a, nil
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
	checked := map[string][]meta.FrozenChannel{}
	for _, v := range list {
		d, err := s.Manifest(ctx, v.SnapshotID)
		if err != nil {
			return err
		}
		for _, m := range d.Members {
			if prior, ok := checked[m.SignalSHA]; ok && (quick || reflect.DeepEqual(prior, m.Channels)) {
				continue
			}
			path := filepath.Join(root, "snapshots", m.SignalSHA+".edb")
			err = verifyArchive(ctx, d.SnapshotID, path, m, quick)
			if err != nil {
				return err
			}
			checked[m.SignalSHA] = m.Channels
		}
	}
	return nil
}
