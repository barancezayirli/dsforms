package main

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/webhook"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

var rushMessage = regexp.MustCompile(`message \d+ of visitor \d+|after the start`)

// TestAStopInTheMiddleOfARush: eight visitors send one message after another until
// nobody answers. What was told "stored" is there after a new start, no answer is
// cut in half, and each email went out once.
func TestAStopInTheMiddleOfARush(t *testing.T) { // F7, decided 1 and 3
	t.Parallel()
	p := installed(t, patient)
	box := postbox.Open(t)
	p.last = mailingBy(box)
	p.sql(t, "UPDATE forms SET email_to = 'me@example.com'")
	site := p.start(t)

	const visitors = 8
	var told sync.Map
	var stored atomic.Int32
	var ended sync.WaitGroup
	for v := range visitors {
		ended.Go(func() {
			for n := 0; ; n++ {
				message := fmt.Sprintf("message %d of visitor %d", n, v)
				switch a := sends(site, "/f/ada", v<<12+n, url.Values{"message": {message}}); {
				case a.half:
					t.Errorf("F7 half an answer: %d, %v", a.status, a.err)
					return
				case a.status == 0:
					return
				case a.status != http.StatusOK:
					t.Errorf("F7 %q is answered %d", message, a.status)
					return
				}
				told.Store(message, true)
				stored.Add(1)
			}
		})
	}
	p.until(t, "20 messages to be stored", func() (bool, string) { return stored.Load() >= 20, strconv.Itoa(int(stored.Load())) })
	p.stops(t, site, syscall.SIGTERM)
	p.endsWithAllDone(t)
	ended.Wait() // the program is gone, so each has ended

	site = p.start(t)
	if a := sends(site, "/f/ada", visitors<<12, url.Values{"message": {"after the start"}}); a.status != http.StatusOK {
		t.Fatalf("a message after the start: %+v", a)
	}
	p.until(t, "the email about the message after the start", func() (bool, string) {
		got := box.Got()
		return len(got) > 0 && strings.Contains(got[len(got)-1].Raw, "after the start"), fmt.Sprintf("%d emails", len(got))
	})
	p.stops(t, site, syscall.SIGTERM)
	p.endsWithAllDone(t)

	there := map[string]int{}
	for _, message := range messagesIn(t, p.data(newData)) {
		there[message] = 0
	}
	told.Range(func(message, _ any) bool {
		if _, ok := there[message.(string)]; !ok {
			t.Errorf("F7 %q was told to be stored, and is gone", message)
		}
		return true
	})
	for _, m := range box.Got() {
		about := rushMessage.FindString(m.Raw)
		if _, ok := there[about]; !ok {
			t.Errorf("F7 an email is about %q, which is not stored", about)
		}
		there[about]++
	}
	delete(there, "from ada") // was there before
	for message, emails := range there {
		if emails != 1 {
			t.Errorf("F7 %q is stored, and %d emails went out about it, want 1", message, emails)
		}
	}
}

// TestASlowServiceHoldsUpNoOther: while the mail server says nothing the message
// arrives at the webhook, and the other way round, for one that just came and for
// two that are given back together. What was slow arrives when it can.
func TestASlowServiceHoldsUpNoOther(t *testing.T) { // F7, decided 1 and in its first question
	t.Parallel()
	for _, slow := range []string{"mail server", "webhook"} {
		for _, from := range []string{"a new message", "two given back"} {
			t.Run("a slow "+slow+", "+from, func(t *testing.T) {
				t.Parallel()
				box, mails := slowToGreet(t)
				hook := newService(t)
				// Neither gives up while this test waits for the other.
				const patience = 5 * time.Minute
				sender := webhook.NewSender()
				sender.Client.Timeout, sender.Client.Transport = patience, &http.Transport{DisableKeepAlives: true}
				r, s := routerWith(t, serverDeps{webhook: sender, mailer: &mail.Mailer{
					Host: box.Host, Port: box.Port, From: "hello@boxworks.example", BaseURL: site, Limits: mail.Limits{Step: patience}}})
				if err := s.CreateForm(store.Form{ID: "f1", Name: "Contact", EmailTo: "me@example.com", WebhookURL: hook.url, WebhookFormat: "generic"}); err != nil {
					t.Fatal(err)
				}
				emails := func() int { return len(box.Got()) }
				messages := func() int { return len(hook.arrived()) }
				quick, late, open, letGo := messages, emails, hook.letGo, mails.letGo
				if slow == "webhook" {
					quick, late, open, letGo = emails, messages, mails.letGo, hook.letGo
				}
				open()

				want := 1
				if from == "a new message" {
					must(t, newVisitor(t, r).post("/f/f1", url.Values{"message": {"Hello"}}), http.StatusFound)
				} else {
					want = 2
					manyHeld(t, s, "f1", want)
					must(t, admin(t, r).post("/admin/quarantine/picked", url.Values{"do": {"restore"}, "ids": {"f1-1", "f1-2"}}), http.StatusSeeOther)
				}
				until := func(what string, now func() int, n int) {
					t.Helper()
					if err := support.Until(what, func() (bool, string, error) { return now() == n, strconv.Itoa(now()) + " did", nil }); err != nil {
						t.Fatalf("F7 a slow %s: %v", slow, err)
					}
				}
				until("what is not slow to arrive", quick, want)
				if n := late(); n != 0 {
					t.Fatalf("F7 %d came through the slow %s, so this tests nothing", n, slow)
				}
				letGo()
				until("what was slow to arrive", late, want)
				if want == 2 {
					until("both to be recorded as sent", func() int {
						n, err := strconv.Atoi(value(t, s.DB(), "SELECT count(*) FROM submissions WHERE notified = 1"))
						if err != nil {
							t.Fatal(err)
						}
						return n
					}, want)
				}
			})
		}
	}
}

// TestAStopDoesNotWaitForWhoAsksNothing: browsers open connections before they need
// them. net/http by itself waits more than 5 seconds for each, so a stop that is
// quicker once waits for none; a busy computer only makes it try again.
func TestAStopDoesNotWaitForWhoAsksNothing(t *testing.T) { // F7, S5
	t.Parallel()
	p := installed(t, patient)
	var took []time.Duration
	for range 3 {
		site := p.start(t)
		dial(t, site)
		half := dial(t, site)
		if _, err := io.WriteString(half, "GET /healthz HTTP/1.1\r\nHost: x\r\n"); err != nil {
			t.Fatal(err)
		}
		// The connections are taken in their order, so the program has those above.
		last := newBegun(dial(t, site))
		if _, err := io.WriteString(last.conn, "GET /healthz HTTP/1.1\r\nHost: x\r\n\r\n"); err != nil {
			t.Fatal(err)
		}
		if status, _, err := last.hears(longest); status != http.StatusOK || err != nil {
			t.Fatalf("F7 /healthz answers %d, %v", status, err)
		}
		began := time.Now()
		if err := p.signal(syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
		p.endsWithAllDone(t)
		if took = append(took, time.Since(began)); took[len(took)-1] < 3*time.Second {
			return
		}
	}
	t.Errorf("F7 with silent connections open three stops took %s, want one under 3s", took)
}

// TestAStopWhileTheProgramStarts: what goes on in the background has begun, and
// nothing is answered yet. The start is held there: it has more to say about the rules
// than a pipe holds, and nobody reads it until the signal is given.
func TestAStopWhileTheProgramStarts(t *testing.T) { // F7, S6
	t.Parallel()
	for name, begun := range map[string]func(t *testing.T, p *program, mails *gate){
		"an email is under way": func(t *testing.T, p *program, mails *gate) { p.asked(t, mails, 1, "mail server") },
		"old messages were deleted": func(t *testing.T, p *program, _ *gate) {
			p.until(t, "the data to be open", func() (bool, string) {
				_, err := os.Stat(p.data(newData) + "-wal")
				return err == nil, fmt.Sprint(err)
			})
			db := openRead(t, p.data(newData))
			defer db.Close()
			p.until(t, "the message held for long to be deleted", func() (bool, string) {
				n := value(t, db, "SELECT count(*) FROM submissions WHERE id = 'old'")
				return n == "0", n + " left"
			})
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := installed(t, patient)
			box, mails := slowToGreet(t)
			p.anEmailToAll(t, 2)
			p.last = mailingBy(box)
			p.sql(t, "INSERT INTO submissions (id, form_id, data, is_held, notified, created_at, held_at) VALUES ('old', 'ada', '{}', 1, 0, '2026-01-01 00:00:00', '2026-01-01 00:00:00')",
				`WITH RECURSIVE i(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM i WHERE n < 3000)
				INSERT INTO filter_rules (id, kind, type, value) SELECT 'r' || n, 'block', 'email', 'no address ' || n FROM i`)
			p.unheard = newGate(t)
			site, _, _ := p.runs(t)
			begun(t, p, mails)
			if conn, err := net.Dial("tcp", strings.TrimPrefix(site, "http://")); err == nil {
				conn.Close()
				t.Fatal("it takes visitors already: this test does not reach what it is about")
			}
			if err := p.signal(syscall.SIGTERM); err != nil {
				t.Fatal(err)
			}
			p.unheard.letGo()
			mails.letGo()
			p.endsWithAllDone(t)
			got := p.rows(t, allDelivered)
			if n := len(box.Got()); !slices.Contains([]string{"0 [pending 2]", "1 [pending 1 sent 1]", "2 [sent 2]"}, fmt.Sprint(n, " ", got)) {
				t.Errorf("F7 %d emails arrived, and there are %q", n, got)
			}
		})
	}
}

// TestWhatIsStoredInTheLastSecondIsCounted: a message gets its turn to be stored only
// when the time is up and the emails are cut off. Its email and webhook are never
// done, and are in the numbers with what was under way before.
func TestWhatIsStoredInTheLastSecondIsCounted(t *testing.T) { // F7, S3
	t.Parallel()
	for range 5 {
		p := installed(t, late)
		hook := newService(t)
		mails, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer mails.Close()
		greeted, cut := newGate(t), make(chan struct{})
		go func() { // a mail server that never says a word
			conn, err := mails.Accept()
			if err != nil {
				return
			}
			defer conn.Close()
			greeted.came.Add(1)
			_, _ = io.Copy(io.Discard, conn) // until the program hangs up
			close(cut)
		}()
		host, port, err := net.SplitHostPort(mails.Addr().String())
		if err != nil {
			t.Fatal(err)
		}
		p.last = []string{"SMTP_HOST=" + host, "SMTP_PORT=" + port, "SMTP_FROM=hello@boxworks.example"}
		p.sql(t, "INSERT INTO forms (id, name, email_to, webhook_url, webhook_format) VALUES ('mail', 'Mail', 'me@example.com', '', 'generic'), ('both', 'Both', 'me@example.com', '"+hook.url+"', 'generic')")
		site := p.start(t)
		if a := sends(site, "/f/mail", 1, url.Values{"message": {"before"}}); a.status != http.StatusOK {
			t.Fatalf("a message: %+v", a)
		}
		p.asked(t, greeted, 1, "mail server")
		kind, body := asAlways(text("message", "in the last second"))
		visitor := begins(t, site, "/f/both", kind, body)
		letGo := aWriter(t, p.data(newData))
		visitor.sendsTheRest(t)
		p.stops(t, site, syscall.SIGTERM)
		select {
		case <-cut:
		case <-time.After(longest):
			t.Fatal("F7 the time is up, and the email under way is not cut off")
		}
		letGo()
		said := p.ends(t)
		if got := messagesIn(t, p.data(newData)); !slices.Contains(got, "in the last second") {
			continue // the computer was too busy to store it in the time left
		}
		lines, left := unfinished(said)
		if delete(left, "request"); len(lines) != 1 || fmt.Sprint(left) != "map[email:2 webhook:1]" {
			t.Errorf("F7 it says %q, want one line with 2 emails and 1 webhook. It said:\n%s", lines, said)
		}
		return
	}
	t.Error("F7 five times a message that got its turn in the last seconds was not stored")
}
