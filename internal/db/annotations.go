package db

import (
	"context"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
)

func (d *Database) ListAnnotationSets(ctx context.Context, study string) ([]domain.AnnotationSet, error) {
	d.opMu.RLock()
	defer d.opMu.RUnlock()
	return d.store.ListAnnotationSets(ctx, study)
}

func (d *Database) CreateAnnotationSet(ctx context.Context, study string, info domain.AnnotationSetInfo, labels []domain.Annotation) (domain.AnnotationRevision, error) {
	d.opMu.RLock()
	defer d.opMu.RUnlock()
	return d.store.CreateAnnotationSet(ctx, study, info, labels)
}

func (d *Database) UpdateAnnotationSet(ctx context.Context, study, id string, info domain.AnnotationSetInfo) error {
	d.opMu.RLock()
	defer d.opMu.RUnlock()
	return d.store.UpdateAnnotationSet(ctx, study, id, info)
}

func (d *Database) DeleteAnnotationSet(ctx context.Context, study, id string) error {
	d.opMu.RLock()
	defer d.opMu.RUnlock()
	return d.store.DeleteAnnotationSet(ctx, study, id)
}

func (d *Database) BatchAddAnnotations(ctx context.Context, study, id string, labels []domain.Annotation) ([]domain.Annotation, error) {
	d.opMu.RLock()
	defer d.opMu.RUnlock()
	return d.store.BatchAddAnnotations(ctx, study, id, labels)
}

func (d *Database) UpdateAnnotation(ctx context.Context, study, id string, l domain.Annotation) error {
	d.opMu.RLock()
	defer d.opMu.RUnlock()
	return d.store.UpdateAnnotation(ctx, study, id, l)
}

func (d *Database) DeleteAnnotation(ctx context.Context, study, id, labelID string) error {
	d.opMu.RLock()
	defer d.opMu.RUnlock()
	return d.store.DeleteAnnotation(ctx, study, id, labelID)
}

func (d *Database) QueryAnnotations(ctx context.Context, study, id string, f domain.AnnotationFilter) ([]domain.Annotation, error) {
	d.opMu.RLock()
	defer d.opMu.RUnlock()
	return d.store.QueryAnnotations(ctx, study, id, f)
}

func (d *Database) SaveAnnotationRevision(ctx context.Context, study, id string, base int64, labels []domain.Annotation) (domain.AnnotationRevision, error) {
	d.opMu.RLock()
	defer d.opMu.RUnlock()
	return d.store.SaveAnnotationRevision(ctx, study, id, base, labels)
}

func (d *Database) GetAnnotationRevision(ctx context.Context, study, id string, revision int64) (domain.AnnotationRevision, error) {
	d.opMu.RLock()
	defer d.opMu.RUnlock()
	return d.store.GetAnnotationRevision(ctx, study, id, revision)
}

func (d *Database) AnnotationHistory(ctx context.Context, study, id string) ([]domain.AnnotationRevision, error) {
	d.opMu.RLock()
	defer d.opMu.RUnlock()
	return d.store.AnnotationHistory(ctx, study, id)
}

func (d *Database) RestoreAnnotationRevision(ctx context.Context, study, id string, base, revision int64) (domain.AnnotationRevision, error) {
	d.opMu.RLock()
	defer d.opMu.RUnlock()
	return d.store.RestoreAnnotationRevision(ctx, study, id, base, revision)
}
