package meta

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/EEG-DB/eegdb-storage/internal/errdefs"
	"github.com/EEG-DB/eegdb-storage/internal/sqlite"
)

var (
	ErrCatalogMismatch    = errors.New("database belongs to a different identity registry")
	ErrCatalogUnavailable = errors.New("shared identity catalog unavailable")
)

// An empty CatalogID denotes a standalone database.
type DatabaseIdentity struct {
	InstanceID string `json:"instance_id"`
	CatalogID  string `json:"catalog_id,omitempty"`
}

func (s *Store) Identity() DatabaseIdentity { return s.identity }

// Catalog is owned by the caller, independently of the stores that use it.
type Catalog struct {
	mu   sync.RWMutex
	db   *sqlite.Handle
	id   string
	path string
	file os.FileInfo
}

func OpenCatalog(dir string) (*Catalog, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, errdefs.InvalidArgument("catalog directory is required")
	}
	path, err := filepath.Abs(filepath.Join(dir, "catalog.db"))
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, fmt.Errorf("%w: %w", ErrCatalogUnavailable, err)
	}
	ctx := context.Background()
	db, err := sqlite.Open(ctx, path, sqlite.Options{ForeignKeys: true})
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrCatalogUnavailable, err)
	}
	if err = os.Chmod(path, 0600); err != nil {
		db.Close()
		return nil, fmt.Errorf("%w: secure catalog: %w", ErrCatalogUnavailable, err)
	}
	c := &Catalog{db: db, path: path}
	err = db.Update(ctx, func(tx *sql.Tx) error {
		var version int
		if err := tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
			return err
		}
		switch version {
		case 0:
			var count int
			if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='table'").Scan(&count); err != nil {
				return err
			}
			if count != 0 {
				return errors.New("nonempty unversioned catalog")
			}
			if err := createRegistry(ctx, tx); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "PRAGMA user_version=1"); err != nil {
				return err
			}
		case 1:
			// Verify the existing registry below. Never replace a missing key.
		default:
			return fmt.Errorf("unsupported catalog schema version %d", version)
		}
		return tx.QueryRowContext(ctx, "SELECT registry_id FROM registry WHERE singleton=1 AND length(secret)=32").Scan(&c.id)
	})
	if err == nil {
		c.file, err = os.Stat(path)
	}
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("%w: %w", ErrCatalogUnavailable, err)
	}
	return c, nil
}

func (c *Catalog) ID() string { return c.id }

func (c *Catalog) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.db == nil {
		return nil
	}
	err := c.db.Close()
	c.db = nil
	return err
}

// Called with mu held. A pooled connection may still refer to the unlinked
// file after a directory was moved or a volume was replaced.
func (c *Catalog) check() error {
	if c.db == nil {
		return ErrCatalogUnavailable
	}
	info, err := os.Stat(c.path)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrCatalogUnavailable, err)
	}
	if !os.SameFile(info, c.file) {
		return ErrCatalogMismatch
	}
	return nil
}
