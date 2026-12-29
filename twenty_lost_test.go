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

	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/twenty/twentytest"
)

// The key ends, somebody connects again or disconnects, and what was missed is tried again (T36 of
// phase 4; after-a-submit.md R9, R10 and AC19, design E7, E15, E59 and E62; drawn as
// connect.twenty.lost).

// lists fails unless the list of a form says why its step to Twenty does nothing, with a way to the
// page of Twenty, or says nothing of it.
func (c *crm) lists(item, form, says string) {
	c.t.Helper()
	page := mainOf(c.v.theList(form))
	if says == "" {
		page.saysNone(c.t, item, noLongerTaken, notConnected)
		return
	}
	page.saysAll(c.t, item, says)
	if !strings.Contains(page.body, `href="`+c.v.root+`/admin/twenty`) {
		c.t.Errorf("%s the list of %s has no way to the page of Twenty: %.600s", item, form, page.reads())
	}
}

// TestAKeyThatEndsIsSaidWhereverItMatters: from that answer on. The runs after it ask nobody, and
// use up no try.
func TestAKeyThatEndsIsSaidWhereverItMatters(t *testing.T) { // ACT-AC19, ACT-R10, E15, connect.twenty.lost
	t.Parallel()
	for how, ends := range map[string]func(*crm){
		"its time ran out": func(c *crm) { c.EndKey(c.Key) }, "it was taken back": func(c *crm) { c.WithdrawKey(c.Key) },
	} {
		for version, is := range twentytest.Versions {
			t.Run(how+", "+version, func(t *testing.T) {
				t.Parallel()
				onAClockThatStands(t, func(t *testing.T) {
					c := newCRM(t, is).aConnected()
					aForm(t, c.s, "f2", "Contact")
					c.savesPeople("f2")
					aForm(t, c.s, "f3", "Newsletter")
					ofSteps(t, c.s, "f3", "page /thanks")
					c.saved("ACT-AC19", c.tried("f1", "name=Ada Lovelace", "email=ada@example.com", "message=Hello."))
					ends(c)
					first := c.tried("f1", "name=Grace Hopper", "email=grace@example.com", "message=Hello.")
					c.failed("ACT-AC19", first, noLongerTaken)
					c.isLost("ACT-AC19", "after a no to its key", c.Key)

					lost := c.page()
					lost.saysAll(t, "connect.twenty.lost", noLongerTaken+". New people are not saved until you connect again. Nothing is lost: try the messages again after it.", connectItAgain)
					f := lost.buttonOf(connectItAgain)
					if f == nil || f.fields[keyOfTwenty] == "" || f.values.Get(f.fields[keyOfTwenty]) != "" || !strings.Contains(lost.body, `placeholder="Paste a new one"`) {
						t.Errorf("connect.twenty.lost a new key can't be typed: %+v", f)
					}
					if again := missedIn(lost); again != "" {
						t.Errorf("ACT-AC19 before it is connected again the page has the button %q, which could save nobody", again)
					}
					c.lists("ACT-AC19", "f1", noLongerTaken)
					c.lists("ACT-AC19", "f2", noLongerTaken)
					c.lists("ACT-AC19", "f3", "")
					c.opensPeople("f2").saysAll(t, "ACT-AC19", noLongerTaken)

					c.Forget()
					for _, form := range []string{"f1", "f2"} {
						id := c.tried(form, "name=Mary Somerville", "email=mary@example.com", "message=Hello.")
						c.failed("ACT-AC19", id, noLongerTaken)
						if stood := c.stood(id); stood != "failed 0" {
							t.Errorf("E15 a run that asked nobody is %q, want one that used up no try", stood)
						}
					}
					if n := len(c.Requests()); n != 0 {
						t.Errorf("E15 with a lost connection Twenty was asked %d times, want none", n)
					}
				})
			})
		}
	}
}

// TestTryAgainOnOneMessageAsksOnce, while the connection is lost: a no changes nothing, and a yes
// brings the connection back.
func TestTryAgainOnOneMessageAsksOnce(t *testing.T) { // ACT-AC19, E15, E59
	t.Parallel()
	onAClockThatStands(t, func(t *testing.T) {
		tw, ended := twentytest.New(t), new(atomic.Bool)
		tw.Before = anEnded(ended.Load, nil)
		c := startCRM(t, tw, withItsRounds, serverDeps{})
		c.aConnected()
		ended.Store(true)
		id := c.tried("f1", "name=Ada Lovelace", "email=ada@example.com", "message=Hello.")
		other := c.tried("f1", "name=Grace Hopper", "email=grace@example.com", "message=Hello.")
		c.isLost("ACT-AC19", "after a no to its key", c.Key)
		c.Forget()
		c.triesAgain(id)
		time.Sleep(12 * time.Hour) // no series begins
		asked := c.Requests()
		if len(asked) == 0 || len(asked) > 2 || c.writesThere() != 0 {
			t.Errorf("ACT-AC19 pressed once Twenty was asked %d times, want once", len(asked))
		}
		c.v = admin(t, c.r)
		c.failed("ACT-AC19", id, noLongerTaken)
		c.isLost("ACT-AC19", "after another no", c.Key)

		ended.Store(false) // its owner made it hold longer
		c.triesAgain(id)
		c.saved("ACT-AC19", id)
		c.holds("ACT-AC19", "after a yes", c.Key)
		c.page().saysNone(t, "ACT-AC19", noLongerTaken)
		c.lists("ACT-AC19", "f1", "")
		c.saved("ACT-AC19", c.tried("f1", "name=Mary Somerville", "email=mary@example.com", "message=Hello."))
		c.failed("ACT-AC19", other) // which nobody tried again
		c.triesAll("ACT-AC19", c.page(), 1)
		c.isTried(other)
		c.saved("ACT-AC19", other)
	})
}

// TestALateNoToTheOldKeyEndsNothing: it arrives after the new key was saved. The new connection
// holds, and that run is tried with the new key.
func TestALateNoToTheOldKeyEndsNothing(t *testing.T) { // ACT-AC19, E62
	t.Parallel()
	onAClockThatStands(t, func(t *testing.T) {
		tw := twentytest.New(t)
		var old atomic.Value
		old.Store("")
		asked, goesOn := make(chan struct{}, 1), make(chan struct{})
		tw.Before = func(r twentytest.Request) http.HandlerFunc {
			if r.Key == "" || r.Key != old.Load() {
				return nil
			}
			select {
			case asked <- struct{}{}:
			default:
			}
			return func(w http.ResponseWriter, r *http.Request) {
				select {
				case <-goesOn:
				case <-r.Context().Done():
				}
				twentytest.Page(http.StatusUnauthorized, "application/json; charset=utf-8", `{"statusCode":401,"messages":["Token has expired."],"error":"UNAUTHENTICATED"}`)(w, r)
			}
		}
		c := startCRM(t, tw, withItsRounds, serverDeps{})
		c.aConnected()
		page := c.page()
		old.Store(c.Key)
		id := c.comes("f1", "name=Ada Lovelace", "email=ada@example.com", "message=Hello.")
		select {
		case <-asked:
		case <-time.After(time.Minute):
			t.Fatalf("ACT-AC19 nothing was asked with the first key: %q", c.stood(id))
		}
		next := c.KeyWithout()
		// It is connected with the new one from wherever that can be typed.
		if page.buttonOf(connectIt) == nil {
			c.disconnects()
			page = c.page()
		}
		c.types(page, twentytest.Address, next)
		c.holds("ACT-AC19", "connected again", next)
		close(goesOn)
		c.inTime(15*time.Minute, "the person to be saved", func() (string, bool) { return c.stood(id), !strings.HasPrefix(c.stood(id), "waits") })
		c.saved("ACT-AC19", id)
		c.holds("ACT-AC19", "after a late no to the old key", next)
		c.page().saysNone(t, "ACT-AC19", noLongerTaken)
		c.hasPeople("ACT-AC19", "Ada Lovelace <ada@example.com>")
	})
}

// TestOneButtonTriesAllThatWereMissed, once each, whatever the reason: also when it is pressed
// twice, and beside "Try again" on one message.
func TestOneButtonTriesAllThatWereMissed(t *testing.T) { // ACT-AC19, ACT-R10, E7
	t.Parallel()
	onAClockThatStands(t, func(t *testing.T) {
		tw := twentytest.New(t)
		var says atomic.Value // what Twenty answers in place of its own, "" being that
		says.Store("")
		tw.Before = func(r twentytest.Request) http.HandlerFunc {
			if says.Load() == "lost" {
				return twentytest.Lost
			}
			return nil
		}
		c := startCRM(t, tw, withItsRounds, serverDeps{})
		c.AddField(twentytest.Field{Name: "budget", Label: "Budget", Type: "TEXT"})
		c.accepts("f1", "name", "email", "sum", "message")
		c.connects(c.Key)
		if again := missedIn(c.page()); again != "" {
			t.Errorf("ACT-AC19 with nothing missed the page has the button %q", again)
		}
		c.savesPeople("f1", "sum to Budget")
		aForm(t, c.s, "f2", "Contact")
		c.savesPeople("f2")
		ofSteps(t, c.s, "f2", "webhook http://nobody.example/zz")
		writes := func(form string, n int) string {
			return c.comes(form, fmt.Sprintf("name=Person %d", n), fmt.Sprintf("email=person%d@example.com", n), "message=Hello.")
		}
		var all []string
		c.saved("ACT-AC19", c.tried("f2", "name=Person 0", "email=person0@example.com", "message=Hello."))
		says.Store("lost") // five tries, none of which was answered
		for n := range 2 {
			all = append(all, writes("f2", 1+n))
		}
		time.Sleep(9 * time.Hour)
		c.v = admin(t, c.r)
		says.Store("")
		c.RemoveField("budget")
		all = append(all, c.tried("f1", "name=Person 3", "email=person3@example.com", "message=Hello."))
		c.EndKey(c.Key)
		for n := range 3 {
			id := writes("f2", 4+n)
			c.isTried(id)
			all = append(all, id)
		}
		spam := writes("f2", 9)
		c.isTried(spam)
		c.isSpam(spam)
		for _, id := range all {
			c.failed("ACT-AC19", id)
		}

		page := c.types(c.page(), "", c.KeyWithout())
		if missedIn(page) == "" {
			page = c.page()
		}
		c.sets(c.opensPeople("f1"), "sum to Job Title")
		stale := c.page()
		one := c.line(all[0]).again
		c.Forget()
		// The button twice, and "Try again" on one of them, all from pages that are open.
		var both sync.WaitGroup
		for _, f := range []*formOn{stale.buttonOf(missedIn(stale)), page.buttonOf(missedIn(page)), one} {
			if f == nil {
				t.Fatalf("ACT-AC19 after connecting again there is no button for all: %q", buttonsOf(mainOf(stale)))
			}
			both.Go(func() {
				v := *c.v
				if a := v.post(f.action, f.values); a.status >= 400 {
					t.Errorf("ACT-AC19 pressed beside the others it is answered %d", a.status)
				}
			})
		}
		if got := allAgain.FindStringSubmatch(missedIn(stale)); got == nil || got[1] != fmt.Sprint(len(all)) {
			t.Errorf("ACT-AC19 the button says %q, want how many there are, %d", missedIn(stale), len(all))
		}
		both.Wait()
		c.inTime(time.Hour, "all to be saved", func() (string, bool) {
			left := value(t, c.s.DB(), "SELECT count(*) FROM runs WHERE kind = 'twenty' AND state <> 'done'")
			return left + " left", left == "1" // the one that became spam
		})
		want := []string{"Person 0 <person0@example.com>"}
		for i, id := range all {
			c.saved("ACT-AC19", id)
			want = append(want, fmt.Sprintf("Person %d <person%d@example.com>", i+1, i+1))
		}
		if got := c.people(); !slices.Equal(slices.Sorted(slices.Values(got)), want) || len(c.notes()) != len(want) {
			t.Errorf("ACT-AC19 after it Twenty has %q with %d notes, want %q with a note each", got, len(c.notes()), want)
		}
		made := 0
		for _, r := range c.Requests() {
			if r.Method == http.MethodPost && r.Path == "/rest/notes" {
				made++
			}
		}
		if made != len(all) {
			t.Errorf("ACT-AC19 pressed twice and beside another, %d notes were sent for %d messages, want each once", made, len(all))
		}
		if webhook := value(t, c.s.DB(), "SELECT count(*) FROM runs WHERE kind = 'webhook' AND state = 'done'"); webhook != "0" {
			t.Errorf("ACT-AC19 the button tried %s steps of another kind", webhook)
		}
		if after := c.page(); missedIn(after) != "" {
			t.Errorf("ACT-AC19 with all saved the page still has %q", missedIn(after))
		}
		// Pressed on a page from before, it has nothing to do and breaks nothing.
		c.Forget()
		if a := c.v.lands(c.v.press(stale, missedIn(stale), nil)); a.status != http.StatusOK || len(c.Requests()) != 0 {
			t.Errorf("ACT-AC19 pressed with nothing left it is answered %d, and Twenty was asked %d times", a.status, len(c.Requests()))
		}
	})
}

// TestTheButtonTriesEachOnce: one that fails again is as it was, and no series begins.
func TestTheButtonTriesEachOnce(t *testing.T) { // ACT-AC19, E59
	t.Parallel()
	onAClockThatStands(t, func(t *testing.T) {
		tw, away := twentytest.New(t), new(atomic.Int64)
		tw.Before = func(r twentytest.Request) http.HandlerFunc {
			if away.Load() > 0 {
				away.Add(1)
				return twentytest.Lost
			}
			return nil
		}
		c := startCRM(t, tw, withItsRounds, serverDeps{})
		c.aConnected()
		away.Store(1)
		id := c.comes("f1", "name=Ada Lovelace", "email=ada@example.com", "message=Hello.")
		time.Sleep(9 * time.Hour)
		c.v = admin(t, c.r)
		c.failed("ACT-AC19", id)
		c.triesAll("ACT-AC19", c.page(), 1)
		before := away.Load()
		time.Sleep(12 * time.Hour)
		if n := away.Load() - before; n > 1 {
			t.Errorf("E59 after the button Twenty was asked %d times in twelve hours, want one try", n)
		}
		c.v = admin(t, c.r)
		c.failed("ACT-AC19", id)
	})
}

// TestConnectAgainAfterSomebodyDisconnectedAsksForTheAddress: the page that was open has no field for it. It
// says what happened, once, and from there it can be connected.
func TestConnectAgainAfterSomebodyDisconnectedAsksForTheAddress(t *testing.T) { // ACT-R9, ACT-AC19, connect.twenty.lost
	t.Parallel()
	const says = "Twenty was disconnected meanwhile. Connect it again."
	for what, typed := range map[string]func(c *crm) string{
		"a key that holds": func(c *crm) string { return c.KeyWithout() },
		"a key of nobody":  func(*crm) string { return "zz-of-nobody" },
		"no key":           func(*crm) string { return "" },
		"what is no key":   func(*crm) string { return "zz two words" },
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			onAClockThatStands(t, func(t *testing.T) {
				c := newCRM(t).aConnected()
				c.EndKey(c.Key)
				c.failed("ACT-AC19", c.tried("f1", "name=Ada Lovelace", "email=ada@example.com", "message=Hello."), noLongerTaken)
				open := plainly(must(t, c.v.get("/admin/twenty?form=f1"), http.StatusOK))
				if open.buttonOf(connectItAgain) == nil {
					t.Fatalf("connect.twenty.lost the page has the buttons %q", buttonsOf(mainOf(open)))
				}
				c.disconnects() // in another window
				c.Forget()

				key := typed(c)
				page := c.types(open, "", key)
				where := "ACT-AC19 connected again with " + what + " after it was disconnected"
				c.is(where, "nothing is saved", "none")
				if n := len(c.Requests()); n != 0 {
					t.Errorf("%s, Twenty was asked %d times, want none before it is known where it is", where, n)
				}
				if n := strings.Count(page.words, says); n != 1 || page.status != http.StatusOK {
					t.Errorf("%s, it is answered %d, and says %d times %q: %.600q", where, page.status, n, says, mainOf(page).words)
				}
				page.saysNone(t, where, "Type the address of your Twenty.", noLongerTaken, "Paste a new one")
				if key != "" && strings.Contains(page.body, key) {
					t.Errorf("%s, the page has the key that was typed", where)
				}
				f := page.buttonOf(connectIt)
				if f == nil || page.buttonOf(connectItAgain) != nil {
					t.Fatalf("%s, the page has the buttons %q, want %q as where nothing is connected", where, buttonsOf(mainOf(page)), connectIt)
				}
				if at := f.values.Get(f.fields[addressOfTwenty]); f.fields[addressOfTwenty] == "" || at != cloudOfTwenty {
					t.Errorf("%s, the field for the address has %q, want it with %q as the page has it", where, at, cloudOfTwenty)
				}
				if from := f.values.Get("form"); from != "f1" {
					t.Errorf("%s, the page has forgotten the form that one came from: %q", where, from)
				}
				next := c.KeyWithout()
				after := c.types(page, c.address, next)
				c.holds(where, "and then connected", next)
				after.saysNone(t, where, says)
			})
		})
	}
}

// TestThePageAfterAMistakeIsTheSamePageWithTheMistake: that the key is lost is still true, and
// Disconnect asks in its box as before.
func TestThePageAfterAMistakeIsTheSamePageWithTheMistake(t *testing.T) { // P4-end N2, ACT-R10, connect.twenty.lost
	t.Parallel()
	const refused = `CREATE TRIGGER zz_refused BEFORE %s ON connections BEGIN SELECT RAISE(ABORT, 'zz'); END`
	for what, tc := range map[string]struct {
		key    func(c *crm) string
		before func(c *crm) // what has happened since the page was opened
		status int
		lost   bool
	}{
		"a key of nobody":               {key: func(*crm) string { return "zz-of-nobody" }, status: http.StatusOK, lost: true},
		"no key":                        {key: func(*crm) string { return "" }, status: http.StatusOK, lost: true},
		"what is no key":                {key: func(*crm) string { return "zz two words" }, status: http.StatusOK, lost: true},
		"a key that may not see people": {key: func(c *crm) string { return c.KeyWithout("see people") }, status: http.StatusOK, lost: true},
		"a key that can't be saved": {key: func(c *crm) string { return c.KeyWithout() }, status: http.StatusInternalServerError, lost: true,
			before: func(c *crm) {
				for _, write := range []string{"INSERT", "UPDATE"} {
					if _, err := c.s.DB().Exec(strings.Replace(fmt.Sprintf(refused, write), "zz_refused", "zz_refused_"+write, 1)); err != nil {
						c.t.Fatal(err)
					}
				}
			}},
		// Then it is not lost any more, and nothing says that it is.
		"a key of nobody, after a colleague's that holds": {key: func(*crm) string { return "zz-of-nobody" }, status: http.StatusOK,
			before: func(c *crm) { c.types(c.page(), "", c.KeyWithout()) }},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			onAClockThatStands(t, func(t *testing.T) {
				c := newCRM(t).aConnected()
				c.EndKey(c.Key)
				c.failed("ACT-AC19", c.tried("f1", "name=Ada Lovelace", "email=ada@example.com", "message=Hello."), noLongerTaken)
				open := c.page()
				if tc.before != nil {
					tc.before(c)
				}
				page := plainly(must(t, c.v.press(open, connectItAgain, typing{keyOfTwenty: tc.key(c)}), tc.status))

				const says = noLongerTaken + ". New people are not saved until you connect again."
				open.saysAll(t, "connect.twenty.lost", says)
				if n := strings.Count(page.words, says); n != 1 && tc.lost || n != 0 && !tc.lost {
					t.Errorf("N2 the page says %d times that the key is lost (it is: %v): %.600q", n, tc.lost, mainOf(page).words)
				}
				if reasonAt(page) == "" && tc.status == http.StatusOK {
					t.Errorf("N2 the page does not say what is wrong: %.600q", mainOf(page).words)
				}
				title, text := questionBefore(open, "/admin/twenty/disconnect")
				if title == "" || !strings.Contains(text, "Quote request") {
					t.Fatalf("connect.twenty.lost before it, Disconnect asks %q, %q; want a question that names the form", title, text)
				}
				if gotTitle, gotText := questionBefore(page, "/admin/twenty/disconnect"); gotTitle != title || gotText != text {
					t.Errorf("N2 Disconnect asks %q, %q in its box; want %q, %q as on the page before", gotTitle, gotText, title, text)
				}
				if was, is := buttonsOf(mainOf(open)), buttonsOf(mainOf(page)); !slices.Equal(was, is) {
					t.Errorf("N2 the page has the buttons %q, want %q as before", is, was)
				}
			})
		})
	}
}

// anotherWorkspace is a second Twenty, with a workspace of its own, in the network of the first.
func anotherWorkspace(t *testing.T, first *twentytest.Twenty) (second *twentytest.Twenty, address string) {
	t.Helper()
	second = twentytest.New(t)
	first.Net.Name("other.example.com", "93.184.215.15")
	first.Net.Serve("93.184.215.15:80", second.Handler().ServeHTTP)
	return second, "http://other.example.com"
}

// TestTheNewKeyIsOfAnotherWorkspace: what was missed is saved whole there, also what was cut off in
// the middle in the first, and what was done is not done again.
func TestTheNewKeyIsOfAnotherWorkspace(t *testing.T) { // ACT-AC19, ACT-R9, E62
	t.Parallel()
	onAClockThatStands(t, func(t *testing.T) {
		tw, ends := twentytest.New(t), new(atomic.Bool)
		half := new(atomic.Bool)
		tw.Before = anEnded(half.Load, nil)
		tw.After = func(r twentytest.Request) http.HandlerFunc {
			if ends.Load() && r.Method == http.MethodPost && r.Path == "/rest/people" {
				half.Store(true) // the person is there, and nothing more
			}
			return nil
		}
		c := startCRM(t, tw, withItsRounds, serverDeps{})
		c.AddField(twentytest.Field{Name: "budget", Label: "Budget", Type: "TEXT"})
		c.accepts("f1", "name", "email", "company", "sum", "message")
		c.aConnected("sum to Budget")
		c.saved("ACT-AC19", c.tried("f1", "name=Ada Lovelace", "email=ada@example.com", "company=Acme", "message=Hello."))
		ends.Store(true)
		cut := c.tried("f1", "name=Grace Hopper", "email=grace@example.com", "company=Acme", "sum=4", "message=Hello.")
		c.failed("ACT-AC19", cut, noLongerTaken)
		if got := c.people(); len(got) != 2 || len(c.notes()) != 1 {
			t.Fatalf("ACT-AC19 the first has %q and %q, want one that was cut off after the person", got, c.notes())
		}

		second, address := anotherWorkspace(t, tw)
		c.disconnects()
		c.types(c.page(), address, second.Key)
		c.is("ACT-AC19", "connected with the second", address+" "+second.Key)
		first := c.Twenty
		c.Twenty = second
		// The second has no field for the sum: the page says so, and nothing is written without one.
		if words := mainOf(c.opensPeople("f1")).reads(); !saysGone("Budget").MatchString(words) && !saysGone("budget").MatchString(words) {
			t.Errorf("ACT-R9 of a field that the new workspace lacks the page says %.900s", words)
		}
		c.triesAgain(cut)
		c.failed("ACT-R9", cut)
		if n := c.writesThere(); n != 0 {
			t.Errorf("ACT-R9 with a field missing %d requests asked the second for a change", n)
		}
		c.sets(c.opensPeople("f1"), "sum to Job Title")
		c.triesAll("ACT-AC19", c.page(), 1)
		c.isTried(cut)
		c.saved("ACT-AC19", cut)
		c.hasPeople("ACT-AC19 in the second:", "Grace Hopper <grace@example.com> at Acme")
		c.hasNotes("ACT-AC19 in the second:", "Quote request: Hello. (Grace Hopper <grace@example.com> at Acme)")
		c.Twenty = first
		if len(c.people()) != 2 || len(c.notes()) != 1 {
			t.Errorf("ACT-AC19 the first has now %q and %q, want what it had", c.people(), c.notes())
		}
	})
}

// TestTwentyIsDisconnected: it asks first and names the forms, the key is gone, and the steps stay.
func TestTwentyIsDisconnected(t *testing.T) { // ACT-R10, E62
	t.Parallel()
	onAClockThatStands(t, func(t *testing.T) {
		c := newCRM(t).aConnected()
		aForm(t, c.s, "f2", "Contact")
		c.savesPeople("f2")
		aForm(t, c.s, "f3", "Newsletter")
		before := flow(t, c.s, "f1") + flow(t, c.s, "f2")

		asks := must(t, c.v.press(c.page(), disconnectIt, nil), http.StatusOK)
		mainOf(asks).saysAll(t, "ACT-R10", "Quote request", "Contact")
		mainOf(asks).saysNone(t, "ACT-R10", "Newsletter")
		c.holds("ACT-R10", "asked first", c.Key)

		_, after := c.disconnects()
		c.is("ACT-R10", "after yes", "none")
		if after.buttonOf(connectIt) == nil && c.page().buttonOf(connectIt) == nil {
			t.Errorf("ACT-R10 after it %s has the buttons %q", after.path, buttonsOf(mainOf(after)))
		}
		var tables []string
		rows, err := c.s.DB().Query("SELECT name FROM sqlite_master WHERE type = 'table'")
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				t.Fatal(err)
			}
			tables = append(tables, name)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		rows.Close()
		for _, table := range tables {
			if n := rowsHaving(t, c.s, table, c.Key); n != 0 {
				t.Errorf("ACT-R10 the key is in %d rows of %s after it", n, table)
			}
		}
		if got := flow(t, c.s, "f1") + flow(t, c.s, "f2"); got != before {
			t.Errorf("ACT-R10 the steps are %q, want them as they were, %q", got, before)
		}
		c.lists("ACT-R10", "f1", notConnected)
		c.lists("ACT-R10", "f2", notConnected)
		c.opensPeople("f1").saysAll(t, "ACT-R10", notConnected)
		if got := goes(t, c.opensPeople("f1")); got != allKnown {
			t.Errorf("ACT-R10 what goes where is %q, want it kept", got)
		}

		c.Forget()
		var all []string
		for n := range 2 {
			id := c.tried("f1", fmt.Sprintf("name=Person %d", n), fmt.Sprintf("email=person%d@example.com", n), "message=Hello.")
			c.failed("ACT-R10", id, notConnected)
			if stood := c.stood(id); stood != "failed 0" {
				t.Errorf("ACT-R10 a run without a connection is %q, want one that used up no try", stood)
			}
			all = append(all, id)
		}
		if n := len(c.Requests()); n != 0 {
			t.Errorf("ACT-R10 disconnected Twenty was asked %d times", n)
		}
		c.connects(c.KeyWithout())
		c.triesAll("ACT-R10", c.page(), 2)
		for _, id := range all {
			c.isTried(id)
			c.saved("ACT-R10", id)
		}
	})
}

// rowsHaving is how many rows of a table have a text anywhere.
func rowsHaving(t *testing.T, s *store.Store, table, text string) (n int) {
	t.Helper()
	rows, err := s.DB().Query(`SELECT * FROM "` + table + `"`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	names, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		row := make([]any, len(names))
		into := make([]any, len(names))
		for i := range row {
			into[i] = &row[i]
		}
		if err := rows.Scan(into...); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(fmt.Sprintf("%s", row), text) {
			n++
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return n
}
