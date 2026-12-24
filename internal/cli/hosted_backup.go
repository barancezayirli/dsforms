package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/barancezayirli/formward/internal/backup"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
)

// now is the clock of what copies the service and puts an organization back. It is a
// variable only for the tests.
var now = time.Now

// The names of a copy of the whole service: a folder with service.db and orgs/<id>.db, as
// the service's own folder has them. wholeCopy begins the name of a whole one and of
// nothing else.
const (
	wholeCopy    = "formward-backup-"
	notWholeCopy = "not-whole-"
	unfinished   = ".unfinished-"
	stamp        = "2006-01-02-150405"
)

// unfinishedCopy is a folder that a copy which was stopped left.
var unfinishedCopy = regexp.MustCompile(`^\.unfinished-[0-9]+-formward-backup-[0-9]{4}-[0-9]{2}-[0-9]{2}-[0-9]{6}$`)

// removeOld removes what commands which were stopped left in the folder of the copies.
func (c command) removeOld(dir string, name *regexp.Regexp, kind fs.FileMode) {
	failed, err := backup.RemoveOld(dir, name, kind)
	if err != nil {
		fmt.Fprintf(c.errOut, "Warning: cannot look for unfinished copies in %s: %v\n", dir, err)
	}
	for _, err := range failed {
		fmt.Fprintf(c.errOut, "Warning: cannot remove an unfinished copy: %v\n", err)
	}
}

// onDisk returns once each of these files and folders is on the disk.
func onDisk(paths ...string) error {
	for _, path := range paths {
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		if err := errors.Join(f.Sync(), f.Close()); err != nil {
			return err
		}
	}
	return nil
}

// organizationsOf opens the databases of the organizations of the service in dir for a
// command: one at a time, so that none stays open, with room for what is done beside the
// one who writes.
func organizationsOf(dir string, ids func() ([]string, error)) *orgs.Orgs {
	return orgs.New(orgs.Options{Dir: dir, Limits: orgs.Limits{Open: 1, Most: 1, Idle: time.Hour, Connections: 3},
		Work: new(underway.Work), IDs: ids})
}

// organizationFile is where the database of an organization is in the folder of the
// service, and in a copy of it.
func organizationFile(dir, id string) string { return filepath.Join(dir, "orgs", id+".db") }

func (c command) hostedBackup(dir string, args []string) int {
	if len(args) == 0 || args[0] != "create" {
		return c.fail("Usage: formward backup create")
	}
	backups := os.Getenv("BACKUP_LOCAL_DIR")
	if backups == "" {
		return c.fail("Error: BACKUP_LOCAL_DIR is not set")
	}
	return c.onMain(dir, func(m *service.Main) int { return c.copyService(m, dir, backups) })
}

// copyService copies the whole service into a folder of backups, which has its name only
// once all of it is on the disk.
func (c command) copyService(m *service.Main, dir, backups string) int {
	if err := os.MkdirAll(backups, 0o700); err != nil {
		return c.fail("Error creating backup directory: %v", err)
	}
	c.removeOld(backups, unfinishedCopy, fs.ModeDir)
	name := wholeCopy + now().Format(stamp)
	folder := filepath.Join(backups, fmt.Sprintf("%s%d-%s", unfinished, os.Getpid(), name))
	if err := os.Mkdir(folder, 0o700); err != nil {
		return c.fail("Error creating backup: %v", err)
	}
	kept := false
	defer func() {
		if !kept {
			if err := os.RemoveAll(folder); err != nil {
				fmt.Fprintf(c.errOut, "Warning: cannot remove an unfinished copy: %v\n", err)
			}
		}
	}()

	unread, err := copyOrganizations(m, dir, folder)
	if err != nil {
		return c.fail("Error creating backup: %s", oneLine(err))
	}
	// The main database comes last, so that every form of a copy has its address in it.
	missing, err := copyMain(m, folder)
	if err != nil {
		return c.fail("Error creating backup: %s", oneLine(err))
	}
	missing = slices.DeleteFunc(missing, func(id string) bool { _, failed := unread[id]; return failed })
	if len(unread) > 0 {
		name = notWholeCopy + name
	}
	to := filepath.Join(backups, name)
	if err := onDisk(filepath.Join(folder, "orgs"), folder); err != nil {
		return c.fail("Error creating backup: %v", err)
	}
	// A folder with something in it is never replaced: two of one second do not meet.
	if err := rename(folder, to); err != nil {
		return c.fail("Error writing backup to %s: %v", to, err)
	}
	kept = true
	if err := onDisk(backups); err != nil {
		return c.fail("Error writing backup to %s: %v", to, err)
	}
	for _, id := range missing {
		fmt.Fprintf(c.out, "The database of organization %s, made meanwhile, is not in this copy.\n", id)
	}
	if len(unread) > 0 {
		for _, id := range slices.Sorted(maps.Keys(unread)) {
			fmt.Fprintf(c.errOut, "Error: the database of organization %s could not be copied: %s\n", id, oneLine(unread[id]))
		}
		return c.fail("Error: the copy is not whole. The others are in %s, which stays until you remove it.", to)
	}
	fmt.Fprintf(c.out, "Backup created: %s\n", to)
	return 0
}

// copyOrganizations copies the database of each organization that has one into folder.
// unread is those that could not be read, with why. err is what keeps the computer from
// making any copy.
func copyOrganizations(m *service.Main, dir, folder string) (unread map[string]error, err error) {
	if err := os.Mkdir(filepath.Join(folder, "orgs"), 0o700); err != nil {
		return nil, err
	}
	all, err := m.Organizations()
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, o := range all {
		// One whose database was never opened has none to copy.
		if _, err := os.Stat(organizationFile(dir, o.ID)); o.DatabaseToMake && errors.Is(err, fs.ErrNotExist) {
			continue
		}
		ids = append(ids, o.ID)
	}
	open := organizationsOf(dir, func() ([]string, error) { return ids, nil })
	defer func() { err = errors.Join(err, open.Close()) }()
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	unread = map[string]error{}
	var computer error
	done := map[string]bool{}
	failed := open.Each(ctx, func(o *orgs.Org) error {
		to := organizationFile(folder, o.ID)
		err := backup.CopyTo(o.Store.DB(), to)
		if err == nil {
			err = backup.ValidateWork(to)
		}
		if err == nil {
			err = store.SetLabel(to, store.Label{Organization: o.ID, Made: now()})
		}
		if err == nil {
			err = onDisk(to)
		}
		switch {
		case err == nil:
			done[o.ID] = true
		case backup.OfTheMachine(err):
			computer = err
			stop()
		default:
			unread[o.ID] = err
		}
		return nil
	})
	if computer != nil {
		return nil, computer
	}
	if failed != nil && backup.OfTheMachine(failed) {
		return nil, failed
	}
	for _, id := range ids {
		if done[id] {
			continue
		}
		if unread[id] == nil {
			// Its database could not be opened.
			unread[id] = failed
		}
		if err := os.Remove(organizationFile(folder, id)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
	}
	return unread, nil
}

// copyMain copies the main database into folder, and says which organizations it has a
// database of whose file is not there: they were made while this went on.
func copyMain(m *service.Main, folder string) (missing []string, err error) {
	// Whoever writes the addresses of an organization that was just put back is done first.
	if err := m.AfterOthers(); err != nil {
		return nil, err
	}
	to := filepath.Join(folder, "service.db")
	if err := backup.CopyServiceTo(m.DB(), to); err != nil {
		return nil, err
	}
	ids, err := service.MadeIn(to)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		if _, err := os.Stat(organizationFile(folder, id)); errors.Is(err, fs.ErrNotExist) {
			missing = append(missing, id)
		} else if err != nil {
			return nil, err
		}
	}
	return missing, onDisk(to)
}

// oneLine is an error as one line of what a command says.
func oneLine(err error) string { return strings.ReplaceAll(err.Error(), "\n", "; ") }
