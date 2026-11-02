package sstable

import (
	"errors"
	"os"
)

// FileState describes the physical state of an SSTable path.
type FileState uint8

const (
	FileMissing FileState = iota
	FileActive
	FileTombstoned
)

// FileStore owns filesystem-level operations for SSTable files.
type FileStore struct{}

// Exists reports whether path currently names a local SSTable file.
func (FileStore) Exists(path string) (bool, error) {
	_, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// Size returns the physical size of a local SSTable.
func (FileStore) Size(path string) (int64, error) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}

// State returns the current physical state of path.
func (FileStore) State(path string) (FileState, error) {
	tombstoned, err := IsTombstone(path)
	if errors.Is(err, os.ErrNotExist) {
		return FileMissing, nil
	}
	if err != nil {
		return FileMissing, err
	}
	if tombstoned {
		return FileTombstoned, nil
	}
	return FileActive, nil
}

// Open opens an active SSTable for reading.
func (FileStore) Open(path string) (*Reader, error) {
	return NewReader(path)
}

// Retire marks an SSTable unavailable while leaving physical deletion to GC.
func (FileStore) Retire(path string) error {
	return MarkTombstone(path)
}

// Remove physically removes an SSTable. Missing paths are treated as already
// removed so cleanup operations remain idempotent.
func (FileStore) Remove(path string) error {
	err := os.Remove(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
