package main

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/twenty/twentytest"
	"github.com/barancezayirli/formward/internal/underway"
)

// A Twenty that says that it was asked too often (T36; after-a-submit.md R8, R10 and AC20, design E17):
// everybody who asks it with this connection keeps the pause that it wants, the pages as the messages,
// and a message does not wait for ever.

var askedTooOften = regexp.MustCompile(`(?i)slow down|too (?:many|often|fast)`)

// TestAMessageIsNotPutOffForEver: one that Twenty puts off for a whole day has failed, says why and can
// be tried again. The day is its own, from when it was put off first, also over a start of the program, and
// whoever tries it again gives it another.
func TestAMessageIsNotPutOffForEver(t *testing.T) { // ACT-R10, ACT-AC20, E17
	t.Parallel()
	onAClockThatStands(t, func(t *testing.T) {
		tw := twentytest.New(t)
		tw.Wait = "3600"
		path := t.TempDir() + "/own.db"
		starts := func() (*crm, func()) {
			work, d := new(underway.Work), serverDeps{}
			d.cfg.DBPath, d.work = path, work
			c := startCRM(t, tw, withItsRounds, d)
			return c, func() { work.Stop(); c.s.Close() }
		}
		c, stops := starts()
		defer func() { stops() }()
		c.aConnected()
		tw.Left(0)
		from := time.Now()
		first := c.comes("f1", "name=Ada Lovelace", "email=ada@example.com", "message=Hello.")
		at := func(hours int) { time.Sleep(time.Until(from.Add(time.Duration(hours) * time.Hour))) }
		waits := func(id string) {
			t.Helper()
			if got := c.stood(id); !strings.HasPrefix(got, "waits ") {
				t.Fatalf("ACT-AC20 after %v of \"too many\" the step is %q, want that it waits", time.Since(from).Round(time.Hour), got)
			}
		}
		at(12)
		waits(first)
		stops()
		c, stops = starts()
		at(20)
		time.Sleep(30 * time.Minute)
		c.Forget()
		second := c.comes("f1", "name=Grace Hopper", "email=grace@example.com", "message=Hello.")
		c.isTried(second)
		if n := len(c.Requests()); n != 0 {
			t.Fatalf("Twenty was asked %d times for the second message, want it to come in a pause, whose wait counts as well", n)
		}
		at(23)
		waits(first)
		at(27)
		c.v = admin(t, c.r)
		if one := c.failed("ACT-R10", first); !askedTooOften.MatchString(one.words) {
			t.Errorf("ACT-R10 of one that was put off for a day the page says %q, want why", one.words)
		}
		at(42)
		waits(second)
		at(47)
		c.v = admin(t, c.r)
		c.failed("ACT-R10", second)

		c.triesAgain(second) // which begins another day
		at(57)
		waits(second)
		tw.Left(-1)
		at(59)
		c.v = admin(t, c.r)
		c.saved("ACT-R10", second)
		c.triesAgain(first)
		c.saved("ACT-R10", first)
		c.hasPeople("ACT-R10", "Grace Hopper <grace@example.com>", "Ada Lovelace <ada@example.com>")
	})
}

// TestAPauseHoldsForThePagesToo: Twenty named the time from which it may be asked again, to a message. Until
// then a page asks nothing and says so at once, and loses nothing of what is connected and chosen.
func TestAPauseHoldsForThePagesToo(t *testing.T) { // ACT-AC20, ACT-AC3, E17, E61
	t.Parallel()
	for what, asks := range map[string]func(c *crm, step, off answer) answer{
		"the step opened": func(c *crm, _, _ answer) answer { return c.opensPeople("f1") },
		"a new step":      func(c *crm, _, _ answer) answer { return plainly(c.v.at("/forms/f2/after/new/twenty")) },
		"a test": func(c *crm, step, _ answer) answer {
			return plainly(c.v.lands(c.v.post(c.maps(step, sendATest))))
		},
		"connected on a page from before": func(c *crm, _, off answer) answer {
			return c.types(off, twentytest.Address, c.Key)
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			onAClockThatStands(t, func(t *testing.T) {
				tw := twentytest.New(t)
				tw.Wait = "600"
				c := startCRM(t, tw, withItsRounds, serverDeps{})
				aForm(t, c.s, "f2", "Contact")
				off := c.page()
				c.aConnected()
				step := c.opensPeople("f1")
				tw.Left(0)
				id := c.comes("f1", "name=Ada Lovelace", "email=ada@example.com", "message=Hello.")
				time.Sleep(5 * time.Second)
				tw.Left(-1)
				c.Forget()
				stored := flow(t, c.s, "f1")
				from := time.Now()
				a := asks(c, step, off)
				if n := len(c.Requests()); n != 0 || time.Since(from) > time.Second {
					t.Errorf("ACT-AC20 in the pause that Twenty asked for %s asks it %d times and takes %v, want none, at once", what, n, time.Since(from))
				}
				if said := mainOf(a).reads(); !askedTooOften.MatchString(said) {
					t.Errorf("ACT-AC3 in that pause %s says nothing of it: %.600s", what, said)
				}
				c.holds("ACT-AC20", "in the pause", c.Key)
				if got := flow(t, c.s, "f1"); got != stored {
					t.Errorf("ACT-AC3 in the pause the steps are %q, want %q", got, stored)
				}
				c.inTime(12*time.Minute, "the person to be saved", func() (string, bool) { return c.stood(id), c.stood(id) == "done 1" })
				c.Forget()
				if said := mainOf(asks(c, step, off)).reads(); len(c.Requests()) == 0 || askedTooOften.MatchString(said) {
					t.Errorf("ACT-AC20 after the pause %s asks %d times and says %.600s", what, len(c.Requests()), said)
				}
			})
		})
	}
}

// TestAPageThatIsToldToWaitHasTheMessagesWait: whoever is told that it was too often, it holds for all, and
// it is no try of a message. Those that ask what Twenty counts: it does not count the question for its fields.
func TestAPageThatIsToldToWaitHasTheMessagesWait(t *testing.T) { // ACT-AC20, E17
	t.Parallel()
	for what, asks := range map[string]func(c *crm, step, off answer) answer{
		"connecting": func(c *crm, _, off answer) answer { return c.types(off, twentytest.Address, c.Key) },
		"a test":     func(c *crm, step, _ answer) answer { return plainly(c.v.lands(c.v.post(c.maps(step, sendATest)))) },
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			onAClockThatStands(t, func(t *testing.T) {
				tw := twentytest.New(t)
				tw.Wait = "600"
				c := startCRM(t, tw, withItsRounds, serverDeps{})
				off := c.page()
				c.aConnected()
				step := c.opensPeople("f1")
				tw.Left(0)
				if said := mainOf(asks(c, step, off)).reads(); !askedTooOften.MatchString(said) {
					t.Errorf("ACT-AC3 told that it was too often %s says %.600s", what, said)
				}
				from := time.Now()
				tw.Left(-1)
				c.Forget()
				id := c.comes("f1", "name=Ada Lovelace", "email=ada@example.com", "message=Hello.")
				time.Sleep(9 * time.Minute)
				if n := len(c.Requests()); n != 0 || c.stood(id) != "waits 0" {
					t.Errorf("ACT-AC20 %v after %s was told to wait for ten minutes Twenty was asked %d times for a message, which is %q", time.Since(from), what, n, c.stood(id))
				}
				c.inTime(3*time.Minute, "the person to be saved", func() (string, bool) { return c.stood(id), strings.HasPrefix(c.stood(id), "done") })
				if stood := c.stood(id); stood != "done 1" {
					t.Errorf("ACT-AC20 the run is %q, want done with one try", stood)
				}
			})
		})
	}
}

// weGoOn is said of a run that waits because Twenty asked for a pause (not drawn).
const weGoOn = "Twenty asked us to wait. We go on by ourselves."

// TestAMessageInAPauseSaysWhyItWaits: as long as Twenty wants its pause, and of no run that waits for
// another reason, nor of one that is over.
func TestAMessageInAPauseSaysWhyItWaits(t *testing.T) { // ACT-AC20, ACT-AC11, E17, S10 of the QA round
	t.Parallel()
	onAClockThatStands(t, func(t *testing.T) {
		tw := twentytest.New(t)
		tw.Wait = "600"
		c := startCRM(t, tw, withItsRounds, serverDeps{})
		c.aConnected()
		says := func(when, id, title string, waits bool) {
			t.Helper()
			if one := c.line(id); !strings.Contains(one.reads(), title) || strings.Contains(one.reads(), weGoOn) != waits || one.again != nil {
				t.Errorf("S10 %s the page says %q (a button: %v), want %q (with %q: %v)", when, one.reads(), one.again != nil, title, weGoOn, waits)
			}
		}
		tw.Left(0)
		first := c.comes("f1", "name=Ada Lovelace", "email=ada@example.com", "message=Hello.")
		time.Sleep(5 * time.Second)
		says("of one that Twenty put off", first, "On its way to Twenty", true)
		second := c.comes("f1", "name=Grace Hopper", "email=grace@example.com", "message=Hello.")
		time.Sleep(5 * time.Second)
		says("of the next one, which waits for the same pause,", second, "On its way to Twenty", true)
		if _, err := c.s.DB().Exec("UPDATE runs SET why = '', ended_at = '' WHERE submission_id = ?", second); err != nil {
			t.Fatal(err)
		}
		says("of one that waits, and nobody asked for it,", second, "On its way to Twenty", false)
		tw.Left(-1)
		for _, id := range []string{first, second} {
			c.inTime(12*time.Minute, "the person to be saved", func() (string, bool) { return c.stood(id), c.stood(id) == "done 1" })
			says("once the pause is over", id, "Saved in Twenty", false)
		}
	})
}
