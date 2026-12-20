package ingest

import (
	"slices"
	"syscall"
	"unicode/utf8"
	"unsafe"
)

var (
	kernel32            = syscall.NewLazyDLL("kernel32.dll")
	wideCharToMultiByte = kernel32.NewProc("WideCharToMultiByte")
	multiByteToWideChar = kernel32.NewProc("MultiByteToWideChar")
)

// EDFlib passes a narrow string to fopen. Never let a lossy conversion
// silently select a different file for metadata and annotation parsing.
func edfLibraryPath(path string) (string, bool) {
	if utf8.RuneCountInString(path) == len(path) {
		return path, true
	}
	wide, err := syscall.UTF16FromString(path)
	if err != nil {
		return "", false
	}
	if native, ok := ansiPath(wide); ok {
		return native, true
	}
	// NTFS may expose an exact short-name alias even when the original
	// name cannot be expressed in the active code page.
	n, err := syscall.GetShortPathName(&wide[0], nil, 0)
	if err != nil || n == 0 {
		return "", false
	}
	short := make([]uint16, n)
	used, err := syscall.GetShortPathName(&wide[0], &short[0], n)
	if err != nil || used == 0 || used >= n {
		return "", false
	}
	return ansiPath(short[:used+1])
}

func ansiPath(wide []uint16) (string, bool) {
	const cpACP = 0
	// Include the NUL in both directions so Windows also handles UTF-8 ACP.
	buf := make([]byte, 4*len(wide))
	n, _, _ := wideCharToMultiByte.Call(cpACP, 0, uintptr(unsafe.Pointer(&wide[0])), uintptr(len(wide)),
		uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), 0, 0)
	if n == 0 {
		return "", false
	}
	back := make([]uint16, len(wide))
	used, _, _ := multiByteToWideChar.Call(cpACP, 0, uintptr(unsafe.Pointer(&buf[0])), n,
		uintptr(unsafe.Pointer(&back[0])), uintptr(len(back)))
	if int(used) != len(wide) || !slices.Equal(wide, back) {
		return "", false
	}
	return string(buf[:n-1]), true
}
