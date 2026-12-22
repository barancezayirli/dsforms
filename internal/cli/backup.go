package cli

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/barancezayirli/formward/internal/backup"
)

// rename is a variable only for the tests, which make it refuse to cross from one
// folder to another, as it does when they are on two filesystems.
var rename = os.Rename

func (c command) backup(args []string) int {
	if len(args) == 0 || args[0] != "create" {
		return c.fail("Usage: formward backup create")
	}

	backupDir := os.Getenv("BACKUP_LOCAL_DIR")
	if backupDir == "" {
		return c.fail("Error: BACKUP_LOCAL_DIR is not set")
	}

	s, ok := c.open()
	if !ok {
		return 1
	}
	defer s.Close()

	exportPath, err := backup.Export(s.DB())
	if err != nil {
		return c.fail("Error creating backup: %v", err)
	}
	defer backup.Discard(exportPath)

	// Move to backup dir with timestamp filename
	timestamp := time.Now().Format("2006-01-02-150405")
	destPath := filepath.Join(backupDir, fmt.Sprintf("dsforms-backup-%s.db", timestamp))

	// Ensure backup dir exists
	if err := os.MkdirAll(backupDir, 0755); err != nil {
		return c.fail("Error creating backup directory: %v", err)
	}
	c.removeOldUnfinished(backupDir)

	if err := rename(exportPath, destPath); err != nil {
		// If rename fails (cross-device), copy
		if err := copyWhole(exportPath, destPath); err != nil {
			return c.fail("Error writing backup to %s: %v", destPath, err)
		}
	}

	fmt.Fprintf(c.out, "Backup created: %s\n", destPath)
	return 0
}

// unfinishedName is what copyWhole calls a copy that is not all there yet.
var unfinishedName = regexp.MustCompile(`^\.unfinished-[0-9]+-dsforms-backup-.*\.db$`)

// removeOldUnfinished removes the copies that commands which were stopped left
// behind. A copy younger than a day may still be written. What cannot be removed
// is said, and does not stop the backup.
func (c command) removeOldUnfinished(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		fmt.Fprintf(c.errOut, "Warning: cannot look for unfinished copies in %s: %v\n", dir, err)
		return
	}
	for _, entry := range entries {
		if !entry.Type().IsRegular() || !unfinishedName.MatchString(entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if err == nil && time.Since(info.ModTime()) < 24*time.Hour {
			continue
		}
		if err == nil {
			err = os.Remove(filepath.Join(dir, entry.Name()))
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			fmt.Fprintf(c.errOut, "Warning: cannot remove an unfinished copy: %v\n", err)
		}
	}
}

// copyWhole copies from to to, which gets its name only once all of it is on the
// disk: a script takes any file with a backup's name for a whole one.
func copyWhole(from, to string) (err error) {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	// Not a backup's start of a name. The rights are those 1.3.0 gave the copy.
	unfinished := filepath.Join(filepath.Dir(to), fmt.Sprintf(".unfinished-%d-%s", os.Getpid(), filepath.Base(to)))
	out, err := os.OpenFile(unfinished, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			if removeErr := os.Remove(unfinished); removeErr != nil {
				err = errors.Join(err, removeErr)
			}
		}
	}()
	_, err = io.Copy(out, in)
	if err == nil {
		err = out.Sync()
	}
	if err := errors.Join(err, out.Close()); err != nil {
		return err
	}
	return rename(unfinished, to)
}
