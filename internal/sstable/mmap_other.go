//go:build !darwin && !linux && !windows

package sstable

import (
	"fmt"
	"io"
	"os"
)

func mapFileReadOnly(file *os.File, size int64) ([]byte, error) {
	if size <= 0 {
		return nil, fmt.Errorf("invalid read size: %d", size)
	}
	data := make([]byte, size)
	if _, err := io.ReadFull(file, data); err != nil {
		return nil, fmt.Errorf("read file: %w", err)
	}
	return data, nil
}

func unmapFile([]byte) error {
	return nil
}
