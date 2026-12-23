//go:build windows

package db

import (
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

func lockDatabaseDirectory(path string) (*os.File, error) {
	f, err := os.OpenFile(path+string(os.PathSeparator)+".eegdb-storage.lock", os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, fmt.Errorf("open database lock: %w", err)
	}
	if err = f.Chmod(0600); err == nil {
		err = windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{})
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
	err := windows.UnlockFileEx(windows.Handle(f.Fd()), 0, 1, 0, &windows.Overlapped{})
	return errorsJoin(err, f.Close())
}
