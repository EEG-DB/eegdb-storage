//go:build !unix && !windows

package db

import (
	"fmt"
	"os"
)

func lockDatabaseDirectory(path string) (*os.File, error) {
	f, err := os.OpenFile(path+string(os.PathSeparator)+".eegdb-storage.lock", os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		return nil, fmt.Errorf("database directory is already open or cannot be locked: %w", err)
	}
	return f, nil
}
func unlockDatabaseDirectory(f *os.File) error {
	if f == nil {
		return nil
	}
	path := f.Name()
	return errorsJoin(f.Close(), os.Remove(path))
}
