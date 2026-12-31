package usage

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/internal/usage/usagetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What becomes of events as the program ends, how many wait at most, and what the log may not name (T69 of phase 6; E16).

// ends waits until nothing is under way any more.
func ends(t *testing.T, work *underway.Work) {
	t.Helper()
	ctx, done := context.WithTimeout(context.Background(), support.Hangs)
	defer done()
	if left := work.Wait(ctx); len(left) > 0 {
		t.Errorf("E16 after %v there is %v under way", support.Hangs, left)
	}
}

// takes is OpenPanel, which counts the event that came last: one comes after another.
func (c *counts) takes(w http.ResponseWriter) {
	all := c.panel.All()
	usagetest.Takes(w, all[len(all)-1].Number)
}

// stopsWith is a stop while the first of so many steps is with OpenPanel, which goes on to answer them like this.
func (c *counts) stopsWith(steps int, says http.HandlerFunc) {
	c.t.Helper()
	open := make(chan struct{})
	c.panel.Answers(func(w http.ResponseWriter, _ *http.Request) { <-open; c.takes(w) })
	for n := range steps {
		c.Step(FirstForm, numbered(n), "")
	}
	support.Comes(c.t, "the first of them", func() (any, bool) { n := len(c.came()); return n, n > 0 })
	c.work.Stop()
	c.panel.Answers(says)
	close(open)
	ends(c.t, c.work)
}

// TestAStopLetsWhatWaitsGoOutWhileOpenPanelAnswers: a restart right after a step loses it not.
func TestAStopLetsWhatWaitsGoOutWhileOpenPanelAnswers(t *testing.T) { // LCH-R6, E16
	t.Parallel()
	c := newCounts(t)
	c.stopsWith(3, nil)
	if n := len(c.came()); n != 3 {
		t.Errorf("E16 of 3 events that waited as the program ended, %d were sent", n)
	}
}

// TestAfterAStopTheFirstThatFailsIsTheLast: the program is about to end, and OpenPanel is in trouble.
func TestAfterAStopTheFirstThatFailsIsTheLast(t *testing.T) { // LCH-R6, E16
	said := ownprocess.LogOf(t)
	c := newCounts(t)
	const told = 100
	c.stopsWith(told, func(w http.ResponseWriter, _ *http.Request) {
		if len(c.panel.All()) < 3 {
			c.takes(w)
			return
		}
		http.Error(w, "zz", http.StatusInternalServerError)
	})
	if n := len(c.came()); n != 3 {
		t.Errorf("E16 the third event after a stop failed, and %d were sent", n)
	}
	if n, lines := dropped(said.String()); n != told-3 || lines != 1 {
		t.Errorf("E16 the log says in %d lines that %d were dropped, want %d in one", lines, n, told-3)
	}
}

// TestAfterAStopNoneBeginsLaterThanTwoSeconds, also where each arrives. An answer takes a tenth of a second at least, so that
// no more than 20 fit into that time, however slow this computer is.
func TestAfterAStopNoneBeginsLaterThanTwoSeconds(t *testing.T) { // LCH-R6, E16
	said := ownprocess.LogOf(t)
	c := newCounts(t)
	const told = 200
	c.stopsWith(told, func(w http.ResponseWriter, _ *http.Request) {
		<-time.After(100 * time.Millisecond) // it is slow: nothing waits for this
		c.takes(w)
	})
	came := len(c.came())
	if came < 2 || came > 22 { // with the one that was under way, and the one that begins at the last moment
		t.Errorf("E16 after a stop %d of %d were sent, each in a tenth of a second; want those of two seconds", came, told)
	}
	if n, _ := dropped(said.String()); n != told-came {
		t.Errorf("E16 %d were sent and %d are said to be dropped, of %d", came, n, told)
	}
}

// TestNoMoreThan256EventsWait: the newest are dropped, and the log says how many.
func TestNoMoreThan256EventsWait(t *testing.T) { // LCH-R6, E16
	said := ownprocess.LogOf(t)
	c := newCounts(t)
	letGo := c.panel.Holds(t)
	c.Step(FirstForm, numbered(0), "")
	c.comes(numbered(0)) // and waits no longer
	for n := range 256 + 10 {
		c.Step(FirstForm, numbered(n+1), "")
	}
	letGo()
	c.comes(numbered(256))
	c.fence()
	if all := c.came(); len(all) != 257 || all[256].Number != numbered(256) {
		t.Errorf("E16 with one on its way and 266 behind it %d were sent, the last %s; want the first 257", len(all), all[len(all)-1])
	}
	if n, _ := dropped(said.String()); n != 10 {
		t.Errorf("E16 the log says that %d were dropped, want 10", n)
	}
}

// TestTheLogSaysOnceAMinuteThatEventsAreDropped, while more of them come than are sent: whoever floods the website doesn't fill it.
func TestTheLogSaysOnceAMinuteThatEventsAreDropped(t *testing.T) { // LCH-R6, E16
	said := ownprocess.LogOf(t)
	c := newCounts(t)
	const minutes, each = 3, 50
	c.panel.Answers(func(w http.ResponseWriter, _ *http.Request) { // for one that is sent there come two
		n := len(c.panel.All())
		if n <= minutes*each {
			c.itIs(aNoon.Add(time.Duration(n) * time.Minute / each))
			c.Step(FirstForm, numbered(n), "")
			c.Step(FirstForm, numbered(n), "")
		}
		c.takes(w)
	})
	for n := range 256 + 10 {
		c.Step(FirstForm, numbered(n), "")
	}
	support.Comes(t, "all that waits to be sent", func() (any, bool) { n := c.panel.Over(); return n, n >= minutes*each+256 })
	c.fence()
	if n, lines := dropped(said.String()); n < minutes*each || lines < minutes || lines > minutes+3 {
		t.Errorf("E16 in %d minutes the log says in %d lines that %d events were dropped, want a line for each minute", minutes, lines, n)
	}
}

// TestTheLogSaysOnceAMinuteThatEventsAreLost, the first at once: an outage of a day doesn't fill it.
func TestTheLogSaysOnceAMinuteThatEventsAreLost(t *testing.T) { // LCH-R6, E16
	said := ownprocess.LogOf(t)
	c := newCounts(t)
	loses := func(n int, at time.Time) { // the time goes on as the first is answered: by then all before it are told
		c.panel.Answers(func(w http.ResponseWriter, r *http.Request) {
			c.itIs(at)
			saysThat(502, "text/plain", "zz-its-own-words")(w, r)
		})
		for range n {
			before := c.panel.Over()
			c.Step(FirstForm, aNumber, "")
			support.Comes(t, "an event to be answered", func() (any, bool) { n := c.panel.Over(); return n, n > before })
		}
	}
	says := func(when string, want ...string) {
		t.Helper()
		var got []string
		support.Comes(t, "the lines of "+when, func() (any, bool) {
			got = regexp.MustCompile(`usage: .*`).FindAllString(said.String(), -1)
			return got, len(got) >= len(want)
		})
		if len(got) != len(want) {
			t.Fatalf("E16 %s the log says %q, want %q", when, got, want)
		}
		for n, line := range got {
			if !strings.Contains(line, want[n]) || !strings.Contains(line, "502") {
				t.Errorf("E16 %s line %d of the log is %q, want %q and why", when, n+1, line, want[n])
			}
		}
	}
	loses(1, aNoon)
	says("after the first", "an event was not counted: ")
	loses(20, aNoon.Add(time.Minute-time.Second))
	says("in the same minute", "an event was not counted: ")
	loses(1, aNoon.Add(time.Minute))
	says("a minute later", "an event was not counted: ", "21 events were not counted, the last: ")
	loses(5, aNoon.Add(time.Minute))
	c.panel.Answers(func(w http.ResponseWriter, _ *http.Request) { // it is back, and what was lost meanwhile is still said
		c.itIs(aNoon.Add(2 * time.Minute))
		c.takes(w)
	})
	c.fence()
	says("when it is back", "an event was not counted: ", "21 events", "5 events were not counted, the last: ")
}

// TestAStopSaysWhatTheLogWasNotToldYet: events were lost within a minute of the last line about them, and as the program ends
// nothing waits that would be the occasion to say it.
func TestAStopSaysWhatTheLogWasNotToldYet(t *testing.T) { // LCH-R6, E16
	said := ownprocess.LogOf(t)
	for more, want := range map[int]string{0: "", 1: "an event was not counted: ", 7: "7 events were not counted, the last: "} {
		said.Reset()
		c := newCounts(t)
		c.panel.Answers(saysThat(502, "text/plain", "zz-its-own-words"))
		loses := func() {
			before := c.panel.Over()
			c.Step(FirstForm, aNumber, "")
			support.Comes(t, "an event to be lost, and the sender to have nothing more to do", func() (any, bool) {
				n := c.panel.Over()
				c.held.Lock()
				defer c.held.Unlock()
				return n, n > before && !c.sending
			})
		}
		lines := func() []string { return regexp.MustCompile(`usage: .*`).FindAllString(said.String(), -1) }
		loses()
		for range more {
			loses()
		}
		if got := lines(); len(got) != 1 {
			t.Fatalf("E16 before the stop the log says %q, want one line of the first", got)
		}
		c.work.Stop()
		ends(t, c.work)
		got := lines()[1:]
		if want == "" && len(got) > 0 || want != "" && (len(got) != 1 || !strings.Contains(got[0], want) || !strings.Contains(got[0], "502")) {
			t.Errorf("E16 with %d lost since the last line, a stop adds %q to the log, want %q and why (nothing: no line)", more, got, want)
		}
	}
}

// TestAStopAfterEverythingWasCountedSaysNothing: also where nothing was ever sent.
func TestAStopAfterEverythingWasCountedSaysNothing(t *testing.T) { // LCH-R6, E16
	said := ownprocess.LogOf(t)
	for _, steps := range []int{0, 2} {
		c := newCounts(t)
		for n := range steps {
			c.Step(FirstForm, numbered(n), "")
		}
		if steps > 0 {
			c.fence()
		}
		c.work.Stop()
		ends(t, c.work)
	}
	if strings.Contains(said.String(), "usage: ") {
		t.Errorf("E16 nothing was lost, and a stop says %q", said.String())
	}
}

// TestAHundredThousandVisitorsOfADayAreKnownAgain, and those after them are counted all the same: only the way from their
// visit to their account isn't seen.
func TestAHundredThousandVisitorsOfADayAreKnownAgain(t *testing.T) { // LCH-R6, E15, E16
	ownprocess.LogOf(t)
	c := newCounts(t)
	at := func(n int) Visitor {
		return Visitor{Address: fmt.Sprintf("%d.%d.%d.7", 11+n/65536, n/256%256, n%256), Browser: "Mozilla/5.0 (X11; Linux x86_64) Chrome/139.0"}
	}
	letGo := c.panel.Holds(t)
	const most = 100_000
	for n := range most + 1 {
		c.Visit(at(n), ourSite+"/", "")
	}
	letGo()
	for _, n := range []int{0, most / 2, most - 1} {
		if c.NumberOf(at(n)) == "" {
			t.Errorf("E15 visitor %d of a day is not known again", n+1)
		}
	}
	if got := c.NumberOf(at(most)); got != "" {
		t.Errorf("E16 visitor %d of a day is still kept", most+1)
	}
	support.Comes(t, "what waited to be sent", func() (any, bool) { n := c.panel.Over(); return n, n >= 256 })
	c.Visit(at(most), ourSite+"/pricing", "")
	c.fence()
	if all := c.came(); all[len(all)-1].Page != ourSite+"/pricing" {
		t.Errorf("E16 one more visit of visitor %d is not counted, and the last is %s", most+1, all[len(all)-1])
	}
	c.itIs(aNoon.Add(24 * time.Hour))
	c.Visit(at(most), ourSite+"/", "")
	if c.NumberOf(at(most)) == "" {
		t.Error("E16 on the next day there is still no room for anybody")
	}
}

// writesRaw has OpenPanel send these bytes, whatever they are, and hang up.
func writesRaw(text string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		on, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			panic(err)
		}
		_, _ = io.WriteString(on, text)
		_ = on.Close()
	}
}

// TestTheLogNamesNoSettingOfOpenPanel, whatever goes wrong on the way there, and says no word of what was answered: an error of
// the network says by itself where it was, and one of HTTP what it couldn't read, which may be the secret that was sent.
func TestTheLogNamesNoSettingOfOpenPanel(t *testing.T) { // LCH-R6, LCH-R7, E16
	said := ownprocess.LogOf(t)
	c := newCounts(t)
	strange := httptest.NewUnstartedServer(http.NotFoundHandler()) // whose certificate nobody knows
	strange.Config.ErrorLog = nil
	strange.StartTLS()
	t.Cleanup(strange.Close)
	const its = "zz-its-own-words-" + usagetest.Secret
	for what, one := range map[string]struct {
		address string
		says    http.HandlerFunc
	}{
		"nobody listens there":             {"http://127.0.0.1:1", nil},
		"the name is not known":            {"http://zz-panel.invalid", nil},
		"the port is none":                 {c.panel.URL + "0", nil},
		"the certificate is a strange one": {strange.URL, nil},
		"it is no https there":             {strings.Replace(c.panel.URL, "http:", "https:", 1), nil},
		"it hangs up":                      {c.panel.URL, hangsUp},
		"it breaks off":                    {c.panel.URL, breaksOff},
		"it says nothing":                  {c.panel.URL, func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }},
		"it leads elsewhere":               {c.panel.URL, func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, c.panel.URL+"/zz-panel", 307) }},
		"it says 401":                      {c.panel.URL, saysThat(401, "text/plain", usagetest.Secret)},
		"it says no status":                {c.panel.URL, writesRaw(its + "\r\n\r\n")},
		"it says a strange status":         {c.panel.URL, writesRaw("HTTP/1.1 " + its + "\r\n\r\n")},
		"it speaks no HTTP":                {c.panel.URL, writesRaw(its + "/9.9 200 OK\r\n\r\n")},
		"its head is no head":              {c.panel.URL, writesRaw("HTTP/1.1 200 OK\r\n" + its + "\r\n\r\n")},
		"it says a strange length":         {c.panel.URL, writesRaw("HTTP/1.1 200 OK\r\nContent-Length: " + its + "\r\n\r\n")},
		"it cuts in a strange way":         {c.panel.URL, writesRaw("HTTP/1.1 200 OK\r\nTransfer-Encoding: " + its + "\r\n\r\n")},
		"its pieces are none":              {c.panel.URL, writesRaw("HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n" + its + "\r\n")},
		"it leads nowhere":                 {c.panel.URL, writesRaw("HTTP/1.1 302 Found\r\nContent-Length: 0\r\nLocation: http://[" + its + "\r\n\r\n")},
		"it leads nowhere, for good":       {c.panel.URL, writesRaw("HTTP/1.1 308 " + its + "\r\nContent-Length: 0\r\nLocation: :" + its + "\r\n\r\n")},
		"it says less than it promised":    {c.panel.URL, writesRaw("HTTP/1.1 200 " + its + "\r\nContent-Length: 900\r\n\r\n{\"deviceId\":\"" + its + "\"}")},
	} {
		said.Reset()
		c.panel.Answers(one.says)
		work := new(underway.Work)
		New(Options{Address: one.address, ID: usagetest.ID, Secret: usagetest.Secret, Work: work, Now: time.Now}).Step(SignedUp, aNumber, "")
		ends(t, work)
		var ours []string // the lines of the program: the server of the test has some too
		for _, line := range strings.Split(said.String(), "\n") {
			if strings.Contains(line, "usage: ") {
				ours = append(ours, line)
			}
		}
		if len(ours) != 1 || !strings.Contains(ours[0], "an event was not counted: ") {
			t.Errorf("E16 where %s the log says %q, want one line that an event was not counted", what, ours)
		}
		port := func(of string) string { return of[strings.LastIndex(of, ":")+1:] }
		for _, word := range []string{"127.0.0.1", "zz-panel", "/api/track", port(strange.URL), port(c.panel.URL), "zz-its-own-words", usagetest.ID, usagetest.Secret, aNumber} {
			if strings.Contains(strings.Join(ours, "\n"), word) {
				t.Errorf("LCH-R7 where %s the log names %q: %q", what, word, ours)
			}
		}
	}
}
