package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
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
	r, s = routerWith(t, serverDeps{confirms: k, work: work, sending: sending, cfg: config.Config{DBPath: path, RateBurst: 100000, RatePerMinute: 100000}})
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

// TestAnInstallSendsAConfirmationOnceHoweverItsNoteFails: it went out, and that can't be written at
// first. It is written as long as the claim lasts, as what came of a step is. Where it never can be, the
// claim ends, and each of the few tries there are was one.
func TestAnInstallSendsAConfirmationOnceHoweverItsNoteFails(t *testing.T) { // D1; ACT-R20, ACT-AC14, E5
	t.Parallel()
	for name, says := range map[string]func(string, int) error{
		"it was sent":           nil,
		"it may have been sent": func(string, int) error { return mayBeThere{} },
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
