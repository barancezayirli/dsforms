//go:build !windows

package sqlfile

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

// HoldForRestore holds the folder of the database at name until release is
// called. It waits for another to let go of it for as long as wait, and fails
// where a folder can't be locked, as on some network drives.
func HoldForRestore(name string, wait time.Duration) (release func() error, err error) {
	folder, err := os.Open(filepath.Dir(name))
	if err != nil {
		return nil, fmt.Errorf("lock the folder of %s: %w", name, err)
	}
	for deadline := time.Now().Add(wait); ; time.Sleep(10 * time.Millisecond) {
		err = syscall.Flock(int(folder.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return folder.Close, nil // closing lets go of the lock
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) || !time.Now().Before(deadline) {
			return nil, errors.Join(fmt.Errorf("lock the folder of %s: %w", name, err), folder.Close())
		}
	}
}

// Restoring is ErrRestoring while a restore holds the folder of the database at
// name, another error when that can't be found out, and else nil.
//
// A folder that may not be read, or a file system that locks no folder, is nil:
// no restore can hold it there either.
func Restoring(name string) (err error) {
	folder, err := os.Open(filepath.Dir(name))
	if errors.Is(err, fs.ErrPermission) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("look for a restore of %s: %w", name, err)
	}
	defer func() { err = errors.Join(err, folder.Close()) }()
	if errors.Is(syscall.Flock(int(folder.Fd()), syscall.LOCK_SH|syscall.LOCK_NB), syscall.EWOULDBLOCK) {
		return ErrRestoring
	}
	return nil
}
