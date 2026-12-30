package orgs

import (
	"context"
	"log"
	"slices"
	"sync"
	"time"
)

// Which databases are closed while the program runs, and when. Close, at its end, is in orgs.go.

// lookApart is how long there is at least between two looks that were asked for (look): short
// works that come one after another don't have their organization closed after each.
const lookApart = 100 * time.Millisecond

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
