package hosted_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/orgs"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// While visitors have every usual place, all lists of emails have one place together (design E12).
// They go on in it by turns, and nobody else's work waits for a list. The clock is synctest's, and
// the driver is in background_test.go.

const (
	visited  = 4                // organizations, each with a visitor: these are the usual places
	oneTakes = 10 * time.Second // is what the mail server takes for an email to a list
	theLooks = time.Minute      // is longer than the service takes from one look at what is due to the next
)

// whileVisitorsStay is a start of the service with a visitor in each usual place, before it does anything. The organizations
// from visited on have a list each, to so many people, and the first is due the longest. others are
// more organizations after them, without one. leaves has the first of the visitors go.
func whileVisitorsStay(t *testing.T, lists, people, others int, do func(f *folder, r *running, leaves func())) {
	byTheClock(t, visited+lists+others, func(t *testing.T, f *folder) {
		for n := visited; n < visited+lists; n++ {
			f.writes(n, people)
			f.due(f.now().Add(time.Duration(n-visited-lists)*time.Minute), n)
		}
		r := f.startsFull()
		do(f, r.running, r.leaves)
	})
}

type fullHouse struct {
	*running
	leaves func()
}

// startsFull is a start of the program with a visitor in each usual place, before it does anything.
func (f *folder) startsFull() fullHouse {
	f.t.Helper()
	r := f.starts(setup{clock: time.Now, open: visited, behind: 5, polls: day})
	var first func()
	for n := range visited {
		leave := r.stays(r.orgs.Use, n)
		f.t.Cleanup(leave)
		if n == 0 {
			first = leave
		}
	}
	return fullHouse{r, first}
}

// newsHangs has the mail server answer no email to a list until let is called.
func (f *folder) newsHangs() (let func()) {
	hangs := make(chan struct{})
	let = sync.OnceFunc(func() { close(hangs) })
	f.t.Cleanup(let)
	f.answers(func(line string) error {
		if strings.HasSuffix(line, " News") {
			<-hangs
		}
		return nil
	})
	return let
}

// newsTakesLong has it take its time for each, and gives the most databases that were open as it
// was asked.
func (f *folder) newsTakesLong(r *running) (most *atomic.Int32) {
	most = new(atomic.Int32)
	f.answersInTurn(func(line string) error {
		if strings.HasSuffix(line, " News") {
			now, _ := r.orgs.Count()
			most.Store(max(most.Load(), int32(now)))
			time.Sleep(oneTakes)
		}
		return nil
	})
	return most
}

// theLists are the organizations with a list.
func theLists(lists int) (all []int) {
	for n := range lists {
		all = append(all, visited+n)
	}
	return all
}

// isDue has a message come to an organization that nobody opens, with an email and a webhook that
// are due now.
func (r *running) isDue(n int, id string) {
	r.t.Helper()
	r.comes(n, support.Plenty, r.now(), id)
	r.sql(n, "UPDATE runs SET state = 'waits' WHERE submission_id = '"+id+"'")
	r.is("ACT-AC14 of a message there wait", r.list(n, "SELECT count(*) FROM runs WHERE state = 'waits'"), "2")
	r.must(r.base.StepsDue(r.ids[n], r.now()))
}

// newsInTurn is whose list each email was of, in the order in which they went out.
func (f *folder) newsInTurn() (all []int) {
	for _, line := range f.asTold() {
		if address, is := strings.CutSuffix(line, " News"); is {
			var person, of int
			_, err := fmt.Sscanf(address, "email p%d@%d.example.org", &person, &of)
			f.must(err)
			all = append(all, of)
		}
	}
	return all
}

// TestListsThatWaitHoldUpNobodysSteps: the mail server answers no email to a list. However many
// lists wait, an email and a webhook of another organization go out within a minute of their time,
// at the first look and an hour later.
func TestListsThatWaitHoldUpNobodysSteps(t *testing.T) { // ACT-AC12, ACT-AC14, ORG-AC20, ORG-AC30, E12
	t.Parallel()
	for name, lists := range map[string]int{"one list": 1, "two lists": 2, "six lists": 6} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			const people, others = 2, 3
			whileVisitorsStay(t, lists, people, others, func(f *folder, r *running, _ func()) {
				let := f.newsHangs()
				r.Start()
				support.Passes(theLooks / 2)
				var want []string
				for i := range others {
					n := visited + lists + i
					r.isDue(n, "m1")
					want = append(want, both(n, "m1")...)
					support.Passes(theLooks + time.Second)
					f.hasTold(fmt.Sprintf("ACT-AC14 a minute after the steps of organization %d were due", n), want...)
					support.Passes(30 * time.Minute)
				}
				if open, _ := r.orgs.Count(); open != visited+1 {
					t.Errorf("E12 with %d lists that wait %d are open, want the %d of the visitors and one that sends", lists, open, visited)
				}
				let()
				support.Passes(time.Hour)
				f.is("ORG-AC20 an hour after the mail server answers the lists had", f.toldNews(), allNews(people, theLists(lists)...))
				f.is("ORG-AC30 and noted are", f.noted(), "")
			})
		})
	}
}

// TestListsGoOnInTurns: none has the place for its whole length while another waits for it, and
// together they take no longer than one after the other would.
func TestListsGoOnInTurns(t *testing.T) { // ORG-AC20, ORG-AC30, E12
	t.Parallel()
	const lists, people = 3, 30
	whileVisitorsStay(t, lists, people, 0, func(f *folder, r *running, _ func()) {
		most := f.newsTakesLong(r)
		r.Start()
		support.Passes(lists*people*oneTakes + 3*theLooks)
		f.is("ORG-AC20 when all would be sent one after the other the lists had", f.toldNews(), allNews(people, theLists(lists)...))
		// As long as it may take until the others are seen to wait, and a few emails.
		const atMost = int(2 * theLooks / oneTakes)
		left := map[int]int{}
		for _, n := range theLists(lists) {
			left[n] = people
		}
		order := f.newsInTurn()
		run := 0
		for i, n := range order {
			if run++; i > 0 && order[i-1] != n {
				run = 1
			}
			left[n]--
			if run > atMost && len(left) > 1 {
				t.Errorf("ORG-AC30 list %d had %d emails in a row while others waited, want at most %d: %v", n, run, atMost, order)
				break
			}
			if left[n] == 0 {
				delete(left, n)
			}
		}
		if got := most.Load(); got != visited+1 {
			t.Errorf("E12 while the lists were sent %d were open at one moment, want the %d of the visitors and one", got, visited)
		}
		f.is("ORG-AC30 and noted are", f.noted(), "")
	})
}

// TestWhoeverWaitsForThePlaceOfAListWaitsForAFewEmails: other work that goes on long has the same
// one place. Two come while a list to many is sent, and the list goes on after them.
func TestWhoeverWaitsForThePlaceOfAListWaitsForAFewEmails(t *testing.T) { // ORG-AC30, E12
	t.Parallel()
	const people, others = 60, 2
	whileVisitorsStay(t, 1, people, others, func(f *folder, r *running, _ func()) {
		most := f.newsTakesLong(r)
		r.Start()
		support.Passes(2 * theLooks)
		began := time.Now()
		in := make(chan time.Duration, others)
		for i := range others {
			go func() {
				_ = r.orgs.UseToStay(context.Background(), f.ids[visited+1+i], func(o *orgs.Org) error {
					if !o.Stays() {
						return errors.New("it may not stay")
					}
					in <- time.Since(began)
					time.Sleep(time.Second)
					return nil
				})
			}()
		}
		support.Passes(time.Minute + 5*time.Second)
		if len(in) != others {
			t.Errorf("ORG-AC30 a minute after %d came for the place of a list %d had it, and %d of the %d emails were sent", others, len(in), len(f.newsInTurn()), people)
		}
		support.Passes(people*oneTakes + theLooks)
		f.is("ORG-AC20 when all would be sent the list had", f.toldNews(), allNews(people, visited))
		if got := most.Load(); got != visited+1 {
			t.Errorf("E12 while the list was sent %d were open at one moment, want the %d of the visitors and one", got, visited)
		}
	})
}

// TestAListAloneIsSentWithoutAPause: nobody waits for its place.
func TestAListAloneIsSentWithoutAPause(t *testing.T) { // ORG-AC20, ORG-AC30, E12
	t.Parallel()
	const people = 60
	whileVisitorsStay(t, 1, people, 0, func(f *folder, r *running, _ func()) {
		f.newsTakesLong(r)
		r.Start()
		support.Passes(people*oneTakes + 5*time.Second)
		f.is("ORG-AC20 once the mail server had the time for all the list had", f.toldNews(), allNews(people, visited))
	})
}

// TestAListThatWaitsIsSentInAUsualPlace: the first list has its place, and the mail server doesn't
// answer it. The other is sent as soon as its organization has a place of the visitors.
func TestAListThatWaitsIsSentInAUsualPlace(t *testing.T) { // ORG-AC20, ORG-AC30, E12
	t.Parallel()
	const first, second = visited, visited + 1
	for name, gets := range map[string]func(r *running, leaves func()) (ends func()){
		"a visitor leaves":              func(_ *running, leaves func()) func() { leaves(); return func() {} },
		"a visitor comes to the second": func(r *running, _ func()) func() { return r.stays(r.orgs.Use, second) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			whileVisitorsStay(t, 1, 3, 1, func(f *folder, r *running, leaves func()) {
				f.writes(second, 3)
				hangs := make(chan struct{})
				let := sync.OnceFunc(func() { close(hangs) })
				defer let()
				f.answers(func(line string) error {
					if strings.Contains(line, fmt.Sprintf("@%d.example.org", first)) {
						<-hangs
					}
					return nil
				})
				r.Start()
				support.Passes(theLooks)
				f.due(f.now(), second)
				support.Passes(10 * time.Minute)
				f.is("E12 while there is no place the lists had", f.toldNews(), "")
				ends := gets(r, leaves)
				defer ends()
				support.Passes(theLooks + time.Second)
				f.is("ORG-AC20 a minute after there is one the lists had", f.toldNews(), allNews(3, second))
				let()
				support.Passes(time.Hour)
				f.is("ORG-AC20 in the end the lists had", f.toldNews(), allNews(3, first, second))
			})
		})
	}
}

// TestAListIsToldOfThePlaceAlsoWhileItIsTried: other work has the organization of a list opened, which
// takes a while, and something else that takes long has the one place. The list is tried meanwhile, and is
// sent as soon as the place is free, whether that is before its turn is refused or after, at no new look
// at what is due.
func TestAListIsToldOfThePlaceAlsoWhileItIsTried(t *testing.T) { // ORG-AC20, ORG-AC30, E12
	t.Parallel()
	const visitor, list, long, people = 0, 1, 2, 2
	for what, inOrder := range map[string]func(free, isOpen func()){
		"it is free before the list is refused": func(free, isOpen func()) { free(); isOpen() },
		"it is free after the list was refused": func(free, isOpen func()) { isOpen(); free() },
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			byTheClock(t, 3, func(t *testing.T, f *folder) {
				f.writes(list, people)
				f.due(f.now(), list)
				goesOn := make(chan struct{})
				r := f.starts(setup{clock: time.Now, open: 1, behind: 5, polls: day, opens: func(id string) {
					if id == f.ids[list] {
						<-goesOn
					}
				}})
				defer r.stays(r.orgs.Use, visitor)()
				free := r.stays(r.orgs.UseToStay, long)
				defer r.stays(r.orgs.UseBehind, list)()
				tried := make(chan struct{})
				go func() {
					defer close(tried)
					r.SendMail(context.Background()) // the only look there is
				}()
				support.Passes(time.Second)
				select {
				case <-tried:
					t.Fatal("the list was tried before its organization is open, so this tests nothing")
				default:
				}
				inOrder(func() {
					free()
					support.Passes(time.Second)
				}, func() {
					close(goesOn)
					support.Passes(time.Second)
				})
				f.is("ORG-AC30 a second after the place is free the list had", f.toldNews(), allNews(people, list))
			})
		})
	}
}

// TestListsThatTakeTurnsOverManyStops: the program is stopped again and again while they are sent.
// Each person has the email once, each email is counted, and the page has the numbers of what was
// sent and says "sending" until the last.
func TestListsThatTakeTurnsOverManyStops(t *testing.T) { // ORG-AC20, ORG-AC30, PAY-AC18, E4, E12, E13
	t.Parallel()
	const lists, people = 2, 9
	byTheClock(t, visited+lists, func(t *testing.T, f *folder) {
		for _, n := range theLists(lists) {
			f.writes(n, people)
			f.due(f.now(), n)
		}
		between := 0 // stops at which a list was sent in part
		for i := 0; len(f.newsInTurn()) < lists*people; i++ {
			if i == 40 {
				t.Fatalf("ORG-AC20 after %d starts the lists had %s", i, f.toldNews())
			}
			r := f.startsFull()
			f.newsTakesLong(r.running)
			r.Start()
			support.Passes(time.Duration(5+7*(i%5)) * time.Second)
			r.stops()
			sent := map[int]int{}
			for _, n := range f.newsInTurn() {
				sent[n]++
			}
			for _, n := range theLists(lists) {
				var on store.BroadcastSummary
				f.fills(n, func(s *store.Store) (err error) {
					on, err = s.GetBroadcastSummary(news(n).ID)
					return err
				})
				if on.Sent != sent[n] || on.Pending != people-sent[n] || on.Failed != 0 || (on.Status != "sending" && sent[n] < people) {
					t.Errorf("E4 after stop %d the page of list %d has %q with %d sent, %d waiting and %d failed; %d of %d were sent", i+1, n, on.Status, on.Sent, on.Pending, on.Failed, sent[n], people)
				}
				f.countsEmails(fmt.Sprintf("PAY-AC18 after stop %d for list %d", i+1, n), n, sent[n])
				if sent[n] > 0 && sent[n] < people {
					between++
				}
			}
		}
		if between == 0 {
			t.Error("no stop came while a list was sent in part, so this tests nothing")
		}
		r := f.startsFull()
		r.Start()
		support.Passes(5 * time.Minute)
		f.is("ORG-AC20 after all the stops the lists had", f.toldNews(), allNews(people, theLists(lists)...))
		f.is("E4 and their pages say", f.list(visited, "SELECT status FROM broadcasts")+" "+f.list(visited+1, "SELECT status FROM broadcasts"), "done done")
		f.is("ORG-AC30 and noted are", f.noted(), "")
		r.stops()
	})
}

// TestAListWithoutEmailsLeftGivesItsPlaceAway: the month of the first is used up in the midst of
// it. The second is sent, and the first goes on when there are more emails.
func TestAListWithoutEmailsLeftGivesItsPlaceAway(t *testing.T) { // PAY-AC19, PAY-R18, ORG-AC30, E12
	t.Parallel()
	const first, second, people, left = visited, visited + 1, 8, 3
	whileVisitorsStay(t, 2, people, 0, func(f *folder, r *running, _ func()) {
		f.hasEmails(first, left)
		f.newsTakesLong(r)
		r.Start()
		support.Passes((left+people)*oneTakes + 3*theLooks)
		sent := map[int]int{}
		for _, n := range f.newsInTurn() {
			sent[n]++
		}
		if sent[first] != left || sent[second] != people {
			t.Errorf("PAY-AC19 with %d emails left for the first list the lists had %d and %d, want %[1]d and %d", left, sent[first], sent[second], people)
		}
		if open, _ := r.orgs.Count(); open != visited {
			t.Errorf("E12 then %d are open, want the %d of the visitors", open, visited)
		}
		f.is("PAY-AC19 noted is", f.noted(), fmt.Sprint(first))
		f.countsEmails("PAY-AC18 of the first", first, left)
		f.hasEmails(first, 99)
		support.Passes(people*oneTakes + 2*theLooks)
		f.is("PAY-AC19 once there are more the lists had", f.toldNews(), allNews(people, first, second))
		f.countsEmails("PAY-AC18 of the first then", first, people)
	})
}
