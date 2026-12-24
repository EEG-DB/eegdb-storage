package storage

import (
	"github.com/EEG-DB/eegdb-storage/internal/db"
	"github.com/EEG-DB/eegdb-storage/internal/meta"
)

type (
	Catalog          = meta.Catalog
	DatabaseIdentity = meta.DatabaseIdentity
	Identifier       = meta.Identifier
	PersonLink       = meta.PersonLink
	Resolution       = meta.Resolution
	PersonDecision   = meta.PersonDecision
	Assignment       = meta.Assignment
)

var (
	ErrCatalogMismatch    = meta.ErrCatalogMismatch
	ErrCatalogUnavailable = meta.ErrCatalogUnavailable
)

// OpenCatalog opens or creates dir/catalog.db. Close it after all participating
// stores. Closing a Store never closes its shared Catalog.
func OpenCatalog(dir string) (*Catalog, error) { return meta.OpenCatalog(dir) }

// OpenWithCatalog binds a new store to catalog or verifies the existing binding.
func OpenWithCatalog(path string, catalog *Catalog) (*Store, error) {
	if catalog == nil {
		return nil, ErrCatalogUnavailable
	}
	return openStore(path, catalog)
}

// Identity returns the persistent database instance and optional shared catalog ID.
func (s *Store) Identity() (DatabaseIdentity, error) {
	return use(s, func(core *db.Database) (DatabaseIdentity, error) { return core.Identity(), nil })
}

// People provides identity operations scoped to a Store. Reviews and merges
// apply to the entire registry. Study lookups only return this store's studies.
type People = meta.People

func (s *Store) People() *People { return s.core.People() }
