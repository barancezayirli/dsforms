package handler

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/store"
)

// The page of an email says of each person whom it did not reach why, in words
// that an owner can act on, and never that it was not sent when it may have been.
func TestAnOwnerReadsWhyAnEmailDidNotArrive(t *testing.T) { // T15-AC2
	t.Parallel()
	in, _ := newFilled(t)
	long := strings.Repeat("é", 200)
	for _, tt := range []struct {
		name, kept string
		tries      int
		want       string
	}{
		{"the server's own words", "send mail: RCPT: 550 no such mailbox", 1, "The mail server said: 550 no such mailbox"},
		{"without a step, as 1.3.0 kept it", "send mail: 550 no such mailbox", 1, "The mail server said: 550 no such mailbox"},
		{"in quotation marks", `send mail: data: 554 "5.7.1 \"spam\" refused"`, 1, `The mail server said: 554 5.7.1 "spam" refused`},
		{"in quotation marks, cut", `send mail: data: 554 "5.7.1 refused becau`, 1, "The mail server said: 554 5.7.1 refused becau"},
		{"nothing to send with", store.ReasonNoMailer, 0, "Email sending isn't set up. Set SMTP_HOST to send email."},
		{"sent and not saved", store.ReasonSentUnsaved + ": disk full", 1, "It was sent, but that could not be saved."},
		{"sent and not saved, more than once", store.ReasonSentUnsaved + ": disk full", 2, "It was sent, but that could not be saved. It may have arrived more than once."},
		{"no way to the server", "send mail: reach the mail server: timeout", 3, "The mail server could not be reached."},
		{"no way to the server, as 1.3.0 kept it", "send mail: dial tcp: refused", 3, "The mail server could not be reached."},
		{"an address that can't be used", "send mail: the address it goes to is not one", 1, "An email can't be sent to this address."},
		{"already a sentence", "The program stopped while it was sending. The email may have arrived.", 1, "The program stopped while it was sending. The email may have arrived."},
		{"anything else", "goroutine 7: something inside", 1, "The email could not be sent."},
		{"exactly as long as is shown", "send mail: RCPT: 550 " + long[:len("é")*174], 1, "The mail server said: 550 " + long[:len("é")*174]},
		{"longer than is shown", "send mail: RCPT: 550 " + long, 1, "The mail server said: 550 " + long[:len("é")*174] + "…"},
		{"cut at an accent", "send mail: RCPT: 550 " + long[:len("é")*173] + "e\u0301 and more", 1, "The mail server said: 550 " + long[:len("é")*173] + "…"}, // T58
		{"cut at an emoji of three", "send mail: RCPT: 550 " + long[:len("é")*171] + "👩\u200d👩\u200d👧 and more", 1, "The mail server said: 550 " + long[:len("é")*171] + "…"},
		{"cut at a flag", "send mail: RCPT: 550 " + long[:len("é")*173] + "🇩🇪 and more", 1, "The mail server said: 550 " + long[:len("é")*173] + "…"},
	} {
		if _, err := in.s.DB().Exec("UPDATE deliveries SET error = ?, attempts = ? WHERE status = 'failed'", tt.kept, tt.tries); err != nil {
			t.Fatal(err)
		}
		a := in.get("/admin/waitlists/w1/broadcasts/b1")
		_, after, _ := strings.Cut(a.words, "@example.com") // the one it did not reach
		why, _, _ := strings.Cut(after, "What you wrote")
		if got := strings.TrimSpace(why); a.code != 200 || got != tt.want {
			t.Errorf("T15-AC2 %s: the page says %q, want %q", tt.name, got, tt.want)
		}
	}
}

// The word beside the subject, the numbers and the number of tries are true of
// the email that is shown.
func TestThePageOfAnEmailSaysHowFarItIs(t *testing.T) { // T15-AC2
	t.Parallel()
	for _, tt := range []struct {
		name                          string
		sent, failed, pending         int
		done                          bool
		tries                         int
		unread                        bool
		word, icon, givenUp, notShown string
		percent                       int
	}{
		{name: "on its way", sent: 1, pending: 3, word: "sending", givenUp: "after 3 tries", percent: 25},
		{name: "all sent", sent: 4, done: true, word: "sent", icon: "check", givenUp: "after 3 tries", percent: 100},
		{name: "one failed", sent: 3, failed: 1, done: true, tries: 1, word: "1 failed", icon: "warning", givenUp: "after 1 try", percent: 75},
		{name: "failed after different tries", sent: 2, failed: 2, done: true, word: "2 failed", icon: "warning", givenUp: "see why below", percent: 50},
		{name: "the tries can't be read", sent: 2, failed: 2, done: true, unread: true, word: "2 failed", icon: "warning", givenUp: "", percent: 50},
		{name: "everyone has left", done: true, givenUp: "after 3 tries"},
	} {
		d := broadcastDetailData{Tries: 3, FailedAfter: tt.tries, TriesUnread: tt.unread}
		d.Broadcast.Sent, d.Broadcast.Failed, d.Broadcast.Pending = tt.sent, tt.failed, tt.pending
		d.Broadcast.Total = tt.sent + tt.failed + tt.pending
		d.Broadcast.Status = "sending"
		if tt.done {
			d.Broadcast.Status = "done"
		}
		if d.State() != tt.word || d.StateIcon() != tt.icon || d.GivenUp() != tt.givenUp || d.Percent() != tt.percent {
			t.Errorf("T15-AC2 %s: %q with %q, given up %q, %d%%; want %q with %q, %q, %d%%",
				tt.name, d.State(), d.StateIcon(), d.GivenUp(), d.Percent(), tt.word, tt.icon, tt.givenUp, tt.percent)
		}
	}
	// A list that is cut says how many more there are, and one that can't be read
	// says no number at all.
	d := broadcastDetailData{NotSent: make([]store.Delivery, notReachedShown)}
	d.Broadcast.Failed = notReachedShown + 7
	if d.More() != 7 {
		t.Errorf("T15-AC2 %d failed and %d are listed: %d more, want 7", d.Broadcast.Failed, len(d.NotSent), d.More())
	}
	d.NotSent, d.NotSentUnread = nil, true
	if d.More() != 0 {
		t.Errorf("T15-AC2 the list can't be read, and it says %d more", d.More())
	}
}

// Nobody gets an email whom the question did not count: the send stops, says the
// new number, and keeps what was typed.
func TestASendToAnotherNumberOfPeopleIsStopped(t *testing.T) { // T15-AC2
	t.Parallel()
	in, _ := newFilled(t) // three people are on w1, none on w2
	sent := func() int {
		list, err := in.s.ListBroadcasts("w1")
		if err != nil {
			t.Fatal(err)
		}
		return len(list)
	}
	had := sent()
	mail := func(people string) url.Values {
		return url.Values{"subject": {"Doors open"}, "body": {"Come in, all of you."}, "people": {people}}
	}
	for _, people := range []string{"2", "4", "0", "-3", "", "three"} {
		a := in.post("/admin/waitlists/w1/broadcast", mail(people))
		if a.code != 200 || !strings.Contains(a.words, "Nothing was sent") || !strings.Contains(a.words, "3 people") {
			t.Errorf("T15-AC2 counted %q: %d to %q, want the page with the 3 people it would go to", people, a.code, a.to)
		}
		if !strings.Contains(a.body, `value="Doors open"`) || !strings.Contains(a.words, "Come in, all of you.") {
			t.Errorf("T15-AC2 counted %q: what was typed is gone", people)
		}
	}
	if n := sent(); n != had {
		t.Fatalf("T15-AC2 %d emails were sent for a wrong count", n-had)
	}
	if a := in.post("/admin/waitlists/w2/broadcast", mail("0")); a.code != 200 || !strings.Contains(a.words, "no signups to send to") {
		t.Errorf("T15-AC2 a waitlist without people: %d to %q", a.code, a.to)
	}
	if a := in.post("/admin/waitlists/w1/broadcast", mail("3")); a.code != 302 || !strings.HasPrefix(a.to, "/admin/waitlists/w1/broadcasts/") || sent() != had+1 {
		t.Errorf("T15-AC2 the right count: %d to %q, %d sent", a.code, a.to, sent()-had)
	}
	if a := in.post("/admin/waitlists/w1/broadcast", mail(everyone)); a.code != 302 || sent() != had+2 {
		t.Errorf("T15-AC2 a page that could not count: %d, %d sent", a.code, sent()-had)
	}
}

// What is not there is not found, in the words of a page, for each address of a
// waitlist, and nothing is made.
func TestAWaitlistThatIsGoneIsNotFound(t *testing.T) { // T15-AC2
	t.Parallel()
	in, _ := newFilled(t)
	for _, path := range []string{"", "/edit", "/export", "/broadcast", "/broadcasts/b1"} {
		if a := in.get("/admin/waitlists/never" + path); a.code != 404 || a.words == "" {
			t.Errorf("T15-AC2 GET %s of a waitlist that is gone: %d, want a 404 page", path, a.code)
		}
	}
	for path, form := range map[string]url.Values{
		"/edit": {"name": {"Launch"}}, "/broadcast": {"subject": {"a"}, "body": {"b"}, "people": {"0"}}, "/entries/amir/delete": nil,
	} {
		if a := in.post("/admin/waitlists/never"+path, form); a.code != 404 || a.words == "" {
			t.Errorf("T15-AC2 POST %s of a waitlist that is gone: %d, want a 404 page", path, a.code)
		}
	}
	// The email of one waitlist is not shown as another's.
	if a := in.get("/admin/waitlists/w2/broadcasts/b1"); a.code != 404 || strings.Contains(a.body, "We open soon.") {
		t.Errorf("T15-AC2 the email of another waitlist: %d, want 404", a.code)
	}
	if n, err := in.s.CountEntries("w1"); err != nil || n != 3 {
		t.Errorf("T15-AC2 %d people are on the list, %v, want 3", n, err)
	}
}

// After somebody is removed the owner is back on the page they were on, and a page
// past the end shows the list and not nothing.
func TestTheListOfPeopleKeepsItsPlace(t *testing.T) { // T15-AC2
	t.Parallel()
	in, _ := newFilled(t)
	for path, want := range map[string]string{
		"amir/delete?page=2": "/admin/waitlists/w1?page=2",
		"bea/delete":         "/admin/waitlists/w1",
		"chen/delete?page=1": "/admin/waitlists/w1",
	} {
		if a := in.post("/admin/waitlists/w1/entries/"+path, nil); a.to != want || a.kind != "success" {
			t.Errorf("T15-AC2 %s: to %q with %q, want %s", path, a.to, a.told, want)
		}
	}
	for i := range peoplePerPage + 1 {
		if _, err := in.s.TakeEntry(store.WaitlistEntry{ID: fmt.Sprint("p", i), WaitlistID: "w2", Email: fmt.Sprintf("p%d@example.com", i), RawData: "{}"}, store.NoLimit()); err != nil {
			t.Fatal(err)
		}
	}
	people := func(a answered) int { return strings.Count(a.body, "/admin/waitlists/w2/entries/") }
	for path, want := range map[string]int{"": peoplePerPage, "?page=2": 1, "?page=3": 1, "?page=99999999999999999999": 1, "?page=-1": peoplePerPage, "?page=x": peoplePerPage} {
		if a := in.get("/admin/waitlists/w2" + path); a.code != 200 || people(a) != want {
			t.Errorf("T15-AC2 %q: %d with %d people, want %d", path, a.code, people(a), want)
		}
	}
	// Also when nobody can say how many there are, which is the second question.
	q := dbfail.Watch(t, in.s.DB())
	q.During(func(n int) bool { return n == 2 }, func() {
		if a := in.get("/admin/waitlists/w2?page=9"); a.code != 200 || people(a) != peoplePerPage || strings.Contains(a.words, dbfail.Word) {
			t.Errorf("T15-AC2 a page past the end of a list that can't be counted: %d with %d people, want the first %d", a.code, people(a), peoplePerPage)
		}
	})
}
