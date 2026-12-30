package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What comes just while a step puts somebody on a waitlist (T37 of phase 4; AC21, AC22, design E24,
// E38): they write twice, sign up themselves, leave, or the list goes. The driver is in
// step_waitlist_test.go.

// TestTwoAtTheSameMomentAreOnePerson: a second message of theirs, in other capitals, and their own
// sign-up come while the confirmation of the first is still with the mail server.
func TestTwoAtTheSameMomentAreOnePerson(t *testing.T) { // ACT-AC21, default
	t.Parallel()
	f := newListed(t, 6)
	g := f.mailWaits()
	comes := func(n int, email string) (id string) {
		t.Helper()
		must(t, writes(t, f.r, n, "/f/f1", chrome, url.Values{"name": {"Ada " + fmt.Sprint(n)}, "email": {email}, "message": {"Is there a place left?"}}.Encode()), http.StatusFound)
		return value(t, f.s.DB(), "SELECT id FROM submissions ORDER BY rowid DESC LIMIT 1")
	}
	first := comes(1, "ada@example.com")
	support.Comes(t, "the first confirmation to be with the mail server", func() (any, bool) { return g.came.Load(), g.came.Load() == 1 })
	second := comes(2, "ADA@Example.com")
	f.ends(second, 1)
	a := writes(t, f.r, 3, "/w/w1", asJSON, "email=Ada@example.com&name=Eve")
	if a.status != http.StatusOK || !strings.Contains(a.body, `"already_joined":true`) || !strings.Contains(a.body, `"position":7`) {
		t.Errorf("ACT-AC21 signing up then is answered %d, %s; want that they are number 7 already", a.status, a.body)
	}
	g.letGo()
	f.ends(first, 1)
	f.hasOn("ACT-AC21", "w1", 6, "7 ada@example.com Ada 1")
	f.wrote("ACT-AC21", "ada@example.com: Hi Ada 1, you are number 7.")
	f.theLine("ACT-AC21", first, 1, 1, "done", numberOn(7))
	f.theLine("ACT-AC22", second, 1, 1, "done", alreadyOn)
}

// TestACrowdOfTheSamePersonIsOnTheWaitlistOnce, whoever of them is first: messages and sign-ups all
// at once, each in other capitals.
func TestACrowdOfTheSamePersonIsOnTheWaitlistOnce(t *testing.T) { // ACT-AC21, default
	t.Parallel()
	f := newListed(t, 3)
	var all sync.WaitGroup
	said := make([]answer, 12)
	for n := range said {
		email := []byte("adalovelace@example.com")
		email[n%11] -= 'a' - 'A'
		path := "/f/f1"
		if n%4 == 3 {
			path = "/w/w1"
		}
		all.Go(func() {
			said[n] = writes(t, f.r, n, path, asJSON, url.Values{"name": {"Ada"}, "email": {string(email)}, "message": {"Is there a place left?"}}.Encode())
		})
	}
	all.Wait()
	joined := 0
	for n, a := range said {
		if a.status != http.StatusOK {
			t.Errorf("ACT-AC21 number %d is answered %d: %s", n, a.status, a.body)
		}
		if n%4 != 3 {
			continue
		}
		var is struct {
			Position int  `json:"position"`
			Already  bool `json:"already_joined"`
		}
		if err := json.Unmarshal([]byte(a.body), &is); err != nil || is.Position != 4 {
			t.Errorf("ACT-AC21 a sign-up is told %s, want the number 4", a.body)
		}
		if !is.Already {
			joined++
		}
	}
	support.Comes(t, "the steps to end", func() (any, bool) {
		n := value(t, f.s.DB(), "SELECT count(*) FROM runs WHERE state = 'waits'")
		return n + " wait", n == "0"
	})
	support.Comes(t, "a confirmation", func() (any, bool) { return len(f.box.Got()), len(f.box.Got()) > 0 })
	if got := peopleOf(t, f.s, "w1"); len(got) != 4 || !strings.HasPrefix(strings.ToLower(got[3]), "4 adalovelace@example.com") {
		t.Errorf("ACT-AC21 on the list there are %q, want the person once, as number 4", got)
	}
	numbers := 0
	for n := range 9 {
		id := value(t, f.s.DB(), "SELECT id FROM submissions ORDER BY rowid LIMIT 1 OFFSET ?", n)
		switch words := f.opens(id).lineOf(t, "ACT-AC21", 1, 1).words; {
		case strings.Contains(words, numberOn(4)):
			numbers++
		case !strings.Contains(words, alreadyOn):
			t.Errorf("ACT-AC21 the line of a message reads %q, want that they are on the list", words)
		}
	}
	if numbers+joined != 1 {
		t.Errorf("ACT-AC21 %d messages and %d sign-ups put them on the list, want one of all", numbers, joined)
	}
	if got := f.letters(); len(got) != 1 || !strings.HasSuffix(got[0], "you are number 4.") {
		t.Errorf("ACT-AC21 the confirmations are %q, want one", got)
	}
}

// aList is a waitlist, a form whose step puts people on it, and somebody who writes there.
type aList struct{ list, form, who string }

// reachedTheStep ends a test about each query of a step where the last time had none of the step's: they
// go on beside the request, whose own may be many enough to hide it.
func (q *queries) reachedTheStep(t *testing.T) {
	t.Helper()
	if who := q.Who(); !slices.ContainsFunc(who, func(one string) bool { return strings.Contains(one, "beside the request") }) {
		t.Fatalf("none of the %d queries is the step's, so this does not reach it: %q", len(who), who)
	}
}

// TestWhatHappensToThePersonJustWhileTheStepIsAtIt, before each query of the program in turn.
func TestWhatHappensToThePersonJustWhileTheStepIsAtIt(t *testing.T) { // ACT-AC21, ACT-AC22, ACT-R11, E24, E38, default
	t.Parallel()
	type came struct {
		aList
		did             bool // what comes in between was done
		first           bool // it is the first time that it could be done
		stands, reads   string
		letters         int
		row, name, left string // how many lines of the person the list has, the name in it, and whether they left
	}
	// between is done at once with the step, and says whether there was something to do.
	type between = func(s *store.Store, one aList) (did bool, err error)
	take := func(by store.JoinedBy) between {
		return func(s *store.Store, one aList) (bool, error) {
			j, err := s.TakeEntry(store.WaitlistEntry{ID: "other-" + one.who, WaitlistID: one.list, Email: strings.ToUpper(one.who), RawData: `{"name":"Other"}`, By: by}, store.NoLimit())
			return !j.Already, err
		}
	}
	leaves := func(s *store.Store, one aList) (bool, error) {
		key, err := s.LeaveKey(one.list, one.who)
		if err == store.ErrNotFound {
			return false, nil
		}
		if err == nil {
			err = s.Leave(one.list, key, time.Now())
		}
		return true, err
	}
	onceOnIt := func(t *testing.T, where string, c came) {
		want, letters := numberOn(2), 1
		if c.did {
			want, letters = alreadyOn, 0
		}
		if c.row != "1" || c.left != "0" || (c.name == "Other") != c.did {
			t.Errorf("ACT-AC21 %s: the list has %s lines of them, with the name %q", where, c.row, c.name)
		}
		if !strings.HasPrefix(c.stands, "done 1") || !strings.Contains(c.reads, want) || c.letters != letters {
			t.Errorf("ACT-AC21 %s: the step is %q, reads %q and sent %d confirmations; want %q and %d", where, c.stands, c.reads, c.letters, want, letters)
		}
	}
	for what, tc := range map[string]struct {
		before, meanwhile between
		check             func(t *testing.T, where string, c came)
	}{
		"they sign up themselves":       {nil, take(store.ThePerson), onceOnIt},
		"a step of another message ran": {nil, take(store.AStep), onceOnIt},
		"they leave": {nil, leaves, func(t *testing.T, where string, c came) {
			if !c.did {
				onceOnIt(t, where, c)
				return
			}
			if c.row != "1" || c.left != "1" || c.letters > 1 {
				t.Errorf("E38 %s: the list has %s lines of them (left: %s), and %d confirmations went out; want them to stay out", where, c.row, c.left, c.letters)
			}
			// Right after they were put on it: nothing was sent yet.
			if c.first && (c.letters != 0 || !strings.HasPrefix(c.stands, "left_out ") || !strings.Contains(c.reads, theyLeft)) {
				t.Errorf("ACT-AC22 %s: the step is %q, reads %q and sent %d confirmations; want it left out, %q and none", where, c.stands, c.reads, c.letters, theyLeft)
			}
		}},
		"they were on it, and leave": {take(store.ThePerson), leaves, func(t *testing.T, where string, c came) {
			if c.row != "1" || c.left != map[bool]string{true: "1", false: "0"}[c.did] || c.letters != 0 {
				t.Errorf("E38 %s: the list has %s lines of them (left: %s), and %d confirmations went out; want none, and them to stay out", where, c.row, c.left, c.letters)
			}
			if !strings.Contains(c.reads, theyLeft) && !strings.Contains(c.reads, alreadyOn) || c.first && !strings.Contains(c.reads, theyLeft) {
				t.Errorf("ACT-AC22 %s: the line reads %q", where, c.reads)
			}
		}},
		"the owner removes them": {nil, func(s *store.Store, one aList) (bool, error) {
			all, err := s.ListEntries(one.list)
			if err == nil && len(all) == 2 { // behind the one who was on it
				err = s.DeleteEntry(one.list, all[slices.IndexFunc(all, func(e store.WaitlistEntry) bool { return e.Email == one.who })].ID)
			}
			return len(all) == 2, err
		}, func(t *testing.T, where string, c came) {
			if !c.did {
				onceOnIt(t, where, c)
				return
			}
			if c.row != "0" || c.letters > 1 {
				t.Errorf("ACT-AC22 %s: the list has %s lines of them, and %d confirmations went out; want them to stay off", where, c.row, c.letters)
			}
			if c.first && (c.letters != 0 || !strings.HasPrefix(c.stands, "left_out ") || !strings.Contains(c.reads, ownerRemoved)) {
				t.Errorf("ACT-AC22 %s: the step is %q, reads %q and sent %d confirmations; want it left out, %q and none", where, c.stands, c.reads, c.letters, ownerRemoved)
			}
		}},
		"the waitlist is deleted": {nil, func(s *store.Store, one aList) (bool, error) { return true, s.DeleteWaitlist(one.list) }, func(t *testing.T, where string, c came) {
			if !strings.HasSuffix(c.stands, " 1") || strings.HasPrefix(c.stands, "waits") || c.row != "0" || c.letters > 1 {
				t.Errorf("ACT-R11 %s: the step is %q, %s lines are left and %d confirmations went out; want it to end at its one try", where, c.stands, c.row, c.letters)
			}
			done := strings.HasPrefix(c.stands, "done ") // just before
			if c.first && (done || c.letters != 0) || !done && (!strings.HasPrefix(c.stands, "failed ") || !strings.Contains(c.reads, listIsGone)) || strings.Contains(c.reads, ownerRemoved) {
				t.Errorf("ACT-R11 %s: the step is %q, reads %q and sent %d confirmations; want it failed, as the list is gone", where, c.stands, c.reads, c.letters)
			}
		}},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			f := newListed(t, 0)
			const rounds = 40
			all := make([]aList, rounds+1)
			other := colleagueOf(t, f.s)
			for n := range all {
				one := aList{fmt.Sprint("l", n), fmt.Sprint("form", n), fmt.Sprintf("ada-%d@example.com", n)}
				all[n] = one
				f.hasList(one.list, "Workshop places", 1, true)
				aForm(t, f.s, one.form, "Quote request")
				ofSteps(t, f.s, one.form, "waitlist "+one.list)
				if tc.before != nil {
					if _, err := tc.before(other, one); err != nil {
						t.Fatal(err)
					}
				}
			}
			reads := openRead(t, value(t, f.s.DB(), "SELECT file FROM pragma_database_list WHERE name = 'main'"))
			reads.SetMaxOpenConns(1) // open before the queries are watched, so its own are not among them
			if err := reads.Ping(); err != nil {
				t.Fatal(err)
			}
			q := watchQueries(t, f.s)
			q.WithWhatIsLeft() // the step goes on beside the answer
			first := true
			for n := 1; ; n++ {
				if n > rounds {
					t.Fatalf("more than %d queries", rounds)
				}
				one := all[n]
				c, broken := came{aList: one}, error(nil)
				asked := q.During(func(at int) bool {
					if at == n {
						c.did, broken = tc.meanwhile(other, one)
					}
					return false
				}, func() {
					must(t, writes(t, f.r, n, "/f/"+one.form, chrome, url.Values{"name": {"Ada"}, "email": {one.who}, "message": {"Is there a place left?"}}.Encode()), http.StatusFound)
					support.Comes(t, "the step to end", func() (any, bool) {
						is := value(t, reads, "SELECT coalesce(max(state), 'none') FROM runs JOIN submissions ON submissions.id = submission_id WHERE form_id = ?", one.form)
						return is, is != "none" && is != "waits"
					})
				})
				if broken != nil {
					t.Fatalf("before query %d: %v", n, broken)
				}
				if asked < n {
					q.reachedTheStep(t)
					return
				}
				c.first = c.did && first
				id := value(t, f.s.DB(), "SELECT id FROM submissions WHERE form_id = ?", one.form)
				c.stands, c.letters = f.stands(id, 1), len(lettersTo(f.box, one.who))
				c.reads = happenedOn(mainOf(must(t, f.v.get("/admin/forms/"+one.form+"/submissions/"+id), http.StatusOK))).lineOf(t, what, 1, 1).words
				got := strings.SplitN(value(t, f.s.DB(), "SELECT count(*) || ' ' || coalesce(sum(left_at <> ''), 0) || ' ' || coalesce(max(json_extract(data, '$.name')), '') FROM waitlist_entries WHERE waitlist_id = ? AND email = ? COLLATE NOCASE", one.list, one.who), " ", 3)
				c.row, c.left, c.name = got[0], got[1], got[2]
				tc.check(t, fmt.Sprintf("%s before query %d", what, n), c)
				first = first && !c.did
			}
		})
	}
}
