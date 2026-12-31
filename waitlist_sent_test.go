package main

import (
	"fmt"
	"maps"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/broadcaster"
	"github.com/barancezayirli/formward/internal/letter"
	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
)

// The page after an email to a waitlist says no more than is known: whom it did
// not reach and why, how often it was tried, and how far it is (T13).

// inTries is a number of tries that a page speaks of, under "Failed" or anywhere.
var inTries = regexp.MustCompile(`after \S+ tr(?:y|ies)\b`)

const seeWhy = "see why below"

// failedAfter makes an email that some people did not get, each after so many tries.
func failedAfter(t *testing.T, s *store.Store, id, why string, tries ...int) {
	t.Helper()
	sentTo(t, s, id, "News", 1, len(tries), 0)
	for i, n := range tries {
		if _, err := s.DB().Exec("UPDATE deliveries SET attempts = ?, error = ? WHERE email = ?", n, why, fmt.Sprintf("%s-%d@example.com", id, i+1)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestTheNumberOfTriesIsSaidOnlyWhenItIsTrueOfAll(t *testing.T) { // GRD-AC27, decided for T13: L1
	t.Parallel()
	threes := slices.Repeat([]int{3}, 101)
	const refused, notTried = "send mail: RCPT: 550 no such mailbox", "email sending not configured"
	for name, tt := range map[string]struct {
		why   string
		tries []int
		says  string
	}{
		"one":             {refused, []int{1}, "after 1 try"},
		"twoOfThree":      {refused, []int{3, 3}, "after 3 tries"},
		"overTheSetting":  {refused, []int{5, 5}, "after 5 tries"}, // the setting is 3 now, and was 5
		"oneWasFinal":     {refused, []int{3, 1}, seeWhy},
		"theLastOfMany":   {refused, append(threes, 1), seeWhy}, // it is not in the list on the page
		"neverTried":      {notTried, []int{3, 3}, seeWhy},
		"neverTriedOnce":  {notTried, []int{1}, seeWhy},
		"noneFailed":      {refused, nil, ""},
		"onlySomeOfMany":  {refused, append([]int{2}, threes...), seeWhy},
		"allOfThemFailed": {refused, threes, "after 3 tries"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, s := testRouter(t)
			aWaitlist(t, s, "w1", "Launch", 3)
			failedAfter(t, s, "one", tt.why, tt.tries...)
			v := admin(t, r)
			const path = "/admin/waitlists/w1/broadcasts/one"
			words := mainOf(must(t, v.get(path), 200)).words
			if tt.says == "" {
				if strings.Contains(words, seeWhy) {
					t.Errorf("GRD-AC27 nobody failed, and it says %q: %q", seeWhy, words)
				}
				return
			}
			if want := fmt.Sprintf("Failed %d %s", len(tt.tries), tt.says); !strings.Contains(words, want) {
				t.Errorf("GRD-AC27 the page does not say %q: %.300q", want, words)
			}
			for _, one := range inTries.FindAllString(words, -1) {
				if one != tt.says {
					t.Errorf("GRD-AC27 the page says %q, which is not true of all", one)
				}
			}
			watchQueries(t, s).eachRefused(v, func() answer { return v.get(path) }, func(where string, a answer) {
				if one := inTries.FindString(a.words); one != "" && one != tt.says {
					t.Errorf("GRD-D22 %s: it says %q, which is not known", where, one)
				}
			})
		})
	}
}

// whysOf are the reasons on the page of an email, by the address each is for.
func whysOf(a answer) map[string]string {
	out := map[string]string{}
	_, text, _ := strings.Cut(mainOf(a).body, "<tbody")
	text, _, _ = strings.Cut(text, "</tbody>")
	for _, row := range strings.Split(text, "<tr")[1:] {
		who, why, _ := strings.Cut(piece(a, "a row", "<tr"+row).words, " ")
		out[who] = why
	}
	return out
}

// programsWords are what the program says to itself.
var programsWords = regexp.MustCompile(`send mail:|not configured|lookup failed|\b(?:MAIL|RCPT|HELO|EHLO|EOF)\b|\b(?:greeting|hello|data|text|end of text): |dial tcp|i/o timeout|connection re(?:fused|set)|refused the email: |delivered, but the result`)

func TestWhyItDidNotReachSomeoneSaysWhoRefused(t *testing.T) { // GRD-AC27, decided for T13: C8 and L3, by the real worker
	t.Parallel()
	const refuses = `550 5.1.1 <p1@example.com> "zz" & no: such mailbox`
	at := func(step, says string) *postbox.Box {
		return &postbox.Box{Step: func(s string) string { return map[bool]string{s == step: says}[true] }}
	}
	to := func(says string) *postbox.Box {
		return &postbox.Box{Answer: func(postbox.Mail) string { return says }}
	}
	for name, tt := range map[string]struct {
		box  *postbox.Box
		says string // the whole reason; "" is one in the page's own words
	}{
		"at its first word":  {at("", "554 go away"), "The mail server said: 554 go away"},
		"at the sender":      {at("MAIL", refuses), "The mail server said: " + refuses},
		"at the person":      {at("RCPT", refuses), "The mail server said: " + refuses},
		"before the text":    {at("DATA", refuses), "The mail server said: " + refuses},
		"after the text":     {to(refuses), "The mail server said: " + refuses},
		"for now":            {at("RCPT", "451 try again later"), "The mail server said: 451 try again later"},
		"hung up":            {at("RCPT", "end"), ""},
		"never confirmed it": {to("end"), "The mail server did not confirm this email, so it may have arrived."},
		"not there":          {nil, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, s, _, worker := mailRouter(t, tt.box)
			aWaitlist(t, s, "w1", "Launch", 1)
			if tt.box == nil {
				worker.Mailer = &mail.Mailer{Host: "127.0.0.1", Port: nobodyListens(t), From: "hello@boxworks.example", BaseURL: site}
			}
			v := admin(t, r)
			sent := must(t, sendsLetter(t, v, v.get(writeTo), theLetter()), 302)
			later := byItsOwnClock(worker)
			for range 3 {
				if _, err := worker.RunOnce(); err != nil {
					t.Fatal(err)
				}
				later()
			}
			a := must(t, v.get(sent.to), 200)
			why := whysOf(a)["p1@example.com"]
			if tt.says != "" && why != tt.says || tt.says == "" && (strings.Contains(why, "server said") || !isASentence(why)) || tt.says == "" && programsWords.MatchString(why) {
				t.Errorf("GRD-AC27 the mail server refused %s, and the reason is %q, want %q (nothing: in the page's own words, and not that the server said it)", name, why, tt.says)
			}
			if !strings.Contains(a.words, "Not sent, or not sure") {
				t.Errorf("GRD-AC27 the list is not headed \"Not sent, or not sure\": %q", mainOf(a).words)
			}
			if tries := inTries.FindString(a.words); name == "never confirmed it" && tries != "" && tries != "after 1 try" {
				t.Errorf("GRD-AC27 it was tried once, and the page says %q", tries)
			}
		})
	}
}

func isASentence(text string) bool { return regexp.MustCompile(`(?s)^\p{Lu}.*[.!]$`).MatchString(text) }

// nobodyListens is a port of this computer where nothing answers: the near end of
// an open connection, so nothing else is given it while the test runs.
func nobodyListens(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	conn, err := net.Dial("tcp4", l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return conn.LocalAddr().(*net.TCPAddr).Port
}

func TestReasonsWrittenDownBeforeReadTheSame(t *testing.T) { // GRD-AC27, decided for T13: an install that was upgraded has them
	t.Parallel()
	r, s := testRouter(t)
	aWaitlist(t, s, "w1", "Launch", 3)
	v := admin(t, r)
	for i, tt := range []struct{ kept, says string }{ // each after three tries
		{"send mail: 550 5.1.1 no such mailbox", "The mail server said: 550 5.1.1 no such mailbox"},                                       // as 1.3.0 wrote it
		{`send mail: RCPT: 550 "5.1.1 <p1@example.com> \"zz\" is full"`, `The mail server said: 550 5.1.1 <p1@example.com> "zz" is full`}, // some builds quote it
		{"send mail: RCPT: 550 it said: 551 no", "The mail server said: 550 it said: 551 no"},
		{"send mail: the mail server refused the email: 554 no", "The mail server said: 554 no"},
		{"send mail: dial tcp 192.0.2.1:25: connect: connection refused", ""},
		{"send mail: RCPT: EOF", ""},
		{"broadcast lookup failed", ""},
		{"recipient lookup failed", ""},
		{"delivered, but the result could not be saved (database is locked) — this address may receive the broadcast more than once", wasSent(3)},
		{"The mail server did not confirm this email, so it may have arrived.", "The mail server did not confirm this email, so it may have arrived."},
	} {
		id := fmt.Sprintf("kept%d", i)
		failedAfter(t, s, id, tt.kept, 3)
		why := whysOf(must(t, v.get("/admin/waitlists/w1/broadcasts/"+id), 200))[id+"-1@example.com"]
		if tt.says != "" && why != tt.says || tt.says == "" && (!isASentence(why) || programsWords.MatchString(why) || strings.Contains(why, "server said")) {
			t.Errorf("GRD-AC27 %q is shown as %q, want %q (nothing: a sentence for a person)", tt.kept, why, tt.says)
		}
	}
}

func TestWithoutAMailServerThePageAfterAnEmailSaysWhatToDo(t *testing.T) { // GRD-AC27, decided for T13: L1 and L3
	t.Parallel()
	r, s := testRouter(t)
	aWaitlist(t, s, "w1", "Launch", 2)
	v := admin(t, r)
	sent := must(t, sendsLetter(t, v, v.get(writeTo), theLetter()), 302)
	worker := &broadcaster.Worker{Store: s, BatchSize: 10, MaxAttempts: 3}
	for range 3 {
		if _, err := worker.RunOnce(); err != nil {
			t.Fatal(err)
		}
	}
	failedAfter(t, s, "older", "email sending not configured", 3)
	for _, path := range []string{sent.to, "/admin/waitlists/w1/broadcasts/older"} {
		a := must(t, v.get(path), 200)
		whys := whysOf(a)
		if len(whys) == 0 {
			t.Errorf("GRD-AC27 %s lists nobody: %q", path, mainOf(a).words)
		}
		for who, why := range whys {
			if !strings.HasPrefix(why, "Email sending isn't set up.") || !strings.Contains(why, "SMTP_HOST") {
				t.Errorf("GRD-AC27 why %s did not get it is %q, want \"Email sending isn't set up.\" and to set SMTP_HOST", who, why)
			}
		}
		if tries := inTries.FindString(a.words); tries != "" || !strings.Contains(a.words, seeWhy) {
			t.Errorf("GRD-AC27 nothing was tried, and the page says %q, want %q: %.200q", tries, seeWhy, mainOf(a).words)
		}
	}
}

// bar is how far an email is, as a strip.
var bar = regexp.MustCompile(`class="(?:[^"]* )?meter\b|role="progressbar"|aria-label="Progress`)

var (
	barWidth = regexp.MustCompile(`class="(?:[^"]* )?meter\b[^>]*><i style="width: ?(\d+)%;?"`)
	barSays  = regexp.MustCompile(`(\d+)% sent`)
)

func TestHowFarAnEmailIsIsDrawnInEveryState(t *testing.T) { // GRD-AC27, M2
	t.Parallel()
	r, s := testRouter(t)
	aWaitlist(t, s, "w1", "Launch", 3)
	v := admin(t, r)
	for i, tt := range []struct{ sent, failed, waiting, least, most int }{
		{0, 0, 3, 0, 0}, {2, 0, 1, 66, 66}, {1, 0, 299, 0, 0}, {299, 0, 1, 99, 99},
		{2, 1, 1, 50, 75}, // of those who wait no more, or of those it reached
		{3, 0, 0, 100, 100}, {0, 1, 0, 100, 100}, {2, 1, 0, 100, 100}, {38, 2, 0, 100, 100},
	} {
		for _, done := range []bool{true, false} { // the worker says that it is done a moment after the last one
			id := fmt.Sprintf("b%d%v", i, done)
			sentTo(t, s, id, "News", tt.sent, tt.failed, tt.waiting)
			if !done {
				if _, err := s.DB().Exec("UPDATE broadcasts SET status = 'sending' WHERE id = ?", id); err != nil {
					t.Fatal(err)
				}
			}
			page := mainOf(must(t, v.get("/admin/waitlists/w1/broadcasts/"+id), 200))
			drawn := barWidth.FindAllStringSubmatch(page.body, -1)
			if len(drawn) != 1 {
				t.Errorf("GRD-AC27 with %+v there are %d strips, want one", tt, len(drawn))
				continue
			}
			if width, _ := strconv.Atoi(drawn[0][1]); width < tt.least || width > tt.most {
				t.Errorf("GRD-AC27 with %+v the strip is %d%% full, want %d to %d", tt, width, tt.least, tt.most)
			}
			// Who can't see it is not told that all of it arrived.
			reached := tt.sent * 100 / (tt.sent + tt.failed + tt.waiting)
			if says := barSays.FindStringSubmatch(page.body); says != nil && says[1] != strconv.Itoa(reached) {
				t.Errorf("GRD-AC27 with %+v it says %s%% sent, want %d", tt, says[1], reached)
			}
			if got := readSent(t, page); got["failed"] != strconv.Itoa(tt.failed) {
				t.Errorf("GRD-AC27 with %+v the page says %v", tt, got)
			}
		}
	}
}

func TestARemovedPersonGetsNothingMoreAndTheNumbersStayTrue(t *testing.T) { // GRD-AC27, decided for T13: A5
	t.Parallel()
	// While the first of them gets it, another is taken off the waitlist.
	app, removed, gone := make(chan http.Handler, 1), make(chan answer, 1), 0
	var once sync.Once
	r, s, box, worker := mailRouter(t, &postbox.Box{Answer: func(m postbox.Mail) string {
		once.Do(func() {
			if gone = 2; slices.Contains(m.To, "p2@example.com") {
				gone = 1
			}
			removed <- admin(t, <-app).post(fmt.Sprintf("/admin/waitlists/w1/entries/w1-%d/delete", gone), nil)
		})
		return ""
	}})
	app <- r
	aWaitlist(t, s, "w1", "Launch", 3)
	v := admin(t, r)
	sent := must(t, sendsLetter(t, v, v.get(writeTo), url.Values{"subject": {"News"}, "body": {"We open soon."}}), 302)
	if _, err := worker.RunOnce(); err != nil {
		t.Fatal(err)
	}
	select {
	case a := <-removed:
		must(t, a, http.StatusFound)
	case <-time.After(30 * time.Second):
		t.Fatal("waited 30 seconds for the first email to arrive")
	}
	if _, err := worker.RunOnce(); err != nil {
		t.Fatal(err)
	}
	who := fmt.Sprintf("p%d@example.com", gone)
	for _, m := range box.Wait(t, 2) {
		if slices.Contains(m.To, who) {
			t.Error("GRD-AC27 the person who was removed got the email")
		}
	}
	a := must(t, v.get(sent.to), 200)
	if got := readSent(t, a); got["sent"] != "2" || got["all"] != "2" || got["waiting"] != "0" || got["failed"] != "0" || strings.Contains(a.words, who) {
		t.Errorf("GRD-AC27 2 got it and nobody waits, and the page says %v", got)
	}

	// The only one that it still has to go to: nothing is left to wait for.
	aWaitlist(t, s, "w2", "Second", 1)
	last := must(t, sendsLetter(t, v, v.get("/admin/waitlists/w2/broadcast"), url.Values{"subject": {"News"}, "body": {"We open soon."}}), 302)
	must(t, v.post("/admin/waitlists/w2/entries/w2-1/delete", nil), 302)
	if _, err := worker.RunOnce(); err != nil {
		t.Fatal(err)
	}
	if a := must(t, v.get(last.to), 200); strings.Contains(a.words, "sending") || strings.Contains(a.words, "It goes on") {
		t.Errorf("GRD-AC27 nobody is left to send to, and the page says that it goes on: %q", mainOf(a).words)
	}
}

// wasSent is the reason of an email that went out while nothing could be written
// down, after so many tries.
func wasSent(tries int) string {
	if tries > 1 {
		return "It was sent, but that could not be saved. It may have arrived more than once."
	}
	return "It was sent, but that could not be saved."
}

// breaks is a mailer that comes to a sudden end.
type breaks struct{ broadcaster.Mailer }

func (breaks) SendLetter(string, string, letter.Letter) error { panic("zz-broken") }

func TestWhatIsKnownToHaveBeenSentIsNeverSaidNotToHaveBeen(t *testing.T) { // GRD-AC27, GRD-D22, decided for T13: N2, and for F7: U1
	t.Parallel()
	for name, tt := range map[string]struct {
		tries        int
		step, answer string                                         // what the mail server says from the second round on
		then         func(t *testing.T, worker *broadcaster.Worker) // what else is different from then on
	}{
		"one try":            {tries: 1},
		"three tries":        {tries: 3},
		"then refused":       {tries: 3, step: "550 no such mailbox"},
		"then not confirmed": {tries: 3, answer: "end"},
		"then nobody there": {tries: 3, then: func(t *testing.T, w *broadcaster.Worker) {
			w.Mailer = &mail.Mailer{Host: "127.0.0.1", Port: nobodyListens(t), From: "a@boxworks.example", BaseURL: site}
		}},
		"then no mail server": {tries: 3, then: func(_ *testing.T, w *broadcaster.Worker) { w.Mailer = nil }},
		"then it broke":       {tries: 3, then: func(_ *testing.T, w *broadcaster.Worker) { w.Mailer = breaks{} }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var later atomic.Bool
			from := func(says string) string { return map[bool]string{true: says}[later.Load()] }
			r, s, box, worker := mailRouter(t, &postbox.Box{
				Step:   func(string) string { return from(tt.step) },
				Answer: func(postbox.Mail) string { return from(tt.answer) },
			})
			worker.MaxAttempts = tt.tries
			aWaitlist(t, s, "w1", "Launch", 1)
			v := admin(t, r)
			sent := must(t, sendsLetter(t, v, v.get(writeTo), theLetter()), 302)
			// That it was sent can't be written down; that it was tried can.
			if _, err := s.DB().Exec("CREATE TRIGGER full BEFORE UPDATE ON deliveries WHEN NEW.status = 'sent' BEGIN SELECT RAISE(ABORT, 'zz-disk is full'); END"); err != nil {
				t.Fatal(err)
			}
			for round := range 4 {
				if later.Store(round > 0); round == 1 && tt.then != nil {
					tt.then(t, worker)
				}
				inARow(t, 1, worker.RunOnce)
			}
			a := must(t, v.get(sent.to), 200)
			if got, want := readSent(t, a), (numbers{"sent": "0", "all": "1", "waiting": "1", "failed": "0"}); !maps.Equal(got, want) || len(whysOf(a)) > 0 {
				t.Errorf("GRD-AC27 that it went out can't be written, and the page says %v and %q, want %v", got, whysOf(a), want)
			}
			if strings.Contains(a.body, "zz-") {
				t.Error("GRD-D22 the page shows the database's own words")
			}
			if _, err := s.DB().Exec(allIsWritten); err != nil {
				t.Fatal(err)
			}
			inARow(t, 2, worker.RunOnce)
			if got := box.Got(); len(got) != 1 || len(box.Held()) > 0 {
				t.Errorf("F7 it went out %d times, and %d more were not answered; want once", len(got), len(box.Held()))
			}
			a = must(t, v.get(sent.to), 200)
			if got, want := readSent(t, a), (numbers{"sent": "1", "all": "1", "waiting": "0", "failed": "0"}); !maps.Equal(got, want) {
				t.Errorf("GRD-AC27 it went out and that can be written now, and the page says %v, want %v", got, want)
			}
		})
	}
}

// Once the people of an email are removed nothing is known of them any more: not who
// they were or how many, and not whether it had reached them.
func TestWithNobodyLeftAnEmailSaysThatTheyWereRemovedAndNoMore(t *testing.T) { // GRD-AC27, decided for T13: N3 and P2
	t.Parallel()
	reached := regexp.MustCompile(`(?i)\b(?:nobody|no one|none)\b[^.]*\b(?:got|gets?|received|reached)\b|\bto (?:nobody|no one)\b|\bnot (?:sent|reach)|\bgot it\b`)
	claims := regexp.MustCompile(`\b0 of 0\b|(?i:\bsent 0\b)|\b0% sent|p\d@example\.com`)
	tag := regexp.MustCompile(`(?s)class="tag\b[^>]*>(?:\s|<svg.*?</svg>)*(?:sent|sending)\s*<`)
	for name, tt := range map[string]struct {
		during bool   // they are removed while the first of them gets it
		refuse string // what the data file doesn't take
		went   int    // how many emails go out at least before they are gone, one for each at most
	}{
		"before it went out":                      {},
		"while it was going out":                  {during: true, went: 1},
		"after it went out and that was not kept": {refuse: "CREATE TRIGGER full BEFORE UPDATE ON deliveries WHEN NEW.status = 'sent' BEGIN SELECT RAISE(ABORT, 'zz-disk is full'); END", went: 1},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			app, removed := make(chan http.Handler, 1), make(chan []answer, 1)
			removeAll := sync.OnceFunc(func() {
				v, all := admin(t, <-app), []answer{}
				for _, id := range []string{"w1-1", "w1-2"} {
					all = append(all, v.post("/admin/waitlists/w1/entries/"+id+"/delete", nil))
				}
				removed <- all
			})
			r, s, box, worker := mailRouter(t, &postbox.Box{Answer: func(postbox.Mail) string {
				if tt.during {
					removeAll()
				}
				return ""
			}})
			app <- r
			aWaitlist(t, s, "w1", "Launch", 2)
			v := admin(t, r)
			sent := must(t, sendsLetter(t, v, v.get(writeTo), theLetter()), 302)
			if _, err := s.DB().Exec(tt.refuse); err != nil {
				t.Fatal(err)
			}
			run := func() { inARow(t, 1, worker.RunOnce) }
			if tt.went > 0 {
				run()
			}
			removeAll()
			for _, a := range <-removed {
				must(t, a, 302)
			}
			look := func(when string) {
				for path, says := range map[string]string{sent.to: "Everyone it was for was removed from the waitlist.", writeTo: "everyone was removed from the waitlist"} {
					page := mainOf(must(t, v.get(path), 200))
					if !strings.Contains(page.words, says) {
						t.Errorf("GRD-AC27 %s, %s does not say %q: %q", when, path, says, page.words)
					}
					if one := reached.FindString(page.words); one != "" {
						t.Errorf("GRD-AC27 %s, %s claims to know whom it reached (%q): %q", when, path, one, page.words)
					}
					if one := claims.FindString(page.words + page.body); one != "" || tag.MatchString(page.body) {
						t.Errorf("GRD-AC27 %s, %s claims that it was sent, or is on its way, or to whom (%q): %q", when, path, one, page.words)
					}
				}
				if a := must(t, v.get(sent.to), 200); !strings.Contains(a.words, "What you wrote") || bar.MatchString(mainOf(a).body) {
					t.Errorf("GRD-AC27 %s, the page has no text that was written, or shows how far it is: %q", when, mainOf(a).words)
				}
			}
			look("right after they were removed")
			run()
			look("after the program had its next turn")
			if got := box.Got(); len(got) < tt.went || tt.refuse == "" && len(got) > tt.went || len(got) > 2 {
				t.Errorf("%d emails went out, want %d: this test does not reach what it is about", len(got), tt.went)
			}
		})
	}
}

func TestOfAnEmailThatOneGotAndOneWasRemovedFromTheOneIsCounted(t *testing.T) { // GRD-AC27, decided for T13: N3
	t.Parallel()
	r, s, _, worker := mailRouter(t)
	v := admin(t, r)
	aWaitlist(t, s, "w2", "Second", 2)
	other := must(t, sendsLetter(t, v, v.get("/admin/waitlists/w2/broadcast"), theLetter()), 302)
	must(t, v.post("/admin/waitlists/w2/entries/w2-2/delete", nil), 302)
	if _, err := worker.RunOnce(); err != nil {
		t.Fatal(err)
	}
	a := must(t, v.get(other.to), 200)
	if got := readSent(t, a); got["sent"] != "1" || got["all"] != "1" || strings.Contains(a.words, "veryone") {
		t.Errorf("GRD-AC27 one got it, and the page says %q", mainOf(a).words)
	}
}
