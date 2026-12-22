package db

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/EEG-DB/eegdb-storage/internal/meta"
)

type deploymentManifest struct {
	CatalogID  string            `json:"catalog_id"`
	CatalogSHA string            `json:"catalog_sha256"`
	Databases  map[string]string `json:"database_manifests"`
}

func validComponent(name string) bool {
	return name != "" && name != "." && filepath.IsLocal(name) && filepath.Base(name) == name && !strings.ContainsAny(name, "/\\")
}

// BackupDeployment takes locks in stable instance order. Catalog.Snapshot
// fixes the identity point after all participating writers have drained.
func BackupDeployment(ctx context.Context, cat *meta.Catalog, databases map[string]*Database, dest string) error {
	if cat == nil || len(databases) == 0 || strings.TrimSpace(dest) == "" {
		return errors.New("catalog, databases and destination required")
	}
	byID := map[string]*Database{}
	for name, d := range databases {
		if !validComponent(name) || d == nil || isSubpath(d.dataDir, dest) {
			return fmt.Errorf("invalid database or backup destination: %s", name)
		}
		id := d.Identity()
		if id.CatalogID != cat.ID() || byID[id.InstanceID] != nil {
			return fmt.Errorf("%s: %w", name, meta.ErrCatalogMismatch)
		}
		byID[id.InstanceID] = d
	}
	if err := ensureEmptyDir(dest); err != nil {
		return err
	}
	for _, id := range slices.Sorted(maps.Keys(byID)) {
		d := byID[id]
		d.opMu.Lock()
		defer d.opMu.Unlock()
	}
	dir := filepath.Join(dest, "catalog")
	if err := os.Mkdir(dir, 0700); err != nil {
		return err
	}
	path := filepath.Join(dir, "catalog.db")
	if err := cat.Snapshot(ctx, path); err != nil {
		return err
	}
	image, err := meta.OpenCatalog(dir)
	if err != nil {
		return err
	}
	defer image.Close()
	m := deploymentManifest{CatalogID: cat.ID(), Databases: map[string]string{}}
	for name, d := range databases {
		target := filepath.Join(dest, "databases", name)
		if _, err := d.Maintenance().backupLocked(ctx, target, image); err != nil {
			return fmt.Errorf("backup %s: %w", name, err)
		}
		sum, err := fileSHA256(ctx, filepath.Join(target, backupManifestName))
		if err != nil {
			return err
		}
		m.Databases[name] = sum
	}
	if err = image.Close(); err != nil {
		return err
	}
	m.CatalogSHA, err = fileSHA256(ctx, path)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dest, "deployment.json"), data, 0600)
}

// RestoreDeployment validates the complete group before publishing the root.
// Credentials, session state, TLS keys and server configuration are separate.
func RestoreDeployment(ctx context.Context, src, dest string) error {
	data, err := os.ReadFile(filepath.Join(src, "deployment.json"))
	if err != nil {
		return err
	}
	var m deploymentManifest
	if err = json.Unmarshal(data, &m); err != nil {
		return err
	}
	if strings.TrimSpace(dest) == "" || m.CatalogID == "" || len(m.Databases) == 0 {
		return errors.New("invalid deployment or destination")
	}
	dest, err = filepath.Abs(dest)
	if err != nil {
		return err
	}
	if err = ensureEmptyDir(dest); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(dest, ".restore-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	dir := filepath.Join(stage, "catalog")
	if err = os.Mkdir(dir, 0700); err != nil {
		return err
	}
	sum, err := copyFileWithHash(ctx, filepath.Join(src, "catalog", "catalog.db"), filepath.Join(dir, "catalog.db"), 0600)
	if err != nil {
		return err
	}
	if sum != m.CatalogSHA {
		return errors.New("catalog/catalog.db checksum mismatch")
	}
	cat, err := meta.OpenCatalog(dir)
	if err != nil {
		return err
	}
	defer cat.Close()
	if cat.ID() != m.CatalogID {
		return meta.ErrCatalogMismatch
	}
	seen := map[string]bool{}
	for name, want := range m.Databases {
		if !validComponent(name) {
			return fmt.Errorf("invalid database name %q", name)
		}
		backup := filepath.Join(src, "databases", name)
		got, err := fileSHA256(ctx, filepath.Join(backup, backupManifestName))
		if err != nil {
			return err
		}
		if got != want {
			return fmt.Errorf("%s manifest checksum mismatch", name)
		}
		target := filepath.Join(stage, "databases", name)
		v, err := restore(ctx, backup, target, false, false, cat)
		if err != nil {
			return fmt.Errorf("restore %s: %w", name, err)
		}
		if seen[v.Identity.InstanceID] {
			return fmt.Errorf("duplicate database identity %s", v.Identity.InstanceID)
		}
		seen[v.Identity.InstanceID] = true
		if err = relocateBackup(ctx, target, target, filepath.Join(dest, "databases", name)); err != nil {
			return err
		}
	}
	if err = cat.Close(); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = os.Rename(dir, filepath.Join(dest, "catalog")); err != nil {
		return err
	}
	if err = os.Rename(filepath.Join(stage, "databases"), filepath.Join(dest, "databases")); err != nil {
		return errors.Join(err, os.Rename(filepath.Join(dest, "catalog"), dir))
	}
	return nil
}
