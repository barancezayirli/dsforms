package hosted

// The files with everything of an organization: making one behind the request that asks for
// it, what a stop or a fault leaves, and how long one is there (PAY-R20). What is in a file is
// internal/takeout; which there are is noted in the main database. The files are
// exports/<id>.zip in the folder of the service, and no copy of the service has them.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/barancezayirli/formward/internal/broadcaster"
	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/safe"
	"github.com/barancezayirli/formward/internal/sender"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/takeout"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/internal/urlsafe"
)

const (
	// A file is there on the day it is made and so many whole days after, in UTC.
	exportDays = 7
	// The service makes so many at a time (design E20).
	exportsAtOnce = 2
	// One whose making was cut off is begun once more, and no further.
	mostBegun = 2
	// What stays free on the disk beside as much as the database takes, for the messages that
	// come meanwhile.
	roomToSpare = 100 << 20

	part, whole = ".part", ".zip"
)

// ExportOptions is what Exports is made of.
type ExportOptions struct {
	Main     *service.Main
	Orgs     *orgs.Orgs
	Work     *underway.Work // of the whole service
	Dir      string         // the folder of the hosted service
	Accounts *Accounts      // sends the email that one is ready

	// TakeOut writes everything of an organization into a file; nil is takeout.Write. Room is
	// how many bytes are free in a folder; nil asks the system.
	TakeOut func(ctx context.Context, w io.Writer, main *service.Main, id string, own *store.Store) error
	Room    func(dir string) (free uint64, err error)
}

// Exports makes and keeps those files.
type Exports struct {
	o     ExportOptions
	turns *broadcaster.Turns

	mu   sync.Mutex
	hand map[string]bool // those that are to be made or being made here, by id
	lost map[string]bool // those that failed where that could not be noted
}

// NewExports begins nothing yet.
func NewExports(o ExportOptions) *Exports {
	if o.TakeOut == nil {
		o.TakeOut = takeout.Write
	}
	if o.Room == nil {
		o.Room = freeRoom
	}
	return &Exports{o: o, turns: broadcaster.NewTurns(exportsAtOnce), hand: map[string]bool{}, lost: map[string]bool{}}
}

func freeRoom(dir string) (uint64, error) {
	var s syscall.Statfs_t
	if err := syscall.Statfs(dir, &s); err != nil {
		return 0, err
	}
	return uint64(s.Bavail) * uint64(s.Bsize), nil
}

// now is the moment as the main database is told it.
func (e *Exports) now() time.Time {
	if e.o.Main.Now != nil {
		return e.o.Main.Now().UTC()
	}
	return time.Now().UTC()
}

func (e *Exports) folder() string { return filepath.Join(e.o.Dir, "exports") }

func (e *Exports) path(id, ending string) string { return filepath.Join(e.folder(), id+ending) }

// Ask has the file of an organization made, where none is being made.
func (e *Exports) Ask(organization, userID string) error {
	// One that failed where that could not be noted still counts as being made.
	if err := e.noteLost(organization); err != nil {
		return err
	}
	x, asked, err := e.o.Main.AskExport(organization, userID)
	if err != nil || !asked {
		return err
	}
	e.begin(x)
	return nil
}

func (e *Exports) noteLost(organization string) error {
	all, err := e.o.Main.ExportsOf(organization)
	if err != nil {
		return err
	}
	for _, x := range all {
		if !e.is(e.lost, x.ID) {
			continue
		}
		if err := e.o.Main.ExportStopped(x.ID); err != nil {
			return err
		}
		e.note(e.lost, x.ID, false)
	}
	return nil
}

func (e *Exports) is(set map[string]bool, id string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return set[id]
}

func (e *Exports) note(set map[string]bool, id string, so bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if so {
		set[id] = true
	} else {
		delete(set, id)
	}
}

// ExportStanding is how it stands with the file of an organization. A ready one is there
// beside one that is being made or has failed.
type ExportStanding struct {
	Making *service.Export // nil where none is
	Failed bool
	Ready  *service.Export // nil where there is none to have
}

// Of is how it stands. A ready one whose last moment is past, or whose file is not there, as
// after a restore, is none.
func (e *Exports) Of(organization string) (s ExportStanding, err error) {
	all, err := e.o.Main.ExportsOf(organization)
	if err != nil {
		return s, err
	}
	for _, x := range all {
		switch x.State {
		case service.ExportMaking:
			if e.is(e.lost, x.ID) {
				s.Failed = true
			} else {
				s.Making = &x
			}
		case service.ExportFailed:
			s.Failed = true
		case service.ExportReady:
			if e.now().After(x.Until) {
				continue
			}
			switch _, err := os.Stat(e.path(x.ID, whole)); {
			case err == nil:
				s.Ready = &x
			case !notThere(err):
				return s, fmt.Errorf("look for an export: %s", withoutPaths(err))
			}
		}
	}
	if s.Making != nil {
		s.Failed = false
	}
	return s, nil
}

// notThere says that there is no such file: also where the folder is none.
func notThere(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}

// Open is the file of a ready one, for whoever may have it.
func (e *Exports) Open(x service.Export) (*os.File, error) { return os.Open(e.path(x.ID, whole)) }

// begin has one made behind all else. A stop ends it, and leaves it noted as being made.
func (e *Exports) begin(x service.Export) {
	e.note(e.hand, x.ID, true)
	e.o.Work.Go("export", func() {
		defer e.note(e.hand, x.ID, false)
		if !e.turns.Take(e.o.Work.Stopping()) {
			return
		}
		done := func() *service.Export {
			defer e.turns.Give()
			return e.make(x)
		}()
		if done != nil {
			e.tell(*done)
		}
	})
}

// make makes the file of x, and gives it as it is once it is ready, nil where it is not.
func (e *Exports) make(x service.Export) *service.Export {
	if e.o.Work.Stopped() {
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	takeBack := e.o.Work.AtStop("export", cancel)
	defer takeBack()

	err := safe.Error(func() error { return e.produce(ctx, &x) })
	switch {
	case err == nil:
		return &x
	case errors.Is(err, errNotToBeMade):
		return nil
	}
	e.remove(x.ID, part)
	e.remove(x.ID, whole)
	// What a stop cut off is made at the next start.
	if ctx.Err() != nil || e.o.Work.Stopped() {
		return nil
	}
	// One that is being deleted has no file, and no line of why.
	if _, gone := e.o.Main.Organization(x.Organization); errors.Is(gone, service.ErrNotFound) {
		return nil
	}
	said := withoutPaths(err)
	var broke *safe.Panic
	if errors.As(err, &broke) {
		said = "panic: " + broke.Words(true)
	}
	log.Printf("export: organization %s: %s", x.Organization, said)
	e.stopped(x)
	return nil
}

// stopped notes that one failed, and where that can't be, keeps it in mind.
func (e *Exports) stopped(x service.Export) {
	if err := e.o.Main.ExportStopped(x.ID); err != nil {
		log.Printf("export: organization %s: %s", x.Organization, withoutPaths(err))
		e.note(e.lost, x.ID, true)
	}
}

// errNotToBeMade is of one that is gone meanwhile, as with its organization.
var errNotToBeMade = errors.New("this export is not to be made")

// produce writes the file under another name and gives it its own when it is whole, then
// notes it as ready and fills in x.
func (e *Exports) produce(ctx context.Context, x *service.Export) error {
	switch err := e.o.Main.ExportBegun(x.ID); {
	case errors.Is(err, service.ErrNotFound):
		return errNotToBeMade
	case err != nil:
		return err
	}
	organization, err := e.o.Main.Organization(x.Organization)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(e.folder(), 0o700); err != nil {
		return err
	}
	if err := os.Chmod(e.folder(), 0o700); err != nil {
		return err
	}
	name := takeout.Name(organization.Name, e.now())
	size, err := e.write(ctx, *x)
	if err != nil {
		return err
	}
	if err := os.Rename(e.path(x.ID, part), e.path(x.ID, whole)); err != nil {
		return err
	}
	if err := syncFolder(e.folder()); err != nil {
		return err
	}
	made := e.now()
	until := time.Date(made.Year(), made.Month(), made.Day()+exportDays, 23, 59, 59, 0, time.UTC)
	replaced, err := e.o.Main.ExportDone(x.ID, name, size, until)
	switch {
	case errors.Is(err, service.ErrNotFound):
		e.remove(x.ID, whole)
		return errNotToBeMade
	case err != nil:
		return err
	}
	for _, id := range replaced {
		e.remove(id, whole)
	}
	x.State, x.Name, x.Size, x.Until = service.ExportReady, name, size, until
	return nil
}

// write writes the part of x, and gives its size.
func (e *Exports) write(ctx context.Context, x service.Export) (size int64, err error) {
	// One of the same name is left from a making that was cut off.
	if err := os.Remove(e.path(x.ID, part)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return 0, err
	}
	err = e.o.Orgs.UseBehind(ctx, x.Organization, func(o *orgs.Org) (err error) {
		needs, err := store.Size(o.Store)
		if err != nil {
			return err
		}
		free, err := e.o.Room(e.folder())
		if err != nil {
			return fmt.Errorf("how much room there is: %w", err)
		}
		if free < uint64(needs)+roomToSpare {
			return errors.New("there is too little room on the disk")
		}
		f, err := os.OpenFile(e.path(x.ID, part), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			return err
		}
		// A disk that is full can say so as late as at the closing.
		defer func() { err = errors.Join(err, f.Close()) }()
		if err := e.o.TakeOut(ctx, f, e.o.Main, x.Organization, o.Store); err != nil {
			return err
		}
		if err := f.Sync(); err != nil {
			return err
		}
		info, err := f.Stat()
		if err != nil {
			return err
		}
		size = info.Size()
		return nil
	})
	return size, err
}

func syncFolder(dir string) (err error) {
	f, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	return f.Sync()
}

// remove takes a file away. One that stays is taken at the next night or start.
func (e *Exports) remove(id, ending string) {
	if err := os.Remove(e.path(id, ending)); err != nil && !notThere(err) {
		log.Printf("export: a file could not be removed: %s", withoutPaths(err))
	}
}

var paths = regexp.MustCompile(`[^\s"']*[/\\][^\s"']*`)

// withoutPaths is what a log says of why: without any path of the computer, the name of a
// file of ours or an address of a person.
func withoutPaths(err error) string {
	return sender.WithoutAddresses(paths.ReplaceAllString(err.Error(), "(a file)"))
}

// tell emails whoever asked that the file is there, if they may still have it.
func (e *Exports) tell(x service.Export) {
	a := e.o.Accounts
	if a.Mailer == nil {
		return
	}
	err := func() error {
		role, err := e.o.Main.Role(x.Organization, x.User)
		if errors.Is(err, service.ErrNotFound) {
			return nil
		}
		if err != nil || !roles.As(role).Can(roles.TakeAll) {
			return err
		}
		user, err := e.o.Main.GetUserByID(x.User)
		if err != nil {
			return err
		}
		organization, err := e.o.Main.Organization(x.Organization)
		if err != nil {
			return err
		}
		return a.mail(user.Username, a.exportReady(organization.Name, x.Organization, x.Size, x.Until),
			"organization "+x.Organization, "person "+x.User)
	}()
	if err != nil {
		log.Printf("export: the email of organization %s: %s", x.Organization, withoutPaths(err))
	}
}

// Drop removes the files of an organization that is being deleted. Its rows go with it.
func (e *Exports) Drop(organization string) error {
	all, err := e.o.Main.Exports()
	if err != nil {
		return err
	}
	var failed []error
	for _, x := range all {
		if x.Organization != organization {
			continue
		}
		for _, ending := range []string{part, whole} {
			if err := os.Remove(e.path(x.ID, ending)); err != nil && !notThere(err) {
				failed = append(failed, err)
			}
		}
	}
	return errors.Join(failed...)
}

// Recover is for a start, before anything is asked: what was cut off is taken away, and begun
// once more or noted as failed.
func (e *Exports) Recover() {
	e.clean()
	all, err := e.o.Main.Exports()
	if err != nil {
		log.Printf("export: %s", withoutPaths(err))
		return
	}
	for _, x := range all {
		switch {
		case x.State != service.ExportMaking:
		case x.Tries >= mostBegun:
			log.Printf("export: organization %s: cut off twice", x.Organization)
			e.stopped(x)
		default:
			e.begin(x)
		}
	}
}

// Sweep is the night: what is past its last moment is forgotten, and every file that is
// nobody's goes.
func (e *Exports) Sweep(now time.Time) {
	all, err := e.o.Main.Exports()
	if err != nil {
		log.Printf("export: %s", withoutPaths(err))
		return
	}
	for _, x := range all {
		over := x.State == service.ExportReady && now.After(x.Until) ||
			x.State == service.ExportFailed && now.Sub(x.Asked) > exportDays*24*time.Hour
		if !over {
			continue
		}
		if err := e.o.Main.DropExport(x.ID); err != nil {
			log.Printf("export: organization %s: %s", x.Organization, withoutPaths(err))
		}
	}
	e.clean()
}

// clean removes every file that is neither that of a ready one nor being made. Where what
// there is can't be read, none goes.
func (e *Exports) clean() {
	// In this order: a file that is listed was in hand by then, and one that is done since was
	// noted as ready before it left it.
	files, err := os.ReadDir(e.folder())
	if err != nil {
		if !notThere(err) {
			log.Printf("export: %s", withoutPaths(err))
		}
		return
	}
	e.mu.Lock()
	keep := map[string]bool{}
	for id := range e.hand {
		keep[id+part], keep[id+whole] = true, true
	}
	e.mu.Unlock()
	all, err := e.o.Main.Exports()
	if err != nil {
		log.Printf("export: %s", withoutPaths(err))
		return
	}
	for _, x := range all {
		if x.State == service.ExportReady {
			keep[x.ID+whole] = true
		}
	}
	for _, f := range files {
		ending := filepath.Ext(f.Name())
		if !keep[f.Name()] && (ending == part || ending == whole) {
			e.remove(strings.TrimSuffix(f.Name(), ending), ending)
		}
	}
}

// exportsPage is where an owner gets the file of an organization, "" for one without an
// address.
func exportsPage(id string) string {
	root, ok := urlsafe.Root(id)
	if !ok {
		return ""
	}
	return root + "/admin/organization/data"
}
