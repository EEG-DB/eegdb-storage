package meta

import (
	"context"
	"crypto/rand"
	"database/sql"
	"fmt"
	"slices"
)

// ScopedLinks names a group by its first active study in this database.
// No shared identity, hint, keyed digest or registry secret is exported.
type ScopedLinks struct {
	Groups map[string]string `json:"groups"`
	Review []string          `json:"review"`
}

// BackupLinks is called with the database operation lock held exclusively.
func (s *Store) BackupLinks(ctx context.Context, image *Catalog) (*ScopedLinks, error) {
	if image != nil {
		if s.identity.CatalogID != image.ID() {
			return nil, ErrCatalogMismatch
		}
		// The database is exclusively locked by the backup coordinator. Read
		// links from the captured catalog even if another catalog handle writes.
		s = &Store{db: s.db, identity: s.identity, catalog: image}
	}
	if s.catalog == nil {
		return nil, nil
	}
	studies, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	slices.Sort(studies)
	return registryLocked(ctx, s, false, func(r *registryTx) (*ScopedLinks, error) {
		links := &ScopedLinks{Groups: map[string]string{}, Review: []string{}}
		groups := map[string]string{}
		for _, sid := range studies {
			gen, err := r.generation(ctx, sid)
			if err != nil {
				return nil, err
			}
			person, err := r.assignment(ctx, sid, gen)
			if err != nil {
				return nil, err
			}
			link, err := r.link(ctx, sid, person)
			if err != nil {
				return nil, err
			}
			if link.State != "linked" {
				links.Review = append(links.Review, sid)
				continue
			}
			if _, ok := groups[link.PersonID]; !ok {
				groups[link.PersonID] = sid
			}
			links.Groups[sid] = groups[link.PersonID]
		}
		return links, nil
	})
}

// A scoped export partitions every active study into a confirmed group or
// pending review. Check both directions before creating any private identity.
func (links *ScopedLinks) validate(studies []string) error {
	remaining := make(map[string]bool, len(studies))
	for _, id := range studies {
		remaining[id] = true
	}
	for id, group := range links.Groups {
		if !remaining[id] || group == "" || links.Groups[group] != group {
			return fmt.Errorf("invalid identity group for study %q", id)
		}
		delete(remaining, id)
	}
	for _, id := range links.Review {
		if !remaining[id] {
			return fmt.Errorf("invalid or duplicate review for study %q", id)
		}
		delete(remaining, id)
	}
	for id := range remaining {
		return fmt.Errorf("missing identity mapping for study %q", id)
	}
	return nil
}

// Localize is only used on isolated restoration staging files. The caller
// closes the metadata store immediately after this transaction.
func (s *Store) Localize(ctx context.Context, links *ScopedLinks, clone bool) error {
	if s.identity.CatalogID != "" {
		if links == nil {
			return ErrCatalogUnavailable
		}
		studies, err := s.List(ctx)
		if err != nil {
			return err
		}
		if err := links.validate(studies); err != nil {
			return err
		}
	} else if links != nil {
		return fmt.Errorf("unexpected shared identity mapping for standalone database")
	}
	return s.db.Update(ctx, func(tx *sql.Tx) error {
		scope := s.identity.InstanceID
		if clone {
			scope = rand.Text()
		}
		if s.identity.CatalogID != "" {
			if err := createRegistry(ctx, tx); err != nil {
				return err
			}
			people := map[string]string{}
			for sid, group := range links.Groups {
				if people[group] == "" {
					people[group] = rand.Text()
					if _, err := tx.ExecContext(ctx, "INSERT INTO persons(id,digest) VALUES(?,randomblob(32))", people[group]); err != nil {
						return err
					}
				}
				result, err := tx.ExecContext(ctx, "INSERT INTO assignments(scope,study,generation,person,operator) SELECT ?,study_id,generation,?,'standalone restore' FROM studies WHERE study_id=? AND deletion_state='active'", scope, people[group], sid)
				if err != nil {
					return err
				}
				if n, err := result.RowsAffected(); err != nil || n != 1 {
					return fmt.Errorf("invalid identity mapping for %s", sid)
				}
			}
		} else if clone {
			if _, err := tx.ExecContext(ctx, "UPDATE assignments SET scope=? WHERE scope=?", scope, s.identity.InstanceID); err != nil {
				return err
			}
		}
		_, err := tx.ExecContext(ctx, "UPDATE database_identity SET catalog_id='', instance_id=? WHERE singleton=1", scope)
		return err
	})
}

// Snapshot writes a complete SQLite image, including changes in the WAL.
func (c *Catalog) Snapshot(ctx context.Context, path string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.check(); err != nil {
		return err
	}
	_, err := c.db.ExecContext(ctx, "VACUUM INTO ?", path)
	return err
}
