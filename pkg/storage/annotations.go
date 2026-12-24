package storage

import (
	"context"

	"github.com/EEG-DB/eegdb-storage/internal/db"
	"github.com/EEG-DB/eegdb-storage/internal/domain"
)

type AnnotationLayer = domain.AnnotationLayer
type LabelDefinition = domain.LabelDefinition
type Derivation = domain.Derivation
type SignalWeight = domain.SignalWeight
type AnnotationSetInfo = domain.AnnotationSetInfo
type AnnotationSet = domain.AnnotationSet
type AnnotationRevision = domain.AnnotationRevision
type Annotation = domain.Annotation
type AnnotationFilter = domain.AnnotationFilter

func NormalizeAnnotations(labels []Annotation, channels []ChannelDef) ([]Annotation, error) {
	return domain.NormalizeAnnotations(labels, channels)
}

// AddAnnotation appends one working label without creating a revision.
func (s *Store) AddAnnotation(ctx context.Context, study, id string, l Annotation) (Annotation, error) {
	labels, err := s.BatchAddAnnotations(ctx, study, id, []Annotation{l})
	if err != nil {
		return Annotation{}, err
	}
	return labels[0], nil
}

// ListAnnotationSets returns current set metadata for one study.
func (s *Store) ListAnnotationSets(ctx context.Context, study string) ([]AnnotationSet, error) {
	return use(s, func(d *db.Database) ([]AnnotationSet, error) { return d.ListAnnotationSets(ctx, study) })
}

// CreateAnnotationSet creates the working set and revision 1. Pass an empty slice for no labels.
func (s *Store) CreateAnnotationSet(ctx context.Context, study string, info AnnotationSetInfo, labels []Annotation) (AnnotationRevision, error) {
	return use(s, func(d *db.Database) (AnnotationRevision, error) {
		return d.CreateAnnotationSet(ctx, study, info, labels)
	})
}

// UpdateAnnotationSet replaces working metadata without changing saved revisions.
func (s *Store) UpdateAnnotationSet(ctx context.Context, study, id string, info AnnotationSetInfo) error {
	return useErr(s, func(d *db.Database) error { return d.UpdateAnnotationSet(ctx, study, id, info) })
}

// DeleteAnnotationSet deletes the set and all its working labels and revisions.
func (s *Store) DeleteAnnotationSet(ctx context.Context, study, id string) error {
	return useErr(s, func(d *db.Database) error { return d.DeleteAnnotationSet(ctx, study, id) })
}

// BatchAddAnnotations appends working labels atomically, assigning missing identifiers.
func (s *Store) BatchAddAnnotations(ctx context.Context, study, id string, labels []Annotation) ([]Annotation, error) {
	return use(s, func(d *db.Database) ([]Annotation, error) { return d.BatchAddAnnotations(ctx, study, id, labels) })
}

// UpdateAnnotation replaces one working label by its ID.
func (s *Store) UpdateAnnotation(ctx context.Context, study, id string, l Annotation) error {
	return useErr(s, func(d *db.Database) error { return d.UpdateAnnotation(ctx, study, id, l) })
}

// DeleteAnnotation removes one working label by its ID.
func (s *Store) DeleteAnnotation(ctx context.Context, study, id, labelID string) error {
	return useErr(s, func(d *db.Database) error { return d.DeleteAnnotation(ctx, study, id, labelID) })
}

// QueryAnnotations filters working labels by overlap, exact channel and label.
func (s *Store) QueryAnnotations(ctx context.Context, study, id string, f AnnotationFilter) ([]Annotation, error) {
	return use(s, func(d *db.Database) ([]Annotation, error) { return d.QueryAnnotations(ctx, study, id, f) })
}

// SaveAnnotationRevision compares base with the latest revision and snapshots the working set.
// A non-nil labels slice replaces all working labels in the same transaction.
func (s *Store) SaveAnnotationRevision(ctx context.Context, study, id string, base int64, labels []Annotation) (AnnotationRevision, error) {
	return use(s, func(d *db.Database) (AnnotationRevision, error) {
		return d.SaveAnnotationRevision(ctx, study, id, base, labels)
	})
}

// GetAnnotationRevision returns an immutable snapshot. Zero selects the latest.
func (s *Store) GetAnnotationRevision(ctx context.Context, study, id string, revision int64) (AnnotationRevision, error) {
	return use(s, func(d *db.Database) (AnnotationRevision, error) {
		return d.GetAnnotationRevision(ctx, study, id, revision)
	})
}

// AnnotationHistory lists metadata newest first per set. Empty id selects all sets.
func (s *Store) AnnotationHistory(ctx context.Context, study, id string) ([]AnnotationRevision, error) {
	return use(s, func(d *db.Database) ([]AnnotationRevision, error) { return d.AnnotationHistory(ctx, study, id) })
}

// RestoreAnnotationRevision saves the selected metadata and labels as a new head.
func (s *Store) RestoreAnnotationRevision(ctx context.Context, study, id string, base, revision int64) (AnnotationRevision, error) {
	return use(s, func(d *db.Database) (AnnotationRevision, error) {
		return d.RestoreAnnotationRevision(ctx, study, id, base, revision)
	})
}
