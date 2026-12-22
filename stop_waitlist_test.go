package main

import (
	"io"
	"maps"
	"net/http"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/broadcaster"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
)

// F7, S1: an email to a waitlist that is under way when the program ends, however it
// ends. Before it is handed over its row says so, and what a start finds under way is
// not sent again.

// silentFrom is a mail server that takes the first email it gets, and from this step
// of the second on says nothing: "" is before its first word, "RCPT" when it is told
// the address, "." when it has the email, "QUIT" when it has said that it took it.
func silentFrom(t *testing.T, at string) (box *postbox.Box, reached *atomic.Bool) {
	t.Helper()
	var emails atomic.Int32
	reached = new(atomic.Bool)
	says := func(step string) string {
		if emails.Load() != 2 || step != at {
			return ""
		}
		reached.Store(true)
		return "hold"
	}
	return postbox.Start(t, &postbox.Box{
		Step: func(step string) string {
			if step == "" {
				emails.Add(1) // each comes on a connection of its own
			}
			return says(step)
		},
		Answer: func(postbox.Mail) string { return says(".") },
	}), reached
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
			letGo := aWriter(t, p.data(newData))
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
				p.until(t, "the second email to be that far", func() (bool, string) { return reached.Load(), "not yet" })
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

// inARow has the worker do so many rounds. What it can't do it says in the log.
func inARow(t *testing.T, rounds int, once func() (int, error)) {
	t.Helper()
	for range rounds {
		if _, err := once(); err != nil {
			t.Logf("a round of the worker: %v", err)
		}
	}
}

const (
	nothingIsWritten = "CREATE TRIGGER full BEFORE UPDATE ON deliveries BEGIN SELECT RAISE(ABORT, 'zz-disk is full'); END"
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

// TestAnEmailWhoseAnswerCannotBeWrittenIsNotSentAgain: the program goes on running.
// When the data takes something again nobody is left waiting for good.
func TestAnEmailWhoseAnswerCannotBeWrittenIsNotSentAgain(t *testing.T) { // F7, S1
	t.Parallel()
	for name, says := range map[string]string{"it was taken": "", "no answer came": "end"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			made := make(chan *store.Store, 1)
			var first atomic.Value
			r, s, box, worker := mailRouter(t, &postbox.Box{Answer: func(m postbox.Mail) string {
				if !first.CompareAndSwap(nil, m.To[0]) {
					return ""
				}
				if _, err := (<-made).DB().Exec(nothingIsWritten); err != nil {
					t.Error(err)
				}
				return says
			}})
			made <- s
			aWaitlist(t, s, "w1", "Launch", 3)
			v := admin(t, r)
			sent := must(t, sendsLetter(t, v, v.get(writeTo), theLetter()), 302)
			inARow(t, 4, worker.RunOnce) // one more than the tries there are
			who, _ := first.Load().(string)
			if got := recipients(box); !slices.Equal(got, []string{who}) {
				t.Errorf("F7 nothing can be written since the first email arrived, and emails went to %q, want %q alone", got, who)
			}
			if _, err := s.DB().Exec(allIsWritten); err != nil {
				t.Fatal(err)
			}
			inARow(t, 3, worker.RunOnce)
			if got, want := recipients(box), []string{"p1@example.com", "p2@example.com", "p3@example.com"}; !slices.Equal(got, want) {
				t.Errorf("F7 the email went to %q, want each of %q once", got, want)
			}
			page := must(t, v.get(sent.to), 200)
			got, whys := readSent(t, page), whysOf(page)
			if got["waiting"] != "0" || strings.Contains(page.words, "It goes on") {
				t.Errorf("F7 nobody gets another email, and the page says that it goes on: %v", got)
			}
			if got["sent"] != strconv.Itoa(3-len(whys)) {
				t.Errorf("F7 the page says %v and names %q", got, whys)
			}
			for named, why := range whys {
				if named != who || why != mayHaveArrived && (says != "" || why != wasSent(1)) {
					t.Errorf("F7 the page says of %s %q, want of %s alone that it may have arrived", named, why, who)
				}
			}
			if says != "" && len(whys) == 0 {
				t.Errorf("F7 no answer came to the email to %s, and the page does not say so", who)
			}
		})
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
// new worker settles it, once, and by what was known of it before.
func TestWhatIsSaidOfAnEmailUnderWayAndOnceItIsSettled(t *testing.T) { // F7, S1
	t.Parallel()
	for name, tt := range map[string]struct {
		tries int
		why   string // of the last of these tries
		says  string // at the end
	}{
		"never tried before": {0, "", mayHaveArrived},
		"refused for now":    {1, "send mail: RCPT: 451 try again later", mayHaveArrived},
		"sent before, and that was not saved": {1,
			store.ReasonSentUnsaved + " (database is locked) — this address may receive the broadcast more than once", wasSent(2)},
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
			if whys := whysOf(a); len(whys) != 2 || whys[last] != tt.says || whys[failed] != whysOf(page)[failed] {
				t.Errorf("F7 once it is settled the page says %q, want of %s %q, and of %s what it said before", whys, last, tt.says, failed)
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
