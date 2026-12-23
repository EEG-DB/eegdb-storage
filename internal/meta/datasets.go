package meta

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/errdefs"
)

const datasetSchema = `
CREATE TABLE datasets(id TEXT PRIMARY KEY NOT NULL,name TEXT NOT NULL,version TEXT NOT NULL,operator TEXT NOT NULL,created TEXT NOT NULL,manifest TEXT NOT NULL,manifest_sha BLOB NOT NULL CHECK(length(manifest_sha)=32),UNIQUE(name,version));
CREATE TABLE dataset_members(dataset TEXT NOT NULL REFERENCES datasets(id) ON DELETE CASCADE,study TEXT NOT NULL,signal_sha TEXT NOT NULL,PRIMARY KEY(dataset,study));
CREATE INDEX archive_refs ON dataset_members(signal_sha);
`

type Selection struct {
	Split    string `json:"split"`
	StudyID  string `json:"study_id"`
	SetID    string `json:"set_id,omitempty"`
	Revision int64  `json:"revision,omitempty"`
}
type DatasetRequest struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Seed    int64  `json:"seed"`
	// Optional provenance supplied by Studio. The server never assigns members.
	Weights []int       `json:"weights"`
	Members []Selection `json:"members"`
}
type DatasetSummary struct {
	SnapshotID string `json:"snapshot_id"`
	Name       string `json:"name"`
	Version    string `json:"version"`
	Created    string `json:"created"`
}
type Dataset struct {
	DatasetSummary
	Seed               int64    `json:"seed"`
	Weights            []int    `json:"weights"`
	FingerprintVersion string   `json:"fingerprint_version"`
	Members            []Member `json:"members"`
}
type FrozenChannel struct {
	domain.ChannelDef
	End uint64 `json:"end_index_exclusive"`
}
type Member struct {
	Selection
	Layer     *domain.AnnotationLayer `json:"layer,omitempty"`
	SubjectID string                  `json:"subject_id"`
	SignalSHA string                  `json:"signal_sha256"`
	SourceSHA string                  `json:"source_sha256,omitempty"`
	Channels  []FrozenChannel         `json:"channels"`
	Labels    json.RawMessage         `json:"labels"`
}

func (r *DatasetRequest) Validate() error {
	r.Name = strings.TrimSpace(r.Name)
	r.Version = strings.TrimSpace(r.Version)
	if r.Name == "" || r.Version == "" || len(r.Name) > 128 || len(r.Version) > 64 || len(r.Members) == 0 {
		return errdefs.InvalidArgument("dataset name (1-128 bytes), version (1-64 bytes) and members required")
	}
	if len(r.Weights) > 0 && (len(r.Weights) != 3 || slices.Min(r.Weights) < 0 || slices.Max(r.Weights) > 10000 || slices.Max(r.Weights) == 0) {
		return errdefs.InvalidArgument("three integer weights in 0..10000 with positive sum required")
	}
	seen := map[string]bool{}
	for _, m := range r.Members {
		if strings.TrimSpace(m.StudyID) == "" || seen[m.StudyID] {
			return errdefs.InvalidArgument("study IDs must be distinct and nonempty")
		}
		if (m.SetID == "") != (m.Revision == 0) || m.Revision < 0 {
			return errdefs.InvalidArgument("set_id requires an exact positive revision")
		}
		switch m.Split {
		case "train", "validation", "test":
		default:
			return errdefs.InvalidArgument("each member requires a split: train, validation or test")
		}
		seen[m.StudyID] = true
	}
	return nil
}

type LeakageReport struct {
	Clear             bool       `json:"clear"`
	Unresolved        []string   `json:"unresolved"`
	Overlap           [][]string `json:"overlap"`
	AssignmentChanged []string   `json:"assignment_changed"`
}

type Subject struct {
	Pseudonym, Generation string
	Assignment            int64
}

func (r *registryTx) subject(ctx context.Context, name, study string) (Subject, string, error) {
	gen, err := r.generation(ctx, study)
	if err != nil {
		return Subject{}, "", err
	}
	var person string
	var row int64
	err = r.QueryRowContext(ctx, "SELECT rowid,person FROM assignments WHERE scope=? AND study=? AND generation=? AND removed IS NULL", r.scope, study, gen).Scan(&row, &person)
	if errors.Is(err, sql.ErrNoRows) {
		return Subject{}, "unassigned", nil
	}
	if err != nil {
		return Subject{}, "", err
	}
	link, err := r.link(ctx, study, person)
	if err != nil {
		return Subject{}, "", err
	}
	return Subject{hex.EncodeToString(tag(r.key, "dataset", r.scope, name, link.PersonID)[:16]), gen, row}, link.State, nil
}

func (r *registryTx) subjects(ctx context.Context, req DatasetRequest) ([]Subject, error) {
	subjects := make([]Subject, len(req.Members))
	splits := map[string]string{}
	for i, m := range req.Members {
		subject, state, err := r.subject(ctx, req.Name, m.StudyID)
		if err != nil {
			return nil, err
		}
		if state != "linked" {
			return nil, errdefs.Conflict("resolve person assignment before freezing study " + m.StudyID)
		}
		if prev := splits[subject.Pseudonym]; prev != "" && prev != m.Split {
			return nil, errdefs.Conflict("a person cannot appear in multiple splits")
		}
		splits[subject.Pseudonym] = m.Split
		subjects[i] = subject
	}
	return subjects, nil
}

func (p *People) DatasetSubjects(ctx context.Context, req DatasetRequest) ([]Subject, error) {
	return registryOp(ctx, p, false, func(r *registryTx) ([]Subject, error) { return r.subjects(ctx, req) })
}
func (p *People) Recheck(ctx context.Context, d Dataset) (LeakageReport, error) {
	return registryOp(ctx, p, false, func(r *registryTx) (LeakageReport, error) {
		out := LeakageReport{Unresolved: []string{}, Overlap: [][]string{}, AssignmentChanged: []string{}}
		first := map[string]Member{}
		for _, m := range d.Members {
			sub, state, err := r.subject(ctx, d.Name, m.StudyID)
			if err != nil && !errors.Is(err, errdefs.ErrNotFound) {
				return out, err
			}
			if state != "linked" {
				out.Unresolved = append(out.Unresolved, m.StudyID)
			}
			if sub.Pseudonym != m.SubjectID {
				out.AssignmentChanged = append(out.AssignmentChanged, m.StudyID)
			}
			if sub.Pseudonym == "" {
				continue
			}
			if prev, ok := first[sub.Pseudonym]; ok {
				if prev.Split != m.Split {
					out.Overlap = append(out.Overlap, []string{prev.StudyID, m.StudyID})
				}
			} else {
				first[sub.Pseudonym] = m
			}
		}
		out.Clear = len(out.Unresolved)+len(out.Overlap)+len(out.AssignmentChanged) == 0
		return out, nil
	})
}

func (s *Store) Published(ctx context.Context, m Selection) (domain.AnnotationRevision, error) {
	var out domain.AnnotationRevision
	err := s.annotationTx(ctx, m.StudyID, m.SetID, false, func(tx *sql.Tx, _ domain.AnnotationSet) error {
		var one int
		if err := tx.QueryRowContext(ctx, "SELECT 1 FROM annotation_publications WHERE set_id=? AND revision=?", m.SetID, m.Revision).Scan(&one); err != nil {
			return projectionNotFound(err, "published annotation version", m.SetID)
		}
		var err error
		out, err = readRevision(ctx, tx, m.SetID, m.Revision)
		return err
	})
	return out, err
}

// PublishDataset runs under the final source barrier. Reserving the catalog
// writer keeps other handles from changing identity until the local commit.
func (s *Store) PublishDataset(ctx context.Context, req DatasetRequest, d Dataset, operator string, subjects []Subject, manifest []byte, digest [sha256.Size]byte) error {
	_, err := registryLocked(ctx, s, true, func(r *registryTx) (struct{}, error) {
		latest, err := r.subjects(ctx, req)
		if err != nil {
			return struct{}{}, err
		}
		if !slices.Equal(latest, subjects) {
			return struct{}{}, errdefs.Conflict("person assignments changed during freeze")
		}
		commit := func(tx *sql.Tx) error {
			res, err := tx.ExecContext(ctx, "INSERT INTO datasets VALUES(?,?,?,?,?,?,?) ON CONFLICT(name,version) DO NOTHING", d.SnapshotID, d.Name, d.Version, operator, d.Created, string(manifest), digest[:])
			if err != nil {
				return err
			}
			n, err := res.RowsAffected()
			if err != nil {
				return err
			}
			if n != 1 {
				return errdefs.Conflict("dataset version already exists")
			}
			for _, m := range d.Members {
				if _, err := tx.ExecContext(ctx, "INSERT INTO dataset_members VALUES(?,?,?)", d.SnapshotID, m.StudyID, m.SignalSHA); err != nil {
					return err
				}
			}
			return nil
		}
		if s.catalog != nil {
			return struct{}{}, s.db.Update(ctx, commit)
		}
		return struct{}{}, commit(r.Tx)
	})
	return err
}
func (s *Store) DatasetList(ctx context.Context) ([]DatasetSummary, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id,name,version,created FROM datasets ORDER BY rowid DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []DatasetSummary{}
	for rows.Next() {
		var d DatasetSummary
		if err := rows.Scan(&d.SnapshotID, &d.Name, &d.Version, &d.Created); err != nil {
			return nil, err
		}
		list = append(list, d)
	}
	return list, rows.Err()
}
func (s *Store) Manifest(ctx context.Context, id string) (Dataset, error) {
	var d Dataset
	err := s.db.View(ctx, func(tx *sql.Tx) error {
		var raw, expected []byte
		var name, version, created string
		if err := tx.QueryRowContext(ctx, "SELECT manifest,manifest_sha,name,version,created FROM datasets WHERE id=?", id).Scan(&raw, &expected, &name, &version, &created); err != nil {
			return projectionNotFound(err, "dataset", id)
		}
		digest := sha256.Sum256(raw)
		if !bytes.Equal(expected, digest[:]) {
			return errdefs.Conflict("manifest checksum mismatch for snapshot " + id)
		}
		if err := json.Unmarshal(raw, &d); err != nil {
			return fmt.Errorf("%w: invalid manifest for snapshot %s: %v", errdefs.ErrConflict, id, err)
		}
		if d.SnapshotID != id || d.Name != name || d.Version != version || d.Created != created || len(d.Members) == 0 {
			return errdefs.Conflict("inconsistent dataset " + id)
		}
		rows, err := tx.QueryContext(ctx, "SELECT study,signal_sha FROM dataset_members WHERE dataset=? ORDER BY rowid", id)
		if err != nil {
			return err
		}
		defer rows.Close()
		i := 0
		for rows.Next() {
			var study, hash string
			if err := rows.Scan(&study, &hash); err != nil {
				return err
			}
			bytes, err := hex.DecodeString(hash)
			if err != nil || len(bytes) != 32 || i >= len(d.Members) || d.Members[i].StudyID != study || d.Members[i].SignalSHA != hash {
				return errdefs.Conflict("invalid archive reference " + id + "/" + study)
			}
			i++
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if i != len(d.Members) {
			return errdefs.Conflict("missing archive references in " + id)
		}
		return nil
	})
	return d, err
}
func (s *Store) DeleteDataset(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	res, err := s.db.ExecContext(ctx, "DELETE FROM datasets WHERE id=?", id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err == nil && n == 0 {
		return errdefs.NotFound("dataset", id)
	}
	return err
}
func (s *Store) ArchiveReferences(ctx context.Context) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT DISTINCT signal_sha FROM dataset_members")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	refs := map[string]bool{}
	for rows.Next() {
		var hash string
		if err := rows.Scan(&hash); err != nil {
			return nil, err
		}
		refs[hash] = true
	}
	return refs, rows.Err()
}
