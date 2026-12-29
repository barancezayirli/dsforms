package orgs

import (
	"context"
	"errors"
	"slices"
	"time"
)

// The one place of the work behind for what goes on long (UseToStay) is had in turns: whoever
// wants it stands in a line, and whoever has it gives it up after a piece of its work where
// somebody does. The line is kept in memory alone: after a start the next look makes it anew.

// ErrNoPlace is the answer of TryToStay where the place is another's.
var ErrNoPlace = errors.New("the place for what goes on long is another's")

const (
	// wishStands is how long one stays in the line who does not ask again: whoever looks for
	// what is due does so within a minute, and one with nothing left to do never asks.
	wishStands = 2 * time.Minute
	// closeWithin is how long one that was left is watched, to be closed as soon as what it
	// did has ended. After that the closing from time to time does it.
	closeWithin = time.Minute
	closeLook   = 10 * time.Millisecond
	// wishAgain is how often whoever waits in the line says so anew: less than wishStands.
	// It is woken when anything changes, and this is for one that went without a word.
	wishAgain = 30 * time.Second
)

// wish is one organization in the line.
type wish struct {
	id    string
	asked time.Time // when it last asked
}

// TryToStay is UseToStay for whoever must not wait for the place: where it is another's, it
// is ErrNoPlace at once, and the organization has its turn kept.
func (a *Orgs) TryToStay(ctx context.Context, id string, do func(*Org) error) error {
	return a.use(ctx, id, aTrying, do)
}

// WaitToStay waits in the line until what goes on long may be begun in it: until it is its
// turn, or it is in a usual place. It is false where ctx has ended or a stop has begun first,
// and then it has left the line.
func (o *Org) WaitToStay(ctx context.Context) bool {
	a, h := o.of, o.in
	for {
		a.mu.Lock()
		if a.closed || a.removing[o.ID] != nil || ctx.Err() != nil || o.Work.Stopped() {
			a.wishesNoMore(o.ID)
			a.mu.Unlock()
			return false
		}
		if h.behind && !h.stays && a.mayStay(o.ID) {
			h.stays = true
			a.staying++
		}
		if !h.behind || h.stays {
			a.wishesNoMore(o.ID)
			a.mu.Unlock()
			return true
		}
		a.wishesToStay(o.ID)
		changed := a.changed
		a.mu.Unlock()
		select {
		case <-changed:
		case <-ctx.Done():
		case <-o.Work.Stopping():
		case <-time.After(wishAgain):
		}
	}
}

// LeaveLine takes an organization out of the line for the place: it will not ask for it, and
// whoever stands behind it need not wait for that.
func (a *Orgs) LeaveLine(id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.wishesNoMore(id)
}

// WhenPlaceToStayIsFree has do called each time the place is given back. do is called with
// the organizations locked: it must neither wait nor ask them anything.
func (a *Orgs) WhenPlaceToStayIsFree(do func()) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.stayFree = do
}

// line drops from the line those that asked no more. mu is held.
func (a *Orgs) line() []wish {
	now := a.o.Now()
	a.wishes = slices.DeleteFunc(a.wishes, func(w wish) bool { return now.Sub(w.asked) > wishStands })
	return a.wishes
}

// wishesToStay has id in the line, at the end where it was not in it. mu is held.
func (a *Orgs) wishesToStay(id string) {
	now := a.o.Now()
	for i, w := range a.line() {
		if w.id == id {
			a.wishes[i].asked = now
			return
		}
	}
	a.wishes = append(a.wishes, wish{id, now})
}

// wishesNoMore takes id out of the line, and has whoever waits look again. mu is held.
func (a *Orgs) wishesNoMore(id string) {
	before := len(a.wishes)
	a.wishes = slices.DeleteFunc(a.wishes, func(w wish) bool { return w.id == id })
	if len(a.wishes) < before {
		a.free()
	}
}

// mayStay says whether id may take the place now: it is free, and nobody is before it. mu is
// held.
func (a *Orgs) mayStay(id string) bool {
	line := a.line()
	return a.staying == 0 && (len(line) == 0 || line[0].id == id)
}

// Piece is asked by what goes on long before each piece of its work. one says that it is in
// the place that others may want, so the piece is to be a small one. aside says that it has
// had its piece and somebody else wants the place: it begins nothing more, the organization
// is closed as soon as it can be, which frees the place, and it stands at the end of the line.
// In a usual place both are false.
func (o *Org) Piece() (one, aside bool) {
	a := o.of
	a.mu.Lock()
	defer a.mu.Unlock()
	h := o.in
	if !h.behind || !h.stays {
		return false, false
	}
	others := slices.ContainsFunc(a.line(), func(w wish) bool { return w.id != o.ID })
	if !h.leaving && (!h.had || !others) {
		h.had = true
		return true, false
	}
	// The wish is made once, as it stands aside: one that is leaving already has nothing more
	// to ask for, or has its wish.
	if !h.leaving {
		a.wishesToStay(o.ID)
		a.leave(o.ID, h)
	}
	return false, true
}

// Leave closes an organization in the place for what goes on long as soon as it can be, so
// that the place is another's: for one that has nothing left to do there.
func (o *Org) Leave() {
	o.of.mu.Lock()
	defer o.of.mu.Unlock()
	if o.in.behind && o.in.stays {
		o.of.leave(o.ID, o.in)
	}
}

// leave watches h until it can be closed. mu is held.
func (a *Orgs) leave(id string, h *held) {
	if h.leaving {
		return
	}
	h.leaving = true
	a.own.Go("", func() {
		end := time.After(closeWithin)
		for {
			select {
			case <-a.own.Stopping():
				return
			case <-end:
				return
			case <-time.After(closeLook):
			}
			a.mu.Lock()
			now := a.held[id] == h && h.closing == nil
			shut := now && h.behind && h.users == 0 && h.org != nil && h.org.Work.Idle()
			if shut {
				h.closing = make(chan struct{})
			}
			a.mu.Unlock()
			switch {
			case shut:
				a.shut(id, h)
				return
			case !now:
				return
			}
		}
	})
}
