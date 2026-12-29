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
	"time"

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
const replacedName = orgs.ReplacedPrefix

// What a restore that was stopped left: of such a copy, and of a database that it made
// beside the place of a lost one.
var (
	unfinishedReplaced = regexp.MustCompile(`^\.unfinished-[0-9]+-before-restore-.*\.db(-journal|-wal|-shm)?$`)
	unfinishedDatabase = regexp.MustCompile(`^\.unfinished-[0-9]+-.*\.db(-journal|-wal|-shm)?$`)
)

// leftFor is how long what a stopped command left is kept in the service's own folders and
// that of its copies.
const leftFor = time.Hour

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

	name  string      // the organization's, as its owner typed it
	file  string      // the copy that is meant by what was given
	label store.Label // of the copy
	done  func()      // gives back the room that was taken for it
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
	// No other restore of this service runs, so a database that one began is nobody's.
	r.clearLeftovers(r.dir, r.backups, 0)

	there := true
	if _, err := os.Stat(organizationFile(r.dir, r.organization)); errors.Is(err, fs.ErrNotExist) {
		there = false
	} else if err != nil {
		return err
	}
	if there {
		if finished, err := r.finishEarlier(); finished || err != nil {
			return err
		}
	}
	staged, err := r.stage(given)
	if err != nil {
		return err
	}
	defer backup.Discard(staged)
	defer r.done()
	if !there {
		return r.makeLost(staged)
	}
	return r.use(func(s *store.Store) error { return r.replace(s, staged) })
}

// use does something with the organization's database, which is there.
func (r *restoring) use(do func(*store.Store) error) (err error) {
	open := organizationsOf(r.dir, nil)
	defer func() {
		if closeErr := open.Close(); closeErr != nil {
			log.Printf("organization %s: closing its database: %v", r.organization, closeErr)
		}
	}()
	return open.Use(context.Background(), r.organization, func(o *orgs.Org) error { return do(o.Store) })
}

// alone waits until no other restore of this service runs. The lock goes with the program.
func (r *restoring) alone() (unlock func(), err error) {
	unlock, _, err = lockService(r.dir, syscall.LOCK_EX)
	return unlock, err
}

// lockService locks the folder of the service in dir, how flock is told to. With
// syscall.LOCK_NB, held is false where a restore has it.
func lockService(dir string, how int) (unlock func(), held bool, err error) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, false, err
	}
	if err := syscall.Flock(int(f.Fd()), how); err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, false, f.Close()
		}
		return nil, false, errors.Join(fmt.Errorf("lock %s: %w", dir, err), f.Close())
	}
	return func() {
		if err := f.Close(); err != nil {
			log.Printf("closing %s: %v", dir, err)
		}
	}, true, nil
}

// clearLeftovers removes what restores that were stopped left, each a file with every message
// of an organization. It is for whoever holds the service's lock: none of this service is
// then at work. databases is how old a database that was begun must be to go.
func (c command) clearLeftovers(dir, backups string, databases time.Duration) {
	c.removeOld(filepath.Join(dir, "orgs"), unfinishedDatabase, 0, databases)
	c.removeOld(backups, unfinishedReplaced, 0, leftFor)
	// The temporary folder is the whole computer's: another service's restore may be at work.
	c.removeOld(os.TempDir(), backup.StagedFolder, fs.ModeDir, backup.Abandoned)
}

// takeRoom has the room that putting in back takes on the disk of the databases, as the page of
// an install asks for it, and refuses where it is not there. Where that can't be read nothing
// is refused for it: the disk says so itself.
func (r *restoring) takeRoom(in *os.File) (release func(), err error) {
	of, err := in.Stat()
	if err != nil {
		return nil, fmt.Errorf("how large the copy is: %w", err)
	}
	var rooms sqlfile.Rooms
	release, short, err := rooms.Take(freeRoom, filepath.Join(r.dir, "orgs", "restore"), sqlfile.CopyTimes*of.Size())
	switch {
	case err != nil:
		log.Printf("restore: %v", err)
		return func() {}, nil
	case short > 0:
		return nil, refuse("%s Nothing was changed.", store.NoRoom(short))
	}
	return release, nil
}

// stage copies what is given to a place of its own, and refuses it when it is not a sound
// copy of this organization.
func (r *restoring) stage(given string) (staged string, err error) {
	in, err := r.fileOf(given)
	if err != nil {
		return "", err
	}
	release, err := r.takeRoom(in)
	if err != nil {
		return "", errors.Join(err, in.Close())
	}
	// Until the command ends: what is put back takes its room after this.
	r.done = release
	copied, err := backup.Stage(in)
	if err := errors.Join(err, in.Close()); err != nil {
		return "", err
	}
	defer func() {
		if err != nil {
			backup.Discard(copied)
		}
	}()
	// Whether it is sound is asked first: nothing it says of itself counts before that.
	if err := backup.ValidateWork(copied); err != nil {
		return "", unusable(r.file, err)
	}
	r.label, err = store.LabelOf(copied)
	switch {
	case errors.Is(err, store.ErrNoLabel):
		return "", refuse("%s does not say whose copy it is", r.file)
	case err != nil:
		return "", unusable(r.file, err)
	case r.label.Organization != r.organization:
		return "", refuse("%s is a copy of another organization", r.file)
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

// fileOf opens the file that is meant by what was given: a file, or the folder of a copy of
// the whole service. It is only read.
func (r *restoring) fileOf(given string) (*os.File, error) {
	info, err := regularOrFolder(given)
	if err != nil {
		return nil, err
	}
	file := given
	if info.IsDir() {
		// A link in the folder's place for the databases would give others than the copy has.
		if _, err := regularOrFolder(filepath.Join(given, "orgs")); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		file = organizationFile(given, r.organization)
		info, err = regularOrFolder(file)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, refuse("%s has no copy of this organization", given)
		}
		if err != nil {
			return nil, err
		}
		if info.IsDir() {
			return nil, refuse("%s is not a copy of an organization", file)
		}
	}
	// A copy is one file. One with a log beside it is a database in use, and what is in
	// the log would be left out.
	for _, ending := range []string{sqlfile.Journal, sqlfile.Log} {
		beside, err := os.Lstat(file + ending)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		if err == nil && beside.Size() > 0 {
			return nil, refuse("%s is not a copy: it is a database in use", file)
		}
	}
	r.file = file
	return openGiven(file)
}

// openGiven opens the file once, following no link and waiting for no pipe. What it is, is
// asked of the open file, so that another that takes its name meanwhile is not read.
func openGiven(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if errors.Is(err, syscall.ELOOP) {
		return nil, refuse("%s is a link: give the file itself", path)
	}
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err == nil && !info.Mode().IsRegular() {
		err = refuse("%s is not a copy of an organization", path)
	}
	if err != nil {
		return nil, errors.Join(err, f.Close())
	}
	return f, nil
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

// finishEarlier does the rest of a restore that was cut off after its copy was in place, and
// says so. finished is false when there is none such, and then nothing was done.
func (r *restoring) finishEarlier() (finished bool, err error) {
	note, there, err := readCut(r.dir, r.organization)
	if err != nil || !there {
		return false, err
	}
	err = r.use(func(s *store.Store) error {
		mark, err := store.Restoring{Store: s}.Mark()
		if err != nil || note.Mark == 0 || mark != note.Mark {
			return err
		}
		finished = true
		comes, err := store.Restoring{Store: s}.Named()
		if err != nil {
			return inPlace(err, note.Kept)
		}
		main, err := r.main.BeginPutBack(r.organization)
		if err != nil {
			return inPlace(err, note.Kept)
		}
		defer main.Close()
		present := addressesOfNamed(comes)
		taken, err := main.Addresses(present, allBut(note.Gone, present))
		if err == nil {
			err = main.Commit()
		}
		if err != nil {
			return inPlace(err, note.Kept)
		}
		r.noteDone()
		fmt.Fprintf(r.out, "An earlier restore of organization %s %q was cut off after its copy was in place. The rest of it is done now.\n", r.organization, r.name)
		if note.Kept != "" {
			fmt.Fprintf(r.out, "What was there until that restore is in %s\n", note.Kept)
		}
		r.saysTaken(taken)
		fmt.Fprintln(r.out, "The copy that you gave now was not put back a second time: run the same command again if you want that.")
		return nil
	})
	if err != nil && !finished {
		return false, fmt.Errorf("whether the copy of an earlier restore was put back is not known: %w. Run the same command again", err)
	}
	return finished, err
}

// inPlace says that the copy is in place, and not all that follows it is done.
func inPlace(err error, kept string) error {
	return fmt.Errorf("the copy is in place, and not all that follows it is done: %w.%s Run the same command again", err, isIn(kept))
}

// isIn is the sentence that says where the copy of what was replaced is, when there is one.
func isIn(kept string) string {
	if kept == "" {
		return ""
	}
	return " What was there before it is in " + kept + "."
}

func addressesOfNamed(named []store.Named) []service.Address {
	all := make([]service.Address, len(named))
	for i, n := range named {
		all[i] = service.Address{ID: n.ID, Of: service.AForm}
		if n.Waitlist {
			all[i].Of = service.AWaitlist
		}
	}
	return all
}

// allBut is ids, each once, but those of present.
func allBut(ids []string, present []service.Address) []string {
	here := map[string]bool{}
	for _, a := range present {
		here[a.ID] = true
	}
	ids = slices.Clone(ids)
	slices.Sort(ids)
	return slices.DeleteFunc(slices.Compact(ids), func(id string) bool { return here[id] })
}

// noteDone removes the note of a restore that is at its end. Left behind, it has the next
// restore do again what is done.
func (r *restoring) noteDone() {
	if err := removeCut(r.dir, r.organization); err != nil {
		log.Printf("organization %s: the note of its restore could not be removed: %v", r.organization, err)
	}
}

// replace puts the staged copy into s, the organization's database, and says what it did.
func (r *restoring) replace(s *store.Store, staged string) error {
	w, err := r.newWrite(s)
	if err != nil {
		return err
	}
	defer w.close()
	err = backup.RestoreOrganization(store.Restoring{Store: s, Put: w.put}, staged)
	if err != nil {
		return w.failed(err)
	}
	w.says()
	return nil
}

// makeLost puts the staged copy back for an organization whose database is gone: it is made
// whole beside its place, and then takes that place in one step, which is never that of a
// file that is there. So there is never a database at that place without all its rows.
func (r *restoring) makeLost(staged string) (err error) {
	path := organizationFile(r.dir, r.organization)
	for _, ending := range []string{sqlfile.Journal, sqlfile.Log} {
		// SQLite would take what such a file holds for the new database's.
		beside, err := os.Lstat(path + ending)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err == nil && beside.Size() > 0 {
			return refuse("%s is there without its database: move it away first", path+ending)
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	building := filepath.Join(filepath.Dir(path), fmt.Sprintf("%s%d-%s.db", unfinished, os.Getpid(), r.organization))
	defer func() {
		for _, ending := range sqlfile.Files() {
			if removeErr := os.Remove(building + ending); removeErr != nil && !errors.Is(removeErr, fs.ErrNotExist) {
				log.Printf("organization %s: what was begun could not be removed: %v", r.organization, removeErr)
			}
		}
	}()
	var w *write
	defer func() {
		if w != nil {
			w.close()
		}
	}()
	// First every row, for which nobody waits: the database is nobody's yet.
	err = orgs.Build(building, func(s *store.Store) error {
		if w, err = r.newWrite(s); err != nil {
			return err
		}
		w.lost = true
		return backup.RestoreOrganization(store.Restoring{Store: s, Put: w.put}, staged)
	})
	// Then, with the main database's turn taken, what is small.
	if err == nil {
		err = orgs.Build(building, func(s *store.Store) error {
			also, err := w.meanwhile(nil, w.comes)
			if err != nil {
				return err
			}
			return store.Restoring{Store: s}.Also(also)
		})
	}
	if err == nil {
		err = w.takesItsPlace(building, path)
	}
	if err != nil {
		if w == nil {
			return fmt.Errorf("the organization was not put back, and nothing was changed: %w", err)
		}
		return w.failed(err)
	}
	w.says()
	return nil
}

// write is the one write of a restore, and what belongs to it.
type write struct {
	*restoring
	store *store.Store
	lost  bool    // the database is made anew, beside its place
	cut   bool    // there was a note of an earlier one
	note  cutNote // as it was found
	mark  int32

	main    *service.PutBack
	kept    string // the copy of what was there
	noted   bool   // the note was written
	inPlace bool   // the organization's database has the copy
	holds   store.Holds
	comes   []store.Named // of a lost one, until its addresses are written
	taken   []service.Address
	off     int // forms of the copy that send no email any more
}

func (r *restoring) newWrite(s *store.Store) (*write, error) {
	note, cut, err := readCut(r.dir, r.organization)
	if err != nil {
		return nil, err
	}
	before, err := store.Restoring{Store: s}.Mark()
	if err != nil {
		return nil, err
	}
	w := &write{restoring: r, store: s, cut: cut, note: note, mark: before}
	for w.mark == before || w.mark == 0 {
		w.mark = rand.Int32() //nolint:gosec // it only has to differ from the last one
	}
	return w, nil
}

// put is the write to the organization's database. The addresses are written in the main
// database before it ends, and kept after it: whatever refuses them refuses all of it.
func (w *write) put(staged string) (err error) {
	meanwhile := w.meanwhile
	if w.lost {
		meanwhile = func(_, comes []store.Named) (store.Replacement, error) {
			w.comes = comes
			return store.Replacement{}, nil
		}
	}
	w.holds, err = store.Restoring{Store: w.store}.Replace(staged, w.before, meanwhile)
	if err != nil || w.lost {
		return err
	}
	w.inPlace = true
	return w.atEnd()
}

// takesItsPlace gives the database that was made for a lost one its place.
func (w *write) takesItsPlace(building, path string) error {
	// All that was written is in the one file only when it was closed well.
	if log, err := os.Lstat(building + sqlfile.Log); err == nil && log.Size() > 0 {
		return errors.New("the database that was made is not whole in its file")
	} else if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := onDisk(building); err != nil {
		return err
	}
	// A link is refused where there is a file.
	err := os.Link(building, path)
	if errors.Is(err, fs.ErrExist) {
		return refuse("a database of this organization was put there meanwhile: it is not touched, and nothing was changed")
	}
	if err != nil {
		return err
	}
	w.inPlace = true
	if err := onDisk(filepath.Dir(path)); err != nil {
		return err
	}
	return w.atEnd()
}

// atEnd keeps what was noted in the main database, once the organization's own is in place.
func (w *write) atEnd() error {
	if err := w.main.Commit(); err != nil {
		return err
	}
	w.noteDone()
	return nil
}

// before is what is done with the turn to write the organization's database taken, and
// before anything of it is changed.
func (w *write) before() error {
	// The note comes before all else.
	if err := writeCut(w.dir, w.organization, cutNote{}); err != nil {
		return err
	}
	w.noted = true
	if w.lost {
		return nil
	}
	if err := w.keep(); err != nil {
		// The folder of the copies can be on a disk of its own, which has to be named.
		if short, out := backup.OutOfRoom(err); out {
			return refuse("what is there now could not be copied first. %s Nothing was changed.", store.NoRoomToCopy(w.backups, short))
		}
		return fmt.Errorf("what is there now could not be copied first: %w", err)
	}
	return nil
}

// meanwhile is what is done in the main database once every row is in. For one that was lost
// there is nothing that was here.
func (w *write) meanwhile(here, comes []store.Named) (also store.Replacement, err error) {
	if w.main, err = w.restoring.main.BeginPutBack(w.organization); err != nil {
		return also, err
	}
	also = store.Replacement{Stop: w.main.Departed, Known: w.main.Known, Off: &w.off, Mark: w.mark}
	if w.lost {
		counted, err := w.main.Counted()
		if err != nil {
			return also, err
		}
		for _, m := range counted {
			also.Months = append(also.Months, store.Month{Month: m.Month, Tally: store.Tally{Accepted: m.Accepted, Held: m.Held}})
		}
	}
	present := addressesOfNamed(comes)
	was := make([]string, len(here))
	for i, n := range here {
		was[i] = n.ID
	}
	// What was here and does not come was made since the copy.
	gone := allBut(was, present)
	if w.taken, err = w.main.Addresses(present, gone); err != nil {
		return also, err
	}
	return also, writeCut(w.dir, w.organization, cutNote{Mark: w.mark, Gone: gone, Kept: w.kept})
}

// keep copies what is there now into the folder of the copies.
func (w *write) keep() (err error) {
	if err := os.MkdirAll(w.backups, 0o700); err != nil {
		return err
	}
	name := replacedName + w.organization + "-" + now().Format(stamp)
	unfinishedCopy := filepath.Join(w.backups, fmt.Sprintf("%s%d-%s.db", unfinished, os.Getpid(), name))
	defer func() {
		if err != nil {
			if removeErr := os.Remove(unfinishedCopy); removeErr != nil && !errors.Is(removeErr, fs.ErrNotExist) {
				err = errors.Join(err, removeErr)
			}
		}
	}()
	if err := backup.CopyTo(w.store.DB(), unfinishedCopy, backup.Disk{Free: freeRoom}); err != nil {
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

// failed is what a restore that ended with an error says: that the copy is in place, that
// nothing was changed, or that it is not known. A write that was not made leaves no copy of
// what was there; where that can't be seen, the copy and the note stay.
func (w *write) failed(err error) error {
	if !w.inPlace && w.kept != "" {
		mark, markErr := store.Restoring{Store: w.store}.Mark()
		switch {
		case markErr != nil:
			return fmt.Errorf("whether the copy was put back is not known: %w: %w.%s Run the same command again", err, markErr, isIn(w.kept))
		case mark == w.mark:
			w.inPlace = true // a guard: a write that SQLite reports as failed may have been made
		default:
			if removeErr := os.Remove(w.kept); removeErr != nil {
				err = errors.Join(err, removeErr)
			} else {
				w.kept = ""
				w.takeNoteBack()
			}
		}
	}
	var refused refusal
	switch {
	case w.inPlace:
		return inPlace(err, w.kept)
	case errors.Is(err, store.ErrNewer):
		return refuse("the copy is of a newer version than this program: update the program first")
	case errors.Is(err, sqlfile.ErrWrongValue):
		return refuse("%s is damaged", w.file)
	case errors.As(err, &refused):
		return refused
	}
	return fmt.Errorf("the organization was not put back, and nothing was changed: %w", err)
}

// close gives the turn on, and takes the note back of a write that was not made.
func (w *write) close() {
	if w.main != nil {
		w.main.Close()
	}
	if !w.inPlace && w.kept == "" {
		w.takeNoteBack()
	}
}

func (w *write) takeNoteBack() {
	if !w.noted {
		return
	}
	w.noted = false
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

func (w *write) says() {
	fmt.Fprintf(w.out, "Put back organization %s %q from its copy of %s UTC.\n", w.organization, w.name, w.label.Made.Format("2006-01-02 15:04"))
	fmt.Fprintf(w.out, "%s and %s came back.\n", sender.Counted(w.holds.Forms, "form", "forms"), sender.Counted(w.holds.Messages, "message", "messages"))
	if w.kept != "" {
		fmt.Fprintf(w.out, "What was there until now is in %s\n", w.kept)
	}
	if w.cut {
		fmt.Fprintln(w.out, "An earlier restore was cut off, and nothing was changed by it.")
	}
	switch {
	case w.off == 1:
		fmt.Fprintln(w.out, "1 form sends no email any more.")
	case w.off > 1:
		fmt.Fprintf(w.out, "%d forms send no email any more.\n", w.off)
	}
	w.saysTaken(w.taken)
}

func (r *restoring) saysTaken(taken []service.Address) {
	for _, a := range taken {
		fmt.Fprintf(r.out, "The %s %s has no address any more: it is not this organization's now.\n", a.Of, a.ID)
	}
}
