package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/broadcaster"
	"github.com/barancezayirli/formward/internal/config"
	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What the emails to a waitlist have of the way out, and what whoever left still gets of them.
// The same on the hosted service, with its plan, is in hosted_leave_test.go.

// withLetters is an install whose own address is at, with a waitlist w1 of so many people that
// confirms each sign-up. settled waits until every confirmation that was begun is over.
type withLetters struct {
	t      *testing.T
	r      http.Handler
	s      *store.Store
	box    *postbox.Box
	mailer *mail.Mailer
	work   *underway.Work
}

func lettersAt(t *testing.T, at string, people int, as ...*postbox.Box) *withLetters {
	t.Helper()
	l := &withLetters{t: t, box: postbox.Open(t, as...), work: untilTheEnd(t)}
	l.mailer = &mail.Mailer{Host: l.box.Host, Port: l.box.Port, From: "Boxworks <hello@boxworks.example>", BaseURL: at}
	l.r, l.s = routerWith(t, serverDeps{mailer: l.mailer, sendMailer: l.mailer, work: l.work, cfg: config.Config{BaseURL: at, RateBurst: 10000, RatePerMinute: 10000}})
	aWaitlist(t, l.s, "w1", "Workshop places", people)
	if _, err := l.s.DB().Exec("UPDATE waitlists SET confirm_subject = 'You are number {{position}}', confirm_body = 'Hi {{name}}' WHERE id = 'w1'"); err != nil {
		t.Fatal(err)
	}
	return l
}

func (l *withLetters) settled() {
	l.t.Helper()
	ctx, done := context.WithTimeout(context.Background(), support.Hangs)
	defer done()
	if left := l.work.Wait(ctx); len(left) > 0 {
		l.t.Fatalf("after %v these are under way: %v", support.Hangs, left)
	}
}

// worker sends the emails to waitlists, as a start of the program makes it.
func (l *withLetters) worker(tries int) *broadcaster.Worker {
	return newWorker(config.Config{BaseURL: l.mailer.BaseURL, BroadcastMaxAttempts: tries}, l.s, new(underway.Work), l.mailer)
}

// writesToAll sends one email to everyone on w1.
func (l *withLetters) writesToAll(subject string) {
	l.t.Helper()
	if _, err := l.s.BroadcastToWaitlist(store.Broadcast{ID: "b-" + subject, WaitlistID: "w1", Subject: subject, Body: "Hello"}, nil); err != nil {
		l.t.Fatal(err)
	}
}

// signsUp is a sign-up on w1 as the nth visitor.
func (l *withLetters) signsUp(n int, email, name string) answer {
	l.t.Helper()
	return writes(l.t, l.r, n, "/w/w1", asJSON, url.Values{"email": {email}, "name": {name}}.Encode())
}

func (l *withLetters) leaves(email string) {
	l.t.Helper()
	leavesByMail(l.t, "ACT-AC45", l.r, leaveLink(l.t, l.s, "w1", email))
	isOut(l.t, "ACT-AC45", l.s, "w1", email, true)
}

// got fails unless somebody has so many emails.
func (l *withLetters) got(item, email string, want int) {
	l.t.Helper()
	if n := len(lettersTo(l.box, email)); n != want {
		l.t.Errorf("%s %s has %d emails, want %d", item, email, n, want)
	}
}

// hasEnded fails unless the one email to everyone is sent, to so many people.
func (l *withLetters) hasEnded(item string, total int) {
	l.t.Helper()
	got := value(l.t, l.s.DB(), "SELECT (SELECT group_concat(status) FROM broadcasts) || ', ' || (SELECT count(*) FROM deliveries) || ' in all, ' || (SELECT count(*) FROM deliveries WHERE status = 'sent') || ' sent'")
	if want := fmt.Sprintf("done, %d in all, %d sent", total, total); got != want {
		l.t.Errorf("%s the sending is %q, want %q", item, got, want)
	}
}

func TestEachEmailToAWaitlistHasTheWayOut(t *testing.T) { // ACT-R20, ACT-AC42, email.waitlist
	t.Parallel()
	l := lettersAt(t, site, 2) // two from before the update, who have no key
	if a := l.signsUp(1, "hannah@example.com", "Hannah"); a.status != http.StatusOK {
		t.Fatalf("the sign-up is answered %d", a.status)
	}
	l.settled()
	first := mailTo(t, l.box, "hannah@example.com", 1)
	first.Says(t, "You are number 3", "You get this because you joined Workshop places", leaveIt)
	hers := wayOut(t, "ACT-R20 the confirmation", first)

	l.writesToAll("News")
	inARow(t, 2, l.worker(3).RunOnce)
	all := []string{hers}
	if again := wayOut(t, "ACT-R20 the sending", mailTo(t, l.box, "hannah@example.com", 2)); again != hers {
		t.Errorf("ACT-R20 her second email leads to %q, and her first to %q", again, hers)
	}
	for _, who := range []string{"p1@example.com", "p2@example.com"} {
		e := mailTo(t, l.box, who, 1)
		e.Says(t, "News", "You get this because you joined Workshop places", leaveIt)
		link := wayOut(t, "ACT-R20 the first email to "+who, e)
		if slices.Contains(all, link) {
			t.Errorf("ACT-R20 %s has the link of somebody else", who)
		}
		all = append(all, link)
	}
	// The links do what they say, each for its own person.
	leavesByMail(t, "ACT-R20", l.r, all[1])
	for who, want := range map[string]bool{"hannah@example.com": false, "p1@example.com": true, "p2@example.com": false} {
		isOut(t, "ACT-R20 by the link of the first", l.s, "w1", who, want)
	}
	leavesByMail(t, "ACT-R20", l.r, hers)
	isOut(t, "ACT-R20 by the link of the confirmation", l.s, "w1", "hannah@example.com", true)
}

// TestOnAnInstallWithoutHttpsTheFootHasTheLink, and the head has nothing that a mail program would
// not use.
func TestOnAnInstallWithoutHttpsTheFootHasTheLink(t *testing.T) { // ACT-R20, E56
	t.Parallel()
	const at = "http://forms.example.com:8080"
	l := lettersAt(t, at, 0)
	if a := l.signsUp(1, "hannah@example.com", "Hannah"); a.status != http.StatusOK {
		t.Fatalf("the sign-up is answered %d", a.status)
	}
	l.settled()
	l.writesToAll("News")
	inARow(t, 2, l.worker(3).RunOnce)
	for n := range 2 {
		e := mailTo(t, l.box, "hannah@example.com", n+1)
		for name := range e.Header {
			if strings.HasPrefix(name, "List-") {
				t.Errorf("ACT-R20 on http the head of %q has %s", e.Subject, name)
			}
		}
		links := e.Page.Links()
		if len(links) == 0 || !strings.HasPrefix(links[len(links)-1], at+"/w/w1/leave/") || !strings.Contains(e.Text, links[len(links)-1]) {
			t.Fatalf("ACT-R20 on http the foot of %q leads to %q", e.Subject, links)
		}
		if n == 1 {
			leavesByMail(t, "ACT-R20", l.r, strings.TrimPrefix(links[len(links)-1], at))
		}
	}
	isOut(t, "ACT-R20 by the link of an install on http", l.s, "w1", "hannah@example.com", true)
}

// TestWhoLeavesWhileItIsUnderWay: a round has picked all four, and the mail server has the first of
// them as that one leaves, and one more.
func TestWhoLeavesWhileItIsUnderWay(t *testing.T) { // ACT-AC45, E38, E53
	t.Parallel()
	for name, says := range map[string]string{"it is taken": "", "asked to come later": "451 try again later", "refused": "550 no such mailbox", "hung up on": "end"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var mu sync.Mutex
			var leave func(first string) // set before anything is sent
			had := map[string]int{}      // how often the server was handed one to somebody
			l := lettersAt(t, site, 4, &postbox.Box{Answer: func(m postbox.Mail) string {
				mu.Lock()
				defer mu.Unlock()
				had[m.To[0]]++
				if len(had) == 1 && had[m.To[0]] == 1 {
					leave(m.To[0])
					return says
				}
				return ""
			}})
			keys, all := map[string]string{}, []string{"p1@example.com", "p2@example.com", "p3@example.com", "p4@example.com"}
			for _, who := range all {
				key, err := l.s.LeaveKey("w1", who)
				if err != nil {
					t.Fatal(err)
				}
				keys[who] = key
			}
			var other string
			var went []error
			mu.Lock()
			leave = func(first string) {
				other = all[(slices.Index(all, first)+1)%len(all)]
				for _, who := range []string{first, other} {
					went = append(went, l.s.Leave("w1", keys[who], time.Now()))
				}
			}
			mu.Unlock()
			l.writesToAll("News")
			inARow(t, 5, l.worker(5).RunOnce)
			inARow(t, 2, l.worker(5).RunOnce) // after a new start
			mu.Lock()
			defer mu.Unlock()
			if len(went) != 2 || went[0] != nil || went[1] != nil {
				t.Fatalf("the two leave with %v", went)
			}
			for _, who := range all {
				want := 1
				if who == other {
					want = 0
				}
				if had[who] != want {
					t.Errorf("ACT-AC45 the server was handed %d emails to %s, want %d", had[who], who, want)
				}
			}
			if got := value(t, l.s.DB(), "SELECT (SELECT status FROM broadcasts) || ' ' || (SELECT count(*) FROM deliveries WHERE status NOT IN ('sent', 'failed')) || ' ' || (SELECT count(*) FROM deliveries WHERE email = ?)", other); got != "done 0 0" {
				t.Errorf("ACT-AC45 the sending is %q: want it done, with nobody to come and without who left", got)
			}
		})
	}
}

// TestASendingThatGoesOnLeavesOutWhoLeft: it stopped at a failed try, or as the program did.
func TestASendingThatGoesOnLeavesOutWhoLeft(t *testing.T) { // ACT-AC45
	t.Parallel()
	for name, failed := range map[string]bool{"after a try that failed": true, "after a new start": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var mu sync.Mutex
			on := failed
			l := lettersAt(t, site, 3, &postbox.Box{Step: func(step string) string {
				mu.Lock()
				defer mu.Unlock()
				if on && step == "RCPT" {
					return "451 try again later"
				}
				return ""
			}})
			l.writesToAll("News")
			worker := l.worker(5)
			if failed {
				inARow(t, 1, worker.RunOnce)
			}
			l.got("ACT-AC45 before they leave", "p2@example.com", 0)
			l.leaves("p2@example.com")
			mu.Lock()
			on = false
			mu.Unlock()
			if !failed {
				worker = l.worker(5)
			}
			inARow(t, 3, worker.RunOnce)
			for who, want := range map[string]int{"p1@example.com": 1, "p2@example.com": 0, "p3@example.com": 1} {
				l.got("ACT-AC45 "+name, who, want)
			}
			l.hasEnded("ACT-AC45 "+name, 2)
		})
	}
}

// TestASendingToNobodyIsOver: all of them left before the first of its emails.
func TestASendingToNobodyIsOver(t *testing.T) { // ACT-AC45
	t.Parallel()
	l := lettersAt(t, site, 2)
	l.writesToAll("News")
	l.leaves("p1@example.com")
	l.leaves("p2@example.com")
	inARow(t, 2, l.worker(3).RunOnce)
	if n := len(l.box.Got()); n != 0 {
		t.Errorf("ACT-AC45 %d emails go to people who left", n)
	}
	l.hasEnded("ACT-AC45", 0)
}

// TestNoEmailGoesWithoutItsLink: whatever of the data can't be read or written, an email of a
// sending has a link that works or is not sent yet, and in the end each has theirs once.
func TestNoEmailGoesWithoutItsLink(t *testing.T) { // ACT-R20
	t.Parallel()
	l := lettersAt(t, site, 3)
	l.writesToAll("News")
	worker := l.worker(1000)
	q := watchQueries(t, l.s)
	q.Each(t, func() { inARow(t, 1, worker.RunOnce) }, func(string) {})
	inARow(t, 3, worker.RunOnce)
	for _, who := range []string{"p1@example.com", "p2@example.com", "p3@example.com"} {
		l.got("ACT-R20", who, 1)
		link := wayOut(t, "ACT-R20", mailTo(t, l.box, who, 1))
		leavesByMail(t, "ACT-R20", l.r, link)
		isOut(t, "ACT-R20 by the link of an email that was held up", l.s, "w1", who, true)
	}
	l.hasEnded("ACT-R20", 3)
}

// TestNoConfirmationGoesWithoutItsLink is the same for the email after a sign-up.
func TestNoConfirmationGoesWithoutItsLink(t *testing.T) { // ACT-R20
	t.Parallel()
	l := lettersAt(t, site, 0)
	q := watchQueries(t, l.s)
	q.WithWhatIsLeft() // the email goes out beside the answer
	n := 0
	q.Each(t, func() {
		n++
		_ = l.signsUp(n, fmt.Sprintf("n%d@example.com", n), "Ada")
		l.settled()
	}, func(string) {})
	got := l.box.Got()
	if len(got) == 0 {
		t.Fatal("ACT-R20 no confirmation went out at all")
	}
	for _, m := range got {
		e := m.Open(t)
		leavesByMail(t, "ACT-R20", l.r, wayOut(t, "ACT-R20 the confirmation to "+m.To[0], e))
		isOut(t, "ACT-R20", l.s, "w1", m.To[0], true)
	}
}

// TestWhoLeftAndSignsUpAgain: by themselves or by a stranger, who learns nothing of it.
func TestWhoLeftAndSignsUpAgain(t *testing.T) { // ACT-AC46, E39
	t.Parallel()
	l := lettersAt(t, site, 0)
	const who = "hannah@example.com"
	joins := func(n int, email, name string) string {
		t.Helper()
		a := l.signsUp(n, email, name)
		l.settled()
		if a.status != http.StatusOK {
			t.Errorf("ACT-AC46 sign-up %d is answered %d", n, a.status)
		}
		return strings.TrimSpace(a.body)
	}
	first := joins(1, who, "Hannah")
	joins(2, "ada@example.com", "Ada")
	l.got("ACT-AC46 at the first sign-up", who, 1)
	link := wayOut(t, "ACT-AC46", mailTo(t, l.box, who, 1))

	leavesByMail(t, "ACT-AC46", l.r, link)
	if again := joins(3, who, "Eve"); again != first {
		t.Errorf("ACT-AC46 who left and signs up again is answered %s, and the first time %s", again, first)
	}
	isOut(t, "ACT-AC46 who signs up again", l.s, "w1", who, false)
	l.got("ACT-AC46 back once", who, 2)
	e := mailTo(t, l.box, who, 2)
	e.Says(t, "You are number 1", "Hi Hannah") // what was typed the first time, in the old place
	e.NeverSays(t, "Eve")
	if is := wayOut(t, "ACT-AC46 the second confirmation", e); is != link {
		t.Errorf("ACT-AC46 the second confirmation leads to %q, and the first to %q", is, link)
	}
	// Signing up once more, without leaving, sends nothing.
	joins(4, who, "Hannah")
	l.got("ACT-AC46 back once, and signed up twice", who, 2)

	// One for each time they are back, and three a day at most, in whichever capitals. The first
	// sign-up is none of the three.
	for n := range 4 {
		leavesByMail(t, "ACT-AC46", l.r, link)
		joins(5+n, []string{who, "Hannah@example.com"}[n%2], "Hannah")
		isOut(t, "ACT-AC46 who signs up again and again", l.s, "w1", who, false)
	}
	if n := len(lettersTo(l.box, who)) + len(lettersTo(l.box, "Hannah@example.com")); n != 1+3 {
		t.Errorf("ACT-AC46 somebody whom a stranger signs up again and again has %d confirmations in a day, want the first and 3", n)
	}
	l.got("ACT-AC46 meanwhile", "ada@example.com", 1)
	joins(20, "third@example.com", "Third") // the limit is of one address, not of all
	l.got("ACT-AC46 somebody else", "third@example.com", 1)
}

// TestTheButtonToJoinAgainSendsNothing: no confirmation, and nothing of a sending that is under way.
func TestTheButtonToJoinAgainSendsNothing(t *testing.T) { // ACT-AC46
	t.Parallel()
	l := lettersAt(t, site, 2)
	link := leaveLink(t, l.s, "w1", "p1@example.com")
	l.writesToAll("News")
	leavesByMail(t, "ACT-AC46", l.r, link)
	v := newVisitor(t, l.r)
	page := v.get(link)
	for range 2 {
		v.lands(v.press(page, joinAgain, nil)).saysAll(t, "ACT-AC46", isBack)
	}
	l.settled()
	inARow(t, 2, l.worker(3).RunOnce)
	l.got("ACT-AC46 by the button, while a sending is under way", "p1@example.com", 0)
	l.hasEnded("ACT-AC46", 1)
	l.writesToAll("Later")
	inARow(t, 2, l.worker(3).RunOnce)
	l.got("ACT-AC46 of the next sending", "p1@example.com", 1)
	l.got("ACT-AC46 of both", "p2@example.com", 2)
}

// TestTheTwoSpellingsOfOnePersonGetOneEmail: once they left and came back.
func TestTheTwoSpellingsOfOnePersonGetOneEmail(t *testing.T) { // ACT-R21, E38
	t.Parallel()
	l := lettersAt(t, site, 0)
	if _, err := l.s.DB().Exec(`INSERT INTO waitlist_entries (id, waitlist_id, email, data, ip) VALUES
		('older', 'w1', 'Hannah@example.com', '{"name": "Hannah"}', ''), ('newer', 'w1', 'hannah@example.com', '{"name": "H"}', '')`); err != nil {
		t.Fatal(err)
	}
	letters := func() (n int) {
		return len(lettersTo(l.box, "Hannah@example.com")) + len(lettersTo(l.box, "hannah@example.com"))
	}
	leavesByMail(t, "ACT-R21", l.r, leaveLink(t, l.s, "w1", "hannah@example.com"))
	if _, err := l.s.BroadcastToWaitlist(store.Broadcast{ID: "b0", WaitlistID: "w1", Subject: "None", Body: "Hello"}, nil); err == nil {
		t.Error("ACT-R21 with the only person gone an email goes to somebody")
	}
	if a := l.signsUp(1, "HANNAH@example.com", "Eve"); a.status != http.StatusOK {
		t.Errorf("ACT-R21 the sign-up is answered %d", a.status)
	}
	l.settled()
	if n := letters() + len(lettersTo(l.box, "HANNAH@example.com")); n != 1 {
		t.Errorf("ACT-R21 coming back is confirmed by %d emails, want one", n)
	}
	before := letters()
	l.writesToAll("News")
	inARow(t, 2, l.worker(3).RunOnce)
	if n := letters() - before; n != 1 || value(t, l.s.DB(), "SELECT group_concat(email) FROM deliveries") != "Hannah@example.com" {
		t.Errorf("ACT-R21 a sending is %d emails to them, want one, to the older spelling", n)
	}
}
