package twenty_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/reach"
	"github.com/barancezayirli/formward/internal/twenty"
	"github.com/barancezayirli/formward/internal/twenty/twentytest"
)

// What answers in place of Twenty is no answer: tried later, never a lost key, never saved. And
// the key goes nowhere but to the address that was typed.

func asSlow(err error, slow *twenty.SlowDown) bool { return errors.As(err, slow) }

const elsewhere = "http://login.example"

const (
	html = "text/html; charset=utf-8"
	text = "application/json; charset=utf-8"
)

func sentTo(address string, status int) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", address)
		w.WriteHeader(status)
	}
}

// strangers are the answers of whoever is not Twenty.
var strangers = map[string]http.HandlerFunc{
	"the page of Twenty's own server": twentytest.ItsPage,
	"a page with 401":                 twentytest.Page(401, html, "<h1>Unauthorized</h1> Token invalid."),
	"a page with 403":                 twentytest.Page(403, html, "<h1>Forbidden</h1> This API Key is revoked"),
	"a page with 400":                 twentytest.Page(400, html, "<h1>Bad Request</h1>"),
	"a page with 404":                 twentytest.Page(404, html, "<h1>Not Found</h1>"),
	"a page with 502":                 twentytest.Page(502, html, "<h1>Bad Gateway</h1>"),
	"a page with 503":                 twentytest.Page(503, html, "<h1>Try later</h1>"),
	"a gateway's own 401":             twentytest.Page(401, text, `{"message":"Unauthorized"}`),
	"a gateway's own 403":             twentytest.Page(403, text, `{"error":"access_denied"}`),
	"nothing with 200":                twentytest.Page(200, text, ""),
	"nothing with 204":                func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(204) },
	"half an answer":                  twentytest.Page(200, text, `{"data":{"people":[`),
	"JSON of something else":          twentytest.Page(200, text, `{"ok":true}`),
	"an empty answer in JSON":         twentytest.Page(201, text, `{}`),
	"null":                            twentytest.Page(200, text, `null`),
	"a list":                          twentytest.Page(200, text, `[]`),
	"another kind of data":            twentytest.Page(200, text, `{"data":"zz"}`),
	"somebody without an id":          twentytest.Page(200, text, `{"data":{"people":[{"name":{"firstName":"Zz"}}]},"pageInfo":{"hasNextPage":false}}`),
	"one that is made without an id":  twentytest.Page(201, text, `{"data":{"createPerson":{"name":{"firstName":"Zz"}}}}`),
	"a body shorter than it says": func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", text)
		w.Header().Set("Content-Length", "1000")
		fmt.Fprint(w, `{"data":`)
	},
	"the connection ends":  twentytest.Lost,
	"sent on with 301":     sentTo(elsewhere+"/login", 301),
	"sent on with 302":     sentTo(elsewhere+"/login", 302),
	"sent on with 303":     sentTo(elsewhere+"/login", 303),
	"sent on with 307":     sentTo(elsewhere+"/login", 307),
	"sent on with 308":     sentTo(elsewhere+"/login", 308),
	"sent on to its own":   sentTo(twentytest.Address+"/login", 302),
	"sent on to nowhere":   sentTo("", 302),
	"sent on inside":       sentTo("http://10.0.0.5/", 307),
	"an echo of our words": echo,
}

// echo answers with all that it was sent, the key too.
func echo(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", html)
	w.WriteHeader(http.StatusBadGateway)
	fmt.Fprintf(w, "<pre>%s %s %v</pre>", r.Method, r.URL, r.Header)
}

// TestWhatIsNotTwentyIsNoAnswer, at each request of a save, and the next try is whole.
func TestWhatIsNotTwentyIsNoAnswer(t *testing.T) { // ACT-AC18, design E61
	each(t, strangers, func(t *testing.T, d *driver, says http.HandlerFunc) {
		for n := range d.steps(nil, grace("m1")) {
			d := drive(t, d.Version())
			d.Net.Name("login.example", "151.101.1.69")
			d.Net.Serve("151.101.1.69:80", func(_ http.ResponseWriter, r *http.Request) {
				t.Errorf("ACT-AC18 another address was asked: %s %s, with the key %q", r.Method, r.URL, r.Header.Get("Authorization"))
			})
			d.at(n+1, func() http.HandlerFunc { return says })
			_, err := d.save(grace("m1"))
			d.ends(fmt.Sprint("in place of answer ", n+1), err, "away")
			if err != nil && !strings.Contains(err.Error(), "Twenty did not answer") {
				t.Errorf("ACT-AC18 it says %q, want that Twenty did not answer", err)
			}
			d.calm()
			d.saves(grace("m1"))
			d.whole(fmt.Sprint("a stranger's answer to request ", n+1))
			if reached := slices.Compact(d.Net.Reached()); !slices.Equal(reached, []string{twentytest.At}) {
				t.Errorf("ACT-AC18 connections were begun to %q, want Twenty alone", reached)
			}
			if t.Failed() {
				return
			}
		}
		for what, asks := range map[string]func() error{
			"a check":    func() error { _, err := d.client().Check(d.ctx); return err },
			"the fields": func() error { _, err := d.client().Fields(d.ctx); return err },
		} {
			d.Before = func(twentytest.Request) http.HandlerFunc { return says }
			err := asks()
			d.tellsNothing(err)
			d.ends(what, err, "away")
		}
	})
}

// TestWhereNobodyIsThereIsNoAnswer.
func TestWhereNobodyIsThereIsNoAnswer(t *testing.T) { // ACT-AC18, design E61
	t.Parallel()
	for _, address := range []string{"http://crm.example.com:81", "http://nobody.example"} {
		d := drive(t, twentytest.Today)
		_, err := twenty.New(d.guard, address, d.Key, d.now).Save(d.ctx, grace("m1"))
		d.tellsNothing(err)
		d.ends(address, err, "away")
	}
}

// inTime runs a test on the clock of a bubble, which goes on when everybody waits.
func inTime(t *testing.T, does func(t *testing.T, d *driver)) {
	t.Parallel()
	for name, version := range twentytest.Versions {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				d := drive(t, version)
				d.now = time.Now
				does(t, d)
			})
		})
	}
}

// TestTwentyHasTenSecondsToAnswer.
func TestTwentyHasTenSecondsToAnswer(t *testing.T) { // ACT-AC18
	inTime(t, func(t *testing.T, d *driver) {
		slow := func(d *driver, by time.Duration) {
			d.at(2, func() http.HandlerFunc { time.Sleep(by); return nil }) // on the clock of the bubble
		}
		slow(d, 9*time.Second)
		d.saves(grace("m1"))
		d.whole("an answer after 9 seconds")

		for _, by := range []time.Duration{11 * time.Second, time.Hour} {
			d.at(1, func() http.HandlerFunc { return nil })
			slow(d, by)
			begun := time.Now()
			_, err := d.save(grace("m1"))
			d.ends(fmt.Sprint("an answer after ", by), err, "away")
			if took := time.Since(begun); took > 10*time.Second || took < 9*time.Second {
				t.Errorf("ACT-AC18 it waits %s for an answer that takes %s, want 10 seconds", took, by)
			}
			time.Sleep(by)
		}
	})
}

// TestAnAnswerThatNeverComesOrNeverEndsIsGivenUp: silence, a letter every second, and one text
// that goes on and on, in a yes and in a no.
func TestAnAnswerThatNeverComesOrNeverEndsIsGivenUp(t *testing.T) { // ACT-AC18
	inTime(t, func(t *testing.T, d *driver) {
		const tooMuch = 256 << 20
		var read atomic.Int64
		onAndOn := func(status int, begin string) http.HandlerFunc {
			return func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", text)
				w.WriteHeader(status)
				fmt.Fprint(w, begin)
				read.Store(0)
				for piece := []byte(strings.Repeat("x", 1<<20)); read.Load() < tooMuch; {
					n, err := w.Write(piece)
					if read.Add(int64(n)); err != nil {
						return
					}
				}
				t.Errorf("ACT-AC18 it read all %d bytes of an answer %d that never ends", read.Load(), status)
			}
		}
		for what, says := range map[string]http.HandlerFunc{
			"silence": twentytest.Never,
			"a letter every second": func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", text)
				for r.Context().Err() == nil {
					fmt.Fprint(w, " ")
					w.(http.Flusher).Flush()
					time.Sleep(time.Second)
				}
			},
			"a yes that goes on and on": onAndOn(200, `{"zz":"`),
			"a no that goes on and on":  onAndOn(500, `{"zz":"`),
		} {
			d.at(1, func() http.HandlerFunc { return says })
			begun := time.Now()
			_, err := d.save(grace("m1"))
			d.ends(what, err, "away")
			if took := time.Since(begun); took > 10*time.Second {
				t.Errorf("ACT-AC18 %s: it waits %s, want 10 seconds at most", what, took)
			}
			const late = "it did not answer in time"
			if slow := !strings.Contains(what, "on and on"); err != nil && strings.Contains(err.Error(), late) != slow {
				t.Errorf("ACT-AC18 %s: it says %q, want %q in it: %t", what, err, late, slow)
			}
		}
	})
}

// TestWhoeverHasLessTimeIsNotHeldUp: a run has its own time, and a service that stops has none.
func TestWhoeverHasLessTimeIsNotHeldUp(t *testing.T) { // ACT-AC18
	inTime(t, func(t *testing.T, d *driver) {
		ctx, done := context.WithTimeout(d.ctx, 3*time.Second)
		defer done()
		d.ctx = ctx
		d.at(1, func() http.HandlerFunc { return twentytest.Never })
		begun := time.Now()
		_, err := d.save(grace("m1"))
		d.ends("three seconds", err, "away")
		if took := time.Since(begun); took > 3*time.Second {
			t.Errorf("ACT-AC18 it waits %s, want the 3 seconds that it had", took)
		}
	})
}

// TestTheKeyStandsInNoLogAndNoPanic, whatever goes wrong. It is not parallel, since the log is
// one for the whole program.
func TestTheKeyStandsInNoLogAndNoPanic(t *testing.T) { // ACT-AC18
	logged := ownprocess.LogOf(t)
	for name, version := range twentytest.Versions {
		for what, says := range strangers {
			d := drive(t, version)
			d.at(1, func() http.HandlerFunc { return says })
			_, err := d.save(grace("m1"))
			d.ends(name+", "+what, err, "away")
		}
		for what, happens := range theKeys {
			d := drive(t, version)
			happens(d)
			_, err := d.save(grace("m1"))
			d.ends(name+", "+what, err, "lost")
		}
		d := drive(t, version)
		c := d.client()
		if said := fmt.Sprintf("%v %+v %#v %v %+v %#v", c, c, c, *c, *c, *c); strings.Contains(said, d.Key) {
			t.Errorf("ACT-AC18 a panic that has the client in it would tell the key: %s", said)
		}
	}
	if log := logged.String(); strings.Contains(log, "zz") || strings.Contains(log, "example") {
		t.Errorf("ACT-AC18 the log has the key, or who wrote, in it: %s", log)
	}
}

// TestATwentyInsideOurNetworkIsNotCalledOnHosted, whichever way its address is written, and the
// sentence does not say what is there. It is no lost key, and nothing that a later try would
// change.
func TestATwentyInsideOurNetworkIsNotCalledOnHosted(t *testing.T) { // ACT-AC49, design E14
	t.Parallel()
	for _, host := range []string{"10.0.0.5", "127.0.0.1", "[::1]", "[::ffff:10.0.0.5]", "169.254.169.254", "2130706433", "inside.example", "both.example", "116.203.10.20"} {
		t.Run(host, func(t *testing.T) {
			t.Parallel()
			d := drive(t, twentytest.Today)
			d.guard.Own = []netip.Prefix{netip.MustParsePrefix("116.203.10.20/32")}
			d.Net.Name("inside.example", "10.0.0.5")
			d.Net.Name("both.example", "151.101.1.69 10.0.0.5")
			d.Net.Name("2130706433", "127.0.0.1")
			d.Net.ServeEveryone(func(http.ResponseWriter, *http.Request) {})
			c := twenty.New(d.guard, "http://"+host, d.Key, d.now)
			for what, asks := range map[string]func() error{
				"a save":     func() error { _, err := c.Save(d.ctx, grace("m1")); return err },
				"a check":    func() error { _, err := c.Check(d.ctx); return err },
				"the fields": func() error { _, err := c.Fields(d.ctx); return err },
			} {
				err := asks()
				d.tellsNothing(err)
				d.ends(what, err, "refused address")
				if err != nil && (strings.ContainsAny(err.Error(), "0123456789") || strings.Contains(err.Error(), "example")) {
					t.Errorf("ACT-AC49 %s: the sentence says what is there: %q", what, err)
				}
			}
			if reached := d.Net.Reached(); len(reached) > 0 {
				t.Errorf("ACT-AC49 connections were begun to %q", reached)
			}
		})
	}
}

// TestATwentyThatLeadsInsideLaterIsNotCalledThen: a name is judged at each request.
func TestATwentyThatLeadsInsideLaterIsNotCalledThen(t *testing.T) { // ACT-AC49, design E14
	both(t, func(t *testing.T, d *driver) {
		d.saves(grace("m1"))
		d.Net.Name("crm.example.com", strings.TrimSuffix(twentytest.At, ":80"), "10.0.0.5")
		d.Net.Forget()
		_, err := d.save(grace("m2"))
		d.ends("a name that changes", err, "refused address")
		if reached := d.Net.Reached(); !slices.Equal(reached, []string{twentytest.At}) {
			t.Errorf("ACT-AC49 connections were begun to %q, want one to where it led at first", reached)
		}
	})
}

// TestAnInstallsTwentyMayStandAtHome.
func TestAnInstallsTwentyMayStandAtHome(t *testing.T) { // ACT-AC49, ACT-R23
	both(t, func(t *testing.T, d *driver) {
		home := httptest.NewServer(d.Handler())
		defer home.Close()
		c := twenty.New(reach.Guard{Open: true}, home.URL, d.Key, d.now)
		if _, err := c.Save(d.ctx, grace("m1")); err != nil {
			t.Fatalf("ACT-AC49 an install's Twenty on this computer: %v", err)
		}
		d.whole("a Twenty at home")
	})
}
