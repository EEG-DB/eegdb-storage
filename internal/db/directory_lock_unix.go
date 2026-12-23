//go:build unix

package db

import (
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

func lockDatabaseDirectory(path string) (*os.File, error) {
	f, err := os.OpenFile(path+"/.eegdb-storage.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, fmt.Errorf("open database lock: %w", err)
	}
	if err = f.Chmod(0600); err == nil {
		err = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB)
	}
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("database directory is already open or cannot be locked: %w", err)
	}
	return f, nil
}
func unlockDatabaseDirectory(f *os.File) error {
	if f == nil {
		return nil
	}
	err := unix.Flock(int(f.Fd()), unix.LOCK_UN)
	return errorsJoin(err, f.Close())
}
