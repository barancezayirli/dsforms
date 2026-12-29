package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/mail"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/postbox"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/underway"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What the service sends to whom somebody else names: test messages to a chat, counted for the
// organization, and confirmations of sign-ups, counted for who gets them.

const (
	testsInAMinute = 10
	welcomesInADay = 10 // to one address
	welcomesOfOne  = 3  // of those, by one organization
	tooManyTests   = "Too many tries. Try again in a few minutes."
)

// TestAnOrganizationSendsSoManyTestMessages, whichever of its forms and its people they are of. The
// next is refused in the words of the other limits, and sends nothing.
func TestAnOrganizationSendsSoManyTestMessages(t *testing.T) { // ORG-AC30, ORG-AC28, E16
	t.Parallel()
	// Room for one: whoever comes to Boxworks has Acme closed, which begins no count anew.
	h, box, said := goesOut(t, 100, func(d *hostedDeps) { d.limits.Open = 1 })
	for id, form := range map[string]string{h.acme: "f2", h.box: "f3"} {
		h.addsForm(id, store.Form{ID: form, Name: "Another", WebhookURL: "http://hook.example/y", WebhookFormat: "slack"})
	}
	h.becomes(h.mia, h.acme, roles.Admin)
	people, forms := []*visitor{h.as(h.ada, h.acme), h.as(h.mia, h.acme)}, []string{"f1", "f2"}
	arrived := func() (n int) {
		h.settled()
		for _, m := range newLetters(box) {
			if strings.Contains(m.Open(t).Text, testWords) {
				n++
			}
		}
		return n + strings.Count(said(), testWords)
	}
	// Each test is of another kind than the one before, and of a new step or of one that is there.
	kinds, asked := theKinds[:4], 0
	tries := func(v *visitor, form string) (page answer, kind anAction, typed string) {
		t.Helper()
		kind = kinds[asked%len(kinds)]
		typed = fmt.Sprint("http://hook.example/zz", asked)
		if kind.kind == store.StepEmail {
			if typed = h.ada.Username; v.root == rootOf(h.box) {
				typed = h.ben.Username
			}
		}
		asked++
		return plainly(v.lands(v.press(v.adds(form, kind), sendATest, typing{kind.field: typed}))), kind, typed
	}
	goes := func(when string, v *visitor, form string) {
		t.Helper()
		before := arrived()
		if page, kind, _ := tries(v, form); arrived() != before+1 || strings.Contains(notices(page), notArrived) || strings.Contains(page.words, tooManyTests) {
			t.Errorf("ORG-AC30 %s a test of the kind %s is not sent: %.300q", when, kind.kind, notices(page))
		}
	}
	ben := h.as(h.ben, h.box)
	for n := range testsInAMinute {
		goes(fmt.Sprintf("after %d others", n), people[n%2], forms[n/2%2])
		if n == testsInAMinute/2 {
			h.settled() // Acme is closed only if nothing uses it
			// Its own sender may look for an email just then: it stays open, and Boxworks comes again.
			if err := support.Until("Acme to be closed for Boxworks", func() (bool, string, error) {
				must(t, ben.get(ben.root+"/admin/forms"), http.StatusOK)
				n := h.opens(func() { must(t, people[0].get(people[0].root+"/admin/forms"), http.StatusOK) })
				return n == 1, fmt.Sprintf("opened %d times", n), nil
			}); err != nil {
				t.Error(err)
			}
		}
	}
	refused := func(when string) {
		t.Helper()
		before := arrived()
		for n := range 2 * len(kinds) { // of each kind, by each of them
			page, kind, typed := tries(people[n/len(kinds)], forms[n%2])
			if !strings.Contains(page.words, tooManyTests) || strings.Contains(notices(page), cameThrough) {
				t.Errorf("ORG-AC30 %s one more, of the kind %s, is answered %d, and the page says %.300q; want %q", when, kind.kind, page.status, notices(page), tooManyTests)
			}
			if got, wrong := stands(t, page, kind.field); got != typed || wrong {
				t.Errorf("ORG-AC30 %s one more, of the kind %s: in the field stands %q, marked as wrong: %v; want %q", when, kind.kind, got, wrong, typed)
			}
		}
		if n := arrived() - before; n != 0 {
			t.Errorf("ORG-AC30 %s %d were refused and sent", when, n)
		}
	}
	refused("after ten")
	if n := arrived(); n != testsInAMinute {
		t.Errorf("ORG-AC30 %d test messages arrived, want %d", n, testsInAMinute)
	}
	goes("in another organization, after ten in Acme,", ben, "f3")
	// And it holds up no message.
	before := strings.Count(said(), "zz-real")
	thanked(t, "a message", writes(t, h, 1, "/f/f1", chrome, "message=zz-real"))
	h.settled()
	if n := strings.Count(said(), "zz-real") - before; n != 1 {
		t.Errorf("ORG-AC30 the chat is told of a message %d times, want once", n)
	}
	h.later(time.Minute)
	for n := range testsInAMinute {
		goes(fmt.Sprintf("a minute later, after %d others,", n), people[n%2], "f1")
	}
	refused("a minute later, after ten")
}

// welcome is a waitlist that thanks whoever signs up.
func (h *hosted) welcome(id, list string) {
	h.t.Helper()
	h.addsWaitlist(id, store.Waitlist{ID: list, Name: "Launch", ConfirmSubject: "You are in", ConfirmBody: "Thank you."})
}

// welcomes is how many confirmations somebody got, however their address was written.
func welcomes(box *postbox.Box, who string) (n int) {
	for _, m := range newLetters(box) {
		if len(m.To) == 1 && strings.EqualFold(m.To[0], who) && strings.Contains(m.Raw, "You are in") {
			n++
		}
	}
	return n
}

// signedUp is on how many waitlists of an organization somebody is, and how many of these wait.
func (h *hosted) signedUp(id, who string) (all, wait int) {
	h.t.Helper()
	h.in(id, func(s *store.Store) {
		if err := s.DB().QueryRow("SELECT count(*), coalesce(sum(waits_until <> ''), 0) FROM waitlist_entries WHERE lower(email) = lower(?)", who).Scan(&all, &wait); err != nil {
			h.t.Fatal(err)
		}
	})
	return all, wait
}

const fern = "zz-fern@example.org"

// four are all the organizations there are: Acme, Boxworks and two that are new.
func (h *hosted) four() []string {
	h.t.Helper()
	return []string{h.acme, h.box, h.organizationOf(h.jon, "Of Jon"), h.organizationOf(h.mia, "Of Mia")}
}

// joining signs people up, each time on a new waitlist that thanks them.
type joining struct {
	*hosted
	n int
}

func (j *joining) signsUp(id, who, accept string) answer {
	j.t.Helper()
	j.n++
	list := fmt.Sprint("list-", j.n)
	j.welcome(id, list)
	return writes(j.t, j.hosted, j.n, "/w/"+list, accept, "email="+strings.ReplaceAll(who, " ", "+")+"&name=Fern")
}

// asAnybody signs somebody up who gets no confirmation, and fails unless they are answered as a
// new one is, who gets theirs.
func (j *joining) asAnybody(id, who, accept string) {
	j.t.Helper()
	more, fresh := j.signsUp(id, who, accept), j.signsUp(id, fmt.Sprintf("zz-other-%d@example.org", j.n), accept)
	if more.status != fresh.status || more.to != fresh.to || more.body != fresh.body {
		j.t.Errorf("ORG-AC30 with no confirmation a sign-up is answered %d %q %q, and that of anybody else %d %q %q",
			more.status, more.to, more.body, fresh.status, fresh.to, fresh.body)
	}
}

// gets fails unless Fern got so many confirmations by now. What is owed goes out with a round.
func (j *joining) gets(box *postbox.Box, when string, want int) {
	j.t.Helper()
	j.settled()
	j.behind.Round(context.Background())
	j.settled()
	if got := welcomes(box, fern); got != want {
		j.t.Errorf("ORG-AC30 %s one address has %d confirmations, want %d", when, got, want)
	}
}

// TestOneAddressGetsSoManyConfirmations from all organizations together, however it is written.
// Beyond that the sign-up is kept and answered as ever, and nothing is sent of it, also not later.
func TestOneAddressGetsSoManyConfirmations(t *testing.T) { // ORG-AC30, ORG-AC7, E16
	t.Parallel()
	h, box, _ := goesOut(t, 1000)
	whose, j := h.four(), &joining{hosted: h}
	written := []string{fern, "ZZ-Fern@Example.ORG", " zz-fern@example.org "}
	for i := range welcomesInADay {
		thanked(t, fmt.Sprint("sign-up ", i+1), j.signsUp(whose[i%4], written[i%len(written)], chrome))
	}
	j.gets(box, "after ten sign-ups", welcomesInADay)
	for i, who := range written {
		for _, accept := range []string{chrome, asJSON} {
			j.asAnybody(whose[i], who, accept)
		}
	}
	h.later(2 * time.Hour)
	j.gets(box, "after six more", welcomesInADay)
	if got := emailed(box, "zz-other-"); got != 6 {
		t.Errorf("ORG-AC30 six others got %d confirmations, want one each", got)
	}
	on := 0
	for _, id := range whose {
		all, _ := h.signedUp(id, fern)
		on += all
	}
	if on != welcomesInADay+6 {
		t.Errorf("ORG-AC19 one address is on %d waitlists, want on each of the %d where it signed up", on, welcomesInADay+6)
	}
	h.later(24 * time.Hour)
	thanked(t, "a day later", j.signsUp(h.acme, fern, chrome))
	j.gets(box, "a day later", welcomesInADay+1)
}

// TestOneOrganizationSendsOneAddressSoManyConfirmations, so that the others can still thank
// whoever signs up with them. What one of the two counts refuses uses up nothing of the other.
func TestOneOrganizationSendsOneAddressSoManyConfirmations(t *testing.T) { // ORG-AC30, E16
	t.Parallel()
	h, box, _ := goesOut(t, 1000)
	whose, j := h.four(), &joining{hosted: h}
	for range welcomesOfOne {
		thanked(t, "a sign-up", j.signsUp(h.acme, fern, chrome))
	}
	for range welcomesInADay {
		j.asAnybody(h.acme, fern, chrome)
	}
	j.gets(box, "after thirteen sign-ups in one organization", welcomesOfOne)
	for _, id := range whose[1:3] {
		for range welcomesOfOne {
			thanked(t, "a sign-up", j.signsUp(id, fern, chrome))
		}
	}
	thanked(t, "a sign-up", j.signsUp(whose[3], fern, chrome))
	j.gets(box, "with those of three others", welcomesInADay)
	for range 4 {
		j.asAnybody(whose[3], fern, chrome)
	}
	j.gets(box, "after four more in the last, which had one", welcomesInADay)

	// Until they are a day old none of them is there again, neither of the ten nor of the three.
	h.later(23 * time.Hour)
	for _, id := range []string{h.acme, whose[3]} {
		thanked(t, "a sign-up", j.signsUp(id, fern, chrome))
	}
	j.gets(box, "23 hours later, after one more in the first and in the last", welcomesInADay)
	h.later(time.Hour + time.Minute)
	for range welcomesOfOne + 1 {
		thanked(t, "a sign-up", j.signsUp(h.acme, fern, chrome))
	}
	j.gets(box, "a day later, after four more in the first", welcomesInADay+welcomesOfOne)
}

// TestAConfirmationThatWasNotSentIsNotCounted: the mail server refused it. One that may have
// arrived is counted.
func TestAConfirmationThatWasNotSentIsNotCounted(t *testing.T) { // ORG-AC30, E16, E7
	t.Parallel()
	for how, tc := range map[string]struct {
		says string // to each email
		step string // or at a step before there is one
		want int    // of as many again, when the server is well
	}{
		"it is refused":             {says: "550 no such person", want: welcomesInADay},
		"it is refused for now":     {says: "451 not now", want: welcomesInADay},
		"nobody can be written to":  {step: "RCPT", want: welcomesInADay},
		"the server hangs up early": {step: "DATA", want: welcomesInADay},
		"it may have arrived":       {says: "end", want: 0},
	} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			var well atomic.Bool
			box := postbox.Open(t, &postbox.Box{
				Answer: func(postbox.Mail) string {
					if well.Load() {
						return ""
					}
					return tc.says
				},
				Step: func(step string) string {
					if well.Load() || step != tc.step || step == "" {
						return ""
					}
					return "end"
				}})
			h, _, _ := goesOut(t, 1000, func(d *hostedDeps) { d.sendsTo(box) })
			j := &joining{hosted: h}
			whose := h.four()
			all := func() {
				for i := range 4 * welcomesOfOne {
					thanked(t, "a sign-up", j.signsUp(whose[i%4], fern, chrome))
					h.settled() // each knows what became of the one before
				}
			}
			all()
			if n := welcomes(box, fern); n != 0 {
				t.Fatalf("%d confirmations arrived, so this tests nothing", n)
			}
			well.Store(true)
			all()
			if got := welcomes(box, fern); got != tc.want {
				t.Errorf("ORG-AC30 twelve sign-ups after twelve of which this is so: %s; %d confirmations arrive, want %d", how, got, tc.want)
			}
		})
	}
}

// TestTheLogSaysWhenAnAddressHasHadItsConfirmations: of which organization the next one was, by
// its id, and nothing of whoever signed up.
func TestTheLogSaysWhenAnAddressHasHadItsConfirmations(t *testing.T) { // ORG-AC30, E16
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	said := ownprocess.LogOf(t)
	h, box, _ := goesOut(t, 1000)
	whose, j := h.four(), &joining{hosted: h}
	for i := range welcomesInADay {
		thanked(t, "a sign-up", j.signsUp(whose[i%4], fern, chrome))
	}
	j.gets(box, "after ten sign-ups", welcomesInADay)
	said.Reset()
	thanked(t, "one more", j.signsUp(whose[3], fern, chrome))
	j.gets(box, "after one more", welcomesInADay)
	is := said.String()
	if strings.Count(is, whose[3]) != 1 {
		t.Errorf("E16 of a confirmation that is one too many the log says %q, want one line with the id of the organization, %s", is, whose[3])
	}
	for _, word := range []string{"fern", "Fern", "example.org", "Of Mia", "Launch"} {
		if strings.Contains(is, word) {
			t.Errorf("E16 the log has %q in it: %s", word, is)
		}
	}
}

// TestAConfirmationOfWhoIsLetInCountsToo: they are sent when somebody is let in, by whatever
// lets them in.
func TestAConfirmationOfWhoIsLetInCountsToo(t *testing.T) { // ORG-AC30, ORG-AC20, E16
	t.Parallel()
	const waiting = welcomesOfOne + 1
	for how, does := range map[string]func(h *hosted){
		"a change":  func(h *hosted) { h.behind.LookAtChanges(context.Background()) },
		"the round": func(h *hosted) { h.behind.Round(context.Background()) },
	} {
		for others, want := range map[int]int{0: welcomesOfOne, welcomesOfOne: 1} { // of each of three others
			t.Run(fmt.Sprintf("%s, after %d", how, 3*others), func(t *testing.T) {
				t.Parallel()
				h, box, _ := goesOut(t, 1000)
				whose, j := h.four(), &joining{hosted: h}
				h.except(h.acme, plan.Change{Messages: number(0)})
				for range waiting {
					thanked(t, "a sign-up", j.signsUp(h.acme, fern, chrome))
				}
				thanked(t, "a sign-up", j.signsUp(h.acme, "zz-other@example.org", chrome))
				for _, id := range whose[1:] {
					for range others {
						thanked(t, "a sign-up", j.signsUp(id, fern, chrome))
					}
				}
				h.settled()
				if all, wait := h.signedUp(h.acme, fern); all != waiting || wait != waiting || welcomes(box, fern) != 3*others {
					t.Fatalf("%d sign-ups, of which %d wait, and %d confirmations: this tests something else", all, wait, welcomes(box, fern))
				}
				h.except(h.acme, plan.Change{Messages: number(100)})
				for range 2 { // the second finds nothing to send
					does(h)
					h.settled()
					h.later(time.Hour)
				}
				if all, wait := h.signedUp(h.acme, fern); all != waiting || wait != 0 {
					t.Errorf("ORG-AC20 of %d sign-ups %d still wait", all, wait)
				}
				if got := welcomes(box, fern) - 3*others; got != want {
					t.Errorf("ORG-AC30 after %d confirmations and with %d more let in, one address got %d of them, want %d", 3*others, waiting, got, want)
				}
				if got := welcomes(box, "zz-other@example.org"); got != 1 {
					t.Errorf("ORG-AC20 somebody else who was let in got %d confirmations, want one", got)
				}
			})
		}
	}
}

// TestAnInstallSendsEachTestAndEachConfirmation, however many: each person is another, since one address
// has its three a day (stranger_day_test.go).
func TestAnInstallSendsEachTestAndEachConfirmation(t *testing.T) { // ORG-AC29
	t.Parallel()
	const many = 2*testsInAMinute + 5
	box, chat, work := postbox.Open(t), &toChats{}, new(underway.Work)
	m := &mail.Mailer{Host: box.Host, Port: box.Port, From: "forms@forms.example", BaseURL: site}
	install, s := testRouterWith(t, func(d *serverDeps) { d.mailer, d.sendMailer, d.webhook, d.work = m, m, chat, work })
	if err := s.CreateForm(store.Form{ID: "f1", Name: "Contact", WebhookURL: "http://hook.example/x", WebhookFormat: "slack"}); err != nil {
		t.Fatal(err)
	}
	ada := admin(t, install)
	person := func(n int) string { return fmt.Sprintf("zz-person-%d@example.org", n) }
	for n := range many {
		list := fmt.Sprint("list-", n)
		if err := s.CreateWaitlist(store.Waitlist{ID: list, Name: "Launch", ConfirmSubject: "You are in", ConfirmBody: "Thank you."}); err != nil {
			t.Fatal(err)
		}
		thanked(t, "a sign-up", writes(t, install, n, "/w/"+list, chrome, "email="+person(n)))
		if words := ada.triesStep("f1", 1).words; strings.Contains(words, "Too many") {
			t.Errorf("ORG-AC29 test message %d of an install is refused: %.200q", n+1, words)
		}
	}
	ctx, done := context.WithTimeout(context.Background(), support.Hangs)
	defer done()
	if left := work.Wait(ctx); len(left) > 0 {
		t.Fatalf("after %v these are under way: %v", support.Hangs, left)
	}
	got := 0
	for n := range many {
		got += welcomes(box, person(n))
	}
	if got != many || chat.sent.Load() != many {
		t.Errorf("ORG-AC29 an install sent %d confirmations and %d test messages, want %d of each", got, chat.sent.Load(), many)
	}
}

// toChats counts what is sent to chats.
type toChats struct{ sent atomic.Int64 }

func (c *toChats) Send(store.Form, store.Submission) error { c.sent.Add(1); return nil }
