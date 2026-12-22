package meta

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/EEG-DB/eegdb-storage/internal/errdefs"
)

const registrySchema = `
CREATE TABLE registry (
 singleton INTEGER PRIMARY KEY CHECK(singleton=1), registry_id TEXT NOT NULL CHECK(length(registry_id)>0),
 secret BLOB NOT NULL CHECK(length(secret)=32)
);
CREATE TABLE persons (
 id TEXT PRIMARY KEY NOT NULL, digest BLOB UNIQUE NOT NULL, hint BLOB
);
CREATE INDEX person_hint ON persons(hint);
CREATE TABLE assignments (
 scope TEXT NOT NULL, study TEXT NOT NULL, generation TEXT NOT NULL,
 person TEXT NOT NULL REFERENCES persons(id), operator TEXT NOT NULL,
 created TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
 removed_by TEXT, reason TEXT, removed TEXT
);
CREATE UNIQUE INDEX current_assignment ON assignments(scope,study,generation) WHERE removed IS NULL;
CREATE INDEX person_assignments ON assignments(scope,person) WHERE removed IS NULL;
CREATE TABLE decisions (
 id TEXT PRIMARY KEY NOT NULL, parent TEXT NOT NULL REFERENCES persons(id),
 member TEXT NOT NULL REFERENCES persons(id), merged INTEGER NOT NULL,
 reason TEXT NOT NULL, operator TEXT NOT NULL, created TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
 undone_by TEXT, undo_reason TEXT, undone TEXT
);
CREATE UNIQUE INDEX active_parent ON decisions(member) WHERE merged=1 AND undone IS NULL;
CREATE INDEX active_children ON decisions(parent) WHERE merged=1 AND undone IS NULL;
CREATE INDEX active_distinctions ON decisions(parent,member) WHERE merged=0 AND undone IS NULL;
CREATE VIEW person_edges AS SELECT parent, member FROM decisions WHERE merged=1 AND undone IS NULL;
`

func createRegistry(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, registrySchema); err != nil {
		return err
	}
	var key [32]byte
	rand.Read(key[:])
	_, err := tx.ExecContext(ctx, "INSERT INTO registry(singleton, registry_id, secret) VALUES(1,?,?)", rand.Text(), key[:])
	return err
}

type People struct {
	store       *Store
	operationMu *sync.RWMutex
}

func NewPeople(store *Store, mu *sync.RWMutex) *People { return &People{store, mu} }

type Identifier struct {
	Issuer string `json:"issuer"`
	Value  string `json:"identifier"`
	Hint   string `json:"match_hint,omitempty"`
}

type PersonLink struct {
	StudyID    string   `json:"study_id"`
	PersonID   string   `json:"person_id,omitempty"`
	State      string   `json:"state"`
	Candidates []string `json:"candidates,omitempty"`
}

type Resolution struct {
	Person string `json:"person_id"`
	Other  string `json:"other_id"`
	Reason string `json:"reason"`
}

type PersonDecision struct {
	ID string `json:"decision_id"`
	Resolution
	Merged     bool   `json:"merged"`
	Operator   string `json:"operator"`
	Created    string `json:"created"`
	UndoneBy   string `json:"undone_by,omitempty"`
	UndoReason string `json:"undo_reason,omitempty"`
	Undone     string `json:"undone,omitempty"`
}

type Assignment struct {
	PersonID  string `json:"person_id"`
	Operator  string `json:"operator"`
	Created   string `json:"created"`
	RemovedBy string `json:"removed_by,omitempty"`
	Reason    string `json:"reason,omitempty"`
	Removed   string `json:"removed,omitempty"`
}

type registryTx struct {
	*sql.Tx
	studies studyExecutor
	scope   string
	key     []byte
}

// Hold the study lifecycle lock through commit. Never acquire a second
// connection from the same pool when reading a standalone study.
func registryOp[T any](ctx context.Context, p *People, write bool, fn func(*registryTx) (T, error)) (T, error) {
	var zero T
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	p.operationMu.RLock()
	defer p.operationMu.RUnlock()
	return registryLocked(ctx, p.store, write, fn)
}

// Caller holds the database operation lock, exclusively for publication.
func registryLocked[T any](ctx context.Context, s *Store, write bool, fn func(*registryTx) (T, error)) (T, error) {
	var zero, result T
	if write && s.identity.CatalogID == "" {
		s.mu.Lock()
		defer s.mu.Unlock()
	} else {
		s.mu.RLock()
		defer s.mu.RUnlock()
	}
	if s.closed {
		return zero, errdefs.ErrClosed
	}
	db := s.db
	if s.identity.CatalogID != "" {
		c := s.catalog
		if c == nil {
			return zero, ErrCatalogUnavailable
		}
		c.mu.RLock()
		defer c.mu.RUnlock()
		if err := c.check(); err != nil {
			return zero, err
		}
		db = c.db
	}
	run := db.View
	if write {
		run = db.Update
	}
	err := run(ctx, func(tx *sql.Tx) error {
		// Reserve the SQLite writer before reading, even across catalog handles.
		if write {
			if _, err := tx.ExecContext(ctx, "UPDATE registry SET singleton=singleton WHERE 0"); err != nil {
				return err
			}
		}
		r := &registryTx{Tx: tx, studies: tx, scope: s.identity.InstanceID}
		if s.catalog != nil {
			r.studies = s.db
		}
		var id string
		if err := tx.QueryRowContext(ctx, "SELECT registry_id,secret FROM registry WHERE singleton=1 AND length(secret)=32").Scan(&id, &r.key); err != nil {
			if s.catalog != nil {
				return fmt.Errorf("%w: read registry: %w", ErrCatalogUnavailable, err)
			}
			return fmt.Errorf("read identity registry: %w", err)
		}
		if s.catalog != nil && id != s.identity.CatalogID {
			return ErrCatalogMismatch
		}
		var err error
		result, err = fn(r)
		return err
	})
	if err != nil {
		return zero, err
	}
	return result, nil
}

func (r *registryTx) generation(ctx context.Context, study string) (string, error) {
	var generation string
	err := r.studies.QueryRowContext(ctx, "SELECT generation FROM studies WHERE study_id=? AND deletion_state='active'", study).Scan(&generation)
	if errors.Is(err, sql.ErrNoRows) {
		return "", errdefs.NotFound("study", study)
	}
	return generation, err
}

func validText(s string, limit int) bool {
	return strings.TrimSpace(s) != "" && len(s) <= limit && utf8.ValidString(s)
}

func tag(secret []byte, parts ...string) []byte {
	mac := hmac.New(sha256.New, secret)
	_ = json.NewEncoder(mac).Encode(parts)
	return mac.Sum(nil)
}

// LinkStudy registers a verified issuer and identifier and links an active study.
// An optional hint only proposes candidates for manual review.
func (p *People) LinkStudy(ctx context.Context, study, operator string, id Identifier) (PersonLink, error) {
	id.Issuer = strings.TrimSpace(id.Issuer)
	id.Value = strings.TrimSpace(id.Value)
	id.Hint = strings.TrimSpace(id.Hint)
	if !validText(operator, 128) || !validText(id.Issuer, 128) || !validText(id.Value, 512) || len(id.Hint) > 512 || !utf8.ValidString(id.Hint) {
		return PersonLink{}, errdefs.InvalidArgument("operator and trusted issuer (128 bytes each), identifier and optional hint (512 bytes each) required")
	}
	return registryOp(ctx, p, true, func(r *registryTx) (PersonLink, error) {
		gen, err := r.generation(ctx, study)
		if err != nil {
			return PersonLink{}, err
		}
		var hint []byte
		if id.Hint != "" {
			hint = tag(r.key, "hint", id.Hint)
		}
		digest := tag(r.key, "id", id.Issuer, id.Value)
		if _, err = r.ExecContext(ctx, `INSERT INTO persons(id,digest,hint) VALUES(?,?,?) ON CONFLICT(digest) DO NOTHING`, rand.Text(), digest, hint); err != nil {
			return PersonLink{}, err
		}
		var person string
		if err = r.QueryRowContext(ctx, "SELECT id FROM persons WHERE digest=?", digest).Scan(&person); err != nil {
			return PersonLink{}, err
		}
		// Keep the original person even when merged so undo restores membership.
		if _, err = r.ExecContext(ctx, `INSERT INTO assignments(scope,study,generation,person,operator) VALUES(?,?,?,?,?) ON CONFLICT DO NOTHING`, r.scope, study, gen, person, operator); err != nil {
			return PersonLink{}, err
		}
		prior, err := r.assignment(ctx, study, gen)
		if err != nil {
			return PersonLink{}, err
		}
		if prior != person {
			return PersonLink{}, errdefs.Conflict("study already linked to another identifier")
		}
		return r.link(ctx, study, person)
	})
}

func (r *registryTx) assignment(ctx context.Context, study, gen string) (string, error) {
	var person string
	err := r.QueryRowContext(ctx, "SELECT person FROM assignments WHERE scope=? AND study=? AND generation=? AND removed IS NULL", r.scope, study, gen).Scan(&person)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return person, err
}

// LookupPerson returns the resolved person, review candidates or unassigned state.
func (p *People) LookupPerson(ctx context.Context, study string) (PersonLink, error) {
	return registryOp(ctx, p, false, func(r *registryTx) (PersonLink, error) {
		gen, err := r.generation(ctx, study)
		if err != nil {
			return PersonLink{}, err
		}
		person, err := r.assignment(ctx, study, gen)
		if err != nil {
			return PersonLink{}, err
		}
		return r.link(ctx, study, person)
	})
}

// UnlinkStudy removes the assignment only if it still resolves to expected.
func (p *People) UnlinkStudy(ctx context.Context, study, expected, operator, reason string) (PersonLink, error) {
	if expected == "" || !validText(operator, 128) || !validText(reason, 512) {
		return PersonLink{}, errdefs.InvalidArgument("current person ID, operator and correction reason required")
	}
	return registryOp(ctx, p, true, func(r *registryTx) (PersonLink, error) {
		gen, err := r.generation(ctx, study)
		if err != nil {
			return PersonLink{}, err
		}
		person, err := r.assignment(ctx, study, gen)
		if err != nil {
			return PersonLink{}, err
		}
		if person != "" {
			person, err = r.root(ctx, person)
			if err != nil {
				return PersonLink{}, err
			}
		}
		if person != expected {
			return PersonLink{}, errdefs.Conflict("refresh the current person assignment before correcting it")
		}
		_, err = r.ExecContext(ctx, `UPDATE assignments SET removed=CURRENT_TIMESTAMP,removed_by=?,reason=?
       WHERE scope=? AND study=? AND generation=? AND removed IS NULL`, operator, reason, r.scope, study, gen)
		return PersonLink{StudyID: study, State: "unassigned"}, err
	})
}

// Active merges form a forest. Resolve at read time without rewriting links.
func (r *registryTx) root(ctx context.Context, id string) (string, error) {
	var root string
	err := r.QueryRowContext(ctx, `WITH RECURSIVE chain(id) AS (
   SELECT id FROM persons WHERE id=?
   UNION SELECT parent FROM person_edges JOIN chain ON member=id
 ) SELECT id FROM chain WHERE NOT EXISTS (SELECT 1 FROM person_edges WHERE member=id)`, id).Scan(&root)
	if errors.Is(err, sql.ErrNoRows) {
		return "", errdefs.NotFound("person", id)
	}
	return root, err
}

const familySQL = `WITH RECURSIVE family(id) AS (
 SELECT ? UNION SELECT member FROM person_edges JOIN family ON parent=id
) `

func (r *registryTx) link(ctx context.Context, study, person string) (PersonLink, error) {
	result := PersonLink{StudyID: study, State: "unassigned"}
	if person == "" {
		return result, nil
	}
	root, err := r.root(ctx, person)
	if err != nil {
		return result, err
	}
	result.PersonID = root
	result.State = "linked"
	rows, err := r.QueryContext(ctx, familySQL+`, candidates(id) AS (
   SELECT id FROM persons WHERE hint IN (SELECT hint FROM persons JOIN family USING(id) WHERE hint IS NOT NULL)
   UNION SELECT parent FROM person_edges JOIN candidates ON member=id
 ) SELECT c.id FROM candidates c WHERE c.id!=?
 AND NOT EXISTS(SELECT 1 FROM person_edges WHERE member=c.id)
 AND NOT EXISTS(SELECT 1 FROM decisions WHERE merged=0 AND undone IS NULL AND
    ((parent=? AND member=c.id) OR (parent=c.id AND member=?))) ORDER BY c.id`, root, root, root, root)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return result, err
		}
		result.Candidates = append(result.Candidates, id)
		result.State = "needs_review"
	}
	return result, rows.Err()
}

// ResolvePeople records a distinction or merges Other into Person. Both must
// be current roots. The returned decision ID identifies the review.
func (p *People) ResolvePeople(ctx context.Context, operator string, res Resolution, merge bool) (string, error) {
	if !validText(operator, 128) || res.Person == "" || res.Other == "" || res.Person == res.Other || !validText(res.Reason, 512) {
		return "", errdefs.InvalidArgument("operator, two different person IDs and a reason required")
	}
	return registryOp(ctx, p, true, func(r *registryTx) (string, error) {
		for _, id := range []string{res.Person, res.Other} {
			root, err := r.root(ctx, id)
			if err != nil {
				return "", err
			}
			if root != id {
				return "", errdefs.Conflict("refresh the person IDs before reviewing")
			}
		}
		// Supersede an earlier distinction without erasing the audit trail.
		if _, err := r.ExecContext(ctx, `UPDATE decisions SET undone=CURRENT_TIMESTAMP,undone_by=?,undo_reason=?
       WHERE merged=0 AND undone IS NULL AND ((parent=? AND member=?) OR (parent=? AND member=?))`, operator, res.Reason, res.Person, res.Other, res.Other, res.Person); err != nil {
			return "", err
		}
		id := rand.Text()
		_, err := r.ExecContext(ctx, `INSERT INTO decisions(id,parent,member,merged,reason,operator) VALUES(?,?,?,?,?,?)`, id, res.Person, res.Other, merge, res.Reason, operator)
		return id, err
	})
}

// UndoMerge deactivates one merge, restoring original study memberships.
func (p *People) UndoMerge(ctx context.Context, id, operator, reason string) error {
	if id == "" || !validText(operator, 128) || !validText(reason, 512) {
		return errdefs.InvalidArgument("merge ID, operator and reason required")
	}
	_, err := registryOp(ctx, p, true, func(r *registryTx) (struct{}, error) {
		result, err := r.ExecContext(ctx, `UPDATE decisions SET undone=CURRENT_TIMESTAMP,undone_by=?,undo_reason=?
       WHERE id=? AND merged=1 AND undone IS NULL`, operator, reason, id)
		if err != nil {
			return struct{}{}, err
		}
		n, err := result.RowsAffected()
		if err == nil && n == 0 {
			return struct{}{}, errdefs.Conflict("merge is not active")
		}
		return struct{}{}, err
	})
	return err
}

// PersonHistory lists decisions involving this exact person in creation order.
func (p *People) PersonHistory(ctx context.Context, person string) ([]PersonDecision, error) {
	return registryOp(ctx, p, false, func(r *registryTx) ([]PersonDecision, error) {
		rows, err := r.QueryContext(ctx, `SELECT id,parent,member,reason,merged,operator,created,coalesce(undone_by,''),coalesce(undo_reason,''),coalesce(undone,'')
      FROM decisions WHERE parent=? OR member=? ORDER BY rowid`, person, person)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		history := []PersonDecision{}
		for rows.Next() {
			var d PersonDecision
			if err := rows.Scan(&d.ID, &d.Person, &d.Other, &d.Reason, &d.Merged, &d.Operator, &d.Created, &d.UndoneBy, &d.UndoReason, &d.Undone); err != nil {
				return nil, err
			}
			history = append(history, d)
		}
		return history, rows.Err()
	})
}

// AssignmentHistory lists original links and corrections for this study.
func (p *People) AssignmentHistory(ctx context.Context, study string) ([]Assignment, error) {
	return registryOp(ctx, p, false, func(r *registryTx) ([]Assignment, error) {
		gen, err := r.generation(ctx, study)
		if err != nil {
			return nil, err
		}
		rows, err := r.QueryContext(ctx, `SELECT person,operator,created,coalesce(removed_by,''),coalesce(reason,''),coalesce(removed,'')
      FROM assignments WHERE scope=? AND study=? AND generation=? ORDER BY rowid`, r.scope, study, gen)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		history := []Assignment{}
		for rows.Next() {
			var a Assignment
			if err := rows.Scan(&a.PersonID, &a.Operator, &a.Created, &a.RemovedBy, &a.Reason, &a.Removed); err != nil {
				return nil, err
			}
			history = append(history, a)
		}
		return history, rows.Err()
	})
}

// PersonStudies lists active studies belonging to the resolved person in this store.
func (p *People) PersonStudies(ctx context.Context, person string) ([]string, error) {
	return registryOp(ctx, p, false, func(r *registryTx) ([]string, error) {
		root, err := r.root(ctx, person)
		if err != nil {
			return nil, err
		}
		rows, err := r.QueryContext(ctx, familySQL+`SELECT study,generation FROM assignments
       WHERE scope=? AND removed IS NULL AND person IN (SELECT id FROM family) ORDER BY study`, root, r.scope)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		studies := []string{}
		for rows.Next() {
			var study, gen string
			if err := rows.Scan(&study, &gen); err != nil {
				return nil, err
			}
			current, err := r.generation(ctx, study)
			if errors.Is(err, errdefs.ErrNotFound) {
				continue
			}
			if err != nil {
				return nil, err
			}
			if gen == current {
				studies = append(studies, study)
			}
		}
		return studies, rows.Err()
	})
}
