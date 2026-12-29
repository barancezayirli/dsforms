package orgs_test

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

const (
	plays = 8   // the seeds from 1 on
	steps = 150 // of each play

	aList, aRun = "list", "run"

	atOnce    = time.Second      // how long the place may be empty, and how soon who gives up is told
	aRound    = 45 * time.Second // each list that is due is come to this often
	patient   = 20 * time.Second // a visitor or other work has its organization by then
	mostRuns  = 4                // the service has no more at one moment
	mostOther = 2

	// stuck is on the computer's own clock, and only ends a play that would never end: one that did not
	// come to its next look in all that time. A slow one goes on, however long all of it takes.
	stuck = time.Minute
)

// alsoPlayed are seeds above those that have found something once.
var alsoPlayed = []uint64{14, 18, 26, 28, 30, 59, 60, 80, 98, 117}

// TestThePlaceIsHadInTurnsWhateverHappens plays at random what the service does with the place for
// what goes on long: lists of emails, which try and come again; runs, which wait in the line;
// visitors and other work that come and go; contexts that end at any moment; months that are used
// up; removals; and a stop. After each step has to hold:
//
//   - the organizations can be asked, so nobody left them locked, and nothing broke;
//   - one organization at most has the place;
//   - it is not empty for over a second while somebody waits for it;
//   - while one waits, each other list and each other run has one turn at most, and a list that has the
//     place sends one more email there only where nobody waits;
//   - whoever gives up is told at once, and nobody else waits without an end or is sent away;
//   - all of it ends at a stop.
//
// A play that fails says its seed and its steps. FORMWARD_PLAY=<seed> plays that one alone. The
// steps are the same each time; who comes first in one moment is not.
func TestThePlaceIsHadInTurnsWhateverHappens(t *testing.T) { // ORG-AC30, E12
	if !ownprocess.Is(t) { // it reads the log, and a lock that is held ends the process
		return
	}
	said := ownprocess.LogOf(t)
	seeds := slices.Clone(alsoPlayed)
	for seed := range uint64(plays) {
		seeds = append(seeds, seed+1)
	}
	if one := os.Getenv("FORMWARD_PLAY"); one != "" {
		seed, err := strconv.ParseUint(one, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		seeds = []uint64{seed}
	}
	t.Run("seed", func(t *testing.T) {
		for _, seed := range seeds {
			t.Run(fmt.Sprint(seed), func(t *testing.T) {
				t.Parallel()
				p := &play{seed: seed, rng: rand.New(rand.NewPCG(seed, 40)), at: map[string]*seen{}}
				over := make(chan struct{})
				defer close(over)
				go p.watched(over)
				synctest.Test(t, p.goes)
			})
		}
	})
	// What breaks in the background is caught there, and logged.
	if strings.Contains(said.String(), "panic") {
		t.Errorf("ORG-AC30 something broke in the background:\n%s", said)
	}
}

// play is a service, and what is seen of it from outside.
type play struct {
	*world
	seed  uint64
	rng   *rand.Rand // of the steps alone, or they would not be the same again
	open  int        // Limits.Open
	began time.Time

	mu       sync.Mutex // nothing is asked of the organizations with it held
	story    []string
	fault    string
	at       map[string]*seen
	guests   []*guest
	lastHeld time.Time // when somebody last had the place, or may have had it
	live     int       // how many of those that were begun go on
	stopped  bool

	freed atomic.Int64 // how often it was said that the place is free
	looks atomic.Int64 // how often it was looked at
}

// seen is one organization. Those whose name begins with v are of visitors alone: with enough of
// them in use, whatever else the work behind opens is in a place of the work behind.
type seen struct {
	id                string
	slow              time.Duration // how long its next opening takes
	openings, counted int           // counted is the opening whose turn was counted
	opening           bool
	mayBeUsual        bool      // it may be in a usual place, where nobody needs a turn
	usual             bool      // it surely is, until it is closed
	mayHold           bool      // it may have the place
	usedAt            time.Time // when somebody of the work behind was last in it
	tries, inside     int       // of the work behind: who asks to stay, and who is in it
	removing          bool
	removals          int
	list              *list
	run               *run
	withdrawn         bool // its list was taken back, which the next look at the lists finds out
}

// waiter is a list or a run.
type waiter struct {
	kind  string
	of    *seen
	waits bool
	since time.Time
	turns map[string]*turns // of each other organization, since then
	now   bool              // it has its turn now
	// removals is how many its organization had when it asked.
	removals int
}

// turns is how many an organization had, and which of its list and its run may have had them:
// each has a wish of its own, and who of them has part in a turn is not seen.
type turns struct {
	n     int
	kinds map[string]bool
}

func (w *waiter) String() string { return "the " + w.kind + " of " + w.of.id }

type list struct {
	waiter
	left   int
	piece  time.Duration
	sentIn int  // the opening in which it last had a piece in the place
	full   bool // the month is used up
	taken  bool // it is being tried, or sends
	aside  bool // it was turned away
	sender bool // its sender is at work
}

type run struct {
	waiter
	piece  time.Duration
	giveUp context.CancelFunc
	gaveUp time.Time
}

// guest is a visitor, or other work behind.
type guest struct {
	what   string
	of     *seen
	work   bool
	in     bool
	over   bool
	asked  time.Time
	goes   chan struct{}
	left   bool
	giveUp context.CancelFunc
	gaveUp time.Time
	// removals is how many its organization had when it came.
	removals int
}

func (g *guest) String() string { return g.what + " of " + g.of.id }

// says adds a line to the story. mu is held.
func (p *play) says(format string, args ...any) {
	at := time.Duration(0)
	if !p.began.IsZero() {
		at = time.Since(p.began).Round(time.Millisecond)
	}
	p.story = append(p.story, fmt.Sprintf("%10v  ", at)+fmt.Sprintf(format, args...))
}

// fails keeps the first thing that was wrong. mu is held.
func (p *play) fails(format string, args ...any) {
	if p.fault == "" {
		p.fault = fmt.Sprintf(format, args...)
		p.says("WRONG: %s", p.fault)
	}
}

func (p *play) told(fault string) string {
	return fmt.Sprintf("ORG-AC30, E12 seed %d: %s\nthe steps:\n%s", p.seed, fault, strings.Join(p.story, "\n"))
}

// breaks ends the process: with the organizations locked nothing in it could end.
func (p *play) breaks(fault string) {
	p.mu.Lock() // for good: what it says is the last
	fmt.Println(p.told(fault))
	os.Exit(1)
}

// watched ends the play once it goes no further. It is no part of it, and has the computer's own clock.
func (p *play) watched(over <-chan struct{}) {
	last, since := int64(-1), time.Now()
	for {
		select {
		case <-over:
			return
		case <-time.After(time.Second):
		}
		if now := p.looks.Load(); now != last {
			last, since = now, time.Now()
		} else if time.Since(since) > stuck {
			p.breaks("it goes no further: the organizations are locked, or something never ends")
		}
	}
}

// begins has something go on beside the steps.
func (p *play) begins(do func()) {
	p.mu.Lock()
	p.live++
	p.mu.Unlock()
	go p.guarded(func() {
		defer func() {
			p.mu.Lock()
			p.live--
			p.mu.Unlock()
		}()
		do()
	})
}

func (p *play) guarded(do func()) {
	defer func() {
		if broke := recover(); broke != nil {
			p.breaks(fmt.Sprintf("it broke: %v\n%s", broke, debug.Stack()))
		}
	}()
	do()
}

// goes is the play.
func (p *play) goes(t *testing.T) {
	p.open = 1 + p.rng.IntN(2)
	ids := []string{"v1", "v2"}[:p.open]
	for n := range 3 + p.rng.IntN(8) {
		ids = append(ids, string(rune('a'+n)))
	}
	p.world = newWorld(t, func(o *orgs.Options) {
		o.Now = time.Now
		o.Limits.Open, o.Limits.Most, o.Limits.Behind = p.open, p.open+3+p.rng.IntN(9), 9
		o.Ready = p.opens
	}, ids...)
	for _, id := range ids {
		p.at[id] = &seen{id: id}
	}
	p.began, p.lastHeld = time.Now(), time.Now()
	p.WhenPlaceToStayIsFree(func() {
		p.freed.Add(1)
		go p.guarded(func() { p.round(false) })
	})
	for _, id := range ids[:p.open] {
		p.comes(p.at[id], false)
	}
	p.passes(atOnce)
	p.begins(func() {
		for {
			p.round(true)
			time.Sleep(aRound)
			p.mu.Lock()
			over := p.stopped
			p.mu.Unlock()
			if over {
				return
			}
		}
	})
	for n := 0; n < steps && !p.wrong(); n++ {
		p.step(ids)
		p.passes([]time.Duration{10 * time.Millisecond, 300 * time.Millisecond, 2 * time.Second, 15 * time.Second}[p.rng.IntN(4)])
	}
	if p.rng.IntN(2) == 0 {
		p.calmsDown()
	}
	p.stops()
	if p.wrong() {
		t.Error(p.told(p.fault))
	}
}

func (p *play) wrong() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.fault != ""
}

// opens is what is done with each that was opened.
func (p *play) opens(o *orgs.Org) error {
	p.mu.Lock()
	one := p.at[o.ID]
	if one == nil { // newWorld makes them
		p.mu.Unlock()
		return nil
	}
	slow, usual, visited := one.slow, 0, false
	for _, g := range p.guests {
		if g.in && g.of.id[0] == 'v' {
			usual++
		}
		visited = visited || g.of == one && !g.work && !g.over
	}
	one.slow = 0
	one.openings++
	one.opening, one.usual, one.mayBeUsual = true, false, visited || usual < p.open
	one.mayHold = one.tries > 0
	p.says("%s is being opened, which takes %v", o.ID, slow)
	p.mu.Unlock()
	time.Sleep(slow)
	p.mu.Lock()
	defer p.mu.Unlock()
	one.opening, one.usedAt = false, time.Now()
	if one.mayHold {
		p.lastHeld = one.usedAt
	}
	return nil
}

// step is one more thing that happens.
func (p *play) step(ids []string) {
	of := p.at[ids[p.open+p.rng.IntN(len(ids)-p.open)]]
	// Much happens to one that something has just happened to.
	if p.rng.IntN(3) == 0 {
		for _, g := range slices.Backward(p.guestsNow()) {
			if g.of.id[0] != 'v' {
				of = g.of
				break
			}
		}
	}
	p.mu.Lock()
	removing, l, r := of.removing, of.list, of.run
	runs := 0
	for _, one := range p.at {
		if one.run != nil {
			runs++
		}
	}
	if of.slow = 0; p.rng.IntN(3) == 0 {
		of.slow = time.Duration(1+p.rng.IntN(5)) * time.Second
	}
	p.mu.Unlock()
	piece, many := time.Duration(1+p.rng.IntN(10))*time.Second, 1+p.rng.IntN(6)
	what, which := p.rng.IntN(100), p.rng.IntN(1000)
	switch {
	case what < 14 && !removing:
		p.comes(of, false)
	case what < 24 && !removing && p.others() < mostOther:
		p.comes(of, true)
	case what < 40:
		p.leaves(which, false)
	case what < 48:
		p.leaves(which, true)
	case what < 62 && !removing && r == nil && runs < mostRuns:
		p.runs(of, many, piece)
	case what < 66 && r != nil:
		p.mu.Lock()
		r.gaveUp = time.Now()
		p.says("%s gives up", r)
		p.mu.Unlock()
		r.giveUp()
	case what < 80 && !removing && l == nil:
		p.mu.Lock()
		of.list = &list{waiter: waiter{kind: aList, of: of}, left: many, piece: piece}
		of.withdrawn = false
		p.says("a list of %s is due: %d emails of %v", of.id, many, piece)
		p.mu.Unlock()
		p.begins(func() { p.tries(of) })
	case what < 89 && l != nil:
		p.mu.Lock()
		l.full = !l.full
		l.waits = l.waits && !l.full
		p.says("the month of %s is used up: %v", of.id, l.full)
		p.mu.Unlock()
	case what < 91 && l != nil:
		p.mu.Lock()
		of.list, of.withdrawn, l.waits, l.left = nil, true, false, 0
		p.says("%s is taken back", l)
		p.mu.Unlock()
	case what < 93 && !removing:
		p.removes(of)
	case what < 95:
		p.begins(p.CloseIdle)
	}
}

func (p *play) guestsNow() []*guest {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.guests)
}

func (p *play) others() (n int) {
	for _, g := range p.guestsNow() {
		if g.work {
			n++
		}
	}
	return n
}

// comes is a visitor, or other work behind, who stays until they are let go.
func (p *play) comes(of *seen, work bool) {
	g := &guest{what: "a visitor", of: of, work: work, asked: time.Now(), goes: make(chan struct{})}
	use := p.Use
	if work {
		g.what, use = "other work", p.UseBehind
	}
	var ctx context.Context
	ctx, g.giveUp = context.WithCancel(context.Background())
	p.mu.Lock()
	p.guests = append(p.guests, g)
	g.removals = of.removals
	if !work {
		of.mayBeUsual = true
	}
	p.says("%s comes", g)
	p.mu.Unlock()
	p.begins(func() {
		err := use(ctx, of.id, func(*orgs.Org) error {
			p.mu.Lock()
			g.in = true
			if work {
				of.inside++
			}
			p.mu.Unlock()
			<-g.goes
			p.mu.Lock()
			if work {
				p.out(of)
			}
			p.mu.Unlock()
			return nil
		})
		p.mu.Lock()
		defer p.mu.Unlock()
		g.over = true
		p.guests = slices.DeleteFunc(p.guests, func(one *guest) bool { return one == g })
		if err != nil {
			p.says("%s is told: %v", g, err)
			// As many visitors as there are places may be there already.
			if g.gaveUp.IsZero() && (work || !errors.Is(err, orgs.ErrBusy)) {
				p.sentAway(g, of, g.removals)
			}
		}
	})
}

// sentAway is that somebody is told no who has not given up: only a removal or a stop is a reason.
// mu is held.
func (p *play) sentAway(who fmt.Stringer, of *seen, removals int) {
	if !p.stopped && !of.removing && of.removals == removals {
		p.fails("%s is sent away, and has not given up", who)
	}
}

// out is that one of the work behind leaves an organization. mu is held.
func (p *play) out(of *seen) {
	of.inside--
	of.usedAt = time.Now()
	if of.mayHold {
		p.lastHeld = of.usedAt
	}
}

// leaves is that one of them goes, or gives up where it is not in yet.
func (p *play) leaves(which int, all bool) {
	p.mu.Lock()
	var may []*guest
	for _, g := range p.guests {
		// Those of v go seldom.
		if !g.left && (all || g.of.id[0] != 'v' || which%8 == 0) && (!all || !g.in) {
			may = append(may, g)
		}
	}
	if len(may) == 0 {
		p.mu.Unlock()
		return
	}
	g := may[which%len(may)]
	p.lets(g)
	p.mu.Unlock()
	g.giveUp()
}

// lets has one go. mu is held.
func (p *play) lets(g *guest) {
	if g.left {
		return
	}
	g.left = true
	if !g.in {
		g.gaveUp = time.Now()
	}
	p.says("%s goes, and was in it: %v", g, g.in)
	close(g.goes)
}

func (p *play) removes(of *seen) {
	p.mu.Lock()
	of.removing = true
	of.removals++
	if of.list != nil {
		of.list.waits = false
	}
	if of.run != nil {
		of.run.waits = false
	}
	of.list = nil
	p.says("%s is removed", of.id)
	p.mu.Unlock()
	p.begins(func() {
		err := p.Remove(of.id)
		if err == nil {
			err = p.Make(of.id)
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		of.removing = false
		p.says("%s was removed, and made again: %v", of.id, err)
		if err != nil {
			p.fails("a removal is told: %v", err)
		}
	})
}

// wants is that somebody waits for a turn from now on. mu is held.
func (p *play) wants(w *waiter) {
	if !w.waits && !w.of.removing {
		w.waits, w.since, w.turns = true, time.Now(), map[string]*turns{}
	}
}

// has is that somebody has a turn: in the place that is had in turns, in a usual one, or in one
// of both. mu is held.
func (p *play) has(w *waiter) {
	of := w.of
	w.waits, w.now = false, true
	sure := !of.mayBeUsual
	switch {
	case of.usual:
		p.says("%s has a turn, in a usual place", w)
		return
	case sure:
		p.says("%s has a turn, in the place", w)
	default:
		p.says("%s has a turn, in the place or a usual one", w)
	}
	of.mayHold, p.lastHeld = true, time.Now()
	if !sure {
		return
	}
	p.oneHasIt()
	if of.counted == of.openings { // who is there when it has the place has part in it
		return
	}
	of.counted = of.openings
	for _, one := range p.at {
		for _, other := range one.waiters() {
			if one != of && other.waits {
				had := other.turns[of.id]
				if had == nil {
					had = &turns{kinds: map[string]bool{}}
					other.turns[of.id] = had
				}
				had.n++
				for _, mine := range of.waiters() {
					had.kinds[mine.kind] = true
				}
			}
		}
	}
}

// nobodyWaits is that a list has one more piece in the place that it has already. Whoever waits for
// that place then waits for the whole list. One that a visitor may have in a usual place needs no turn,
// and one that asked only now may not stand in the line yet. mu is held.
func (p *play) nobodyWaits(l *list) {
	for _, one := range p.at {
		for _, other := range one.waiters() {
			gaveUp := one.run != nil && other == &one.run.waiter && !one.run.gaveUp.IsZero()
			if one != l.of && other.waits && !gaveUp && !one.mayBeUsual && time.Since(other.since) > atOnce {
				p.fails("%s goes on in the place, and %s waits for it since %v", l, other, other.since.Sub(p.began))
			}
		}
	}
}

func (s *seen) waiters() (all []*waiter) {
	if s.list != nil {
		all = append(all, &s.list.waiter)
	}
	if s.run != nil {
		all = append(all, &s.run.waiter)
	}
	return all
}

// oneHasIt is that one organization at most has the place. mu is held.
func (p *play) oneHasIt() {
	var have []string
	for id, one := range p.at {
		if !one.mayBeUsual && slices.ContainsFunc(one.waiters(), func(w *waiter) bool { return w.now }) {
			have = append(have, id)
		}
	}
	if len(have) > 1 {
		slices.Sort(have)
		p.fails("%v have the one place at once", have)
	}
}

// runs is a run of some messages, each in a turn of its own, as the service does them.
func (p *play) runs(of *seen, messages int, piece time.Duration) {
	ctx, giveUp := context.WithCancel(context.Background())
	r := &run{waiter: waiter{kind: aRun, of: of}, piece: piece, giveUp: giveUp}
	p.mu.Lock()
	of.run = r
	p.says("%s begins: %d messages of %v", r, messages, piece)
	p.mu.Unlock()
	p.begins(func() {
		defer giveUp()
		for range messages {
			p.asks(&r.waiter)
			did := false
			err := p.UseToStay(ctx, of.id, func(o *orgs.Org) error {
				p.mu.Lock()
				of.inside++
				p.mu.Unlock()
				if did = o.WaitToStay(ctx); did {
					p.mu.Lock()
					p.has(&r.waiter)
					p.mu.Unlock()
					time.Sleep(piece)
				}
				p.mu.Lock()
				defer p.mu.Unlock()
				r.now = false
				p.out(of)
				return nil
			})
			p.mu.Lock()
			of.tries--
			r.waits = false
			if err != nil || !did {
				p.says("%s ends: %v", r, err)
				if r.gaveUp.IsZero() {
					p.sentAway(r, of, r.removals)
				}
			}
			p.mu.Unlock()
			if err != nil || !did {
				break
			}
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		if of.run == r {
			of.run = nil
		}
	})
}

// asks is that one of them asks to stay.
func (p *play) asks(w *waiter) {
	p.mu.Lock()
	defer p.mu.Unlock()
	w.of.tries++
	w.removals = w.of.removals
	if w.of.opening {
		w.of.mayHold = true
	}
	if w.kind == aRun {
		p.wants(w)
	}
}

// round comes to the lists that are due, or to those alone that were turned away.
func (p *play) round(all bool) {
	for id, of := range p.at {
		p.mu.Lock()
		l := of.list
		gone := of.withdrawn
		of.withdrawn = false
		come := l != nil && (all || l.aside)
		p.mu.Unlock()
		if gone {
			p.leavesLine(id)
		}
		if come {
			p.begins(func() { p.tries(of) })
		}
	}
}

// leavesLine is what the service does for a list that has nothing to send, whether it waits or not.
func (p *play) leavesLine(id string) {
	p.mu.Lock()
	p.says("the list of %s leaves the line", id)
	p.mu.Unlock()
	p.LeaveLine(id)
}

// tries comes to one list: it has a look where there is a place, and is turned away where not.
func (p *play) tries(of *seen) {
	for {
		p.mu.Lock()
		l := of.list
		full := l != nil && l.full
		if full {
			l.waits, l.aside = false, false
		}
		if l == nil || full || l.taken || of.removing || p.stopped {
			p.mu.Unlock()
			if full {
				p.leavesLine(of.id) // it will not ask for the place
			}
			return
		}
		l.taken, l.aside = true, false
		p.mu.Unlock()
		p.asks(&l.waiter)
		freed := p.freed.Load()
		err := p.TryToStay(context.Background(), of.id, func(o *orgs.Org) error {
			p.mu.Lock()
			of.inside++
			p.mu.Unlock()
			looked := make(chan struct{})
			o.WhenUsual(func() { o.Work.Go("email", func() { p.guarded(func() { p.sends(o, l, nil) }) }) })
			o.Work.Go("email", func() { p.guarded(func() { p.sends(o, l, looked) }) })
			select {
			case <-looked:
			case <-o.Work.Stopping():
			}
			p.mu.Lock()
			p.out(of)
			p.mu.Unlock()
			return nil
		})
		p.mu.Lock()
		of.tries--
		if err != nil {
			l.taken = false
			if !errors.Is(err, orgs.ErrNoPlace) {
				p.says("%s is told: %v", l, err)
				p.sentAway(l, of, l.removals)
			}
		}
		if errors.Is(err, orgs.ErrNoPlace) && of.list == l {
			l.aside = true
			if !l.full {
				p.wants(&l.waiter)
			}
		}
		again := l.aside && !l.taken
		p.mu.Unlock()
		// What was said in the meantime was not for it.
		if !again || p.freed.Load() == freed {
			return
		}
	}
}

// sends is the sender of a list: before each email it asks whether it may have one more piece.
func (p *play) sends(o *orgs.Org, l *list, looked chan struct{}) {
	saw := func() {
		if looked != nil {
			close(looked)
			looked = nil
		}
	}
	defer saw()
	of := l.of
	p.mu.Lock()
	if l.sender || of.list != l {
		l.taken = l.sender
		p.mu.Unlock()
		return
	}
	l.sender, l.taken = true, true
	of.inside++
	p.mu.Unlock()
	aside, done, had := false, false, false
	defer func() {
		p.mu.Lock()
		l.sender, l.taken, l.now = false, false, false
		p.out(of)
		if done && of.list == l && l.left == 0 {
			of.list = nil
		}
		if aside && of.list == l {
			l.aside = true
			if !l.full {
				p.wants(&l.waiter)
			}
		}
		if had || aside {
			p.says("%s ends: aside %v, done %v, %d left", l, aside, done, l.left)
		}
		p.mu.Unlock()
		if done {
			p.leavesLine(of.id)
			o.Leave()
		}
	}()
	for !o.Work.Stopped() {
		one := false
		if aside = !o.Stays(); !aside {
			one, aside = o.Piece()
		}
		if aside {
			return
		}
		p.mu.Lock()
		if of.usual = !one; of.usual {
			of.mayBeUsual = true
		} else { // with a visitor in it, it is a usual one once the work has left
			of.mayBeUsual = slices.ContainsFunc(p.guests, func(g *guest) bool { return g.of == of && !g.work && !g.over })
		}
		p.has(&l.waiter)
		if one {
			if l.sentIn == of.openings {
				p.nobodyWaits(l)
			}
			l.sentIn = of.openings
		}
		had = true
		done = l.left == 0 || l.full
		p.mu.Unlock()
		if done {
			return
		}
		saw()
		select {
		case <-time.After(l.piece):
		case <-o.Work.Stopping():
			return
		}
		p.mu.Lock()
		l.left = max(0, l.left-1)
		p.mu.Unlock()
	}
}

// passes lets time go by, and looks at each moment of it.
func (p *play) passes(d time.Duration) {
	const look = 500 * time.Millisecond
	for ; d > 0 && !p.wrong(); d -= look {
		support.Passes(min(d, look))
		p.looks.Add(1)
		p.Count() // where they are locked it never returns
		p.holds()
	}
}

// holds is what has to hold at any moment.
func (p *play) holds() {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	for _, one := range p.at {
		if one.opening || one.inside > 0 {
			one.usedAt = now
		}
		// It is closed right after that, unless somebody comes first.
		one.mayHold = one.mayHold && now.Sub(one.usedAt) < atOnce/5
		if one.mayHold {
			p.lastHeld = later(p.lastHeld, one.usedAt)
		}
	}
	p.oneHasIt()
	for _, one := range p.at {
		for _, w := range one.waiters() {
			if !w.waits {
				continue
			}
			for other, had := range w.turns {
				// Where it is being opened it has a place already, which may be a usual one.
				if had.n > max(1, len(had.kinds)) && !(one.opening && one.mayBeUsual && one.tries > 0) {
					p.fails("%s waits since %v, and %s had %d turns since then", w, w.since.Sub(p.began), other, had.n)
				}
			}
			if from := later(w.since, p.lastHeld); now.Sub(from) > atOnce {
				p.fails("%s waits since %v, and the place is empty since %v", w, w.since.Sub(p.began), from.Sub(p.began))
			}
		}
		if r := one.run; r != nil && r.waits && !r.gaveUp.IsZero() && now.Sub(r.gaveUp) > atOnce {
			p.fails("%s gave up at %v, and still waits", r, r.gaveUp.Sub(p.began))
		}
	}
	for _, g := range p.guests {
		switch {
		case g.in:
		case !g.gaveUp.IsZero() && now.Sub(g.gaveUp) > atOnce:
			p.fails("%s gave up at %v, and still waits", g, g.gaveUp.Sub(p.began))
		case now.Sub(g.asked) > patient:
			p.fails("%s waits since %v", g, g.asked.Sub(p.began))
		}
	}
}

func later(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// calmsDown is that nothing new comes, and every month has room: each list and run comes to its end.
func (p *play) calmsDown() {
	if p.wrong() {
		return
	}
	p.mu.Lock()
	p.says("nothing new comes from now on")
	end := time.Now().Add(5 * time.Minute)
	for _, g := range p.guests {
		if g.of.id[0] != 'v' {
			p.lets(g)
			go g.giveUp()
		}
	}
	for _, one := range p.at {
		if one.list != nil {
			one.list.full = false
			end = end.Add(time.Duration(one.list.left+1) * (one.list.piece + time.Second))
		}
		if one.run != nil {
			end = end.Add(6 * (one.run.piece + time.Second))
		}
	}
	p.mu.Unlock()
	for !p.wrong() {
		p.passes(time.Second)
		p.mu.Lock()
		var left []string
		for _, one := range p.at {
			for _, w := range one.waiters() {
				left = append(left, w.String())
			}
		}
		if slices.Sort(left); len(left) > 0 && time.Now().After(end) {
			p.fails("nothing new came, and never at an end are %v", left)
		}
		p.mu.Unlock()
		if len(left) == 0 {
			return
		}
	}
}

// stops is the stop of the service: whoever waits is told, and nothing goes on after it.
func (p *play) stops() {
	p.mu.Lock()
	p.stopped = true
	p.says("the service stops")
	runs := []*run{}
	for _, one := range p.at {
		if one.run != nil {
			runs = append(runs, one.run)
		}
	}
	wrong := p.fault != ""
	p.mu.Unlock()
	p.work.Stop()
	for _, g := range p.guestsNow() {
		p.mu.Lock()
		p.lets(g)
		p.mu.Unlock()
		if wrong {
			g.giveUp()
		}
	}
	if wrong { // only so that it ends
		for _, r := range runs {
			r.giveUp()
		}
	}
	if err := p.Close(); err != nil {
		p.mu.Lock()
		p.fails("the stop is told: %v", err)
		p.mu.Unlock()
	}
	support.Passes(aRound + 15*time.Second) // a piece and a round that had begun end
	open, _ := p.Count()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.live > 0 || open > 0 {
		p.fails("a minute after a stop %d still go on, and %d are open", p.live, open)
	}
	for _, g := range p.guests {
		g.giveUp()
	}
	for _, r := range runs {
		r.giveUp()
	}
}
