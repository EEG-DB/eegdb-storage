package meta

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"time"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/errdefs"
)

// All operations resolve the set inside the active study in the same transaction.
func (s *Store) annotationTx(ctx context.Context, study, id string, write bool, fn func(*sql.Tx, domain.AnnotationSet) error) error {
	run := s.db.View
	if write {
		s.mu.Lock()
		defer s.mu.Unlock()
		run = s.db.Update
	} else {
		s.mu.RLock()
		defer s.mu.RUnlock()
	}
	if s.closed {
		return errdefs.ErrClosed
	}
	return run(ctx, func(tx *sql.Tx) error {
		var one int
		err := tx.QueryRowContext(ctx, "SELECT 1 FROM studies WHERE study_id=? AND deletion_state='active'", study).Scan(&one)
		if err != nil {
			return projectionNotFound(err, "study", study)
		}
		set := domain.AnnotationSet{StudyID: study}
		if id != "" {
			set, err = readSet(tx.QueryRowContext(ctx, setSelect+" AND set_id=?", study, id))
			if err != nil {
				return projectionNotFound(err, "annotation set", id)
			}
		}
		if write && id != "" {
			var immutable bool
			if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM annotation_tasks WHERE published_set=?)", id).Scan(&immutable); err != nil {
				return err
			}
			if immutable {
				return errdefs.Conflict("published consensus is immutable")
			}
		}
		return fn(tx, set)
	})
}

const setSelect = `SELECT study_id,set_id,name,description,source,attributes,created_at,updated_at,revision,
 COALESCE((SELECT definition FROM annotation_layer_sets m JOIN annotation_layers USING(study_id,layer_id)
 WHERE m.set_id=annotation_sets.set_id),'null') FROM annotation_sets WHERE study_id=?`

func readSet(row interface{ Scan(...any) error }) (domain.AnnotationSet, error) {
	var set domain.AnnotationSet
	var attrs, layer string
	err := row.Scan(&set.StudyID, &set.SetID, &set.Name, &set.Description, &set.Source, &attrs, &set.CreatedAt, &set.UpdatedAt, &set.Revision, &layer)
	if err == nil {
		err = json.Unmarshal([]byte(layer), &set.Layer)
	}
	if err == nil {
		err = json.Unmarshal([]byte(attrs), &set.Attributes)
	}
	return set, err
}

func (s *Store) ListAnnotationSets(ctx context.Context, study string) ([]domain.AnnotationSet, error) {
	sets := []domain.AnnotationSet{}
	err := s.annotationTx(ctx, study, "", false, func(tx *sql.Tx, _ domain.AnnotationSet) error {
		rows, err := tx.QueryContext(ctx, setSelect+" ORDER BY created_at,set_id", study)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			v, err := readSet(rows)
			if err != nil {
				return err
			}
			sets = append(sets, v)
		}
		return rows.Err()
	})
	return sets, err
}

func normalizeInfo(info *domain.AnnotationSetInfo) error {
	info.Name = strings.TrimSpace(info.Name)
	if info.Name == "" {
		return errdefs.InvalidArgument("name is required")
	}
	if info.Source == "" {
		info.Source = "manual"
	}
	return nil
}

func (s *Store) CreateAnnotationSet(ctx context.Context, study string, info domain.AnnotationSetInfo, labels []domain.Annotation) (domain.AnnotationRevision, error) {
	var v domain.AnnotationRevision
	err := s.annotationTx(ctx, study, "", true, func(tx *sql.Tx, set domain.AnnotationSet) error {
		var err error
		v, err = createSetTx(ctx, tx, study, info, labels, "local")
		return err
	})
	return v, err
}

func (s *Store) UpdateAnnotationSet(ctx context.Context, study, id string, info domain.AnnotationSetInfo) error {
	if err := normalizeInfo(&info); err != nil {
		return err
	}
	return s.editSet(ctx, study, id, func(tx *sql.Tx) error {
		if info.Layer != nil {
			current, err := readSet(tx.QueryRowContext(ctx, setSelect+" AND set_id=?", study, id))
			if err != nil {
				return err
			}
			if !reflect.DeepEqual(current.Layer, info.Layer) {
				return errdefs.Conflict("layer definition is immutable")
			}
		}
		return updateInfo(ctx, tx, id, info)
	})
}

func updateInfo(ctx context.Context, tx *sql.Tx, id string, info domain.AnnotationSetInfo) error {
	attrs, err := json.Marshal(info.Attributes)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "UPDATE annotation_sets SET name=?,description=?,source=?,attributes=? WHERE set_id=?", info.Name, info.Description, info.Source, string(attrs), id)
	return err
}

func (s *Store) DeleteAnnotationSet(ctx context.Context, study, id string) error {
	if id == "" {
		return errdefs.InvalidArgument("set_id is required")
	}
	return s.annotationTx(ctx, study, id, true, func(tx *sql.Tx, _ domain.AnnotationSet) error {
		var published bool
		if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM annotation_publications WHERE set_id=?)", id).Scan(&published); err != nil {
			return err
		}
		if published {
			return errdefs.Conflict("published revisions cannot be deleted")
		}
		_, err := tx.ExecContext(ctx, "DELETE FROM annotation_sets WHERE set_id=?", id)
		return err
	})
}

func (s *Store) editSet(ctx context.Context, study, id string, fn func(*sql.Tx) error) error {
	if id == "" {
		return errdefs.InvalidArgument("set_id is required")
	}
	return s.annotationTx(ctx, study, id, true, func(tx *sql.Tx, _ domain.AnnotationSet) error {
		if err := fn(tx); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, "UPDATE annotation_sets SET updated_at=? WHERE set_id=?", time.Now().UTC().Format(time.RFC3339Nano), id)
		return err
	})
}

func writeLabels(ctx context.Context, tx *sql.Tx, study, id string, labels []domain.Annotation, update bool) ([]domain.Annotation, error) {
	channels, err := loadStudyChannels(ctx, tx, study)
	if err != nil {
		return nil, err
	}
	labels, err = domain.NormalizeAnnotations(labels, channels)
	if err != nil {
		return nil, err
	}
	query := "INSERT INTO annotations(label,start_us,end_us,channel_id,payload,set_id,label_id) VALUES(?,?,?,?,?,?,?) ON CONFLICT(set_id,label_id) DO NOTHING"
	if update {
		query = "UPDATE annotations SET label=?,start_us=?,end_us=?,channel_id=?,payload=? WHERE set_id=? AND label_id=?"
	}
	stmt, err := tx.PrepareContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer stmt.Close()
	for _, l := range labels {
		raw, err := json.Marshal(l)
		if err != nil {
			return nil, err
		}
		res, err := stmt.ExecContext(ctx, l.Label, *l.StartUS, *l.EndUS, l.ChannelID, string(raw), id, l.ID)
		if err != nil {
			return nil, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return nil, err
		}
		if n == 0 {
			if update {
				return nil, errdefs.NotFound("annotation", l.ID)
			}
			return nil, errdefs.AlreadyExists("annotation", l.ID)
		}
	}
	set, err := readSet(tx.QueryRowContext(ctx, setSelect+" AND set_id=?", study, id))
	if err != nil {
		return nil, err
	}
	if set.Layer != nil {
		rows, e := queryLabels(ctx, tx, id, domain.AnnotationFilter{})
		if e != nil {
			return nil, e
		}
		if err = set.Layer.Check(rows); err != nil {
			return nil, err
		}
	}
	return labels, nil
}

func (s *Store) BatchAddAnnotations(ctx context.Context, study, id string, labels []domain.Annotation) ([]domain.Annotation, error) {
	var out []domain.Annotation
	err := s.editSet(ctx, study, id, func(tx *sql.Tx) error {
		var err error
		out, err = writeLabels(ctx, tx, study, id, labels, false)
		return err
	})
	return out, err
}

func (s *Store) UpdateAnnotation(ctx context.Context, study, id string, l domain.Annotation) error {
	if strings.TrimSpace(l.ID) == "" {
		return errdefs.InvalidArgument("label_id is required")
	}
	return s.editSet(ctx, study, id, func(tx *sql.Tx) error {
		_, err := writeLabels(ctx, tx, study, id, []domain.Annotation{l}, true)
		return err
	})
}

func (s *Store) DeleteAnnotation(ctx context.Context, study, id, labelID string) error {
	return s.editSet(ctx, study, id, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, "DELETE FROM annotations WHERE set_id=? AND label_id=?", id, labelID)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if err == nil && n == 0 {
			return errdefs.NotFound("annotation", labelID)
		}
		return err
	})
}

func queryLabels(ctx context.Context, tx *sql.Tx, id string, f domain.AnnotationFilter) ([]domain.Annotation, error) {
	query := "SELECT payload FROM annotations WHERE set_id=?"
	args := []any{id}
	if (f.StartUS != nil && *f.StartUS < 0) || (f.EndUS != nil && *f.EndUS <= 0) || (f.StartUS != nil && f.EndUS != nil && *f.EndUS <= *f.StartUS) {
		return nil, errdefs.InvalidArgument("invalid annotation window")
	}
	if f.StartUS != nil {
		query += " AND (end_us>? OR (start_us=end_us AND start_us=?))"
		args = append(args, *f.StartUS, *f.StartUS)
	}
	if f.EndUS != nil {
		query += " AND start_us<?"
		args = append(args, *f.EndUS)
	}
	if f.Label != "" {
		query += " AND label=?"
		args = append(args, f.Label)
	}
	if f.ChannelID != nil {
		query += " AND (channel_id=? OR EXISTS (SELECT 1 FROM json_each(payload,'$.channel_ids') WHERE value=?))"
		args = append(args, *f.ChannelID, *f.ChannelID)
	}
	rows, err := tx.QueryContext(ctx, query+" ORDER BY rowid", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	labels := []domain.Annotation{}
	for rows.Next() {
		var raw string
		var l domain.Annotation
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(raw), &l); err != nil {
			return nil, err
		}
		labels = append(labels, l)
	}
	return labels, rows.Err()
}

func (s *Store) QueryAnnotations(ctx context.Context, study, id string, f domain.AnnotationFilter) ([]domain.Annotation, error) {
	var labels []domain.Annotation
	if id == "" {
		return nil, errdefs.InvalidArgument("set_id is required")
	}
	err := s.annotationTx(ctx, study, id, false, func(tx *sql.Tx, _ domain.AnnotationSet) error {
		var err error
		labels, err = queryLabels(ctx, tx, id, f)
		return err
	})
	return labels, err
}

// nil labels snapshot the current working rows. A supplied array replaces them
// atomically, including [] for an explicitly empty revision.
func snapshot(ctx context.Context, tx *sql.Tx, set domain.AnnotationSet, labels []domain.Annotation) (domain.AnnotationRevision, error) {
	v := domain.AnnotationRevision{SetID: set.SetID, Revision: set.Revision + 1, AnnotationSetInfo: set.AnnotationSetInfo, CreatedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	if err := tx.QueryRowContext(ctx, "SELECT signal_revision FROM studies WHERE study_id=?", set.StudyID).Scan(&v.SignalRevision); err != nil {
		return v, err
	}
	var err error
	if labels == nil {
		v.Labels, err = queryLabels(ctx, tx, set.SetID, domain.AnnotationFilter{})
	} else {
		if _, err = tx.ExecContext(ctx, "DELETE FROM annotations WHERE set_id=?", set.SetID); err != nil {
			return v, err
		}
		v.Labels, err = writeLabels(ctx, tx, set.StudyID, set.SetID, labels, false)
	}
	if err != nil {
		return v, err
	}
	raw, err := json.Marshal(v.Labels)
	if err != nil {
		return v, err
	}
	meta, err := json.Marshal(v.AnnotationSetInfo)
	if err != nil {
		return v, err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO annotation_revisions(set_id,revision,created_at,signal_revision,metadata,labels) VALUES(?,?,?,?,?,?)", v.SetID, v.Revision, v.CreatedAt, v.SignalRevision, string(meta), string(raw))
	if err != nil {
		return v, err
	}
	_, err = tx.ExecContext(ctx, "UPDATE annotation_sets SET revision=?,updated_at=? WHERE set_id=?", v.Revision, v.CreatedAt, v.SetID)
	return v, err
}

func (s *Store) SaveAnnotationRevision(ctx context.Context, study, id string, base int64, labels []domain.Annotation) (domain.AnnotationRevision, error) {
	var v domain.AnnotationRevision
	if id == "" || base < 1 {
		return v, errdefs.InvalidArgument("set_id and positive base_revision required")
	}
	err := s.annotationTx(ctx, study, id, true, func(tx *sql.Tx, set domain.AnnotationSet) error {
		if set.Revision != base {
			return errdefs.Conflict("stale annotation revision")
		}
		var err error
		v, err = snapshot(ctx, tx, set, labels)
		return err
	})
	return v, err
}

func (s *Store) GetAnnotationRevision(ctx context.Context, study, id string, revision int64) (domain.AnnotationRevision, error) {
	var v domain.AnnotationRevision
	if id == "" || revision < 0 {
		return v, errdefs.InvalidArgument("invalid set_id or revision")
	}
	err := s.annotationTx(ctx, study, id, false, func(tx *sql.Tx, set domain.AnnotationSet) error {
		if revision == 0 {
			revision = set.Revision
		}
		var err error
		v, err = readRevision(ctx, tx, id, revision)
		return err
	})
	return v, err
}

func (s *Store) AnnotationHistory(ctx context.Context, study, id string) ([]domain.AnnotationRevision, error) {
	vs := []domain.AnnotationRevision{}
	err := s.annotationTx(ctx, study, id, false, func(tx *sql.Tx, _ domain.AnnotationSet) error {
		rows, err := tx.QueryContext(ctx, `SELECT r.set_id,r.revision,r.created_at,r.signal_revision,r.metadata FROM annotation_revisions r
 JOIN annotation_sets a ON a.set_id=r.set_id WHERE a.study_id=? AND (?='' OR r.set_id=?) ORDER BY r.set_id,r.revision DESC`, study, id, id)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var v domain.AnnotationRevision
			var info string
			if err = rows.Scan(&v.SetID, &v.Revision, &v.CreatedAt, &v.SignalRevision, &info); err != nil {
				return err
			}
			if err = json.Unmarshal([]byte(info), &v.AnnotationSetInfo); err != nil {
				return err
			}
			vs = append(vs, v)
		}
		return rows.Err()
	})
	return vs, err
}

func readRevision(ctx context.Context, tx *sql.Tx, id string, revision int64) (domain.AnnotationRevision, error) {
	var v domain.AnnotationRevision
	var raw, info string
	err := tx.QueryRowContext(ctx, "SELECT set_id,revision,created_at,signal_revision,metadata,labels FROM annotation_revisions WHERE set_id=? AND revision=?", id, revision).Scan(&v.SetID, &v.Revision, &v.CreatedAt, &v.SignalRevision, &info, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return v, errdefs.NotFound("annotation revision", id)
	}
	if err != nil {
		return v, err
	}
	if err = json.Unmarshal([]byte(info), &v.AnnotationSetInfo); err != nil {
		return v, err
	}
	err = json.Unmarshal([]byte(raw), &v.Labels)
	return v, err
}

// Restore never rewrites a published revision or rewinds the sequence.
func (s *Store) RestoreAnnotationRevision(ctx context.Context, study, id string, base, revision int64) (domain.AnnotationRevision, error) {
	var v domain.AnnotationRevision
	if id == "" || base < 1 || revision < 1 {
		return v, errdefs.InvalidArgument("set_id, positive base_revision and revision required")
	}
	err := s.annotationTx(ctx, study, id, true, func(tx *sql.Tx, set domain.AnnotationSet) error {
		if set.Revision != base {
			return errdefs.Conflict("stale annotation revision")
		}
		prior, err := readRevision(ctx, tx, id, revision)
		if err != nil {
			return err
		}
		set.AnnotationSetInfo = prior.AnnotationSetInfo
		if err = updateInfo(ctx, tx, id, set.AnnotationSetInfo); err != nil {
			return err
		}
		v, err = snapshot(ctx, tx, set, prior.Labels)
		return err
	})
	return v, err
}

// Ownership and the first revision are committed together, including for
// locally created working sets.
func createSetTx(ctx context.Context, tx *sql.Tx, study string, info domain.AnnotationSetInfo, labels []domain.Annotation, owner string) (domain.AnnotationRevision, error) {
	var v domain.AnnotationRevision
	if err := normalizeInfo(&info); err != nil {
		return v, err
	}
	if labels == nil {
		return v, errdefs.InvalidArgument("labels must be an array")
	}
	set := domain.AnnotationSet{StudyID: study}
	set.AnnotationSetInfo = info
	set.SetID = rand.Text()
	set.CreatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	attrs, err := json.Marshal(info.Attributes)
	if err != nil {
		return v, err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO annotation_sets(set_id,study_id,name,description,source,attributes,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?)", set.SetID, study, info.Name, info.Description, info.Source, string(attrs), set.CreatedAt, set.CreatedAt)
	if err != nil {
		return v, err
	}
	if info.Layer != nil {
		if err = info.Layer.Validate(); err != nil {
			return v, err
		}
		raw, e := json.Marshal(info.Layer)
		if e != nil {
			return v, e
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO annotation_layers(study_id,layer_id,definition) VALUES(?,?,?) ON CONFLICT DO NOTHING", study, info.Layer.ID, string(raw)); err != nil {
			return v, err
		}
		var def string
		if err = tx.QueryRowContext(ctx, "SELECT definition FROM annotation_layers WHERE study_id=? AND layer_id=?", study, info.Layer.ID).Scan(&def); err != nil {
			return v, err
		}
		if def != string(raw) {
			return v, errdefs.Conflict("layer definition is immutable")
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO annotation_layer_sets(set_id,study_id,layer_id) VALUES(?,?,?)", set.SetID, study, info.Layer.ID); err != nil {
			return v, err
		}
	}
	v, err = snapshot(ctx, tx, set, labels)

	if err != nil {
		return v, err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO annotation_owners VALUES(?,?)", set.SetID, owner)
	return v, err
}
