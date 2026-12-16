//go:build !windows

package ingest

func edfLibraryPath(path string) (string, bool) { return path, true }
