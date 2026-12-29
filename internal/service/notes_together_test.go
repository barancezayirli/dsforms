package service_test

import (
	"cmp"
	"context"
	"database/sql/driver"
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"modernc.org/sqlite"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/safe"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Every message makes notes in the main database (steps_due, and mail_due for a waitlist). Those that
// come while another write has the turn are written together, and each still hears of its own alone
// (T32 of phase 4). What is asked here is asked of the package's own functions.

// brokeWith is what a note that breaks says, which can be what somebody typed.
const brokeWith = "zz a note that breaks"

func init() {
	sqlite.MustRegisterScalarFunction("zz_breaks", 0, func(*sqlite.FunctionContext, []driver.Value) (driver.Value, error) {
		panic(brokeWith)
	})
}

// caller is somebody who asked for something and waits for the answer.
type caller struct {
	goroutine string
	over      chan struct{}
	err       error // once it is over; a panic is one too
}

func calls(do func() error) *caller {
	c := &caller{over: make(chan struct{})}
	is := make(chan string, 1)
	go func() {
		defer close(c.over)
		is <- slices.Collect(maps.Keys(goroutines(false)))[0]
		c.err = safe.Error(do)
	}()
	c.goroutine = <-is
	return c
}

func (c *caller) answer(t testing.TB) error {
	t.Helper()
	support.Within(t, support.Hangs, c.over, "an answer")
	return c.err
}

var goroutineLine = regexp.MustCompile(`(?m)^goroutine (\d+) [^\[\n]*\[([^\],]+)`)

// goroutines is what each goroutine does, by its number: that of the caller alone, or all of them.
func goroutines(all bool) map[string]string {
	stacks := stacksOf(all)
	out := map[string]string{}
	for _, one := range goroutineLine.FindAllStringSubmatch(stacks, -1) {
		out[one[1]] = one[2]
	}
	return out
}

func stacksOf(all bool) string {
	for size := 1 << 16; ; size *= 2 {
		buf := make([]byte, size)
		if n := runtime.Stack(buf, all); n < size {
			return string(buf[:n])
		}
	}
}

// waitFor is how many of the callers wait to be woken by somebody else. One that has its answer is
// awake or gone, and one that is on its way to where it waits is awake or waits for a lock.
func waitFor(callers []*caller) (n int) {
	does := goroutines(true)
	for _, c := range callers {
		switch does[c.goroutine] {
		case "select", "chan receive", "sync.Cond.Wait", "sync.WaitGroup.Wait", "semacquire":
			n++
		}
	}
	return n
}

// allWait returns once each of the callers waits.
func allWait(t testing.TB, callers []*caller) {
	t.Helper()
	support.Comes(t, fmt.Sprintf("all %d to wait", len(callers)), func() (any, bool) {
		n := waitFor(callers)
		return n, n == len(callers)
	})
}

// counted opens the main database anew, so that each write from now on is counted.
func (w *world) counted() *dbfail.Commits {
	w.t.Helper()
	c := dbfail.CommitsOf(w.t, mainFile(w.dir))
	w.Main = w.opened()
	w.Work = new(underway.Work)
	return c
}

// behind has the callers come one after another while a write of something else has the turn, each once
// the one before it waits. They have all come when it returns.
func (w *world) behind(c *dbfail.Commits, asks ...func() error) (callers []*caller, letGo func()) {
	w.t.Helper()
	letGo = c.HoldWith(func() { calls(func() error { return w.RoundDone(noon) }) })
	for _, ask := range asks {
		callers = append(callers, calls(ask))
		allWait(w.t, callers)
	}
	return callers, letGo
}

// ofMany is several organizations of one owner.
func ofMany(t testing.TB, n int) (w *world, ids []string) {
	t.Helper()
	w = newWorld(t)
	ada := w.account("ada")
	for i := range n {
		ids = append(ids, w.organization(fmt.Sprint("Of ada ", i), ada))
		w.must(w.PutOnPlan(ids[i], big)) // one account has one free organization at most
	}
	return w, ids
}

func (w *world) leaves(id string) {
	w.t.Helper()
	_, err := w.DB().Exec("UPDATE organizations SET leaving_at = made_at WHERE id = ?", id)
	w.must(err)
}

// refusesNotesOf has SQLite refuse each note of one organization, and of no other, until the database is
// opened anew, which takes away what isn't of its schema.
func (w *world) refusesNotesOf(id, with string) {
	w.t.Helper()
	for _, table := range []string{"steps_due", "mail_due"} {
		_, err := w.DB().Exec("CREATE TRIGGER zz_" + table + " BEFORE INSERT ON " + table + " WHEN NEW.organization_id = '" + id + "' BEGIN SELECT " + with + "; END")
		w.must(err)
	}
}

const noRoom = "RAISE(ABORT, 'no room')"

// noteAt is when the note of an organization is due, by one who reads it.
func (w *world) noteAt(read func(string) (service.DueNote, bool, error), id string) string {
	w.t.Helper()
	d, found, err := read(id)
	if err != nil {
		return err.Error()
	}
	if !found {
		return "none"
	}
	return d.Due.Format(time.RFC3339)
}

func moment(at time.Time) string { return at.Format(time.RFC3339) }

// firstOf is what is said of the one organization, of a map by organization.
func firstOf(failed map[string]error) error {
	for _, err := range failed {
		return err
	}
	return nil
}

// TestNotesThatComeTogetherAreOneWrite: a hundred notes that wait for the turn cost one write, whatever
// they say, and so do a hundred that come while a note is being written.
func TestNotesThatComeTogetherAreOneWrite(t *testing.T) { // T32, ACT-AC14, ORG-AC27
	t.Parallel()
	const many = 100
	for what, ask := range map[string]func(w *world, id string, steps, mail service.DueNote, n int) error{
		"steps that are due": func(w *world, id string, _, _ service.DueNote, _ int) error { return w.StepsDue(id, noon) },
		"steps, in every way": func(w *world, id string, steps, _ service.DueNote, n int) error {
			switch n % 4 {
			case 0:
				return w.StepsDue(id, noon)
			case 1:
				return firstOf(w.StepsDueOfMany([]string{id}, noon))
			case 2:
				return w.StepsNext(steps, noon.Add(time.Hour))
			}
			return w.StepsNext(steps, time.Time{})
		},
		"emails, in every way": func(w *world, id string, _, mail service.DueNote, n int) error {
			if n%2 == 0 {
				return w.MailDue(id, noon)
			}
			return w.MailSent(mail)
		},
	} {
		for _, behind := range []string{"another write", "a note"} {
			t.Run(what+", behind "+behind, func(t *testing.T) {
				t.Parallel()
				w, ids := ofMany(t, 10)
				steps, mail := make([]service.DueNote, len(ids)), make([]service.DueNote, len(ids))
				for i, id := range ids {
					w.must(w.StepsDue(id, noon))
					w.must(w.MailDue(id, noon))
					var err error
					steps[i], _, err = w.StepsNote(id)
					w.must(err)
					mail[i], _, err = w.MailNote(id)
					w.must(err)
				}
				c := w.counted()
				first := func() error { return w.RoundDone(noon) }
				if behind == "a note" {
					first = func() error { return ask(w, ids[0], steps[0], mail[0], 0) }
				}
				var callers []*caller
				writes := c.During(func() {
					var holds *caller
					letGo := c.HoldWith(func() { holds = calls(first) })
					for n := range many {
						i := n % len(ids)
						callers = append(callers, calls(func() error { return ask(w, ids[i], steps[i], mail[i], n) }))
					}
					allWait(t, callers)
					letGo()
					for _, one := range append(callers, holds) {
						is(t, "T32 a note", one.answer(t), nil)
					}
				})
				if writes != 2 {
					t.Errorf("T32 %d notes that waited behind %s cost %d writes, want one", many, behind, writes-1)
				}
			})
		}
	}
}

// TestEachHearsOfItsOwnNoteAlone: one organization that is gone, is being deleted or can't be noted
// keeps no other out, wherever it stands among them.
func TestEachHearsOfItsOwnNoteAlone(t *testing.T) { // T32, ACT-AC14, ORG-AC27
	t.Parallel()
	for from := range 5 { // who is first, and does what the others wait for, where one of them does
		t.Run(fmt.Sprint(from), func(t *testing.T) {
			t.Parallel()
			w, ids := ofMany(t, 4)
			fine, alsoFine, leaving, refused := ids[0], ids[1], ids[2], ids[3]
			w.leaves(leaving)
			c := w.counted()
			w.refusesNotesOf(refused, noRoom)
			who := []string{fine, "nobody", leaving, refused, alsoFine}
			who = append(who[from:], who[:from]...)
			right := func(what, id string, err error) {
				t.Helper()
				switch id {
				case fine, alsoFine:
					is(t, "T32 "+what+" of one that is there", err, nil)
				case refused:
					if err == nil || !strings.Contains(err.Error(), "no room") {
						t.Errorf("T32 %s of one that can't be noted: %v, want the reason", what, err)
					}
				default:
					is(t, "T32 "+what+" of one that is gone or leaves", err, service.ErrNotFound)
				}
			}
			var asks []func() error
			var checks []func(error)
			for _, id := range who {
				asks = append(asks, func() error { return w.StepsDue(id, noon) }, func() error { return w.MailDue(id, noon) })
				checks = append(checks, func(err error) { right("a step", id, err) }, func(err error) { right("an email", id, err) })
			}
			var failed map[string]error
			asks = append(asks, func() error { failed = w.StepsDueOfMany(who, noon); return nil })
			checks = append(checks, func(error) {
				for _, id := range who {
					right("one of many", id, failed[id])
				}
				same(t, "T32 of many are named", len(failed), 3)
			})
			callers, letGo := w.behind(c, asks...)
			letGo()
			for i, one := range callers {
				checks[i](one.answer(t))
			}
			for _, id := range ids {
				want := moment(noon)
				if id == leaving || id == refused {
					want = "none"
				}
				same(t, "T32 the note of steps is due", w.noteAt(w.StepsNote, id), want)
				same(t, "T32 the note of an email is due", w.noteAt(w.MailNote, id), want)
			}
		})
	}
}

// TestNobodyHearsOfANoteBeforeItIsKept: whoever is told lets the message in, and a program that dies
// right then has to find the note.
func TestNobodyHearsOfANoteBeforeItIsKept(t *testing.T) { // T32, ACT-AC14
	t.Parallel()
	w, ids := ofMany(t, 6)
	c := w.counted()
	var asks []func() error
	for _, id := range append(ids, "nobody") {
		asks = append(asks, func() error { return w.StepsDue(id, noon) })
	}
	callers, goOn := w.behind(c, asks...)
	letGo := c.HoldWith(goOn) // the write of the notes, all of it done but the last
	if n := waitFor(callers); n != len(callers) {
		t.Errorf("T32 before the notes are kept %d of %d who asked for one have heard of it", len(callers)-n, len(callers))
	}
	letGo()
	for i, one := range callers {
		want := error(nil)
		if i == len(ids) {
			want = service.ErrNotFound
		}
		is(t, "T32 a note", one.answer(t), want)
	}
	same(t, "T32 noted are", w.notedAre(ids), ids)
}

// TestAWriteOfNotesThatFailsIsTriedOnceMore, and one that fails again is told to each who was in it.
func TestAWriteOfNotesThatFailsIsTriedOnceMore(t *testing.T) { // T32, ACT-AC14, E15
	t.Parallel()
	for fails, holds := range map[int]bool{1: true, 2: false} {
		t.Run(fmt.Sprint(fails), func(t *testing.T) {
			t.Parallel()
			w, ids := ofMany(t, 6)
			w.must(w.StepsDue(ids[0], noon))
			w.must(w.MailDue(ids[0], noon))
			steps, _, err := w.StepsNote(ids[0])
			w.must(err)
			mail, _, err := w.MailNote(ids[0])
			w.must(err)
			c := w.counted()
			asks := []func() error{
				func() error { return w.StepsNext(steps, time.Time{}) },
				func() error { return w.MailSent(mail) },
				func() error { return w.MailDue(ids[1], noon) },
				func() error { return firstOf(w.StepsDueOfMany(ids[1:2], noon)) },
			}
			for _, id := range ids[2:] {
				asks = append(asks, func() error { return w.StepsDue(id, noon) })
			}
			writes := c.During(func() {
				callers, letGo := w.behind(c, asks...)
				left := fails
				c.Refuse(func() bool { left--; return left >= 0 })
				letGo()
				for n, one := range callers {
					if err := one.answer(t); (err == nil) != holds {
						t.Errorf("T32 where the write fails %d times, the one who came as number %d hears %v", fails, n+1, err)
					}
				}
			})
			same(t, "T32 the writes, with the one that held them up, are", writes, 3)
			noted, first := ids[1:], "none"
			if !holds {
				noted, first = ids[:1], moment(noon)
			}
			same(t, "T32 noted are", w.notedAre(ids), noted)
			same(t, "T32 the note of an email that was sent is due", w.noteAt(w.MailNote, ids[0]), first)
			c.Refuse(nil)
			is(t, "T32 the next note", w.StepsDue(ids[0], noon), nil)
		})
	}
}

// TestNotesOfOneOrganizationKeepTheirOrder: what comes later finds what came before it.
func TestNotesOfOneOrganizationKeepTheirOrder(t *testing.T) { // T32, ACT-AC14
	t.Parallel()
	later := noon.Add(time.Hour)
	type does func(w *world, id string, was service.DueNote) error
	kinds := map[string]struct {
		note, many, take does
		read             func(*world) func(string) (service.DueNote, bool, error)
	}{
		"steps": {
			func(w *world, id string, _ service.DueNote) error { return w.StepsDue(id, later) },
			func(w *world, id string, _ service.DueNote) error {
				return firstOf(w.StepsDueOfMany([]string{id}, later))
			},
			func(w *world, _ string, was service.DueNote) error { return w.StepsNext(was, time.Time{}) },
			func(w *world) func(string) (service.DueNote, bool, error) { return w.StepsNote },
		},
		"emails": {
			func(w *world, id string, _ service.DueNote) error { return w.MailDue(id, later) },
			func(w *world, id string, _ service.DueNote) error { return w.MailDue(id, later) },
			func(w *world, _ string, was service.DueNote) error { return w.MailSent(was) },
			func(w *world) func(string) (service.DueNote, bool, error) { return w.MailNote },
		},
	}
	for kind, k := range kinds {
		for _, one := range []struct {
			what string
			in   []does
			want string
		}{
			// The note that was there is due at noon, and what is noted anew keeps the earlier moment.
			{"a note, then the old one is taken away", []does{k.note, k.take}, moment(noon)},
			{"the old one is taken away, then a note", []does{k.take, k.note}, moment(later)},
			{"a note, the old one is taken away, then a note", []does{k.note, k.take, k.note}, moment(noon)},
			{"taken away, a note, and taken away once more", []does{k.take, k.note, k.take}, moment(later)},
			{"taken away, then a note of many", []does{k.take, k.many}, moment(later)},
			{"taken away twice", []does{k.take, k.take}, "none"},
		} {
			t.Run(kind+", "+one.what, func(t *testing.T) {
				t.Parallel()
				w, ids := ofMany(t, 1)
				id, read := ids[0], k.read(w)
				w.must(w.StepsDue(id, noon))
				w.must(w.MailDue(id, noon))
				was, _, err := read(id)
				w.must(err)
				c := w.counted()
				var asks []func() error
				for _, do := range one.in {
					asks = append(asks, func() error { return do(w, id, was) })
				}
				callers, letGo := w.behind(c, asks...)
				letGo()
				for _, one := range callers {
					is(t, "T32 a note", one.answer(t), nil)
				}
				same(t, "T32 the note is due", w.noteAt(k.read(w), id), one.want)
			})
		}
	}
}

// TestANoteThatIsAloneIsWrittenAtOnce: it waits for no company, by a clock that only a timer moves.
func TestANoteThatIsAloneIsWrittenAtOnce(t *testing.T) { // T32, ACT-AC14
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		w, ids := ofMany(t, 1)
		w.must(w.StepsDue(ids[0], noon))
		steps, _, err := w.StepsNote(ids[0])
		w.must(err)
		c := w.counted()
		for what, ask := range map[string]func() error{
			"a step":                 func() error { return w.StepsDue(ids[0], noon) },
			"one of many":            func() error { return firstOf(w.StepsDueOfMany(ids, noon)) },
			"the next step":          func() error { return w.StepsNext(steps, noon) },
			"an email":               func() error { return w.MailDue(ids[0], noon) },
			"an email that was sent": func() error { return w.MailSent(steps) },
		} {
			for range 3 { // whatever the one before it left
				from := time.Now()
				writes := c.During(func() { is(t, "T32 "+what, ask(), nil) })
				if took := time.Since(from); took != 0 || writes != 1 {
					t.Errorf("T32 %s, with nobody beside it, takes %v and %d writes; want no wait and one", what, took, writes)
				}
			}
		}
	})
}

// allGone fails where something of the main database goes on after it was closed.
func allGone(t testing.TB) {
	t.Helper()
	support.Comes(t, "nothing of the main database to go on", func() (any, bool) {
		for one := range strings.SplitSeq(stacksOf(true), "\n\n") {
			if strings.Contains(one, "/internal/service.") && !strings.Contains(one, "allGone") {
				return one, false
			}
		}
		return "", true
	})
}

// waysToEnd is what can come over notes that wait. Each lets them go on, or not.
var waysToEnd = map[string]struct {
	limit  int // of a turn, in milliseconds; 0 is as it is
	comes  func(w *world, letGo func())
	noted  bool // each is written all the same
	closed bool
}{
	"a stop": {comes: func(w *world, letGo func()) { w.Work.Stop(); letGo() }, noted: true},
	"the database is closed": {closed: true, comes: func(w *world, letGo func()) {
		if err := w.Close(); err != nil {
			w.t.Error(err)
		}
		letGo()
	}},
	"no turn within the limit": {limit: 300, comes: func(*world, func()) {}},
}

// TestNobodyWaitsForeverForANote: each who asked is answered, a stop finds nothing under way, and
// nothing goes on in a database that is closed.
func TestNobodyWaitsForeverForANote(t *testing.T) { // T32, ACT-AC14, E11
	t.Parallel()
	for what, way := range waysToEnd {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			if !ownprocess.Is(t) { // it looks at all that goes on
				return
			}
			w, ids := ofMany(t, 5)
			other := w.opened()
			if way.limit != 0 {
				dbfail.WatchFile(t, mainFile(w.dir)).Wait(way.limit)
			}
			c := w.counted()
			letGo := c.HoldWith(func() { calls(func() error { return w.RoundDone(noon) }) })
			var callers []*caller
			for _, id := range ids {
				callers = append(callers, calls(func() error { return w.StepsDue(id, noon) }), calls(func() error { return w.MailDue(id, noon) }))
			}
			if way.limit == 0 { // or the first may have given up before the last has come
				allWait(t, callers)
			}
			way.comes(w, letGo)
			for i, one := range callers {
				if err := one.answer(t); (err == nil) != way.noted {
					t.Errorf("T32 with %s, the one who came as number %d hears %v", what, i+1, err)
				}
			}
			letGo()
			ctx, over := context.WithTimeout(t.Context(), support.Hangs)
			defer over()
			if left := w.Work.Wait(ctx); len(left) != 0 {
				t.Errorf("T32 with %s, a stop finds %v under way", what, left)
			}
			noted := &world{Main: other, t: t}
			want := []string(nil)
			if way.noted {
				want = ids
			}
			same(t, "T32 with "+what+", noted are", noted.notedAre(ids), want)
			err := calls(func() error { return w.StepsDue(ids[0], noon) }).answer(t)
			if (err != nil) != way.closed {
				t.Errorf("T32 after %s, the next note answers %v", what, err)
			}
			w.must(cmp.Or(w.Close(), other.Close()))
			allGone(t)
		})
	}
}

// brokeByType is the line of the log for something that broke with a string.
var brokeByType = regexp.MustCompile(`(?m)panic in .+: string$`)

// TestANoteThatBreaksKeepsNobodyWaiting: whoever stands beside it is told what became of theirs, and the
// next is written. The log says that it broke, by the type of what it said; its words are nowhere.
func TestANoteThatBreaksKeepsNobodyWaiting(t *testing.T) { // T32, ACT-AC14, E11
	t.Parallel()
	for _, at := range []int{0, 2, 4} {
		t.Run(fmt.Sprint(at), func(t *testing.T) {
			t.Parallel()
			if !ownprocess.Is(t) { // a panic that nobody catches ends the process, and it reads the log
				return
			}
			log := ownprocess.LogOf(t)
			for i, err := range oneOfFive(t, at, "zz_breaks()") {
				if strings.Contains(fmt.Sprint(err), brokeWith) {
					t.Errorf("T32 the one who came as number %d hears the words of the note that broke: %v", i+1, err)
				}
			}
			if said := log.String(); strings.Contains(said, brokeWith) || !brokeByType.MatchString(said) {
				t.Errorf("T32 of a note that broke the log says this; want that it did, with its type and none of its words:\n%s", said)
			}
		})
	}
}

// TestANoteThatUndoesTheWholeWriteLeavesWhatWasTold: SQLite answers some failures, such as a full disk, by
// undoing all that was written before, and is in no transaction after it.
func TestANoteThatUndoesTheWholeWriteLeavesWhatWasTold(t *testing.T) { // T32, ACT-AC14, E15
	t.Parallel()
	for _, at := range []int{0, 2, 4} {
		t.Run(fmt.Sprint(at), func(t *testing.T) {
			t.Parallel()
			oneOfFive(t, at, "RAISE(ROLLBACK, 'no room')")
		})
	}
}

// oneOfFive has five notes come together, of which SQLite answers the one at a place so. Kept are exactly
// those of whom it was told, and the next notes of the others are written. heard is what each of the five
// was answered.
func oneOfFive(t *testing.T, at int, with string) (heard []error) {
	t.Helper()
	w, ids := ofMany(t, 5)
	c := w.counted()
	w.refusesNotesOf(ids[at], with)
	var asks []func() error
	for _, id := range ids {
		asks = append(asks, func() error { return w.StepsDue(id, noon) })
	}
	callers, letGo := w.behind(c, asks...)
	letGo()
	var told []string
	for i, one := range callers {
		heard = append(heard, one.answer(t))
		if heard[i] == nil {
			told = append(told, ids[i])
		}
	}
	if slices.Contains(told, ids[at]) {
		t.Error("T32 the one whose note can't be made is told that it is there")
	}
	same(t, "T32 noted are those who were told so,", w.notedAre(ids), told)
	for i, id := range ids {
		if i != at {
			is(t, "T32 the next note", calls(func() error { return w.StepsDue(id, noon) }).answer(t), nil)
		}
	}
	same(t, "T32 after the next notes, noted are", w.notedAre(ids), slices.Delete(slices.Clone(ids), at, at+1))
	ctx, over := context.WithTimeout(t.Context(), support.Hangs)
	defer over()
	if left := w.Work.Wait(ctx); len(left) != 0 {
		t.Errorf("T32 a stop finds %v under way", left)
	}
	return heard
}

// TestANoteThatComesDuringTheSecondTryIsNotRefusedWithIt: it waited for no turn yet, so it is left to the
// next write, and is there once the turn is free. The clock is one that only the waits move.
func TestANoteThatComesDuringTheSecondTryIsNotRefusedWithIt(t *testing.T) { // T32, ACT-AC14, E11
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const limit = 10 * time.Second // of a turn
		w, ids := ofMany(t, 3)
		dbfail.WatchFile(t, mainFile(w.dir)).Wait(int(limit.Milliseconds()))
		c := w.counted()
		letGo := c.HoldWith(func() { calls(func() error { return w.RoundDone(noon) }) })
		first := calls(func() error { return w.StepsDue(ids[0], noon) })
		time.Sleep(limit + limit/2) // its first try is over, and the second goes on
		late := []*caller{
			calls(func() error { return w.StepsDue(ids[1], noon) }),
			calls(func() error { return w.MailDue(ids[2], noon) }),
		}
		time.Sleep(limit) // the second is over too, and what is left to others has begun
		synctest.Wait()
		select {
		case <-first.over:
			if first.err == nil {
				t.Error("T32 the first is told that its note is there, and no turn was given")
			}
		default:
			t.Error("T32 the first has no answer after its second try")
		}
		letGo()
		for _, one := range late {
			is(t, "T32 a note that came during the second try of another", one.answer(t), nil)
		}
		same(t, "T32 noted are", w.notedAre(ids), ids[1:2])
		same(t, "T32 the note of an email is due", w.noteAt(w.MailNote, ids[2]), moment(noon))
	})
}

// TestWhoeverWritesNotesIsNotKeptForThoseWhoCameLater: a visitor who came first would wait as long as the
// rush goes on.
func TestWhoeverWritesNotesIsNotKeptForThoseWhoCameLater(t *testing.T) { // T32, ACT-AC14, E11
	t.Parallel()
	w, ids := ofMany(t, 4)
	c := w.counted()
	var first *caller
	goOn := c.HoldWith(func() { first = calls(func() error { return w.StepsDue(ids[0], noon) }) })
	var later []*caller
	for _, id := range ids[1:] {
		later = append(later, calls(func() error { return w.StepsDue(id, noon) }))
	}
	allWait(t, later)
	letGo := c.HoldWith(goOn) // the write of those who came later, all of it done but the last
	support.Comes(t, "the first to have its answer while the notes of the others are written", func() (any, bool) {
		select {
		case <-first.over:
			return first.err, true
		default:
			return "it waits", false
		}
	})
	letGo()
	for _, one := range append(later, first) {
		is(t, "T32 a note", one.answer(t), nil)
	}
	same(t, "T32 noted are", w.notedAre(ids), ids)
}

// playsOf is the seeds of a play. FORMWARD_PLAY=<seed> plays that one alone.
func playsOf(t *testing.T, n uint64) (seeds []uint64) {
	t.Helper()
	if one := os.Getenv("FORMWARD_PLAY"); one != "" {
		seed, err := strconv.ParseUint(one, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		return []uint64{seed}
	}
	for seed := range n {
		seeds = append(seeds, seed+1)
	}
	return seeds
}

// noted is the plain model of one note: which one it is, and when it is due. The zero one is none.
type noted struct {
	n   int
	due time.Time
}

func (n noted) String() string {
	if n.n == 0 {
		return "none"
	}
	return moment(n.due)
}

// kept is the plain model of the two tables: the notes by table and organization.
type kept struct {
	last  int
	notes map[string]noted
}

func (k *kept) due(key string, at time.Time) {
	k.last++
	if was := k.notes[key]; was.n != 0 && was.due.Before(at) {
		at = was.due
	}
	k.notes[key] = noted{k.last, at}
}

// next is with the zero time for a note that is taken away.
func (k *kept) next(key string, read noted, at time.Time) {
	switch {
	case read.n == 0 || k.notes[key].n != read.n:
	case at.IsZero():
		delete(k.notes, key)
	default:
		k.notes[key] = noted{read.n, at}
	}
}

// read is a note as somebody read it, and which one the model says it is.
type read struct {
	note service.DueNote
	is   noted
}

// step is one thing that is asked of the main database, and what it does in the model.
type step struct {
	says   string
	ask    func() error
	does   func(k *kept)
	answer string // what the error has in it, "" for none
}

// drawn draws what can be asked of an organization, by what was read of its notes.
type drawn struct {
	*world
	rng   *rand.Rand
	reads map[string]read
}

const (
	stepsOf = "steps of "
	mailOf  = "mail of "
)

// reading reads the notes of an organization now and then, as another program does.
func (d *drawn) reading(other *world, k *kept, id string) error {
	if d.rng.IntN(2) == 0 {
		return nil
	}
	for table, from := range other.notes() {
		note, found, err := from(id)
		if err != nil {
			return err
		}
		if found {
			d.reads[table+id] = read{note, k.notes[table+id]}
		}
	}
	return nil
}

// notes is how each kind of note is read.
func (w *world) notes() map[string]func(string) (service.DueNote, bool, error) {
	return map[string]func(string) (service.DueNote, bool, error){stepsOf: w.StepsNote, mailOf: w.MailNote}
}

func (d *drawn) step(id, refuses string) step {
	at := noon.Add(time.Duration(d.rng.IntN(100)-50) * time.Minute)
	note := func(says, table string, ask func() error) step {
		return step{says + id + " at " + moment(at), ask, func(k *kept) {
			if refuses == "" {
				k.due(table+id, at)
			}
		}, refuses}
	}
	steps, mail := d.reads[stepsOf+id], d.reads[mailOf+id]
	switch d.rng.IntN(7) {
	case 0, 1:
		return note("a step of ", stepsOf, func() error { return d.StepsDue(id, at) })
	case 2:
		return note("one of many, of ", stepsOf, func() error { return d.StepsDueOfMany([]string{"nobody", id}, at)[id] })
	case 3:
		return note("an email of ", mailOf, func() error { return d.MailDue(id, at) })
	case 4:
		return step{"an email was sent of " + id, func() error { return d.MailSent(mail.note) },
			func(k *kept) { k.next(mailOf+id, mail.is, time.Time{}) }, ""}
	case 5:
		return step{"the next step of " + id + " at " + moment(at), func() error { return d.StepsNext(steps.note, at) },
			func(k *kept) { k.next(stepsOf+id, steps.is, at) }, ""}
	}
	return step{"no more steps of " + id, func() error { return d.StepsNext(steps.note, time.Time{}) },
		func(k *kept) { k.next(stepsOf+id, steps.is, time.Time{}) }, ""}
}

// asKept compares what is in the database, as another program reads it, with the model.
func asKept(other *world, k *kept, ids []string) (wrong string) {
	for _, id := range ids {
		for table, from := range other.notes() {
			if got, want := other.noteAt(from, id), k.notes[table+id].String(); got != want {
				wrong += fmt.Sprintf("\n%s%s: %s, want %s", table, id, got, want)
			}
		}
	}
	return wrong
}

func heard(err error, want string) bool {
	return want == "" && err == nil || want != "" && err != nil && strings.Contains(err.Error(), want)
}

// TestNotesInAnyOrderAreAsWrittenOneByOne plays at random what is asked of a few organizations while the
// turn is somebody else's, in an order that is known, and compares with a plain model what each hears and
// what is there after it. Now and then the write is refused, once or for good. A play that fails says
// its seed and its steps.
func TestNotesInAnyOrderAreAsWrittenOneByOne(t *testing.T) { // T32, ACT-AC14, ORG-AC27
	t.Parallel()
	for _, seed := range playsOf(t, 6) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			w, ids := ofMany(t, 4)
			w.leaves(ids[2])
			refuses := map[string]string{ids[2]: "no organization", ids[3]: "no room", "nobody": "no organization"}
			other := &world{Main: w.opened(), t: t}
			c := w.counted()
			w.refusesNotesOf(ids[3], noRoom)
			d := &drawn{w, rand.New(rand.NewPCG(seed, 32)), map[string]read{}}
			k := &kept{notes: map[string]noted{}}
			var story []string
			for range 25 {
				for _, id := range ids {
					w.must(d.reading(other, k, id))
				}
				var asked []step
				var asks []func() error
				for range 1 + d.rng.IntN(8) {
					id := append(slices.Clone(ids), ids[0], ids[0], ids[1], "nobody")[d.rng.IntN(8)]
					one := d.step(id, refuses[id])
					asked, asks = append(asked, one), append(asks, one.ask)
				}
				fails := []int{0, 0, 0, 1, 2}[d.rng.IntN(5)]
				story = append(story, fmt.Sprintf("together, of which %d writes are refused:", fails))
				callers, letGo := w.behind(c, asks...)
				left := fails
				c.Refuse(func() bool { left--; return left >= 0 })
				letGo()
				for i, one := range callers {
					err := one.answer(t)
					story = append(story, fmt.Sprintf("  %s: %v", asked[i].says, err))
					if fails == 2 {
						if err == nil {
							t.Errorf("T32 %s is said to be done, and no write was kept", asked[i].says)
						}
						continue
					}
					asked[i].does(k)
					if !heard(err, asked[i].answer) {
						t.Errorf("T32 %s: %v, want %q", asked[i].says, err, asked[i].answer)
					}
				}
				c.Refuse(nil)
				if wrong := asKept(other, k, ids); wrong != "" {
					t.Errorf("T32 there is%s", wrong)
				}
				if t.Failed() {
					t.Fatalf("seed %d:\n%s", seed, strings.Join(story, "\n"))
				}
			}
		})
	}
}

// TestNotesOfManyAtOnceAreEachAsTheyWereTold plays several who ask at the same time, each of an
// organization of its own, while writes are refused at random and the database is closed at some moment.
// After each answer another program finds what was told: the note, or what was there before.
func TestNotesOfManyAtOnceAreEachAsTheyWereTold(t *testing.T) { // T32, ACT-AC14, E11
	t.Parallel()
	for _, seed := range playsOf(t, 6) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			const each = 30
			w, ids := ofMany(t, 6)
			other := &world{Main: w.opened(), t: t}
			c := w.counted()
			luck := rand.New(rand.NewPCG(seed, 33)) // is asked by one write at a time
			c.Refuse(func() bool { return luck.IntN(4) == 0 })
			ends := rand.New(rand.NewPCG(seed, 34)).IntN(len(ids) * each)
			var mu sync.Mutex
			done := 0
			var players []*caller
			for n, id := range ids {
				players = append(players, calls(func() error {
					d := &drawn{w, rand.New(rand.NewPCG(seed, 35+uint64(n))), map[string]read{}}
					k := &kept{notes: map[string]noted{}}
					for range each {
						if err := d.reading(other, k, id); err != nil {
							return err
						}
						one := d.step(id, "")
						err := one.ask()
						if err == nil {
							one.does(k)
						}
						if wrong := asKept(other, k, []string{id}); wrong != "" {
							return fmt.Errorf("%s: it hears %q, and there is%s", one.says, fmt.Sprint(err), wrong)
						}
						mu.Lock()
						done++
						closes := done == ends
						mu.Unlock()
						if closes {
							w.Work.Stop()
							if err := w.Close(); err != nil {
								return err
							}
						}
					}
					return nil
				}))
			}
			for n, one := range players {
				if err := one.answer(t); err != nil {
					t.Errorf("T32 seed %d, player %d: %v", seed, n, err)
				}
			}
			ctx, over := context.WithTimeout(t.Context(), support.Hangs)
			defer over()
			if left := w.Work.Wait(ctx); len(left) != 0 {
				t.Errorf("T32 seed %d: a stop finds %v under way", seed, left)
			}
		})
	}
}
