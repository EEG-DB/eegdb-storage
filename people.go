package storage

import (
	"context"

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
type People struct{ store *Store }

func (s *Store) People() People { return People{s} }

// LinkStudy registers a verified issuer and identifier and links an active study.
// An optional hint only proposes candidates for manual review.
func (p People) LinkStudy(ctx context.Context, study, operator string, id Identifier) (PersonLink, error) {
	return use(p.store, func(core *db.Database) (PersonLink, error) { return core.People().LinkStudy(ctx, study, operator, id) })
}

// LookupPerson returns the resolved person, review candidates or unassigned state.
func (p People) LookupPerson(ctx context.Context, study string) (PersonLink, error) {
	return use(p.store, func(core *db.Database) (PersonLink, error) { return core.People().LookupPerson(ctx, study) })
}

// UnlinkStudy removes the assignment only if it still resolves to expected.
func (p People) UnlinkStudy(ctx context.Context, study, expected, operator, reason string) (PersonLink, error) {
	return use(p.store, func(core *db.Database) (PersonLink, error) {
		return core.People().UnlinkStudy(ctx, study, expected, operator, reason)
	})
}

// ResolvePeople records a distinction or merges Other into Person. Both must
// be current roots. The returned decision ID identifies the review.
func (p People) ResolvePeople(ctx context.Context, operator string, res Resolution, merge bool) (string, error) {
	return use(p.store, func(core *db.Database) (string, error) { return core.People().ResolvePeople(ctx, operator, res, merge) })
}

// UndoMerge deactivates one merge, restoring original study memberships.
func (p People) UndoMerge(ctx context.Context, id, operator, reason string) error {
	return useErr(p.store, func(core *db.Database) error { return core.People().UndoMerge(ctx, id, operator, reason) })
}

// PersonHistory lists decisions involving this exact person in creation order.
func (p People) PersonHistory(ctx context.Context, person string) ([]PersonDecision, error) {
	return use(p.store, func(core *db.Database) ([]PersonDecision, error) { return core.People().PersonHistory(ctx, person) })
}

// AssignmentHistory lists original links and corrections for this study.
func (p People) AssignmentHistory(ctx context.Context, study string) ([]Assignment, error) {
	return use(p.store, func(core *db.Database) ([]Assignment, error) { return core.People().AssignmentHistory(ctx, study) })
}

// PersonStudies lists active studies belonging to the resolved person in this store.
func (p People) PersonStudies(ctx context.Context, person string) ([]string, error) {
	return use(p.store, func(core *db.Database) ([]string, error) { return core.People().PersonStudies(ctx, person) })
}
