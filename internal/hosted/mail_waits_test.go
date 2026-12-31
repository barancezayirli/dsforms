package hosted_test

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"runtime/pprof"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Only so many emails wait for the main database to count them, so that one that is busy keeps
// no more organizations open than that (ORG-AC30). The driver is in background_test.go.

// takesEveryPlace has more messages come to organization n than there are places to count, while
// somebody else has the turn to write, and returns once every place is held by one of them. That
// is so when all the others came back: one comes back only where no place is free, and one that
// has a place keeps it until its email is counted. That no more emails are under way than there
// are places says nothing by itself: they may not have asked for theirs yet.
func (r *running) takesEveryPlace(n, places, messages int) {
	r.t.Helper()
	if messages <= places {
		r.t.Fatalf("of %d messages none comes back from %d places, so nobody knows whether they are held", messages, places)
	}
	for range messages {
		r.writesIn(n, "zz-new")
	}
	r.hasUnderWay(places)
}

// hasUnderWay waits until so many emails are under way: every other went, or came back.
func (r *running) hasUnderWay(emails int) {
	r.t.Helper()
	now, done := context.WithCancel(context.Background())
	done()
	support.Comes(r.t, fmt.Sprintf("%d emails to be under way", emails), func() (any, bool) {
		left := r.work.Wait(now)
		return left, left["email"] == emails
	})
}

// notesClaimsBack has organization n keep whose claim on an email of a table is given back, for
// givesClaimsBack, which waits until so many of these ids were.
func (f *folder) notesClaimsBack(n int, table string) {
	f.t.Helper()
	back := "AFTER UPDATE OF sending_until ON " + table + " WHEN OLD.sending_until <> '' AND NEW.sending_until = '' BEGIN INSERT INTO zz_back VALUES (NEW.id); END"
	if table == "submissions" { // whose email is a step
		back = "AFTER UPDATE OF claimed_until ON runs WHEN NEW.kind = 'email' AND NEW.state = 'waits' AND OLD.claimed_until <> '' AND NEW.claimed_until = '' BEGIN INSERT INTO zz_back VALUES (NEW.submission_id); END"
	}
	f.sql(n, "CREATE TABLE zz_back (id TEXT)", "CREATE TRIGGER zz_back "+back)
}

func (f *folder) givesClaimsBack(n, times int, ids ...string) {
	f.t.Helper()
	what, is := f.claimsBack(n, times, ids...)
	support.Comes(f.t, what, is)
}

func (f *folder) claimsBack(n, times int, ids ...string) (what string, is func() (any, bool)) {
	return fmt.Sprintf("the claims of %v to be given back %d times each", ids, times), func() (any, bool) {
		back := strings.Split(f.list(n, "SELECT id FROM zz_back"), ", ")
		return back, !slices.ContainsFunc(ids, func(id string) bool {
			return len(slices.DeleteFunc(slices.Clone(back), func(one string) bool { return one != id })) < times
		})
	}
}

// standInEveryPlace is takesEveryPlace with nothing locked: one message more than there are places comes to
// organization n, and those that have a place stand in it until letGo, counted and not yet sent. So
// whoever waited is counted after them, all else is written at once, and nobody waits by a clock:
// neither for the turn to write, which takes seconds for each message where somebody else has it, nor
// on synctest's clock, which stands still while SQLite waits for that turn on Linux.
func (r *running) standInEveryPlace(n, places int) (letGo func()) {
	r.t.Helper()
	var stand atomic.Int32
	now, goOn := r.base.Now, make(chan struct{})
	r.base.Now = func() time.Time {
		if support.CalledBy(".(*Background).oneEmail") && !support.CalledBy(".(*Main).TakeEmail") {
			stand.Add(1)
			<-goOn
		}
		return now()
	}
	letGo = sync.OnceFunc(func() { close(goOn) })
	r.t.Cleanup(letGo)
	r.takesEveryPlace(n, places, places+1)
	support.Comes(r.t, "an email to stand in every place", func() (any, bool) { return stand.Load(), stand.Load() == int32(places) })
	return letGo
}

// begins does something beside the test, and says when it has ended.
func begins(do func()) (ended <-chan struct{}) {
	all := make(chan struct{})
	go func() { defer close(all); do() }()
	return all
}

// TestEmailsThatFoundNoPlaceToBeCountedGoAfter: somebody else has the turn to write while more
// messages come than there are places to count. Once it can be written to, each is emailed
// about once, and counted once, with no night in between.
func TestEmailsThatFoundNoPlaceToBeCountedGoAfter(t *testing.T) { // PAY-AC18, ORG-AC30, design E16
	t.Parallel()
	const open, messages = 4, 7 // two places to count, so five find none
	f := newFolder(t, 1)
	f.sql(0, support.NoChat)
	f.hasEmails(0, messages+1)
	r := f.starts(setup{open: open})
	letGo := dbfail.HoldTurn(t, f.file(-1))
	r.takesEveryPlace(0, open/2, messages)
	if got := f.emailsOut(); len(got) != 0 {
		t.Fatalf("while nothing can be counted there went out %q, so this tests nothing", got)
	}
	letGo()
	if err := support.Until(fmt.Sprintf("%d emails", messages), func() (bool, string, error) {
		got := len(f.emailsOut())
		return got >= messages, fmt.Sprint(got), nil
	}); err != nil {
		t.Error(err)
	}
	r.stops() // which waits for whatever is on its way
	if got := f.emailsOut(); len(got) != messages {
		t.Errorf("PAY-AC18 of %d messages there went out %d emails: %q", messages, len(got), got)
	}
	f.countsEmails("PAY-AC18 then", 0, messages)
}

// TestAnEmailWithoutAPlaceGoesAfterHoweverLongItsNoteTakes: that it stays owed is written into the
// organization's own database, or its claim is given back there, and either can take a while. A
// place comes free meanwhile, and all others are sent; this one goes out too once that is noted,
// with no change and no night in between. So it is whatever is said around the error.
func TestAnEmailWithoutAPlaceGoesAfterHoweverLongItsNoteTakes(t *testing.T) { // PAY-AC18, ORG-AC20, ORG-AC30, T31
	t.Parallel()
	const open, before = 4, 3 // two places to count, so one of these finds none, and what comes after them neither
	for what, tc := range map[string]struct {
		comes func(r *running)
		want  string
	}{
		"a message":      {func(r *running) { r.writesIn(0, "zz-late") }, "email 0@people.example "},
		"a sign-up":      {func(r *running) { r.signsUp(0, "zz-late") }, "email zz-late@example.org Welcome"},
		"after Not spam": {func(r *running) { r.meets(0, "/picked", url.Values{"do": {"restore"}, "ids": {"h1"}}) }, "email 0@people.example h1"},
	} {
		for _, wraps := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, with more around the error %v", what, wraps), func(t *testing.T) {
				t.Parallel()
				f := newFolder(t, 1)
				f.sql(0, support.NoChat)
				f.hasEmails(0, before+1)
				f.holds(0, f.now(), store.Allow(f.now(), 99, 99, theirDays), "h1")
				r := f.starts(setup{open: open})
				letGo := dbfail.HoldTurn(t, f.file(-1))
				r.takesEveryPlace(0, open/2, before)
				notes, goOn := make(chan struct{}), make(chan struct{})
				r.owing, r.wraps = func() { close(notes); <-goOn }, wraps
				tc.comes(r)
				support.Within(t, support.Hangs, notes, "the one that found no place to be noted as owed")
				letGo()
				now, done := context.WithCancel(context.Background())
				done()
				// Whoever looks for what is owed has looked by then, or looks once it is noted.
				support.Comes(t, "the one that is being noted to be all that is under way", func() (any, bool) {
					left := r.work.Wait(now)
					return left, len(left) == 1 && left["email"] == 1
				})
				close(goOn)
				// Nothing begins by itself here: what is not under way by now waits for a change or a night.
				r.settled()
				got := f.emailsOut()
				if len(got) != before+1 || !slices.ContainsFunc(got, func(one string) bool { return strings.HasPrefix(one, tc.want) }) {
					t.Errorf("PAY-AC18, ORG-AC20 of %d emails %d went out, want each and %q: %q", before+1, len(got), tc.want, got)
				}
				r.stops()
				f.countsEmails("PAY-AC18 then", 0, before+1)
			})
		}
	}
}

// TestWhatALookOrANightFindsNoPlaceForGoesAfter: what was let in and what a night tells again are
// claimed first, and the claim is given back where there is no place. Once there is one each goes
// out, with no other change and no other night: also what a mail server refused in an earlier one.
func TestWhatALookOrANightFindsNoPlaceForGoesAfter(t *testing.T) { // PAY-AC18, ORG-AC20, ORG-AC24, ORG-AC30, T31
	t.Parallel()
	const open, before = 4, 3
	for by, looks := range map[string]func(r *running){
		"a change": func(r *running) { r.LookAtChanges(context.Background()) },
		"a night":  func(r *running) { r.Round(context.Background()) },
	} {
		for what, tc := range map[string]struct {
			id, table, want string
			tries           int // that failed before
		}{
			"a message":                  {"m1", "submissions", "email 0@people.example m1", 0},
			"a sign-up":                  {"s1", "waitlist_entries", "email s1@example.org Welcome", 0},
			"a message that failed once": {"m1", "submissions", "email 0@people.example m1", 1},
			"a sign-up that failed once": {"s1", "waitlist_entries", "email s1@example.org Welcome", 1},
		} {
			if tc.tries > 0 && by == "a change" {
				continue // that is for the night
			}
			t.Run(by+", "+what, func(t *testing.T) {
				t.Parallel()
				f := newFolder(t, 1)
				f.sql(0, support.NoChat)
				f.comes(0, 9, f.now(), tc.id)
				owed := map[string]string{"submissions": "UPDATE runs SET state = 'waits', tries = %d", "waitlist_entries": "UPDATE waitlist_entries SET confirm_owed = 1, send_tries = %d"}[tc.table]
				f.sql(0, fmt.Sprintf(owed, tc.tries))
				f.notesClaimsBack(0, tc.table)
				f.hasEmails(0, before+1)
				r := f.starts(setup{open: open})
				letGo := dbfail.HoldTurn(t, f.file(-1))
				r.takesEveryPlace(0, open/2, before)
				ended := begins(func() { looks(r) })
				f.givesClaimsBack(0, 1, tc.id)
				letGo()
				support.Within(t, support.Hangs, ended, "the end of "+by)
				r.settled()
				got := f.emailsOut()
				if len(got) != before+1 || !slices.Contains(got, tc.want) {
					t.Errorf("PAY-AC18, ORG-AC20 of %d emails %d went out, want each and %q: %q", before+1, len(got), tc.want, got)
				}
				r.stops()
				f.countsEmails("PAY-AC18 then", 0, before+1)
			})
		}
	}
}

// TestAWayThatFailedIsNotTriedAgainWithTheEmailThatFoundNoPlace: the email and the webhook of a
// message are promises apart. The email finds no place and goes after; what a server refused was
// tried, and is for the next night, or it would be given up in this one.
func TestAWayThatFailedIsNotTriedAgainWithTheEmailThatFoundNoPlace(t *testing.T) { // PAY-AC18, ORG-AC20, ORG-AC24, ORG-AC30, T31
	t.Parallel()
	const open, before = 4, 3 // two places to count
	night := func(r *running) { r.Round(context.Background()) }
	for what, tc := range map[string]struct {
		id            string
		looks         func(r *running)
		tries         int // of each way, that failed in an earlier night
		refusesEmails bool
	}{
		"a night":                           {"m1", night, 1, false},
		"a night, and the email is refused": {"m1", night, 1, true},
		"a change":                          {"m1", func(r *running) { r.LookAtChanges(context.Background()) }, 0, false},
		"Not spam":                          {"h1", func(r *running) { r.meets(0, "/picked", url.Values{"do": {"restore"}, "ids": {"h1"}}) }, 0, false},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			f := newFolder(t, 1)
			if tc.id == "h1" {
				f.holds(0, f.now(), store.Allow(f.now(), 99, 99, theirDays), tc.id)
			} else {
				f.comes(0, 9, f.now(), tc.id)
				f.sql(0, fmt.Sprintf("UPDATE runs SET state = 'waits', tries = %d", tc.tries))
			}
			f.notesClaimsBack(0, "submissions")
			f.hasEmails(0, before+1)
			chat, email := byChat(0, tc.id)[0], byEmail(0, tc.id)[0]
			var chats, emails atomic.Int32
			f.answers(func(line string) error {
				switch line {
				case chat:
					chats.Add(1)
					return errors.New("500")
				case email:
					emails.Add(1)
					if tc.refusesEmails {
						return errors.New("550")
					}
				}
				return nil
			})
			tried := func() string {
				return f.list(0, "SELECT state || ' ' || tries FROM runs WHERE kind = 'slack' AND submission_id = ?", tc.id)
			}
			r := f.starts(setup{open: open})
			letGo := dbfail.HoldTurn(t, f.file(-1))
			r.takesEveryPlace(0, open/2, before)
			ended := begins(func() { tc.looks(r) })
			f.givesClaimsBack(0, 1, tc.id)
			want := fmt.Sprint("waits ", tc.tries+1) // still owed, and one more failed
			support.Comes(t, "the webhook to have failed", func() (any, bool) { return tried(), tried() == want })
			letGo()
			support.Within(t, support.Hangs, ended, "the end of "+what)
			r.settled()
			if chats.Load() != 1 || emails.Load() != 1 {
				t.Errorf("ORG-AC24 the webhook was asked %d times and the mail server %d times, want each once", chats.Load(), emails.Load())
			}
			f.is("ORG-AC24 that the webhook is owed, and how often it failed", tried(), want)
			wantEmail := fmt.Sprint("done ", tc.tries+1)
			if tc.refusesEmails {
				wantEmail = fmt.Sprint("waits ", tc.tries+1)
			}
			f.is("ORG-AC20 that the email went, and how often it was tried", f.list(0, "SELECT state || ' ' || tries FROM runs WHERE kind = 'email' AND submission_id = ?", tc.id), wantEmail)
		})
	}
}

// waitsForAPlace is a night of organization 0 at the moment when the emails of these messages
// found no place, and those that have one stand there until letGo. Each failed in an earlier
// night, so that this night alone may send it.
func (f *folder) waitsForAPlace(r *running, ids ...string) (letGo func(), ended <-chan struct{}) {
	f.t.Helper()
	letGo = r.standInEveryPlace(0, 2)
	ended = begins(func() { r.Round(context.Background()) })
	what, is := f.claimsBack(0, 1, ids...)
	support.ComesUnheld(f.t, what, is) // nothing is locked here
	return letGo, ended
}

// owesAll has these messages come to organization 0, each still owed its email after one night
// that failed, and says which of them went out and which are owed as they were.
func (f *folder) owesAll(ids ...string) (now func() (out, owed []string)) {
	f.t.Helper()
	f.comes(0, 9, f.now(), ids...)
	f.sql(0, "UPDATE runs SET state = 'waits', tries = 1 WHERE kind = 'email'")
	f.notesClaimsBack(0, "submissions")
	f.hasEmails(0, 50)
	return func() (out, owed []string) {
		for _, line := range f.emailsOut() {
			if id := strings.TrimPrefix(line, "email 0@people.example "); slices.Contains(ids, id) {
				out = append(out, id)
			}
		}
		left := strings.Split(f.list(0, "SELECT submission_id FROM runs WHERE kind = 'email' AND state = 'waits' AND tries = 1 AND claimed_until = '' ORDER BY submission_id"), ", ")
		return out, slices.DeleteFunc(left, func(id string) bool { return !slices.Contains(ids, id) })
	}
}

// TestOneErrorKeepsNoneOfTheOthersThatWaitForAPlace: the plan can't be read, or the organization
// not be opened, for one of them, or for whoever looks for more. The others go out all the same.
func TestOneErrorKeepsNoneOfTheOthersThatWaitForAPlace(t *testing.T) { // PAY-AC18, ORG-AC20, ORG-AC30, design E16, T31
	t.Parallel()
	ids := []string{"m1", "m2", "m3", "m4"}
	for what, tc := range map[string]struct {
		kind  string            // of the notice during which all else comes to its end
		is    func(string) bool // that one; the question after it is refused
		stays int               // of the emails, at most
	}{
		"as more are looked for": {"webhook", func(line string) bool { return line == byChat(0, "m4")[0] }, 0},
		"as the second is tried": {"email", func(line string) bool { return strings.HasPrefix(line, "email 0@people.example m") }, 1},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			f := newFolder(t, 1)
			went := f.owesAll(ids...)
			f.sql(0, "UPDATE runs SET state = 'waits', tries = 1 WHERE kind = 'slack' AND submission_id = 'm4'")
			var met atomic.Bool
			at, goOn := make(chan struct{}), make(chan struct{})
			goesOn := sync.OnceFunc(func() { close(goOn) })
			f.answers(func(line string) error {
				if tc.is(line) && met.CompareAndSwap(false, true) {
					close(at)
					<-goOn
				}
				return nil
			})
			r := f.starts(setup{open: 4})
			t.Cleanup(goesOn)
			q := dbfail.Watch(t, r.base.DB())
			letGo, ended := f.waitsForAPlace(r, ids...)
			letGo()
			support.Within(t, support.Hangs, at, "the notice during which all else ends")
			now, done := context.WithCancel(context.Background())
			done()
			support.Comes(t, "the night to be all that is under way", func() (any, bool) {
				left := r.work.Wait(now) // the round, and what it has told beside it
				return left, len(left) == 2 && left[""] == 2 && left[tc.kind] == 1 && !f.lastRound().IsZero()
			})
			q.During(func(n int) bool { return n == 1 }, func() {
				goesOn()
				support.Within(t, support.Hangs, ended, "the end of the night")
				r.settled()
			})
			if who := q.Who(); len(who) == 0 || !strings.Contains(who[0], "service.(*Main).inForce") {
				t.Fatalf("refused was the question of %q, not that of the night for the plan, so this tests nothing", who)
			}
			out, owed := went()
			if len(out) < len(ids)-tc.stays || len(out)+len(owed) != len(ids) {
				t.Errorf("ORG-AC20, E16 after one error %q went out and %q are owed, want no more than %d of %q owed", out, owed, tc.stays, ids)
			}
		})
	}
}

// TestAStopEndsTheWaitForAPlaceAtOnce: whether none is free, or they are being sent one after
// another. What was not handed over by then stays owed, with no try counted.
func TestAStopEndsTheWaitForAPlaceAtOnce(t *testing.T) { // PAY-AC18, ORG-AC20, ORG-AC30, T31
	t.Parallel()
	ids := []string{"m1", "m2", "m3"}
	for what, sent := range map[string]int{"with no place free": 0, "as the first goes": 1} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			f := newFolder(t, 1)
			went := f.owesAll(ids...)
			f.sql(0, support.NoChat)
			at, goOn := make(chan struct{}, len(ids)), make(chan struct{})
			goesOn := sync.OnceFunc(func() { close(goOn) })
			f.answers(func(line string) error {
				if strings.HasPrefix(line, "email 0@people.example m") {
					at <- struct{}{}
					<-goOn
				}
				return nil
			})
			r := f.starts(setup{open: 4})
			t.Cleanup(goesOn)
			letGo, ended := f.waitsForAPlace(r, ids...)
			if sent > 0 {
				letGo()
				support.Within(t, support.Hangs, at, "the first to be handed over")
			}
			r.work.Stop()
			goesOn()
			letGo() // the round itself has something to write
			support.Within(t, support.Hangs, ended, "the end of the night")
			r.stops()
			if out, owed := went(); len(out) != sent || len(out)+len(owed) != len(ids) {
				t.Errorf("ORG-AC20 after a stop %q went out and %q are owed, want %d of %q out and the others owed", out, owed, sent, ids)
			}
		})
	}
}

// TestNotSpamSendsTheEmailThatFailedBeforeOnceThereIsAPlace: somebody asked for it now, so it
// waits for no night, however often it failed. Another that failed in a night does.
func TestNotSpamSendsTheEmailThatFailedBeforeOnceThereIsAPlace(t *testing.T) { // PAY-AC18, ORG-AC20, ORG-AC24, T31
	t.Parallel()
	const open, before = 4, 3
	for tries := 1; tries < store.RunTries; tries++ {
		t.Run(fmt.Sprintf("after %d that failed", tries), func(t *testing.T) {
			t.Parallel()
			f := newFolder(t, 1)
			went := f.owesAll("m1")
			f.holds(0, f.now(), store.Allow(f.now(), 99, 99, theirDays), "h1")
			f.sql(0, support.NoChat, // it was in the inbox then, and marked as spam since
				fmt.Sprintf("INSERT INTO runs (id, submission_id, step_id, kind, place, state, why, tries) SELECT 'zz-h1', 'h1', id, kind, place, 'left_out', 'spam', %d FROM steps", tries))
			r := f.starts(setup{open: open})
			letGo := dbfail.HoldTurn(t, f.file(-1))
			r.takesEveryPlace(0, open/2, before)
			r.meets(0, "/picked", url.Values{"do": {"restore"}, "ids": {"h1"}})
			f.givesClaimsBack(0, 1, "h1")
			letGo()
			r.settled()
			got := f.emailsOut()
			if n := strings.Count(strings.Join(got, "\n")+"\n", byEmail(0, "h1")[0]+"\n"); n != 1 || len(got) != before+1 {
				t.Errorf("PAY-AC18, ORG-AC20 what was given back went out %d times among %q, want once among %d", n, got, before+1)
			}
			if out, owed := went(); len(out) != 0 || len(owed) != 1 {
				t.Errorf("ORG-AC24 of the one that failed in a night %q went out and %q is owed, want it to wait for the next", out, owed)
			}
			r.stops()
			f.countsEmails("PAY-AC18 then", 0, before+1)
		})
	}
}

// TestAPlaceLostToVisitorsAgainAndAgainHoldsUpNoOther: each time that one is free, visitors have
// it before the night does. The night tries on, with no organization open and without the one turn
// that there is here, so that another is told meanwhile. It goes out when a place is left for it.
func TestAPlaceLostToVisitorsAgainAndAgainHoldsUpNoOther(t *testing.T) { // PAY-AC18, ORG-AC20, ORG-AC30, T31
	t.Parallel()
	const places, times = 2, 3
	f := newFolder(t, 3) // what waits, the visitors, and the other
	went := f.owesAll("m1")
	f.comes(2, 9, f.now(), "c1")
	f.sql(0, support.NoChat)
	f.sql(1, support.NoChat)
	f.hasEmails(1, 50)
	var stopsAt atomic.Bool
	opening, goOn := make(chan struct{}), make(chan struct{})
	r := f.starts(setup{open: 2 * places, atOnce: 1, opens: func(id string) {
		if id == f.ids[0] && stopsAt.CompareAndSwap(true, false) {
			opening <- struct{}{}
			<-goOn
		}
	}})
	// One that comes back says that the places are held, and is noted at the end alone, so that
	// it asks for none meanwhile.
	back, noted := make(chan struct{}, times+1), make(chan struct{})
	note := sync.OnceFunc(func() { close(noted) })
	t.Cleanup(note)
	r.owing = func() { back <- struct{}{}; <-noted }
	visitorsTakeAll := func() (letGo func()) {
		letGo = dbfail.HoldTurn(t, f.file(-1))
		for range places + 1 {
			r.writesIn(1, "zz-new")
		}
		support.Within(t, support.Hangs, back, "one of the visitors to have no place")
		return letGo
	}
	r.looks()
	f.hasEmails(2, 50) // a change, to be looked at below
	letGo := visitorsTakeAll()
	ended := begins(func() {
		pprof.Do(context.Background(), pprof.Labels("night", t.Name()), func(ctx context.Context) { r.Round(ctx) })
	})
	f.givesClaimsBack(0, 1, "m1")
	for lost := range times {
		// Before that it opens the organization once more, to see what else is owed.
		support.Comes(t, "the night to wait for a place", func() (any, bool) { return nil, support.StandsIn(t.Name(), ".(*Turns).take", ".tellWaiting") })
		support.Comes(t, "the one that waits for a place to be closed", func() (any, bool) {
			f.later(f.now().Add(11 * time.Minute)) // each time: the night may have used one just now
			r.orgs.CloseIdle()
			now, _ := r.orgs.Count()
			return now, now == 1 // that of the visitors
		})
		stopsAt.Store(true)
		letGo()
		support.Within(t, support.Hangs, opening, "the night to have had a place")
		support.Comes(t, "the emails of the visitors", func() (any, bool) {
			got := len(f.emailsOut())
			return got, got == places*(lost+1)
		})
		letGo = visitorsTakeAll()
		goOn <- struct{}{}
		f.givesClaimsBack(0, lost+2, "m1")
	}
	f.sql(2, "UPDATE runs SET state = 'waits' WHERE kind = 'slack'")
	others := begins(func() { r.LookAtChanges(context.Background()) })
	support.Comes(t, "the other to be told while the first still waits", func() (any, bool) {
		all := f.asTold()
		return all, slices.Contains(all, byChat(2, "c1")[0])
	})
	if out, owed := went(); len(out) != 0 || len(owed) != 1 {
		t.Errorf("after %d places that were lost %q went out and %q is owed, so this tests nothing", times, out, owed)
	}
	letGo()
	note()
	support.Within(t, support.Hangs, others, "the end of the look")
	support.Within(t, support.Hangs, ended, "the end of the night")
	r.settled()
	if out, _ := went(); len(out) != 1 {
		t.Errorf("ORG-AC20 with a place left for it %q went out, want it once", out)
	}
	r.stops()
	f.countsEmails("PAY-AC18 then", 0, 1)
}

// TestMoreEmailsThanAreKeptGoOnceThereIsAPlace: so many are kept one by one, and more than that
// come while the main database is busy. All go once there is a place, each once, with no change and
// no night in between: also those that come while the ones before them are being told.
func TestMoreEmailsThanAreKeptGoOnceThereIsAPlace(t *testing.T) { // PAY-AC18, ORG-AC20, ORG-AC30, T31
	t.Parallel()
	const open, places = 4, 2
	for what, tc := range map[string]struct {
		keeps, messages, signUps int
		meanwhile                int // messages that come while one that was kept is handed over
	}{
		"messages":              {2, 7, 0, 0},
		"sign-ups after them":   {1, 3, 2, 0},
		"while one is told of":  {1, 3, 0, 4},
		"with none beyond them": {5, 7, 0, 0},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			f := newFolder(t, 1)
			f.sql(0, support.NoChat)
			f.hasEmails(0, 50)
			r := f.starts(setup{open: open, keeps: tc.keeps})
			letGo := dbfail.HoldTurn(t, f.file(-1))
			r.takesEveryPlace(0, places, tc.messages)
			for n := range tc.signUps {
				r.signsUp(0, fmt.Sprint("zz-", n))
				r.hasUnderWay(places)
			}
			if tc.meanwhile > 0 {
				kept := byEmail(0, f.list(0, "SELECT submission_id FROM runs WHERE kind = 'email' AND state = 'waits' AND claimed_until = ''"))[0] // the others have a place
				at, goOn := make(chan struct{}), make(chan struct{})
				goesOn := sync.OnceFunc(func() { close(goOn) })
				t.Cleanup(goesOn)
				f.answers(func(line string) error {
					if line == kept {
						close(at)
						<-goOn
					}
					return nil
				})
				letGo()
				support.Within(t, support.Hangs, at, "the one that was kept to be handed over")
				r.hasUnderWay(1)
				letGo = dbfail.HoldTurn(t, f.file(-1))
				r.takesEveryPlace(0, places+1, tc.meanwhile) // and the one that is handed over is under way too
				goesOn()
			}
			letGo()
			r.settled()
			want := tc.messages + tc.signUps + tc.meanwhile
			got := f.emailsOut()
			slices.Sort(got)
			if once := slices.Compact(slices.Clone(got)); len(got) != want || len(once) != want {
				t.Errorf("PAY-AC18, ORG-AC20 with %d kept, %d emails went out, %d of them different, want %d, each once", tc.keeps, len(got), len(once), want)
			}
			r.stops()
			f.countsEmails("PAY-AC18 then", 0, want)
		})
	}
}

// TestTheOldestThatWaitForAPlaceHaveTheLastEmailsOfTheMonth: fewer are left than wait to be
// counted. One that was held and is given back last is older than those that came since.
func TestTheOldestThatWaitForAPlaceHaveTheLastEmailsOfTheMonth(t *testing.T) { // PAY-AC18, ORG-AC20, T31
	t.Parallel()
	const open, places, waits, left = 4, 2, 12, 3 // so many that they are in order by chance never
	for what, givesBack := range map[string]bool{"as they came": false, "with one that is given back": true} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			f := newFolder(t, 1)
			f.sql(0, support.NoChat)
			f.holds(0, f.now(), store.Allow(f.now(), 99, 99, theirDays), "h1")
			f.sql(0, "UPDATE submissions SET created_at = replace(created_at, '2027', '2026')") // a page has the clock of the computer
			f.notesClaimsBack(0, "submissions")
			f.hasEmails(0, places+left)
			r := f.starts(setup{open: open})
			letGo := r.standInEveryPlace(0, places)
			for range waits - 1 {
				r.writesIn(0, "zz-new")
				r.hasUnderWay(places)
			}
			if givesBack {
				r.meets(0, "/picked", url.Values{"do": {"restore"}, "ids": {"h1"}})
				f.givesClaimsBack(0, 1, "h1") // its email begins after the page is answered
				r.hasUnderWay(places)
			}
			waiting := strings.Split(f.list(0, "SELECT s.id FROM submissions s JOIN runs r ON r.submission_id = s.id WHERE r.kind = 'email' AND r.state = 'waits' AND r.claimed_until = '' ORDER BY s.created_at, s.rowid"), ", ")
			if len(waiting) < waits || givesBack != (waiting[0] == "h1") {
				t.Fatalf("%q wait for a place, so this tests nothing", waiting)
			}
			letGo()
			r.settled()
			var got []string
			for _, line := range f.emailsOut() {
				if id := strings.TrimPrefix(line, "email 0@people.example "); slices.Contains(waiting, id) {
					got = append(got, id)
				}
			}
			slices.SortFunc(got, func(a, b string) int { return slices.Index(waiting, a) - slices.Index(waiting, b) })
			f.is("PAY-AC18 the last emails of the month went out about", fmt.Sprint(got), fmt.Sprint(waiting[:left]))
			r.stops()
			f.countsEmails("PAY-AC18 then", 0, places+left)
		})
	}
}

// TestAWaitlistsEmailWithoutAPlaceOpensNothingToTellOfMessages: it is noted that it is due, and
// whoever looks for those opens the organization for it. Meanwhile it is closed, and has no
// message to tell of.
func TestAWaitlistsEmailWithoutAPlaceOpensNothingToTellOfMessages(t *testing.T) { // PAY-R18, ORG-AC30
	t.Parallel()
	const open, messages, people = 4, 3, 3 // two places to count
	f := newFolder(t, 2)
	f.sql(0, support.NoChat)
	f.writes(1, people)
	f.sql(1, "UPDATE waitlist_entries SET confirm_owed = 0")
	f.due(f.now(), 1)
	r := f.starts(setup{open: open})
	letGo := dbfail.HoldTurn(t, f.file(-1))
	r.takesEveryPlace(0, open/2, messages)
	r.SendMail(context.Background())
	f.is("ORG-AC30 with one that has an email to its list, opened were", r.opened(), "0x1 1x1")
	f.later(f.now().Add(time.Hour))
	support.Comes(t, "the one that may not send to be closed", func() (any, bool) {
		r.orgs.CloseIdle()
		now, _ := r.orgs.Count()
		return now, now == 1
	})
	letGo()
	r.settled()
	f.is("ORG-AC30 once there is a place to count again, opened were", r.opened(), "0x1 1x1")
	r.sends(messages + people)
	for _, line := range newsOf(1, people) {
		if n := strings.Count(strings.Join(f.emailsOut(), "\n"), line); n != 1 {
			t.Errorf("PAY-R18 %q went out %d times, want once", line, n)
		}
	}
	r.stops()
}

// TestOfThoseThatCameInOneSecondTheFirstHasTheLastEmail: the time of a message says no more than the
// second, so among these it can't say which came first. The ids go against the order.
func TestOfThoseThatCameInOneSecondTheFirstHasTheLastEmail(t *testing.T) { // PAY-AC18, ORG-AC21
	t.Parallel()
	const places = 2
	ids := []string{"hm", "hz", "ha", "hk", "hx", "hb", "hp"}
	f := newFolder(t, 1)
	f.sql(0, support.NoChat)
	f.holds(0, f.now().Add(-time.Hour), store.Allow(f.now(), 99, 99, theirDays), ids...)
	f.sql(0, "UPDATE submissions SET created_at = replace(created_at, '2027', '2026')") // a page has the clock of the computer
	f.is("PAY-AC18 of messages of one second there are", f.list(0, "SELECT count(*) FROM submissions GROUP BY created_at"), fmt.Sprint(len(ids)))
	f.notesClaimsBack(0, "submissions")
	f.hasEmails(0, places+1)
	r := f.starts(setup{open: 2 * places})
	letGo := r.standInEveryPlace(0, places)
	for _, id := range ids {
		r.meets(0, "/picked", url.Values{"do": {"restore"}, "ids": {id}})
		f.givesClaimsBack(0, 1, id) // its email begins after the page is answered
		r.hasUnderWay(places)       // and that it found no place is noted before the next one comes
	}
	f.is("PAY-AC18 of those given back there wait", f.list(0, "SELECT count(*) FROM runs WHERE kind = 'email' AND state = 'waits' AND claimed_until = '' AND submission_id LIKE 'h%'"), fmt.Sprint(len(ids)))
	letGo()
	r.settled()
	var got []string
	for _, line := range f.emailsOut() {
		if id := strings.TrimPrefix(line, "email 0@people.example "); slices.Contains(ids, id) {
			got = append(got, id)
		}
	}
	f.is("PAY-AC18 the last email of the month went out about", fmt.Sprint(got), fmt.Sprint(ids[:1]))
}
