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
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/internal/webhook"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// F7: the server finishes what is under way when it is stopped. "Decided" below is
// the lead's list for F7.

const (
	allDelivered = "SELECT status, count(*) FROM deliveries GROUP BY status ORDER BY status"
	// What T13 decided to say of an email of which nobody knows.
	mayHaveArrived = "The mail server did not confirm this email, so it may have arrived."
)

// TestAStopWithNothingUnderWay: with a browser's connection open, the digest on and
// the worker waiting for work, it ends at once, not when its time is up.
func TestAStopWithNothingUnderWay(t *testing.T) { // F7, decided 1
	t.Parallel()
	for _, how := range []os.Signal{syscall.SIGTERM, syscall.SIGINT} {
		t.Run(how.String(), func(t *testing.T) {
			t.Parallel()
			p := installed(t, patient)
			p.last = append(mailingBy(postbox.Open(t)), "DIGEST_TO=me@example.com")
			site := p.start(t)
			signIn(t, site, "ada", passphrase)
			p.stops(t, site, how)
			p.endsWithAllDone(t)
			if got := messagesIn(t, p.data(newData)); !slices.Equal(got, []string{"from ada"}) {
				t.Errorf("F7 the file alone holds %q", got)
			}
		})
	}
}

// TestAStopFinishesWhatBelongsToStoredMessages: emails, webhooks, chat notices, a
// confirmation, and the emails of messages that were given back.
func TestAStopFinishesWhatBelongsToStoredMessages(t *testing.T) { // F7, decided 1
	t.Parallel()
	p := newProgram(t, patient.path(t))
	box, mails := slowToGreet(t)
	hook, chat := newService(t), newService(t)
	p.last = mailingBy(box)

	s := openData(t, p.data(newData), "ada")
	for _, f := range []store.Form{
		{ID: "mail", Name: "Mail", EmailTo: "mail@example.com"},
		{ID: "hook", Name: "Hook", WebhookURL: hook.url, WebhookFormat: "generic"},
		{ID: "chat", Name: "Chat", WebhookURL: chat.url, WebhookFormat: "slack"},
		{ID: "kept", Name: "Kept", EmailTo: "kept@example.com"},
	} {
		if err := s.CreateForm(f); err != nil {
			t.Fatal(err)
		}
	}
	held := []string{"h1", "h2", "h3"}
	for _, id := range held {
		if err := s.CreateHeldSubmission(store.Submission{ID: id, FormID: "kept", Data: map[string]string{"message": "given back " + id}, CreatedAt: time.Now()}, 6, 6, nil); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.CreateWaitlist(store.Waitlist{ID: "launch", Name: "Launch", ConfirmSubject: "You are in", ConfirmBody: "Hi"}); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}

	site := p.start(t)
	owner := signIn(t, site, "ada", passphrase)
	if a := sends(site, "/w/launch", 3, url.Values{"email": {"new@example.com"}}); a.status != http.StatusOK {
		t.Fatalf("a sign-up: %+v", a)
	}
	resp, err := owner.client.PostForm(site+"/admin/quarantine/picked", url.Values{"do": {"restore"}, "ids": held})
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	for i, form := range []string{"mail", "hook", "chat"} { // last: a webhook is given up after 5 seconds
		if a := sends(site, "/f/"+form, i, url.Values{"message": {"to " + form}}); a.status != http.StatusOK {
			t.Fatalf("a message to %s: %+v", form, a)
		}
	}

	// The three that were given back may be sent one after another.
	p.asked(t, mails, 3, "mail server")
	p.asked(t, hook.gate, 1, "webhook")
	p.asked(t, chat.gate, 1, "chat service")
	p.stops(t, site, syscall.SIGTERM)
	hook.letGo()
	chat.letGo()
	mails.letGo()
	p.endsWithAllDone(t)

	var to []string
	for _, m := range box.Got() {
		to = append(to, m.To...)
	}
	if want := []string{"kept@example.com", "kept@example.com", "kept@example.com", "mail@example.com", "new@example.com"}; !slices.Equal(slices.Sorted(slices.Values(to)), want) {
		t.Errorf("F7 emails went to %q, want %q", to, want)
	}
	for who, at := range map[string]*service{"hook": hook, "chat": chat} {
		if got := at.arrived(); len(got) != 1 || !strings.Contains(got[0], "to "+who) {
			t.Errorf("F7 the %s got %q, want its message", who, got)
		}
	}
	if got := p.rows(t, "SELECT id FROM submissions WHERE form_id = 'kept' AND is_held = 0 AND notified = 1 ORDER BY id"); !slices.Equal(got, held) {
		t.Errorf("F7 of the messages given back %q are recorded as sent, want %q", got, held)
	}
}

// TestARequestUnderWayIsAnsweredDuringAStop: a message and a sign-up of which half
// has arrived, a question of an agent, and a download. The emails they begin only
// then are finished too.
func TestARequestUnderWayIsAnsweredDuringAStop(t *testing.T) { // F7, decided 1
	t.Parallel()
	p := installed(t, patient)
	box, mails := slowToGreet(t)
	hook := newService(t)
	p.last = append(mailingBy(box), "MCP_ENABLED=true", "MCP_ALLOW_INSECURE=true")
	p.sql(t, "UPDATE forms SET email_to = 'me@example.com'", "INSERT INTO forms (id, name, webhook_url, webhook_format) VALUES ('hook', 'Hook', '"+hook.url+"', 'generic')",
		"INSERT INTO waitlists (id, name, confirm_subject, confirm_body) VALUES ('launch', 'Launch', 'You are in', 'Hi')", "INSERT INTO forms (id, name) VALUES ('big', 'Big')")
	token := p.aToken(t)
	site := p.start(t)
	p.getsBig(t, site)

	const messages, people = "SELECT count(*) FROM submissions WHERE form_id != 'big' AND data LIKE '%sent in halves%'", "SELECT count(*) FROM waitlist_entries"
	download := p.downloads(t, site)
	kind, message := asAlways(text("message", "sent in halves"))
	_, signup := asAlways(text("email", "halves@example.com"))
	requests := map[string]*begun{
		"a message":              begins(t, site, "/f/ada", kind, message, "X-Forwarded-For: 2001:db8::1"),
		"another message":        begins(t, site, "/f/hook", kind, message, "X-Forwarded-For: 2001:db8::2"),
		"a sign-up":              begins(t, site, "/w/launch", kind, signup, "X-Forwarded-For: 2001:db8::3"),
		"a question of an agent": begins(t, site, "/mcp", "application/json", initialize, "Authorization: Bearer "+token),
	}
	p.stops(t, site, syscall.SIGTERM)
	for what, r := range requests {
		r.sendsTheRest(t)
		if status, said, err := r.hears(longest); status != http.StatusOK || err != nil {
			t.Errorf("F7 %s is answered %d %.200q, %v; want 200", what, status, said, err)
		}
	}
	p.asked(t, hook.gate, 1, "webhook")
	hook.letGo()
	download(t, "F7 a download during a stop")
	p.asked(t, mails, 2, "mail server")
	mails.letGo()
	p.endsWithAllDone(t)

	if got := len(box.Got()); got != 2 {
		t.Errorf("F7 %d emails arrived, want the one about the message and the confirmation", got)
	}
	if got := hook.arrived(); len(got) != 1 {
		t.Errorf("F7 %d messages arrived at the webhook, want 1", len(got))
	}
	if m, w := p.rows(t, messages), p.rows(t, people); m[0] != "2" || w[0] != "1" {
		t.Errorf("F7 %s messages and %s sign-ups are stored, want 2 and 1", m[0], w[0])
	}
}

// getsBig has the data be 6 MB, which is more than a computer keeps for somebody who
// reads nothing. The program writes it: this test with -race would take seconds.
func (p *program) getsBig(t *testing.T, site string) {
	t.Helper()
	long := url.Values{"message": {strings.Repeat("and more ", 7_000)}}
	for n := range 100 {
		if a := sends(site, "/f/big", 1<<20+n, long); a.status != http.StatusOK {
			t.Fatalf("a long message: %+v", a)
		}
	}
}

// aToken makes a token that lets an agent read.
func (p *program) aToken(t *testing.T) string {
	t.Helper()
	out, err := p.run(nil, "token", "create", "ada", "laptop", "read").Output()
	if err != nil {
		t.Fatalf("making a token: %v\n%s", err, out)
	}
	return tokenIn(t, string(out))
}

// downloads begins the download of a backup, of which nothing is read before finish
// reads it to the end.
func (p *program) downloads(t *testing.T, site string) (finish func(t *testing.T, what string)) {
	t.Helper()
	b := signIn(t, site, "ada", passphrase).answers(t, "/admin/backups/export")
	return func(t *testing.T, what string) {
		t.Helper()
		status, body, err := b.hears(longest)
		if err != nil || status != http.StatusOK || len(body) < 6_000_000 {
			t.Errorf("%s: %d, %d bytes, %v; want the whole file", what, status, len(body), err)
		}
	}
}

// answered is what a script on a website gets for a post. A status of 0 is no
// answer at all.
type answered struct {
	status int
	half   bool // an answer began, and did not end
	err    error
}

// sends posts something as the nth visitor, each on a connection of their own and
// from an address of their own: the third message from one address is held.
func sends(site, path string, n int, fields url.Values) answered {
	req, err := http.NewRequest("POST", site+path, strings.NewReader(fields.Encode()))
	if err != nil {
		return answered{err: err}
	}
	req.Close = true
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Forwarded-For", fmt.Sprintf("2001:db8:1::%x", n))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return answered{err: err}
	}
	defer resp.Body.Close()
	if _, err := io.Copy(io.Discard, resp.Body); err != nil {
		return answered{resp.StatusCode, true, err}
	}
	return answered{status: resp.StatusCode}
}

// TestAStoppingServerSaysThatItIsNotHealthy, and goes on answering what is under
// way. This is asked of the routes: net/http ends a connection whose headers come
// whole only after the stop began, and a new one is not taken (see stops).
func TestAStoppingServerSaysThatItIsNotHealthy(t *testing.T) { // F7, decided 3
	t.Parallel()
	var work underway.Work
	r, s := routerWith(t, serverDeps{work: &work})
	aForm(t, s, "f1", "Contact")
	v := newVisitor(t, r)
	must(t, v.get("/healthz"), http.StatusOK)
	work.Stop()
	if a := v.get("/healthz"); a.status != http.StatusServiceUnavailable || a.body == "ok" {
		t.Errorf("F7 while it stops /healthz says %d %q, want 503", a.status, a.body)
	}
	must(t, v.post("/f/f1", url.Values{"message": {"under way"}}), http.StatusFound)
	if n := stored(t, s, "submissions"); n != 1 {
		t.Errorf("F7 %d messages are stored, want the one that was under way", n)
	}
}

// anEmailToAll puts a waitlist of so many in the data, and an email to them that a
// start sends.
func (p *program) anEmailToAll(t *testing.T, people int) {
	t.Helper()
	s, err := store.Open(p.data(newData))
	if err != nil {
		t.Fatal(err)
	}
	aWaitlist(t, s, "wl", "Places", people)
	if _, err := s.BroadcastToWaitlist(store.Broadcast{ID: "b1", WaitlistID: "wl", Subject: "Doors open", Body: "Hi"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
}

// goesOn starts the program again with a mail server that takes everything, waits
// until the email to all has gone out, stops it, and returns who got what.
func (p *program) goesOn(t *testing.T) (to []string) {
	t.Helper()
	box := postbox.Open(t)
	p.path, p.last = patient.path(t), append(slices.Clone(p.last), append(mailingBy(box), "BROADCAST_THROTTLE_MS=1")...)
	site := p.start(t)
	db := openRead(t, p.data(newData))
	p.until(t, "the email to all to have gone out", func() (bool, string) {
		status := value(t, db, "SELECT status FROM broadcasts")
		return status == "done", status
	})
	db.Close()
	p.stops(t, site, syscall.SIGTERM)
	p.endsWithAllDone(t)
	for _, m := range box.Got() {
		to = append(to, m.To...)
	}
	return slices.Sorted(slices.Values(to))
}

// TestAStopDuringAnEmailToAWaitlist: the email under way is finished and recorded, no
// other begins, and nobody waits for the pause before the next, which is an hour
// here. After a start the others get theirs.
func TestAStopDuringAnEmailToAWaitlist(t *testing.T) { // F7, decided 1 and 2
	t.Parallel()
	p := installed(t, patient)
	p.anEmailToAll(t, 4)
	g := newGate(t)
	box := postbox.Start(t, &postbox.Box{Answer: func(postbox.Mail) string { g.wait(); return "" }})
	p.last = append(mailingBy(box), "BROADCAST_THROTTLE_MS=3600000")
	site := p.start(t)
	p.asked(t, g, 1, "mail server")
	p.stops(t, site, syscall.SIGTERM)
	g.letGo()
	p.endsWithAllDone(t)
	if got := p.rows(t, allDelivered); !slices.Equal(got, []string{"pending 3", "sent 1"}) {
		t.Errorf("F7 one of four emails was under way, and after the stop there are %q, want 1 sent and 3 to come", got)
	}
	if n := g.came.Load(); n != 1 {
		t.Errorf("F7 %d emails were sent, want the one that was under way", n)
	}

	var all []string
	for _, m := range box.Got() {
		all = append(all, m.To...)
	}
	all = append(all, p.goesOn(t)...)
	if want := []string{"p1@example.com", "p2@example.com", "p3@example.com", "p4@example.com"}; !slices.Equal(slices.Sorted(slices.Values(all)), want) {
		t.Errorf("F7 the email went to %q, want each of %q once", all, want)
	}
	if got := p.rows(t, allDelivered); !slices.Equal(got, []string{"sent 4"}) {
		t.Errorf("F7 at the end there are %q, want 4 sent", got)
	}
}

// TestAnEmailThatCannotHaveArrivedIsSentAfterTheStart: the mail server never took
// the address, so nothing of the email was sent. The stop is not a try of its own:
// with one try allowed, it is still sent.
func TestAnEmailThatCannotHaveArrivedIsSentAfterTheStart(t *testing.T) { // F7, decided 2
	t.Parallel()
	p := installed(t, hasty)
	p.anEmailToAll(t, 3)
	var asked atomic.Int32
	box := postbox.Start(t, &postbox.Box{Step: func(step string) string {
		if step != "RCPT" {
			return ""
		}
		asked.Add(1)
		return "hold"
	}})
	p.last = append(mailingBy(box), "BROADCAST_MAX_ATTEMPTS=1")
	site := p.start(t)
	p.until(t, "the mail server to be told of an address", func() (bool, string) { return asked.Load() > 0, "none yet" })
	p.stops(t, site, syscall.SIGTERM)
	p.ends(t)
	if got := p.rows(t, allDelivered); !slices.Equal(got, []string{"pending 3"}) {
		t.Errorf("F7 no email was sent, and after the stop there are %q, want 3 to come", got)
	}
	if got, want := p.goesOn(t), []string{"p1@example.com", "p2@example.com", "p3@example.com"}; !slices.Equal(got, want) {
		t.Errorf("F7 after the start the email went to %q, want %q", got, want)
	}
}

// TestAStopDoesNotWaitForEver: a mail server, a webhook and a visitor that never
// come to an end. The program ends well, says once how many of each kind it leaves,
// and stores nothing about them. Of the waitlist's emails it leaves out the one that
// may have arrived.
func TestAStopDoesNotWaitForEver(t *testing.T) { // F7, decided 1 and 2
	t.Parallel()
	p := installed(t, hasty)
	quick, never := newService(t), newService(t)
	quick.letGo()
	p.sql(t, "INSERT INTO forms (id, name, email_to, webhook_url, webhook_format) VALUES ('both', 'Both', 'owner@example.com', '"+quick.url+"', 'generic'), ('hook', 'Hook', '', '"+never.url+"', 'slack')",
		"INSERT INTO waitlists (id, name, confirm_subject, confirm_body) VALUES ('launch', 'Launch', 'You are in', 'Hi')")
	p.anEmailToAll(t, 4)
	var once sync.Once
	box := postbox.Start(t, &postbox.Box{Answer: func(m postbox.Mail) string {
		says := "hold"
		if strings.HasPrefix(m.To[0], "p") {
			once.Do(func() { says = "" }) // the first of the waitlist has theirs
		}
		return says
	}})
	p.last = append(mailingBy(box), "BROADCAST_THROTTLE_MS=1")
	site := p.start(t)

	posts := func(n int, form string) {
		t.Helper()
		if a := sends(site, "/f/"+form, n, url.Values{"message": {"zz-private to " + form}}); a.status != http.StatusOK {
			t.Fatalf("a message to %s: %+v", form, a)
		}
	}
	posts(0, "both")
	if a := sends(site, "/w/launch", 2, url.Values{"email": {"new@example.com"}}); a.status != http.StatusOK {
		t.Fatalf("a sign-up: %+v", a)
	}
	kind, body := asAlways(text("message", "zz-private and never whole"))
	visitor := begins(t, site, "/f/ada", kind, body)
	p.until(t, "three emails without an answer", func() (bool, string) {
		return len(box.Held()) == 3, fmt.Sprintf("%d", len(box.Held()))
	})
	p.until(t, "the message with an email and a webhook to be at the webhook", func() (bool, string) {
		return len(quick.arrived()) == 1, "not there"
	})
	posts(1, "hook") // last: a webhook is given up after 5 seconds, and it is still asked at the stop
	p.asked(t, never.gate, 1, "webhook")
	p.stops(t, site, syscall.SIGTERM)
	said := p.ends(t)

	if status, answer, err := visitor.hears(longest); err != nil || status != 0 && status < 400 {
		t.Errorf("F7 a visitor whose message never came whole is told %d %q, %v", status, answer, err)
	}
	lines, left := unfinished(said)
	want := map[string]int{"request": 1, "email": 3, "webhook": 1}
	if len(lines) != 1 || fmt.Sprint(left) != fmt.Sprint(want) {
		t.Errorf("F7 it says %q, want one line with %v", lines, want)
	}
	for _, private := range []string{"@example.com", "zz-private", never.url} {
		if strings.Contains(said, private) {
			t.Errorf("F7 the log has %q in it:\n%s", private, said)
		}
	}

	// Who may have it doesn't get it again. The message's email and the confirmation
	// are not sent later: nothing was stored for them.
	var had []string
	for _, m := range append(box.Got(), box.Held()...) {
		if strings.HasPrefix(m.To[0], "p") {
			had = append(had, m.To...)
		}
	}
	all := append(slices.Clone(had), p.goesOn(t)...)
	if want := []string{"p1@example.com", "p2@example.com", "p3@example.com", "p4@example.com"}; !slices.Equal(slices.Sorted(slices.Values(all)), want) || len(had) != 2 {
		t.Errorf("F7 before the stop %q had an email, and in all %q; want 2, and each of %q once", had, all, want)
	}
	if got, want := p.rows(t, "SELECT status, count(*), error FROM deliveries GROUP BY status, error ORDER BY status"), []string{"failed 1 " + mayHaveArrived, "sent 3 "}; !slices.Equal(got, want) {
		t.Errorf("F7 of the waitlist's emails there are %q, want %q", got, want)
	}
	if got, want := messagesIn(t, p.data(newData)), []string{"from ada", "zz-private to both", "zz-private to hook"}; !slices.Equal(got, want) {
		t.Errorf("F7 the messages are %q, want %q", got, want)
	}
}

// TestAStopEndsWhileTheDataIsBusy: another program writes to the data and doesn't
// come to an end. A visitor whose message waits for that is not told that it is
// stored.
func TestAStopEndsWhileTheDataIsBusy(t *testing.T) { // F7, decided 1
	t.Parallel()
	p := installed(t, hasty)
	p.last = []string{"MCP_ENABLED=true", "MCP_ALLOW_INSECURE=true"}
	token := p.aToken(t)
	site := p.start(t)
	kind, body := asAlways(text("message", "waits for its turn"))
	visitor := begins(t, site, "/f/ada", kind, body)
	letGo := aWriter(t, p.data(newData))
	if status, _, err := support.Ask(http.DefaultClient.Do, site, token, "list_forms", nil); status != http.StatusOK || err != nil {
		t.Fatalf("an agent is answered %d, %v", status, err) // its last use waits now
	}
	visitor.sendsTheRest(t)
	p.stops(t, site, syscall.SIGTERM)
	code, err := p.ended(20 * time.Second) // a writer waits 30
	if said := p.logged(); err != nil || code != 0 {
		t.Errorf("F7 it ended with %d, %v; want 0. It said:\n%s", code, err, said)
	}
	status, said, err := visitor.hears(longest)
	letGo()
	stored := slices.Contains(p.rows(t, "SELECT data FROM submissions"), `{"message":"waits for its turn"}`)
	if err != nil || status != 0 && status < 400 && !stored {
		t.Errorf("F7 the visitor is told %d %q, %v, and the message is stored: %v", status, said, err, stored)
	}
}

// TestAStopRecordsWhenATokenWasLastUsed: an agent's question is answered at once,
// and its time is written down when there is a turn to write.
func TestAStopRecordsWhenATokenWasLastUsed(t *testing.T) { // F7, decided 1
	t.Parallel()
	p := installed(t, patient)
	p.last = []string{"MCP_ENABLED=true", "MCP_ALLOW_INSECURE=true"}
	token := p.aToken(t)
	const used = "SELECT count(*) FROM api_tokens WHERE last_used_at > created_at OR last_used_at >= '2026-01-01'"
	if got := p.rows(t, used); got[0] != "0" {
		t.Fatalf("a new token was used %s times, so this tests nothing", got[0])
	}
	site := p.start(t)
	letGo := aWriter(t, p.data(newData))
	if status, _, err := support.Ask(http.DefaultClient.Do, site, token, "list_forms", nil); status != http.StatusOK || err != nil {
		t.Fatalf("an agent is answered %d, %v", status, err)
	}
	p.stops(t, site, syscall.SIGTERM)
	letGo()
	p.endsWithAllDone(t)
	if got := p.rows(t, used); got[0] != "1" {
		t.Errorf("F7 the token's last use is not recorded: %q", p.rows(t, "SELECT last_used_at FROM api_tokens"))
	}
}

// TestASecondSignalEndsAStopAtOnce: with an email under way and a minute to wait for it.
func TestASecondSignalEndsAStopAtOnce(t *testing.T) { // F7, decided 1
	t.Parallel()
	for name, signals := range map[string][2]os.Signal{
		"twice as Docker does": {syscall.SIGTERM, syscall.SIGTERM},
		"twice by hand":        {syscall.SIGINT, syscall.SIGINT},
		"one of each":          {syscall.SIGTERM, syscall.SIGINT},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := installed(t, patient)
			box, mails := slowToGreet(t)
			p.last = mailingBy(box)
			p.sql(t, "UPDATE forms SET email_to = 'me@example.com'")
			site := p.start(t)
			if a := sends(site, "/f/ada", 1, url.Values{"message": {"before both"}}); a.status != http.StatusOK {
				t.Fatalf("a message: %+v", a)
			}
			p.asked(t, mails, 1, "mail server")
			p.stops(t, site, signals[0])
			if err := p.signal(signals[1]); err != nil {
				t.Errorf("F7 the first signal ended it, with an email under way: %v", err)
			}
			code, err := p.ended(longest)
			if err != nil {
				t.Errorf("F7 after a second signal: %v", err)
			} else if code == 0 {
				t.Error("F7 it ended with 0, as if all had been finished")
			}
			p.stop()
			if got := messagesIn(t, p.data(newData)); !slices.Equal(got, []string{"before both", "from ada"}) {
				t.Errorf("F7 the messages are %q", got)
			}
		})
	}
}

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
