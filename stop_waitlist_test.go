package main

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/broadcaster"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// F7, S1: an email to a waitlist that is under way when the program ends, however it
// ends. Before it is handed over its row says so, and what a start finds under way is
// not sent again.

// silentFrom is a mail server that takes the first email it gets, and from this step
// of the second on says nothing: "" is before its first word, "RCPT" when it is told
// the address, "." when it has the email, "QUIT" when it has said that it took it.
func silentFrom(t *testing.T, at string) (box *postbox.Box, reached func() bool) {
	t.Helper()
	var emails atomic.Int32
	var said atomic.Bool
	says := func(step string) string {
		if emails.Load() != 2 || step != at {
			return ""
		}
		said.Store(true)
		return "hold"
	}
	box = postbox.Start(t, &postbox.Box{
		Step: func(step string) string {
			if step == "" {
				emails.Add(1) // each comes on a connection of its own
			}
			return says(step)
		},
		Answer: func(postbox.Mail) string { return says(".") },
	})
	// An email that it holds is counted only after it was asked what to answer.
	return box, func() bool { return said.Load() && (at != "." || len(box.Held()) > 0) }
}

// aboutTheEmail starts the program once more and reads the page about the email to all.
func (p *program) aboutTheEmail(t *testing.T) answer {
	t.Helper()
	site := p.start(t)
	defer p.stop()
	const path = "/admin/waitlists/wl/broadcasts/b1"
	resp, err := signIn(t, site, "ada", passphrase).client.Get(site + path)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("F7 %s answers %d, %v", path, resp.StatusCode, err)
	}
	return piece(answer{path: path, status: resp.StatusCode}, "all of it", strings.ReplaceAll(string(body), "<wbr>", ""))
}

// TestNobodyGetsAnEmailTwiceHoweverTheProgramEnds: it is killed, or asked to end while
// another program keeps the data for itself, at each point of an email's way. After
// the next start nobody has two, and whoever has none for sure is named.
func TestNobodyGetsAnEmailTwiceHoweverTheProgramEnds(t *testing.T) { // F7, S1
	t.Parallel()
	points := map[string]struct {
		at   string
		sent bool // the mail server has the email
	}{
		"before a word was said":  {"", false},
		"before it had the email": {"RCPT", false},
		"before it had answered":  {".", true},
		"before it was recorded":  {"QUIT", true},
	}
	ends := map[string]func(t *testing.T, p *program, site string){
		"killed": func(_ *testing.T, p *program, _ string) { p.stop() },
		"stopped while the data is busy": func(t *testing.T, p *program, site string) {
			letGo := dbfail.HoldTurn(t, p.data(newData))
			defer letGo()
			p.stops(t, site, syscall.SIGTERM)
			if code, err := p.ended(20 * time.Second); err != nil || code != 0 { // a writer waits 30
				t.Errorf("F7 it ended with %d, %v; want 0. It said:\n%s", code, err, p.logged())
			}
		},
	}
	for when, point := range points {
		for how, end := range ends {
			t.Run(how+" "+when, func(t *testing.T) {
				t.Parallel()
				p := installed(t, hasty)
				p.anEmailToAll(t, 3)
				box, reached := silentFrom(t, point.at)
				p.last = append(mailingBy(box), "BROADCAST_THROTTLE_MS=1")
				site := p.start(t)
				p.until(t, "the second email to be that far", func() (bool, string) { return reached(), "not yet" })
				end(t, p, site)

				had := map[string]int{}
				for _, m := range append(box.Got(), box.Held()...) {
					had[m.To[0]]++
				}
				if want := map[bool]int{false: 1, true: 2}[point.sent]; len(had) != want {
					t.Fatalf("%v had an email before the end, want %d: this is not the point it is about", had, want)
				}
				for _, who := range p.goesOn(t) {
					had[who]++
				}
				const settled = "SELECT email, status, attempts, error, updated_at FROM deliveries ORDER BY email"
				first := p.rows(t, settled)
				page := p.aboutTheEmail(t)
				if again := p.rows(t, settled); !slices.Equal(again, first) {
					t.Errorf("F7 one more start changes %q to %q", first, again)
				}
				unsure := whysOf(page)
				for _, who := range []string{"p1@example.com", "p2@example.com", "p3@example.com"} {
					why, named := unsure[who]
					if had[who] > 1 {
						t.Errorf("F7 %s has the email %d times", who, had[who])
					}
					if had[who] == 0 && !named {
						t.Errorf("F7 %s has no email, and the page does not say so: %q", who, mainOf(page).words)
					}
					if named && why != mayHaveArrived {
						t.Errorf("F7 of %s it is not known, and the page says %q, want %q", who, why, mayHaveArrived)
					}
				}
				// They go to the last who joined first, so the second is p2.
				if _, named := unsure["p2@example.com"]; point.sent && !named || len(unsure) > 1 || len(unsure) == 1 && !named {
					t.Errorf("F7 the page names %q, want the one whose email was under way", unsure)
				}
				want := numbers{"sent": strconv.Itoa(3 - len(unsure)), "all": "3", "waiting": "0", "failed": strconv.Itoa(len(unsure))}
				if got := readSent(t, page); !maps.Equal(got, want) {
					t.Errorf("F7 the page says %v, want %v", got, want)
				}
				if tries := inTries.FindString(page.words); len(unsure) > 0 && tries != "" && tries != "after 1 try" {
					t.Errorf("F7 it was tried once, and the page says %q", tries)
				}
			})
		}
	}
}

// inARow has the worker do so many rounds. What it can't write it says as an error.
func inARow(t *testing.T, rounds int, once func() (int, error)) {
	t.Helper()
	for range rounds {
		if _, err := once(); err != nil {
			t.Logf("a round of the worker: %v", err)
		}
	}
}

// byItsOwnClock gives a worker a clock that stands, but for each later: then more time went by than an email waits for its next
// try (internal/broadcaster/later_test.go).
func byItsOwnClock(w *broadcaster.Worker) (later func()) {
	now := time.Now()
	w.Now = func() time.Time { return now }
	return func() { now = now.Add(31 * time.Minute) }
}

const (
	nothingIsWritten = "CREATE TRIGGER IF NOT EXISTS full BEFORE UPDATE ON deliveries BEGIN SELECT RAISE(ABORT, 'zz-disk is full'); END"
	allIsWritten     = "DROP TRIGGER full"
)

func recipients(box *postbox.Box) (to []string) {
	for _, m := range append(box.Got(), box.Held()...) {
		to = append(to, m.To...)
	}
	return slices.Sorted(slices.Values(to))
}

// TestAnEmailThatCannotBeWrittenDownIsNotSent, and that is no try: with one try
// allowed, all get theirs once the data takes it.
func TestAnEmailThatCannotBeWrittenDownIsNotSent(t *testing.T) { // F7, S1
	t.Parallel()
	r, s, box, worker := mailRouter(t)
	worker.MaxAttempts = 1
	aWaitlist(t, s, "w1", "Launch", 2)
	v := admin(t, r)
	sent := must(t, sendsLetter(t, v, v.get(writeTo), theLetter()), 302)
	if _, err := s.DB().Exec(nothingIsWritten); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		// With emails done and no error the worker goes on at once.
		if n, err := worker.RunOnce(); n > 0 && err == nil {
			t.Errorf("F7 nothing can be written, and a round of the worker says that %d emails are done: it would go on without a pause", n)
		}
	}
	if got := recipients(box); len(got) != 0 {
		t.Errorf("F7 that an email is under way can't be written, and it went to %q", got)
	}
	if got, want := readSent(t, must(t, v.get(sent.to), 200)), (numbers{"sent": "0", "all": "2", "waiting": "2", "failed": "0"}); !maps.Equal(got, want) {
		t.Errorf("F7 nothing was sent, and the page says %v, want %v", got, want)
	}
	if _, err := s.DB().Exec(allIsWritten); err != nil {
		t.Fatal(err)
	}
	inARow(t, 2, worker.RunOnce)
	if got, want := recipients(box), []string{"p1@example.com", "p2@example.com"}; !slices.Equal(got, want) {
		t.Errorf("F7 now it can be written, and the email went to %q, want %q", got, want)
	}
}

// TestWhileTheDataRefusesWritesNobodyGetsTwo: that an email is under way can't be
// written at first, and then, of each email, neither its answer nor what the program
// tries after it, for so many rounds of the worker. The program runs on, so it knows
// each answer, and in the end the page says what happened.
func TestWhileTheDataRefusesWritesNobodyGetsTwo(t *testing.T) { // F7, U1
	t.Parallel()
	const no = "550 5.1.1 no such mailbox"
	always := func(says string) func(int) string { return func(int) string { return says } }
	for name, tt := range map[string]struct {
		says  func(try int) string // the mail server, to each person's first try, second and so on
		tries int                  // how many are allowed
		sent  bool
		why   string // when it was not sent
		asked int    // how often each email comes to the mail server
	}{
		"taken":                        {always(""), 3, true, "", 1},
		"taken, with one try":          {always(""), 1, true, "", 1},
		"refused each time":            {always(no), 3, false, "The mail server said: " + no, 3},
		"refused, with one try":        {always(no), 1, false, "The mail server said: " + no, 1},
		"never confirmed":              {always("end"), 3, false, mayHaveArrived, 1},
		"refused for now, then taken":  {func(try int) string { return map[int]string{1: "451 later"}[try] }, 3, true, "", 2},
		"refused, then never answered": {func(try int) string { return map[int]string{1: no, 2: "end"}[try] }, 3, false, mayHaveArrived, 2},
	} {
		for _, rounds := range []int{1, 5} {
			t.Run(fmt.Sprintf("%s, for %d rounds", name, rounds), func(t *testing.T) {
				t.Parallel()
				made := make(chan *store.Store, 1)
				var mu sync.Mutex
				came := map[string]int{}
				r, s, box, worker := mailRouter(t, &postbox.Box{Answer: func(m postbox.Mail) string {
					data := <-made
					defer func() { made <- data }()
					if _, err := data.DB().Exec(nothingIsWritten); err != nil {
						t.Error(err)
					}
					mu.Lock()
					defer mu.Unlock()
					came[m.To[0]]++
					return tt.says(came[m.To[0]])
				}})
				made <- s
				worker.MaxAttempts = tt.tries
				later := byItsOwnClock(worker)
				aWaitlist(t, s, "w1", "Launch", 3)
				v := admin(t, r)
				sent := must(t, sendsLetter(t, v, v.get(writeTo), theLetter()), 302)
				if _, err := s.DB().Exec(nothingIsWritten); err != nil {
					t.Fatal(err)
				}
				// Each time the data takes writes again there is at most one email more.
				for range 6*tt.tries + 2 {
					later()
					inARow(t, rounds, worker.RunOnce)
					page := must(t, v.get(sent.to), 200)
					if got := readSent(t, page); tt.sent && (got["failed"] != "0" || len(whysOf(page)) > 0) {
						t.Errorf("F7 while nothing can be written the page says that an email failed: %v, %q", got, whysOf(page))
					}
					if _, err := s.DB().Exec(allIsWritten); err != nil {
						t.Fatal(err)
					}
					inARow(t, 1, worker.RunOnce)
					if _, err := s.DB().Exec(nothingIsWritten); err != nil {
						t.Fatal(err)
					}
				}
				if _, err := s.DB().Exec(allIsWritten); err != nil {
					t.Fatal(err)
				}
				inARow(t, 2, worker.RunOnce)

				all := []string{"p1@example.com", "p2@example.com", "p3@example.com"}
				page := must(t, v.get(sent.to), 200)
				whys := whysOf(page)
				mu.Lock()
				defer mu.Unlock()
				for _, who := range all {
					if came[who] != tt.asked {
						t.Errorf("F7 the email to %s came to the mail server %d times, want %d", who, came[who], tt.asked)
					}
					if whys[who] != tt.why {
						t.Errorf("F7 of %s the page says %q, want %q", who, whys[who], tt.why)
					}
				}
				had, want := recipients(box), numbers{"sent": "3", "all": "3", "waiting": "0", "failed": "0"}
				if tt.sent || tt.why == mayHaveArrived {
					if !slices.Equal(had, all) {
						t.Errorf("F7 the email went to %q, want each of %q once", had, all)
					}
				}
				if !tt.sent {
					want["sent"], want["failed"] = "0", "3"
					if tries := inTries.FindString(page.words); !strings.HasPrefix(tries, fmt.Sprintf("after %d tr", tt.asked)) {
						t.Errorf("F7 each was tried %d times, and the page says %q", tt.asked, tries)
					}
				}
				if got := readSent(t, page); !maps.Equal(got, want) || strings.Contains(page.words, "It goes on") {
					t.Errorf("F7 in the end the page says %v, want %v and not that it goes on", got, want)
				}
			})
		}
	}
}

// TestAnEmailThatAnOlderVersionKnewWasSentIsNotSentAgain: that version could not write
// down that it was sent, and left it waiting for one more try.
func TestAnEmailThatAnOlderVersionKnewWasSentIsNotSentAgain(t *testing.T) { // F7, U1
	t.Parallel()
	r, s, box, worker := mailRouter(t)
	aWaitlist(t, s, "w1", "Launch", 1)
	sentTo(t, s, "one", "News", 1, 0, 2)
	const known = "one-2@example.com"
	if _, err := s.DB().Exec("UPDATE deliveries SET attempts = 1, error = ? WHERE email = ?",
		"delivered, but the result could not be saved (database is locked) — this address may receive the broadcast more than once", known); err != nil {
		t.Fatal(err)
	}
	inARow(t, 3, worker.RunOnce)
	if got, want := recipients(box), []string{"one-1@example.com"}; !slices.Equal(got, want) {
		t.Errorf("F7 the email went to %q, want %q: the other had it", got, want)
	}
	page := must(t, admin(t, r).get("/admin/waitlists/w1/broadcasts/one"), 200)
	why, named := whysOf(page)[known]
	if got := readSent(t, page); got["waiting"] != "0" || named && why != wasSent(1) || !named && got["sent"] != "3" {
		t.Errorf("F7 the page says %v and of %s %q, want that it was sent", got, known, why)
	}
}

// TestSlow_AnEmailTakenWhileTheDataIsBusyForLongIsSentOnce: another program writes for
// longer than a write waits, which is 30 seconds. A visitor's message that came after
// the email was taken is refused then, so the email's own write was given up before.
func TestSlow_AnEmailTakenWhileTheDataIsBusyForLongIsSentOnce(t *testing.T) { // F7, U1
	t.Parallel()
	p := installed(t, patient)
	p.anEmailToAll(t, 2)
	g := newGate(t)
	box := postbox.Start(t, &postbox.Box{Answer: func(postbox.Mail) string { g.wait(); return "" }})
	p.last = append(mailingBy(box), "BROADCAST_THROTTLE_MS=1")
	site := p.start(t)
	p.asked(t, g, 1, "mail server")
	letGo := dbfail.HoldTurn(t, p.data(newData))
	g.letGo()
	p.until(t, "the first email to be taken", func() (bool, string) { return len(box.Got()) == 1, "not yet" })
	for range 2 { // the second time so that settling it was refused too
		if a := sends(site, "/f/ada", 1, url.Values{"message": {"too busy"}}); a.status < 500 {
			t.Fatalf("a message while the data is busy: %+v, want a refusal", a)
		}
	}
	letGo()
	db := openRead(t, p.data(newData))
	p.until(t, "the email to all to be done", func() (bool, string) {
		status := value(t, db, "SELECT status FROM broadcasts")
		return status == "done", status
	})
	db.Close()
	p.stops(t, site, syscall.SIGTERM)
	p.endsWithAllDone(t)
	if got, want := recipients(box), []string{"p1@example.com", "p2@example.com"}; !slices.Equal(got, want) {
		t.Errorf("F7 the email went to %q, want each of %q once", got, want)
	}
	if got := p.rows(t, allDelivered); !slices.Equal(got, []string{"sent 2"}) {
		t.Errorf("F7 both were taken, and there are %q", got)
	}
}

// TestAnEmailUnderWayIsStillToGo: a page read while the mail server has the email
// counts it as waiting, for the first person and for the last.
func TestAnEmailUnderWayIsStillToGo(t *testing.T) { // F7, S1
	t.Parallel()
	type read struct{ about, list answer }
	look := make(chan func() read, 1)
	pages := make(chan read, 3)
	r, s, _, worker := mailRouter(t, &postbox.Box{Answer: func(postbox.Mail) string {
		f := <-look
		pages <- f()
		look <- f
		return ""
	}})
	aWaitlist(t, s, "w1", "Launch", 3)
	v, other := admin(t, r), admin(t, r)
	sent := must(t, sendsLetter(t, v, v.get(writeTo), theLetter()), 302)
	look <- func() read { return read{other.get(sent.to), other.get(writeTo)} }
	inARow(t, 1, worker.RunOnce)
	close(pages)
	n := 0
	for at := range pages {
		done, left := strconv.Itoa(n), strconv.Itoa(3-n)
		if got, want := readSent(t, at.about), (numbers{"sent": done, "all": "3", "waiting": left, "failed": "0"}); !maps.Equal(got, want) {
			t.Errorf("F7 while the email to one is under way the page says %v, want %v", got, want)
		}
		if !strings.Contains(at.about.words, "It goes on, also after a restart.") || !bar.MatchString(mainOf(at.about).body) {
			t.Errorf("F7 %s were sent, one is under way, and the page does not say that it goes on: %q", done, mainOf(at.about).words)
		}
		if want := regexp.MustCompile(`\b` + done + ` of 3 sent · sending`); !want.MatchString(at.list.words) || strings.Contains(at.list.words, "failed") {
			t.Errorf("F7 the list of emails does not say %q: %q", want, mainOf(at.list).words)
		}
		n++
	}
	if n != 3 {
		t.Errorf("%d emails were under way, want 3", n)
	}
}

// TestWhatIsSaidOfAnEmailUnderWayAndOnceItIsSettled: beside one that was sent and one
// that failed. While the mail server has it, it waits, and nothing is said of it
// beside that number. Its answer is never written, as when the program is killed: a
// new worker, which doesn't know the answer, settles it once.
func TestWhatIsSaidOfAnEmailUnderWayAndOnceItIsSettled(t *testing.T) { // F7, S1
	t.Parallel()
	for name, tt := range map[string]struct {
		tries int
		why   string // of the last of these tries
	}{
		"never tried before": {0, ""},
		"refused for now":    {1, "send mail: RCPT: 451 try again later"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var during func()
			r, s, box, worker := mailRouter(t, &postbox.Box{Answer: func(postbox.Mail) string { during(); return "" }})
			aWaitlist(t, s, "w1", "Launch", 3)
			sentTo(t, s, "one", "News", 1, 1, 1)
			const failed, last = "one-1@example.com", "one-2@example.com"
			if _, err := s.DB().Exec("UPDATE deliveries SET attempts = ?, error = ? WHERE email = ? AND status = 'pending'", tt.tries, tt.why, last); err != nil {
				t.Fatal(err)
			}
			const path = "/admin/waitlists/w1/broadcasts/one"
			v, other := admin(t, r), admin(t, r)
			var page, list answer
			during = func() {
				page, list = other.get(path), other.get(writeTo)
				if _, err := s.DB().Exec(nothingIsWritten); err != nil {
					t.Error(err)
				}
			}
			inARow(t, 2, worker.RunOnce)
			if got := recipients(box); !slices.Equal(got, []string{last}) {
				t.Fatalf("an email went to %q, want %q alone", got, last)
			}
			if got, want := readSent(t, page), (numbers{"sent": "1", "all": "3", "waiting": "1", "failed": "1"}); !maps.Equal(got, want) {
				t.Errorf("F7 while it is under way the page says %v, want %v", got, want)
			}
			if whys := whysOf(page); len(whys) != 1 || whys[failed] == "" || !strings.Contains(page.words, "after 3 tries") {
				t.Errorf("F7 while it is under way the page names %q, want the one that failed after 3 tries", whys)
			}
			if !strings.Contains(list.words, "1 of 3 sent · sending · 1 failed") {
				t.Errorf("F7 while it is under way the list of emails says %q", mainOf(list).words)
			}

			if _, err := s.DB().Exec(allIsWritten); err != nil {
				t.Fatal(err)
			}
			const row = "SELECT status || ' ' || attempts || ' ' || error || ' ' || updated_at FROM deliveries WHERE email = '" + last + "'"
			next := broadcaster.Worker{Store: s, Mailer: worker.Mailer, BatchSize: 10, MaxAttempts: 3}
			during = func() { t.Error("F7 it is sent again") }
			inARow(t, 1, next.RunOnce)
			settled := value(t, s.DB(), row)
			// So that a second time would be seen.
			if _, err := s.DB().Exec("CREATE TRIGGER once BEFORE UPDATE ON deliveries BEGIN SELECT RAISE(ABORT, 'zz-again'); END"); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if _, err := next.RunOnce(); err != nil {
					t.Errorf("F7 it is settled, and a round of the worker writes to it again: %v", err)
				}
			}
			if again := value(t, s.DB(), row); again != settled {
				t.Errorf("F7 it is settled as %q, and then as %q", settled, again)
			}
			a := must(t, v.get(path), 200)
			if got, want := readSent(t, a), (numbers{"sent": "1", "all": "3", "waiting": "0", "failed": "2"}); !maps.Equal(got, want) {
				t.Errorf("F7 once it is settled the page says %v, want %v", got, want)
			}
			if whys := whysOf(a); len(whys) != 2 || whys[last] != mayHaveArrived || whys[failed] != whysOf(page)[failed] {
				t.Errorf("F7 once it is settled the page says %q, want of %s %q, and of %s what it said before", whys, last, mayHaveArrived, failed)
			}
			if !strings.Contains(a.words, "Failed 2 "+seeWhy) || strings.Contains(a.words, "It goes on") {
				t.Errorf("F7 the two were tried %d and 3 times, and the page says %q", tt.tries+1, mainOf(a).words)
			}
		})
	}
}

// TestWhatWasWrittenOutlastsAPowerCut: SQLite hands each write to the disk before it
// says that it is done (2, or 3 for more than that). With 1 it does not.
func TestWhatWasWrittenOutlastsAPowerCut(t *testing.T) { // F7, S1
	t.Parallel()
	s, err := store.New(filepath.Join(t.TempDir(), "power.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if got := value(t, s.DB(), "PRAGMA synchronous"); got != "2" && got != "3" {
		t.Errorf("F7 PRAGMA synchronous is %s, want 2 or 3", got)
	}
}

// TestAnEmailWhoseAnswerCanNotBeWrittenIsCountedAtAStop: the mail server has the email,
// and the data takes nothing more until the program has ended. The program does not go
// silently: the log counts it, and the page says that it may have arrived.
func TestAnEmailWhoseAnswerCanNotBeWrittenIsCountedAtAStop(t *testing.T) { // F7, last look
	t.Parallel()
	p := installed(t, hasty)
	p.anEmailToAll(t, 2)
	box := postbox.Start(t, &postbox.Box{Answer: func(postbox.Mail) string {
		db, err := support.Open(p.data(newData))
		if err == nil {
			_, err = db.Exec(nothingIsWritten)
			err = errors.Join(err, db.Close())
		}
		if err != nil {
			t.Error(err)
		}
		return ""
	}})
	p.last = append(mailingBy(box), "BROADCAST_THROTTLE_MS=1")
	site := p.start(t)
	p.until(t, "the first email to be taken", func() (bool, string) { return len(box.Got()) == 1, "not yet" })
	p.stops(t, site, syscall.SIGTERM)
	said := p.ends(t)
	if lines, n := unfinished(said); len(lines) != 1 || !maps.Equal(n, map[string]int{"email": 1}) || strings.Contains(strings.Join(lines, ""), "@") {
		t.Errorf("F7 of what was not finished it says %q, want one line with 1 email and no address. All of it:\n%s", lines, said)
	}
	p.sql(t, allIsWritten)
	if got, want := p.goesOn(t), []string{"p1@example.com"}; !slices.Equal(got, want) {
		t.Errorf("F7 after the start the email went to %q, want the other, %q", got, want)
	}
	if got, want := whysOf(p.aboutTheEmail(t)), map[string]string{"p2@example.com": mayHaveArrived}; !maps.Equal(got, want) {
		t.Errorf("F7 the page says %q, want %q", got, want)
	}
}
