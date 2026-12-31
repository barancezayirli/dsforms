package main

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
)

// A confirmation that an install owes (T40 of phase 4, its review): it goes out in the round in which
// the steps that are due are tried, and at a start. Once, and never again where it may have arrived.
// The hosted service has had this since before (hosted_leave_test.go).

// thanks is who sends the confirmations of an install, with no mail server: nobody waits, and the
// clock of a test can stand. says is what it answers for the nth one to somebody.
type thanks struct {
	sync.Mutex
	asked map[string]int
	feet  map[string]string // of the newest to somebody: "<who sends it>|<the postal address>"
	bad   []string          // those without a way out
	says  func(to string, n int) error
}

func (k *thanks) SendLetter(to, _ string, l letter.Letter) error {
	k.Lock()
	defer k.Unlock()
	if k.asked == nil {
		k.asked, k.feet = map[string]int{}, map[string]string{}
	}
	to = strings.ToLower(to)
	k.asked[to]++
	k.feet[to] = l.Organization + "|" + l.Postal
	if !strings.Contains(l.Leave, "/leave/") {
		k.bad = append(k.bad, to)
	}
	if k.says == nil {
		return nil
	}
	return k.says(to, k.asked[to])
}

// went fails unless these were asked for so often, and nobody else, each with its way out.
func (k *thanks) went(t *testing.T, item string, want map[string]int) {
	t.Helper()
	k.Lock()
	defer k.Unlock()
	if !maps.Equal(k.asked, want) || len(k.bad) > 0 {
		t.Errorf("%s the confirmations are %v, want %v; without a way out: %q", item, k.asked, want, k.bad)
	}
}

func (k *thanks) count(to string) int {
	k.Lock()
	defer k.Unlock()
	return k.asked[to]
}

// thanking is an install at a data file, with the lists w1, w2 and so on, which confirm.
func thanking(t *testing.T, path string, lists int, k *thanks) (http.Handler, *store.Store) {
	t.Helper()
	r, s := withItsRounds(t, serverDeps{confirms: k, cfg: config.Config{DBPath: path, RateBurst: 100000, RatePerMinute: 100000}})
	for n := range lists {
		if err := s.CreateWaitlist(store.Waitlist{ID: fmt.Sprint("w", n+1), Name: "Workshop places", ConfirmSubject: "You are in", ConfirmBody: "Thank you."}); err != nil {
			t.Fatal(err)
		}
	}
	return r, s
}

const (
	noKeyIsStored = "CREATE TRIGGER zz BEFORE UPDATE OF leave_key ON waitlist_entries BEGIN SELECT RAISE(ABORT, 'zz-busy'); END"
	owedNow       = "SELECT count(*) FROM waitlist_entries WHERE confirm_owed = 1"
)

// mayBeThere is what a sender answers when the mail server had all of an email and said nothing.
type mayBeThere struct{}

func (mayBeThere) Error() string       { return "zz-no answer" }
func (mayBeThere) Unconfirmed() string { return "zz-no answer" }

// TestAnInstallSendsTheConfirmationsItOwes: their links could not be stored at the sign-up. They go
// with the next round, by themselves, to whoever is still on the list.
func TestAnInstallSendsTheConfirmationsItOwes(t *testing.T) { // ACT-R20, ACT-AC45, E53
	t.Parallel()
	onAClockThatStands(t, func(t *testing.T) {
		k := &thanks{says: func(to string, n int) error {
			switch {
			case to == "refused-once@example.com" && n == 1, to == "refused@example.com":
				return errors.New("451 zz-try again later")
			case to == "may-be-there@example.com":
				return mayBeThere{}
			}
			return nil
		}}
		r, s := thanking(t, "", 2, k)
		if _, err := s.DB().Exec(noKeyIsStored); err != nil {
			t.Fatal(err)
		}
		for n, who := range []string{"ada", "leaves", "refused-once", "refused", "may-be-there", "ben"} {
			if a := writes(t, r, n, "/w/w1", asJSON, url.Values{"email": {who + "@example.com"}}.Encode()); a.status != http.StatusOK {
				t.Fatalf("the sign-up is answered %d", a.status)
			}
		}
		if a := writes(t, r, 9, "/w/w2", asJSON, "email=nothing-to-say@example.com"); a.status != http.StatusOK {
			t.Fatalf("the sign-up is answered %d", a.status)
		}
		time.Sleep(time.Second) // what was begun beside the answers is over
		k.went(t, "ACT-R20 while no link can be stored", nil)
		for _, query := range []string{"DROP TRIGGER zz", "UPDATE waitlists SET confirm_subject = '', confirm_body = '' WHERE id = 'w2'"} {
			if _, err := s.DB().Exec(query); err != nil {
				t.Fatal(err)
			}
		}
		leavesByMail(t, "ACT-AC45", r, leaveLink(t, s, "w1", "leaves@example.com"))

		time.Sleep(time.Minute)
		for _, who := range []string{"ada@example.com", "ben@example.com", "may-be-there@example.com"} {
			if n := k.count(who); n != 1 {
				t.Errorf("ACT-R20 a minute later %s has %d confirmations, want the one that was owed", who, n)
			}
		}
		time.Sleep(24 * time.Hour)
		k.went(t, "ACT-R20 a day later", map[string]int{"ada@example.com": 1, "ben@example.com": 1, "may-be-there@example.com": 1,
			"refused-once@example.com": 2, "refused@example.com": store.SendTries})
		if n := value(t, s.DB(), owedNow); n != "0" {
			t.Errorf("ACT-R20 a day later %s confirmations are still owed", n)
		}
	})
}

// TestAnInstallSendsWhatItOwesAtOnceAfterAStart, however many those are, and a second start sends
// none again.
func TestAnInstallSendsWhatItOwesAtOnceAfterAStart(t *testing.T) { // ACT-R20
	t.Parallel()
	onAClockThatStands(t, func(t *testing.T) {
		path, k, want := filepath.Join(t.TempDir(), "own.db"), &thanks{}, map[string]int{}
		s := installAt(t, path)
		if err := s.CreateWaitlist(store.Waitlist{ID: "w1", Name: "Workshop places", ConfirmSubject: "You are in", ConfirmBody: "Thank you."}); err != nil {
			t.Fatal(err)
		}
		for n := range 2*store.Piece + 1 {
			who := fmt.Sprintf("n%d@example.com", n)
			if _, err := s.TakeEntry(store.WaitlistEntry{ID: who, WaitlistID: "w1", Email: who}, store.NoLimit()); err != nil {
				t.Fatal(err)
			}
			want[who] = 1
		}
		if _, err := s.DB().Exec("UPDATE waitlist_entries SET confirm_owed = 1"); err != nil {
			t.Fatal(err)
		}
		if err := s.Close(); err != nil {
			t.Fatal(err)
		}
		for _, when := range []string{"after a start", "after one more"} {
			_, s := thanking(t, path, 0, k)
			time.Sleep(time.Second)
			k.went(t, "ACT-R20 "+when, want)
			if n := value(t, s.DB(), owedNow); n != "0" {
				t.Errorf("ACT-R20 %s %s confirmations are still owed", when, n)
			}
		}
	})
}

// TestNobodyGetsAnOwedConfirmationTwiceHoweverTheProgramEnds: it is killed or stopped in order as
// the second of three is with the mail server, which has it or has not yet said a word.
func TestNobodyGetsAnOwedConfirmationTwiceHoweverTheProgramEnds(t *testing.T) { // ACT-R20, F7
	t.Parallel()
	const first, second, third = "p1@example.com", "p2@example.com", "p3@example.com"
	for when, at := range map[string]string{"before a word was said": "", "before it had answered": "."} {
		for how, killed := range map[string]bool{"killed": true, "stopped": false} {
			t.Run(how+" "+when, func(t *testing.T) {
				t.Parallel()
				p := installed(t, cutting)
				p.sql(t, "INSERT INTO waitlists (id, name, confirm_subject, confirm_body) VALUES ('wl', 'Places', 'You are in', 'Thank you.')",
					`WITH RECURSIVE i(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM i WHERE n < 3)
					INSERT INTO waitlist_entries (id, waitlist_id, email, data, ip, confirm_owed) SELECT 'e' || n, 'wl', 'p' || n || '@example.com', '{}', '', 1 FROM i`)
				box, reached := silentFrom(t, at)
				p.last = mailingBy(box)
				site := p.start(t)
				p.until(t, "the second confirmation to be that far", func() (bool, string) { return reached(), fmt.Sprint(len(box.Got()), " arrived") })
				if killed {
					p.stop()
					// Whoever was at it when it was killed has it for some time, which is over.
					p.sql(t, "UPDATE waitlist_entries SET sending_until = datetime('now', '-1 second') WHERE sending_until <> ''")
				} else {
					p.stops(t, site, syscall.SIGTERM)
					p.ends(t)
				}

				after := postbox.Open(t)
				p.path, p.last = patient.path(t), mailingBy(after)
				site = p.start(t)
				db := openRead(t, p.data(newData))
				p.until(t, "no confirmation to be owed", func() (bool, string) {
					n := value(t, db, owedNow)
					return n == "0", n + " are"
				})
				db.Close()
				p.stops(t, site, syscall.SIGTERM)
				p.endsWithAllDone(t)

				had := map[string]int{}
				for _, m := range slices.Concat(box.Got(), box.Held(), after.Got()) {
					had[m.To[0]]++
				}
				// Of one that was killed before a word was said nobody knows that it did not arrive.
				unknown := killed && at == "" && had[second] == 0
				if had[first] != 1 || had[third] != 1 || had[second] != 1 && !unknown {
					t.Errorf("ACT-R20 the confirmations are %v, want one for each of the three", had)
				}
			})
		}
	}
}

// TestAStopLosesNoFirstConfirmation: somebody has just signed up, and the install is stopped in order
// while their confirmation is on its way. What was not handed over is owed, and goes once after the
// start. What the mail server has may have arrived, and does not go again.
func TestAStopLosesNoFirstConfirmation(t *testing.T) { // ACT-R20, F7
	t.Parallel()
	const who, marker = "hannah@example.com", "marker@example.com"
	for when, tc := range map[string]struct {
		at   string
		owed string // after the stop
	}{
		"before a word was said":  {"", "1"},
		"before it had the email": {"RCPT", "1"},
		"before it had answered":  {".", "0"},
	} {
		t.Run(when, func(t *testing.T) {
			t.Parallel()
			var reached atomic.Bool
			says := func(step string) string {
				if step != tc.at {
					return ""
				}
				reached.Store(true)
				return "hold"
			}
			box := postbox.Start(t, &postbox.Box{Step: says, Answer: func(postbox.Mail) string { return says(".") }})
			p := installed(t, cutting)
			p.sql(t, "INSERT INTO waitlists (id, name, confirm_subject, confirm_body) VALUES ('wl', 'Places', 'You are in', 'Thank you.')")
			p.last = mailingBy(box)
			site := p.start(t)
			if a := sends(site, "/w/wl", 1, url.Values{"email": {who}}); a.err != nil || a.status != http.StatusOK {
				t.Fatalf("the sign-up: %+v", a)
			}
			p.until(t, "the confirmation to be that far", func() (bool, string) { return reached.Load(), "not yet" })
			p.stops(t, site, syscall.SIGTERM)
			p.ends(t)
			if got := p.rows(t, "SELECT confirm_owed FROM waitlist_entries"); !slices.Equal(got, []string{tc.owed}) {
				t.Fatalf("ACT-R20 after the stop the sign-up has confirm_owed %q, want %s", got, tc.owed)
			}

			// One that is owed and comes after it in the list: once that has gone, the round was at both.
			p.sql(t, "INSERT INTO waitlist_entries (id, waitlist_id, email, data, ip, confirm_owed) VALUES ('marker', 'wl', '"+marker+"', '{}', '', 1)")
			after := postbox.Open(t)
			p.path, p.last = patient.path(t), mailingBy(after)
			site = p.start(t)
			db := openRead(t, p.data(newData))
			p.until(t, "no confirmation to be owed", func() (bool, string) {
				n := value(t, db, owedNow)
				return n == "0", n + " are"
			})
			db.Close()
			p.stops(t, site, syscall.SIGTERM)
			p.endsWithAllDone(t)
			had := map[string]int{}
			for _, m := range slices.Concat(box.Got(), box.Held(), after.Got()) {
				had[m.To[0]]++
			}
			if want := map[string]int{who: 1, marker: 1}; !maps.Equal(had, want) {
				t.Errorf("ACT-R20 the confirmations are %v, want %v", had, want)
			}
		})
	}
}

// TestASignUpDuringARoundIsConfirmedOnce: the round is at one that is owed, and slow, as others sign
// up and one more that is owed is found by the next.
func TestASignUpDuringARoundIsConfirmedOnce(t *testing.T) { // ACT-R20
	t.Parallel()
	onAClockThatStands(t, func(t *testing.T) {
		var slow atomic.Bool
		k := &thanks{}
		k.says = func(to string, _ int) error {
			if to == "slow@example.com" && slow.CompareAndSwap(false, true) {
				k.Unlock() // the others go on meanwhile
				time.Sleep(5 * time.Minute)
				k.Lock()
			}
			return nil
		}
		r, s := thanking(t, "", 1, k)
		joins := func(n int, who string) {
			t.Helper()
			if a := writes(t, r, n, "/w/w1", asJSON, "email="+who); a.status != http.StatusOK {
				t.Fatalf("the sign-up is answered %d", a.status)
			}
			time.Sleep(time.Second)
		}
		if _, err := s.DB().Exec(noKeyIsStored); err != nil {
			t.Fatal(err)
		}
		joins(1, "slow@example.com")
		joins(2, "owed@example.com")
		if _, err := s.DB().Exec("DROP TRIGGER zz"); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Minute)
		if !slow.Load() {
			t.Errorf("ACT-R20 a minute later the first that is owed has not been begun")
		}
		joins(3, "new@example.com")
		time.Sleep(time.Hour)
		k.went(t, "ACT-R20", map[string]int{"slow@example.com": 1, "owed@example.com": 1, "new@example.com": 1})
	})
}
