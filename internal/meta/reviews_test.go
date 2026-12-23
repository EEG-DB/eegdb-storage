package meta

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/errdefs"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
)

func annotationFixture(t *testing.T) Reviews {
	s := openTestStore(t)
	require.NoError(t, s.Create(t.Context(), &domain.Study{StudyID: "s", Channels: []domain.ChannelDef{{ChannelID: 0, Label: "C3", SampleRate: 256, DataType: 1}}}))
	return NewReviews(s, &sync.RWMutex{}, "s", "a")
}

func TestOwnerRollback(t *testing.T) {
	a := annotationFixture(t)
	ctx := t.Context()
	_, err := a.store.db.ExecContext(ctx, "CREATE TRIGGER fail_owner BEFORE INSERT ON annotation_owners BEGIN SELECT RAISE(ABORT,'owner failure'); END")
	require.NoError(t, err)
	_, err = a.Create(ctx, "name", sampleLabels("test"))
	require.ErrorContains(t, err, "owner failure")
	for _, table := range []string{"annotation_sets", "annotation_revisions", "annotation_owners", "annotations"} {
		var count int
		require.NoError(t, a.store.db.QueryRowContext(ctx, "SELECT count(*) FROM "+table).Scan(&count))
		require.Zero(t, count)
	}
}
func sampleLabels(name string) []domain.Annotation {
	start, end := int64(100), int64(120)
	return []domain.Annotation{{Label: name, StartUS: &start, EndUS: &end}}
}

func TestAnnotationVersions(t *testing.T) {
	a := annotationFixture(t)
	ctx := t.Context()
	v, err := a.Create(ctx, "review", sampleLabels("old"))
	require.NoError(t, err)
	var labels []domain.Annotation
	require.NoError(t, json.Unmarshal(v.Labels, &labels))
	require.NotEmpty(t, labels[0].ID)
	require.EqualValues(t, 1, v.Revision)
	id := v.SetID
	b := a
	b.actor = "b"
	_, err = b.Version(ctx, id, 0)
	require.ErrorIs(t, err, errdefs.ErrNotFound)
	_, err = b.Publish(ctx, id, 1)
	require.ErrorIs(t, err, errdefs.ErrNotFound)
	_, err = b.Revise(ctx, id, 1, []domain.Annotation{})
	require.ErrorIs(t, err, errdefs.ErrNotFound)
	pub, err := a.Publish(ctx, id, 1)
	require.NoError(t, err)
	require.NotEmpty(t, pub.PublishedAt)
	_, err = a.Publish(ctx, id, 1)
	require.ErrorIs(t, err, errdefs.ErrConflict)
	labels[0].Label = "new"
	next, err := a.Revise(ctx, id, 1, labels)
	require.NoError(t, err)
	require.EqualValues(t, 2, next.Revision)
	require.Empty(t, next.PublishedAt)
	_, err = a.Revise(ctx, id, 1, labels)
	require.ErrorIs(t, err, errdefs.ErrConflict)
	found, err := b.Version(ctx, id, 0)
	require.NoError(t, err)
	require.Equal(t, pub, found)
	visible, err := b.History(ctx, "")
	require.NoError(t, err)
	require.Len(t, visible, 1)
	require.Empty(t, visible[0].Labels)
	_, err = a.Publish(ctx, id, 2)
	require.NoError(t, err)
	got, err := b.Version(ctx, id, 1)
	require.NoError(t, err)
	require.Equal(t, v.Labels, got.Labels)
}

func TestAnnotationConcurrentRevisions(t *testing.T) {
	a := annotationFixture(t)
	ctx := t.Context()
	v, err := a.Create(ctx, "test", []domain.Annotation{})
	require.NoError(t, err)
	var wg sync.WaitGroup
	results := make([]error, 2)
	for i := range results {
		wg.Go(func() { _, results[i] = a.Revise(ctx, v.SetID, 1, sampleLabels("tag")) })
	}
	wg.Wait()
	if results[0] != nil {
		results[0], results[1] = results[1], results[0]
	}
	require.NoError(t, results[0])
	require.ErrorIs(t, results[1], errdefs.ErrConflict)
	_, err = a.Publish(ctx, v.SetID, 1)
	require.ErrorIs(t, err, errdefs.ErrConflict)
}

func TestStorageIsAuthoritativeAndPrivateByDefault(t *testing.T) {
	a := annotationFixture(t)
	ctx := t.Context()
	local, err := a.store.CreateAnnotationSet(ctx, "s", domain.AnnotationSetInfo{Name: "local"}, sampleLabels("private"))
	require.NoError(t, err)
	_, err = a.Version(ctx, local.SetID, 0)
	require.ErrorIs(t, err, errdefs.ErrNotFound)
	labels := sampleLabels("published")
	labels[0].Description = "note"
	v, err := a.Create(ctx, "review", labels)
	require.NoError(t, err)
	r, err := a.store.GetAnnotationRevision(ctx, "s", v.SetID, 1)
	require.NoError(t, err)
	require.Equal(t, "note", r.Labels[0].Description)
	require.Contains(t, string(v.Labels), `"attributes":{"description":"note"}`)
	_, err = a.Publish(ctx, v.SetID, 1)
	require.NoError(t, err)
	_, err = a.Revise(ctx, v.SetID, 1, sampleLabels("draft"))
	require.NoError(t, err)
	_, err = a.Revise(ctx, v.SetID, 2, sampleLabels("public"))
	require.NoError(t, err)
	_, err = a.Publish(ctx, v.SetID, 3)
	require.NoError(t, err)
	b := a
	b.actor = "reader"
	_, err = b.Version(ctx, v.SetID, 2)
	require.ErrorIs(t, err, errdefs.ErrNotFound)
	got, err := b.Version(ctx, v.SetID, 1)
	require.NoError(t, err)
	require.Equal(t, v.Labels, got.Labels)
	items, err := b.History(ctx, "")
	require.NoError(t, err)
	require.Len(t, items, 2)
	require.ErrorIs(t, a.store.DeleteAnnotationSet(ctx, "s", v.SetID), errdefs.ErrConflict)
}
func TestReviewAtomicPublication(t *testing.T) {
	reviewer := annotationFixture(t)
	ctx := t.Context()
	task, err := reviewer.CreateTask(ctx, "task", []string{"b", "c"})
	require.NoError(t, err)
	user := reviewer
	user.actor = "b"
	user.study = "other"
	_, err = user.Task(ctx, task.ID)
	require.ErrorIs(t, err, errdefs.ErrNotFound)
	user.study = reviewer.study
	for _, name := range []string{"b", "c"} {
		user.actor = name
		_, err = user.SubmitLabels(ctx, task.ID, sampleLabels(name))
		require.NoError(t, err)
	}
	decided, err := reviewer.ReviewLabels(ctx, task.ID, "agreed", sampleLabels("final"))
	require.NoError(t, err)
	db := reviewer.store.db
	_, err = db.ExecContext(ctx, `CREATE TRIGGER fail_insert BEFORE INSERT ON annotation_publications BEGIN SELECT RAISE(ABORT,'failure'); END`)
	require.NoError(t, err)
	_, err = reviewer.PublishConsensus(ctx, task.ID)
	require.ErrorContains(t, err, "failure")
	check, err := reviewer.Task(ctx, task.ID)
	require.NoError(t, err)
	require.Equal(t, "reviewed", check.Status)
	require.Empty(t, check.SetID)
	history, err := reviewer.store.AnnotationHistory(ctx, reviewer.study, "")
	require.NoError(t, err)
	require.Empty(t, history, "failed consensus must not leave storage labels")
	_, err = db.ExecContext(ctx, `DROP TRIGGER fail_insert`)
	require.NoError(t, err)
	v, err := reviewer.PublishConsensus(ctx, task.ID)
	require.NoError(t, err)
	require.Equal(t, decided.Consensus, v.Labels)
	_, err = reviewer.Revise(ctx, v.SetID, 1, []domain.Annotation{})
	require.ErrorIs(t, err, errdefs.ErrConflict)
	_, err = reviewer.store.SaveAnnotationRevision(ctx, "s", v.SetID, 1, sampleLabels("change"))
	require.ErrorIs(t, err, errdefs.ErrConflict)
	_, err = reviewer.store.RestoreAnnotationRevision(ctx, "s", v.SetID, 1, 1)
	require.ErrorIs(t, err, errdefs.ErrConflict)
	require.ErrorIs(t, reviewer.store.DeleteAnnotationSet(ctx, "s", v.SetID), errdefs.ErrConflict)
	require.ErrorIs(t, reviewer.store.UpdateAnnotationSet(ctx, "s", v.SetID, domain.AnnotationSetInfo{Name: "change"}), errdefs.ErrConflict)

}

func TestReviewRejectsUnusableAssignee(t *testing.T) {
	a := annotationFixture(t)
	_, err := a.CreateTask(t.Context(), "blind", []string{"b", strings.Repeat("x", 129)})
	require.ErrorIs(t, err, errdefs.ErrInvalidArgument)
	tasks, err := a.Tasks(t.Context())
	require.NoError(t, err)
	require.Empty(t, tasks)
}

func TestReviewDirectAndScopedRevisionRace(t *testing.T) {
	a := annotationFixture(t)
	ctx := t.Context()
	v, err := a.Create(ctx, "marks", sampleLabels("first"))
	require.NoError(t, err)
	published, err := a.Publish(ctx, v.SetID, 1)
	require.NoError(t, err)
	var wg sync.WaitGroup
	var direct, scoped error
	wg.Go(func() { _, direct = a.store.SaveAnnotationRevision(ctx, "s", v.SetID, 1, sampleLabels("direct")) })
	wg.Go(func() { _, scoped = a.Revise(ctx, v.SetID, 1, sampleLabels("scoped")) })
	wg.Wait()
	if direct != nil {
		direct, scoped = scoped, direct
	}
	require.NoError(t, direct)
	require.ErrorIs(t, scoped, errdefs.ErrConflict)
	old, err := a.Version(ctx, v.SetID, 1)
	require.NoError(t, err)
	require.Equal(t, published, old)
}
