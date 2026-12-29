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
	turns *broadcaster.Turns // for making them
	// telling is for the emails of files that were made before, so that they wait behind no
	// file that is being made.
	telling *broadcaster.Turns

	mu   sync.Mutex
	hand map[string]bool   // those that are to be made or being made here, by id
	lost map[string]bool   // those that failed where that could not be noted
	back map[string]func() // gives the try of one back, where it fails here

	// rows is had while rows are read and it is asked whose hand has each, and while one comes
	// into a hand or leaves it: none that is being made is seen in nobody's by chance.
	rows sync.Mutex

	room  sync.Mutex
	needs map[string]int64 // what each that is being written takes in all, by id
}

// NewExports begins nothing yet.
func NewExports(o ExportOptions) *Exports {
	if o.TakeOut == nil {
		o.TakeOut = takeout.Write
	}
	if o.Room == nil {
		o.Room = freeRoom
	}
	return &Exports{o: o, turns: broadcaster.NewTurns(exportsAtOnce), telling: broadcaster.NewTurns(exportsAtOnce), hand: map[string]bool{}, lost: map[string]bool{}, back: map[string]func(){},
		needs: map[string]int64{}}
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

// errTooManyExports is of a file that was not begun: its words are for the page.
var errTooManyExports = errors.New(tooManyExports)

// Press is Ask for an owner who asks for it: too many in a short time are refused
// (errTooManyExports), since each sends an email.
func (e *Exports) Press(organization, userID string) error {
	// Counted before anything begins, so that of two presses at once each counts.
	a := e.o.Accounts
	back, ok := oneOfEach(share{a.exportsOf, organization}, share{a.exportsBy, userID})
	if !ok {
		return errTooManyExports
	}
	return e.ask(organization, userID, back)
}

// Ask has the file of an organization made, where none is being made.
func (e *Exports) Ask(organization, userID string) error {
	return e.ask(organization, userID, func() {})
}

// ask is Ask, with what gives its try back where no file comes of it.
func (e *Exports) ask(organization, userID string, back func()) error {
	// One that failed where that could not be noted still counts as being made.
	if err := e.noteLost(organization); err != nil {
		back()
		return err
	}
	asked, err := func() (bool, error) {
		e.rows.Lock()
		defer e.rows.Unlock()
		x, asked, err := e.o.Main.AskExport(organization, userID)
		if err == nil && asked {
			e.mu.Lock()
			e.back[x.ID] = back
			e.mu.Unlock()
			e.begin(x)
		}
		return asked, err
	}()
	if asked {
		return err
	}
	back() // nothing was begun
	if err != nil {
		return err
	}
	// The one that is there may be in nobody's hand.
	_, err = e.of(organization)
	return err
}

// counted forgets the try of one that is over, and gives it back where it failed: no email went
// out for it.
func (e *Exports) counted(id string, failed bool) {
	e.mu.Lock()
	back := e.back[id]
	delete(e.back, id)
	e.mu.Unlock()
	if failed && back != nil {
		back()
	}
}

// of are the rows of an organization. One that is being made and is in nobody's hand is taken
// up: a start could not read it, and nobody else would make it.
func (e *Exports) of(organization string) ([]service.Export, error) {
	e.rows.Lock()
	defer e.rows.Unlock()
	all, err := e.o.Main.ExportsOf(organization)
	if err != nil {
		return nil, err
	}
	for i, x := range all {
		if x.State == service.ExportMaking && !e.is(e.hand, x.ID) && !e.is(e.lost, x.ID) && !e.takeUp(x) {
			all[i].State = service.ExportFailed
		}
	}
	return all, nil
}

// takeUp begins one that was cut off, or notes that it failed where that was so twice, and
// says whether it is being made.
func (e *Exports) takeUp(x service.Export) bool {
	if x.Begun >= mostBegun {
		log.Printf("export: organization %s: cut off twice", x.Organization)
		e.stopped(x)
		return false
	}
	e.begin(x)
	return true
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
	all, err := e.of(organization)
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

// begin has one made behind all else. A stop ends it, and leaves it noted as being made. It is
// called with rows held.
func (e *Exports) begin(x service.Export) {
	e.note(e.hand, x.ID, true)
	e.o.Work.Go("export", func() {
		defer func() {
			e.rows.Lock()
			defer e.rows.Unlock()
			e.note(e.hand, x.ID, false)
			// However it ended, also with its organization deleted: a failure gave the try back.
			e.counted(x.ID, false)
		}()
		if !e.turns.Take(e.o.Work.Stopping()) {
			return
		}
		// Whom the email goes to is read in the turn of the file, and it is sent after: a mail
		// server that hangs holds up no export.
		send := func() func() {
			defer e.turns.Give()
			if done := e.make(x); done != nil {
				return e.toTell(*done)
			}
			return nil
		}()
		if send != nil {
			send()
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

	begun := x.Begun
	err := safe.Error(func() error { return e.produce(ctx, &x) })
	switch {
	case err == nil:
		return &x
	case errors.Is(err, errNotToBeMade):
		return nil
	}
	e.remove(x.ID, part)
	e.remove(x.ID, whole)
	// What a stop cut off is made at the next start, and the try doesn't count.
	if ctx.Err() != nil || e.o.Work.Stopped() {
		if x.Begun > begun {
			if err := e.o.Main.ExportPutBack(x.ID); err != nil {
				log.Printf("export: organization %s: %s", x.Organization, withoutPaths(err))
			}
		}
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
	e.counted(x.ID, true)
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
	x.Begun++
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
		release, err := e.takeRoom(x.ID, needs)
		if err != nil {
			return err
		}
		defer release()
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

// takeRoom says that the file of id takes needs bytes, where the disk has room for them beside
// what the others that are being written still take. release is for when it is written.
func (e *Exports) takeRoom(id string, needs int64) (release func(), err error) {
	e.room.Lock()
	defer e.room.Unlock()
	owed := int64(0)
	for other, all := range e.needs {
		// What is written is gone from what is free. It is read first: a byte that is written
		// between the two is then counted twice, not missed.
		if written, err := os.Stat(e.path(other, part)); err == nil {
			all -= written.Size()
		}
		owed += max(all, 0)
	}
	free, err := e.o.Room(e.folder())
	if err != nil {
		return nil, fmt.Errorf("how much room there is: %w", err)
	}
	if free < uint64(needs+owed)+roomToSpare {
		return nil, errors.New("there is too little room on the disk")
	}
	e.needs[id] = needs
	return func() {
		e.room.Lock()
		defer e.room.Unlock()
		delete(e.needs, id)
	}, nil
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

// tell is toTell for a file that was made before: it reads in a turn to tell, and sends
// after. Every such email is asked for at a start, at once.
func (e *Exports) tell(x service.Export) {
	send := func() func() {
		if !e.telling.Take(e.o.Work.Stopping()) {
			return nil
		}
		defer e.telling.Give()
		return e.toTell(x)
	}()
	if send != nil {
		send()
	}
}

// toTell reads whom to email that the file is there, if they may still have it and it is still
// there to have, and gives the sending of it: nil where there is none. That it is owed is noted
// with the file, so that a start sends it where the program ended first. It is called in a turn,
// and what it gives outside of one.
func (e *Exports) toTell(x service.Export) (send func()) {
	a := e.o.Accounts
	if a.Mailer == nil {
		return nil
	}
	failed := func(err error) {
		if err != nil {
			log.Printf("export: the email of organization %s: %s", x.Organization, withoutPaths(err))
		}
	}
	failed(func() error {
		// A restored backup has the row and not the file.
		if _, err := os.Stat(e.path(x.ID, whole)); e.now().After(x.Until) || errors.Is(err, os.ErrNotExist) {
			return e.o.Main.ExportMailSettled(x.ID)
		}
		role, err := e.o.Main.Role(x.Organization, x.User)
		if errors.Is(err, service.ErrNotFound) || err == nil && !roles.As(role).Can(roles.TakeAll) {
			return e.o.Main.ExportMailSettled(x.ID)
		}
		if err != nil {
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
		switch err := e.o.Main.ExportMailBegun(x.ID); {
		case errors.Is(err, service.ErrNotFound):
			return nil
		case err != nil:
			return err
		}
		send = func() {
			err := a.mail(user.Username, a.exportReady(organization.Name, x.Organization, x.Size, x.Until),
				"organization "+x.Organization, "person "+x.User)
			if err == nil || !e.o.Work.Stopped() { // what a stop cut off stays owed
				err = errors.Join(err, e.o.Main.ExportMailSettled(x.ID))
			}
			failed(err)
		}
		return nil
	}())
	return send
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
// once more or noted as failed, and an email that is owed is sent.
func (e *Exports) Recover() {
	e.clean()
	e.rows.Lock()
	defer e.rows.Unlock()
	all, err := e.o.Main.Exports()
	if err != nil {
		log.Printf("export: %s", withoutPaths(err))
		return
	}
	for _, x := range all {
		switch {
		case x.State == service.ExportMaking:
			e.takeUp(x)
		case x.State == service.ExportReady && x.Mail > 0:
			e.o.Work.Go("email", func() { e.tell(x) })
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
