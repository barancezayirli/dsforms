package main

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/store"
)

// Writing to the people of a waitlist, and how it went (T13).

const writeTo = "/admin/waitlists/w1/broadcast"

// theLetter is what a person wrote to a waitlist, with characters that a page could
// trip over.
func theLetter() url.Values {
	return url.Values{"subject": {`We "open" <b>Monday</b> & later`}, "body": {"Hi {{name}},\n\n</textarea><i>you</i> are {{position}}."}}
}

// sendsLetter writes a letter on the page to write, as it was given, and sends it. Where the page asks for a
// postal address (LCH-AC16) and the letter says nothing of one, it is given one.
func sendsLetter(t *testing.T, v *visitor, page answer, letter url.Values) answer {
	t.Helper()
	form := filled(t, must(t, page, 200), page.path)
	if asksForPostal(page) && !letter.Has("postal") {
		form.Set("postal", aPostalAddress)
	}
	return v.post(page.path, merged(form, letter))
}

func TestAMessageGoesToAsManyAsThePageAndTheQuestionSay(t *testing.T) { // GRD-AC27, waitlist.write
	t.Parallel()
	for people, who := range map[int]string{54: "54 people", 1: "1 person"} {
		r, s, _, _ := mailRouter(t)
		aWaitlist(t, s, "w1", "Workshop places", people)
		aWaitlist(t, s, "w2", "Other", 3)
		v := admin(t, r)
		page := must(t, v.get(writeTo), 200)
		if !slices.Contains(buttonsOf(mainOf(page)), "Send to "+who) || strings.Contains(page.words, "unavailable") || strings.Contains(page.words, "unknown") {
			t.Errorf("GRD-AC27 with %d people the page has the buttons %q, want one that sends to %s, and no word that it isn't known", people, buttonsOf(mainOf(page)), who)
		}
		title, text := questionBefore(page, writeTo)
		if title != "Send to "+who+"?" || !regexp.MustCompile(`can't take it back|cannot be recalled|can(?:'t|not) be undone`).MatchString(text) {
			t.Errorf("GRD-AC27 before it is sent it is asked %q, %q; want \"Send to %s?\" and that it can't be taken back", title, text, who)
		}
		focusOn(t, "GRD-AC27 the page to write", page, "subject")

		a := must(t, sendsLetter(t, v, page, theLetter()), 302)
		var got int
		var other bool
		if err := s.DB().QueryRow("SELECT count(DISTINCT d.email), count(d.id) <> count(DISTINCT d.email) OR max(b.waitlist_id) <> 'w1' FROM deliveries d JOIN broadcasts b ON b.id = d.broadcast_id").Scan(&got, &other); err != nil {
			t.Fatal(err)
		}
		if got != people || other {
			t.Errorf("GRD-AC27 the page said %d people, and it goes to %d (to someone twice, or another waitlist: %v)", people, got, other)
		}
		sent := must(t, v.get(a.to), 200)
		if !strings.Contains(sent.words, theLetter().Get("subject")) || !strings.Contains(sent.body, exactly(theLetter().Get("body"))) {
			t.Errorf("GRD-AC27 %s does not show what was written, as typed: %q", a.to, mainOf(sent).words)
		}
	}
}

func TestAMessageThatCantBeSentKeepsWhatWasTyped(t *testing.T) { // GRD-AC27, waitlist.write, errors
	t.Parallel()
	const noSubject, noText, nobody = "Type a subject.", "Type a text.", "This waitlist has no signups to send to."
	for _, tt := range []struct {
		people        int
		subject, text string
		wrong         map[string]string
	}{
		{3, "", "x", map[string]string{"subject": noSubject}},
		{3, " \u00a0\t", "x", map[string]string{"subject": noSubject}},
		{3, "News", "", map[string]string{"body": noText}},
		{3, "News", "\r\n \u3000", map[string]string{"body": noText}},
		{3, "", "", map[string]string{"subject": noSubject, "body": noText}},
		{0, "", "", map[string]string{"subject": noSubject, "body": noText}},
		{0, theLetter().Get("subject"), theLetter().Get("body"), nil},
	} {
		r, s := testRouter(t)
		aWaitlist(t, s, "w1", "Launch", tt.people)
		sent := url.Values{"subject": {tt.subject}, "body": {tt.text}}
		v := admin(t, r)
		a := sendsLetter(t, v, v.get(writeTo), sent)
		where := fmt.Sprintf("GRD-AC27 %q to %d people", sent, tt.people)
		if a.to != "" || a.status != 200 {
			t.Errorf("%s: it answers %d, to %q", where, a.status, a.to)
			continue
		}
		saysWhy(t, where, a, tt.wrong)
		if tt.wrong["subject"] != "" {
			focusOn(t, where, a, "subject")
		} else if tt.wrong["body"] != "" {
			focusOn(t, where, a, "body")
		} else if !strings.Contains(a.words, nobody) {
			t.Errorf("%s: it does not say %q: %q", where, nobody, mainOf(a).words)
		}
		fields := filled(t, a, writeTo)
		for name := range sent {
			if strings.TrimSpace(sent.Get(name)) != "" && fields.Get(name) != sent.Get(name) {
				t.Errorf("%s: %s is %q now", where, name, fields.Get(name))
			}
		}
		var emails int
		if err := s.DB().QueryRow("SELECT (SELECT count(*) FROM broadcasts) + (SELECT count(*) FROM deliveries)").Scan(&emails); err != nil || emails != 0 {
			t.Errorf("%s: something was made to be sent (%v)", where, err)
		}
	}
}

// sentTo makes an email to the waitlist w1 of which some went, some failed and
// some wait. Those that it waits to go to are on the list, or nobody would send it to them.
func sentTo(t *testing.T, s *store.Store, id, subject string, sent, failed, waiting int) {
	t.Helper()
	// Made for a waitlist of its own, where the last who joined is the first it goes
	// to; then it is one of w1, which gets nobody but those who still wait for it.
	own := "of-" + id
	aWaitlist(t, s, own, own, sent+failed+waiting)
	if _, err := s.DB().Exec("UPDATE waitlist_entries SET email = ? || '-' || (? - rowid + (SELECT min(rowid) FROM waitlist_entries WHERE waitlist_id = ?)) || '@example.com' WHERE waitlist_id = ?",
		id, sent+failed+waiting-1, own, own); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BroadcastToWaitlist(store.Broadcast{ID: id, WaitlistID: own, Subject: subject, Body: "We open soon."}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB().Exec("UPDATE broadcasts SET waitlist_id = 'w1' WHERE id = ?", id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB().Exec("UPDATE waitlist_entries SET waitlist_id = 'w1' WHERE waitlist_id = ? AND CAST(substr(email, length(?) + 2) AS INTEGER) >= ?", own, id, sent+failed); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteWaitlist(own); err != nil {
		t.Fatal(err)
	}
	for _, q := range []struct {
		status, why string
		from, to    int
	}{{"sent", "", 0, sent}, {"failed", "send mail: RCPT: 550 no such mailbox", sent, sent + failed}} {
		if _, err := s.DB().Exec("UPDATE deliveries SET status = ?, error = ?, attempts = 3 WHERE broadcast_id = ? AND CAST(substr(email, length(?) + 2) AS INTEGER) >= ? AND CAST(substr(email, length(?) + 2) AS INTEGER) < ?",
			q.status, q.why, id, id, q.from, id, q.to); err != nil {
			t.Fatal(err)
		}
	}
	if waiting == 0 {
		if err := s.MarkBroadcastDone(id); err != nil {
			t.Fatal(err)
		}
	}
}

// sentNumbers are the figures of an email's page, each under its word.
var sentNumbers = regexp.MustCompile(`\bSent (\S+) of (\S+) Waiting (\S+) .*?Failed (\S+)`)

func readSent(t *testing.T, a answer) numbers {
	t.Helper()
	m := sentNumbers.FindStringSubmatch(mainOf(a).words)
	if m == nil {
		t.Errorf("GRD-AC27 %s has no Sent, Waiting and Failed, each with its figure under it: %.300q", a.path, mainOf(a).words)
		return numbers{}
	}
	return numbers{"sent": m[1], "all": m[2], "waiting": m[3], "failed": m[4]}
}

func TestHowAMessageWentIsShown(t *testing.T) { // GRD-AC27, waitlist.sent: sending, sent, some failed
	t.Parallel()
	r, s := testRouter(t)
	aWaitlist(t, s, "w1", "Launch", 3)
	sentTo(t, s, "going", "Going out", 32, 0, 19)
	sentTo(t, s, "both", "Going, and some failed", 5, 1, 4)
	sentTo(t, s, "done", "All gone", 51, 0, 0)
	sentTo(t, s, "some", "We picked a date", 38, 2, 0)
	if _, err := s.DB().Exec(`UPDATE deliveries SET error = ? WHERE email = 'some-39@example.com'`, `send mail: RCPT: 452 <b>The mailbox</b> is "full"`); err != nil {
		t.Fatal(err)
	}
	v := admin(t, r)
	const leave = "You can leave this page. It goes on, also after a restart."
	for id, want := range map[string]struct {
		numbers numbers
		tag     string
		going   bool
		failed  []string
	}{
		"going": {numbers{"sent": "32", "all": "51", "waiting": "19", "failed": "0"}, "sending", true, nil},
		"both":  {numbers{"sent": "5", "all": "10", "waiting": "4", "failed": "1"}, "sending", true, []string{"both-5@example.com The mail server said: 550 no such mailbox"}},
		"done":  {numbers{"sent": "51", "all": "51", "waiting": "0", "failed": "0"}, "sent", false, nil},
		"some":  {numbers{"sent": "38", "all": "40", "waiting": "0", "failed": "2"}, "2 failed", false, []string{"some-38@example.com The mail server said: 550 no such mailbox", `some-39@example.com The mail server said: 452 <b>The mailbox</b> is "full"`}},
	} {
		a := must(t, v.get("/admin/waitlists/w1/broadcasts/"+id), 200)
		where := "GRD-AC27 " + a.path
		got := readSent(t, a)
		for name, is := range want.numbers {
			if got[name] != is {
				t.Errorf("%s: %s is %q, want %q", where, name, got[name], is)
			}
		}
		if !regexp.MustCompile(`class="tag[^>]*>(?:\s*<svg.*?</svg>)?\s*` + want.tag + `\s*<`).MatchString(a.body) {
			t.Errorf("%s: no tag says %q", where, want.tag)
		}
		if strings.Contains(a.words, leave) != want.going {
			t.Errorf("%s: it says that it goes on by itself: %v, want %v", where, !want.going, want.going)
		}
		if strings.Contains(a.words, "Not sent, or not sure") != (want.failed != nil) || strings.Count(a.words, "Not sent") != strings.Count(a.words, "Not sent, or not sure") {
			t.Errorf("%s: a list of whom it did not reach is there: %v", where, want.failed == nil)
		}
		for _, one := range want.failed {
			if !strings.Contains(a.words, one) {
				t.Errorf("%s: it does not say %q: %q", where, one, mainOf(a).words)
			}
		}
		if n := strings.Count(a.words, id+"-"); n != len(want.failed) {
			t.Errorf("%s: %d people are named, want the %d whom it did not reach", where, n, len(want.failed))
		}
		if !slices.Contains(hrefs(a, "Back"), "/admin/waitlists/w1/broadcast") {
			t.Errorf("%s: no way back", where)
		}
	}

	// What was sent before, on the page to write.
	page := must(t, v.get("/admin/waitlists/w1/broadcast"), 200)
	for id, says := range map[string]string{"going": "32 of 51 sent", "done": "51 of 51 sent", "some": "38 of 40 sent"} {
		if !strings.Contains(page.words, says) || !strings.Contains(page.body, `href="/admin/waitlists/w1/broadcasts/`+id+`"`) {
			t.Errorf("GRD-AC27 the page to write does not say %q with the way to it: %q", says, mainOf(page).words)
		}
	}
}

// cantBeRead is a page that says that a part of it could not be read.
var cantBeRead = regexp.MustCompile(`(?i)can(?:'t|not) be (?:read|loaded)|could not be (?:read|loaded)`)

func TestWhatWasSentIsNeverFalseWhicheverQueryFails(t *testing.T) { // GRD-AC27, GRD-D22, design E9
	t.Parallel()
	r, s := testRouter(t)
	fillAmounts(t, s)
	aWaitlist(t, s, "w1", "Workshop places", 54)
	sentTo(t, s, "some", "We picked a date", 38, 2, 0)
	v := admin(t, r)
	q := watchQueries(t, s)
	truth := numbers{"sent": "38", "all": "40", "waiting": "0", "failed": "2", "menu Waitlists": "59"}
	unlisted := 0
	q.eachRefused(v, func() answer { return v.get("/admin/waitlists/w1/broadcasts/some") }, func(where string, a answer) {
		if a.status != 200 {
			inTheLook(t, "GRD-AC27 "+where, a, 500, "Something went wrong")
			return
		}
		neverFalse(t, where, a, readSent(t, a), truth)
		if named := strings.Count(a.words, "550 no such mailbox"); named != 2 {
			unlisted++
			if named != 0 || !cantBeRead.MatchString(strings.ReplaceAll(a.words, notAll, "")) {
				t.Errorf("GRD-AC27 %s: %d of the 2 whom it did not reach are named, and it does not say that they can't be read", where, named)
			}
		}
	})
	if unlisted == 0 {
		t.Error("GRD-AC27 whom it did not reach was always listed, whichever query failed: the figures can still be shown")
	}

	unknown, fields := 0, filled(t, must(t, v.get(writeTo), 200), writeTo)
	for name, ask := range map[string]func() answer{
		"opened": func() answer { return v.get("/admin/waitlists/w1/broadcast") },
		// With a mistake, so that nothing is sent when no query fails.
		"after a mistake": func() answer { return v.post(writeTo, merged(fields, url.Values{"body": {"Typed text"}})) },
	} {
		q.eachRefused(v, ask, func(where string, a answer) {
			where = "GRD-AC27 " + name + ", " + where
			if a.status != 200 {
				inTheLook(t, where, a, 500, "Something went wrong")
				return
			}
			neverFalse(t, where, a, nil, truth)
			if strings.Contains(a.words, "Nothing sent yet") || strings.Contains(a.words, "no signups to send to") {
				t.Errorf("%s: it says that there is nothing, which is not known", where)
			}
			title, text := questionBefore(a, "/admin/waitlists/w1/broadcast")
			button := slices.IndexFunc(buttonsOf(mainOf(a)), func(b string) bool { return b == "Send to everyone" || b == "Send to 54 people" })
			switch {
			case button < 0 || title != buttonsOf(mainOf(a))[button]+"?":
				t.Errorf("%s: the buttons are %q, and it is asked %q", where, buttonsOf(mainOf(a)), title)
			case title == "Send to everyone?":
				unknown++
				if !strings.Contains(a.words, "unknown") || regexp.MustCompile(`\b0\b`).MatchString(text) {
					t.Errorf("%s: it does not say that the number is unknown: %q, and it is asked %q", where, mainOf(a).words, text)
				}
			}
		})
	}
	if unknown < 2 {
		t.Error("GRD-AC27 the number of people was hardly ever unknown, whichever query failed: a message can still be written")
	}
	if n, err := s.ListBroadcasts("w1"); err != nil || len(n) != 1 {
		t.Errorf("GRD-AC27 %d messages were sent, want the one from before (%v)", len(n), err)
	}
}

func TestAMessageSentByTheWorkerSaysWhoItDidNotReach(t *testing.T) { // GRD-AC27: the reason comes from the real worker
	t.Parallel()
	r, s, _, worker := mailRouter(t, &postbox.Box{Answer: func(m postbox.Mail) string {
		if slices.Contains(m.To, "p2@example.com") {
			return "550 no such mailbox"
		}
		return ""
	}})
	aWaitlist(t, s, "w1", "Launch", 2)
	v := admin(t, r)
	a := must(t, sendsLetter(t, v, v.get(writeTo), url.Values{"subject": {"News"}, "body": {"We open soon."}}), 302)
	for range 3 {
		if _, err := worker.RunOnce(); err != nil {
			t.Fatal(err)
		}
	}
	page := must(t, v.get(a.to), 200)
	if got := readSent(t, page); got["sent"] != "1" || got["failed"] != "1" || got["waiting"] != "0" || !regexp.MustCompile(`p2@example\.com The mail server said: 550 no such mailbox`).MatchString(page.words) {
		t.Errorf("GRD-AC27 the page says %v and %q", got, mainOf(page).words)
	}
}

func TestWithoutAMailServerItIsSaidBeforeAnythingIsWritten(t *testing.T) { // GRD-AC27, decided for T13 on 2026-12-22
	t.Parallel()
	// The words of the picture form.freebie.nomail, for this page.
	notSetUp := regexp.MustCompile(`Email is not set up on this server\b.*\bSMTP_HOST\b`)
	without, s := testRouter(t)
	with, sWith, _, _ := mailRouter(t)
	for _, server := range []struct {
		r    http.Handler
		s    *store.Store
		says bool
	}{{without, s, true}, {with, sWith, false}} {
		aWaitlist(t, server.s, "w1", "Launch", 3)
		aWaitlist(t, server.s, "w0", "Later", 0)
		v := admin(t, server.r)
		for what, a := range map[string]answer{
			"opened": v.get(writeTo), "with nobody on it": v.get("/admin/waitlists/w0/broadcast"), "after a mistake": v.post(writeTo, url.Values{"subject": {"News"}}),
		} {
			if words := mainOf(must(t, a, 200)).words; notSetUp.MatchString(words) != server.says || strings.Contains(words, "Email is not set up") != server.says {
				t.Errorf("GRD-AC27 the page to write, %s: it says that email is not set up: %v, want %v: %q", what, !server.says, server.says, words)
			}
		}
	}
}

// moreFailed is the line after a list that is not whole.
var moreFailed = regexp.MustCompile(`\band (\S+) more\b`)

// notReached are the people of an email that its page lists as not reached.
func notReached(a answer, id string) []string {
	return regexp.MustCompile(regexp.QuoteMeta(id)+`-\d+@example\.com`).FindAllString(a.words, -1)
}

func TestOfManyPeopleNotReachedTheFirstHundredAreListed(t *testing.T) { // GRD-AC27, decided for T13 on 2026-12-22
	t.Parallel()
	if !ownprocess.Is(t) {
		return
	}
	r, s := testRouter(t)
	aWaitlist(t, s, "w1", "Launch", 3)
	sentTo(t, s, "before", "Another email", 0, 7, 0)
	more := map[int]string{100: "", 101: "1", 1500: "1400"}
	for failed := range more {
		sentTo(t, s, fmt.Sprintf("of%d", failed), "News", 2, failed, 0)
	}
	v, first := admin(t, r), map[int][]string{}
	for _, again := range []bool{false, true} {
		if again { // SQLite reads the rows in another way now, which only a whole order hides
			if _, err := s.DB().Exec("CREATE INDEX another_way ON deliveries (broadcast_id, status, id)"); err != nil {
				t.Fatal(err)
			}
		}
		for failed, more := range more {
			id, where := fmt.Sprintf("of%d", failed), fmt.Sprintf("GRD-AC27 with %d people not reached", failed)
			a := must(t, v.get("/admin/waitlists/w1/broadcasts/"+id), 200)
			listed := notReached(a, id)
			if once := slices.Compact(slices.Sorted(slices.Values(listed))); len(listed) != 100 || len(once) != 100 || slices.Contains(listed, id+"-0@example.com") || slices.Contains(listed, id+"-1@example.com") {
				t.Errorf("%s: %d are listed, %d of them once, want 100 of those not reached", where, len(listed), len(once))
			}
			if !again {
				first[failed] = listed
			} else if !slices.Equal(listed, first[failed]) {
				t.Errorf("%s: they have another order, or are others, when the page is opened again", where)
			}
			says := []string{}
			for _, m := range moreFailed.FindAllStringSubmatch(a.words, -1) {
				says = append(says, strings.ReplaceAll(m[1], ",", ""))
			}
			if want := strings.Fields(more); !slices.Equal(says, want) {
				t.Errorf("%s: it says that there are %q more, want %q", where, says, want)
			}
			if got := strings.ReplaceAll(readSent(t, a)["failed"], ",", ""); got != fmt.Sprint(failed) {
				t.Errorf("%s: the figure is %q", where, got)
			}
		}
	}
}

func TestHowManyMoreWereNotReachedIsNeverFalse(t *testing.T) { // GRD-AC27, GRD-D22
	t.Parallel()
	r, s := testRouter(t)
	aWaitlist(t, s, "w1", "Launch", 3)
	sentTo(t, s, "of103", "News", 2, 103, 0)
	v := admin(t, r)
	said := 0
	watchQueries(t, s).eachRefused(v, func() answer { return v.get("/admin/waitlists/w1/broadcasts/of103") }, func(where string, a answer) {
		if m := moreFailed.FindStringSubmatch(a.words); m != nil {
			said++
			if n := len(notReached(a, "of103")); m[1] != "3" || n != 100 {
				t.Errorf("GRD-D22 %s: %d are listed, and it says that there are %s more", where, n, m[1])
			}
		}
	})
	if said == 0 {
		t.Error("GRD-AC27 it never says how many more there are, whichever query failed: the menu alone can fail")
	}
}

func TestLongReasonsLeaveThePageUnderOneMegabyte(t *testing.T) { // GRD-AC27: a mail server says what it likes, up to a megabyte
	t.Parallel()
	r, s := testRouter(t)
	aWaitlist(t, s, "w1", "Launch", 3)
	sentTo(t, s, "long", "News", 0, 150, 0)
	// Half of them are of what grows most in HTML. In the others two letters of
	// three have two bytes, and the addresses differ in length: a cut that counts
	// bytes hits the middle of one.
	if _, err := s.DB().Exec(`UPDATE deliveries SET error = 'send mail: RCPT: 550 <mailbox> of ' || email || ' is full ' || CASE rowid % 2 WHEN 0 THEN ? ELSE ? END`,
		strings.Repeat(`"`, 20000), strings.Repeat(`éé"`, 4000)); err != nil {
		t.Fatal(err)
	}
	a := must(t, admin(t, r).get("/admin/waitlists/w1/broadcasts/long"), 200)
	if len(a.body) >= 1<<20 {
		t.Errorf("GRD-AC27 the page has %d bytes, want less than 1 MB", len(a.body))
	}
	if !utf8.ValidString(a.body) || strings.Contains(a.body, "\uFFFD") {
		t.Error("GRD-AC27 a reason is cut in the middle of a letter")
	}
	if n := len(regexp.MustCompile(`The mail server said: 550 <mailbox> of long-\d+@example\.com is full`).FindAllString(a.words, -1)); n != 100 {
		t.Errorf("GRD-AC27 the page has the beginning of %d reasons, want 100", n)
	}
}

func TestTheNumberOfPeopleHasNotChangedWhenItIsSent(t *testing.T) { // GRD-AC27, decided for T13: nobody gets it whom the question did not count
	t.Parallel()
	const nobody = "This waitlist has no signups to send to."
	for what, change := range map[string]struct{ query, now string }{
		"one joined":       {"INSERT INTO waitlist_entries (id, waitlist_id, email, data, ip) VALUES ('new', 'w1', 'late@example.com', '{}', '')", "4 people"},
		"one was removed":  {"DELETE FROM waitlist_entries WHERE id = 'w1-2'", "2 people"},
		"one is left":      {"DELETE FROM waitlist_entries WHERE id <> 'w1-2' AND waitlist_id = 'w1'", "1 person"},
		"all were removed": {"DELETE FROM waitlist_entries WHERE waitlist_id = 'w1'", ""},
	} {
		r, s, _, _ := mailRouter(t)
		aWaitlist(t, s, "w1", "Launch", 3)
		v := admin(t, r)
		page := must(t, v.get(writeTo), 200)
		if _, err := s.DB().Exec(change.query); err != nil {
			t.Fatal(err)
		}
		a := sendsLetter(t, v, page, theLetter())
		if n := len(broadcastsOf(t, s)); a.status != 200 || a.to != "" || n != 0 {
			t.Errorf("GRD-AC27 %s since the page was opened: it answers %d, to %q, and %d emails go out; want none, and the page again", what, a.status, a.to, n)
			continue
		}
		for name, value := range theLetter() {
			if got := filled(t, a, writeTo).Get(name); got != value[0] {
				t.Errorf("GRD-AC27 %s: %s is %q now, want what was typed", what, name, got)
			}
		}
		if change.now == "" {
			if !strings.Contains(notices(a), nobody) {
				t.Errorf("GRD-AC27 %s: the page says %q, want %q", what, notices(a), nobody)
			}
			continue
		}
		if !strings.Contains(notices(a), change.now) || !slices.Contains(buttonsOf(mainOf(a)), "Send to "+change.now) {
			t.Errorf("GRD-AC27 %s: the page says %q, with the buttons %q; want that it would go to %s now", what, notices(a), buttonsOf(mainOf(a)), change.now)
		}
		// Sent again, with what the page says now.
		must(t, sendsLetter(t, v, a, nil), 302)
		if all := broadcastsOf(t, s); len(all) != 1 || !strings.HasPrefix(change.now, fmt.Sprint(all[0].Total)+" ") {
			t.Errorf("GRD-AC27 %s: sent again, it went out as %+v, want to %s", what, all, change.now)
		}
	}
}

// broadcastsOf are the emails to the waitlist w1.
func broadcastsOf(t *testing.T, s *store.Store) []store.BroadcastSummary {
	t.Helper()
	all, err := s.ListBroadcasts("w1")
	if err != nil {
		t.Fatal(err)
	}
	return all
}

func TestANumberOfPeopleThatNoPageShowedSendsNothing(t *testing.T) { // GRD-AC27: hostile input, and a page from before
	t.Parallel()
	r, s, _, _ := mailRouter(t)
	aWaitlist(t, s, "w1", "Launch", 3)
	v := admin(t, r)
	page := must(t, v.get(writeTo), 200)
	given := filled(t, page, writeTo)
	hidden := []string{}
	for _, el := range page.elements {
		if el.name == "input" && el.attr("type") == "hidden" && given.Has(el.attr("name")) {
			hidden = append(hidden, el.attr("name"))
		}
	}
	if len(hidden) == 0 {
		t.Fatal("GRD-AC27 the form does not carry the number of people that the page shows")
	}
	for _, number := range []string{"", "0", "-3", "2", "4", "99999999999999999999999", "three", "<b>3</b>", "gone"} {
		form := merged(given, theLetter())
		for _, name := range hidden {
			if form.Set(name, number); number == "gone" {
				form.Del(name)
			}
		}
		a := v.post(writeTo, form)
		if n := len(broadcastsOf(t, s)); a.status != 200 || n != 0 {
			t.Fatalf("GRD-AC27 with the number %q it answers %d, and %d emails go out, want none", number, a.status, n)
		}
	}
	must(t, v.post(writeTo, merged(given, theLetter())), 302)
}

func TestWhoeverJoinsWhileAMessageIsSentIsNotCountedIn(t *testing.T) { // GRD-AC27: at the same time
	t.Parallel()
	r, s := testRouter(t)
	aWaitlist(t, s, "w1", "Launch", 3)
	v := admin(t, r)
	other := anotherWindow(t, s) // open before the watching begins
	page := must(t, v.get(writeTo), 200)
	went, stopped := 0, 0
	watchQueries(t, s).eachTime(t, func(int) answer { return sendsLetter(t, v, page, theLetter()) }, func(n int) {
		// Refused while the message is written down, which is right too.
		other.ExecContext(t.Context(), "INSERT INTO waitlist_entries (id, waitlist_id, email, data, ip) VALUES (?, 'w1', ?, '{}', '')", fmt.Sprintf("late-%d", n), fmt.Sprintf("late%d@example.com", n)) //nolint:errcheck
	}, func(where string, _ int, a answer) {
		shown := regexp.MustCompile(`Send to (\d+) people`).FindStringSubmatch(page.words)
		if shown == nil {
			t.Fatalf("GRD-AC27 the page to write has the buttons %q", buttonsOf(mainOf(page)))
		}
		if a.to == "" {
			stopped++
		} else {
			went++
			var to string
			if err := s.DB().QueryRow("SELECT count(*) FROM deliveries WHERE broadcast_id = ?", a.to[strings.LastIndex(a.to, "/")+1:]).Scan(&to); err != nil || to != shown[1] {
				t.Errorf("GRD-AC27 %s: the page said %s people, and it goes to %s (%v)", where, shown[1], to, err)
			}
		}
		page = must(t, v.get(writeTo), 200)
	})
	if stopped == 0 {
		t.Errorf("it was sent all %d times: nobody joined before it was", went)
	}
	// With no other window it goes to those whom the page counted.
	must(t, sendsLetter(t, v, page, theLetter()), 302)
}

func TestAnEmailGoesToWhoIsOnTheWaitlistWhenItIsMade(t *testing.T) { // GRD-AC27, decided for T13: N8
	t.Parallel()
	r, s := testRouter(t)
	aWaitlist(t, s, "w1", "Launch", 3)
	v := admin(t, r)
	other := anotherWindow(t, s) // open before the watching begins
	type swap struct {
		done  bool // the other window was not told to wait
		first bool // and nothing had been written down yet
	}
	page := must(t, v.get(writeTo), 200)
	went, swapped, swaps := 0, 0, map[int]swap{}
	watchQueries(t, s).eachTime(t, func(int) answer { return sendsLetter(t, v, page, theLetter()) }, func(n int) {
		// One goes and another comes, so the number is the same as before.
		var was int
		if err := other.QueryRowContext(t.Context(), "SELECT count(*) FROM broadcasts").Scan(&was); err != nil {
			t.Error(err)
		}
		_, err := other.ExecContext(t.Context(), "UPDATE waitlist_entries SET email = ? WHERE id = 'w1-2'", fmt.Sprintf("new%d@example.com", n))
		swaps[n] = swap{err == nil, was == went}
	}, func(where string, n int, a answer) {
		var to, on string
		if a.to != "" {
			went++
			if err := s.DB().QueryRow("SELECT group_concat(email, ' ') FROM (SELECT email FROM deliveries WHERE broadcast_id = ? ORDER BY email)", a.to[strings.LastIndex(a.to, "/")+1:]).Scan(&to); err != nil {
				t.Fatal(err)
			}
			if err := s.DB().QueryRow("SELECT group_concat(email, ' ') FROM (SELECT email FROM waitlist_entries WHERE waitlist_id = 'w1' ORDER BY email)").Scan(&on); err != nil {
				t.Fatal(err)
			}
			if swaps[n].done && swaps[n].first {
				swapped++
				if to != on {
					t.Errorf("GRD-AC27 %s: on the waitlist are %s, and it goes to %s", where, on, to)
				}
			}
		}
		page = must(t, v.get(writeTo), 200)
	})
	if swapped == 0 {
		t.Errorf("of %d times it was sent nobody came before it: this test does not reach what it is about", went)
	}
}

func TestToAnUnknownNumberOfPeopleItIsSentToAll(t *testing.T) { // GRD-D22, GRD-AC27: "Send to everyone" was asked and answered
	t.Parallel()
	r, s := testRouter(t)
	aWaitlist(t, s, "w1", "Launch", 7)
	v := admin(t, r)
	var page answer
	watchQueries(t, s).eachRefused(v, func() answer { return v.get(writeTo) }, func(_ string, a answer) {
		if a.status == 200 && slices.Contains(buttonsOf(mainOf(a)), "Send to everyone") {
			page = a
		}
	})
	if page.body == "" {
		t.Fatal("GRD-D22 no page says \"Send to everyone\", whichever query failed")
	}
	must(t, sendsLetter(t, v, page, theLetter()), 302)
	if all := broadcastsOf(t, s); len(all) != 1 || all[0].Total != 7 {
		t.Errorf("GRD-AC27 it went out as %+v, want to all 7", all)
	}
}

func TestItIsOnlyAskedWhatWillHappen(t *testing.T) { // GRD-AC27, decided for T13: C2 and L4
	t.Parallel()
	const nobodyGetsIt = `(?i)\bnobody (?:will )?gets? it\b`
	notSetUp := regexp.MustCompile(`(?i)email is(?: not|n't) set up on this server`)
	without, s := testRouter(t)
	with, sWith, _, _ := mailRouter(t)
	for _, server := range []struct {
		r     http.Handler
		s     *store.Store
		mails bool
	}{{without, s, false}, {with, sWith, true}} {
		aWaitlist(t, server.s, "w1", "Launch", 3)
		aWaitlist(t, server.s, "w0", "Later", 0)
		v := admin(t, server.r)
		for what, a := range map[string]answer{"opened": v.get("/admin/waitlists/w0/broadcast"), "after a try": sendsLetter(t, v, v.get("/admin/waitlists/w0/broadcast"), theLetter())} {
			if says := questionsIn(mainOf(must(t, a, 200))); len(says) != 0 {
				t.Errorf("GRD-AC27 with nobody on the waitlist, %s, it is asked %q", what, says)
			}
		}
		for what, a := range map[string]answer{"opened": v.get(writeTo), "after a mistake": v.post(writeTo, url.Values{"subject": {"News"}})} {
			says := questionsIn(mainOf(must(t, a, 200)))
			if len(says) == 0 {
				t.Errorf("GRD-AC27 mail server: %v, %s: nothing is asked before it is sent to 3 people", server.mails, what)
			}
			for _, one := range says { // also the one that names the subject
				goes := strings.Contains(one, "goes out now") || strings.Contains(one, "can't take it back")
				if none := notSetUp.MatchString(one) && regexp.MustCompile(nobodyGetsIt).MatchString(one); goes != server.mails || none == server.mails {
					t.Errorf("GRD-AC27 mail server: %v, %s: it is asked %q", server.mails, what, one)
				}
			}
		}
	}
}

// questionsIn are all sentences that a page may ask, but not their titles: also
// those that the script fills in.
func questionsIn(a answer) (says []string) {
	for _, el := range a.elements {
		for _, one := range el.attrs {
			if strings.HasPrefix(one.name, "data-confirm") && one.name != "data-confirm-title" && one.name != "data-confirm-names" {
				says = append(says, one.value)
			}
		}
	}
	return says
}
