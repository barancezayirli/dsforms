package main

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
)

// An open message says what each step did (T35 of phase 4; after-a-submit.md R5, R6 and AC11,
// design §2, E4, E8, E10). Trying one again is in happened_again_test.go, the hosted service in
// hosted_happened_test.go, an agent in internal/mcpserver/happened_test.go, and what only a
// browser shows in e2e/happened.spec.ts. The driver is in happened_support_test.go.
//
// What a line says of a step that waits, was left out, is off or is gone was not drawn. So these
// tests ask for what it has to tell, and for no words of it.

var (
	// saysDone is what a line of a step that worked begins with, as drawn, and no other.
	saysDone = regexp.MustCompile(`^(Email sent|Posted to|Sent to|Saved)\b`)
	// failedWords are of one that did not.
	failedWords  = regexp.MustCompile(`(?i)\b(not (sent|posted)|failed|could not|can.t|refused)\b`)
	stepIsOff    = regexp.MustCompile(`(?i)\b(switched|turned|is) off\b`)
	stepIsGone   = regexp.MustCompile(`(?i)\b(removed|deleted|gone|no longer)\b`)
	couldNotRead = regexp.MustCompile(`(?i)\b(could not|couldn't|can't|cannot) be read\b`)
)

// fiveSteps is an install with a message whose five steps stand each in another way.
func fiveSteps(t *testing.T) (f *followed, next time.Time) {
	t.Helper()
	f = newFollowed(t)
	next = time.Now().UTC().Add(70 * time.Minute)
	for _, one := range []store.Step{emailTo("me@people.example"), f.to(store.StepSlack, "/zz-slack"), f.to(store.StepDiscord, "/zz-discord"), f.to(store.StepWebhook, "/zz-hook"), emailTo("zz-other@people.example")} {
		f.has(one)
	}
	accepted(t, f.s, "f1", "m1", time.Hour, map[string]string{"name": "Kenji Watanabe", "message": "Tea boxes"})
	f.sql(
		"UPDATE runs SET state = 'done', tries = 1, said = 'Sent', ended_at = '2026-12-21 04:19:07' WHERE place = 1",
		"UPDATE runs SET state = 'failed', why = 'refused', tries = 1, said = 'send webhook: status 404', ended_at = '2026-12-21 04:20:00' WHERE place = 2",
		"UPDATE runs SET tries = 2, said = 'send webhook: status 503', not_before = '"+next.Format(time.DateTime)+"' WHERE place = 4",
		"UPDATE runs SET state = 'left_out', why = 'no_server', said = 'No mail server is set up', ended_at = '2026-12-21 04:22:00' WHERE place = 5",
	)
	return f, next
}

// TestAnOpenMessageSaysWhatEachStepDid, in the panel and on its page: what, when and why.
func TestAnOpenMessageSaysWhatEachStepDid(t *testing.T) { // ACT-AC11, ACT-R6, ACT-R5, E4, D2, D25, picture message-light
	t.Parallel()
	f, next := fiveSteps(t)
	bothWays(t, f.v, f.at("m1"), func(where string, a answer) {
		h := happenedOn(a)
		if len(h.lines) != 5 {
			t.Fatalf("ACT-AC11 %s says of %d steps what happened, want 5: %q", where, len(h.lines), h.words)
		}
		for i, want := range []struct {
			what, says  string
			when        string
			done, again bool
		}{
			{what: "the email that went out", says: `^Email sent\b`, when: "Dec 21, 04:19", done: true},
			{what: "the notice to Slack that failed", says: `(?i)slack.*404`, when: "Dec 21, 04:20", again: true},
			{what: "the notice to Discord that waits for its first try", says: `(?i)discord`},
			{what: "the webhook that waits for its third try", says: `(?i)webhook.*503`, when: "Next try at " + atHour(next)},
			{what: "the email that was left out", says: `(?i)email.*mail server`, when: "Dec 21, 04:22"},
		} {
			one := h.lines[i]
			if !regexp.MustCompile(want.says).MatchString(one.words) || !strings.Contains(one.words, want.when) {
				t.Errorf("ACT-AC11 %s: line %d, of %s, reads %q; want %s and %q in it", where, i+1, want.what, one.words, want.says, want.when)
			}
			if one.done != want.done || saysDone.MatchString(one.words) != want.done {
				t.Errorf("ACT-AC11 %s: line %d, of %s, reads %q and has the sign for done: %v; want that it was done: %v", where, i+1, want.what, one.words, one.done, want.done)
			}
			if (one.again != nil) != want.again {
				t.Errorf("E4 %s: line %d, of %s, has \"Try again\": %v, want %v", where, i+1, want.what, one.again != nil, want.again)
			}
		}
		if waits := h.lines[2].words; failedWords.MatchString(waits) || regexp.MustCompile(`\d\d:\d\d`).MatchString(waits) {
			t.Errorf("ACT-AC11 %s: nothing was tried of the third yet, and it reads %q", where, waits)
		}
		// Whoever hears the page and sees no line is told which step it is (review H6).
		for _, el := range h.elements {
			if name := el.attr("aria-label"); el.name == "button" && name != "Try again: Slack" {
				t.Errorf("ACT-AC13 %s: the button of the notice to Slack is called %q, want %q", where, name, "Try again: Slack")
			}
		}
		for _, never := range []string{"people.example", "zz-", f.URL, "127.0.0.1"} {
			if strings.Contains(h.body, never) {
				t.Errorf("ACT-R5 %s has %q in what happened: %q", where, never, h.words)
			}
		}
		if strings.Contains(h.words, "#") {
			t.Errorf("D25 %s names a channel, which nobody knows: %q", where, h.words)
		}
	})
}

// TestALaterTryIsNotSaidToBeDone, of each kind: one that waits for it says when it is, and one that
// somebody is at says so, whatever came of the try before.
func TestALaterTryIsNotSaidToBeDone(t *testing.T) { // ACT-AC11, E4
	t.Parallel()
	f := newFollowed(t, emailTo("me@people.example"), store.Step{Kind: store.StepSlack, On: true, Target: "https://hooks.example/a"},
		store.Step{Kind: store.StepDiscord, On: true, Target: "https://hooks.example/b"}, store.Step{Kind: store.StepWebhook, On: true, Target: "https://hooks.example/c"})
	accepted(t, f.s, "f1", "m1", time.Hour, map[string]string{"message": "Tea boxes"})
	next := time.Now().UTC().Add(70 * time.Minute)
	f.sql("UPDATE runs SET tries = 2, said = 'It was not taken', not_before = '" + next.Format(time.DateTime) + "'")
	h := f.opens("m1")
	for n := range 4 {
		if one := h.lineOf(t, "E4", n+1, 4); one.done || one.again != nil || saysDone.MatchString(one.words) || !strings.Contains(one.words, atHour(next)) {
			t.Errorf("E4 one that waits for its third try reads %q (done: %v, a button: %v), want when that is, and not that it was done", one.words, one.done, one.again != nil)
		}
	}
	f.sql("UPDATE runs SET tries = 3, not_before = '2026-12-21 04:20:00', claimed_until = '" + time.Now().UTC().Add(5*time.Minute).Format(time.DateTime) + "'")
	h = f.opens("m1")
	for n := range 4 {
		one := h.lineOf(t, "E4", n+1, 4)
		one.isBeingTried(t, "E4 at its third try")
		if saysDone.MatchString(one.words) {
			t.Errorf("E4 at its third try it reads %q, as if it was done", one.words)
		}
	}
}

// TestAnEmailThatWaitsAtAnInstallIsOnItsWay, whether it was tried or not: nobody is at it, so this is
// where the service asks what its plan has left. An install has none to ask, and says nothing of one.
func TestAnEmailThatWaitsAtAnInstallIsOnItsWay(t *testing.T) { // ACT-AC11, ORG-AC29, ORG-R18, E4, E12
	t.Parallel()
	f := newFollowed(t, emailTo("me@people.example"))
	accepted(t, f.s, "f1", "m1", time.Hour, map[string]string{"message": "Tea boxes"})
	for _, tries := range []string{"0", "1"} {
		f.sql("UPDATE runs SET state = 'waits', why = '', said = '', tries = " + tries + ", claimed_until = '', not_before = '', ended_at = ''")
		one := f.opens("m1").lineOf(t, "ACT-AC11", 1, 1)
		if !strings.HasPrefix(one.words, "Email is on its way") || one.done || one.again != nil {
			t.Errorf("ACT-AC11 an email that waits, tried %s times, reads %q (done: %v, a button: %v), want that it is on its way", tries, one.words, one.done, one.again != nil)
		}
		if found := speaksOfTheService(one.words); len(found) > 0 {
			t.Errorf("ORG-AC29 the line of an email at an install says %s", strings.Join(found, "\n\t"))
		}
	}
}

// TestEachReasonIsToldApart: what a person can do about it is another thing for each.
func TestEachReasonIsToldApart(t *testing.T) { // ACT-AC11, ACT-R6, E8, E10, E44, E60
	t.Parallel()
	f := newFollowed(t, emailTo("me@people.example"))
	accepted(t, f.s, "f1", "m1", time.Hour, map[string]string{"message": "Tea boxes"})
	reads := map[string]string{}
	for _, one := range []struct{ state, why, said, says string }{
		{"left_out", "off", "The step is switched off", stepIsOff.String()},
		{"left_out", "removed", "The step was removed", stepIsGone.String()},
		{"left_out", "no_server", "No mail server is set up", `(?i)mail server`},
		{"failed", "tries", "It was not taken", `(?i)not taken|tried|tries`},
		{"failed", "refused", "The mail server refused it", `(?i)refused`},
		{"failed", "old", "", `(?i)\b(update|old|older)\b`},
		{"failed", "copy", "", `(?i)\b(copy|backup|restored|put back)\b`},
	} {
		f.sql("UPDATE runs SET state = '" + one.state + "', why = '" + one.why + "', said = '" + one.said + "', tries = 5, ended_at = '2026-12-21 04:20:00'")
		is := one.state + " " + one.why
		h := f.opens("m1")
		if len(h.lines) != 1 {
			t.Fatalf("ACT-AC11 of one step that is %s it says %d things: %q", is, len(h.lines), h.words)
		}
		got := h.lines[0]
		if !regexp.MustCompile(one.says).MatchString(got.words) || got.done || saysDone.MatchString(got.words) {
			t.Errorf("ACT-AC11 one that is %s reads %q, want %s in it, and not that it was done", is, got.words, one.says)
		}
		if (got.again != nil) != (one.state == "failed") {
			t.Errorf("E4 one that is %s has \"Try again\": %v", is, got.again != nil)
		}
		if strings.Contains(got.words, "_") || regexp.MustCompile(`(?i)\bplans?\b`).MatchString(got.words) {
			t.Errorf("ACT-AC11 one that is %s reads %q: words for people, and at an install none of a plan", is, got.words)
		}
		for other, words := range reads {
			if words == got.words {
				t.Errorf("ACT-AC11 one that is %s and one that is %s read the same: %q", is, other, words)
			}
		}
		reads[is] = got.words
	}
}

// TestAMessageWithoutStepsSaysNothingOfThem: neither that something was sent, nor that it was not.
func TestAMessageWithoutStepsSaysNothingOfThem(t *testing.T) { // ACT-AC11, design §2
	t.Parallel()
	f := newFollowed(t)
	accepted(t, f.s, "f1", "no-step", time.Hour, map[string]string{"message": "Tea boxes"})
	f.has(store.Step{Kind: store.StepPage, On: true, Target: "https://shop.example/thanks"})
	accepted(t, f.s, "f1", "a-page-alone", time.Hour, map[string]string{"message": "Tea boxes"})
	f.has(emailTo("me@people.example"))
	accepted(t, f.s, "f1", "from-before", 90*24*time.Hour, map[string]string{"message": "Tea boxes"})
	f.sql("DELETE FROM runs WHERE submission_id = 'from-before'")
	accepted(t, f.s, "f1", "of-today", time.Hour, map[string]string{"message": "Tea boxes"})
	if h := f.opens("of-today"); len(h.lines) != 1 {
		t.Fatalf("ACT-AC11 a message with one step says %q, so this shows nothing of the others", h.words)
	}
	for _, id := range []string{"no-step", "a-page-alone", "from-before"} {
		bothWays(t, f.v, f.at(id), func(where string, a answer) {
			if h := happenedOn(a); h.there || regexp.MustCompile(`(?i)happened|\bsent\b|\bnot sent|could not be read`).MatchString(a.words) {
				t.Errorf("ACT-AC11 %s says of a message %s: %q", where, id, a.words)
			}
		})
	}
}

// TestWhatAStepDidStaysWhateverBecomesOfIt: its kind, its place, its time and how it ended.
// One that is off or gone can not be tried, and says so.
func TestWhatAStepDidStaysWhateverBecomesOfIt(t *testing.T) { // ACT-AC11, E8
	t.Parallel()
	f := newFollowed(t)
	ids := map[string]string{}
	for _, name := range []string{"off", "changed", "removed", "moved"} {
		ids[name] = f.has(f.to(store.StepSlack, "/"+name))
	}
	ids["done, then removed"] = f.has(emailTo("me@people.example"))
	accepted(t, f.s, "f1", "m1", time.Hour, map[string]string{"message": "Tea boxes"})
	f.sql("UPDATE runs SET state = 'failed', why = 'refused', tries = 1, said = 'send webhook: status 404', ended_at = '2026-12-21 04:2' || place || ':00'",
		"UPDATE runs SET state = 'done', why = '', said = 'Sent' WHERE place = 5")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(f.s.SaveStep(store.Step{ID: ids["off"], Kind: store.StepSlack, On: false, Target: f.URL + "/off"}))
	must(f.s.SaveStep(store.Step{ID: ids["changed"], Kind: store.StepDiscord, On: true, Target: f.URL + "/other"}))
	must(f.s.RemoveStep(ids["removed"]))
	must(f.s.RemoveStep(ids["done, then removed"]))
	must(f.s.MoveStep(ids["moved"], 1))

	h := f.opens("m1")
	for n, want := range map[int]struct {
		says  *regexp.Regexp
		again bool
	}{1: {stepIsOff, false}, 2: {nil, true}, 3: {stepIsGone, false}, 4: {nil, true}, 5: {stepIsGone, false}} {
		one := h.lineOf(t, "E8", n, 5)
		if n < 5 && (!strings.Contains(one.words, "Slack") || strings.Contains(one.words, "Discord") || one.done) || n == 5 && !(one.done && strings.HasPrefix(one.words, "Email sent")) {
			t.Errorf("E8 line %d reads %q, want the step as it was", n, one.words)
		}
		if !strings.Contains(one.words, fmt.Sprintf("Dec 21, 04:2%d", n)) {
			t.Errorf("E8 line %d reads %q, want the time and the place it had", n, one.words)
		}
		if (one.again != nil) != want.again {
			t.Errorf("E8 line %d, %q, has \"Try again\": %v, want %v", n, one.words, one.again != nil, want.again)
		}
		if want.says != nil && !want.says.MatchString(one.words) || want.says == nil && (stepIsOff.MatchString(one.words) || stepIsGone.MatchString(one.words)) {
			t.Errorf("E8 line %d reads %q, want %v in it", n, one.words, want.says)
		}
	}
}

// TestAMessageIsShownWhenWhatHappenedCanNotBeRead, and the page does not say that nothing did.
func TestAMessageIsShownWhenWhatHappenedCanNotBeRead(t *testing.T) { // ACT-AC11, GRD-D22
	t.Parallel()
	f := newFollowed(t, emailTo("me@people.example"))
	accepted(t, f.s, "f1", "m1", time.Hour, map[string]string{"message": "Tea boxes with a window"})
	f.away("runs")
	bothWays(t, f.v, f.at("m1"), func(where string, a answer) {
		h := happenedOn(a)
		if !strings.Contains(a.words, "Tea boxes with a window") || !strings.Contains(a.words, "Spam check passed") {
			t.Errorf("ACT-AC11 %s does not show the message: %q", where, a.words)
		}
		if !h.there || !couldNotRead.MatchString(h.words) || len(h.lines) != 0 {
			t.Errorf("ACT-AC11 %s says of what happened %q, want that it could not be read, and no more", where, h.words)
		}
	})
}

// TestAMessageThatWasSpamKeepsWhatWasDone, with its old time, and what the mark had left out
// waits again.
func TestAMessageThatWasSpamKeepsWhatWasDone(t *testing.T) { // ACT-AC11, E10
	t.Parallel()
	f := newFollowed(t)
	f.has(f.to(store.StepSlack, "/zz-slack"))
	f.has(emailTo("me@people.example"))
	accepted(t, f.s, "f1", "m1", 48*time.Hour, map[string]string{"message": "Tea boxes"})
	f.sql("UPDATE runs SET state = 'done', tries = 1, said = 'Sent', ended_at = '2026-12-21 04:19:07' WHERE place = 1")
	f.isSpam("m1")
	if got := f.stands("m1", 2); got != "left_out spam 0" {
		t.Fatalf("E10 after the mark the email is %s, so this shows nothing", got)
	}
	g := f.mailWaits()
	if a := f.v.post("/admin/quarantine/m1/restore", nil); a.status != http.StatusSeeOther {
		t.Fatalf("\"Not spam\" is answered %d", a.status)
	}
	h := f.opens("m1")
	if done := h.lineOf(t, "E10", 1, 2); !done.done || !strings.Contains(done.words, "Dec 21, 04:19") {
		t.Errorf("E10 what was done before the mark reads %q, want that it was done, on Dec 21, 04:19", done.words)
	}
	if waits := h.lines[1]; waits.done || waits.again != nil || regexp.MustCompile(`(?i)spam`).MatchString(waits.words) || failedWords.MatchString(waits.words) {
		t.Errorf("E10 what the mark had left out reads %q, want that it waits or is being tried", waits.words)
	}
	g.letGo()
	if got := f.ends("m1", 2); got != "done 1" {
		t.Errorf("E10 the email is %s, want done", got)
	}
	if one := f.opens("m1").lineOf(t, "E10", 2, 2); !one.done || !strings.HasPrefix(one.words, "Email sent") {
		t.Errorf("E10 the email that went out reads %q", one.words)
	}
	if n := f.times("/zz-slack"); n != 0 {
		t.Errorf("E10 the chat was told %d times more", n)
	}
}

// strangers is what the other side answers, with all in it that nobody may see.
const strangers = `550 5.1.1 <me@people.example> <b onclick=zz()>zz-markup</b> key=zz-key http://zz-inside.example/zz-path`

// TestNoLineRepeatsWhatTheOtherSideAnswered: it says in words of our own what went wrong. An
// install says why too, as "Test webhook" does.
func TestNoLineRepeatsWhatTheOtherSideAnswered(t *testing.T) { // ACT-R6, ACT-R5, E14
	t.Parallel()
	f := newFollowed(t)
	f.has(emailTo("me@people.example"))
	f.has(f.to(store.StepSlack, "/zz-chat"))
	f.has(f.to(store.StepWebhook, "/zz-hook?key=zz-key"))
	nobody := newOthers(t)
	f.has(store.Step{Kind: store.StepDiscord, On: true, Target: nobody.URL + "/zz-gone"})
	nobody.Close()
	f.mailSays(strangers)
	for path, status := range map[string]int{"/zz-chat": http.StatusForbidden, "/zz-hook": http.StatusServiceUnavailable} {
		f.answers(path, func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Location", "http://zz-inside.example/zz-path")
			w.Header().Set("X-Key", "zz-key")
			w.WriteHeader(status)
			fmt.Fprint(w, strangers)
		})
	}
	id := f.writes(url.Values{"name": {"Kenji"}, "message": {"Tea boxes"}})
	bothWays(t, f.v, f.at(id), func(where string, a answer) {
		h := happenedOn(a)
		for n, says := range []string{`(?i)email.*refused`, `(?i)slack.*403`, `(?i)webhook.*503`, `(?i)discord.*\w`} {
			if one := h.lineOf(t, "ACT-R6", n+1, 4); !regexp.MustCompile(says).MatchString(one.words) || one.done {
				t.Errorf("ACT-R6 %s: line %d reads %q, want %s in it", where, n+1, one.words, says)
			}
		}
		for _, never := range []string{"zz-", "zz()", "people.example", "5.1.1", "127.0.0.1", "localhost", nobody.URL, f.URL} {
			if strings.Contains(a.body, never) {
				t.Errorf("ACT-R5 %s has %q in it: %q", where, never, h.words)
			}
		}
	})
}
