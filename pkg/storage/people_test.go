package storage_test

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"

	storage "github.com/EEG-DB/eegdb-storage/pkg/storage"
	"github.com/stretchr/testify/require"
)

func openRegistry(t *testing.T, dir string) *storage.Catalog {
	t.Helper()
	c, err := storage.OpenCatalog(dir)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, c.Close()) })
	return c
}

func openStudyStore(t *testing.T, path string, c *storage.Catalog, ids ...string) *storage.Store {
	t.Helper()
	var s *storage.Store
	var err error
	if c == nil {
		s, err = storage.Open(path)
	} else {
		s, err = storage.OpenWithCatalog(path, c)
	}
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, s.Close()) })
	for _, id := range ids {
		require.NoError(t, s.CreateStudy(t.Context(), &storage.Study{StudyID: id}))
	}
	return s
}

func TestRegistryInstanceAndOutage(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	catPath := filepath.Join(dir, "catalog")
	c := openRegistry(t, catPath)
	path := filepath.Join(dir, "study")
	s := openStudyStore(t, path, c, "one")
	identity, err := s.Identity()
	require.NoError(t, err)
	require.NotEmpty(t, identity.InstanceID)
	require.Equal(t, c.ID(), identity.CatalogID)
	id := storage.Identifier{Issuer: "site", Value: "42"}
	first, err := s.People().LinkStudy(ctx, "one", "op", id)
	require.NoError(t, err)
	require.NoError(t, c.Close())
	_, err = s.People().LookupPerson(ctx, "one")
	require.ErrorIs(t, err, storage.ErrCatalogUnavailable)
	_, err = s.People().LinkStudy(ctx, "one", "op", id)
	require.ErrorIs(t, err, storage.ErrCatalogUnavailable)
	_, err = s.GetStudy(ctx, "one")
	require.NoError(t, err)
	require.NoError(t, s.Close())
	moved := filepath.Join(dir, "moved")
	require.NoError(t, os.Rename(path, moved))
	offline := openStudyStore(t, moved, nil)
	got, err := offline.Identity()
	require.NoError(t, err)
	require.Equal(t, identity, got)
	_, err = offline.People().PersonStudies(ctx, first.PersonID)
	require.ErrorIs(t, err, storage.ErrCatalogUnavailable)
	_, err = offline.People().LinkStudy(ctx, "one", "op", id)
	require.ErrorIs(t, err, storage.ErrCatalogUnavailable)
	require.NoError(t, offline.Close())
	_, err = storage.OpenWithCatalog(moved, openRegistry(t, t.TempDir()))
	require.ErrorIs(t, err, storage.ErrCatalogMismatch)
	_, err = storage.OpenWithCatalog(moved, nil)
	require.ErrorIs(t, err, storage.ErrCatalogUnavailable)
	c = openRegistry(t, catPath)
	reopened := openStudyStore(t, moved, c)
	link, err := reopened.People().LookupPerson(ctx, "one")
	require.NoError(t, err)
	require.Equal(t, first, link)
	require.NoError(t, reopened.Close())
	fresh := openStudyStore(t, path, c, "one")
	newID, err := fresh.Identity()
	require.NoError(t, err)
	require.NotEqual(t, identity.InstanceID, newID.InstanceID)
	link, err = fresh.People().LookupPerson(ctx, "one")
	require.NoError(t, err)
	require.Equal(t, "unassigned", link.State)
	require.NoError(t, os.Rename(catPath, filepath.Join(dir, "offline")))
	_, err = fresh.People().PersonHistory(ctx, first.PersonID)
	require.ErrorIs(t, err, storage.ErrCatalogUnavailable)
	require.NoError(t, os.Rename(filepath.Join(dir, "offline"), catPath))
}

func TestRegistryReviewAndUndoAcrossStores(t *testing.T) {
	ctx := t.Context()
	c := openRegistry(t, t.TempDir())
	a := openStudyStore(t, t.TempDir(), c, "one", "two", "three")
	b := openStudyStore(t, t.TempDir(), c, "one", "private")
	link := func(s *storage.Store, study, issuer string) storage.PersonLink {
		l, err := s.People().LinkStudy(ctx, study, "op", storage.Identifier{Issuer: issuer, Value: "42", Hint: "weak"})
		require.NoError(t, err)
		return l
	}
	first := link(a, "one", "A")
	require.Equal(t, first.PersonID, link(a, "two", "A").PersonID)
	second := link(b, "one", "B")
	require.Equal(t, "needs_review", second.State)
	require.Equal(t, []string{first.PersonID}, second.Candidates)
	require.NotEqual(t, first.PersonID, second.PersonID)
	require.Equal(t, first.PersonID, link(b, "private", "A").PersonID)
	res := storage.Resolution{Person: first.PersonID, Other: second.PersonID, Reason: "different records"}
	_, err := a.People().ResolvePeople(ctx, "op", res, false)
	require.NoError(t, err)
	reviewed, err := b.People().LookupPerson(ctx, "one")
	require.NoError(t, err)
	require.Equal(t, "linked", reviewed.State)
	require.Empty(t, reviewed.Candidates)
	res.Reason = "verified same person"
	edge, err := a.People().ResolvePeople(ctx, "op", res, true)
	require.NoError(t, err)
	_, err = b.People().ResolvePeople(ctx, "op", res, true)
	require.ErrorIs(t, err, storage.ErrConflict)
	require.Equal(t, first.PersonID, link(a, "three", "B").PersonID)
	ids, err := a.People().PersonStudies(ctx, second.PersonID)
	require.NoError(t, err)
	require.Equal(t, []string{"one", "three", "two"}, ids)
	ids, err = b.People().PersonStudies(ctx, first.PersonID)
	require.NoError(t, err)
	require.Equal(t, []string{"one", "private"}, ids)
	require.NoError(t, b.Close())
	require.NoError(t, a.People().UndoMerge(ctx, edge, "reviewer", "correction"))
	require.ErrorIs(t, a.People().UndoMerge(ctx, edge, "reviewer", "again"), storage.ErrConflict)
	ids, err = a.People().PersonStudies(ctx, second.PersonID)
	require.NoError(t, err)
	require.Equal(t, []string{"three"}, ids)
	after, err := a.People().LookupPerson(ctx, "three")
	require.NoError(t, err)
	require.Equal(t, second.PersonID, after.PersonID)
	history, err := a.People().PersonHistory(ctx, first.PersonID)
	require.NoError(t, err)
	require.Len(t, history, 2)
	require.False(t, history[0].Merged)
	require.Equal(t, "different records", history[0].Reason)
	require.Equal(t, edge, history[1].ID)
	require.Equal(t, "reviewer", history[1].UndoneBy)
	require.Equal(t, "correction", history[1].UndoReason)
	require.NotEmpty(t, history[1].Undone)
}

func TestRegistryStandaloneCorrections(t *testing.T) {
	ctx := t.Context()
	path := t.TempDir()
	s := openStudyStore(t, path, nil, "study")
	identity, err := s.Identity()
	require.NoError(t, err)
	require.Empty(t, identity.CatalogID)
	p := s.People()
	id := storage.Identifier{Issuer: "verified clinic", Value: "sensitive identifier", Hint: "sensitive hint"}
	_, err = p.LinkStudy(ctx, "missing", "op", id)
	require.ErrorIs(t, err, storage.ErrNotFound)
	_, err = p.LinkStudy(ctx, "study", "op", storage.Identifier{})
	require.ErrorIs(t, err, storage.ErrInvalidArgument)
	l, err := p.LinkStudy(ctx, "study", "op", id)
	require.NoError(t, err)
	again, err := p.LinkStudy(ctx, "study", "other", id)
	require.NoError(t, err)
	require.Equal(t, l, again)
	id.Value = "corrected identifier"
	_, err = p.LinkStudy(ctx, "study", "op", id)
	require.ErrorIs(t, err, storage.ErrConflict)
	after, err := p.LookupPerson(ctx, "study")
	require.NoError(t, err)
	require.Equal(t, l, after, "a failed link must not create a candidate")
	_, err = p.UnlinkStudy(ctx, "study", "stale", "op", "wrong record")
	require.ErrorIs(t, err, storage.ErrConflict)
	_, err = p.UnlinkStudy(ctx, "study", l.PersonID, "op", " ")
	require.ErrorIs(t, err, storage.ErrInvalidArgument)
	unlinked, err := p.UnlinkStudy(ctx, "study", l.PersonID, "reviewer", "wrong record")
	require.NoError(t, err)
	require.Equal(t, "unassigned", unlinked.State)
	corrected, err := p.LinkStudy(ctx, "study", "op", id)
	require.NoError(t, err)
	require.NotEqual(t, l.PersonID, corrected.PersonID)
	require.NoError(t, s.Close())
	_, err = p.LookupPerson(ctx, "study")
	require.ErrorIs(t, err, storage.ErrClosed)
	data, err := os.ReadFile(filepath.Join(path, "meta", "meta.db"))
	require.NoError(t, err)
	for _, raw := range []string{id.Issuer, id.Hint, id.Value, "sensitive identifier"} {
		require.NotContains(t, string(data), raw)
	}
	_, err = storage.OpenWithCatalog(path, openRegistry(t, t.TempDir()))
	require.ErrorIs(t, err, storage.ErrCatalogMismatch)
	s = openStudyStore(t, path, nil)
	got, err := s.Identity()
	require.NoError(t, err)
	require.Equal(t, identity, got)
	history, err := s.People().AssignmentHistory(ctx, "study")
	require.NoError(t, err)
	require.Len(t, history, 2)
	require.Equal(t, "op", history[0].Operator)
	require.Equal(t, "reviewer", history[0].RemovedBy)
	require.Equal(t, "wrong record", history[0].Reason)
	require.NotEmpty(t, history[0].Removed)
	require.Equal(t, corrected.PersonID, history[1].PersonID)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = s.People().LookupPerson(cancelled, "study")
	require.ErrorIs(t, err, context.Canceled)
}

func TestRegistryStudyReuse(t *testing.T) {
	for _, mode := range []string{"local", "shared"} {
		t.Run(mode, func(t *testing.T) {
			ctx := t.Context()
			var c *storage.Catalog
			if mode == "shared" {
				c = openRegistry(t, t.TempDir())
			}
			s := openStudyStore(t, t.TempDir(), c, "one")
			p := s.People()
			l, err := p.LinkStudy(ctx, "one", "op", storage.Identifier{Issuer: "A", Value: "42"})
			require.NoError(t, err)
			ids, err := p.PersonStudies(ctx, l.PersonID)
			require.NoError(t, err)
			require.Equal(t, []string{"one"}, ids)
			require.NoError(t, s.DeleteStudy(ctx, "one"))
			ids, err = p.PersonStudies(ctx, l.PersonID)
			require.NoError(t, err)
			require.Empty(t, ids)
			require.NoError(t, s.CreateStudy(ctx, &storage.Study{StudyID: "one"}))
			after, err := p.LookupPerson(ctx, "one")
			require.NoError(t, err)
			require.Equal(t, "unassigned", after.State)
			ids, err = p.PersonStudies(ctx, l.PersonID)
			require.NoError(t, err)
			require.Empty(t, ids)
			history, err := p.AssignmentHistory(ctx, "one")
			require.NoError(t, err)
			require.Empty(t, history)
		})
	}
}

func TestRegistryConcurrentRegistration(t *testing.T) {
	dir := t.TempDir()
	stores := []*storage.Store{
		openStudyStore(t, t.TempDir(), openRegistry(t, dir), "one"),
		openStudyStore(t, t.TempDir(), openRegistry(t, dir), "one"),
	}
	var wg sync.WaitGroup
	var results [16]storage.PersonLink
	var errs [16]error
	for i := range results {
		wg.Go(func() {
			results[i], errs[i] = stores[i%2].People().LinkStudy(t.Context(), "one", "op", storage.Identifier{Issuer: "A", Value: "42"})
		})
	}
	wg.Wait()
	for i, err := range errs {
		require.NoError(t, err)
		require.Equal(t, results[0], results[i])
	}
	for _, s := range stores {
		history, err := s.People().AssignmentHistory(t.Context(), "one")
		require.NoError(t, err)
		require.Len(t, history, 1)
	}
}

func TestRegistryBackupRestore(t *testing.T) {
	ctx := t.Context()
	opts := storage.DefaultDatabaseOptions()
	opts.DataDir = t.TempDir()
	core, err := storage.OpenDatabase(opts)
	require.NoError(t, err)
	defer core.Close()
	identity := core.Identity()
	require.NoError(t, core.CreateStudy(ctx, &storage.Study{StudyID: "one"}))
	id := storage.Identifier{Issuer: "A", Value: "42"}
	original, err := core.People().LinkStudy(ctx, "one", "op", id)
	require.NoError(t, err)
	backup := t.TempDir()
	_, err = core.Maintenance().Backup(ctx, backup)
	require.NoError(t, err)
	require.NoError(t, core.Close())
	dest := filepath.Join(t.TempDir(), "restored")
	_, err = storage.RestoreBackup(ctx, backup, dest)
	require.NoError(t, err)
	restored := openStudyStore(t, dest, nil, "two")
	got, err := restored.Identity()
	require.NoError(t, err)
	require.Equal(t, identity, got)
	link, err := restored.People().LinkStudy(ctx, "two", "reviewer", id)
	require.NoError(t, err)
	require.Equal(t, original.PersonID, link.PersonID)
	ids, err := restored.People().PersonStudies(ctx, original.PersonID)
	require.NoError(t, err)
	require.Equal(t, []string{"one", "two"}, ids)
}

func TestRegistryClosedDatabaseCannotReview(t *testing.T) {
	opts := storage.DefaultDatabaseOptions()
	opts.DataDir = t.TempDir()
	opts.Catalog = openRegistry(t, t.TempDir())
	db, err := storage.OpenDatabase(opts)
	require.NoError(t, err)
	people := db.People()
	require.NoError(t, db.Close())
	require.ErrorIs(t, people.UndoMerge(t.Context(), "review", "op", "wrong person"), storage.ErrClosed)
}
