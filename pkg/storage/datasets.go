package storage

import (
	"context"
	"github.com/EEG-DB/eegdb-storage/internal/db"
	"github.com/EEG-DB/eegdb-storage/internal/meta"
)

type Selection = meta.Selection
type DatasetRequest = meta.DatasetRequest
type DatasetSummary = meta.DatasetSummary
type Dataset = meta.Dataset
type Member = meta.Member
type FrozenChannel = meta.FrozenChannel
type LeakageReport = meta.LeakageReport

func (s *Store) Freeze(ctx context.Context, operator string, req DatasetRequest, limit int) (*Dataset, error) {
	return use(s, func(d *db.Database) (*Dataset, error) { return d.Freeze(ctx, operator, req, limit) })
}
func (s *Store) ListDatasets(ctx context.Context) ([]DatasetSummary, error) {
	return use(s, func(d *db.Database) ([]DatasetSummary, error) { return d.ListDatasets(ctx) })
}
func (s *Store) Manifest(ctx context.Context, snapshot string) (Dataset, error) {
	return use(s, func(d *db.Database) (Dataset, error) { return d.Manifest(ctx, snapshot) })
}
func (s *Store) CheckDataset(ctx context.Context, snapshot string) (LeakageReport, error) {
	return use(s, func(d *db.Database) (LeakageReport, error) { return d.CheckDataset(ctx, snapshot) })
}
func (s *Store) WindowCost(ctx context.Context, snapshot string, windows []SignalWindow) (uint64, error) {
	return use(s, func(d *db.Database) (uint64, error) { return d.WindowCost(ctx, snapshot, windows) })
}
func (s *Store) ReadWindows(ctx context.Context, snapshot string, windows []SignalWindow, maxSamples, maxReadSamples int) ([]WindowResult, error) {
	return use(s, func(d *db.Database) ([]WindowResult, error) {
		return d.ReadWindows(ctx, snapshot, windows, maxSamples, maxReadSamples)
	})
}
func (s *Store) Backup(ctx context.Context, dest string) (*BackupManifest, error) {
	return use(s, func(d *db.Database) (*BackupManifest, error) { return d.Maintenance().Backup(ctx, dest) })
}
func (s *Store) DeleteDataset(ctx context.Context, id string) error {
	return useErr(s, func(d *db.Database) error { return d.DeleteDataset(ctx, id) })
}

// Collect reclaims unreferenced archives and runs the normal storage GC.
func (s *Store) Collect(ctx context.Context) error {
	return useErr(s, func(d *db.Database) error { return d.Maintenance().RunStorageGC(ctx) })
}

// RestoreStandalone restores a private copy, retaining the original instance ID
// unless clone is true. Unresolved shared assignments require human review.
func RestoreStandalone(ctx context.Context, source, dest string, clone bool) (*BackupManifest, error) {
	return db.RestoreStandalone(ctx, source, dest, clone)
}

// BackupDeployment captures leased databases and their shared identity registry.
func BackupDeployment(ctx context.Context, catalog *Catalog, databases map[string]*Database, dest string) error {
	return db.BackupDeployment(ctx, catalog, databases, dest)
}

// RestoreDeployment verifies the group before exposing it under an empty root.
func RestoreDeployment(ctx context.Context, src, dest string) error {
	return db.RestoreDeployment(ctx, src, dest)
}
