package meta

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/errdefs"
	"maps"
	"slices"
	"sync"
)

// A task's creator adjudicates the submissions and cannot be an annotator.
// Submissions are stored separately so draft/public set APIs never expose them.
type ReviewTask struct {
	ID          string          `json:"task_id"`
	Name        string          `json:"name"`
	Reviewer    string          `json:"reviewer"`
	Status      string          `json:"status"`
	CreatedAt   string          `json:"created_at"`
	Submissions []Submission    `json:"submissions,omitempty"`
	ReviewedAt  string          `json:"reviewed_at,omitempty"`
	Note        string          `json:"note,omitempty"`
	Consensus   json.RawMessage `json:"consensus,omitempty"`
	SetID       string          `json:"set_id,omitempty"`
	Revision    int64           `json:"revision,omitempty"`
}

type Submission struct {
	Annotator   string          `json:"annotator"`
	SubmittedAt string          `json:"submitted_at,omitempty"`
	Labels      json.RawMessage `json:"labels,omitempty"`
}

const reviewSchema = `
CREATE TABLE annotation_owners(set_id TEXT PRIMARY KEY REFERENCES annotation_sets(set_id) ON DELETE CASCADE,owner TEXT NOT NULL);
CREATE TABLE annotation_publications(set_id TEXT NOT NULL,revision INTEGER NOT NULL,published_at TEXT NOT NULL,
 PRIMARY KEY(set_id,revision),FOREIGN KEY(set_id,revision) REFERENCES annotation_revisions(set_id,revision) ON DELETE CASCADE);
CREATE TABLE IF NOT EXISTS annotation_tasks (
        task_id TEXT PRIMARY KEY, study_id TEXT NOT NULL REFERENCES studies(study_id) ON DELETE CASCADE,
        name TEXT NOT NULL, reviewer TEXT NOT NULL, created_at TEXT NOT NULL,
        reviewed_at TEXT NOT NULL DEFAULT '', note TEXT NOT NULL DEFAULT '',
        consensus TEXT, published_set TEXT UNIQUE
    );
    CREATE INDEX IF NOT EXISTS annotation_tasks_scope ON annotation_tasks(study_id);
    CREATE TABLE IF NOT EXISTS annotation_submissions (
        task_id TEXT NOT NULL REFERENCES annotation_tasks(task_id) ON DELETE CASCADE, annotator TEXT NOT NULL,
        submitted_at TEXT NOT NULL DEFAULT '', labels TEXT,
        PRIMARY KEY(task_id,annotator)
    );`

type Reviews struct {
	store        *Store
	operationMu  *sync.RWMutex
	study, actor string
}

func NewReviews(s *Store, mu *sync.RWMutex, study, actor string) Reviews {
	return Reviews{s, mu, study, actor}
}

func reviewOp[T any](ctx context.Context, a Reviews, write bool, fn func(*sql.Tx) (T, error)) (T, error) {
	var value, zero T
	if !validText(a.actor, 128) {
		return zero, errdefs.InvalidArgument("operator required")
	}
	a.operationMu.RLock()
	defer a.operationMu.RUnlock()
	err := a.store.annotationTx(ctx, a.study, "", write, func(tx *sql.Tx, _ domain.AnnotationSet) error {
		var err error
		value, err = fn(tx)
		return err
	})
	if err != nil {
		return zero, err
	}
	return value, nil
}

func (a Reviews) CreateTask(ctx context.Context, name string, annotators []string) (ReviewTask, error) {
	return reviewOp(ctx, a, true, func(tx *sql.Tx) (ReviewTask, error) {
		name = strings.TrimSpace(name)
		if name == "" || len(annotators) < 2 {
			return ReviewTask{}, errdefs.InvalidArgument("a task name and at least two annotators are required")
		}
		seen := map[string]bool{a.actor: true}
		for _, actor := range annotators {
			if !validText(actor, 128) || actor != strings.TrimSpace(actor) || seen[actor] {
				return ReviewTask{}, errdefs.InvalidArgument("reviewer and annotators must be distinct accounts")
			}
			seen[actor] = true
		}
		var err error
		id := rand.Text()
		_, err = tx.ExecContext(ctx, `INSERT INTO annotation_tasks(task_id,study_id,name,reviewer,created_at)
        VALUES(?,?,?,?,?)`, id, a.study, name, a.actor, time.Now().UTC().Format(time.RFC3339Nano))
		if err != nil {
			return ReviewTask{}, err
		}
		for _, actor := range annotators {
			if _, err = tx.ExecContext(ctx, `INSERT INTO annotation_submissions(task_id,annotator) VALUES(?,?)`, id, actor); err != nil {
				return ReviewTask{}, err
			}
		}
		return a.task(ctx, tx, id)
	})
}

const reviewPending = `EXISTS (SELECT 1 FROM annotation_submissions s WHERE s.task_id=t.task_id AND s.submitted_at='')`

const reviewSelect = `SELECT t.task_id,t.name,t.reviewer,t.created_at,COALESCE(t.published_set,''),
    CASE WHEN t.published_set IS NOT NULL THEN 'published'
        WHEN t.reviewed_at<>'' THEN 'reviewed'
        WHEN ` + reviewPending + ` THEN 'collecting' ELSE 'ready' END
    FROM annotation_tasks t WHERE t.study_id=? AND
    (t.reviewer=? OR EXISTS(SELECT 1 FROM annotation_submissions s WHERE s.task_id=t.task_id AND s.annotator=?))`

func (a Reviews) Tasks(ctx context.Context) ([]ReviewTask, error) {
	return reviewOp(ctx, a, false, func(tx *sql.Tx) ([]ReviewTask, error) {
		rows, err := tx.QueryContext(ctx, reviewSelect+` ORDER BY t.created_at DESC, t.task_id`, a.study, a.actor, a.actor)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		tasks := []ReviewTask{}
		for rows.Next() {
			var task ReviewTask
			if err := task.scan(rows); err != nil {
				return nil, err
			}
			tasks = append(tasks, task)
		}
		return tasks, rows.Err()
	})
}

func (t *ReviewTask) scan(row interface{ Scan(...any) error }) error {
	err := row.Scan(&t.ID, &t.Name, &t.Reviewer, &t.CreatedAt, &t.SetID, &t.Status)
	if t.SetID != "" {
		t.Revision = 1
	}
	return err
}

// Task filters submissions in SQL. Annotators see only their own work even
// after publication. The reviewer sees labels only after all have submitted.
func (a Reviews) Task(ctx context.Context, id string) (ReviewTask, error) {
	return reviewOp(ctx, a, false, func(tx *sql.Tx) (ReviewTask, error) {
		return a.task(ctx, tx, id)
	})
}
func (a Reviews) task(ctx context.Context, tx *sql.Tx, id string) (ReviewTask, error) {
	var err error
	var task ReviewTask
	err = task.scan(tx.QueryRowContext(ctx, reviewSelect+` AND t.task_id=?`, a.study, a.actor, a.actor, id))
	if errors.Is(err, sql.ErrNoRows) {
		return task, errdefs.NotFound("annotation task", id)
	}
	if err != nil {
		return task, err
	}
	reviewer := task.Reviewer == a.actor
	if reviewer && (task.Status == "reviewed" || task.Status == "published") {
		var labels string
		err = tx.QueryRowContext(ctx, `SELECT reviewed_at,note,consensus FROM annotation_tasks WHERE task_id=?`, id).
			Scan(&task.ReviewedAt, &task.Note, &labels)
		if err != nil {
			return task, err
		}
		task.Consensus = json.RawMessage(labels)
	}
	rows, err := tx.QueryContext(ctx, `SELECT annotator,submitted_at,
        CASE WHEN ? OR annotator=? THEN COALESCE(labels,'') ELSE '' END
        FROM annotation_submissions WHERE task_id=? AND (? OR annotator=?) ORDER BY annotator`,
		reviewer && task.Status != "collecting", a.actor, id, reviewer, a.actor)
	if err != nil {
		return task, err
	}
	defer rows.Close()
	for rows.Next() {
		var sub Submission
		var labels string
		if err := rows.Scan(&sub.Annotator, &sub.SubmittedAt, &labels); err != nil {
			return task, err
		}
		if labels != "" {
			sub.Labels = json.RawMessage(labels)
		}
		task.Submissions = append(task.Submissions, sub)
	}
	return task, rows.Err()
}

// SubmitLabels permits exactly one submission per assigned account.
func (a Reviews) SubmitLabels(ctx context.Context, id string, labels []domain.Annotation) (Submission, error) {
	return reviewOp(ctx, a, true, func(tx *sql.Tx) (Submission, error) {
		raw, err := encodeLabels(ctx, tx, a.study, labels)
		if err != nil {
			return Submission{}, err
		}
		sub := Submission{Annotator: a.actor, SubmittedAt: time.Now().UTC().Format(time.RFC3339Nano), Labels: raw}
		res, err := tx.ExecContext(ctx, `UPDATE annotation_submissions SET submitted_at=?,labels=?
        WHERE task_id=? AND annotator=? AND submitted_at='' AND EXISTS (
            SELECT 1 FROM annotation_tasks t WHERE t.task_id=? AND t.study_id=? AND t.reviewed_at=''
        )`, sub.SubmittedAt, string(raw), id, a.actor, id, a.study)
		if err != nil {
			return Submission{}, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return Submission{}, err
		}
		if n == 0 {
			return Submission{}, errdefs.Conflict("assignment unavailable or already submitted")
		}
		return sub, nil
	})
}

// ReviewLabels makes a one-time, explicit human decision. Empty consensus
// labels mean that the reviewer found no matching intervals.
func (a Reviews) ReviewLabels(ctx context.Context, id, note string, labels []domain.Annotation) (ReviewTask, error) {
	return reviewOp(ctx, a, true, func(tx *sql.Tx) (ReviewTask, error) {
		note = strings.TrimSpace(note)
		if note == "" {
			return ReviewTask{}, errdefs.InvalidArgument("review note is required")
		}
		raw, err := encodeLabels(ctx, tx, a.study, labels)
		if err != nil {
			return ReviewTask{}, err
		}
		res, err := tx.ExecContext(ctx, `UPDATE annotation_tasks AS t SET reviewed_at=?,note=?,consensus=?
        WHERE task_id=? AND study_id=? AND reviewer=? AND reviewed_at='' AND NOT `+reviewPending,
			time.Now().UTC().Format(time.RFC3339Nano), note, string(raw), id, a.study, a.actor)
		if err != nil {
			return ReviewTask{}, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return ReviewTask{}, err
		}
		if n == 0 {
			return ReviewTask{}, errdefs.Conflict("review unavailable, incomplete or already decided")
		}
		return a.task(ctx, tx, id)
	})
}

// PublishConsensus snapshots the immutable review decision. Registration,
// task linkage and visibility commit together in the study database.
func (a Reviews) PublishConsensus(ctx context.Context, id string) (AnnotationVersion, error) {
	return reviewOp(ctx, a, true, func(tx *sql.Tx) (AnnotationVersion, error) {
		var name, raw string
		err := tx.QueryRowContext(ctx, `SELECT name,consensus FROM annotation_tasks
 WHERE task_id=? AND study_id=? AND reviewer=? AND reviewed_at<>'' AND published_set IS NULL`, id, a.study, a.actor).Scan(&name, &raw)
		if errors.Is(err, sql.ErrNoRows) {
			return AnnotationVersion{}, errdefs.Conflict("consensus unavailable, unreviewed or already published")
		}
		if err != nil {
			return AnnotationVersion{}, err
		}
		var labels []domain.Annotation
		if err = json.Unmarshal([]byte(raw), &labels); err != nil {
			return AnnotationVersion{}, err
		}
		return a.create(ctx, tx, name, labels, id, nil)
	})
}

type AnnotationVersion struct {
	Layer          *domain.AnnotationLayer `json:"layer,omitempty"`
	SetID          string                  `json:"set_id"`
	Revision       int64                   `json:"revision"`
	SignalRevision int64                   `json:"signal_revision"`
	Name           string                  `json:"name"`
	Owner          string                  `json:"owner"`
	CreatedAt      string                  `json:"created_at"`
	PublishedAt    string                  `json:"published_at,omitempty"`
	Labels         json.RawMessage         `json:"labels,omitempty"`
}

func encodeLabels(ctx context.Context, tx *sql.Tx, study string, labels []domain.Annotation) (json.RawMessage, error) {
	channels, err := loadStudyChannels(ctx, tx, study)
	if err != nil {
		return nil, err
	}
	normalized, err := domain.NormalizeAnnotations(labels, channels)
	if err != nil {
		return nil, err
	}
	return MarshalLabels(normalized)
}

// Protobuf v1 carries free text in attributes. Use the same representation
// for HTTP, task submissions, and frozen manifests without mutating Storage.
func MarshalLabels(labels []domain.Annotation) (json.RawMessage, error) {
	var copied bool
	for i, l := range labels {
		if l.Description == "" {
			continue
		}
		if !copied {
			labels = slices.Clone(labels)
			copied = true
		}
		attrs := map[string]string{"description": l.Description}
		maps.Copy(attrs, l.Attributes)
		labels[i].Attributes = attrs
		labels[i].Description = ""
	}
	return json.Marshal(labels)
}

func version(r domain.AnnotationRevision, owner, published string) (AnnotationVersion, error) {
	v := AnnotationVersion{Layer: r.Layer, SetID: r.SetID, Revision: r.Revision, SignalRevision: r.SignalRevision, Name: r.Name, CreatedAt: r.CreatedAt, Owner: owner, PublishedAt: published}
	if r.Labels != nil {
		raw, err := MarshalLabels(r.Labels)
		if err != nil {
			return v, err
		}
		v.Labels = raw
	}
	return v, nil
}

func (a Reviews) Create(ctx context.Context, name string, labels []domain.Annotation) (AnnotationVersion, error) {
	return a.CreateInLayer(ctx, name, labels, nil)
}
func (a Reviews) CreateInLayer(ctx context.Context, name string, labels []domain.Annotation, layer *domain.AnnotationLayer) (AnnotationVersion, error) {
	return reviewOp(ctx, a, true, func(tx *sql.Tx) (AnnotationVersion, error) {
		return a.create(ctx, tx, name, labels, "", layer)
	})
}
func (a Reviews) create(ctx context.Context, tx *sql.Tx, name string, labels []domain.Annotation, task string, layer *domain.AnnotationLayer) (AnnotationVersion, error) {
	r, err := createSetTx(ctx, tx, a.study, domain.AnnotationSetInfo{Name: name, Layer: layer}, labels, a.actor)
	if err != nil {
		return AnnotationVersion{}, err
	}
	if task == "" {
		return version(r, a.actor, "")
	}
	res, err := tx.ExecContext(ctx, "UPDATE annotation_tasks SET published_set=? WHERE task_id=? AND reviewer=? AND study_id=? AND reviewed_at<>'' AND published_set IS NULL", r.SetID, task, a.actor, a.study)
	if err != nil {
		return AnnotationVersion{}, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return AnnotationVersion{}, err
	} else if n != 1 {
		return AnnotationVersion{}, errdefs.Conflict("consensus already published")
	}
	return a.publish(ctx, tx, r)
}

func (a Reviews) owned(ctx context.Context, tx *sql.Tx, id string, base int64) (domain.AnnotationSet, error) {
	if id == "" || base <= 0 {
		return domain.AnnotationSet{}, errdefs.InvalidArgument("set ID and positive revision required")
	}
	set, err := readSet(tx.QueryRowContext(ctx, setSelect+" AND set_id=? AND EXISTS(SELECT 1 FROM annotation_owners WHERE set_id=? AND owner=?)", a.study, id, id, a.actor))
	if err != nil {
		return set, projectionNotFound(err, "annotation set", id)
	}
	if set.Revision != base {
		return set, errdefs.Conflict("stale annotation revision")
	}
	var consensus bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM annotation_tasks WHERE published_set=?)", id).Scan(&consensus); err != nil {
		return set, err
	}
	if consensus {
		return set, errdefs.Conflict("published consensus is immutable")
	}
	return set, nil
}
func (a Reviews) Revise(ctx context.Context, id string, base int64, labels []domain.Annotation) (AnnotationVersion, error) {
	return reviewOp(ctx, a, true, func(tx *sql.Tx) (AnnotationVersion, error) {
		if labels == nil {
			return AnnotationVersion{}, errdefs.InvalidArgument("labels must be an array")
		}
		set, err := a.owned(ctx, tx, id, base)
		if err != nil {
			return AnnotationVersion{}, err
		}
		r, err := snapshot(ctx, tx, set, labels)
		if err != nil {
			return AnnotationVersion{}, err
		}
		return version(r, a.actor, "")
	})
}
func (a Reviews) Publish(ctx context.Context, id string, revision int64) (AnnotationVersion, error) {
	return reviewOp(ctx, a, true, func(tx *sql.Tx) (AnnotationVersion, error) {
		if _, err := a.owned(ctx, tx, id, revision); err != nil {
			return AnnotationVersion{}, err
		}
		r, err := readRevision(ctx, tx, id, revision)
		if err != nil {
			return AnnotationVersion{}, err
		}
		return a.publish(ctx, tx, r)
	})
}
func (a Reviews) publish(ctx context.Context, tx *sql.Tx, r domain.AnnotationRevision) (AnnotationVersion, error) {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	res, err := tx.ExecContext(ctx, "INSERT INTO annotation_publications VALUES(?,?,?) ON CONFLICT DO NOTHING", r.SetID, r.Revision, now)
	if err != nil {
		return AnnotationVersion{}, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return AnnotationVersion{}, err
	}
	if n == 0 {
		return AnnotationVersion{}, errdefs.Conflict("already published annotation revision")
	}
	return version(r, a.actor, now)
}

const visibleRevisions = `SELECT r.set_id,r.revision,r.created_at,r.signal_revision,r.metadata,o.owner,coalesce(p.published_at,'')
 FROM annotation_revisions r JOIN annotation_sets s USING(set_id) JOIN annotation_owners o USING(set_id)
 LEFT JOIN annotation_publications p ON p.set_id=r.set_id AND p.revision=r.revision
 WHERE s.study_id=? AND (o.owner=? OR p.revision IS NOT NULL)`

func (a Reviews) Version(ctx context.Context, id string, revision int64) (AnnotationVersion, error) {
	return reviewOp(ctx, a, false, func(tx *sql.Tx) (AnnotationVersion, error) {
		var owner, published, info, created, set string
		var rev int64
		var signalRevision int64
		err := tx.QueryRowContext(ctx, visibleRevisions+" AND r.set_id=? AND (?=0 OR r.revision=?) ORDER BY r.revision DESC LIMIT 1", a.study, a.actor, id, revision, revision).Scan(&set, &rev, &created, &signalRevision, &info, &owner, &published)
		if err != nil {
			return AnnotationVersion{}, projectionNotFound(err, "annotation version", id)
		}
		r, err := readRevision(ctx, tx, id, rev)
		if err != nil {
			return AnnotationVersion{}, err
		}
		r.SignalRevision = signalRevision
		return version(r, owner, published)
	})
}

func (a Reviews) History(ctx context.Context, id string) ([]AnnotationVersion, error) {
	return reviewOp(ctx, a, false, func(tx *sql.Tx) ([]AnnotationVersion, error) {
		rows, err := tx.QueryContext(ctx, visibleRevisions+" AND (?='' OR r.set_id=?) ORDER BY r.set_id,r.revision DESC", a.study, a.actor, id, id)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := []AnnotationVersion{}
		for rows.Next() {
			var r domain.AnnotationRevision
			var info, owner, published string
			if err := rows.Scan(&r.SetID, &r.Revision, &r.CreatedAt, &r.SignalRevision, &info, &owner, &published); err != nil {
				return nil, err
			}
			if err := json.Unmarshal([]byte(info), &r.AnnotationSetInfo); err != nil {
				return nil, err
			}
			v, err := version(r, owner, published)
			if err != nil {
				return nil, err
			}
			out = append(out, v)
		}
		return out, rows.Err()
	})
}
