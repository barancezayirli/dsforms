package main

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// While some of the people of an email to a waitlist wait for their next try (T71 of phase 6, LCH-R3), its page says how many,
// why, and when the next try is, and claims of no mail server what it did not say. How long they wait is tested in
// internal/broadcaster/later_test.go and internal/hosted/lists_later_test.go.

const (
	news         = "/admin/waitlists/w1/broadcasts/b-News"
	theyAreAsked = "the mail server said to try later"
	itIsAsked    = theyAreAsked // the one that Formward gives its emails to, whoever they are for
)

// notYetTaken is what the page says of those who wait: how many, why, and when the next is tried.
var notYetTaken = regexp.MustCompile(`([\d,]+) (was|were) not taken yet([^.]*)\. The next try is at (\d\d:\d\d)\.`)

// saysWho fails unless a page says of so many people that they wait, with this reason, and that the next try is at a moment.
// Without a reason it may give one, but not that a mail server said to try later.
func saysWho(t *testing.T, item string, a answer, count, why string, next time.Time) {
	t.Helper()
	words := mainOf(a).words
	got := notYetTaken.FindStringSubmatch(words)
	if got == nil {
		t.Errorf("%s the page does not say that %s wait for their next try: %.400q", item, count, words)
		return
	}
	verb := map[bool]string{true: "was", false: "were"}[count == "1"]
	if got[1] != count || got[2] != verb || got[4] != next.UTC().Format("15:04") {
		t.Errorf("%s the page says %q, want %s %s, and the next try at %s", item, got[0], count, verb, next.UTC().Format("15:04"))
	}
	if why != "" && got[3] != ": "+why || why == "" && strings.Contains(got[3], "try later") {
		t.Errorf("%s the page says %q, want the reason %q (nothing: not that a mail server said to try later)", item, got[0], why)
	}
}

// saysNobodyWaits fails where a page says anything of a next try.
func saysNobodyWaits(t *testing.T, item string, a answer) {
	t.Helper()
	if words := mainOf(a).words; strings.Contains(words, "not taken yet") || strings.Contains(words, "next try") || strings.Contains(words, "try later") {
		t.Errorf("%s the page speaks of a next try: %.400q", item, words)
	}
}

// nextTry is the first moment for which an email of the one that is on its way waits.
func nextTry(t *testing.T, db *sql.DB) time.Time {
	t.Helper()
	at, err := time.Parse(time.DateTime, value(t, db, "SELECT CAST(min(waits_until) AS TEXT) FROM deliveries WHERE status = 'pending' AND waits_until <> ''"))
	if err != nil {
		t.Fatalf("nobody waits, so this tests nothing: %v", err)
	}
	return at
}

// TestThePageOfAnEmailSaysWhoWaitsForTheNextTry, by the real worker and a mail server that answers like this, on an install.
func TestThePageOfAnEmailSaysWhoWaitsForTheNextTry(t *testing.T) { // LCH-R3, GRD-AC27
	t.Parallel()
	const later, full, closed = "451 try again later", "452 too much mail", "554 no service here"
	for name, tt := range map[string]struct {
		rcpt   map[string]string // what the mail server says of whom
		greets string            // its first word, where it lets nobody in
		away   bool
		count  string
		why    string
	}{
		"two are to come later":                    {rcpt: map[string]string{"p1": later, "p2": full}, count: "2", why: theyAreAsked},
		"one is":                                   {rcpt: map[string]string{"p3": later}, count: "1", why: itIsAsked},
		"the mail server is away":                  {away: true, count: "3"},
		"it lets nobody in":                        {greets: closed, count: "3"},
		"it asks us to come later, about nobody":   {greets: "421 busy", count: "3"}, // that is ours, not the one of an address
		"one is to come later, and it hangs up on": {rcpt: map[string]string{"p1": later, "p2": "end"}, count: "2"},
		"it hangs up on one":                       {rcpt: map[string]string{"p2": "end"}, count: "1"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, s, _, worker := mailRouter(t, &postbox.Box{Step: func(string) string { return tt.greets }})
			if tt.greets == "" {
				r, s, _, worker = mailRouter(t, &postbox.Box{Answer: func(m postbox.Mail) string {
					who, _, _ := strings.Cut(m.To[0], "@")
					return tt.rcpt[who]
				}})
			}
			if tt.rcpt["p2"] == "end" { // after the text it may have arrived, and is over
				r, s, _, worker = mailRouter(t, asksOneAfterAnother(tt.rcpt))
			}
			if tt.away {
				worker.Mailer = &mail.Mailer{Host: "127.0.0.1", Port: nobodyListens(t), From: "hello@boxworks.example", BaseURL: site}
			}
			aWaitlist(t, s, "w1", "Launch", 3)
			v := admin(t, r)
			sent := must(t, sendsLetter(t, v, v.get(writeTo), theLetter()), http.StatusFound)
			saysNobodyWaits(t, "LCH-R3 before the first try", must(t, v.get(sent.to), http.StatusOK))
			if _, err := worker.RunOnce(); err != nil {
				t.Fatal(err)
			}
			saysWho(t, "LCH-R3 "+name+":", must(t, v.get(sent.to), http.StatusOK), tt.count, tt.why, nextTry(t, s.DB()))
		})
	}
}

// asksOneAfterAnother is a mail server that says these words at the address of somebody, before it has any text.
func asksOneAfterAnother(says map[string]string) *postbox.Box {
	var n atomic.Int64                  // each email has a connection of its own
	order := []string{"p1", "p2", "p3"} // as they joined, which is how they are sent
	return &postbox.Box{Step: func(step string) string {
		if step != "RCPT" {
			return ""
		}
		return says[order[(int(n.Add(1))-1)%len(order)]]
	}}
}

// waiting has an email to so many people under way, of whom these are the rows: how each stands, why, and in how long it is tried.
type aWaiting struct {
	status, why string
	in          time.Duration // 0 is none
}

func waitingOn(t *testing.T, s *store.Store, all ...aWaiting) {
	t.Helper()
	aWaitlist(t, s, "w1", "Launch", len(all))
	if _, err := s.BroadcastToWaitlist(store.Broadcast{ID: "b-News", WaitlistID: "w1", Subject: "News", Body: "Hello"}, nil); err != nil {
		t.Fatal(err)
	}
	for i, one := range all {
		until := ""
		if one.in != 0 {
			until = time.Now().UTC().Add(one.in).Format(time.DateTime)
		}
		if _, err := s.DB().Exec("UPDATE deliveries SET status = ?, error = ?, attempts = 1, waits_until = ? WHERE email = ?", one.status, one.why, until, fmt.Sprintf("p%d@example.com", i+1)); err != nil {
			t.Fatal(err)
		}
	}
}

const (
	saidLater = "send mail: RCPT: 451 4.7.1 try again later"
	itWasAway = "send mail: reach the mail server: connection refused"
)

// TestTheNextTryIsTheFirstThatIsDue: of those who wait alone, and never a moment that is over, or that a clock left which was wrong.
func TestTheNextTryIsTheFirstThatIsDue(t *testing.T) { // LCH-R3
	t.Parallel()
	const year = 365 * 24 * time.Hour
	for name, tt := range map[string]struct {
		rows  []aWaiting
		count string // "" is no word of it
		why   string
		next  time.Duration
	}{
		"the second is due first":              {[]aWaiting{{"pending", saidLater, 25 * time.Minute}, {"pending", saidLater, 9 * time.Minute}}, "2", theyAreAsked, 9 * time.Minute},
		"others were sent, or given up":        {[]aWaiting{{"pending", saidLater, 9 * time.Minute}, {"sent", "", 0}, {"failed", saidLater, 5 * time.Minute}}, "1", itIsAsked, 9 * time.Minute},
		"others were not tried yet":            {[]aWaiting{{"pending", saidLater, 9 * time.Minute}, {"pending", "", 0}}, "1", itIsAsked, 9 * time.Minute},
		"one is being tried just now":          {[]aWaiting{{"pending", saidLater, 9 * time.Minute}, {"pending", itWasAway, -time.Minute}}, "1", itIsAsked, 9 * time.Minute},
		"all are being tried just now":         {[]aWaiting{{"pending", saidLater, -time.Minute}, {"pending", saidLater, -time.Second}}, "", "", 0},
		"one was put off by a wrong clock":     {[]aWaiting{{"pending", saidLater, year}, {"pending", saidLater, 9 * time.Minute}}, "1", itIsAsked, 9 * time.Minute},
		"all were put off by a wrong clock":    {[]aWaiting{{"pending", saidLater, year}}, "", "", 0},
		"one said it, and one was not reached": {[]aWaiting{{"pending", saidLater, 9 * time.Minute}, {"pending", itWasAway, 9 * time.Minute}}, "2", "", 9 * time.Minute},
		"nobody waits":                         {[]aWaiting{{"pending", "", 0}, {"sent", "", 0}}, "", "", 0},
		"more than a thousand":                 {slices.Repeat([]aWaiting{{"pending", saidLater, 9 * time.Minute}}, 1200), "1,200", theyAreAsked, 9 * time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, s := testRouter(t)
			waitingOn(t, s, tt.rows...)
			a := must(t, admin(t, r).get(news), http.StatusOK)
			if tt.count == "" {
				saysNobodyWaits(t, "LCH-R3 "+name+":", a)
				return
			}
			next := time.Now().Add(tt.next)
			for range 2 { // the minute can have changed since the rows were written
				if strings.Contains(a.words, next.UTC().Format("15:04")) {
					break
				}
				next = next.Add(-time.Minute)
			}
			saysWho(t, "LCH-R3 "+name+":", a, tt.count, tt.why, next)
		})
	}
}

// TestWhereWhoWaitsCanNotBeReadThePageSaysNothingWrong: it leaves that out, and says that something is missing.
func TestWhereWhoWaitsCanNotBeReadThePageSaysNothingWrong(t *testing.T) { // LCH-R3, GRD-D22
	t.Parallel()
	r, s := testRouter(t)
	waitingOn(t, s, aWaiting{"pending", saidLater, 20 * time.Minute}, aWaiting{"pending", saidLater, 25 * time.Minute})
	v, next := admin(t, r), nextTry(t, s.DB())
	saysWho(t, "LCH-R3 with nothing refused", must(t, v.get(news), http.StatusOK), "2", theyAreAsked, next)
	watchQueries(t, s).eachRefused(v, func() answer { return v.get(news) }, func(where string, a answer) {
		if a.status != http.StatusOK {
			return
		}
		if notYetTaken.MatchString(a.words) {
			saysWho(t, "GRD-D22 "+where, a, "2", theyAreAsked, next)
		} else if !strings.Contains(a.words, notAll) {
			t.Errorf("GRD-D22 %s: the page leaves out who waits, and does not say that something is missing", where)
		}
	})
}

// laterOnHosted is Acme with the waitlist w1 of these people, and an email to them that the mail server takes from whoever is not
// named here. It has been tried once.
func laterOnHosted(t *testing.T, people []string, later ...string) (h *hosted, at string, as func(*hostedDeps)) {
	t.Helper()
	as = func(d *hostedDeps) {
		d.sendsTo(postbox.Open(t, &postbox.Box{Answer: func(m postbox.Mail) string {
			if slices.Contains(later, m.To[0]) {
				return "451 try again later"
			}
			return ""
		}}))
		withContact(d)
	}
	h = theService(t, as)
	h.addsWaitlist(h.acme, store.Waitlist{ID: "w1", Name: "Spring"})
	h.letterIsOver()
	h.spring(people...)
	ada := h.as(h.ada, h.acme)
	at = must(t, sendsLetter(t, ada, ada.at(toSpring), writtenOn("zz-doors", aPostalAddress)), http.StatusFound).to
	h.standsAs("the first tries to be over", fmt.Sprintf("sending, %d sent, %d waiting", len(people)-len(later), len(later)))
	// From here on they wait for long, however slow this computer is.
	h.in(h.acme, func(s *store.Store) {
		if _, err := s.DB().Exec("UPDATE deliveries SET waits_until = datetime('now', '+20 minutes') WHERE waits_until <> ''"); err != nil {
			t.Fatal(err)
		}
	})
	return h, at, as
}

// howItStands is the email to w1: how it is, how many have it, and how many wait after a first try. It is read in the file beside
// the program, which opens nothing for it.
func (h *hosted) howItStands() (is string) {
	h.t.Helper()
	db, err := support.Open(h.file(h.acme))
	if err != nil {
		h.t.Fatal(err)
	}
	defer db.Close()
	return value(h.t, db, "SELECT b.status || ', ' || count(CASE d.status WHEN 'sent' THEN 1 END) || ' sent, ' || count(CASE WHEN d.status = 'pending' AND d.attempts > 0 THEN 1 END) || ' waiting' "+
		"FROM broadcasts b LEFT JOIN deliveries d ON d.broadcast_id = b.id WHERE b.waitlist_id = 'w1' GROUP BY b.id")
}

// standsAs waits until it is like this.
func (h *hosted) standsAs(what, want string) {
	h.t.Helper()
	if err := support.Until(what, func() (bool, string, error) {
		is := h.howItStands()
		return is == want, is + ", want " + want, nil
	}); err != nil {
		h.t.Fatal(err)
	}
}

// TestThePageOfTheServiceSaysWhoWaits, in words for an owner: whose mail server it was, and nothing of ours. While the plan has no
// emails, or those of the month are used up, it says that instead, and a suspended organization has no such page.
func TestThePageOfTheServiceSaysWhoWaits(t *testing.T) { // LCH-R3, ORG-AC25, ORG-AC29, LCH-R14
	t.Parallel()
	h, at, _ := laterOnHosted(t, []string{"hannah@example.org", "elif@example.org", "omar@example.org"}, "elif@example.org", "omar@example.org")
	ada := h.as(h.ada, h.acme)
	var next time.Time
	h.in(h.acme, func(s *store.Store) { next = nextTry(t, s.DB()) })
	page := must(t, ada.get(at), http.StatusOK)
	saysWho(t, "LCH-R3", page, "2", theyAreAsked, next)
	for _, one := range speaksOfTheRunner(shown(page)) {
		t.Errorf("ORG-AC29 the page of who waits says %s", one)
	}
	h.in(h.acme, func(s *store.Store) {
		if _, err := s.DB().Exec("UPDATE deliveries SET error = ? WHERE waits_until <> ''", itWasAway); err != nil {
			t.Fatal(err)
		}
	})
	page = must(t, ada.get(at), http.StatusOK)
	saysWho(t, "LCH-R3 where our mail server was away", page, "2", "", next)
	for _, one := range speaksOfTheRunner(shown(page)) {
		t.Errorf("ORG-AC29 the page of who waits, as our mail server was away, says %s", one)
	}

	for what, emails := range map[string]int{"without emails in the plan": 0, "with those of the month used up": 1} {
		h.allows(plan.Change{Emails: number(emails)})
		a := must(t, ada.get(at), http.StatusOK)
		a.saysAll(t, "ORG-AC25 "+what, "stopped")
		saysNobodyWaits(t, "LCH-R3 "+what, a)
	}
	h.allows(plan.Change{Emails: number(100)})
	saysWho(t, "LCH-R3 with emails in the plan again", must(t, ada.get(at), http.StatusOK), "2", "", next)
	h.suspends(h.acme)
	if a := ada.get(at); strings.Contains(a.words, "not taken yet") {
		t.Errorf("LCH-R14 a suspended organization is told of a next try: %.300q", a.words)
	}
}

// TestAnEmailIsOverOnceTheLastWhoWaitsIsGone: they are removed, or leave, and nobody waits half an hour for nothing, also where
// the data of the organization is closed right after, as by a restart. While somebody else waits it goes on, at their time.
func TestAnEmailIsOverOnceTheLastWhoWaitsIsGone(t *testing.T) { // LCH-R3, GRD-AC27, ACT-R21, ORG-AC30
	t.Parallel()
	const elif, omar = "elif@example.org", "omar@example.org"
	for how, goes := range map[string]func(t *testing.T, h *hosted, who string){
		"removed by the owner": func(t *testing.T, h *hosted, who string) {
			must(t, h.as(h.ada, h.acme).post(rootOf(h.acme)+"/admin/waitlists/w1/entries/zz-of-"+who+"/delete", nil), http.StatusFound)
		},
		"left with the button of their mail program": func(t *testing.T, h *hosted, who string) {
			leavesByMail(t, "ACT-AC44", h, h.leaveLink(who))
		},
	} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			h, at, as := laterOnHosted(t, []string{"hannah@example.org", elif, omar}, elif, omar)
			goes(t, h, elif)
			h.standsAs("the first of two to be gone", "sending, 1 sent, 1 waiting")
			var next time.Time
			h.in(h.acme, func(s *store.Store) { next = nextTry(t, s.DB()) })
			if err := support.Until("the service to know when the other is tried", func() (bool, string, error) {
				note, noted, err := h.main.MailNote(h.acme)
				return noted && note.Due.Equal(next), fmt.Sprintf("noted %v for %s, want %s", noted, note.Due, next), err
			}); err != nil {
				t.Fatal(err)
			}

			goes(t, h, omar)
			h.startsAgain(as)
			due, err := h.main.MailToSend()
			if err != nil {
				t.Fatal(err)
			}
			const over = "done, 1 sent, 0 waiting"
			if is := h.howItStands(); is != over && !slices.ContainsFunc(due, func(one service.DueMail) bool { return one.Organization == h.acme }) {
				t.Fatalf("LCH-R3 the last who waited is gone, the email is %q, and nothing comes to it before their next try would have been, at %s", is, next)
			}
			h.behind.SendMail(context.Background()) // as the program does as it starts, and every few seconds
			h.standsAs("the email to be over once the last who waits is gone", over)
			if err := support.Until("no email to be noted any more", func() (bool, string, error) {
				_, noted, err := h.main.MailNote(h.acme)
				return !noted, "there is a note", err
			}); err != nil {
				t.Error(err)
			}
			saysNobodyWaits(t, "LCH-R3 once it is over", must(t, h.as(h.ada, h.acme).get(at), http.StatusOK))
		})
	}
}
