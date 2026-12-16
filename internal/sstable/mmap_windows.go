package sstable

import (
	"fmt"
	"math"
	"os"
	"runtime"
	"syscall"
	"unsafe"
)

func mapFileReadOnly(file *os.File, size int64) ([]byte, error) {
	if size <= 0 || size > math.MaxInt {
		return nil, fmt.Errorf("invalid mmap size: %d", size)
	}
	mapping, err := syscall.CreateFileMapping(syscall.Handle(file.Fd()), nil, syscall.PAGE_READONLY, 0, 0, nil)
	runtime.KeepAlive(file)
	if err != nil {
		return nil, fmt.Errorf("CreateFileMapping: %w", err)
	}
	// The view holds its own reference after both handles close. Reader.Close
	// releases the view on parse failure, cache eviction or explicit close.
	defer syscall.CloseHandle(mapping)
	addr, err := syscall.MapViewOfFile(mapping, syscall.FILE_MAP_READ, 0, 0, uintptr(size))
	if err != nil {
		return nil, fmt.Errorf("MapViewOfFile: %w", err)
	}
	// MapViewOfFile returns a system-owned address in a pointer-sized word.
	// The mapping stays at that address until UnmapViewOfFile.
	base := *(**byte)(unsafe.Pointer(&addr))
	return unsafe.Slice(base, int(size)), nil
}

func unmapFile(data []byte) error {
	if len(data) == 0 {
		return nil
	}
	return syscall.UnmapViewOfFile(uintptr(unsafe.Pointer(&data[0])))
}
