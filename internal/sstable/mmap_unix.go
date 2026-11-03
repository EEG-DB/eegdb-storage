//go:build darwin || linux

package sstable

import (
	"fmt"
	"os"
	"syscall"
)

func mapFileReadOnly(file *os.File, size int64) ([]byte, error) {
	if size <= 0 {
		return nil, fmt.Errorf("invalid mmap size: %d", size)
	}
	data, err := syscall.Mmap(int(file.Fd()), 0, int(size), syscall.PROT_READ, syscall.MAP_SHARED)
	if err != nil {
		return nil, fmt.Errorf("mmap: %w", err)
	}
	return data, nil
}

func unmapFile(data []byte) error {
	if len(data) == 0 {
		return nil
	}
	return syscall.Munmap(data)
}
