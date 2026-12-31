package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/barancezayirli/formward/internal/backup"
	"github.com/barancezayirli/formward/internal/store"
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

	exportPath, err := backup.Export(s.DB(), backup.Disk{Free: freeRoom})
	if err != nil {
		return c.notCopied("the temporary folder", err)
	}
	defer backup.Discard(exportPath)

	// Move to backup dir with timestamp filename
	timestamp := time.Now().Format(stamp)
	destPath := filepath.Join(backupDir, fmt.Sprintf("dsforms-backup-%s.db", timestamp))

	// Ensure backup dir exists
	if err := os.MkdirAll(backupDir, 0755); err != nil {
		return c.fail("Error creating backup directory: %v", err)
	}
	// The copies that commands which were stopped left there.
	c.removeOld(backupDir, unfinishedName, 0, backup.Abandoned)

	if err := rename(exportPath, destPath); err != nil {
		// If rename fails (cross-device), copy
		if err := copyWhole(exportPath, destPath); err != nil {
			if _, out := backup.OutOfRoom(err); out {
				return c.notCopied(backupDir, err)
			}
			return c.fail("Error writing backup to %s: %v", destPath, err)
		}
	}

	fmt.Fprintf(c.out, "Backup created: %s\n", destPath)
	return 0
}

// stamp is how the time of a copy stands in its name, and stampShape what finds one there.
const (
	stamp      = "2006-01-02-150405"
	stampShape = `[0-9]{4}-[0-9]{2}-[0-9]{2}-[0-9]{6}`
)

// unfinishedName is what copyWhole calls a copy that is not all there yet: the
// number of its process, then the name of a backup, which has its time and
// nothing else.
var unfinishedName = regexp.MustCompile(`^\.unfinished-[0-9]+-dsforms-backup-` + stampShape + `\.db$`)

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

// notCopied says why a copy was not made. where is the folder it was written in.
func (c command) notCopied(where string, err error) int {
	said := oneLine(err)
	if short, out := backup.OutOfRoom(err); out {
		said = store.NoRoomToCopy(where, short)
	}
	return c.fail("Error creating backup: %s", said)
}
