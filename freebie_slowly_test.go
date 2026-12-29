package main

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Somebody who takes the file of a freebie slowly, or not at all (T41 of phase 4). They keep nobody
// else out, and are let go after a time. The program's server is the real one with its real times,
// on a clock that goes on only when everybody waits, so a minute or an hour is one however busy the
// computer is; the last two tests have real connections. The numbers are those of the task.

const (
	downloadsOfOnePlace = 6
	downloadsOfAll      = 64
	aMinuteForMore      = time.Minute // for the next piece of a file
	anHourForAll        = time.Hour
)

// downloading is a file that somebody asked for, of whose answer the heads were read.
type downloading struct {
	t    *testing.T
	conn net.Conn
	resp *http.Response
}

// asksForFile asks for something as somebody at an address does, and reads no more than the heads
// of the answer and the four kilobytes they came in.
func asksForFile(t *testing.T, conn net.Conn, path, from string) *downloading {
	t.Helper()
	t.Cleanup(func() { conn.Close() })
	if _, err := fmt.Fprintf(conn, "GET %s HTTP/1.1\r\nHost: example.com\r\nX-Forwarded-For: %s\r\nAccept: text/html\r\nConnection: close\r\n\r\n", path, from); err != nil {
		t.Fatal(err)
	}
	resp, err := http.ReadResponse(bufio.NewReader(conn), nil)
	if err != nil {
		t.Fatalf("ACT-AC33 %s, asked for from %s, is not answered: %v", path, from, err)
	}
	return &downloading{t, conn, resp}
}

// isUnderWay fails unless the file is being sent.
func (d *downloading) isUnderWay(what string) {
	d.t.Helper()
	if d.resp.StatusCode != http.StatusOK || !strings.HasPrefix(d.resp.Header.Get("Content-Disposition"), "attachment") {
		d.t.Fatalf("ACT-AC33 %s is answered %d %q, want the file", what, d.resp.StatusCode, d.resp.Header.Get("Content-Disposition"))
	}
}

// rest is what still comes, and how that ends.
func (d *downloading) rest() (answer, error) {
	d.t.Helper()
	body, err := io.ReadAll(d.resp.Body)
	d.conn.Close()
	a := answer{status: d.resp.StatusCode, to: d.resp.Header.Get("Location"), header: d.resp.Header, cookies: d.resp.Cookies(), body: string(body)}
	if strings.HasPrefix(d.resp.Header.Get("Content-Type"), "text/html") {
		a.elements, a.words = readHTML(a.body)
	}
	return a, err
}

// isTooMany fails unless it is answered with the page for whoever asks too often, whole, and with
// nothing of a file.
func (d *downloading) isTooMany(what string) {
	d.t.Helper()
	if d.resp.StatusCode == http.StatusOK {
		d.t.Fatalf("ACT-AC33 %s is given too, want the page that says that these are too many", what)
	}
	a, err := d.rest()
	if err != nil {
		d.t.Errorf("ACT-AC33 %s: the page breaks off: %v", what, err)
	}
	ownPage(d.t, "ACT-AC33 "+what, a, http.StatusTooManyRequests, `(?i)too (often|many)`, `Try again in a moment`)
	if got := a.header.Get("Content-Disposition"); got != "" {
		d.t.Errorf("ACT-AC33 %s: a page has Content-Disposition %q", what, got)
	}
}

// overAt has each answer of these routes that gives a file told of when the program is done with it.
func overAt(routes http.Handler) (http.Handler, <-chan time.Time) {
	over := make(chan time.Time, 1000)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/file") {
			defer func() { over <- time.Now() }()
		}
		routes.ServeHTTP(w, r)
	}), over
}

// aServiceThatGives is the service, where a form of Acme gives a file at path and Boxworks has a
// form of its own.
func aServiceThatGives(t *testing.T, content []byte) (h *hosted, path string) {
	t.Helper()
	h = theService(t, nil)
	h.addsForm(h.acme, store.Form{ID: "f1", Name: "Contact"})
	h.addsForm(h.box, store.Form{ID: "f9", Name: "Contact"})
	h.hasFreebies(true)
	h.gives(h.acme, "f1", "list.pdf", content)
	_, path, _ = isGiven(t, h, 1, "f1", elif)
	return h, path + "/file"
}

// eachGives runs a test on the service and on an install, each of which gives this file at path.
func eachGives(t *testing.T, content []byte, test func(t *testing.T, routes http.Handler, path string)) {
	t.Helper()
	aFolderOfTwo(t, t.TempDir()) // what every test shares is made by the real clock
	shippedTemplates(t)
	for where, made := range map[string]func(t *testing.T) (http.Handler, string){
		"the service": func(t *testing.T) (http.Handler, string) { return aServiceThatGives(t, content) },
		"an install": func(t *testing.T) (http.Handler, string) {
			r, s := testRouter(t)
			aForm(t, s, "f1", "Contact")
			givesFile(t, s, "f1", "list.pdf", content)
			_, path, _ := isGiven(t, r, 1, "f1", elif)
			return r, path + "/file"
		},
	} {
		t.Run(where, func(t *testing.T) {
			t.Parallel()
			onAClockThatStands(t, func(t *testing.T) {
				routes, path := made(t)
				test(t, routes, path)
			})
		})
	}
}

// TestWhileDownloadsHangOthersCanSendAForm: as many downloads as may be are asked for and not read,
// with room for as many posts as there are of them, and none more. Whoever sends a form meanwhile
// has their minutes for it as ever, to either organization, and from the place of a download too.
func TestWhileDownloadsHangOthersCanSendAForm(t *testing.T) { // ACT-AC33, ORG-AC30, E3
	t.Parallel()
	aFolderOfTwo(t, t.TempDir())
	shippedTemplates(t)
	onAClockThatStands(t, func(t *testing.T) {
		h, path := aServiceThatGives(t, someBytes(300<<10))
		h.visitorsUseAll(downloadsOfAll)
		routes, over := overAt(h)
		connect := overPipes(t, routes)
		for n := range downloadsOfAll {
			asksForFile(t, connect(), path, fmt.Sprintf("198.51.100.%d", n/downloadsOfOnePlace+1)).isUnderWay(fmt.Sprintf("download %d", n+1))
		}
		defer support.Passes(20 * time.Second) // until whoever is cut off has seen it
		// Longer than whoever has no place of their own is waited for, and shorter than a download is.
		post := func(form, from string) <-chan wasTold {
			return slowPost{path: "/f/" + form, kind: urlencoded, says: []string{"Accept: text/html", "Connection: close", "X-Forwarded-For: " + from},
				body: []string{"email=zz-meanwhile", "%40example.com&message=", "zz-meanwhile"}, pause: 8 * time.Second}.sends(connect())
		}
		for what, came := range map[string]<-chan wasTold{
			"to the same form":                            post("f1", "203.0.113.200"),
			"to another organization":                     post("f9", "203.0.113.201"),
			"to the same form from a downloader's place":  post("f1", "198.51.100.1"),
			"to another organization from the same place": post("f9", "198.51.100.1"),
		} {
			if got := <-came; got.status != http.StatusFound || got.err != nil || got.answered < 16*time.Second {
				t.Errorf("ORG-AC30 %d downloads hang, and a message %s is answered %d, %v after %v; want it taken", downloadsOfAll, what, got.status, got.err, got.answered)
			}
		}
		if n := len(over); n > 0 {
			t.Fatalf("%d downloads were over meanwhile, so this tests nothing", n)
		}
		for id, form := range map[string]string{h.acme: "f1", h.box: "f9"} {
			h.in(id, func(s *store.Store) {
				if n := value(t, s.DB(), "SELECT count(*) FROM submissions WHERE form_id = ? AND instr(data, 'zz-meanwhile') > 0", form); n != "2" {
					t.Errorf("ORG-AC30 %d downloads hang, and of two messages to %s %s are kept", downloadsOfAll, form, n)
				}
			})
		}
	})
}

// TestOnePlaceHasSixDownloadsAtOnce: the seventh is told so, wherever in that place it is, until one
// of the six is over, however that came. Another place has its own.
func TestOnePlaceHasSixDownloadsAtOnce(t *testing.T) { // ACT-AC33
	t.Parallel()
	content := someBytes(300 << 10)
	aFolderOfTwo(t, t.TempDir())
	shippedTemplates(t)
	for how, ends := range map[string]func(t *testing.T, one *downloading){
		"it is read to its end": func(t *testing.T, one *downloading) {
			if a, err := one.rest(); err != nil || a.body != string(content) {
				t.Errorf("ACT-AC33 the first of six has %d bytes, %v; want all %d", len(a.body), err, len(content))
			}
		},
		"its reader leaves":   func(_ *testing.T, one *downloading) { one.conn.Close() },
		"nobody reads it":     func(*testing.T, *downloading) { support.Passes(aMinuteForMore) },
		"one after the other": nil,
	} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			onAClockThatStands(t, func(t *testing.T) {
				h, path := aServiceThatGives(t, content)
				routes, over := overAt(h)
				connect := overPipes(t, routes)
				if ends == nil {
					for n := range 3 * downloadsOfOnePlace {
						if a, err := asksForFile(t, connect(), path, "198.51.100.1").rest(); err != nil || a.body != string(content) {
							t.Fatalf("ACT-AC33 one after the other, download %d is answered %d with %d bytes, %v", n+1, a.status, len(a.body), err)
						}
						support.Within(t, support.Hangs, over, "the program to be done with it")
					}
					return
				}
				// All of a /64 are one place on the service.
				from := func(n int) string { return fmt.Sprintf("2001:db8:7:1::%x", n+1) }
				var six []*downloading
				for n := range downloadsOfOnePlace {
					one := asksForFile(t, connect(), path, from(n))
					one.isUnderWay(fmt.Sprintf("download %d of one place", n+1))
					six = append(six, one)
				}
				asksForFile(t, connect(), path, from(6)).isTooMany("the seventh download of one place at once")
				asksForFile(t, connect(), path, "198.51.100.2").isUnderWay("a download of another place")
				if a, err := asksForFile(t, connect(), strings.TrimSuffix(path, "/file"), from(6)).rest(); err != nil || a.status != http.StatusOK || !strings.Contains(a.words, "list.pdf") {
					t.Errorf("ACT-AC33 beside six downloads the page of thanks is answered %d %q, %v", a.status, a.words, err)
				}
				for len(over) > 0 {
					<-over // of the one that was refused
				}
				ends(t, six[0])
				select {
				case <-over:
				case <-time.After(time.Second):
					t.Fatalf("ACT-AC33 %s, and the program is not done with it", how)
				}
				asksForFile(t, connect(), path, from(6)).isUnderWay("the seventh, once one of the six is over")
			})
		})
	}
}

// TestTheServiceHasSixtyFourDownloadsAtOnce, of all organizations and places together.
func TestTheServiceHasSixtyFourDownloadsAtOnce(t *testing.T) { // ACT-AC33
	t.Parallel()
	aFolderOfTwo(t, t.TempDir())
	shippedTemplates(t)
	onAClockThatStands(t, func(t *testing.T) {
		h, path := aServiceThatGives(t, someBytes(300<<10))
		h.gives(h.box, "f9", "guide.pdf", someBytes(200<<10))
		_, other, _ := isGiven(t, h, 2, "f9", elif)
		both := []string{path, other + "/file"}
		connect := overPipes(t, h)
		from := func(n int) string { return fmt.Sprintf("198.51.100.%d", n/downloadsOfOnePlace+1) }
		var all []*downloading
		for n := range downloadsOfAll {
			one := asksForFile(t, connect(), both[n%2], from(n))
			one.isUnderWay(fmt.Sprintf("download %d", n+1))
			all = append(all, one)
		}
		for _, path := range both {
			asksForFile(t, connect(), path, "198.51.100.200").isTooMany("a download beyond 64 at once")
		}
		if a, err := all[downloadsOfAll-1].rest(); err != nil || a.status != http.StatusOK {
			t.Errorf("ACT-AC33 the last of 64 downloads ends with %v", err)
		}
		support.Passes(time.Second) // until the program has seen that it is over
		asksForFile(t, connect(), path, "198.51.100.200").isUnderWay("a download once one of 64 is over")
		asksForFile(t, connect(), path, "198.51.100.201").isTooMany("the next one after it")
	})
}

// TestADownloadOfWhichNothingIsTakenIsEndedAfterAMinute, however much of it was taken before, and its
// organization can be closed then. Whoever goes on in less than that has all of it.
func TestADownloadOfWhichNothingIsTakenIsEndedAfterAMinute(t *testing.T) { // ACT-AC33, F7, E12
	t.Parallel()
	content := someBytes(1 << 20)
	eachGives(t, content, func(t *testing.T, routes http.Handler, path string) {
		counted, over := overAt(routes)
		connect := overPipes(t, counted)
		for n, first := range []int64{0, 100 << 10, 900 << 10} {
			one := asksForFile(t, connect(), path, fmt.Sprintf("198.51.100.%d", n+1))
			one.isUnderWay("the file")
			if _, err := io.CopyN(io.Discard, one.resp.Body, first); err != nil {
				t.Fatal(err)
			}
			began := time.Now()
			select {
			case at := <-over:
				if took := at.Sub(began); took < aMinuteForMore-time.Second || took > aMinuteForMore+time.Second {
					t.Errorf("ACT-AC33 %d bytes were taken and then nothing, and the download is ended after %v, want a minute", first, took)
				}
			case <-time.After(24 * time.Hour):
				t.Fatalf("ACT-AC33 %d bytes were taken and then nothing, and a day later the download goes on", first)
			}
			if a, err := one.rest(); err == nil || int(first)+len(a.body) >= len(content) {
				t.Errorf("ACT-AC33 a download that was ended has %d bytes more, %v; want that it can be seen", len(a.body), err)
			}
		}
		if h, hosted := routes.(*hosted); hosted {
			h.closesAll()
		}
		one := asksForFile(t, connect(), path, "198.51.100.9")
		got, err := one.takes(100<<10, 50*time.Second)
		if err != nil || string(got) != string(content) {
			t.Errorf("ACT-AC33 whoever goes on after 50 seconds each time has %d bytes of %d, %v", len(got), len(content), err)
		}
	})
}

// takes reads so many bytes at a time, and waits before each time.
func (d *downloading) takes(bytes int64, each time.Duration) (got []byte, err error) {
	var all strings.Builder
	for err == nil {
		time.Sleep(each)
		_, err = io.CopyN(&all, d.resp.Body, bytes)
	}
	if err == io.EOF {
		err = nil
	}
	return []byte(all.String()), err
}

// TestADownloadLastsAnHourAtMost: a slow phone has the largest file there may be in 43 minutes.
// Whoever would take more than an hour, and never waits a minute, is let go when that is over.
func TestADownloadLastsAnHourAtMost(t *testing.T) { // ACT-AC33, F7
	t.Parallel()
	content := someBytes(tenMegabytes)
	eachGives(t, content, func(t *testing.T, routes http.Handler, path string) {
		counted, over := overAt(routes)
		connect := overPipes(t, counted)
		phone := asksForFile(t, connect(), path, "198.51.100.1")
		if got, err := phone.takes(4<<10, time.Second); err != nil || string(got) != string(content) {
			t.Errorf("ACT-AC33 a phone that takes 4 KB each second has %d bytes of %d, %v", len(got), len(content), err)
		}
		support.Within(t, support.Hangs, over, "the end of a download")
		slower := asksForFile(t, connect(), path, "198.51.100.1")
		began := time.Now()
		got, err := slower.takes(2<<10, time.Second)
		if err == nil || len(got) >= len(content) {
			t.Errorf("ACT-AC33 whoever takes 2 KB each second has %d bytes of %d, %v after %v; want that it is ended after an hour", len(got), len(content), err, time.Since(began))
		}
		if lasted := support.Within(t, support.Hangs, over, "the end of a download that takes too long").Sub(began); lasted < anHourForAll-aMinuteForMore || lasted > anHourForAll+time.Second {
			t.Errorf("ACT-AC33 whoever takes 2 KB each second is let go after %v, want an hour", lasted)
		}
	})
}

// ---- over real connections ----

// fetches asks a program for the file over a real connection, and reads the first of it.
func fetches(t *testing.T, site, path, from string) *downloading {
	t.Helper()
	conn := dial(t, site)
	if err := conn.SetDeadline(time.Now().Add(support.Hangs)); err != nil {
		t.Fatal(err)
	}
	return asksForFile(t, conn, path, from)
}

// TestADownloadThatNobodyReadsGivesItsPlaceBack, where the system keeps some of it on the way.
func TestADownloadThatNobodyReadsGivesItsPlaceBack(t *testing.T) { // ACT-AC33, F7
	// Not beside others, which would have this time too.
	was := takenWithin
	takenWithin = "2s"
	t.Cleanup(func() { takenWithin = was })
	content := someBytes(tenMegabytes)
	h, path := aServiceThatGives(t, content)
	site, _, _ := isServed(t, h)
	var six []*downloading
	for n := range downloadsOfOnePlace {
		one := fetches(t, site, path, "198.51.100.1")
		one.isUnderWay(fmt.Sprintf("download %d of one place", n+1))
		six = append(six, one)
	}
	if err := support.Until("another download of that place to be let in", func() (bool, string, error) {
		one := fetches(t, site, path, "198.51.100.1")
		defer one.conn.Close()
		return one.resp.StatusCode == http.StatusOK, one.resp.Status, nil
	}); err != nil {
		t.Fatalf("ACT-AC33 %v", err)
	}
	ended := 0
	for _, one := range six {
		if a, err := one.rest(); err != nil && len(a.body) < len(content) {
			ended++
		}
	}
	if ended == 0 {
		t.Errorf("ACT-AC33 with %d downloads that nobody reads another is let in, and none of them was ended", downloadsOfOnePlace)
	}
}

// timed is an answer that knows since when a piece of it is being written.
type timed struct {
	http.ResponseWriter
	since *atomic.Int64 // zero is that none is
}

func (w timed) Write(p []byte) (int, error) {
	w.since.Store(time.Now().UnixNano())
	defer w.since.Store(0)
	return w.ResponseWriter.Write(p)
}

func (w timed) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// TestAStopIsNotHeldUpByADownloadThatHangs: it may take ten minutes here, and is over long before
// the download would be ended.
func TestAStopIsNotHeldUpByADownloadThatHangs(t *testing.T) { // ACT-AC33, F7
	// Not beside others, which would have this time too.
	was := stopWithin
	stopWithin = "10m"
	t.Cleanup(func() { stopWithin = was })
	h, path := aServiceThatGives(t, someBytes(tenMegabytes))
	var since atomic.Int64
	site, stops, ended := isServed(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { h.ServeHTTP(timed{w, &since}, r) }))
	one := fetches(t, site, path, "198.51.100.1")
	one.isUnderWay("the file")
	if err := support.Until("a piece that has been written for a second", func() (bool, string, error) {
		at := since.Load()
		return at != 0 && time.Since(time.Unix(0, at)) > time.Second, "none is", nil
	}); err != nil {
		t.Fatal(err)
	}
	h.work.Stop() // the work of the service and of the server are one in the program
	stops()
	select {
	case err := <-ended:
		if err != nil {
			t.Errorf("F7 the stop: %v", err)
		}
	case <-time.After(longest):
		t.Errorf("F7 somebody reads nothing of a download, and %v after it was told to the program has not stopped", longest)
		one.conn.Close()
		support.Within(t, support.Hangs, ended, "the stop to be over, once the reader has left")
	}
}
