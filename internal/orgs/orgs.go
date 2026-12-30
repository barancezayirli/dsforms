// Package orgs opens the database of an organization when it is asked for, keeps it while
// it is used, and closes it when nobody has asked for a while (decision records 0004 and
// 0005). It knows nothing of pages: what answers for an organization is made by whoever
// makes an Orgs, once for each time its database is opened.
package orgs

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/internal/urlsafe"
)

// ErrClosed is the answer to whoever asks after Close.
var ErrClosed = errors.New("the databases of the organizations are closed")

// ErrBusy is the answer to whoever waited for a place while as many were open as ever may be.
var ErrBusy = errors.New("as many databases are open as ever may be")

// lookAgain is how often whoever waits for a place looks again: they are not told of the end
// of an organization's own work.
const lookAgain = 20 * time.Millisecond

// lookApart is how long there is at least between two looks that were asked for (look): short
// works that come one after another don't have their organization closed after each.
const lookApart = 100 * time.Millisecond

// Limits is how many databases are open, and how long.
type Limits struct {
	Open        int           // at most, but for those that are all in use; see Use
	Idle        time.Duration // how long one stays open that nobody uses
	Connections int           // to each

	Most int           // at most for those in use as well; 0 is twice Open
	Wait time.Duration // for a place when there are Most; 0 is 5 seconds
	// Kept is how many connections of each stay while nobody asks; 0 is 1. Hundreds are
	// open in the service, and each connection has a memory of its own.
	Kept int

	// Behind is how many places UseBehind has of its own, beside those of the visitors; 0 is
	// none, and it waits for one of the usual places then.
	Behind int
}

// Turns is how many emails of one kind go out at one moment, of all organizations together:
// whoever sends them takes such a turn before it opens anything.
const Turns = 10

// behindAtOnce is every work behind there can be at one moment: one for each turn of the
// notices, the round, the look at what was changed, what opens those with emails that are
// due, the two exports, and deleted accounts, which take their turns as one.
const behindAtOnce = Turns + 6

// Usual is what the service runs with (design, E12).
var Usual = Limits{Open: 500, Most: 1000, Idle: 10 * time.Minute, Connections: 2, Behind: behindAtOnce}

// patience is how long a visitor waits for a place when Most are open, where Limits don't say.
const patience = 5 * time.Second

// Org is one organization whose database is open.
type Org struct {
	ID    string
	Store *store.Store

	// Work is what goes on in its background. It counts as the service's too, and ends
	// before the database is closed.
	Work *underway.Work

	// Serves is what Ready made to answer for it.
	Serves http.Handler

	of *Orgs
	in *held
}

// Stays says whether what goes on long may be begun in it now: it is in a usual place, or in
// the one place of the work behind that UseToStay has. Once that is so it stays so.
func (o *Org) Stays() bool {
	o.of.mu.Lock()
	defer o.of.mu.Unlock()
	return !o.in.behind || o.in.stays
}

// WhenUsual has do called when the place of the work behind that it is in becomes a usual
// one. do is called with the organizations locked: it must neither wait nor ask them anything.
func (o *Org) WhenUsual(do func()) {
	o.of.mu.Lock()
	defer o.of.mu.Unlock()
	o.in.usual = do
}

// Options is what an Orgs is made of.
type Options struct {
	Dir    string           // the folder of the hosted service; the databases are orgs/<id>.db
	Limits Limits           // Usual, but in a test
	Now    func() time.Time // the clock; nil is time.Now
	Work   *underway.Work   // of the whole service

	// IDs is every organization there is, for Each.
	IDs func() ([]string, error)

	// Ready is called once for each time a database was opened, before anybody uses it.
	// Its error is that the organization can't be opened. Nil is nothing to do.
	Ready func(*Org) error
	// ToMake says whether the database of an organization was never opened: one that is
	// missing is made then, and only then. Made is told that such a one was opened. Nil is
	// that none is.
	ToMake func(id string) (bool, error)
	Made   func(id string)
}

// Orgs is the databases of all organizations.
type Orgs struct {
	o   Options
	own *underway.Work // the closing from time to time, which ends with Close

	mu   sync.Mutex // never held while a database is opened, used or closed
	held map[string]*held
	// removing is those that Remove is at work on. Nobody gets into them.
	removing map[string]*removal
	// changed is closed, and made anew, when a place may have come free.
	changed chan struct{}
	// look has what is over the number looked for (closeOver): the work of one has ended, one
	// was opened for nobody, a place behind became a usual one, or one is to be left. One that
	// waits there stands for all that come.
	look   chan struct{}
	opened int
	closed bool
	// behind is how many of held are in a place of the work behind, and staying how many
	// of those UseToStay has a part in.
	behind, staying int
	line            line   // for the place of UseToStay
	stayFree        func() // WhenPlaceToStayIsFree
	// after is what is to be called once mu is given back (unlock).
	after []func()
}

// held is one organization that is being opened, is open, or is being closed.
type held struct {
	ready   chan struct{} // closed when the opening has ended
	org     *Org          // nil until it is open
	err     error         // why it could not be opened; set before ready is closed
	users   int
	used    time.Time     // when the last had done with it
	closing chan struct{} // nil until it is being closed; closed when that is done
	// behind says that it is in a place of the work behind, which it is until it is closed,
	// or until a visitor is the only kind of user it has. works is how many of users are
	// work behind, and stays says that UseToStay has a part in it.
	behind, stays bool
	works, runs   int    // runs is how many of works came by UseToStay
	usual         func() // Org.WhenUsual
	// listed says that a list has the place here.
	listed bool
	// had says that what goes on long has begun a piece, and leaving that it is to be closed
	// (stay.go).
	had, leaving bool
}

// who is whoever uses an organization.
type who int

const (
	aVisitor who = iota
	aWork        // behind
	aStaying     // behind, and what it begins goes on for long
	aTrying      // aStaying, which does not wait for its place
)

// New opens nothing yet. From then on what nobody uses is closed by itself.
func New(o Options) *Orgs {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Limits.Most == 0 {
		o.Limits.Most = 2 * o.Limits.Open
	}
	if o.Limits.Wait == 0 {
		o.Limits.Wait = patience
	}
	a := &Orgs{o: o, own: o.Work.Part(), held: map[string]*held{}, removing: map[string]*removal{}, changed: make(chan struct{}), look: make(chan struct{}, 1), line: line{now: o.Now}}
	// Counted under no name: a stop waits for a round, and has nothing to say of it.
	often := max(min(o.Limits.Idle, time.Minute), time.Millisecond)
	a.own.Every("", often, func() { a.closeUnused() })
	a.own.Whenever("", often, a.look, func() {
		a.closeOver()
		select {
		case <-a.own.Stopping():
		case <-time.After(lookApart):
		}
	})
	return a
}

// path is where the database of an organization is. An id that is not one plain part of
// an address could lead out of the folder, and is nobody's.
func (a *Orgs) path(id string) (string, error) {
	if _, ok := urlsafe.Root(id); !ok {
		return "", fmt.Errorf("organization %q: no organization has such an id", id)
	}
	return filepath.Join(a.o.Dir, "orgs", id+".db"), nil
}

// Make makes the database of a new organization. One that is there stays as it is.
func (a *Orgs) Make(id string) error {
	path, err := a.path(id)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("organization %s: %w", id, err)
	}
	s, err := store.OpenWork(path)
	if err == nil {
		err = s.Close()
	}
	if err != nil {
		return fmt.Errorf("organization %s: %w", id, err)
	}
	return nil
}

// Build makes a database of an organization in the file path, which is no organization's,
// has do fill it, and closes it: what was written is then in that one file. It is how one is
// made whole before it is given its place.
func Build(path string, do func(*store.Store) error) error {
	s, err := store.OpenWork(path)
	if err != nil {
		return err
	}
	return errors.Join(do(s), s.Close())
}

// Use does something with an organization's database, which is open until do has returned.
// It is the only way to one. The error is do's own, or why the database can't be opened: it
// names the organization. A database that is not there is an error, and none is made, but
// for one that was never opened (Options.ToMake). When
// ctx ends first nobody waits for a database that is still being opened.
//
// No more are open than Limits.Open, those that are being opened or closed counted, as long
// as one can be closed that nobody uses: that is done first, and its place waited for. Where
// every one that is open is in use, whoever visits gets theirs at once, however many come
// so: a few slow visitors must not keep out all others. What is over the number is closed as
// soon as nobody uses it. There are never more than Limits.Most: then whoever visits waits
// Limits.Wait for a place, and no longer than ctx, and is told ErrBusy. Nobody waits for one
// that is open already.
func (a *Orgs) Use(ctx context.Context, id string, do func(*Org) error) error {
	return a.use(ctx, id, aVisitor, do)
}

// UseBehind is Use for what nobody waits for. What it has to open takes a usual place where
// one is free, and else one of the Limits.Behind places that are its own, whatever visitors
// hold, so that it need not stand in a queue behind them. Such a place is free again when the
// organization is closed, or when visitors alone use it, which it then counts as. With no
// place behind left the usual one that is idle longest is closed, and where none is idle it
// waits. Visitors and work behind are never open beyond Limits.Most and Limits.Behind
// together.
func (a *Orgs) UseBehind(ctx context.Context, id string, do func(*Org) error) error {
	return a.use(ctx, id, aWork, do)
}

// UseToStay is UseBehind for what goes on in the organization long after do has returned,
// such as a list of emails: of the places of the work behind it has one at a time, so that
// the others stay for what is soon done. In one that other work has open in such a place it
// is that one only while no other is: else Org.Stays says no, and nothing is to be begun.
func (a *Orgs) UseToStay(ctx context.Context, id string, do func(*Org) error) error {
	return a.use(ctx, id, aStaying, do)
}

func (a *Orgs) use(ctx context.Context, id string, by who, do func(*Org) error) (err error) {
	path, err := a.path(id)
	if err != nil {
		return err
	}
	defer a.callIsOver(id, by, &err)
	h, err := a.take(ctx, id, path, by)
	if err != nil {
		return fmt.Errorf("organization %s: %w", id, err)
	}
	defer a.letGo(id, h, by)
	select {
	case <-h.ready:
	default:
		select {
		case <-h.ready:
		case <-ctx.Done():
			return fmt.Errorf("organization %s: %w", id, ctx.Err())
		}
	}
	if h.err != nil {
		return fmt.Errorf("organization %s: %w", id, h.err)
	}
	return do(h.org)
}

// take counts one more who uses an organization, and has it opened when it is not and
// there is a place for it. One that is being closed is waited for, and opened afresh.
func (a *Orgs) take(ctx context.Context, id, path string, by who) (*held, error) {
	var refused <-chan time.Time // from the first time a visitor finds Most open
	for {
		a.mu.Lock()
		if a.closed {
			a.mu.Unlock()
			return nil, ErrClosed
		}
		if a.removing[id] != nil {
			a.mu.Unlock()
			return nil, ErrRemoved
		}
		h := a.held[id]
		if h != nil && h.closing == nil {
			a.joins(id, h, by)
			a.unlock()
			return h, nil
		}
		var wait <-chan struct{}
		var room, ofWork bool
		var shut string // whom to close, so that there is room
		if h != nil {
			wait = h.closing
		} else if room, ofWork, shut = a.place(id, by); room {
			h = &held{ready: make(chan struct{}), behind: ofWork}
			if ofWork {
				a.behind++
			}
			a.joins(id, h, by)
			a.held[id] = h
			// In the background, so that whoever goes away need not wait for it.
			a.o.Work.Go("", func() { a.open(id, path, h) })
			a.unlock()
			return h, nil
		} else {
			wait = a.changed
			if by == aVisitor && refused == nil && len(a.held)-a.behind >= a.o.Limits.Most {
				refused = time.After(a.o.Limits.Wait)
			}
		}
		// Whoever wants to stay and finds no place stands in the line for it.
		if h == nil && (by == aStaying || by == aTrying) {
			a.line.ask(wisher{by.kind(), id})
			if by == aTrying && shut == "" {
				a.mu.Unlock()
				return nil, ErrNoPlace
			}
		}
		var closes *held
		if shut != "" {
			closes = a.held[shut]
			closes.closing = make(chan struct{})
		}
		a.mu.Unlock()
		if closes != nil {
			a.o.Work.Go("", func() { a.shut(shut, closes) })
		}
		select {
		case <-wait:
		case <-ctx.Done():
		case <-time.After(lookAgain):
		case <-refused:
			return nil, ErrBusy
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
	}
}

// joins counts one more who uses h. mu is held.
func (a *Orgs) joins(id string, h *held, by who) {
	h.users++
	switch by {
	case aVisitor:
		// One that the work behind has left is a visitor's from now on.
		if h.works == 0 {
			a.leavesBehind(h)
		}
	default:
		h.works++
		if by != aWork {
			a.comesToStay(id, h, by)
		}
	}
}

// leavesBehind gives back the place of the work behind that h is in, if it is. mu is held.
func (a *Orgs) leavesBehind(h *held) {
	if !h.behind {
		return
	}
	h.behind = false
	a.behind--
	a.lookNow() // with it one more may be open than the number says
	h.leaving = false
	if h.stays {
		a.givesBack(h)
	} else {
		a.turnIsNew() // one that waited is stepped over from now on
	}
	if h.usual != nil {
		a.after = append(a.after, h.usual)
	}
}

// place says whether one more may be opened now, and whether in a place of the work behind.
// Where not, and no closing is waited for, it names the one that nobody uses for the longest,
// to be closed. mu is held.
func (a *Orgs) place(id string, by who) (room, ofWork bool, shut string) {
	// Those of the visitors, and of the work behind where it found a usual place.
	usual := len(a.held) - a.behind
	if usual < a.o.Limits.Open {
		return true, false, ""
	}
	if by != aVisitor && a.behind < a.o.Limits.Behind && len(a.held) < a.o.Limits.Most+a.o.Limits.Behind &&
		(by == aWork || a.staying == 0 && a.line.turnOf(id, a.usual)) {
		return true, true, ""
	}
	for id, h := range a.held {
		// Closing one of those gives no visitor a place.
		if by == aVisitor && h.behind {
			continue
		}
		if h.closing != nil {
			if h.behind || usual <= a.o.Limits.Open {
				return false, false, "" // its place is free when it is closed, and not before
			}
			continue
		}
		if h.org != nil && h.users == 0 && h.org.Work.Idle() && (shut == "" || h.used.Before(a.held[shut].used)) {
			shut = id
		}
	}
	return shut == "" && by == aVisitor && usual < a.o.Limits.Most, false, shut
}

// free tells whoever waits for a place to look again. mu is held.
func (a *Orgs) free() {
	close(a.changed)
	a.changed = make(chan struct{})
}

func (a *Orgs) letGo(id string, h *held, by who) {
	now := a.o.Now()
	a.mu.Lock()
	h.users--
	h.used = now
	if by != aVisitor {
		h.works--
	}
	if by == aStaying {
		h.runs--
	}
	over := false
	switch {
	case h.users == 0:
		a.free()
		over = !a.closed && (h.behind || len(a.held)-a.behind > a.o.Limits.Open)
	case h.behind && h.works == 0: // visitors stay in it
		a.leavesBehind(h)
		a.free()
	}
	a.unlock()
	if over {
		a.closeUnused()
	}
}

// open opens one, and tells whoever waits for it.
func (a *Orgs) open(id, path string, h *held) {
	err := errors.New("the database could not be opened") // for an opening that breaks
	var org *Org
	defer func() {
		now := a.o.Now()
		a.mu.Lock()
		if err == nil && a.closed { // it stays so
			a.mu.Unlock()
			err = errors.Join(ErrClosed, org.shut()) // which holds up nobody else
			a.mu.Lock()
		}
		if err == nil {
			h.org, h.used = org, now
			a.opened++
			// Whoever asked for it may have gone: it must not keep a place for nobody.
			if h.users == 0 {
				a.lookNow()
			}
		} else {
			h.err = err
			a.drop(id, h) // the next to ask tries again
		}
		a.unlock()
		close(h.ready)
	}()
	org, err = a.ready(id, path, h)
}

// ready is an organization whose database is open and up to date.
func (a *Orgs) ready(id, path string, h *held) (_ *Org, err error) {
	toMake := false
	if a.o.ToMake != nil {
		if toMake, err = a.o.ToMake(id); err != nil {
			return nil, fmt.Errorf("whether its database is to be made: %w", err)
		}
	}
	if toMake {
		if err := a.Make(id); err != nil {
			return nil, err
		}
	}
	s, err := store.OpenWorkThere(path)
	if err != nil {
		return nil, err
	}
	s.DB().SetMaxOpenConns(a.o.Limits.Connections)
	s.DB().SetMaxIdleConns(max(1, a.o.Limits.Kept))
	org := &Org{ID: id, Store: s, Work: a.o.Work.Part(), of: a, in: h}
	s.Work = org.Work
	// What is over the number is closed as its work ends, with nobody there to leave it.
	org.Work.WhenIdle(a.look)
	ready := false
	defer func() {
		if !ready { // also when Ready breaks
			err = errors.Join(err, org.shut())
		}
	}()
	if a.o.Ready != nil {
		if err := a.o.Ready(org); err != nil {
			return nil, err
		}
	}
	ready = true
	if toMake && a.o.Made != nil {
		a.o.Made(id)
	}
	return org, nil
}

// openedWithin is how long shut waits for a connection that was still being opened.
const openedWithin = 30 * time.Second

// shut ends what goes on in the background of one, and closes its database. database/sql may
// still be opening a connection then, which nobody waits for: the database is closed only once
// that one is too.
func (o *Org) shut() error {
	o.Work.Stop()
	o.Work.Wait(context.Background())
	err := o.Store.Close()
	db := o.Store.DB()
	for end := time.Now().Add(openedWithin); db.Stats().OpenConnections > 0; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			log.Printf("orgs: waited %v for the connections of a closed database, and %d are still open",
				openedWithin, db.Stats().OpenConnections)
			break
		}
	}
	return err
}

// Each does something with every organization, one after another. One that fails keeps it
// from no other; the error names every one that did. It goes no further once ctx has ended.
func (a *Orgs) Each(ctx context.Context, do func(*Org) error) error {
	ids, err := a.o.IDs()
	if err != nil {
		return fmt.Errorf("list the organizations: %w", err)
	}
	var failed []error
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return errors.Join(append(failed, err)...)
		}
		asked := false
		err := a.UseBehind(ctx, id, func(o *Org) error {
			asked = true
			return do(o)
		})
		if err != nil && asked { // Use names it in an error of its own
			err = fmt.Errorf("organization %s: %w", id, err)
		}
		failed = append(failed, err)
	}
	return errors.Join(failed...)
}

// CloseIdle closes what nobody has used for as long as Limits says, and of what is open
// beyond their number what nobody uses now. New has it done from time to time.
// Exported for the tests of other packages: the program calls closeUnused.
func (a *Orgs) CloseIdle() { a.closeUnused().Wait() }

// closeUnused begins to close those, side by side: one that is slow holds up nobody but
// whoever asks for it. What it gives waits until they are closed.
func (a *Orgs) closeUnused() *sync.WaitGroup {
	all := new(sync.WaitGroup)
	for id, h := range a.unused() {
		all.Add(1)
		a.o.Work.Go("", func() {
			defer all.Done()
			a.shut(id, h)
		})
	}
	return all
}

// lookNow has closeOver called soon, by nobody who is here.
func (a *Orgs) lookNow() {
	select {
	case a.look <- struct{}{}:
	default:
	}
}

// closeOver closes what nobody uses where more are open than may be, or a place of the work
// behind is held: letGo does it for whoever leaves, and this where nobody does.
func (a *Orgs) closeOver() {
	a.mu.Lock()
	over := !a.closed && (a.behind > 0 || len(a.held)-a.behind > a.o.Limits.Open)
	a.mu.Unlock()
	if over {
		a.closeUnused()
	}
}

// shut closes one that is marked as being closed.
func (a *Orgs) shut(id string, h *held) {
	defer a.gone(id, h)
	if err := h.org.shut(); err != nil {
		log.Printf("organization %s: closing its database: %v", id, err)
	}
}

// drop takes h out of what is held, and tells whoever waits for a place. mu is held.
func (a *Orgs) drop(id string, h *held) {
	h.usual = nil // one that is closed has not become a usual one
	a.leavesBehind(h)
	delete(a.held, id)
	a.free()
}

// unused picks those that CloseIdle is to close, and marks them as being closed: with one
// that has work under way nothing is done.
func (a *Orgs) unused() map[string]*held {
	now := a.o.Now()
	a.mu.Lock()
	defer a.mu.Unlock()
	var free []string
	picked := map[string]*held{}
	over := -a.o.Limits.Open
	for id, h := range a.held {
		if h.closing != nil {
			continue
		}
		idle := h.org != nil && h.users == 0 && h.org.Work.Idle()
		switch {
		case h.behind:
			// It is beyond the usual number, whatever that is now.
			if idle {
				h.closing = make(chan struct{})
				picked[id] = h
			}
		case idle:
			free = append(free, id)
			over++
		default:
			over++
		}
	}
	slices.SortFunc(free, func(x, y string) int { return a.held[x].used.Compare(a.held[y].used) })
	for i, id := range free {
		h := a.held[id]
		if i < over || now.Sub(h.used) >= a.o.Limits.Idle {
			h.closing = make(chan struct{})
			picked[id] = h
		}
	}
	return picked
}

// gone lets whoever waits for one that was closed open it again.
func (a *Orgs) gone(id string, h *held) {
	a.mu.Lock()
	defer a.unlock()
	close(h.closing)
	a.drop(id, h)
}

// atTheEnd is how long Close waits for what still goes on in the organizations. A stop has
// waited for it by then; the program must not wait a second time for what it gave up.
const atTheEnd = time.Second

// Close closes every database, at the end of the program.
func (a *Orgs) Close() error {
	a.own.Stop()
	a.mu.Lock()
	a.closed = true
	a.free()
	open := map[string]*held{}
	var closing []chan struct{}
	for id, h := range a.held {
		switch {
		case h.closing != nil:
			closing = append(closing, h.closing)
		case h.org != nil:
			h.closing = make(chan struct{})
			open[id] = h
		}
	}
	a.mu.Unlock()

	ctx, done := context.WithTimeout(context.Background(), atTheEnd)
	defer done()
	for _, h := range open {
		h.org.Work.Stop()
	}
	var failed []error
	for id, h := range open {
		h.org.Work.Wait(ctx)
		if err := h.org.Store.Close(); err != nil {
			failed = append(failed, fmt.Errorf("organization %s: %w", id, err))
		}
		a.gone(id, h)
	}
	for _, one := range closing {
		select {
		case <-one:
		case <-ctx.Done():
		}
	}
	return errors.Join(failed...)
}

// Limit is how many databases are open at most, but for those that are all in use.
func (a *Orgs) Limit() int { return a.o.Limits.Open }

// Count is how many databases are open now, and how many times one was opened.
func (a *Orgs) Count() (open, opened int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, h := range a.held {
		if h.org != nil {
			open++
		}
	}
	return open, a.opened
}
