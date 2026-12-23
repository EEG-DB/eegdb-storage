package sstable

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

// WriteArchiveID puts the canonical signal digest between the fixed header
// and channel directory. Live SSTables have no such prefix. The directory
// offset is covered by the header CRC.
func (w *Writer) WriteArchiveID(id string) error {
	digest, err := hex.DecodeString(id)
	if err != nil || len(digest) != sha256.Size || w.file == nil || w.currentOffset != int64(w.header.Size()) {
		return fmt.Errorf("invalid archive ID or writer position")
	}
	if _, err := w.file.Write(digest); err != nil {
		return err
	}
	w.currentOffset += sha256.Size
	return nil
}

// ArchiveID checks the same mapped image used by subsequent range queries.
func (r *Reader) ArchiveID() string {
	start := r.header.Size()
	end := start + sha256.Size
	if r.header.ChannelDirOffset != uint64(end) || len(r.data) < end {
		return ""
	}
	return hex.EncodeToString(r.data[start:end])
}
