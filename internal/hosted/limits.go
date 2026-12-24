package hosted

import (
	"errors"
	"log"
	"time"

	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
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
	now   func() time.Time

	copies underway.Latest[struct{}] // the months whose tally is waiting to be copied
	// counted is what follows each copy that Counted makes, nil for nothing.
	counted func()
}

// NewLimits is the Limits of the organization id, whose database is s. work is what goes on
// in the organization's background; now is nil for the computer's clock.
func NewLimits(main *service.Main, id string, s *store.Store, work *underway.Work, now func() time.Time) *Limits {
	if now == nil {
		now = time.Now
	}
	return &Limits{main: main, id: id, store: s, work: work, now: now}
}

// inForce is what holds now. ok is false where that can't be read, which the log says.
func (l *Limits) inForce() (may plan.InForce, ok bool) {
	may, err := l.main.InForce(l.id)
	if err != nil {
		log.Printf("organization %s: limits: %v", l.id, err)
		return plan.InForce{}, false
	}
	return may, true
}

// Allowance is what holds now: as many held messages can be read in a month as the plan
// has messages. Where the plan can't be read it is the zero one.
func (l *Limits) Allowance() store.Allowance {
	may, ok := l.inForce()
	if !ok {
		return store.Allowance{}
	}
	return l.allows(may)
}

// allows is the Allowance of what is in force.
func (l *Limits) allows(may plan.InForce) store.Allowance {
	return store.Allow(l.now(), may.Messages, may.Messages, may.HeldDays)
}

// HeldDays is the plan's, and never an install's.
func (l *Limits) HeldDays(int) (int, bool) {
	may, ok := l.inForce()
	return may.HeldDays, ok
}

// Counted copies the organization's own tally of this month to the main database, in the
// background. It copies the whole of the month, so that what a failed or a stopped copy left
// out comes with the next one of that month. Of a month that has ended none follows: T13
// copies last month's tally.
func (l *Limits) Counted() {
	month := plan.Month(l.now())
	l.copies.Later(l.work, "count", month, struct{}{}, nil, func(take func() struct{}) {
		take() // before the tally is read: what is counted from here on has a copy of its own
		if err := l.copyTally(month); err != nil {
			log.Printf("organization %s: copy the count of %s: %v", l.id, month, err)
		}
		if l.counted != nil {
			l.counted()
		}
	})
}

// Make notes the address in the main database and then has write make what it leads to: a
// crash in between leaves an address without a form, never a form no visitor can reach.
func (l *Limits) Make(waitlist bool, id string, write func() error) error {
	of := service.AForm
	if waitlist {
		of = service.AWaitlist
	}
	if err := l.main.AddAddress(l.id, of, id); err != nil {
		return err
	}
	err := write()
	if err != nil {
		err = errors.Join(err, l.gone(id))
	}
	return err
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

// copyTally copies the organization's own tally of a month to the main database.
func (l *Limits) copyTally(month string) error {
	t, err := l.store.Tally(month)
	if err != nil {
		return err
	}
	return l.main.CopyTally(l.id, month, service.Tally{Accepted: t.Accepted, Held: t.Held})
}
