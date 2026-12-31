package main

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// Leaving a waitlist of an organization of the hosted service: what leave_test.go and
// leave_sending_test.go say of an install, where the plan, the other organizations and the
// service's own clock have a part in it. The list is w1, "Spring", of Acme (goesOut).

// spring puts people on w1 beside the pages, so that nothing is sent to them.
func (h *hosted) spring(who ...string) {
	h.t.Helper()
	h.in(h.acme, func(s *store.Store) {
		for _, email := range who {
			if _, err := s.TakeEntry(store.WaitlistEntry{ID: "zz-of-" + email, WaitlistID: "w1", Email: email, RawData: `{"name": "Hannah"}`, CreatedAt: h.now()}, store.NoLimit()); err != nil {
				h.t.Fatal(err)
			}
		}
	})
}

// leaveLink is leaveLink for somebody on w1.
func (h *hosted) leaveLink(email string) (link string) {
	h.t.Helper()
	h.in(h.acme, func(s *store.Store) { link = leaveLink(h.t, s, "w1", email) })
	return link
}

func (h *hosted) isOut(item, email string, want bool) {
	h.t.Helper()
	h.in(h.acme, func(s *store.Store) { isOut(h.t, item, s, "w1", email, want) })
}

// leaves is the button of a mail program, for somebody on w1.
func (h *hosted) leaves(item, email string) (link string) {
	h.t.Helper()
	link = h.leaveLink(email)
	leavesByMail(h.t, item, h, link)
	h.isOut(item, email, true)
	return link
}

func TestAPersonLeavesAListOfAnOrganization(t *testing.T) { // ACT-AC43, ACT-AC44, ACT-R20, public.unsubscribe
	t.Parallel()
	h := theService(t, nil)
	h.addsWaitlist(h.acme, store.Waitlist{ID: "w1", Name: "Spring"})
	const who = "hannah@example.org"
	h.spring(who)
	link, v := h.leaveLink(who), newVisitor(t, h)
	page := must(t, v.get(link), http.StatusOK)
	page.saysAll(t, "ACT-AC43", leaveAsks, "You get no more emails about Spring from "+acmeName+".")
	page.saysNone(t, "ACT-AC43", who)
	for _, sent := range clicks() {
		for _, says := range []map[string]string{nil, {"Origin": "https://mail.example", "Sec-Fetch-Site": "cross-site"}} {
			didAsRFC8058(t, "ACT-AC44", programSends(t, h, link, sent[0], sent[1], says))
			h.isOut("ACT-AC44", who, true)
			h.in(h.acme, func(s *store.Store) {
				if err := s.JoinAgain("w1", strings.TrimPrefix(link, "/w/w1/leave/")); err != nil {
					t.Error(err)
				}
			})
		}
	}
	if a := programSends(t, h, link, urlencoded, "", nil); a.status != http.StatusBadRequest {
		t.Errorf("ACT-AC43 an empty post is answered %d, want 400", a.status)
	}
	h.isOut("ACT-AC43 after an empty post", who, false)
	v.lands(v.press(page, leaveIt, nil)).saysAll(t, "ACT-AC43", hasLeft, who+" gets no more emails about Spring.")
	h.isOut("ACT-AC43 by the button", who, true)

	h.later(366 * 24 * time.Hour)
	again := must(t, newVisitor(t, h).get(link), http.StatusOK)
	again.saysAll(t, "ACT-AC43 a year later", hasLeft, joinAgain)
	v = newVisitor(t, h)
	v.lands(v.press(again, joinAgain, nil)).saysAll(t, "ACT-AC46 a year later", isBack)
	h.isOut("ACT-AC46 a year later", who, false)
	leavesByMail(t, "ACT-AC43 a year later", h, link)
	h.isOut("ACT-AC43 a year later", who, true)
}

// TestALinkWorksInItsOwnOrganizationAlone, and says the same of whatever is wrong with it.
func TestALinkWorksInItsOwnOrganizationAlone(t *testing.T) { // ACT-AC43, E40, ORG-AC9
	t.Parallel()
	h := theService(t, withContact)
	h.addsWaitlist(h.acme, store.Waitlist{ID: "w1", Name: "Spring"})
	h.addsWaitlist(h.box, store.Waitlist{ID: "w2", Name: "Spring"})
	const who = "hannah@example.org"
	h.spring(who)
	h.in(h.box, func(s *store.Store) {
		if _, err := s.TakeEntry(store.WaitlistEntry{ID: "e1", WaitlistID: "w2", Email: who, RawData: "{}"}, store.NoLimit()); err != nil {
			t.Fatal(err)
		}
	})
	link := h.leaveLink(who)
	key := strings.TrimPrefix(link, "/w/w1/leave/")
	same := func(when string, links map[string]string) {
		t.Helper()
		for how, ask := range map[string]func(string) answer{
			"opened":            func(path string) answer { return newVisitor(t, h).get(path) },
			"by a mail program": func(path string) answer { return programSends(t, h, path, urlencoded, oneClick, nil) },
		} {
			first := ask("/w/w2/leave/" + strings.Repeat("A", len(key)))
			if first.status != http.StatusNotFound {
				t.Errorf("ACT-AC43 %s, a link of nobody is answered %d, want 404", how, first.status)
			}
			first.saysAll(t, "ACT-AC43", noLink)
			for what, path := range links {
				if is := sameAnswer(first, ask(path)); is != "" {
					t.Errorf("ACT-AC43 %s %s, a link %s and one that was never made: %s", when, how, what, is)
				}
			}
		}
	}
	same("at first", map[string]string{"of another organization's list": "/w/w2/leave/" + key, "of a list that never was": "/w/zz-never/leave/" + key, "cut": link[:len(link)-1]})
	h.in(h.box, func(s *store.Store) { isOut(t, "ACT-AC43 of the other organization", s, "w2", who, false) })
	h.isOut("ACT-AC43 after links that don't work", who, false)
	h.as(h.ada, h.acme).removesIt(acmeName).saysNone(t, "ACT-AC43", "went wrong")
	same("once it is deleted", map[string]string{"of a deleted organization": link})
}

// TestAProviderLeavesForAllItsPeopleOnTheService: only links that nobody has are of what one
// address may do, whether the list is there or not.
func TestAProviderLeavesForAllItsPeopleOnTheService(t *testing.T) { // ACT-AC44, design §3
	t.Parallel()
	h := theService(t, func(d *hostedDeps) { d.cfg.RateBurst, d.cfg.RatePerMinute = 5, 5 })
	h.addsWaitlist(h.acme, store.Waitlist{ID: "w1", Name: "Spring"})
	var who, links []string
	for n := range 201 {
		who = append(who, fmt.Sprintf("n%d@example.org", n))
	}
	h.spring(who...)
	h.in(h.acme, func(s *store.Store) {
		for _, email := range who {
			links = append(links, leaveLink(t, s, "w1", email))
		}
	})
	from := func(path string) int {
		return newVisitor(t, h).sendsFrom("203.0.113.9", path, chrome, urlencoded, strings.NewReader(oneClick)).status
	}
	for n, link := range links[:200] {
		if got := from(link); got != http.StatusOK {
			t.Fatalf("ACT-AC44 post %d of a provider is answered %d", n+1, got)
		}
	}
	h.in(h.acme, func(s *store.Store) {
		if n, err := s.BroadcastToWaitlist(store.Broadcast{ID: "zz-left", WaitlistID: "w1", Subject: "x", Body: "x"}, nil); err != nil || n != 1 {
			t.Errorf("ACT-AC44 after 200 of 201 left an email goes to %d people, %v", n, err)
		}
	})
	var got []int
	for n := range 12 {
		got = append(got, from(fmt.Sprintf("/w/w1/leave/nobodyhasthislink%05d", n)))
	}
	if got[0] != http.StatusNotFound || !slices.Contains(got, http.StatusTooManyRequests) {
		t.Errorf("ACT-AC44 twelve links that nobody has are answered %v; want 404, and then 429", got)
	}
	if got := from(links[200]); got != http.StatusOK {
		t.Errorf("ACT-AC44 after them a link that somebody has is answered %d", got)
	}
}

// TestComingBackIsNoneOfThePlan: with the month full too, and with the confirmation that others wait for.
func TestComingBackIsNoneOfThePlan(t *testing.T) { // ACT-AC46, E39
	t.Parallel()
	h, box, _ := goesOut(t, 1)
	const who = "hannah@example.org"
	joins := func(n int, email string) {
		t.Helper()
		thanked(t, "a sign-up", writes(t, h, n, "/w/w1", chrome, url.Values{"email": {email}, "name": {"Hannah"}}.Encode()))
		h.settled()
	}
	joins(1, who)
	link := wayOut(t, "ACT-AC46", mailTo(t, box, who, 1))
	joins(2, "waits@example.org")
	before, err := h.counted(h.acme)
	if err != nil {
		t.Fatal(err)
	}
	leavesByMail(t, "ACT-AC46", h, link)
	joins(3, who)
	h.isOut("ACT-AC46 with the month full", who, false)
	if is := wayOut(t, "ACT-AC46", mailTo(t, box, who, 2)); is != link {
		t.Errorf("ACT-AC46 the second confirmation leads to %q, and the first to %q", is, link)
	}
	if after, err := h.counted(h.acme); err != nil || after != before {
		t.Errorf("ACT-AC46 the month has %+v after somebody came back, %v, and had %+v", after, err, before)
	}
	if n := len(lettersTo(box, "waits@example.org")); n != 0 {
		t.Errorf("ACT-AC46 who waits for a bigger plan has %d emails", n)
	}
	for n := range 3 {
		leavesByMail(t, "ACT-AC46", h, link)
		joins(4+n, who)
	}
	if n := len(lettersTo(box, who)); n != 3 {
		t.Errorf("ACT-AC46 somebody whom a stranger signs up again and again has %d confirmations in a day, want 3", n)
	}
	h.isOut("ACT-AC46 without a confirmation", who, false)
}

// TestWhoComesBackLosesNoConfirmation: where the plan, or something of the organization's own, can't
// be read as it is to go, it goes later.
func TestWhoComesBackLosesNoConfirmation(t *testing.T) { // ACT-AC46
	t.Parallel()
	for of, own := range map[string]bool{"the main database": false, "the organization's own": true} {
		t.Run(of, func(t *testing.T) {
			t.Parallel()
			h, box, _ := goesOut(t, 1000)
			h.letterIsOver()
			var who []string
			for n := range 60 {
				who = append(who, fmt.Sprintf("n%d@example.org", n))
			}
			h.spring(who...)
			for _, email := range who {
				h.leaves("ACT-AC46", email)
			}
			q, n, back := dbfail.Watch(t, h.main.DB()), 0, []string{}
			sweep := q.EachOf
			if own {
				h.in(h.acme, func(s *store.Store) { q = dbfail.Watch(t, s.DB()) })
				sweep = q.EachAloneOf // with all after it refused, nothing could be kept for later
			}
			q.WithWhatIsLeft() // the email goes out beside the answer
			sweep(t, 0, 1, func() {
				if n == len(who) {
					t.Fatal("more is asked of the database than there are people here")
				}
				if a := writes(t, h, n, "/w/w1", asJSON, "email="+who[n]); a.status == http.StatusOK {
					back = append(back, who[n])
				}
				n++
				h.settled()
			}, func(string) {})
			h.behind.Round(context.Background())
			h.behind.SendMail(context.Background())
			h.settled()
			for _, email := range back {
				h.isOut("ACT-AC46", email, false)
				if n := len(lettersTo(box, email)); n != 1 {
					t.Errorf("ACT-AC46 %s came back and has %d confirmations, want one", email, n)
				}
			}
		})
	}
}

// TestAConfirmationThatIsOwedGoesWithItsLink: whatever of the organization's own database can't be
// read or written as it is to go, none is lost, and none goes without its link.
func TestAConfirmationThatIsOwedGoesWithItsLink(t *testing.T) { // ACT-R20
	t.Parallel()
	h, box, _ := goesOut(t, 1000, staysOpen)
	h.letterIsOver()
	var who []string
	for n := range 60 {
		who = append(who, fmt.Sprintf("n%d@example.org", n))
	}
	h.spring(who...)
	var q *dbfail.Queries
	h.in(h.acme, func(s *store.Store) { q = dbfail.Watch(t, s.DB()) })
	q.WithWhatIsLeft() // a round is behind any request
	owed := 0
	q.EachAloneOf(t, 0, 1, func() {
		if owed == len(who) {
			t.Fatal("more is asked of the database than there are people here")
		}
		q.Unwatched(func() {
			h.in(h.acme, func(s *store.Store) {
				if _, err := s.DB().Exec("UPDATE waitlist_entries SET confirm_owed = 1 WHERE waitlist_id = 'w1' AND email = ?", who[owed]); err != nil {
					t.Fatal(err)
				}
			})
		})
		owed++
		h.behind.Round(context.Background())
		h.settled()
		h.later(time.Hour) // a claim that nobody gave back is over
		// The next round, in which all can be read, sends it: as many as came to be owed would be asked for at once otherwise.
		q.Unwatched(func() {
			h.behind.Round(context.Background())
			h.settled()
		})
		if n := len(lettersTo(box, who[owed-1])); n == 0 {
			t.Errorf("ACT-R20 the confirmation of %s is not sent by the round after", who[owed-1])
		}
	}, func(string) {})
	h.behind.Round(context.Background())
	h.settled()
	for _, email := range who[:owed] {
		got := lettersTo(box, email)
		if len(got) == 0 {
			t.Errorf("ACT-R20 the confirmation of %s is lost", email)
		}
		for _, m := range got {
			if link := m.Open(t).WayOut(t, h.site); link != h.site+h.leaveLink(email) {
				t.Errorf("ACT-R20 the confirmation of %s leads to %q, want their own link", email, link)
			}
		}
	}
}

// TestAConfirmationThatIsOwedIsNotSentToWhoLeft, nor when they are back by the button.
func TestAConfirmationThatIsOwedIsNotSentToWhoLeft(t *testing.T) { // ACT-AC45, ACT-AC46, E53
	t.Parallel()
	h, box, _ := goesOut(t, 1000)
	h.letterIsOver() // the one that Acme owes from before takes emails of the month too
	h.spring("left@example.org", "back@example.org", "stays@example.org")
	h.in(h.acme, func(s *store.Store) {
		if _, err := s.DB().Exec("UPDATE waitlist_entries SET confirm_owed = 1 WHERE waitlist_id = 'w1'"); err != nil {
			t.Fatal(err)
		}
	})
	h.leaves("ACT-AC45", "left@example.org")
	link := h.leaves("ACT-AC45", "back@example.org")
	v := newVisitor(t, h)
	v.lands(v.press(v.get(link), joinAgain, nil)).saysAll(t, "ACT-AC46", isBack)
	used, err := h.main.EmailsUsed(h.acme)
	if err != nil {
		t.Fatal(err)
	}
	h.behind.Round(context.Background())
	h.behind.SendMail(context.Background())
	mailTo(t, box, "stays@example.org", 1)
	h.settled()
	for _, who := range []string{"left@example.org", "back@example.org"} {
		if n := len(lettersTo(box, who)); n != 0 {
			t.Errorf("ACT-AC45 %s has %d emails, want none", who, n)
		}
	}
	h.emailsUsed("ACT-AC45", used+1)
}

// TestASendingThatWaitsForThePlanLeavesOutWhoLeft: the month's emails are used up in the middle of
// it. Who leaves takes none of the next.
func TestASendingThatWaitsForThePlanLeavesOutWhoLeft(t *testing.T) { // ACT-AC45
	t.Parallel()
	h, box, _ := goesOut(t, 100)
	h.letterIsOver()
	who := []string{"n1@example.org", "n2@example.org", "n3@example.org"}
	h.spring(who...)
	has := h.emailsLeft(1)
	ada := h.as(h.ada, h.acme)
	sent := must(t, sendsLetter(t, ada, ada.at("/waitlists/w1/broadcast"), url.Values{"subject": {"zz-doors"}, "body": {"They are open."}}), http.StatusFound)
	status := func(want string) {
		t.Helper()
		if err := support.Until("the sending to be "+want, func() (is bool, got string, err error) {
			h.in(h.acme, func(s *store.Store) {
				err = s.DB().QueryRow("SELECT b.status || ' ' || count(d.id) || ' ' || coalesce(sum(d.status = 'sent'), 0) FROM broadcasts b LEFT JOIN deliveries d ON d.broadcast_id = b.id WHERE b.subject = 'zz-doors' GROUP BY b.id").Scan(&got)
			})
			return got == want, got, err
		}); err != nil {
			t.Error(err)
		}
	}
	status("sending 3 1")
	var rest []string
	for _, one := range who {
		if len(lettersTo(box, one)) == 0 {
			rest = append(rest, one)
		}
	}
	if len(rest) != 2 {
		t.Fatalf("ACT-AC45 %v have no email yet, want two of three", rest)
	}
	h.leaves("ACT-AC45", rest[0])
	h.allows(plan.Change{Emails: number(has + 10)})
	h.behind.LookAtChanges(context.Background())
	h.behind.SendMail(context.Background())
	if is, hers := wayOut(t, "ACT-R20 a sending of the service", mailTo(t, box, rest[1], 1)), h.leaveLink(rest[1]); is != hers {
		t.Errorf("ACT-R20 the email of %s leads to %q, want %q", rest[1], is, hers)
	}
	status("done 2 2")
	h.settled()
	if n := len(lettersTo(box, rest[0])); n != 0 {
		t.Errorf("ACT-AC45 %s, who left, has %d emails", rest[0], n)
	}
	h.emailsUsed("ACT-AC45", has+1)
	if got := readSent(t, must(t, ada.get(sent.to), http.StatusOK)); got["all"] != "2" || got["sent"] != "2" {
		t.Errorf("ACT-AC45 the page of the sending says %v, want 2 of 2", got)
	}
}

// TestWhoLeftStaysOutWhenAnOrganizationIsPutBack, and the links in their emails still work, also one
// that was made after the copy.
func TestWhoLeftStaysOutWhenAnOrganizationIsPutBack(t *testing.T) { // ACT-R21, E54, ORG-AC31
	t.Parallel()
	h := theService(t, nil)
	h.addsWaitlist(h.acme, store.Waitlist{ID: "w1", Name: "Spring"})
	h.spring("left@example.org", "stays@example.org", "later@example.org")
	stays := h.leaveLink("stays@example.org")
	p, backups := h.beside()
	given := h.copies(p, backups)
	left, later := h.leaves("ACT-R21", "left@example.org"), h.leaveLink("later@example.org")
	p.command(t, "org", "restore", h.acme, given)
	h.behind.LookAtChanges(context.Background())

	h.isOut("ACT-R21 once it is put back", "left@example.org", true)
	must(t, newVisitor(t, h).get(left), http.StatusOK).saysAll(t, "ACT-R21 once it is put back", hasLeft)
	for who, link := range map[string]string{"stays@example.org": stays, "later@example.org": later} {
		h.isOut("ACT-R21 once it is put back", who, false)
		leavesByMail(t, "ACT-R21 the link of "+who, h, link)
		h.isOut("ACT-R21 by a link from before", who, true)
	}
}

// TestTheServiceLogsNoKeyOfALink: of an email that is refused, a page that can't be made, a leave
// that can't be stored, and nobody's address either.
func TestTheServiceLogsNoKeyOfALink(t *testing.T) { // ACT-R20, ORG-AC34
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	said := ownprocess.LogOf(t)
	h, _ := withMail(t, quotesTheLink())
	h.addsWaitlist(h.acme, store.Waitlist{ID: "w1", Name: "Spring", ConfirmSubject: "You are in", ConfirmBody: "Thank you."})
	h.allows(plan.Change{Messages: number(100), Emails: number(100)})
	const who = "hannah@example.org"
	said.Reset()
	thanked(t, "a sign-up", writes(t, h, 1, "/w/w1", chrome, "email="+who))
	h.settled()
	link := h.leaveLink(who)
	keptOut(t, "a confirmation that is refused", said.String(), "550", link)
	if strings.Contains(said.String(), who) {
		t.Errorf("ORG-AC34 the log has the address:\n%.2000s", said.String())
	}
	h.in(h.acme, func(s *store.Store) {
		q := watchQueries(t, s)
		said.Reset()
		q.eachRefused(newVisitor(t, h), func() answer { return programSends(t, h, link, urlencoded, oneClick, nil) }, func(where string, a answer) {
			if a.status != http.StatusServiceUnavailable && a.status != http.StatusOK {
				t.Errorf("ACT-AC44 %s: it is answered %d, want 503", where, a.status)
			}
		})
	})
	keptOut(t, "data that can't be read or written", said.String(), dbfail.Word, link)
	h.isOut("ACT-AC44 once it can be stored", who, true)
}
