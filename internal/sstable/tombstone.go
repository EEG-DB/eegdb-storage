package sstable

import (
	"fmt"
	"os"

	"github.com/EEG-DB/eegdb-storage/internal/domain"
)

// IsTombstone reports whether the SSTable file header has the tombstone flag set.
func IsTombstone(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()

	buf := make([]byte, 64)
	if _, err := f.Read(buf); err != nil {
		return false, fmt.Errorf("read header: %w", err)
	}
	var h FileHeader
	if err := h.Deserialize(buf); err != nil {
		return false, err
	}
	if err := h.Validate(); err != nil {
		return false, err
	}
	return h.Flags&domain.FileFlagTombstone != 0, nil
}

// MarkTombstone sets the tombstone flag on an SSTable file. The file remains on
// disk but is no longer readable via NewReader until physical GC removes it.
func MarkTombstone(path string) error {
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return fmt.Errorf("open for tombstone: %w", err)
	}
	defer f.Close()

	buf := make([]byte, 64)
	if _, err := f.ReadAt(buf, 0); err != nil {
		return fmt.Errorf("read header: %w", err)
	}
	var h FileHeader
	if err := h.Deserialize(buf); err != nil {
		return fmt.Errorf("parse header: %w", err)
	}
	if err := h.Validate(); err != nil {
		return fmt.Errorf("validate header: %w", err)
	}
	if h.Flags&domain.FileFlagTombstone != 0 {
		return nil
	}

	h.Flags |= domain.FileFlagTombstone
	h.HeaderCRC32 = h.ComputeCRC()
	out := h.Serialize()
	if _, err := f.WriteAt(out, 0); err != nil {
		return fmt.Errorf("write header: %w", err)
	}
	if err := f.Sync(); err != nil {
		return fmt.Errorf("sync tombstone: %w", err)
	}
	return nil
}
