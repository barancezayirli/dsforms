package orgs

import (
	"context"
	"errors"
	"time"
)

// The one place of the work behind for what goes on long (UseToStay) is had in turns: whoever
// wants it stands in a line (line.go), and whoever has it gives it up after a piece of its work
// where somebody does.

// ErrNoPlace is the answer of TryToStay where the place is another's.
var ErrNoPlace = errors.New("the place for what goes on long is another's")

const (
	// closeWithin is how long one that was left is watched, to be closed as soon as what it
	// did has ended. After that the closing from time to time does it.
	closeWithin = time.Minute
	closeLook   = 10 * time.Millisecond
	// wishAgain is how often whoever waits in the line says so anew: less than wishStands.
	// It is woken when anything changes.
	wishAgain = 30 * time.Second
)

// TryToStay is UseToStay for a list of emails, which must not wait for the place: where it is
// another's, it is ErrNoPlace at once, and the list has its turn kept.
func (a *Orgs) TryToStay(ctx context.Context, id string, do func(*Org) error) error {
	return a.use(ctx, id, aTrying, do)
}

// comesToStay counts one more who goes on long in h: it has the place where it is its turn,
// and stands in the line else. mu is held.
func (a *Orgs) comesToStay(id string, h *held, by who) {
	if by == aStaying {
		h.runs++
	}
	if !h.behind {
		a.takeBack(by.kind(), id) // a usual place, where nobody needs a turn
		return
	}
	// A list sends nothing in one that is on its way to being closed (Piece), so it keeps its
	// wish there.
	if a.grant(id, h); h.stays && !(h.leaving && by == aTrying) {
		h.listed = h.listed || by == aTrying
		a.takeBack(by.kind(), id)
	} else {
		a.line.ask(wisher{by.kind(), id})
	}
}

// callIsOver takes back, as a call to use ends, what it wished for: the wish of the runs
// where none of them is at it, and that of a list whose call failed, but for the one that
// found no place, which keeps its turn.
func (a *Orgs) callIsOver(id string, by who, err *error) {
	switch {
	case by == aStaying:
		a.mu.Lock()
		defer a.unlock()
		h := a.held[id]
		if h != nil && h.runs > 0 {
			return
		}
		a.takeBack(aRun, id)
		// Others may hold it open for long, such as an export: the place is not theirs.
		if h != nil && h.stays && h.users > 0 && (!h.listed || h.leaving) {
			a.givesBack(h)
		}
	case by == aTrying && *err != nil && !errors.Is(*err, ErrNoPlace):
		a.LeaveLine(id)
	}
}

func (by who) kind() kind {
	if by == aStaying {
		return aRun
	}
	return aList
}

// unlock gives mu back, and then calls what was noted while it was held: nothing that can
// fail or wait is called with it.
func (a *Orgs) unlock() {
	after := a.after
	a.after = nil
	a.mu.Unlock()
	for _, do := range after {
		do()
	}
}

// takeBack takes the wish of one out of the line, and has whoever waits look again: whose turn
// it is may be another's now. mu is held.
func (a *Orgs) takeBack(of kind, id string) {
	if a.line.takeBack(wisher{of, id}) {
		a.free()
		a.turnIsNew()
	}
}

// givesBack frees the place that h has, and has whoever waits told. mu is held.
func (a *Orgs) givesBack(h *held) {
	h.stays, h.had, h.listed = false, false, false
	a.staying--
	a.free()
	if a.stayFree != nil {
		a.after = append(a.after, a.stayFree)
	}
}

// turnIsNew notes that whoever was turned away may have the place now. mu is held.
func (a *Orgs) turnIsNew() {
	if a.staying == 0 && len(a.line.wishes) > 0 && a.stayFree != nil {
		a.after = append(a.after, a.stayFree)
	}
}

// usual says whether an organization is in a usual place, and stays there. mu is held.
func (a *Orgs) usual(id string) bool {
	h := a.held[id]
	return h != nil && !h.behind && h.closing == nil
}

// needsNone takes back every wish of an organization that is being removed. mu is held.
func (a *Orgs) needsNone(id string) {
	a.takeBack(aList, id)
	a.takeBack(aRun, id)
}

// grant gives h the place where it is its turn and the place is free. mu is held.
func (a *Orgs) grant(id string, h *held) {
	if !h.stays && a.staying == 0 && a.line.turnOf(id, a.usual) {
		h.stays = true
		a.staying++
	}
}

// WaitToStay waits in the line until what goes on long may be begun in it: until it is its
// turn, or it is in a usual place. It is false where ctx has ended, a stop has begun or the
// organization is being removed. It is for a run, inside UseToStay, which takes the wish back
// as it ends.
func (o *Org) WaitToStay(ctx context.Context) bool {
	for {
		may, over, changed := o.askToStay(ctx)
		if may || over {
			return may
		}
		select {
		case <-changed:
		case <-ctx.Done():
		case <-o.Work.Stopping():
		case <-time.After(wishAgain):
		}
	}
}

func (o *Org) askToStay(ctx context.Context) (may, over bool, changed <-chan struct{}) {
	a, h := o.of, o.in
	a.mu.Lock()
	defer a.unlock()
	if a.closed || a.removing[o.ID] != nil || ctx.Err() != nil || o.Work.Stopped() {
		return false, true, nil
	}
	if h.behind {
		a.grant(o.ID, h)
	}
	if !h.behind || h.stays {
		a.takeBack(aRun, o.ID)
		return true, false, nil
	}
	a.line.ask(wisher{aRun, o.ID})
	return false, false, a.changed
}

// LeaveLine takes back the wish of an organization's list: it will not ask for the place.
func (a *Orgs) LeaveLine(id string) {
	a.mu.Lock()
	defer a.unlock()
	a.takeBack(aList, id)
}

// WhenPlaceToStayIsFree has do called each time the place is given back. do must not wait.
func (a *Orgs) WhenPlaceToStayIsFree(do func()) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.stayFree = do
}

// Piece is asked by a list before each piece of its work. one says that it is in the place
// that others may want, so the piece is to be a small one. aside says that it has had its
// piece and somebody else wants the place: it begins nothing more, the organization is closed
// as soon as it can be, which frees the place, and the list stands at the end of the line.
// In a usual place both are false.
func (o *Org) Piece() (one, aside bool) {
	a, h := o.of, o.in
	a.mu.Lock()
	defer a.unlock()
	switch {
	case !h.behind || !h.stays:
		return false, false
	case h.leaving:
		return false, true
	case !h.had || !a.line.othersThan(o.ID, a.usual):
		h.had, h.listed = true, true
		return true, false
	}
	a.takeBack(aList, o.ID)
	a.line.ask(wisher{aList, o.ID})
	a.leave(o.ID, h)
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
	a.closeWhenIdle(id, h)
}

// closeWhenIdle watches h until it can be closed. mu is held.
func (a *Orgs) closeWhenIdle(id string, h *held) {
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
			if shut, over := a.closeIfIdle(id, h); shut {
				a.shut(id, h)
				return
			} else if over {
				return
			}
		}
	})
}

// closeIfIdle marks h as being closed where nothing goes on in it. over says that it is no
// longer what is held for id.
func (a *Orgs) closeIfIdle(id string, h *held) (shut, over bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.held[id] != h || h.closing != nil {
		return false, true
	}
	if h.behind && h.users == 0 && h.org != nil && h.org.Work.Idle() {
		h.closing = make(chan struct{})
		return true, false
	}
	return false, false
}
