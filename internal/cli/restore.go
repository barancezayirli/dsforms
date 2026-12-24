package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"math/rand/v2"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"syscall"

	"github.com/barancezayirli/formward/internal/backup"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/sqlfile"
	"github.com/barancezayirli/formward/internal/store"
)

// "formward org restore" puts one organization back from a copy of the service (ORG-R19).

const orgRestoreUsage = "Usage: formward org restore <organization> <folder or file>"

// replacedName begins the name of the copy of what a restore replaced, which is a file in
// the folder of the copies.
const replacedName = "before-restore-"

// unfinishedReplaced is what a restore that was stopped left of such a copy.
var unfinishedReplaced = regexp.MustCompile(`^\.unfinished-[0-9]+-before-restore-.*\.db(-journal|-wal|-shm)?$`)

// refusal is why something is not a copy that can be put back, as a command says it.
type refusal string

func (r refusal) Error() string { return string(r) }

func refuse(format string, args ...any) error { return refusal(fmt.Sprintf(format, args...)) }

func (c command) restore(dir string, args []string) int {
	if len(args) != 2 {
		return c.fail(orgRestoreUsage)
	}
	backups := os.Getenv("BACKUP_LOCAL_DIR")
	if backups == "" {
		return c.fail("Error: BACKUP_LOCAL_DIR is not set, and what is there now is copied into it first")
	}
	return c.onMain(dir, func(m *service.Main) int {
		r := &restoring{command: c, main: m, dir: dir, backups: backups, organization: args[0]}
		if err := r.run(args[1]); err != nil {
			return c.fail("Error: %s", oneLine(err))
		}
		return 0
	})
}

// restoring is one run of the command.
type restoring struct {
	command
	main         *service.Main
	dir, backups string
	organization string

	name    string      // the organization's, as its owner typed it
	label   store.Label // of the copy
	inPlace bool        // the organization's database has the copy
}

func (r *restoring) run(given string) error {
	// One restore at a time, of any organization: what is noted for one that is stopped
	// is then that of one that no longer runs.
	unlock, err := r.alone()
	if err != nil {
		return err
	}
	defer unlock()
	of, err := r.main.Organization(r.organization)
	if errors.Is(err, service.ErrNotFound) {
		return refuse("there is no organization %q", r.organization)
	}
	if err != nil {
		return err
	}
	r.name = of.Name
	staged, err := r.stage(given)
	if err != nil {
		return err
	}
	defer backup.Discard(staged)
	return r.into(staged)
}

// alone waits until no other restore of this service runs. The lock goes with the program.
func (r *restoring) alone() (unlock func(), err error) {
	f, err := os.Open(r.dir)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return nil, errors.Join(fmt.Errorf("lock %s: %w", r.dir, err), f.Close())
	}
	return func() {
		if err := f.Close(); err != nil {
			log.Printf("closing %s: %v", r.dir, err)
		}
	}, nil
}

// stage copies what is given to a place of its own, and refuses it when it is not a sound
// copy of this organization.
func (r *restoring) stage(given string) (staged string, err error) {
	file, err := r.fileOf(given)
	if err != nil {
		return "", err
	}
	copied, err := backup.Stage(file)
	if err != nil {
		return "", err
	}
	defer func() {
		if err != nil {
			backup.Discard(copied)
		}
	}()
	// Whether it is sound is asked first: nothing it says of itself counts before that.
	if err := backup.ValidateWork(copied); err != nil {
		return "", unusable(file, err)
	}
	r.label, err = store.LabelOf(copied)
	switch {
	case errors.Is(err, store.ErrNoLabel):
		return "", refuse("%s does not say whose copy it is", file)
	case err != nil:
		return "", unusable(file, err)
	case r.label.Organization != r.organization:
		return "", refuse("%s is a copy of another organization", file)
	}
	return copied, nil
}

// unusable says what is wrong with a file that could not be read as a copy.
func unusable(file string, err error) error {
	var coded interface{ Code() int }
	switch {
	case backup.OfTheMachine(err):
		return fmt.Errorf("%s could not be read: %w", file, err)
	case errors.Is(err, backup.ErrDamaged), errors.As(err, &coded) && coded.Code()&0xff == 11: // SQLITE_CORRUPT
		return refuse("%s is damaged", file)
	}
	return refuse("%s is not a copy of an organization", file)
}

// fileOf is the file that is meant by what was given: a file, or the folder of a copy of
// the whole service. It is only looked at.
func (r *restoring) fileOf(given string) (string, error) {
	info, err := regularOrFolder(given)
	if err != nil {
		return "", err
	}
	file := given
	if info.IsDir() {
		file = organizationFile(given, r.organization)
		info, err = regularOrFolder(file)
		if errors.Is(err, fs.ErrNotExist) {
			return "", refuse("%s has no copy of this organization", given)
		}
		if err != nil {
			return "", err
		}
		if info.IsDir() {
			return "", refuse("%s is not a copy of an organization", file)
		}
	}
	// A copy is one file. One with a log beside it is a database in use, and what is in
	// the log would be left out.
	for _, ending := range []string{sqlfile.Journal, sqlfile.Log} {
		beside, err := os.Lstat(file + ending)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		if err == nil && beside.Size() > 0 {
			return "", refuse("%s is not a copy: it is a database in use", file)
		}
	}
	return file, nil
}

func regularOrFolder(path string) (fs.FileInfo, error) {
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, fmt.Errorf("%w%.0w", refuse("there is no such file or folder: %s", path), fs.ErrNotExist)
	case err != nil:
		return nil, err
	case info.Mode()&fs.ModeSymlink != 0:
		return nil, refuse("%s is a link: give the file itself", path)
	case info.Mode()&fs.ModeNamedPipe != 0:
		return nil, refuse("%s is a pipe", path)
	case !info.IsDir() && !info.Mode().IsRegular():
		return nil, refuse("%s is not a copy of an organization", path)
	}
	return info, nil
}

// into puts the staged copy into the organization's database.
func (r *restoring) into(staged string) (err error) {
	open := organizationsOf(r.dir, nil)
	defer func() {
		if closeErr := open.Close(); closeErr != nil {
			log.Printf("organization %s: closing its database: %v", r.organization, closeErr)
		}
	}()
	// One whose file is not there is made: that is also how a lost one is put back.
	path := organizationFile(r.dir, r.organization)
	made := false
	switch _, err := os.Stat(path); {
	case errors.Is(err, fs.ErrNotExist):
		if err := open.Make(r.organization); err != nil {
			return err
		}
		made = true
	case err != nil:
		return err
	}
	err = open.Use(context.Background(), r.organization, func(o *orgs.Org) error { return r.replace(o.Store, staged) })
	if err == nil || !made || r.inPlace {
		return err
	}
	// Left there, an empty one would read as an organization that has nothing.
	closed := open.Close()
	for _, ending := range sqlfile.Files() {
		if removeErr := os.Remove(path + ending); removeErr != nil && !errors.Is(removeErr, fs.ErrNotExist) {
			closed = errors.Join(closed, removeErr)
		}
	}
	return errors.Join(err, closed)
}

// replace makes the one write into s, with what goes before and after it, and says what it did.
func (r *restoring) replace(s *store.Store, staged string) error {
	note, cut, err := readCut(r.dir, r.organization)
	if err != nil {
		return err
	}
	before, err := store.Restoring{Store: s}.Mark()
	if err != nil {
		return err
	}
	earlier, wasMade := note.made(before)
	w := &write{restoring: r, store: s, cut: cut, note: note, earlier: earlier, mark: before}
	for w.mark == before || w.mark == 0 {
		w.mark = rand.Int32() //nolint:gosec // it only has to differ from the last one
	}
	defer w.close()

	err = backup.RestoreOrganization(store.Restoring{Store: s, Put: w.put}, staged)
	if err != nil && w.kept != "" {
		err = w.afterFailure(err)
	}
	if err != nil {
		switch {
		case errors.Is(err, store.ErrNewer):
			return refuse("the copy is of a newer version than this program: update the program first")
		case w.inPlace:
			return fmt.Errorf("the copy is in place, and not all that follows it is done: %w. Run the same command again", err)
		case wasMade:
			return fmt.Errorf("the organization was not put back now: %w. The copy of the restore that was cut off is in place", err)
		}
		return fmt.Errorf("the organization was not put back, and nothing was changed: %w", err)
	}
	r.says(w, cut, wasMade)
	return nil
}

func (r *restoring) says(w *write, cut, wasMade bool) {
	fmt.Fprintf(r.out, "Put back organization %s %q from its copy of %s UTC.\n", r.organization, r.name, r.label.Made.Format("2006-01-02 15:04"))
	fmt.Fprintf(r.out, "%s and %s came back.\n", sender.Counted(w.holds.Forms, "form", "forms"), sender.Counted(w.holds.Messages, "message", "messages"))
	fmt.Fprintf(r.out, "What was there until now is in %s\n", w.kept)
	switch {
	case wasMade:
		fmt.Fprintln(r.out, "An earlier restore was cut off after its copy was in place. The rest of it is done now too.")
	case cut:
		fmt.Fprintln(r.out, "An earlier restore was cut off, and nothing was changed by it.")
	}
	for _, a := range w.taken {
		fmt.Fprintf(r.out, "The %s %s has no address any more: it is not this organization's now.\n", a.Of, a.ID)
	}
}

// write is the one write of a restore, and what belongs to it.
type write struct {
	*restoring
	store   *store.Store
	cut     bool
	note    cutNote // as it was found
	earlier cutEntry
	mark    int32

	main    *service.PutBack
	kept    string // the copy of what is there now
	noted   bool   // the note was written
	present []service.Address
	gone    []string
	holds   store.Holds
	taken   []service.Address
}

// put is all that changes something: the organization's database in one write, and then
// its addresses in the main database.
func (w *write) put(staged string) (err error) {
	w.holds, err = store.Restoring{Store: w.store}.Replace(staged, w.meanwhile)
	if err != nil {
		return err
	}
	w.inPlace = true
	w.taken, err = w.main.Addresses(w.present, w.gone)
	if err != nil {
		return err
	}
	// Left behind, it has the next restore do again what is done.
	if err := removeCut(w.dir, w.organization); err != nil {
		log.Printf("organization %s: the note of its restore could not be removed: %v", w.organization, err)
	}
	return nil
}

// meanwhile is what is done with the turn to write taken and before anything is changed.
func (w *write) meanwhile(here, comes []store.Named) (store.Replacement, error) {
	none := store.Replacement{}
	// The note comes before all else, and keeps what an earlier one has to finish.
	entries := []cutEntry{}
	if w.earlier.Mark != 0 {
		entries = append(entries, w.earlier)
	}
	if err := writeCut(w.dir, w.organization, cutNote{Entries: entries}); err != nil {
		return none, err
	}
	w.noted = true
	if err := w.keep(); err != nil {
		return none, fmt.Errorf("what is there now could not be copied first: %w", err)
	}
	var err error
	if w.main, err = w.restoring.main.BeginPutBack(w.organization); err != nil {
		return none, err
	}

	coming := map[string]bool{}
	for _, n := range comes {
		coming[n.ID] = true
		of := service.AForm
		if n.Waitlist {
			of = service.AWaitlist
		}
		w.present = append(w.present, service.Address{ID: n.ID, Of: of})
	}
	// What is here and does not come was made since the copy, and so was what an earlier
	// restore that was cut off had still to note.
	gone := slices.Clone(w.earlier.Gone)
	for _, n := range here {
		gone = append(gone, n.ID)
	}
	slices.Sort(gone)
	w.gone = slices.DeleteFunc(slices.Compact(gone), func(id string) bool { return coming[id] })
	if err := writeCut(w.dir, w.organization, cutNote{Entries: append(entries, cutEntry{Mark: w.mark, Gone: w.gone})}); err != nil {
		return none, err
	}
	return store.Replacement{Stop: w.main.Departed, Mark: w.mark}, nil
}

// keep copies what is there now into the folder of the copies.
func (w *write) keep() (err error) {
	if err := os.MkdirAll(w.backups, 0o700); err != nil {
		return err
	}
	w.removeOld(w.backups, unfinishedReplaced, 0)
	name := replacedName + w.organization + "-" + now().Format(stamp)
	unfinishedCopy := filepath.Join(w.backups, fmt.Sprintf("%s%d-%s.db", unfinished, os.Getpid(), name))
	defer func() {
		if err != nil {
			if removeErr := os.Remove(unfinishedCopy); removeErr != nil && !errors.Is(removeErr, fs.ErrNotExist) {
				err = errors.Join(err, removeErr)
			}
		}
	}()
	if err := backup.CopyTo(w.store.DB(), unfinishedCopy); err != nil {
		return err
	}
	if err := store.SetLabel(unfinishedCopy, store.Label{Organization: w.organization, Made: now()}); err != nil {
		return err
	}
	if err := onDisk(unfinishedCopy); err != nil {
		return err
	}
	// No other restore runs, so a name that is free stays free.
	to := filepath.Join(w.backups, name+".db")
	for n := 2; ; n++ {
		if _, err := os.Lstat(to); errors.Is(err, fs.ErrNotExist) {
			break
		} else if err != nil {
			return err
		}
		to = filepath.Join(w.backups, fmt.Sprintf("%s-%d.db", name, n))
	}
	if err := rename(unfinishedCopy, to); err != nil {
		return err
	}
	w.kept = to
	return onDisk(w.backups)
}

// afterFailure looks at what a write that failed left. A write that was not made leaves no
// copy and no note of its own. Where that can't be seen, both stay.
func (w *write) afterFailure(failed error) error {
	if w.inPlace {
		return failed
	}
	mark, err := store.Restoring{Store: w.store}.Mark()
	if err != nil {
		return fmt.Errorf("%w; whether the copy was put back could not be read, and the same command says which: %w", failed, err)
	}
	if mark == w.mark {
		w.inPlace = true
		return failed
	}
	if err := os.Remove(w.kept); err != nil {
		return errors.Join(failed, err)
	}
	w.kept = ""
	return failed
}

// close gives the turn on, and takes the note back of a write that was not made.
func (w *write) close() {
	if w.main != nil {
		w.main.Close()
	}
	if w.inPlace || !w.noted || w.kept != "" {
		return
	}
	var err error
	if w.cut {
		err = writeCut(w.dir, w.organization, w.note)
	} else {
		err = removeCut(w.dir, w.organization)
	}
	if err != nil {
		log.Printf("organization %s: the note of its restore could not be taken back: %v", w.organization, err)
	}
}
