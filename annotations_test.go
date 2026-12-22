package storage

import (
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAnnotationLifecycle(t *testing.T) {
	ctx := t.Context()
	path := t.TempDir()
	s, err := Open(path)
	require.NoError(t, err)
	defer s.Close()
	study := &Study{StudyID: "s", Channels: []ChannelDef{{ChannelID: 0, Label: "C3", DataType: 1, SampleRate: 256}}}
	require.NoError(t, s.CreateStudy(ctx, study))
	require.NoError(t, s.CreateStudy(ctx, &Study{StudyID: "other"}))
	info := AnnotationSetInfo{Name: "标注", Source: "algorithm", Attributes: map[string]string{"model": "v2"}}
	a, b, c := int64(0), int64(5), int64(10)
	ch, bad := uint16(0), uint16(1)
	point := Annotation{Label: "A", StartUS: &b, EndUS: &b}
	span := Annotation{Label: "B", StartUS: &a, EndUS: &b, ChannelID: &ch}
	v, err := s.CreateAnnotationSet(ctx, "s", info, []Annotation{point, span})
	require.NoError(t, err)
	id := v.SetID
	require.NotEmpty(t, v.Labels[0].ID)
	require.Empty(t, point.ID)
	_, err = s.GetAnnotationRevision(ctx, "other", id, 1)
	require.ErrorIs(t, err, ErrNotFound)
	require.ErrorIs(t, s.DeleteAnnotationSet(ctx, "other", id), ErrNotFound)
	_, err = s.SaveAnnotationRevision(ctx, "s", id, 1, []Annotation{{Label: "X", StartUS: &b, EndUS: &c, ChannelID: &bad}})
	require.ErrorIs(t, err, ErrInvalidArgument)
	_, err = s.BatchAddAnnotations(ctx, "s", id, []Annotation{point, v.Labels[1]})
	require.ErrorIs(t, err, ErrAlreadyExists)
	working, err := s.QueryAnnotations(ctx, "s", id, AnnotationFilter{})
	require.NoError(t, err)
	require.Equal(t, v.Labels, working, "failed batch or save must be atomic")
	right, err := s.QueryAnnotations(ctx, "s", id, AnnotationFilter{StartUS: &b, EndUS: &c})
	require.NoError(t, err)
	require.Equal(t, v.Labels[:1], right)
	left, err := s.QueryAnnotations(ctx, "s", id, AnnotationFilter{EndUS: &b, ChannelID: &ch, Label: "B"})
	require.NoError(t, err)
	require.Equal(t, v.Labels[1:], left)
	_, err = s.QueryAnnotations(ctx, "s", id, AnnotationFilter{StartUS: &b, EndUS: &b})
	require.ErrorIs(t, err, ErrInvalidArgument)
	l := working[0]
	l.Label = "corrected"
	require.NoError(t, s.UpdateAnnotation(ctx, "s", id, l))
	require.NoError(t, s.DeleteAnnotation(ctx, "s", id, working[1].ID))
	require.NoError(t, s.UpdateAnnotationSet(ctx, "s", id, AnnotationSetInfo{Name: "reviewed"}))
	require.NoError(t, s.Close())
	require.ErrorIs(t, s.DeleteAnnotationSet(ctx, "s", id), ErrClosed)
	s, err = Open(path)
	require.NoError(t, err)
	defer s.Close()
	original, err := s.GetAnnotationRevision(ctx, "s", id, 0)
	require.NoError(t, err)
	require.Equal(t, v, original)
	next, err := s.SaveAnnotationRevision(ctx, "s", id, 1, nil)
	require.NoError(t, err)
	require.Equal(t, "reviewed", next.Name)
	require.Equal(t, []Annotation{l}, next.Labels)
	_, err = s.RestoreAnnotationRevision(ctx, "s", id, 2, 99)
	require.ErrorIs(t, err, ErrNotFound)
	_, err = s.RestoreAnnotationRevision(ctx, "s", id, 1, 1)
	require.ErrorIs(t, err, ErrConflict)
	restored, err := s.RestoreAnnotationRevision(ctx, "s", id, 2, 1)
	require.NoError(t, err)
	require.Equal(t, v.Labels, restored.Labels)
	require.Equal(t, info, restored.AnnotationSetInfo)
	history, err := s.AnnotationHistory(ctx, "s", id)
	require.NoError(t, err)
	require.Len(t, history, 3)
	require.Nil(t, history[0].Labels)
	require.EqualValues(t, 3, history[0].Revision)
	events, err := s.QueryEvents(ctx, "s", QueryEventsFilter{})
	require.NoError(t, err)
	require.Empty(t, events)
	marks, err := s.QueryQualityAnnotations(ctx, QualityFilter{StudyID: "s"})
	require.NoError(t, err)
	require.Empty(t, marks)
	require.NoError(t, s.DeleteStudy(ctx, "s"))
	require.NoError(t, s.CreateStudy(ctx, study))
	sets, err := s.ListAnnotationSets(ctx, "s")
	require.NoError(t, err)
	require.Empty(t, sets)
	_, err = s.GetAnnotationRevision(ctx, "s", id, 1)
	require.ErrorIs(t, err, ErrNotFound)
}

func TestAnnotationConcurrentSave(t *testing.T) {
	s, err := Open(t.TempDir())
	require.NoError(t, err)
	defer s.Close()
	ctx := t.Context()
	require.NoError(t, s.CreateStudy(ctx, &Study{StudyID: "s"}))
	v, err := s.CreateAnnotationSet(ctx, "s", AnnotationSetInfo{Name: "review"}, []Annotation{})
	require.NoError(t, err)
	results := make([]error, 2)
	var wg sync.WaitGroup
	for i := range results {
		wg.Go(func() { _, results[i] = s.SaveAnnotationRevision(ctx, "s", v.SetID, 1, nil) })
	}
	wg.Wait()
	if results[0] != nil {
		results[0], results[1] = results[1], results[0]
	}
	require.NoError(t, results[0])
	require.ErrorIs(t, results[1], ErrConflict)
}

func TestLayeredWorkingLabels(t *testing.T) {
	ctx := t.Context()
	s, err := Open(t.TempDir())
	require.NoError(t, err)
	defer s.Close()
	require.NoError(t, s.CreateStudy(ctx, &Study{StudyID: "r", Channels: []ChannelDef{
		{ChannelID: 0, Label: "F3", DataType: 1, SampleRate: 256},
		{ChannelID: 1, Label: "F4", DataType: 1, SampleRate: 256},
	}}))
	layer := &AnnotationLayer{ID: "q", Name: "Quality", Scope: "channels", Modes: []string{"interval"}, Exclusive: true, Labels: []LabelDefinition{{ID: "b", Name: "Bad"}}}
	info := AnnotationSetInfo{Name: "Review", Layer: layer}
	a, b, c := int64(0), int64(20), int64(40)
	label := Annotation{StartUS: &a, EndUS: &b, DefinitionID: "b", Label: "Bad", TimeKind: "interval", ChannelIDs: []uint16{0, 1}}
	v, err := s.CreateAnnotationSet(ctx, "r", info, []Annotation{label})
	require.NoError(t, err)
	channel := uint16(0)
	got, err := s.QueryAnnotations(ctx, "r", v.SetID, AnnotationFilter{ChannelID: &channel})
	require.NoError(t, err)
	require.Equal(t, v.Labels, got)
	_, err = s.AddAnnotation(ctx, "r", v.SetID, label)
	require.ErrorIs(t, err, ErrConflict)
	label.StartUS = &b
	label.EndUS = &c
	_, err = s.AddAnnotation(ctx, "r", v.SetID, label)
	require.NoError(t, err)
	saved, err := s.SaveAnnotationRevision(ctx, "r", v.SetID, 1, nil)
	require.NoError(t, err)
	require.Equal(t, layer, saved.Layer)
	require.Len(t, saved.Labels, 2)
	layer.Name = "Other"
	_, err = s.CreateAnnotationSet(ctx, "r", info, []Annotation{})
	require.ErrorIs(t, err, ErrConflict)
	sets, err := s.ListAnnotationSets(ctx, "r")
	require.NoError(t, err)
	require.Len(t, sets, 1)
	require.Equal(t, "Quality", sets[0].Layer.Name)
}
