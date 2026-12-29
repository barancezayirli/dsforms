package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/textproto"
	"net/url"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
)

// What became of a confirmation that an install owes can't be written, or the mail server is away for
// longer (T40 of phase 4, the second look: D1 and D2). The hosted service's are in
// internal/hosted/confirm_noted_test.go, and who sends them is in leave_owed_test.go.

const (
	adaO, benO = "ada@example.com", "ben@example.com"
	// someHours is longer than all the tries of a confirmation and the claims on them.
	someHours = 3 * time.Hour
	// adasIsNotWritten keeps anything from saying that ada is owed nothing more.
	adasIsNotWritten = "CREATE TRIGGER zz BEFORE UPDATE OF confirm_owed ON waitlist_entries WHEN OLD.id = 'ada' AND NEW.confirm_owed = 0 BEGIN SELECT RAISE(ABORT, 'zz-full'); END"
)

// owing is a data file with a list on which ada and ben, in this order, are owed a confirmation.
func owing(t *testing.T, more ...string) (path string) {
	t.Helper()
	path = filepath.Join(t.TempDir(), "own.db")
	s := installAt(t, path)
	if err := s.CreateWaitlist(store.Waitlist{ID: "w1", Name: "Workshop places", ConfirmSubject: "You are in", ConfirmBody: "Thank you."}); err != nil {
		t.Fatal(err)
	}
	does(t, s, append([]string{"INSERT INTO waitlist_entries (id, waitlist_id, email, data, ip, confirm_owed) VALUES " +
		"('ada', 'w1', '" + adaO + "', '{}', '', 1), ('ben', 'w1', '" + benO + "', '{}', '', 1)"}, more...)...)
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func does(t *testing.T, s *store.Store, queries ...string) {
	t.Helper()
	for _, query := range queries {
		if _, err := s.DB().Exec(query); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
}

// startsOn is a start of an install at a data file. ends stops it in order, to the end of a stop, and fails
// where anything is under way a second later.
func startsOn(t *testing.T, path string, k *thanks) (r http.Handler, s *store.Store, ends func()) {
	t.Helper()
	work := new(underway.Work)
	t.Cleanup(work.Stop)
	sending, cut := context.WithCancel(context.Background())
	t.Cleanup(cut)
	r, s = withItsRounds(t, serverDeps{confirms: k, work: work, sending: sending, cfg: config.Config{DBPath: path, RateBurst: 100000, RatePerMinute: 100000}})
	return r, s, func() {
		t.Helper()
		work.Stop()
		cut()
		time.Sleep(time.Second)
		now, cancel := context.WithCancel(context.Background())
		cancel()
		if left := work.Wait(now); len(left) > 0 {
			t.Errorf("E5 a second after the end of a stop there is under way: %v", left)
		}
	}
}

// handedOver returns as ada's confirmation has been handed over for the first time.
func handedOver(t *testing.T, k *thanks) {
	t.Helper()
	for range 600 {
		if k.count(adaO) > 0 {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("a minute after the start ada's confirmation was not handed over")
}

// TestAnInstallSendsAConfirmationOnceHoweverItsNoteFails: it went out, or was refused for good, and that
// can't be written at first. It is written as long as the claim lasts, as what came of a step is. Where
// it never can be, the claim ends, and each of the few tries there are was one.
func TestAnInstallSendsAConfirmationOnceHoweverItsNoteFails(t *testing.T) { // D1; ACT-R20, ACT-AC14, E5
	t.Parallel()
	for name, says := range map[string]func(string, int) error{
		"it was sent":             nil,
		"it may have been sent":   func(string, int) error { return mayBeThere{} },
		"it was refused for good": func(string, int) error { return saysOf["550"].err },
	} {
		for _, held := range []time.Duration{time.Millisecond, 5 * time.Second, 9 * time.Minute} {
			t.Run(fmt.Sprintf("%s, and it fails for %v", name, held), func(t *testing.T) {
				t.Parallel()
				onAClockThatStands(t, func(t *testing.T) {
					k := &thanks{says: says}
					_, s, _ := startsOn(t, owing(t, adasIsNotWritten), k)
					handedOver(t, k)
					time.Sleep(held)
					does(t, s, "DROP TRIGGER zz")
					time.Sleep(store.SendingFor - held)
					if n := value(t, s.DB(), owedNow); n != "0" {
						t.Errorf("D1 when the claim ends %s confirmations are still owed", n)
					}
					time.Sleep(someHours)
					k.went(t, "D1 hours later", map[string]int{adaO: 1, benO: 1})
				})
			})
		}
		t.Run(name+", and it fails for good", func(t *testing.T) {
			t.Parallel()
			onAClockThatStands(t, func(t *testing.T) {
				k := &thanks{says: says}
				startsOn(t, owing(t, adasIsNotWritten), k)
				handedOver(t, k)
				time.Sleep(store.SendingFor - time.Minute)
				if n := k.count(adaO); n != 1 {
					t.Errorf("D1 while the claim lasts it was handed over %d times, want once", n)
				}
				time.Sleep(someHours)
				if n := k.count(adaO); n > store.SendTries {
					t.Errorf("D1 in some hours it was handed over %d times, want no more than the %d tries there are", n, store.SendTries)
				}
				if n := k.count(benO); n != 1 {
					t.Errorf("D1 the one after it was handed over %d times, want once", n)
				}
			})
		})
		t.Run(name+", and the program stops", func(t *testing.T) {
			t.Parallel()
			onAClockThatStands(t, func(t *testing.T) {
				k, path := &thanks{says: says}, owing(t, adasIsNotWritten)
				_, s, ends := startsOn(t, path, k)
				handedOver(t, k)
				time.Sleep(2 * time.Minute)
				ends()
				does(t, s, "DROP TRIGGER zz")
				startsOn(t, path, k)
				time.Sleep(someHours)
				k.went(t, "D1 hours after the next start", map[string]int{adaO: 1, benO: 1})
			})
		})
	}
}

// TestNoOwedConfirmationGoesBeforeItIsSettledWhichMayHaveArrived: ada's was with the mail server as the
// install was killed, and at the start that can't be written. Who signs up meanwhile has theirs at once.
func TestNoOwedConfirmationGoesBeforeItIsSettledWhichMayHaveArrived(t *testing.T) { // D1; ACT-R20, F7
	t.Parallel()
	for _, held := range []time.Duration{0, 5 * time.Second, 5 * time.Minute, time.Hour} {
		t.Run(fmt.Sprintf("it fails for %v", held), func(t *testing.T) {
			t.Parallel()
			onAClockThatStands(t, func(t *testing.T) {
				path := owing(t)
				s := installAt(t, path)
				if _, mine, err := s.ClaimEntry("ada", time.Now(), store.SendTries); err != nil || !mine {
					t.Fatalf("ada's is claimed: %v, %v", mine, err)
				}
				does(t, s, adasIsNotWritten)
				if err := s.Close(); err != nil {
					t.Fatal(err)
				}
				k := &thanks{}
				r, s, _ := startsOn(t, path, k)
				if a := writes(t, r, 1, "/w/w1", asJSON, url.Values{"email": {"new@example.com"}}.Encode()); a.status != http.StatusOK {
					t.Fatalf("the sign-up is answered %d", a.status)
				}
				time.Sleep(held)
				if held > 0 {
					k.went(t, "D1 while it can't be settled", map[string]int{"new@example.com": 1})
				}
				does(t, s, "DROP TRIGGER zz")
				time.Sleep(2 * time.Minute)
				want := map[string]int{"new@example.com": 1, benO: 1}
				k.went(t, "D1 two minutes after it can be", want)
				time.Sleep(someHours)
				k.went(t, "D1 hours later", want)
				if n := value(t, s.DB(), owedNow); n != "0" {
					t.Errorf("D1 hours later %s confirmations are still owed", n)
				}
			})
		})
	}
}

// away is a mail server that nobody reaches for so long, and when it was asked for ada's.
func away(k *thanks, long time.Duration) (at func() []time.Duration) {
	began, all := time.Now(), []time.Duration{}
	k.says = func(to string, _ int) error {
		since := time.Since(began)
		if to == adaO {
			all = append(all, since)
		}
		if since < long {
			return errors.New("connection refused")
		}
		return nil
	}
	return func() []time.Duration {
		k.Lock()
		defer k.Unlock()
		return all
	}
}

// TestAnInstallWaitsLongerBeforeEachTryOfAConfirmation: as long as a step does, so a mail server that
// comes up after the install loses nothing.
func TestAnInstallWaitsLongerBeforeEachTryOfAConfirmation(t *testing.T) { // D2; ACT-R20, ACT-AC12
	t.Parallel()
	after := []time.Duration{0, time.Minute, 10 * time.Minute} // the times of a step (ACT-AC12)
	for name, tc := range map[string]struct {
		away  time.Duration
		tries int
	}{
		"it answers":           {0, 1},
		"away for a minute":    {time.Minute, 2},
		"away for ten minutes": {10 * time.Minute, 3},
		"away for longer":      {2 * someHours, store.SendTries},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			onAClockThatStands(t, func(t *testing.T) {
				k := &thanks{}
				path := owing(t)
				at := away(k, tc.away)
				_, s, _ := startsOn(t, path, k)
				time.Sleep(someHours)
				got := at()
				if len(got) != tc.tries {
					t.Errorf("D2 it was tried %d times, want %d: %v", len(got), tc.tries, got)
				}
				last := time.Duration(0)
				for i, one := range got[:min(len(got), len(after))] {
					if late := one - last - after[i]; late < 0 || late > time.Minute {
						t.Errorf("D2 try %d was %v after the one before, want %v and at most a minute more", i+1, one-last, after[i])
					}
					last = one
				}
				if n := value(t, s.DB(), owedNow); n != "0" {
					t.Errorf("D2 hours later %s confirmations are still owed", n)
				}
			})
		})
	}
}

// TestAStartBetweenTwoTriesLosesNoConfirmation: one that waits for its next try was refused, so it is not one
// that may have arrived.
func TestAStartBetweenTwoTriesLosesNoConfirmation(t *testing.T) { // D2 with D1; ACT-R20
	t.Parallel()
	onAClockThatStands(t, func(t *testing.T) {
		k, path := &thanks{}, owing(t)
		at := away(k, 70*time.Second)
		_, _, ends := startsOn(t, path, k)
		time.Sleep(30 * time.Second)
		if got := at(); len(got) != 1 {
			t.Errorf("D2 half a minute after the start it was tried at %v, want once", got)
		}
		ends()
		_, s, _ := startsOn(t, path, k)
		time.Sleep(someHours)
		if n := len(at()); n < 2 || n > store.SendTries {
			t.Errorf("D2 it was tried %d times, want until it went out, and at most %d", n, store.SendTries)
		}
		if got := at(); len(got) > 0 && got[len(got)-1] < 70*time.Second {
			t.Errorf("D2 the last try was at %v, as the mail server was still away", got[len(got)-1])
		}
		if n := value(t, s.DB(), owedNow); n != "0" {
			t.Errorf("D2 hours later %s confirmations are still owed", n)
		}
	})
}

// saysOf is what a send answers by what the mail server says to it, as internal/mail puts it, and how often a
// confirmation is handed over: where the answer stays the same, and where it is taken from half a minute on.
var saysOf = map[string]struct {
	err         error
	stays, back int
}{
	"451":                           {fmt.Errorf("the mail server refused the email: %w", &textproto.Error{Code: 451, Msg: "zz-later"}), store.SendTries, 2},
	"550":                           {fmt.Errorf("the mail server refused the email: %w", &textproto.Error{Code: 550, Msg: "zz-nobody"}), 1, 1},
	"no connection":                 {fmt.Errorf("connect: %w", syscall.ECONNREFUSED), store.SendTries, 2},
	"cut off after the whole email": {mayBeThere{}, 1, 1},
}

// TestAFirstConfirmationThatIsNotTakenIsOwed: somebody has just signed up. What may be taken later goes
// again, by the times of those that are owed and no more often in all; what no try will change, or what
// may have arrived, does not. A kill between two tries changes nothing of that.
func TestAFirstConfirmationThatIsNotTakenIsOwed(t *testing.T) { // F1; ACT-R20, ACT-AC12, E4, E5
	t.Parallel()
	const soon = 30 * time.Second
	for what, tc := range saysOf {
		for _, stays := range []bool{true, false} {
			for _, killed := range []bool{false, true} {
				name, want := what+", then it is taken", tc.back
				if stays {
					name, want = what+", each time", tc.stays
				}
				if killed {
					name += ", and it is killed between"
				}
				t.Run(name, func(t *testing.T) {
					t.Parallel()
					onAClockThatStands(t, func(t *testing.T) {
						began, k, path := time.Now(), &thanks{}, owing(t, "DELETE FROM waitlist_entries")
						var at []time.Duration
						k.says = func(string, int) error {
							at = append(at, time.Since(began))
							if stays || time.Since(began) < soon {
								return tc.err
							}
							return nil
						}
						r, s, ends := startsOn(t, path, k)
						if a := writes(t, r, 1, "/w/w1", asJSON, url.Values{"email": {adaO}}.Encode()); a.status != http.StatusOK {
							t.Fatalf("the sign-up is answered %d", a.status)
						}
						time.Sleep(soon)
						if killed { // the file as it is now is what a kill leaves
							left := filepath.Join(t.TempDir(), "own.db")
							does(t, s, "VACUUM INTO '"+left+"'")
							ends()
							_, s, _ = startsOn(t, left, k)
						}
						time.Sleep(someHours)
						k.went(t, "F1 of a first confirmation", map[string]int{adaO: want})
						if n := value(t, s.DB(), owedNow); n != "0" {
							t.Errorf("F1 hours later %s confirmations are still owed", n)
						}
						k.Lock()
						defer k.Unlock()
						for i := 1; i < len(at) && !killed; i++ {
							if wait, after := at[i]-at[i-1], []time.Duration{time.Minute, 10 * time.Minute}[min(i, 2)-1]; wait < after || wait > after+time.Minute {
								t.Errorf("F1 try %d was %v after the one before, want %v and at most a minute more", i+1, wait, after)
							}
						}
					})
				})
			}
		}
	}
}

// TestWhoIsBackHasTheTriesOfOneSignUp: how often the confirmation of an earlier sign-up failed takes no try
// from this one, and gives it none. That is so where the mail server doesn't take the first one, and where
// it is owed before anything was handed over.
func TestWhoIsBackHasTheTriesOfOneSignUp(t *testing.T) { // F1; ACT-R20, ACT-AC12, ACT-AC46
	t.Parallel()
	for earlier := range store.SendTries + 1 {
		for _, noLink := range []bool{false, true} {
			t.Run(fmt.Sprintf("after %d that failed, and its link can't be stored at first: %v", earlier, noLink), func(t *testing.T) {
				t.Parallel()
				onAClockThatStands(t, func(t *testing.T) {
					k := &thanks{says: func(string, int) error { return saysOf["451"].err }}
					more := []string{fmt.Sprintf("UPDATE waitlist_entries SET confirm_owed = 0, left_at = '2020-01-02 03:04:05', send_tries = %d WHERE id = 'ada'", earlier), "DELETE FROM waitlist_entries WHERE id = 'ben'"}
					if noLink {
						more = append(more, noKeyIsStored)
					}
					r, s, _ := startsOn(t, owing(t, more...), k)
					if a := writes(t, r, 1, "/w/w1", asJSON, url.Values{"email": {adaO}}.Encode()); a.status != http.StatusOK {
						t.Fatalf("the sign-up is answered %d", a.status)
					}
					time.Sleep(time.Second)
					if noLink {
						k.went(t, "F1 while no link can be stored", nil)
						does(t, s, "DROP TRIGGER zz")
					}
					time.Sleep(someHours)
					k.went(t, "F1 of who is back", map[string]int{adaO: store.SendTries})
					if n := value(t, s.DB(), owedNow); n != "0" {
						t.Errorf("F1 hours later %s confirmations are still owed", n)
					}
				})
			})
		}
	}
}

// TestWhatIsOwedGoesAgainOnlyWhereItMayBeTaken: a clear no ends it at the first try, as it ends a step.
func TestWhatIsOwedGoesAgainOnlyWhereItMayBeTaken(t *testing.T) { // F1; ACT-R20, E4
	t.Parallel()
	for what, tc := range saysOf {
		for name, stays := range map[string]bool{what + ", each time": true, what + ", then it is taken": false} {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				onAClockThatStands(t, func(t *testing.T) {
					k := &thanks{says: func(to string, n int) error {
						if to == adaO && (n == 1 || stays) {
							return tc.err
						}
						return nil
					}}
					_, s, _ := startsOn(t, owing(t), k)
					time.Sleep(someHours)
					want := tc.back
					if stays {
						want = tc.stays
					}
					k.went(t, "F1 of one that is owed", map[string]int{adaO: want, benO: 1})
					if n := value(t, s.DB(), owedNow); n != "0" {
						t.Errorf("F1 hours later %s confirmations are still owed", n)
					}
				})
			})
		}
	}
}
