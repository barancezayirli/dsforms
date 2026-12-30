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
	"syscall"
	"time"

	"github.com/barancezayirli/formward/internal/backup"
	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/sqlfile"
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
func (c command) removeOld(dir string, name *regexp.Regexp, kind fs.FileMode, age time.Duration) {
	failed, err := backup.RemoveOlder(dir, name, kind, age)
	// Where there is no folder there is nothing left in it: whoever writes there says so.
	if err != nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR) {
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
	return orgs.New(orgs.Options{Dir: dir, Limits: orgs.Limits{Open: 1, Most: 1, Idle: time.Hour, Connections: 3, Kept: 3},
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
	c.removeOld(backups, unfinishedCopy, fs.ModeDir, backup.Abandoned)
	// What a restore left is cleared only while none is at work.
	unlock, held, err := lockService(dir, syscall.LOCK_EX|syscall.LOCK_NB)
	if err != nil {
		return c.fail("Error creating backup: %v", err)
	}
	if held {
		c.clearLeftovers(dir, backups, leftFor)
		unlock()
	}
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
		return c.notCopied(backups, err)
	}
	// The main database comes last, so that every form of a copy has its address in it.
	missing, err := copyMain(m, folder)
	if err != nil {
		return c.notCopied(backups, err)
	}
	// One that was deleted while this went on is in no copy, whole or not: the main database,
	// which is copied last, says which those are.
	if err := leaveOutGone(folder, unread); err != nil {
		return c.fail("Error creating backup: %s", oneLine(err))
	}
	missing = slices.DeleteFunc(missing, func(id string) bool { _, failed := unread[id]; return failed })
	cut, err := cutOff(dir)
	if err != nil {
		return c.fail("Error creating backup: %s", oneLine(err))
	}
	whole := len(unread) == 0 && len(cut) == 0
	if !whole {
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
	if !whole {
		for _, id := range slices.Sorted(maps.Keys(unread)) {
			fmt.Fprintf(c.errOut, "Error: the database of organization %s could not be copied: %s\n", id, oneLine(unread[id]))
		}
		for _, id := range cut {
			fmt.Fprintf(c.errOut, "Error: a restore of organization %s was cut off. Finish it first: formward org restore %s <folder or file>\n", id, id)
		}
		return c.fail("Error: the copy is not whole. What could be copied is in %s, which stays until you remove it or a later copy finds it older than KEEP_BACKUPS_DAYS.", to)
	}
	fmt.Fprintf(c.out, "Backup created: %s\n", to)
	return c.removeOldCopies(dir, backups, name)
}

// A copy that is too old gets this before its name, and is removed then: what is left of one
// that could not be removed whole has no copy's name.
const removing = ".removing-"

var removingCopy = regexp.MustCompile(`^\.removing-(not-whole-)?formward-backup-[0-9]{4}-[0-9]{2}-[0-9]{2}-[0-9]{6}$`)

// removeOldCopies removes the copies, whole or not, that are older than KEEP_BACKUPS_DAYS by
// the time in their name: it is how long the page about privacy says that they are there. It
// is for after a new whole one, which newest names. That one and the newest whole one before it
// stay, however old, and wholeBefore says which that second one is. One dated more than a day
// after now is named. One that has no organization in common with the new one is of another
// service, or from before this one lost what it had, and stays too. While a restore is at work
// nothing goes: it may read one.
func (c command) removeOldCopies(dir, backups, newest string) int {
	days, err := config.BackupDays()
	if err != nil {
		return c.fail("Error: the copy is made, and no old one is removed: %v", err)
	}
	unlock, held, err := lockService(dir, syscall.LOCK_EX|syscall.LOCK_NB)
	if err != nil {
		return c.fail("Error: the copy is made, and no old one is removed: %v", err)
	}
	if !held {
		fmt.Fprintln(c.out, "No old copy is removed now: a restore or another copy is at work.")
		return 0
	}
	defer unlock()
	entries, err := os.ReadDir(backups)
	if err != nil {
		return c.fail("Error: the copy is made, and no old one is removed: %v", err)
	}
	current, err := organizationsIn(filepath.Join(backups, newest))
	if err != nil {
		return c.fail("Error: the copy is made, and no old one is removed: %v", err)
	}
	before := wholeBefore(backups, entries, newest, current)
	var old []string
	code := 0
	for _, entry := range entries {
		made, ours := copyMade(entry.Name())
		if ours && entry.IsDir() && made.Sub(now()) > 24*time.Hour {
			code = c.fail("Error: %s is dated more than a day after now and stays: look at the clock, then remove it or move it away", entry.Name())
		}
		if !ours || !entry.IsDir() || now().Sub(made) <= time.Duration(days)*24*time.Hour {
			continue
		}
		path := filepath.Join(backups, entry.Name())
		if asMade, err := holdsACopy(path); err != nil {
			code = c.fail("Error: cannot look into the old copy %s: %s", entry.Name(), oneLine(err))
		} else if !asMade {
			code = c.fail("Error: %s is older than KEEP_BACKUPS_DAYS and stays: it holds something that no copy has", entry.Name())
		} else if theirs, err := organizationsIn(path); err != nil {
			code = c.fail("Error: cannot look into the old copy %s: %s", entry.Name(), oneLine(err))
		} else if len(theirs) > 0 && !shares(theirs, current) {
			code = c.fail("Error: %s is older than KEEP_BACKUPS_DAYS and stays: it has none of the organizations of the new copy", entry.Name())
		} else if entry.Name() == before {
			continue
		} else if err := os.Rename(path, filepath.Join(backups, removing+entry.Name())); err != nil {
			code = c.fail("Error: cannot remove the old copy %s: %v", entry.Name(), err)
		} else {
			old = append(old, entry.Name())
		}
	}
	// Those of this run, and what an earlier one could not remove.
	failed, err := backup.RemoveOlder(backups, removingCopy, fs.ModeDir, 0)
	if err != nil {
		failed = append(failed, err)
	}
	for _, err := range failed {
		code = c.fail("Error: cannot remove an old copy: %v", err)
	}
	for _, name := range old {
		if _, err := os.Lstat(filepath.Join(backups, removing+name)); errors.Is(err, fs.ErrNotExist) {
			fmt.Fprintf(c.out, "Removed the old copy %s\n", name)
		}
	}
	return code
}

// organizationsIn are the names of the databases of organizations in a copy.
func organizationsIn(folder string) (names []string, err error) {
	databases, err := os.ReadDir(filepath.Join(folder, "orgs"))
	for _, one := range databases {
		names = append(names, one.Name())
	}
	return names, err
}

// shares says whether one of theirs is among current.
func shares(theirs, current []string) bool {
	return slices.ContainsFunc(theirs, func(name string) bool { return slices.Contains(current, name) })
}

// apart is how long before the new copy the second one that stays was made, where there is such
// a one: what is wrong with the data today is in every copy of today. It is less than a day, as
// a timer comes a little early or late.
const apart = 22 * time.Hour

// wholeBefore is the name of the second copy that stays: the newest whole one made at least
// apart before newest, else the newest whole one before it, and "" where there is none. A folder
// with the name of one and without service.db or orgs is none. One that has an organization of
// current goes before any that has none: a copy of another service, or of an empty folder, is no
// second copy of this one.
func wholeBefore(backups string, entries []fs.DirEntry, newest string, current []string) (name string) {
	last, _ := copyMade(newest)
	var found time.Time
	var ofThis, early bool
	for _, entry := range entries {
		made, ours := copyMade(entry.Name())
		if !ours || !entry.IsDir() || !strings.HasPrefix(entry.Name(), wholeCopy) || !made.Before(last) {
			continue
		}
		folder := filepath.Join(backups, entry.Name())
		main, mainErr := os.Lstat(filepath.Join(folder, "service.db"))
		databases, orgsErr := os.Lstat(filepath.Join(folder, "orgs"))
		if mainErr != nil || orgsErr != nil || !main.Mode().IsRegular() || !databases.IsDir() {
			continue
		}
		theirs, err := organizationsIn(folder)
		same := err == nil && shares(theirs, current)
		old := last.Sub(made) >= apart
		if name == "" || same && !ofThis || same == ofThis && (old && !early || old == early && made.After(found)) {
			name, found, ofThis, early = entry.Name(), made, same, old
		}
	}
	return name
}

// copyMade is when the copy with this name was made, where it is the name of a copy.
func copyMade(name string) (time.Time, bool) {
	at, is := strings.CutPrefix(strings.TrimPrefix(name, notWholeCopy), wholeCopy)
	made, err := time.ParseInLocation(stamp, at, now().Location())
	return made, is && err == nil && made.Format(stamp) == at
}

// holdsACopy says that a folder has what a copy is made of and nothing else: service.db, and
// orgs with databases. Whoever put something else there uses it.
func holdsACopy(folder string) (bool, error) {
	top, err := os.ReadDir(folder)
	if err != nil || len(top) != 2 || top[0].Name() != "orgs" || !top[0].IsDir() || top[1].Name() != "service.db" || !top[1].Type().IsRegular() {
		return false, err
	}
	databases, err := os.ReadDir(filepath.Join(folder, "orgs"))
	for _, one := range databases {
		if !one.Type().IsRegular() || !strings.HasSuffix(one.Name(), ".db") {
			return false, nil
		}
	}
	return err == nil, err
}

// cutOff are the organizations of which a restore was cut off: one may be without the
// addresses of its forms, or be what its owner wants to have replaced. While a restore is at
// work its note is not that of a cut off one, and none is said.
func cutOff(dir string) (ids []string, err error) {
	unlock, held, err := lockService(dir, syscall.LOCK_EX|syscall.LOCK_NB)
	if err != nil || !held {
		return nil, err
	}
	defer unlock()
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		// One that ends in .next is a note that was being written, beside its note or alone.
		if id, is := strings.CutPrefix(entry.Name(), cutPrefix); is && !strings.HasSuffix(id, ".next") {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// copyOrganizations copies the database of each organization that has one into folder.
// unread is those that could not be read, each with why. err is what keeps the place that is
// written to from taking any copy.
func copyOrganizations(m *service.Main, dir, folder string) (unread map[string]error, err error) {
	databases := filepath.Join(folder, "orgs")
	if err := os.Mkdir(databases, 0o700); err != nil {
		return nil, err
	}
	all, err := m.Organizations()
	if err != nil {
		return nil, err
	}
	open := organizationsOf(dir, nil)
	defer func() { err = errors.Join(err, open.Close()) }()
	unread = map[string]error{}
	for _, one := range all {
		// One whose database was never opened has none to copy.
		if _, err := os.Stat(organizationFile(dir, one.ID)); one.DatabaseToMake && errors.Is(err, fs.ErrNotExist) {
			continue
		}
		to, copying := organizationFile(folder, one.ID), false
		err := open.UseBehind(context.Background(), one.ID, func(o *orgs.Org) error {
			copying = true
			if err := backup.CopyTo(o.Store.DB(), to, backup.Disk{Free: freeRoom}); err != nil {
				return err
			}
			if err := backup.ValidateWork(to); err != nil {
				return err
			}
			if err := store.SetLabel(to, store.Label{Organization: o.ID, Made: now()}); err != nil {
				return err
			}
			return onDisk(to)
		})
		if err == nil {
			continue
		}
		if copying && backup.OfTheMachine(err) || !takesFiles(databases) {
			return nil, err
		}
		unread[one.ID] = err
		if removeErr := sqlfile.Remove(to); removeErr != nil {
			return nil, errors.Join(err, removeErr)
		}
	}
	return unread, nil
}

// leaveOutGone removes from the copy in folder the database of each organization that its
// main database doesn't have, or has as being deleted, and takes those out of unread.
func leaveOutGone(folder string, unread map[string]error) error {
	stays, err := service.StaysIn(filepath.Join(folder, "service.db"))
	if err != nil {
		return err
	}
	there := map[string]bool{}
	for _, id := range stays {
		there[id] = true
	}
	maps.DeleteFunc(unread, func(id string, _ error) bool { return !there[id] })
	copies, err := os.ReadDir(filepath.Join(folder, "orgs"))
	if err != nil {
		return err
	}
	for _, one := range copies {
		if id, is := strings.CutSuffix(one.Name(), ".db"); is && !there[id] {
			if err := os.Remove(organizationFile(folder, id)); err != nil {
				return err
			}
		}
	}
	return nil
}

// takesFiles says whether a file can be made in dir.
func takesFiles(dir string) bool {
	f, err := os.CreateTemp(dir, ".probe-*")
	if err != nil {
		return false
	}
	return errors.Join(f.Close(), os.Remove(f.Name())) == nil
}

// copyMain copies the main database into folder, and says which organizations it has a
// database of whose file is not there: they were made while this went on.
func copyMain(m *service.Main, folder string) (missing []string, err error) {
	// Whoever writes the addresses of an organization that was just put back is done first.
	if err := m.AfterOthers(); err != nil {
		return nil, err
	}
	to := filepath.Join(folder, "service.db")
	if err := backup.CopyServiceTo(m.DB(), to, backup.Disk{Free: freeRoom}); err != nil {
		return nil, err
	}
	if err := backup.MarkCopied(to, now()); err != nil {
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
