package db

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/EEG-DB/eegdb-storage/internal/meta"
)

const backupManifestName = "manifest.json"

// BackupManifest describes a portable single-node EEGDB directory backup.
type BackupManifest struct {
	Identity      meta.DatabaseIdentity `json:"identity"`
	Links         *meta.ScopedLinks     `json:"links,omitempty"`
	Version       int                   `json:"version"`
	CreatedAt     time.Time             `json:"created_at"`
	SourceDataDir string                `json:"source_data_dir"`
	Files         []BackupFile          `json:"files"`
}

// BackupFile records one copied file in a backup.
type BackupFile struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// Backup creates a checked directory snapshot at destDir.
func (m *Maintenance) Backup(ctx context.Context, destDir string) (*BackupManifest, error) {
	if strings.TrimSpace(destDir) == "" {
		return nil, fmt.Errorf("backup destination is required")
	}
	if isSubpath(m.dataDir, destDir) {
		return nil, fmt.Errorf("backup destination must not be inside data_dir")
	}
	m.operationMu.Lock()
	defer m.operationMu.Unlock()
	return m.backupLocked(ctx, destDir, nil)
}

func (m *Maintenance) backupLocked(ctx context.Context, destDir string, image *meta.Catalog) (*BackupManifest, error) {
	if err := ensureEmptyDir(destDir); err != nil {
		return nil, err
	}

	for _, studyID := range m.memtables.GetAllStudyIDs() {
		if err := m.flushMemTable(ctx, studyID); err != nil {
			return nil, fmt.Errorf("flush %s before backup: %w", studyID, err)
		}
	}
	if err := m.store.Checkpoint(ctx); err != nil {
		return nil, fmt.Errorf("sqlite checkpoint: %w", err)
	}
	check, err := m.Check(ctx)
	if err != nil {
		return nil, fmt.Errorf("pre-backup check: %w", err)
	}
	if !check.OK {
		return nil, fmt.Errorf("pre-backup check failed: missing=%d corrupt=%d issues=%v", check.MissingSSTables, check.CorruptSSTables, check.Issues)
	}

	dataDest := filepath.Join(destDir, "data")
	if err := os.MkdirAll(dataDest, 0700); err != nil {
		return nil, err
	}
	links, err := m.store.BackupLinks(ctx, image)
	if err != nil {
		return nil, err
	}
	manifest := &BackupManifest{
		Identity:      m.store.Identity(),
		Links:         links,
		Version:       1,
		CreatedAt:     time.Now().UTC(),
		SourceDataDir: m.dataDir,
	}
	if err := copyBackupTree(ctx, m.dataDir, dataDest, manifest); err != nil {
		return nil, err
	}
	sort.Slice(manifest.Files, func(i, j int) bool {
		return manifest.Files[i].Path < manifest.Files[j].Path
	})
	if err := writeBackupManifest(destDir, manifest); err != nil {
		return nil, err
	}
	return manifest, nil
}

// RestoreBackup restores a backup into an empty data directory.
func RestoreBackup(ctx context.Context, backupDir, destDataDir string) (*BackupManifest, error) {
	return restore(ctx, backupDir, destDataDir, false, false, nil)
}

// RestoreStandalone creates a private registry from the included study groups.
func RestoreStandalone(ctx context.Context, backupDir, destDataDir string, clone bool) (*BackupManifest, error) {
	return restore(ctx, backupDir, destDataDir, true, clone, nil)
}

func restore(ctx context.Context, backupDir, destDataDir string, standalone, clone bool, catalog *meta.Catalog) (*BackupManifest, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(backupDir) == "" || strings.TrimSpace(destDataDir) == "" {
		return nil, fmt.Errorf("backup source and destination are required")
	}
	manifest, err := ReadBackupManifest(backupDir)
	if err != nil {
		return nil, err
	}
	if manifest.Version != 1 {
		return nil, fmt.Errorf("unsupported backup version %d", manifest.Version)
	}
	if err := verifyBackupFiles(ctx, backupDir, manifest); err != nil {
		return nil, err
	}
	if err := ensureEmptyDir(destDataDir); err != nil {
		return nil, err
	}
	srcData := filepath.Join(backupDir, "data")
	// Keep the original catalog inaccessible to Open until all references are local.
	destDataDir, err = filepath.Abs(destDataDir)
	if err != nil {
		return nil, err
	}
	stage, err := os.MkdirTemp(destDataDir, ".restore-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(stage)
	if err := copyRestoreTree(ctx, srcData, stage, manifest); err != nil {
		return nil, err
	}
	if err := relocateBackup(ctx, stage, manifest.SourceDataDir, stage); err != nil {
		return nil, fmt.Errorf("stage backup: %w", err)
	}
	st, err := meta.NewStoreWithCatalog(filepath.Join(stage, "meta"), catalog)
	if err != nil {
		return nil, err
	}
	if st.Identity() != manifest.Identity {
		err = fmt.Errorf("database identity mismatch for %s", manifest.Identity.InstanceID)
	} else if standalone {
		err = st.Localize(ctx, manifest.Links, clone)
	} else if catalog != nil {
		var links *meta.ScopedLinks
		links, err = st.BackupLinks(ctx, nil)
		if err == nil && !reflect.DeepEqual(links, manifest.Links) {
			err = fmt.Errorf("identity assignments differ for %s", manifest.Identity.InstanceID)
		}
	}
	if err = errors.Join(err, st.Close()); err != nil {
		return nil, err
	}
	if err := verifyRestoredDataDir(ctx, stage); err != nil {
		return nil, err
	}
	if err := relocateBackup(ctx, stage, stage, destDataDir); err != nil {
		return nil, fmt.Errorf("relocate backup: %w", err)
	}
	entries, err := os.ReadDir(stage)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if entry.Name() == "meta" {
			continue
		}
		if err := os.Rename(filepath.Join(stage, entry.Name()), filepath.Join(destDataDir, entry.Name())); err != nil {
			return nil, err
		}
	}
	if err := os.Rename(filepath.Join(stage, "meta"), filepath.Join(destDataDir, "meta")); err != nil {
		return nil, err
	}
	return manifest, nil
}

func relocateBackup(ctx context.Context, stage, source, dest string) error {
	if _, err := os.Stat(filepath.Join(stage, "meta", "meta.db")); err != nil {
		return err
	}
	local := func(path string) (string, error) {
		if path == "" {
			return "", nil
		}
		rel, err := filepath.Rel(source, path)
		if err != nil || !filepath.IsLocal(rel) || rel == "." {
			return "", fmt.Errorf("path outside source database: %q", path)
		}
		return filepath.Join(dest, rel), nil
	}
	jobs, err := listLegacyJobs(stage)
	if err != nil {
		return err
	}
	for _, job := range jobs {
		job.SSTablePath, err = local(job.SSTablePath)
		if err != nil {
			return err
		}
		if path, e := local(job.FilePath); e == nil {
			job.FilePath = path
		} else {
			// An external import input is never owned by the restored database.
			job.RemoveSourceOnComplete = false
		}
		if err := saveLegacyJob(stage, job); err != nil {
			return err
		}
	}
	store, err := meta.NewStore(filepath.Join(stage, "meta"))
	if err != nil {
		return err
	}
	if err := checkArchives(ctx, store, stage, false); err != nil {
		return errors.Join(err, store.Close())
	}
	return errors.Join(store.RelocateFiles(ctx, local), store.Close())
}

// ReadBackupManifest reads backup metadata.
func ReadBackupManifest(backupDir string) (*BackupManifest, error) {
	f, err := os.Open(filepath.Join(backupDir, backupManifestName))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var manifest BackupManifest
	if err := json.NewDecoder(f).Decode(&manifest); err != nil {
		return nil, err
	}
	return &manifest, nil
}

func ensureEmptyDir(dir string) error {
	entries, err := os.ReadDir(dir)
	if err == nil {
		if len(entries) > 0 {
			return fmt.Errorf("directory is not empty: %s", dir)
		}
		return nil
	}
	if !os.IsNotExist(err) {
		return err
	}
	return os.MkdirAll(dir, 0700)
}

func isSubpath(parent, child string) bool {
	parentAbs, err := filepath.Abs(parent)
	if err != nil {
		return false
	}
	childAbs, err := filepath.Abs(child)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(parentAbs, childAbs)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func copyBackupTree(ctx context.Context, srcRoot, dstRoot string, manifest *BackupManifest) error {
	return filepath.WalkDir(srcRoot, func(src string, d os.DirEntry, err error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(srcRoot, src)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		if shouldSkipBackupPath(rel, d) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		dst := filepath.Join(dstRoot, rel)
		if d.IsDir() {
			return os.MkdirAll(dst, 0700)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("invalid backup object: %s", src)
		}
		sum, err := copyFileWithHash(ctx, src, dst, info.Mode())
		if err != nil {
			return err
		}
		manifest.Files = append(manifest.Files, BackupFile{
			Path:   filepath.ToSlash(rel),
			Size:   info.Size(),
			SHA256: sum,
		})
		return nil
	})
}

func shouldSkipBackupPath(rel string, d os.DirEntry) bool {
	base := filepath.Base(rel)
	if strings.HasSuffix(base, ".tmp") || strings.HasSuffix(base, ".tmp.edb") {
		return true
	}
	if strings.HasPrefix(base, ".") && base != "." {
		return true
	}
	return false
}

func copyRestoreTree(ctx context.Context, srcRoot, dstRoot string, manifest *BackupManifest) error {
	listed := map[string]string{}
	for _, f := range manifest.Files {
		if _, ok := listed[f.Path]; ok {
			return fmt.Errorf("duplicate backup path %s", f.Path)
		}
		listed[f.Path] = f.SHA256
	}
	return filepath.WalkDir(srcRoot, func(src string, d os.DirEntry, err error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(srcRoot, src)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		dst := filepath.Join(dstRoot, rel)
		if d.IsDir() {
			return os.MkdirAll(dst, 0700)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("invalid backup object: %s", src)
		}
		want, ok := listed[filepath.ToSlash(rel)]
		if !ok {
			return fmt.Errorf("unlisted backup file %s", rel)
		}
		sum, err := copyFileWithHash(ctx, src, dst, info.Mode())
		if err == nil && sum != want {
			return fmt.Errorf("backup file checksum mismatch %s", rel)
		}
		return err
	})
}

func verifyBackupFiles(ctx context.Context, backupDir string, manifest *BackupManifest) error {
	for _, file := range manifest.Files {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !filepath.IsLocal(filepath.FromSlash(file.Path)) {
			return fmt.Errorf("invalid backup path %q", file.Path)
		}
		path := filepath.Join(backupDir, "data", filepath.FromSlash(file.Path))
		info, err := os.Stat(path)
		if err != nil {
			return fmt.Errorf("backup file missing %s: %w", file.Path, err)
		}
		if info.Size() != file.Size {
			return fmt.Errorf("backup file size mismatch %s: manifest=%d actual=%d", file.Path, file.Size, info.Size())
		}
		sum, err := fileSHA256(ctx, path)
		if err != nil {
			return err
		}
		if sum != file.SHA256 {
			return fmt.Errorf("backup file checksum mismatch %s", file.Path)
		}
	}
	return nil
}

func verifyRestoredDataDir(ctx context.Context, dataDir string) error {
	d, err := Open(Options{
		DataDir:            dataDir,
		FlushInterval:      0,
		GCInterval:         0,
		CompactionInterval: 0,
	})
	if err != nil {
		return fmt.Errorf("open restored database: %w", err)
	}
	defer d.Close()
	result, err := d.Maintenance().Check(ctx)
	if err != nil {
		return fmt.Errorf("check restored database: %w", err)
	}
	if !result.OK {
		return fmt.Errorf("restored database check failed: missing=%d corrupt=%d issues=%v", result.MissingSSTables, result.CorruptSSTables, result.Issues)
	}
	return nil
}

func writeBackupManifest(destDir string, manifest *BackupManifest) error {
	path := filepath.Join(destDir, backupManifestName)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	return enc.Encode(manifest)
}

func copyFileWithHash(ctx context.Context, src, dst string, mode os.FileMode) (string, error) {
	if err := os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
		return "", err
	}
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode.Perm())
	if err != nil {
		return "", err
	}
	h := sha256.New()
	_, copyErr := io.Copy(io.MultiWriter(out, h), contextReader{ctx: ctx, reader: in})
	closeErr := out.Close()
	if copyErr != nil {
		return "", copyErr
	}
	if closeErr != nil {
		return "", closeErr
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func fileSHA256(ctx context.Context, path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, contextReader{ctx: ctx, reader: f}); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

type contextReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r contextReader) Read(buffer []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(buffer)
}
