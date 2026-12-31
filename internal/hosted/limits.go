package hosted

import (
	"errors"
	"log"
	"sync/atomic"
	"time"

	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	runs "github.com/barancezayirli/formward/internal/steps"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
)

// Limits is what one organization may do, asked of the main database at each question, so
// that a plan changed by a command holds at the next request. It is the handler.Limits and
// the mcpserver.Limits of an organization.
type Limits struct {
	main  *service.Main
	id    string
	store *store.Store
	work  *underway.Work
	notes *underway.Work // of what notes a step in the main database
	now   func() time.Time
	// What holds the note of a step for a message that is coming, and what takes it away
	// (Background.notesSteps). nil is none of it.
	coming, writing func() (over func())
	ran             func()
	// deleted says that the organization is being deleted (Background.notesSteps). nil is never.
	deleted func() bool

	// first is what was noted of a first message when the plan was last read, nil before that.
	first atomic.Pointer[firstNote]

	copies underway.Latest[struct{}] // the months whose tally is waiting to be read
	// reading is held from reading a tally until it is handed on, so that a later reading
	// is handed on later. It is a channel of one, as Background.notes is and for its reason.
	reading chan struct{}
	// counted is what follows each copy that Counted makes, nil for nothing.
	counted func()
}

// firstNote is what service.Main.FirstMessage says.
type firstNote struct{ taken, noted bool }

// NewLimits is the Limits of the organization id, whose database is s. work is what goes on
// in the organization's background; now is nil for the computer's clock.
func NewLimits(main *service.Main, id string, s *store.Store, work *underway.Work, now func() time.Time) *Limits {
	if now == nil {
		now = time.Now
	}
	return &Limits{main: main, id: id, store: s, work: work, notes: work, now: now, reading: make(chan struct{}, 1)}
}

// inForce is what holds now. ok is false where that can't be read, which the log says.
func (l *Limits) inForce() (may plan.InForce, ok bool) {
	may, taken, noted, err := l.main.InForceAndFirst(l.id)
	if err == nil {
		l.first.Store(&firstNote{taken, noted})
	}
	if err != nil {
		log.Printf("organization %s: limits: %v", l.id, err)
		return plan.InForce{}, false
	}
	return may, true
}

// Feature says whether the plan has one, and known is false where that can't be read
// (handler.Featured).
func (l *Limits) Feature(f plan.Feature) (has, known bool) {
	may, ok := l.inForce()
	return ok && may.Has(f), ok
}

// Allowance is what holds now: as many held messages can be read in a month as the plan
// has messages. Where the plan can't be read it is the zero one.
func (l *Limits) Allowance() store.Allowance {
	may, ok := l.inForce()
	if !ok {
		return store.Allowance{}
	}
	return l.allows(l.now(), may)
}

// allows is the Allowance of what is in force, at a moment.
func (l *Limits) allows(at time.Time, may plan.InForce) store.Allowance {
	a := store.Allow(at, may.Messages, may.Messages, may.HeldDays)
	if !may.Has(plan.Freebie) {
		a = a.WithoutFreebie()
	}
	return a
}

// StepsDue notes in the main database that a step of a message is to be done then, so that the
// organization is opened for it (handler.NotesTries). One that can't be noted holds up no
// message: the night finds it.
func (l *Limits) StepsDue(at time.Time) {
	// The write is counted too: it may end after the message it is for, and nobody else
	// would then take the note away.
	written := held(l.writing)
	noted := make(chan struct{})
	l.notes.Go("", func() {
		defer close(noted)
		defer written()
		if err := l.main.StepsDue(l.id, at); err != nil {
			log.Printf("organization %s: %v", l.id, err)
		}
	})
	// Another may have the turn to write to the main database for long.
	select {
	case <-noted:
	case <-time.After(noteWithin):
	}
}

// Coming is StepsDue for a message that is about to be let in (handler.NotesTries): until
// over is called, nobody takes the note away.
func (l *Limits) Coming(at time.Time) (over func()) {
	stored := held(l.coming)
	l.StepsDue(at)
	return func() {
		stored()
		l.Ran()
	}
}

// Ran takes the note of steps away where nothing waits any more (handler.NotesTries).
func (l *Limits) Ran() {
	if l.ran != nil {
		l.ran()
	}
}

// held holds the note of steps by what by counts, until over is called.
func held(by func() (over func())) (over func()) {
	if by == nil {
		return func() {}
	}
	return by()
}

// StepFailed counts a step that is given up, for how the service is doing and who may misuse it.
func (l *Limits) StepFailed(refused string) {
	if err := l.main.CountFailedStep(l.id, refused); err != nil {
		log.Printf("organization %s: %v", l.id, err)
	}
}

// SendFailed counts the address that a mail server would not take an email for, where the email was no step:
// one to a whole waitlist, and a waitlist's own confirmation (handler.CountsSends).
func (l *Limits) SendFailed(to string, err error) {
	if runs.Result(err).Said != runs.SaidMailRefused {
		return
	}
	if err := l.main.CountRefused(l.id, to); err != nil {
		log.Printf("organization %s: %v", l.id, err)
	}
}

// Halted says that no further step of the organization is to be begun (handler.Halts): it is being
// deleted, or is suspended.
func (l *Limits) Halted() bool {
	if l.deleted != nil && l.deleted() {
		return true
	}
	is, err := IsSuspended(l.main, l.id)
	if err != nil {
		log.Printf("organization %s: whether it is suspended: %v", l.id, err)
	}
	return is || err != nil
}

// noteWithin is how long whoever has a note made waits for it.
const noteWithin = time.Second

// Now is the service's clock.
func (l *Limits) Now() time.Time { return l.now() }

// HeldDays is the plan's, and never an install's.
func (l *Limits) HeldDays(int) (int, bool) {
	may, ok := l.inForce()
	return may.HeldDays, ok
}

// Counted copies the organization's own tally of this month to the main database, in the
// background. The tally is read here, and written with those of all other organizations
// (service.Main.CopyTallyLater): the organization is not busy with it while it waits. It is
// the whole of the month, so that what a failed or a stopped copy left out comes with the
// next one of that month. Of a month that has ended none follows: the nightly round copies
// last month's tally.
func (l *Limits) Counted() {
	month := plan.Month(l.now())
	l.copies.Later(l.work, "count", month, struct{}{}, func(take func() struct{}) {
		l.handOn(month, take)
		if l.counted != nil {
			l.counted()
		}
	})
}

// handOn reads the tally of a month and hands it on to be written.
func (l *Limits) handOn(month string, take func() struct{}) {
	l.reading <- struct{}{}
	defer func() { <-l.reading }()
	take() // before the tally is read: what is counted from here on is read once more
	t, err := l.tally(month)
	if err != nil {
		log.Printf("organization %s: copy the count of %s: %v", l.id, month, err)
		return
	}
	l.main.CopyTallyLater(l.id, month, t)
}

// Make notes the address in the main database and then has write make what it leads to: a
// crash in between leaves an address without a form, never a form no visitor can reach.
func (l *Limits) Make(waitlist bool, id string, write func() error) error {
	if waitlist {
		if err := l.main.AddAddress(l.id, service.AWaitlist, id); err != nil {
			return err
		}
		return l.orGone(id, write)()
	}
	return l.madeForm(id, l.orGone(id, write))
}

// orGone is write, which gives the place of the address back where it fails.
func (l *Limits) orGone(id string, write func() error) func() error {
	return func() error {
		err := write()
		if err != nil {
			err = errors.Join(err, l.gone(id))
		}
		return err
	}
}

// Delete deletes first and then notes that the address is gone. What was deleted is
// deleted: an address that can't be noted so leads to nothing all the same, and counts
// toward the plan until it is.
func (l *Limits) Delete(id string, remove func() error) error {
	if err := remove(); err != nil {
		return err
	}
	if err := l.gone(id); err != nil {
		log.Printf("organization %s: %s was deleted, and its address could not be noted: %v", l.id, id, err)
	}
	return nil
}

// gone notes that the address leads to nothing, unless its form or waitlist is there: the
// organization may have been put back from a copy since it was deleted, and a form can be
// made and still end with an error. Where that can't be asked, nothing is taken from it.
func (l *Limits) gone(id string) error {
	return l.main.AddressLost(l.id, id, func() (bool, error) { return lost(l.store, id) })
}

// lost says whether there is neither a form nor a waitlist of this id. No id is of both.
func lost(s *store.Store, id string) (bool, error) {
	if _, err := s.GetForm(id); !errors.Is(err, store.ErrNotFound) {
		return false, err
	}
	if _, err := s.GetWaitlist(id); !errors.Is(err, store.ErrNotFound) {
		return false, err
	}
	return true, nil
}

// tally is the organization's own tally of a month, as the main database takes it.
func (l *Limits) tally(month string) (service.Tally, error) {
	t, err := l.store.Tally(month)
	return service.Tally{Accepted: t.Accepted, Held: t.Held}, err
}

// readInto reads the tally of a month and puts it with those that are still to be written.
func (l *Limits) readInto(read map[service.MonthOf]service.Tally, month string) error {
	t, err := l.tally(month)
	if err == nil {
		read[service.MonthOf{Organization: l.id, Month: month}] = t
	}
	return err
}

// copyTally copies the organization's own tally of a month to the main database, and returns
// when that is done.
func (l *Limits) copyTally(month string) error {
	t, err := l.tally(month)
	if err != nil {
		return err
	}
	return l.main.CopyTally(l.id, month, t)
}
