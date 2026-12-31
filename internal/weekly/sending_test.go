package weekly_test

import (
	"fmt"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/backup"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/reach"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/internal/weekly"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// When an install sends its usage data, and when not (T70 of phase 6; LCH-R8, LCH-R16, LCH-AC8, E18): the sender on real data, with
// the service as one address of a network in memory. What is expected comes from E18 and from what was decided for the task:
// with the next look by the hour, then once a week, within a day after one that wasn't taken, and never while it is off.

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
		"after one that nobody took": func(in *install) {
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
		if !is.On || is.Last != weekly.Arrived || is.SentAt.Before(one.by.Add(-time.Minute)) || is.SentAt.After(one.by.Add(time.Minute)) {
			t.Errorf("LCH-AC8 it was sent at %v, and there stands %+v", one.by, is)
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
				in.comes()
				in.turns(false)
				support.Passes(3 * week)
				in.hasSent("after it was turned off with one on its way", 1)
				if is := in.state(); is != (weekly.State{}) {
					t.Errorf("E18 the end of the one on its way leaves %+v, want nothing", is)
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

// TestTurnedOffBeforeItGoesNothingGoes: while what is in use is counted, and while the name of the service is looked up, which can
// take seconds, on the page of this program or by another one on the same data. Turned on again meanwhile, it is a new
// beginning, which the old one doesn't use.
func TestTurnedOffBeforeItGoesNothingGoes(t *testing.T) { // LCH-R8, LCH-R16, E18
	t.Parallel()
	for when, has := range map[string]func(in *install, does func()){
		"while it is counted":         func(in *install, does func()) { in.counting = does },
		"while its name is looked up": func(in *install, does func()) { in.looking = does },
	} {
		for _, byAnother := range []bool{false, true} {
			for _, again := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s, by another program %v, on again %v", when, byAnother, again), func(t *testing.T) {
					t.Parallel()
					path := filepath.Join(t.TempDir(), "own.db")
					in := newInstall(t, path).ready()
					who := in
					if byAnother {
						who = newInstall(t, path)
					}
					in.turns(true)
					pressed := false
					has(in, func() {
						if pressed { // a name may be asked for twice
							return
						}
						pressed = true
						err := who.s.SendUsageData(false)
						if err == nil && again {
							err = who.s.SendUsageData(true)
						}
						if err != nil {
							t.Error(err)
						}
					})
					in.sender.Look()
					if !pressed {
						t.Fatalf("nothing was pressed %s, so this tests nothing", when)
					}
					in.hasSent("turned off "+when, 0)
					if to := in.net.Reached(); len(to) != 0 {
						t.Errorf("LCH-R16 turned off %s, %d connections were begun", when, len(to))
					}
					if names := in.looked.Load(); when == "while it is counted" && names != 0 {
						t.Errorf("LCH-R16 turned off %s, its name was looked up", when)
					}
					if is := in.state(); is != (weekly.State{On: again}) {
						t.Errorf("E18 turned off %s there stands %+v, want on %v and nothing else", when, is, again)
					}
					in.turns(true)
					in.sender.Look()
					in.hasSent("once it is on and left alone", 1)
				})
			}
		}
	}
}

// TestTurnedOffWhileTheSystemLooksItsNameUp is the same on the way that an install goes, with the resolver and the dialer of the
// system: the name service of this test has it turned off before it answers.
func TestTurnedOffWhileTheSystemLooksItsNameUp(t *testing.T) { // LCH-R8, LCH-R16, E18
	if !ownprocess.Is(t) { // the resolver is one of the whole process, as the proxy is
		return
	}
	for _, name := range []string{"HTTP_PROXY", "HTTPS_PROXY", "http_proxy", "https_proxy"} {
		t.Setenv(name, "")
	}
	in := newInstall(t, "")
	service := httptest.NewServer(http.HandlerFunc(in.hears))
	t.Cleanup(service.Close)
	asked := namesLeadHere(t, func() {
		if in.looking != nil {
			in.looking()
		}
	})
	in.work = new(underway.Work)
	o := in.options()
	o.Guard = reach.Guard{Open: true}
	_, port, _ := strings.Cut(strings.TrimPrefix(service.URL, "http://"), ":")
	o.Address = "http://service.example:" + port + weekly.Path
	in.sender = weekly.New(o)

	in.turns(true)
	in.sender.Look()
	in.hasSent("where nothing is pressed", 1)
	if asked.Load() == 0 {
		t.Fatal("its name was not asked for, so this tests nothing")
	}
	in.turns(false)
	in.turns(true)
	in.looking = func() {
		if err := in.s.SendUsageData(false); err != nil {
			t.Error(err)
		}
	}
	before := asked.Load()
	in.sender.Look()
	if asked.Load() == before {
		t.Fatal("its name was not asked for again, so this tests nothing")
	}
	in.hasSent("turned off while the system looked its name up", 1)
	if is := in.state(); is != (weekly.State{}) {
		t.Errorf("E18 after it there stands %+v, want nothing", is)
	}
}

// TestWhatBelongsToAnEarlierTurnIsNotNoted: it was turned off and on again while one was on its way. How that one ends isn't the
// new beginning's, and brings no second request within the hour.
func TestWhatBelongsToAnEarlierTurnIsNotNoted(t *testing.T) { // LCH-R8, LCH-AC8, E18
	t.Parallel()
	for _, status := range []int{http.StatusNoContent, http.StatusInternalServerError, 0} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			t.Parallel()
			living(t, func(in *install) {
				in.serviceSays(func(w http.ResponseWriter, _ *http.Request) {
					in.serviceSays(nil)
					for _, on := range []bool{false, true} {
						if err := in.s.SendUsageData(on); err != nil {
							t.Error(err)
						}
					}
					if status == 0 {
						panic(http.ErrAbortHandler)
					}
					w.WriteHeader(status)
				})
				in.turns(true)
				in.comes()
				support.Passes(hour - time.Minute)
				in.hasSent("in the hour after it was turned off and on", 1)
				if is := in.state(); is != (weekly.State{On: true}) {
					t.Errorf("LCH-AC8 of the one before there stands %+v, want nothing sent yet", is)
				}
				support.Passes(hour)
				in.hasSent("after the next look", 2)
				if is := in.state(); is.Last != weekly.Arrived || is.Sent != in.got()[1].body {
					t.Errorf("LCH-AC8 of the new one there stands %+v", is)
				}
			})
		})
	}
}

// ---- it doesn't arrive ----

// TestAReportIsKeptBeforeItGoes: while the service reads it, it stands there already, as one of which nobody knows more. So it does where
// the program is killed in that moment, or what became of it can't be kept.
func TestAReportIsKeptBeforeItGoes(t *testing.T) { // LCH-AC8, LCH-R8, E18
	t.Parallel()
	path := filepath.Join(t.TempDir(), "own.db")
	in := newInstall(t, path).ready()
	var meanwhile weekly.State
	in.serviceSays(func(w http.ResponseWriter, _ *http.Request) {
		s, err := store.New(path) // as the next start opens it
		if err == nil {
			meanwhile, err = s.UsageData()
			s.Close()
		}
		if err != nil {
			t.Error(err)
		}
		w.WriteHeader(http.StatusNoContent)
	})
	in.turns(true)
	for n := range 2 { // the second takes the place of the first
		in.must(in.s.CreateForm(store.Form{ID: fmt.Sprint("f", n), Name: "Contact"}))
		in.sender.Look()
		all := in.got()
		if len(all) != n+1 {
			t.Fatalf("E18 %d went, want %d", len(all), n+1)
		}
		if one := all[n]; meanwhile.Sent != one.body || meanwhile.Last != weekly.Unknown || !meanwhile.On || !meanwhile.SentAt.Equal(meanwhile.Tried) || meanwhile.Tried.IsZero() {
			t.Errorf("LCH-AC8 while %q was read there stood %+v", one.body, meanwhile)
		}
		if is := in.state(); is.Last != weekly.Arrived || is.Sent != all[n].body {
			t.Errorf("LCH-AC8 once it was taken there stands %+v", is)
		}
		in.ahead.Add(int64(week))
	}
}

// TestWhatLeftStaysWhereTheNextOneDoesNot: the page shows what left, and never what didn't.
func TestWhatLeftStaysWhereTheNextOneDoesNot(t *testing.T) { // LCH-AC8, E18
	t.Parallel()
	in := newInstall(t, "").ready()
	in.turns(true)
	goes := func(what string, forms int, at string, last weekly.Outcome, want weekly.State) weekly.State {
		t.Helper()
		in.must(in.s.CreateForm(store.Form{ID: fmt.Sprint("f", forms), Name: "Contact"}))
		in.net.Name("service.example", at)
		in.sender.Look()
		is := in.state()
		if all := in.got(); last != weekly.NotGone {
			want = weekly.State{Sent: all[len(all)-1].body, SentAt: is.Tried}
		}
		if is.Last != last || is.Sent != want.Sent || !is.SentAt.Equal(want.SentAt) || !is.On || in.now().Sub(is.Tried) > time.Minute {
			t.Errorf("LCH-AC8 %s there stands %+v, want %q of %v, and that the last one is %q", what, is, want.Sent, want.SentAt, last)
		}
		in.ahead.Add(int64(day))
		return is
	}
	const here, nobody = "93.184.215.14", "93.184.215.99"
	goes("where the first found nobody", 1, nobody, weekly.NotGone, weekly.State{})
	in.serviceSays(answers(http.StatusBadGateway))
	one := goes("where the next got no answer of the service", 2, here, weekly.Unknown, weekly.State{})
	goes("where the one after that found nobody", 3, nobody, weekly.NotGone, one)
	goes("and once more", 4, nobody, weekly.NotGone, one)
	in.serviceSays(nil)
	goes("where the next arrived", 5, here, weekly.Arrived, weekly.State{})
	in.hasSent("in five days", 2)
}

// TestOneThatIsNotTakenIsTriedAgainTheNextDay: it left, so it stands there, and nothing says that it arrived. Only the one answer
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
				if after := all[2].at.Sub(all[1].at); after < soonest || after > day {
					t.Errorf("E18 it was tried again after %v, want within a day", after)
				}
				if is := in.state(); is.Sent != all[2].body || is.Sent == first.Sent || !is.SentAt.Equal(is.Tried) || is.Last != weekly.Unknown || !is.On {
					t.Errorf("LCH-AC8 it left and was not taken, and there stands %+v, want what left, and that nobody knows more", is)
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
				if is := in.state(); is.Last != weekly.Arrived || !strings.Contains(is.Sent, "\"forms\": 1,") {
					t.Errorf("E18 once the service is back there stands %+v", is)
				}
				in.hasSent("the day it is back", 4)
				support.Passes(6 * day)
				in.hasSent("in the week after it", 4)
			})
		})
	}
}

// TestAServiceThatCanNotBeReachedIsTriedOnceADay: it is away, or its name isn't found. Nothing left, so what left before stays, and
// where there was none, nothing says that one was sent.
func TestAServiceThatCanNotBeReachedIsTriedOnceADay(t *testing.T) { // LCH-R8, LCH-AC8, E18
	for what, trouble := range map[string]func(in *install){
		"nobody is there":            func(in *install) { in.net.Name("service.example", "93.184.215.99") },
		"it has no name":             func(in *install) { in.net.Name("service.example", "") },
		"no connection comes about":  func(in *install) { in.net.Lose(itsPlace) },
		"its name leads to our home": func(in *install) { in.net.Name("service.example", "10.0.0.5") },
	} {
		for _, before := range []int{0, 1} {
			t.Run(fmt.Sprintf("%s, after %d", what, before), func(t *testing.T) {
				said := ownprocess.LogOf(t)
				living(t, func(in *install) {
					var first weekly.State
					if before == 1 {
						in.turns(true)
						support.Passes(hour)
						first = in.state()
						in.must(in.s.CreateForm(store.Form{ID: "f1", Name: "Contact"}))
						support.Passes(6*day + 12*hour)
					}
					trouble(in)
					said.Reset()
					in.looked.Store(0)
					if before == 0 {
						in.turns(true)
					} else {
						support.Passes(12 * hour) // to the week after the first
					}
					support.Passes(2*day + 3*hour)
					if is := in.state(); is.Sent != first.Sent || !is.SentAt.Equal(first.SentAt) || is.Last != weekly.NotGone || !is.On {
						t.Errorf("LCH-AC8 nothing left, and there stands %+v, want what left before: %+v", is, first)
					}
					if tries := in.looked.Load(); tries < 3 || tries > 6 { // one try may ask for a name twice
						t.Errorf("E18 in two days its name was looked up %d times, want for three tries", tries)
					}
					if lines := strings.Count(strings.TrimSpace(said.String())+"\n", "\n"); lines != 3 || strings.Contains(said.String(), "service.example") || strings.Contains(said.String(), "10.0.0.5") {
						t.Errorf("E18 of three tries the log says %q, want one line of each, without an address", said)
					}
					in.hasSent("where it can't be reached", before)
				})
			})
		}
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
		if is := in.state(); is.Sent == "" || is.Last != weekly.Arrived {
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

// TestAClockThatBeginsIn1970SendsNothing: a small computer without a clock of its own does so at each start, until the network
// tells it the time. Three starts with it, and between them the right time: one report, and not one for each.
func TestAClockThatBeginsIn1970SendsNothing(t *testing.T) { // LCH-R8, E18
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		in := newInstall(t, "")
		right := func(began time.Time) time.Time { return aStart.Add(time.Since(began)) }
		began, sent := time.Now(), 0
		in.turns(true)
		for n := range 3 {
			in.clockSays(time.Unix(40, 0))
			in.starts()
			support.Passes(2 * hour)
			in.hasSent(fmt.Sprintf("at start %d, by a clock that says 1970", n+1), sent)
			if n == 0 {
				if is := in.state(); is != (weekly.State{On: true}) {
					t.Errorf("E18 by a clock that says 1970 there stands %+v, want nothing", is)
				}
			}
			in.clockSays(right(began))
			support.Passes(2 * hour)
			sent = 1
			in.hasSent(fmt.Sprintf("at start %d, once the clock is right", n+1), sent)
			in.ends()
		}
	})
}

// TestAStopEndsAReportOnItsWay: at once, since the program has eight seconds for all that is under way (stopWithin in main.go), and a
// report has ten. It left, so it stands there, and the next start doesn't send it once more on the same day.
func TestAStopEndsAReportOnItsWay(t *testing.T) { // LCH-R8, E18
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
				in.comes()
				from := time.Now()
				in.ends()
				if took := time.Since(from); took > time.Second {
					t.Errorf("E18 the stop took %v, want that it ends the request", took)
				}
				if is := in.state(); is.Sent != in.got()[0].body || is.Last != weekly.Unknown {
					t.Errorf("LCH-AC8 after the stop there stands %+v, want what left, and that nobody knows more", is)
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
		if a, b := one.state(), other.state(); a != b || !a.On || a.Last != weekly.Arrived || a.Sent == "" {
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

	// The other way round: it was taken, and that can't be kept. Then it stands there as one of which nobody knows more, and it
	// doesn't go again by the hour.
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
	if is := in.state(); is.Sent != in.got()[1].body || is.Last != weekly.Unknown || !is.On {
		t.Errorf("LCH-AC8 it left, that it arrived can't be kept, and there stands %+v", is)
	}
	for range 5 {
		in.ahead.Add(int64(hour))
		in.sender.Look()
	}
	in.hasSent("in the hours after it", 2)
	in.serviceSays(nil)

	// And each write of a look refused in turn: none goes that isn't kept.
	writes := 0
	in.turns(false)
	in.turns(true)
	commits.Refuse(func() bool { writes++; return false })
	in.sender.Look()
	for n := 1; n <= writes; n++ {
		commits.Refuse(func() bool { return false })
		in.turns(false)
		in.turns(true)
		at := 0
		commits.Refuse(func() bool { at++; return at == n })
		said.Reset()
		in.looksInTrouble(fmt.Sprintf("with write %d refused", n), said, func() { commits.Refuse(func() bool { return false }) })
	}
	if writes < 2 {
		t.Errorf("one look writes %d times, want its turn before it goes, and what became of it", writes)
	}
}

// looksInTrouble has it look once where something is refused, and holds what stands there to what left: that very one, or none and
// a line in the log.
func (in *install) looksInTrouble(what string, said *ownprocess.Said, over func()) (went int, is weekly.State) {
	in.t.Helper()
	before := len(in.got())
	in.sender.Look()
	over()
	is = in.state()
	all := in.got()
	switch went = len(all) - before; {
	case went > 1:
		in.t.Errorf("E18 %s %d went", what, went)
	case went == 1 && (is.Sent != all[before].body || is.Last != weekly.Arrived && is.Last != weekly.Unknown):
		in.t.Errorf("LCH-AC8 %s %q left, and there stands %+v", what, all[before].body, is)
	case went == 0 && (is.Sent != "" || is.Last != weekly.NoneYet && is.Last != weekly.NotGone || is.Last == weekly.NoneYet != is.Tried.IsZero()):
		in.t.Errorf("LCH-AC8 %s nothing left, and there stands %+v", what, is)
	}
	if said.String() == "" {
		in.t.Errorf("E18 %s the log says nothing", what)
	}
	return went, is
}

// TestWhatCanNotBeReadIsNotSent: neither whether it is on, nor what is in use, is ever guessed. Where it had its turn and couldn't
// be counted, that is noted as one that never left, and is said in the log.
func TestWhatCanNotBeReadIsNotSent(t *testing.T) { // LCH-R8, E18
	t.Parallel()
	if !ownprocess.Is(t) { // each query is refused in turn, of the whole process
		return
	}
	said := ownprocess.LogOf(t)
	in := newInstall(t, "").ready()
	in.turns(true)
	q := dbfail.Watch(t, in.s.DB())
	asked := q.During(nil, func() { in.sender.Look() })
	in.hasSent("with all that it asks answered", 1)
	if asked < 2 {
		t.Fatalf("one look asks %d queries, so this tests nothing", asked)
	}
	uncounted := 0
	for n := 1; n <= asked; n++ {
		in.turns(false)
		in.turns(true)
		said.Reset()
		what := fmt.Sprintf("with query %d refused", n)
		var went int
		var is weekly.State
		q.During(func(this int) bool { return this == n }, func() { went, is = in.looksInTrouble(what, said, func() {}) })
		if went == 0 && is.Last == weekly.NotGone {
			uncounted++
		}
		for _, one := range in.got()[len(in.got())-went:] {
			if r, err := weekly.Read([]byte(one.body)); err != nil || r.Version != "4.0.0" || !slices.Equal(r.Features, []weekly.Feature{weekly.Email}) {
				t.Errorf("E18 %s it sent %s", what, one.body)
			}
		}
	}
	if uncounted == 0 {
		t.Error("E18 of all that was refused, nothing is noted as a turn that never left")
	}
}

// TestACopyNeverHasItOn: a file that a backup made has nothing of it, whoever opens it as the data of an install, and what runs keeps
// what it has.
func TestACopyNeverHasItOn(t *testing.T) { // LCH-R8, LCH-R16, E18
	t.Parallel()
	in := newInstall(t, filepath.Join(t.TempDir(), "own.db")).ready()
	in.must(in.s.CreateForm(store.Form{ID: "f1", Name: "Contact"}))
	in.turns(true)
	in.sender.Look()
	kept := in.state()
	in.hasSent("before the copy", 1)
	for what, copied := range map[string]func() (string, error){
		"the one that is downloaded, or made by the command": func() (string, error) { return backup.Export(in.s.DB()) },
		"one to a path": func() (string, error) {
			path := filepath.Join(t.TempDir(), "copy.db")
			return path, backup.CopyTo(in.s.DB(), path)
		},
	} {
		path, err := copied()
		in.must(err)
		t.Cleanup(func() { backup.Discard(path) })
		other := newInstall(t, path).ready()
		if f, err := other.s.GetForm("f1"); err != nil || f.Name != "Contact" {
			t.Fatalf("%s has nothing of what was copied, so this tests nothing: %v", what, err)
		}
		if is := other.state(); is != (weekly.State{}) {
			t.Errorf("E18 %s says %+v, want off", what, is)
		}
		var rows int
		in.must(other.s.DB().QueryRow("SELECT COUNT(*) FROM settings WHERE name LIKE 'usage%'").Scan(&rows))
		if rows != 0 {
			t.Errorf("E18 %s has %d settings of the usage data", what, rows)
		}
		other.sender.Look()
		other.hasSent("from "+what, 0)
		if names := other.looked.Load(); names != 0 || len(other.net.Reached()) != 0 {
			t.Errorf("LCH-R16 %s looked %d names up", what, names)
		}
	}
	if is := in.state(); is != kept {
		t.Errorf("E18 after the copies the install itself says %+v, want %+v as before", is, kept)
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
				on, well := false, true
				last, arrived := "", false  // what left last since it was turned on, and whether it was taken
				var turned, tried time.Time // since when it is on, and when the last one went
				var steps []string
				for range 400 {
					before := len(in.got())
					passed := time.Duration(0)
					switch n := random.IntN(20); {
					case n < 2:
						if want := random.IntN(2) == 0; want != on {
							if on = want; on {
								turned, tried, last, arrived = time.Now(), time.Time{}, "", false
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
						if wait := one.at.Sub(tried); !tried.IsZero() && (wait < soonest || arrived && wait < week) {
							t.Fatalf("E18 one went %v after the one before, after %q", wait, steps)
						}
						tried, last, arrived = one.at, one.body, well
					}
					if is := in.state(); is.On != on || on && (is.Sent != last || is.Last == weekly.Arrived != arrived || is.Last == weekly.NoneYet != (last == "")) {
						t.Fatalf("LCH-AC8 there stands %+v, want on %v and %q, taken %v, after %q", is, on, last, arrived, steps)
					}
					if on && last != "" && !arrived && time.Since(tried) > day {
						t.Fatalf("E18 the last one wasn't taken %v ago, and it was not tried again, after %q", time.Since(tried), steps)
					}
					if on && time.Since(turned) > 2*hour && tried.IsZero() || on && !tried.IsZero() && time.Since(tried) > week+2*hour {
						t.Fatalf("E18 it is on since %v, and the last went at %v: it is %v, after %q", turned, tried, time.Now(), steps)
					}
				}
			})
		})
	}
}
