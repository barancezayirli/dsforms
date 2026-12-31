package handler

import (
	"cmp"
	"context"
	"errors"
	"log"
	"sync"
	"time"

	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/safe"
	"github.com/barancezayirli/formward/internal/sender"
	runs "github.com/barancezayirli/formward/internal/steps"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
)

// OwedStore is what sending an owed confirmation reads and notes.
type OwedStore interface {
	OwedEntries(after int) (ids []string, last int, err error)
	ClaimEntry(id string, now time.Time, tried int) (store.WaitlistEntry, bool, error)
	GetWaitlist(id string) (store.Waitlist, error)
	LeaveKey(waitlistID, email string) (string, error)
	EntrySent(id string) error
	UnclaimEntry(id string) error
	EntryFailed(id string) (int, error)
	OweTried(id string) error
}

// Confirmations sends what sign-ups are owed. Site is where the link to leave leads.
type Confirmations struct {
	Store OwedStore
	Mail  ConfirmationMailer // nil where there is no mail server
	Work  *underway.Work
	Site  string
	// Foot is the foot of an email to a waitlist (letter.Foot); nil adds none.
	Foot  func(*letter.Letter) error
	Until context.Context // ends the writing of what was sent; nil ends none
	// Halted says that nothing more is to be written of this data: it is being deleted. A
	// stop is not that. nil is never.
	Halted func() bool
	// Stale says of a sign-up that came then that it is not written to any more; it stays on its list. nil
	// says it of none.
	Stale func(came time.Time) bool
	// Failed is told of a confirmation that could not be handed over, nil for nobody.
	Failed func(to string, err error)
	// Rounds says that All is what tries again, and so has to wait between two tries.
	Rounds bool

	// left are those that All tries again later, by sign-up. A start forgets it, and tries
	// them at once.
	mu   sync.Mutex
	left map[string]leftTill
}

type leftTill struct {
	failed int
	until  time.Time
}

// Send sends the confirmation that one sign-up is owed, unless somebody else has it. tried is
// how often it may have failed before, and now what time it is.
func (c *Confirmations) Send(id string, now func() time.Time, tried int, count *Count) error {
	claimed := now()
	entry, mine, err := c.Store.ClaimEntry(id, claimed, tried)
	if err != nil || !mine {
		return err
	}
	list, err := c.Store.GetWaitlist(entry.WaitlistID)
	if err != nil {
		return errors.Join(err, c.Store.UnclaimEntry(entry.ID))
	}
	if c.Mail == nil || list.ConfirmSubject == "" || c.Stale != nil && c.Stale(entry.CreatedAt) {
		return c.Store.EntrySent(entry.ID)
	}
	done := c.Work.Begin("email")
	defer done()
	key, err := c.Store.LeaveKey(list.ID, entry.Email)
	if errors.Is(err, store.ErrNotFound) {
		return c.Store.EntrySent(entry.ID) // they left
	}
	if err != nil {
		// Without its link it is not sent: it goes later.
		return errors.Join(err, c.Store.UnclaimEntry(entry.ID))
	}
	// The try ends as that of a step does, at a stop (Until) or when the time of an email is up.
	// The context is made in here too: it asks Until, which is somebody else's code.
	err = safe.Error(func() error {
		ctx, cancel := context.WithTimeout(cmp.Or(c.Until, context.Background()), runs.EmailTime)
		defer cancel()
		return runs.TimeUp(ctx, Confirm(footed(lettersWithin(ctx, c.Mail), c.Foot), list, entry.Email, sender.NameTyped(entry.Data), entry.Position,
			letter.LeaveAt(c.Site, list.ID, key)))
	})
	var broke *safe.Panic
	if errors.As(err, &broke) {
		log.Printf("panic in the confirmation of sign-up %s: %s\n%s", entry.ID, broke.Words(true), broke.Stack)
	}
	return Answered(c.Work, "email", count, err,
		func() error {
			return HeldBack(err, Waiting{Entry: true, ID: entry.ID, Tried: tried, Came: entry.CreatedAt}, func() error { return c.Store.UnclaimEntry(entry.ID) })
		},
		func() error {
			return c.claim(claimed, now).Keep(true, func() error { return c.Store.EntrySent(entry.ID) })
		},
		func() (int, error) {
			if c.Failed != nil {
				c.Failed(entry.Email, err)
			}
			// No try will change a clear no.
			if runs.Result(err).Is == runs.Refused {
				return 1, c.claim(claimed, now).Keep(true, func() error { return c.Store.EntrySent(entry.ID) })
			}
			return c.failed(entry.ID, claimed, now)
		})
}

// NotTaken has a sign-up whose first confirmation was not taken, though it may be later,
// owed it with that try counted.
func (c *Confirmations) NotTaken(id string) error {
	c.hold(id, 1, time.Now()) // before it is owed, so that no round takes it first
	return c.Store.OweTried(id)
}

// failed counts a try of one that was claimed at a time, and says how many ways it gave up.
func (c *Confirmations) failed(id string, claimed time.Time, now func() time.Time) (givenUp int, err error) {
	err = c.claim(claimed, now).Keep(false, func() error {
		givenUp, err = c.Store.EntryFailed(id)
		return err
	})
	c.mu.Lock()
	tried := c.left[id].failed + 1
	c.mu.Unlock()
	if givenUp > 0 || tried >= store.SendTries {
		c.mu.Lock()
		delete(c.left, id)
		c.mu.Unlock()
		return givenUp, err
	}
	c.hold(id, tried, now())
	return givenUp, err
}

// hold has All leave one alone that failed so often, as long as a step would wait.
func (c *Confirmations) hold(id string, failed int, at time.Time) {
	if !c.Rounds {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.left == nil {
		c.left = map[string]leftTill{}
	}
	c.left[id] = leftTill{failed: failed, until: at.Add(runs.After(failed))}
}

func (c *Confirmations) held(id string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return time.Now().Before(c.left[id].until)
}

// claim is what writing down what became of one that was claimed at a time is held to.
func (c *Confirmations) claim(at time.Time, now func() time.Time) runs.Claim {
	held := runs.Claim{Until: at.Add(store.SendingFor), Now: now, Halted: c.Halted}
	if c.Until != nil {
		held.End = c.Until.Done()
	}
	return held
}

// All sends all that are owed, a piece at a time, until stopped says so. It is how an install
// sends them: it has one data file.
func (c *Confirmations) All(stopped func() bool) {
	owed := map[string]bool{}
	for after := 0; ; {
		ids, last, err := c.Store.OwedEntries(after)
		if err != nil {
			log.Printf("confirmations that are owed: %v", err)
			return
		}
		if len(ids) == 0 {
			c.forget(owed)
			return
		}
		for _, id := range ids {
			if stopped() {
				return
			}
			owed[id] = true
			if c.held(id) {
				continue
			}
			if err := c.Send(id, time.Now, store.SendTries, nil); err != nil {
				log.Printf("the confirmation of sign-up %s: %s", id, c.Work.Cleaned(err))
			}
		}
		after = last
	}
}

// forget drops what is kept of every confirmation that is owed no more, however it ended: it
// went out, or its sign-up, its list or its words are gone. owed are all that are owed now. One
// that is held for a time to come stays: it may be held before it is owed (NotTaken).
func (c *Confirmations) forget(owed map[string]bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for id, one := range c.left {
		if !owed[id] && !time.Now().Before(one.until) {
			delete(c.left, id)
		}
	}
}
