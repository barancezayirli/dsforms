package main

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/twenty/twentytest"
	"github.com/barancezayirli/formward/internal/underway"
)

// Many messages at once (T36 of phase 4; after-a-submit.md R8 and AC20, design E3 and E17): one
// run at a time for each connection, and at most 60 calls a minute. The clock stands, so an hour of
// waiting takes a moment.

// watch counts what a Twenty is asked: when each request came, and how many were under way at once.
type watch struct {
	mu sync.Mutex
	at []time.Time
	underWay,
	most int
}

// sees has a Twenty watched. Each answer takes a tenth of a second, so that two at once meet.
func (w *watch) sees(tw *twentytest.Twenty, instead func(twentytest.Request) http.HandlerFunc) {
	tw.Before = func(r twentytest.Request) http.HandlerFunc {
		w.mu.Lock()
		w.at = append(w.at, time.Now())
		w.underWay++
		w.most = max(w.most, w.underWay)
		w.mu.Unlock()
		time.Sleep(100 * time.Millisecond)
		if instead != nil {
			if says := instead(r); says != nil {
				w.over()
				return says
			}
		}
		return nil
	}
	tw.After = func(twentytest.Request) http.HandlerFunc { w.over(); return nil }
}

func (w *watch) over() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.underWay--
}

// keeps fails where two requests were under way at once, or more than 60 came within a minute.
func (w *watch) keeps(t *testing.T, item string) {
	t.Helper()
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.most > 1 {
		t.Errorf("%s %d requests were under way at once, want one run at a time", item, w.most)
	}
	for i := range w.at {
		n := 0
		for _, other := range w.at[i:] {
			if other.Sub(w.at[i]) < time.Minute {
				n++
			}
		}
		if n > 60 {
			t.Fatalf("%s %d requests came in the minute from %s, want 60 at most", item, n, w.at[i].Format(time.TimeOnly))
		}
	}
}

// TestAHundredMessagesInAMinuteAreAllSaved, while another program uses up what the workspace may
// do, and the service is started anew in between. Their other steps do not wait for it.
func TestAHundredMessagesInAMinuteAreAllSaved(t *testing.T) { // ACT-AC20, ACT-R8, E3, E17
	t.Parallel()
	const hundred = 100
	onAClockThatStands(t, func(t *testing.T) {
		tw, w := twentytest.New(t), new(watch)
		w.sees(tw, nil)
		told := map[string]time.Time{}
		var mu sync.Mutex
		tw.Net.Name("hook.example.com", "93.184.215.16")
		tw.Net.Serve("93.184.215.16:80", func(_ http.ResponseWriter, r *http.Request) {
			mu.Lock()
			defer mu.Unlock()
			told[r.Header.Get("Formward-Run")] = time.Now()
		})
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
		ofSteps(t, c.s, "f1", "webhook http://hook.example.com/in")
		from := time.Now()
		for n := range hundred {
			// Every tenth is of somebody who wrote before, and they are of ten companies.
			who := n % 90
			c.comes("f1", fmt.Sprintf("name=Person %d", who), fmt.Sprintf("email=person%d@example.com", who), fmt.Sprintf("company=Company %d", who%10), fmt.Sprintf("message=Message %d.", n))
			time.Sleep(500 * time.Millisecond)
		}
		if took := time.Since(from); took > time.Minute {
			t.Fatalf("the messages took %v, want a minute at most", took)
		}
		time.Sleep(time.Minute)
		mu.Lock()
		if len(told) != hundred {
			t.Errorf("ACT-AC20 a minute after the last message the webhook was told of %d, want all %d: it does not wait for Twenty", len(told), hundred)
		}
		mu.Unlock()
		w.keeps(t, "ACT-AC20")
		if n := value(t, c.s.DB(), "SELECT count(*) FROM runs WHERE kind = 'twenty' AND state = 'waits'"); n == "0" {
			t.Fatal("nothing waits for its turn, so this tests nothing")
		}

		tw.Left(0) // another program has used up what there is
		time.Sleep(3 * time.Minute)
		tw.Left(7) // it goes on in the middle of somebody
		time.Sleep(30 * time.Second)
		stops()
		tw.Left(-1)
		wrote := c.wrote
		c, stops = starts()
		c.wrote = wrote

		c.inTime(3*time.Hour, "all to be saved", func() (string, bool) {
			left := value(t, c.s.DB(), "SELECT count(*) FROM runs WHERE kind = 'twenty' AND state = 'waits'")
			return left + " wait", left == "0"
		})
		w.keeps(t, "ACT-AC20")
		if got := value(t, c.s.DB(), "SELECT group_concat(DISTINCT state || ' ' || tries) FROM runs WHERE kind = 'twenty'"); got != "done 1" {
			t.Errorf("ACT-AC20 the runs are %q, want each done with one try: waiting for a turn is none", got)
		}
		people := c.people()
		if len(people) != 90 || len(slices.Compact(slices.Sorted(slices.Values(people)))) != 90 {
			t.Errorf("ACT-AC20 there are %d people, want 90, each once", len(people))
		}
		if n := len(c.Live(twentytest.Companies)); n != 10 {
			t.Errorf("ACT-R8 there are %d companies, want the ten that were named", n)
		}
		notes := map[string]int{}
		for _, one := range c.Live(twentytest.Notes) {
			notes[c.NoteText(one)]++
		}
		for n := range hundred {
			if notes[fmt.Sprintf("Message %d.", n)] != 1 {
				t.Errorf("ACT-AC20 message %d has %d notes, want one", n, notes[fmt.Sprintf("Message %d.", n)])
			}
		}
		if n := len(c.Live(twentytest.NoteTargets)); n != hundred {
			t.Errorf("ACT-AC20 there are %d links, want one for each note", n)
		}
	})
}

// TestTwoMessagesAtOnceMakeOneCompany, of two people and of one, to two forms, and beside "Try
// again" of a third.
func TestTwoMessagesAtOnceMakeOneCompany(t *testing.T) { // ACT-R8, E17
	t.Parallel()
	for name, addresses := range map[string][3]string{
		"three people": {"ada@example.com", "grace@example.com", "mary@example.com"},
		"one person":   {"ada@example.com", "ADA@example.com", "ada@example.com"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			onAClockThatStands(t, func(t *testing.T) {
				tw, w, away := twentytest.New(t), new(watch), new(atomic.Bool)
				w.sees(tw, func(r twentytest.Request) http.HandlerFunc {
					if away.Load() {
						return twentytest.Lost
					}
					return nil
				})
				c := startCRM(t, tw, withItsRounds, serverDeps{})
				c.aConnected()
				aForm(t, c.s, "f2", "Contact")
				c.savesPeople("f2")
				away.Store(true)
				third := c.comes("f1", "name=Mary Somerville", "email="+addresses[2], "company=Acme", "message=Three.")
				time.Sleep(9 * time.Hour)
				away.Store(false)
				c.v = admin(t, c.r)
				again := c.line(third).again
				if again == nil {
					t.Fatalf("the third is %q", c.stood(third))
				}
				var all sync.WaitGroup
				all.Go(func() { v := *c.v; v.post(again.action, again.values) })
				ids := make([]string, 2)
				for i, form := range []string{"f1", "f2"} {
					ids[i] = c.comes(form, "name=Ada Lovelace", "email="+addresses[i], "company=Acme", fmt.Sprintf("message=%d.", i+1))
				}
				all.Wait()
				c.inTime(time.Hour, "the three to be saved", func() (string, bool) {
					left := value(t, c.s.DB(), "SELECT count(*) FROM runs WHERE state <> 'done'")
					return left + " are not", left == "0"
				})
				w.keeps(t, "ACT-R8")
				if n := len(c.Live(twentytest.Companies)); n != 1 {
					t.Errorf("ACT-R8 at once they made %d companies, want one", n)
				}
				if got := len(c.people()); name == "one person" && got != 1 || name != "one person" && got != 3 {
					t.Errorf("ACT-R8 at once they made the people %q", c.people())
				}
				if n := len(c.notes()); n != 3 {
					t.Errorf("ACT-R8 there are %d notes, want one for each message", n)
				}
			})
		})
	}
}

// TestATimeThatTwentyNamesIsWaitedFor, and is no try: also a time that makes no sense. After an
// hour at most it is asked again.
func TestATimeThatTwentyNamesIsWaitedFor(t *testing.T) { // ACT-AC20, E17
	t.Parallel()
	for wait, within := range map[string][2]time.Duration{
		"600":             {10 * time.Minute, 12 * time.Minute},
		"86400":           {55 * time.Minute, 62 * time.Minute},
		twentytest.Unsaid: {0, 62 * time.Minute},
		"-5":              {0, 62 * time.Minute},
		"zz":              {0, 62 * time.Minute},
	} {
		t.Run(strings.TrimSpace(wait), func(t *testing.T) {
			t.Parallel()
			onAClockThatStands(t, func(t *testing.T) {
				tw := twentytest.New(t)
				tw.Wait = wait
				c := startCRM(t, tw, withItsRounds, serverDeps{})
				c.aConnected()
				tw.Left(0)
				from := time.Now()
				id := c.comes("f1", "name=Ada Lovelace", "email=ada@example.com", "message=Hello.")
				time.Sleep(5 * time.Second)
				tw.Left(-1)
				c.Forget()
				var asked time.Duration
				c.inTime(within[1], "the person to be saved", func() (string, bool) {
					if asked == 0 && len(c.Requests()) > 0 {
						asked = time.Since(from)
					}
					return c.stood(id), strings.HasPrefix(c.stood(id), "done")
				})
				if asked < within[0] {
					t.Errorf("E17 it named %q seconds, and was asked again after %v", wait, asked)
				}
				if stood := c.stood(id); stood != "done 1" {
					t.Errorf("E17 the run is %q, want done with one try", stood)
				}
			})
		})
	}
}

// TestAMessageThatWaitsForItsTurnSaysSo, and has no button: nothing failed.
func TestAMessageThatWaitsForItsTurnSaysSo(t *testing.T) { // ACT-R6, E17
	t.Parallel()
	onAClockThatStands(t, func(t *testing.T) {
		tw := twentytest.New(t)
		tw.Wait = "600"
		c := startCRM(t, tw, withItsRounds, serverDeps{})
		c.aConnected()
		tw.Left(0)
		id := c.comes("f1", "name=Ada Lovelace", "email=ada@example.com", "message=Hello.")
		time.Sleep(5 * time.Second)
		if one := c.line(id); one.again != nil || one.done || failedWords.MatchString(one.words) || c.stood(id) != "waits 0" {
			t.Errorf("ACT-R6 of a run that waits for its turn the page says %q (a button: %v), and it is %q", one.words, one.again != nil, c.stood(id))
		}
		c.lists("ACT-AC1", "f1", "")
		if says := notices(c.v.theList("f1")); says != "" {
			t.Errorf("E65 while it waits for its turn the list says %q", says)
		}
	})
}

// TestATwentyThatHangsHoldsUpNoOtherStep: the next step of the message begins after ten seconds.
func TestATwentyThatHangsHoldsUpNoOtherStep(t *testing.T) { // ACT-AC10, E3
	t.Parallel()
	onAClockThatStands(t, func(t *testing.T) {
		tw, hangs := twentytest.New(t), new(atomic.Bool)
		tw.Before = func(twentytest.Request) http.HandlerFunc {
			if hangs.Load() {
				return twentytest.Never
			}
			return nil
		}
		told := make(chan time.Time, 10)
		tw.Net.Name("hook.example.com", "93.184.215.16")
		tw.Net.Serve("93.184.215.16:80", func(http.ResponseWriter, *http.Request) { told <- time.Now() })
		c := startCRM(t, tw, withItsRounds, serverDeps{})
		c.aConnected()
		ofSteps(t, c.s, "f1", "webhook http://hook.example.com/in")
		hangs.Store(true)
		from := time.Now()
		for n := range 3 {
			c.comes("f1", fmt.Sprintf("name=Person %d", n), fmt.Sprintf("email=person%d@example.com", n))
		}
		if took := time.Since(from); took > time.Second {
			t.Errorf("ACT-AC10 while Twenty hangs three visitors waited %v", took)
		}
		for n := range 3 {
			select {
			case at := <-told:
				if at.Sub(from) > 30*time.Second {
					t.Errorf("E3 the webhook was told of message %d after %v", n+1, at.Sub(from))
				}
			case <-time.After(5 * time.Minute):
				t.Fatalf("E3 while Twenty hangs the webhook was told of %d messages, want three", n)
			}
		}
		// Once it answers again they are saved, with nothing left under way.
		hangs.Store(false)
		c.inTime(2*time.Hour, "the three to be saved", func() (string, bool) {
			left := value(t, c.s.DB(), "SELECT count(*) FROM runs WHERE state <> 'done'")
			return left + " are not", left == "0"
		})
		if n := len(c.people()); n != 3 {
			t.Errorf("ACT-AC18 after it Twenty has %q, want the three", c.people())
		}
	})
}
