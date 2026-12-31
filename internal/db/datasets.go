package db

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	codec "github.com/EEG-DB/eegdb-codec/pkg/codec"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/errdefs"
	"github.com/EEG-DB/eegdb-storage/internal/meta"
	"github.com/EEG-DB/eegdb-storage/internal/sstable"
)

// Freeze leases only the archive while copying. Live writes invalidate the
// transfer tokens and are excluded only for final validation and publication.
func (d *Database) Freeze(ctx context.Context, operator string, req meta.DatasetRequest, limit int) (*meta.Dataset, error) {
	if err := req.Validate(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(operator) == "" {
		return nil, errdefs.InvalidArgument("operator required")
	}
	if !d.freezeMu.TryLock() {
		return nil, errdefs.Busy("another dataset operation is in progress")
	}
	defer d.freezeMu.Unlock()
	existing, err := d.store.DatasetList(ctx)
	if err != nil {
		return nil, err
	}
	for _, v := range existing {
		if v.Name == req.Name && v.Version == req.Version {
			return nil, errdefs.Conflict("dataset version already exists")
		}
	}
	subjects, err := d.people.DatasetSubjects(ctx, req)
	if err != nil {
		return nil, err
	}
	refs, err := d.store.ArchiveReferences(ctx)
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(d.dataDir, "snapshots")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	dataset := &meta.Dataset{DatasetSummary: meta.DatasetSummary{SnapshotID: rand.Text(), Name: req.Name, Version: req.Version, Created: time.Now().UTC().Format(time.RFC3339Nano)}, Seed: req.Seed, Weights: req.Weights, FingerprintVersion: FingerprintVersion}
	staged := map[string]string{}
	defer func() {
		for _, tmp := range staged {
			os.Remove(tmp)
		}
	}()
	tokens := map[string]string{}
	files, signals := map[string]bool{}, map[string]bool{}
	remaining := uint64(max(0, limit))
	for i, sel := range req.Members {
		sid := sel.StudyID
		token, err := d.TransferToken(ctx, sid)
		if err != nil {
			return nil, err
		}
		tokens[sid] = token
		state, _, err := d.IngestState(ctx, sid)
		if err != nil {
			return nil, err
		}
		if state != "ready" {
			return nil, errdefs.Conflict("study import is " + state + ": " + sid)
		}
		study, err := d.GetStudyMetadata(ctx, sid)
		if err != nil {
			return nil, err
		}
		m := meta.Member{Selection: sel, SubjectID: subjects[i].Pseudonym, Labels: json.RawMessage("[]")}
		if sel.SetID != "" {
			v, err := d.store.Published(ctx, sel)
			if err != nil {
				return nil, err
			}
			if v.SignalRevision != study.SignalRevision {
				return nil, errdefs.Conflict("annotation revision is based on an older signal: " + sid)
			}
			m.Layer = v.Layer
			m.Labels, err = meta.MarshalLabels(v.Labels)
			if err != nil {
				return nil, err
			}
		}
		coverage, err := d.signalCoverage(ctx, sid, true)
		if err != nil {
			return nil, err
		}
		for _, ch := range study.Channels {
			frozen := meta.FrozenChannel{ChannelDef: ch}
			for _, span := range coverage[ch.ChannelID] {
				frozen.End = max(frozen.End, span.End)
				if limit > 0 {
					if span.End-span.Start > remaining {
						return nil, errdefs.LimitExceeded("dataset exceeds query.max_read_samples")
					}
					remaining -= span.End - span.Start
				}
			}
			m.Channels = append(m.Channels, frozen)
		}
		dataset.Members = append(dataset.Members, m)
	}
	for i := range dataset.Members {
		m := &dataset.Members[i]
		fp, err := Fingerprint(ctx, d, m.StudyID, nil)
		if err != nil {
			return nil, err
		}
		if fp.TransferToken != tokens[m.StudyID] {
			return nil, ErrStudyChanged
		}
		if fp.Samples == 0 {
			return nil, errdefs.Conflict("cannot freeze empty study " + m.StudyID)
		}
		m.SignalSHA, m.SourceSHA = fp.SignalSHA256, fp.SourceSHA256
		if signals[m.SignalSHA] || m.SourceSHA != "" && files[m.SourceSHA] {
			return nil, errdefs.Conflict("duplicate file or signal at study " + m.StudyID)
		}
		files[m.SourceSHA], signals[m.SignalSHA] = true, true
		path := filepath.Join(dir, m.SignalSHA+".edb")
		if !refs[m.SignalSHA] {
			tmp := filepath.Join(dir, m.SignalSHA+".tmp.edb")
			staged[path] = tmp
			if err := d.copySignal(ctx, tmp, *m, fp); err != nil {
				return nil, err
			}
			path = tmp
		}
		if err := verifyArchive(ctx, dataset.SnapshotID, path, *m, false); err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, err
		}
	}
	raw, err := json.Marshal(dataset)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(raw)
	d.opMu.Lock()
	defer d.opMu.Unlock()
	for sid, token := range tokens {
		if current, ok := d.transferTokens.Load(sid); !ok || current != token {
			return nil, ErrStudyChanged
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	for path, tmp := range staged {
		if err := os.Rename(tmp, path); err != nil {
			return nil, err
		}
	}
	if len(staged) > 0 {
		folder, err := os.Open(dir)
		if err != nil {
			return nil, err
		}
		if err = errors.Join(folder.Sync(), folder.Close()); err != nil {
			return nil, err
		}
	}
	if err := d.store.PublishDataset(ctx, req, *dataset, operator, subjects, raw, digest); err != nil {
		return nil, err
	}
	return dataset, nil
}

func frozenStudy(m meta.Member) *domain.StudyMetadata {
	study := &domain.StudyMetadata{StudyID: m.StudyID, Name: m.StudyID}
	for _, ch := range m.Channels {
		study.Channels = append(study.Channels, ch.ChannelDef)
		study.EndIndex = max(study.EndIndex, ch.End)
	}
	return study
}

func (d *Database) copySignal(ctx context.Context, path string, m meta.Member, want StudyFingerprint) error {
	window, _ := d.memtables.FlushPolicy()
	w, err := sstable.NewWriterWithCodecLossyParams(path, window, codec.BlockCodecBalanced, codec.LossyCodecNone, codec.DefaultLossyParams())
	if err != nil {
		return err
	}
	w.EnableDynamicWindows()
	if err := w.WriteArchiveID(m.SignalSHA); err != nil {
		return errors.Join(err, w.Close())
	}
	channels := frozenStudy(m).Channels
	if err := w.WriteChannelDirectory(channels); err != nil {
		return errors.Join(err, w.Close())
	}
	rates := map[uint16]float64{}
	for _, ch := range channels {
		rates[ch.ChannelID] = ch.SampleRate
	}
	actual, err := Fingerprint(ctx, d, m.StudyID, func(id uint16, start uint64, b domain.SampleBatch) error {
		c := domain.ColumnChunk{ChannelID: id, DataType: b.DataType, StartIndex: start, Samples: b.Int16, Samples24: b.Int24, Float32: b.Float32, Float64: b.Float64, Int64: b.Int64}
		// Keep the block base at or before the first sample. Chunk offsets
		// are relative uint32 values even on a 64-bit study clock.
		base := max(int64(0), int64(float64(start)*1e6/rates[id])-1)
		return w.WriteBlock(base, []domain.ColumnChunk{c})
	})
	if err = errors.Join(err, w.Close()); err != nil {
		return err
	}
	if actual != want {
		return ErrStudyChanged
	}
	return nil
}

func (d *Database) ListDatasets(ctx context.Context) ([]meta.DatasetSummary, error) {
	return d.store.DatasetList(ctx)
}
func (d *Database) Manifest(ctx context.Context, id string) (meta.Dataset, error) {
	return d.store.Manifest(ctx, id)
}
func (d *Database) CheckDataset(ctx context.Context, id string) (meta.LeakageReport, error) {
	m, err := d.Manifest(ctx, id)
	if err != nil {
		return meta.LeakageReport{}, err
	}
	return d.people.Recheck(ctx, m)
}

// DeleteDataset retires the manifest first. The last active reader holds
// sstableReadMu until its entire batch has finished.
func (d *Database) DeleteDataset(ctx context.Context, id string) error {
	d.freezeMu.Lock()
	defer d.freezeMu.Unlock()
	d.opMu.Lock()
	defer d.opMu.Unlock()
	d.sstableReadMu.Lock()
	defer d.sstableReadMu.Unlock()
	if err := d.store.DeleteDataset(ctx, id); err != nil {
		return err
	}
	return collectArchives(ctx, d.store, d.dataDir)
}

// Only names generated by Freeze are candidates for reclamation.
func collectArchives(ctx context.Context, s *meta.Store, root string) error {
	dir := filepath.Join(root, "snapshots")
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	refs, err := s.ArchiveReferences(ctx)
	if err != nil {
		return err
	}
	validated := false
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".edb") {
			continue
		}
		name := strings.TrimSuffix(entry.Name(), ".edb")
		hash := strings.TrimSuffix(name, ".tmp")
		raw, err := hex.DecodeString(hash)
		if err != nil || len(raw) != 32 || hex.EncodeToString(raw) != hash || name == hash && refs[hash] {
			continue
		}
		// An absent row may be index damage, not an expired snapshot.
		// Validate published manifests once, only when reclaiming final files.
		if name == hash && !validated {
			datasets, err := s.DatasetList(ctx)
			if err != nil {
				return err
			}
			for _, dataset := range datasets {
				if _, err := s.Manifest(ctx, dataset.SnapshotID); err != nil {
					return err
				}
			}
			validated = true
		}
		if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}
