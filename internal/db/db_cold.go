package db

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
	"github.com/EEG-DB/eegdb-storage/internal/sstable"
)

func (db *Database) openSSTableReader(ctx context.Context, ref domain.SSTableRef) (channelChunkReader, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if ref.FilePath != "" {
		if r := db.readers.take(ref.FilePath); r != nil {
			current, err := os.Stat(ref.FilePath)
			orig := r.FileInfo()
			if err == nil && os.SameFile(orig, current) && current.Size() == orig.Size() && current.ModTime().Equal(orig.ModTime()) {
				return r, nil
			}
			_ = r.Reader.Close()
		}
	}
	path, err := db.ensureSSTableLocal(ctx, ref)
	if err != nil {
		return nil, err
	}
	reader, err := sstable.NewQueryReader(path)
	if err != nil {
		return nil, err
	}
	size := reader.FileInfo().Size()
	if path != ref.FilePath || size > maxIdleFileBytes {
		return reader, nil
	}
	return &readerLease{Reader: reader, cache: &db.readers, path: path, size: size}, nil
}

func (db *Database) ensureSSTableLocal(ctx context.Context, ref domain.SSTableRef) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if ref.FilePath != "" {
		exists, err := db.sstableFiles.Exists(ref.FilePath)
		if err != nil {
			return "", fmt.Errorf("inspect local sstable %s: %w", ref.FilePath, err)
		}
		if exists {
			return ref.FilePath, nil
		}
	}
	if ref.RemoteKey == "" || db.coldStore == nil {
		if ref.FilePath != "" {
			return "", fmt.Errorf("sstable not found: %s", ref.FilePath)
		}
		return "", fmt.Errorf("sstable %q not local and no remote key", ref.FilePath)
	}
	localPath := ref.FilePath
	if localPath == "" {
		localPath = filepath.Join(db.dataDir, "sstables", "cache", filepath.Base(ref.RemoteKey))
	}
	exists, err := db.sstableFiles.Exists(localPath)
	if err != nil {
		return "", fmt.Errorf("inspect cached sstable %s: %w", localPath, err)
	}
	if exists {
		return localPath, nil
	}
	if err := os.MkdirAll(filepath.Dir(localPath), 0755); err != nil {
		return "", err
	}
	temp, err := os.CreateTemp(filepath.Dir(localPath), "."+filepath.Base(localPath)+".download-*")
	if err != nil {
		return "", fmt.Errorf("create cold download temp file: %w", err)
	}
	tempPath := temp.Name()
	if err := temp.Close(); err != nil {
		_ = os.Remove(tempPath)
		return "", fmt.Errorf("close cold download temp file: %w", err)
	}
	defer os.Remove(tempPath)
	if err := db.coldStore.Download(ctx, ref.RemoteKey, tempPath); err != nil {
		return "", fmt.Errorf("cold download %s: %w", ref.RemoteKey, err)
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := os.Rename(tempPath, localPath); err != nil {
		// A concurrent reader may have published the same cache entry first.
		if exists, inspectErr := db.sstableFiles.Exists(localPath); inspectErr == nil && exists {
			return localPath, nil
		}
		return "", fmt.Errorf("publish cold download %s: %w", ref.RemoteKey, err)
	}
	db.logger.Info("sstable pulled from cold storage", "key", ref.RemoteKey, "path", localPath)
	return localPath, nil
}

func (db *Database) maybeOffloadSSTable(ctx context.Context, studyID string, ref *domain.SSTableRef) error {
	if db.coldStore == nil || db.opts.ColdOffloadLevel <= 0 {
		return nil
	}
	if ref.Level < db.opts.ColdOffloadLevel || ref.RemoteKey != "" {
		return nil
	}
	if ref.FilePath == "" {
		return nil
	}
	key := studyID + "/" + filepath.Base(ref.FilePath)
	if err := db.coldStore.Upload(ctx, ref.FilePath, key); err != nil {
		return fmt.Errorf("cold upload: %w", err)
	}
	ref.RemoteKey = key
	db.logger.Info("sstable offloaded to cold storage", "study_id", studyID, "key", key)
	return nil
}
