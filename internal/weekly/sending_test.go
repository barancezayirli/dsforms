package weekly_test

import (
	"fmt"
	"math/rand/v2"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/weekly"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// When an install sends its usage data, and when not (T70 of phase 6; LCH-R8, LCH-R16, LCH-AC8, E18): the sender on real data, with
// the service as one address of a network in memory. What is expected comes from E18 and from what was decided for the task:
// with the next look by the hour, then once a week, a day after one that wasn't taken, and never while it is off.

// ---- off ----

// TestAnInstallThatIsOffAsksNobodyForAYear: no connection, and no name that is looked up.
func TestAnInstallThatIsOffAsksNobodyForAYear(t *testing.T) { // LCH-R16, LCH-R8, E18
	t.Parallel()
	for what, before := range map[string]func(in *install){
		"as it was made": func(*install) {},
		"after it was on": func(in *install) {
			in.turns(true)
			support.Passes(hour)
			in.turns(false)
		},
		"after one that failed": func(in *install) {
			in.serviceSays(answers(http.StatusInternalServerError))
			in.turns(true)
			support.Passes(hour)
			in.turns(false)
			in.serviceSays(nil)
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			living(t, func(in *install) {
				before(in)
				sent, reached, looked := len(in.got()), len(in.net.Reached()), in.looked.Load()
				if what != "as it was made" && sent != 1 {
					t.Fatalf("LCH-R16 while it was on %d went, so this tests nothing", sent)
				}
				support.Passes(365 * day)
				in.hasSent("after a year", sent)
				if n, names := len(in.net.Reached())-reached, in.looked.Load()-looked; n != 0 || names != 0 {
					t.Errorf("LCH-R16 in a year it began %d connections and looked %d names up, want none", n, names)
				}
				if is := in.state(); is.On {
					t.Errorf("LCH-R16 after a year it is on: %+v", is)
				}
			})
		})
	}
}

// ---- on ----

// TestAReportGoesOnceAWeek: the first with the next look, and the next ones a week after it, also where the program is started
// again meanwhile, and where it was away.
func TestAReportGoesOnceAWeek(t *testing.T) { // LCH-R8, LCH-AC8, E18
	t.Parallel()
	for what, passes := range map[string]func(in *install, d time.Duration){
		"it runs on": func(_ *install, d time.Duration) { support.Passes(d) },
		"it is started again and again": func(in *install, d time.Duration) {
			for ; d > 0; d -= 5 * hour {
				in.ends()
				in.starts()
				support.Passes(min(d, 5*hour))
			}
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			living(t, func(in *install) {
				support.Passes(25 * time.Minute)
				since := time.Now()
				in.turns(true)
				in.hasSent("in the moment in which it was turned on", 0)
				passes(in, 5*week+day)
				all := in.got()
				if len(all) != 6 {
					t.Fatalf("E18 in five weeks and a day %d went, want 6", len(all))
				}
				if after := all[0].at.Sub(since); after > hour {
					t.Errorf("E18 the first went %v after it was turned on, want within an hour", after)
				}
				for i := 1; i < len(all); i++ {
					if after := all[i].at.Sub(all[i-1].at); after < week || after > week+hour+time.Minute {
						t.Errorf("E18 the next went %v after the one before, want a week", after)
					}
				}
			})
		})
	}
	living(t, func(in *install) { // it was away for longer than a week
		in.turns(true)
		support.Passes(hour)
		in.ends()
		support.Passes(4 * week)
		in.starts()
		support.Passes(day)
		in.hasSent("after a month in which it didn't run", 2)
	})
}

// TestWhatIsKeptIsWhatWentOut, byte for byte, and the request says no more of the install than the report does.
func TestWhatIsKeptIsWhatWentOut(t *testing.T) { // LCH-AC8, LCH-R8, E18
	t.Parallel()
	living(t, func(in *install) {
		in.must(in.s.CreateForm(store.Form{ID: "zz-form", Name: "zz-name", EmailTo: "zz-owner@people.example"}))
		in.turns(true)
		support.Passes(hour)
		all := in.got()
		if len(all) != 1 {
			t.Fatalf("E18 %d went, want one", len(all))
		}
		one, is := all[0], in.state()
		const want = "{\n  \"version\": \"4.0.0\",\n  \"forms\": 1,\n  \"messages\": 0,\n  \"features\": [\"email\"]\n}"
		if one.body != want || is.Sent != one.body {
			t.Errorf("LCH-AC8 sent is\n%s\nand kept\n%s\nwant\n%s", one.body, is.Sent, want)
		}
		if !is.On || is.Failed || is.SentAt.Before(one.at.Add(-time.Minute)) || is.SentAt.After(one.at.Add(time.Minute)) {
			t.Errorf("LCH-AC8 it was sent at %v, and there stands %+v", one.at, is)
		}
		if one.method != http.MethodPost || one.path != "/usage/weekly" || one.host != "service.example" {
			t.Errorf("LCH-R8 it is a %s of %s at %s", one.method, one.path, one.host)
		}
		heads := map[string]string{"User-Agent": "Formward", "Content-Type": "application/json", "Content-Length": fmt.Sprint(len(want)), "Accept-Encoding": "gzip", "Connection": "close"}
		for name, values := range one.header {
			if len(values) != 1 || values[0] != heads[name] {
				t.Errorf("LCH-R8 it has the head %s: %q", name, values)
			}
		}
		if one.header.Get("User-Agent") != "Formward" || one.header.Get("Content-Type") != "application/json" {
			t.Errorf("LCH-R8 its heads are %v", one.header)
		}

		// The next one is of its own week, and takes the place of this one.
		in.must(in.s.CreateForm(store.Form{ID: "f2", Name: "Orders"}))
		support.Passes(week)
		if is := in.state(); !strings.Contains(is.Sent, "\"forms\": 2,") || is.Sent != in.got()[1].body {
			t.Errorf("LCH-AC8 after the second %q is kept, and it was %q", is.Sent, in.got()[1].body)
		}
	})
}

// TestTurnedOnAgainItBeginsAnew, and a press that says "on" where it is on changes nothing: two tabs may do that.
func TestTurnedOnAgainItBeginsAnew(t *testing.T) { // LCH-R8, E18
	t.Parallel()
	living(t, func(in *install) {
		in.turns(true)
		support.Passes(hour)
		kept := in.state()
		in.turns(true)
		if is := in.state(); is != kept || kept.Sent == "" {
			t.Errorf("E18 turned on where it was on, there stands %+v, want %+v as before", is, kept)
		}
		support.Passes(6 * day)
		in.hasSent("after a second press", 1)

		in.turns(false)
		in.turns(true)
		if is := in.state(); is != (weekly.State{On: true}) {
			t.Errorf("E18 turned off and on again, there stands %+v, want nothing sent yet", is)
		}
		support.Passes(hour)
		in.hasSent("an hour after it was turned on again", 2)
	})
}

// ---- turned off while it goes ----

// TestTurnedOffIsAtOnce: also for one that is on its way, which is not begun again, however it ends. That it was taken
// turns nothing on.
func TestTurnedOffIsAtOnce(t *testing.T) { // LCH-R8, LCH-AC8, E18
	t.Parallel()
	for _, ends := range []int{http.StatusNoContent, http.StatusInternalServerError, 0} {
		t.Run(fmt.Sprint(ends), func(t *testing.T) {
			t.Parallel()
			living(t, func(in *install) {
				in.serviceSays(func(w http.ResponseWriter, r *http.Request) {
					select {
					case <-time.After(5 * time.Second):
						if ends != 0 {
							w.WriteHeader(ends)
							return
						}
						<-r.Context().Done()
					case <-r.Context().Done():
					}
				})
				in.turns(true)
				for len(in.got()) == 0 {
					support.Passes(time.Second)
				}
				in.turns(false)
				support.Passes(3 * week)
				in.hasSent("after it was turned off with one on its way", 1)
				if in.state().On {
					t.Error("E18 the end of the one on its way turned it on again")
				}
			})
		})
	}
	living(t, func(in *install) { // before the first look
		in.turns(true)
		in.turns(false)
		support.Passes(week)
		in.hasSent("where it was on for a moment", 0)
	})
}

// ---- it doesn't arrive ----

// TestOneThatIsNotTakenIsTriedAgainTheNextDay: nothing says that it was sent, and what was sent before stays. Only the one answer
// of the service means that it took it: a page that some proxy gives in its place doesn't.
func TestOneThatIsNotTakenIsTriedAgainTheNextDay(t *testing.T) { // LCH-R8, LCH-AC8, E18
	const word = "zz-word of the answer"
	elsewhere := func(status int, to string) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Location", to)
			w.WriteHeader(status)
		}
	}
	says := func(status int) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { http.Error(w, word, status) }
	}
	for what, trouble := range map[string]func(in *install){
		"a page in its place": func(in *install) { in.serviceSays(says(http.StatusOK)) },
		"it is refused":       func(in *install) { in.serviceSays(says(http.StatusBadRequest)) },
		"it is not there":     func(in *install) { in.serviceSays(says(http.StatusNotFound)) },
		"too many": func(in *install) {
			in.serviceSays(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Retry-After", "1")
				http.Error(w, word, http.StatusTooManyRequests)
			})
		},
		"it is broken":              func(in *install) { in.serviceSays(says(http.StatusInternalServerError)) },
		"it leads elsewhere":        func(in *install) { in.serviceSays(elsewhere(http.StatusFound, "http://other.example/")) },
		"it leads elsewhere, whole": func(in *install) { in.serviceSays(elsewhere(http.StatusPermanentRedirect, "http://other.example/")) },
		"it leads to itself":        func(in *install) { in.serviceSays(elsewhere(http.StatusTemporaryRedirect, "/usage/weekly")) },
		"it says nothing": func(in *install) {
			in.serviceSays(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
		},
		"it takes too long": func(in *install) {
			in.serviceSays(func(w http.ResponseWriter, r *http.Request) {
				select {
				case <-time.After(11 * time.Second):
				case <-r.Context().Done():
				}
				w.WriteHeader(http.StatusNoContent)
			})
		},
		"it breaks off": func(in *install) {
			in.serviceSays(func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) })
		},
	} {
		t.Run(what, func(t *testing.T) {
			said := ownprocess.LogOf(t)
			living(t, func(in *install) {
				in.net.Name("other.example", "93.184.215.15")
				in.net.Serve("93.184.215.15:80", func(w http.ResponseWriter, _ *http.Request) {
					t.Errorf("E18 %s, and the report is taken there", what)
					w.WriteHeader(http.StatusNoContent)
				})
				in.turns(true)
				support.Passes(hour)
				first := in.state()
				in.must(in.s.CreateForm(store.Form{ID: "f1", Name: "Contact"}))
				trouble(in)
				said.Reset()
				support.Passes(week + day + 2*hour)
				all := in.got()
				if len(all) != 3 {
					t.Fatalf("E18 in a week and a day %d went, want the first and two tries", len(all))
				}
				if after := all[2].at.Sub(all[1].at); after < day || after > day+hour+time.Minute {
					t.Errorf("E18 it was tried again after %v, want a day", after)
				}
				if is := in.state(); is.Sent != first.Sent || !is.SentAt.Equal(first.SentAt) || !is.Failed || !is.On {
					t.Errorf("LCH-AC8 it was not taken, and there stands %+v, want what was sent before and that this one failed", is)
				}
				lines := strings.Split(strings.TrimSpace(said.String()), "\n")
				if len(lines) != 2 || lines[0] == "" {
					t.Errorf("E18 of two tries the log has %d lines, want one of each: %q", len(lines), lines)
				}
				for _, no := range []string{"zz-word", "other.example", "93.184", "\"forms\""} {
					if strings.Contains(said.String(), no) {
						t.Errorf("E18 the log repeats %q: %s", no, said)
					}
				}
				in.serviceSays(nil)
				support.Passes(day)
				if is := in.state(); is.Failed || is.Sent == first.Sent || !strings.Contains(is.Sent, "\"forms\": 1,") {
					t.Errorf("E18 once the service is back there stands %+v", is)
				}
				in.hasSent("the day it is back", 4)
				support.Passes(6 * day)
				in.hasSent("in the week after it", 4)
			})
		})
	}
}

// TestAServiceThatCanNotBeReachedIsTriedOnceADay: it is away, or its name isn't found, and it was never reached before.
func TestAServiceThatCanNotBeReachedIsTriedOnceADay(t *testing.T) { // LCH-R8, E18
	for what, trouble := range map[string]func(in *install){
		"nobody is there":            func(in *install) { in.net.Name("service.example", "93.184.215.99") },
		"it has no name":             func(in *install) { in.net.Name("service.example", "") },
		"no connection comes about":  func(in *install) { in.net.Lose(itsPlace) },
		"its name leads to our home": func(in *install) { in.net.Name("service.example", "10.0.0.5") },
	} {
		t.Run(what, func(t *testing.T) {
			said := ownprocess.LogOf(t)
			living(t, func(in *install) {
				trouble(in)
				said.Reset()
				in.turns(true)
				support.Passes(2*day + 3*hour)
				if is := in.state(); is.Sent != "" || !is.SentAt.IsZero() || !is.Failed || !is.On {
					t.Errorf("LCH-AC8 nothing arrived, and there stands %+v", is)
				}
				if tries := in.looked.Load(); tries < 3 || tries > 6 { // one try may ask for a name twice
					t.Errorf("E18 in two days its name was looked up %d times, want for three tries", tries)
				}
				if lines := strings.Count(strings.TrimSpace(said.String())+"\n", "\n"); lines != 3 || strings.Contains(said.String(), "service.example") || strings.Contains(said.String(), "10.0.0.5") {
					t.Errorf("E18 of three tries the log says %q, want one line of each, without an address", said)
				}
				in.hasSent("where it was never reached", 0)
			})
		})
	}
}

// TestASlowServiceHasTenSeconds.
func TestASlowServiceHasTenSeconds(t *testing.T) { // LCH-R8, E18
	t.Parallel()
	living(t, func(in *install) {
		in.serviceSays(func(w http.ResponseWriter, _ *http.Request) {
			time.Sleep(9 * time.Second)
			w.WriteHeader(http.StatusNoContent)
		})
		in.turns(true)
		support.Passes(hour + 10*time.Second)
		if is := in.state(); is.Sent == "" || is.Failed {
			t.Errorf("E18 it was taken after nine seconds, and there stands %+v", is)
		}
	})
}

// ---- the clock, the end of the program, the database ----

// TestAClockThatIsSetBackSendsNoneTwiceAndKeepsNoneAwayForLong.
func TestAClockThatIsSetBackSendsNoneTwiceAndKeepsNoneAwayForLong(t *testing.T) { // LCH-R8, E18
	t.Parallel()
	for _, by := range []time.Duration{-hour, -3 * day, -400 * day, 400 * day} {
		t.Run(by.String(), func(t *testing.T) {
			t.Parallel()
			living(t, func(in *install) {
				in.turns(true)
				support.Passes(hour)
				in.ahead.Store(int64(by))
				support.Passes(day)
				if by > -week && by < week {
					in.hasSent("a day after the clock was set", 1)
				}
				support.Passes(2*week + 2*hour)
				before := len(in.got())
				if before < 2 || before > 4 {
					t.Errorf("E18 in two weeks after the clock was set by %v there were %d in all", by, before)
				}
				support.Passes(4 * week)
				if n := len(in.got()) - before; n != 4 {
					t.Errorf("E18 in the four weeks after that %d went, want 4", n)
				}
			})
		})
	}
}

// TestAStopWithAReportOnItsWay ends within the ten seconds that the report has, says of none that it was sent that nobody
// took, and the next start doesn't send it once more on the same day.
func TestAStopWithAReportOnItsWay(t *testing.T) { // LCH-R8, E18
	t.Parallel()
	for _, taken := range []bool{true, false} {
		t.Run(fmt.Sprintf("it is taken: %v", taken), func(t *testing.T) {
			t.Parallel()
			living(t, func(in *install) {
				in.serviceSays(func(w http.ResponseWriter, r *http.Request) {
					if taken {
						time.Sleep(3 * time.Second)
						w.WriteHeader(http.StatusNoContent)
						return
					}
					<-r.Context().Done()
				})
				in.turns(true)
				for len(in.got()) == 0 {
					support.Passes(time.Second)
				}
				from := time.Now()
				in.ends()
				if took := time.Since(from); took > 11*time.Second {
					t.Errorf("E18 the stop took %v", took)
				}
				// It may end it at once. Then whether it arrived isn't known, and nothing says so.
				if is := in.state(); !taken && (is.Sent != "" || !is.SentAt.IsZero()) || is.Sent != "" && is.Sent != in.got()[0].body {
					t.Errorf("LCH-AC8 after the stop there stands %+v", is)
				}
				in.serviceSays(nil)
				support.Passes(hour)
				in.starts()
				support.Passes(20 * hour)
				in.hasSent("on the day of the stop", 1)
				support.Passes(week)
				if n := len(in.got()); n != 2 {
					t.Errorf("E18 in the week after the stop there were %d in all, want 2", n)
				}
			})
		})
	}
}

// TestOfTwoProgramsOnTheSameDataOneSends: at an update the old one may still run as the new one begins, and both owners' tabs may
// turn it on at once.
func TestOfTwoProgramsOnTheSameDataOneSends(t *testing.T) { // LCH-R8, E18
	t.Parallel()
	path := filepath.Join(t.TempDir(), "own.db")
	one := newInstall(t, path).ready()
	other := newInstall(t, path)
	other.net = one.net // the same service
	other.ready()
	for round := range 5 {
		one.turns(false)
		before := len(one.got())
		four, gate := []*install{one, other, one, other}, support.Shut()
		came, err := gate.Rush(len(four), func(n int) {
			if err := four[n].s.SendUsageData(true); err != nil {
				t.Error(err)
			}
			gate.Pass()
			four[n].sender.Look()
		})
		if err != nil || came != len(four) {
			t.Fatalf("%d of %d looked at once: %v", came, len(four), err)
		}
		if n := len(one.got()) - before; n != 1 {
			t.Fatalf("E18 in round %d two programs sent %d, want one between them", round, n)
		}
		if a, b := one.state(), other.state(); a != b || !a.On || a.Failed || a.Sent == "" {
			t.Fatalf("LCH-AC8 the two programs say %+v and %+v", a, b)
		}
	}
}

// TestNothingGoesThatCanNotBeNoted: it would go again by the hour. Once the data can be written to it goes.
func TestNothingGoesThatCanNotBeNoted(t *testing.T) { // LCH-R8, E18
	said := ownprocess.LogOf(t)
	path := filepath.Join(t.TempDir(), "own.db")
	commits := dbfail.CommitsOf(t, path) // of what is opened from now on
	in := newInstall(t, path).ready()
	in.turns(true)
	said.Reset()
	commits.Refuse(func() bool { return true })
	for range 3 {
		in.sender.Look()
	}
	in.hasSent("while the data can't be written to", 0)
	if n := len(in.net.Reached()); n != 0 {
		t.Errorf("E18 it was not noted, and %d connections were begun", n)
	}
	if said.String() == "" {
		t.Error("E18 the log says nothing of it")
	}
	commits.Refuse(func() bool { return false })
	in.sender.Look()
	in.hasSent("once it can", 1)

	// The other way round: it was taken, and that can't be kept. Then nothing says so, and it doesn't go again by the hour.
	in.turns(false)
	in.turns(true)
	in.serviceSays(func(w http.ResponseWriter, _ *http.Request) {
		commits.Refuse(func() bool { return true })
		w.WriteHeader(http.StatusNoContent)
	})
	said.Reset()
	in.sender.Look()
	if said.String() == "" {
		t.Error("E18 it was sent, that can't be kept, and the log says nothing")
	}
	commits.Refuse(func() bool { return false })
	if is := in.state(); is.Sent != "" || !is.On {
		t.Errorf("LCH-AC8 what could not be kept stands there: %+v", is)
	}
	for range 5 {
		in.ahead.Add(int64(hour))
		in.sender.Look()
	}
	in.hasSent("in the hours after it", 2)
}

// TestWhatCanNotBeReadIsNotSent: neither whether it is on, nor what is in use, is ever guessed.
func TestWhatCanNotBeReadIsNotSent(t *testing.T) { // LCH-R8, E18
	t.Parallel()
	if !ownprocess.Is(t) { // each query is refused in turn, of the whole process
		return
	}
	in := newInstall(t, "").ready()
	in.turns(true)
	q := dbfail.Watch(t, in.s.DB())
	asked := q.During(nil, func() { in.sender.Look() })
	in.hasSent("with all that it asks answered", 1)
	if asked < 2 {
		t.Fatalf("one look asks %d queries, so this tests nothing", asked)
	}
	for n := 1; n <= asked; n++ {
		in.turns(false)
		in.turns(true)
		before := len(in.got())
		q.During(func(this int) bool { return this == n }, func() { in.sender.Look() })
		for _, one := range in.got()[before:] {
			if r, err := weekly.Read([]byte(one.body)); err != nil || r.Version != "4.0.0" || !slices.Equal(r.Features, []weekly.Feature{weekly.Email}) {
				t.Errorf("E18 with query %d refused it sent %s", n, one.body)
			}
		}
		if is := in.state(); is.Sent != "" && (len(in.got()) == before || is.Sent != in.got()[len(in.got())-1].body) {
			t.Errorf("LCH-AC8 with query %d refused %q stands there as sent", n, is.Sent)
		}
	}
}

// ---- however it goes ----

// TestWhateverHappensItSendsOnlyWhileItIsOn plays an owner who turns it on and off, a service that is well or not, restarts and
// hours, and holds the rules after each step.
func TestWhateverHappensItSendsOnlyWhileItIsOn(t *testing.T) { // LCH-R8, LCH-R16, LCH-AC8, E18
	t.Parallel()
	for seed := range uint64(8) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			living(t, func(in *install) {
				random := rand.New(rand.NewPCG(70, seed))
				on, well, last := false, true, "" // last is what was taken since it was turned on
				var turned, tried time.Time       // since when it is on, and when the last one went
				var steps []string
				for range 400 {
					before := len(in.got())
					passed := time.Duration(0)
					switch n := random.IntN(20); {
					case n < 2:
						if want := random.IntN(2) == 0; want != on {
							if on = want; on {
								turned, tried, last = time.Now(), time.Time{}, ""
							}
							in.turns(on)
						} else {
							in.turns(on)
						}
						steps = append(steps, fmt.Sprint("on ", on))
					case n < 4:
						if well = !well; well {
							in.serviceSays(nil)
						} else {
							in.serviceSays(answers(http.StatusServiceUnavailable))
						}
						steps = append(steps, fmt.Sprint("well ", well))
					case n < 6:
						in.ends()
						in.starts()
						support.Passes(time.Second)
						steps = append(steps, "again")
					default:
						passed = time.Duration(1+random.IntN(40)) * hour
						support.Passes(passed)
						steps = append(steps, passed.String())
					}
					for _, one := range in.got()[before:] {
						if !on {
							t.Fatalf("LCH-R16 one went while it was off, after %q", steps)
						}
						if !tried.IsZero() && one.at.Sub(tried) < day || last != "" && one.at.Sub(in.state().SentAt) < 0 {
							t.Fatalf("E18 one went %v after the one before, after %q", one.at.Sub(tried), steps)
						}
						if tried = one.at; well {
							last = one.body
						}
					}
					if is := in.state(); is.On != on || on && is.Sent != last {
						t.Fatalf("LCH-AC8 there stands %+v, want on %v and %q, after %q", is, on, last, steps)
					}
					if on && time.Since(turned) > 2*hour && tried.IsZero() || on && !tried.IsZero() && time.Since(tried) > week+2*hour {
						t.Fatalf("E18 it is on since %v, and the last went at %v: it is %v, after %q", turned, tried, time.Now(), steps)
					}
				}
			})
		})
	}
}
