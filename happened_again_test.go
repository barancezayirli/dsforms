package main

import (
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
)

// "Try again" on a step that failed: one more try of that step, and nothing else (T35 of phase 4;
// after-a-submit.md R7 and AC13, design E5, E7, E8, E10, E11, E59).

// threeFailed is an install with a message of which no step worked, long ago: an email stands
// between two others.
func threeFailed(t *testing.T) (f *followed, id string) {
	t.Helper()
	f = newFollowed(t)
	f.has(f.to(store.StepSlack, "/zz-slack"))
	f.has(emailTo("me@people.example"))
	f.has(f.to(store.StepWebhook, "/zz-hook"))
	f.answers("/zz-slack", notFoundThere)
	f.answers("/zz-hook", notFoundThere)
	f.mailSays("550 no")
	id = f.writes(url.Values{"message": {"Tea boxes"}})
	for n := range 3 {
		if got := f.stands(id, n+1); got != "failed refused 1" {
			t.Fatalf("step %d is %s, want that it failed", n+1, got)
		}
	}
	f.sql("UPDATE runs SET ended_at = '2026-12-21 04:20:00'")
	return f, id
}

// TestTryAgainDoesThatStepOnceAndNoOther. The page answers at once, however long the other side
// takes, and says that it is being tried. When it is opened again it has what came of it.
func TestTryAgainDoesThatStepOnceAndNoOther(t *testing.T) { // ACT-AC13, ACT-R7, E59
	t.Parallel()
	f, id := threeFailed(t)
	f.mailSays("")
	g := f.mailWaits()
	f.answers("/zz-slack", nil) // it would take it now
	f.answers("/zz-hook", nil)
	page := f.v.lands(f.presses("ACT-AC13", id, 2, 3))
	if page.status != http.StatusOK || !strings.HasPrefix(page.path, f.at(id)) {
		t.Errorf("ACT-AC13 \"Try again\" leads to %s (%d), want the message", page.path, page.status)
	}
	happenedOn(page).lineOf(t, "ACT-AC13", 2, 3).isBeingTried(t, "ACT-AC13 right after it was pressed,")
	g.letGo()
	if got := f.ends(id, 2); !strings.HasPrefix(got, "done") {
		t.Errorf("ACT-AC13 the email is %s, want done", got)
	}
	h := f.opens(id)
	if one := h.lineOf(t, "ACT-AC13", 2, 3); !one.done || one.again != nil || !strings.HasPrefix(one.words, "Email sent") || strings.Contains(one.words, "Dec 21, 04:20") {
		t.Errorf("ACT-AC13 opened again the line reads %q, want that the email was sent, and when", one.words)
	}
	for _, n := range []int{1, 3} {
		if one := h.lines[n-1]; one.again == nil || one.done || !strings.Contains(one.words, "Dec 21, 04:20") || f.stands(id, n) != "failed refused 1" {
			t.Errorf("ACT-AC13 step %d is %s and reads %q, want it as it was", n, f.stands(id, n), one.words)
		}
	}
	if slack, mails, hook := f.times("/zz-slack"), len(f.box.Got()), f.times("/zz-hook"); slack != 1 || mails != 1 || hook != 1 {
		t.Errorf("ACT-AC13 in all there went out %d to Slack, %d emails and %d to the webhook; want 1 from before, the one that was pressed, and 1 from before", slack, mails, hook)
	}
}

// TestTryAgainKeepsThePlaceInTheList, as deleting does: whoever closes the message is where they were.
func TestTryAgainKeepsThePlaceInTheList(t *testing.T) { // ACT-AC13, GRD-AC21
	t.Parallel()
	f, id := threeFailed(t)
	opened := happenedOn(mainOf(must(t, f.v.get(f.at(id)+"?from=2&size=50"), http.StatusOK)))
	page := f.v.lands(f.pressesOn("ACT-AC13", opened, 2, 3))
	back := ""
	for _, el := range mainOf(page).elements {
		if to := el.attr("href"); el.name == "a" && strings.HasPrefix(to, "/admin/forms/f1?") {
			back = to
		}
	}
	if at, err := url.Parse(back); err != nil || at.Query().Get("page") != "2" || at.Query().Get("size") != "50" {
		t.Errorf("ACT-AC13 after \"Try again\" the way back to the list is %q, want its page 2 of 50", back)
	}
}

// TestATryThatFailsAgainIsNotTriedByItself: it has its new time and reason, and its button again.
func TestATryThatFailsAgainIsNotTriedByItself(t *testing.T) { // ACT-AC13, E59
	t.Parallel()
	f, id := threeFailed(t)
	f.answers("/zz-hook", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) }) // which a later try may change
	from := time.Now().UTC().Truncate(time.Minute)
	f.v.lands(f.presses("ACT-AC13", id, 3, 3))
	if got := f.ends(id, 3); !strings.HasPrefix(got, "failed") {
		t.Fatalf("E59 the webhook is %s, want failed", got)
	}
	one := f.opens(id).lineOf(t, "ACT-AC13", 3, 3)
	when := false
	for at := from; !at.After(time.Now()); at = at.Add(time.Minute) {
		when = when || strings.Contains(one.words, atHour(at))
	}
	if !when || !strings.Contains(one.words, "503") || one.again == nil {
		t.Errorf("ACT-AC13 the line reads %q (a button: %v), want the new time and 503, and \"Try again\"", one.words, one.again != nil)
	}
	if due, _, err := f.s.DueRuns(time.Now().Add(6*time.Hour), 0); err != nil || len(due) != 0 || f.times("/zz-hook") != 2 {
		t.Errorf("E59 it was tried %d times and is to be tried again: %+v (%v); want 2, and no more by itself", f.times("/zz-hook"), due, err)
	}
	f.answers("/zz-hook", nil)
	f.v.lands(f.presses("ACT-AC13", id, 3, 3))
	if got := f.ends(id, 3); !strings.HasPrefix(got, "done") || f.times("/zz-hook") != 3 {
		t.Errorf("ACT-AC13 pressed once more it is %s after %d tries, want done after 3", got, f.times("/zz-hook"))
	}
}

// TestTryAgainPressedByTwoAndFromAnOldPageIsOneTry. Whoever comes later reads how it stands.
func TestTryAgainPressedByTwoAndFromAnOldPageIsOneTry(t *testing.T) { // ACT-AC13, E7
	t.Parallel()
	f, id := threeFailed(t)
	f.mailSays("")
	g := f.mailWaits()
	old := f.opens(id)
	to := old.lineOf(t, "E7", 2, 3).again
	if to == nil {
		t.Fatalf("E7 the email has no \"Try again\": %q", old.words)
	}
	people := []*visitor{f.v, admin(t, f.r)}
	pages := make([]answer, 4)
	var all sync.WaitGroup
	for i := range pages {
		all.Go(func() { pages[i] = people[i%2].post(to.action, to.values) })
	}
	all.Wait()
	is := func(when string, check func(l stepLine)) {
		t.Helper()
		for i, a := range pages {
			if a.status != http.StatusSeeOther && a.status != http.StatusFound || a.wentWrong() != "" {
				t.Errorf("E7 %s, press %d is answered %d to %q, and %s", when, i+1, a.status, a.to, a.wentWrong())
				continue
			}
			check(happenedOn(must(t, people[i%2].get(a.to), http.StatusOK)).lineOf(t, "E7", 2, 3))
		}
	}
	is("while it is tried", func(l stepLine) { l.isBeingTried(t, "E7") })
	g.letGo()
	if got := f.ends(id, 2); !strings.HasPrefix(got, "done") {
		t.Fatalf("E7 the email is %s, want done", got)
	}
	ended := value(t, f.s.DB(), "SELECT ended_at || tries FROM runs WHERE kind = 'email'")
	for i := range pages { // from the page they still have open
		pages[i] = people[i%2].post(to.action, to.values)
	}
	is("after it was done", func(l stepLine) {
		if !l.done || l.again != nil {
			t.Errorf("E7 whoever presses on an old page reads %q, want that it was done", l.words)
		}
	})
	if now := value(t, f.s.DB(), "SELECT ended_at || tries FROM runs WHERE kind = 'email'"); now != ended || len(f.box.Got()) != 1 {
		t.Errorf("E7 %d emails went out, and the run was %s and is %s; want one email, and nothing after it", len(f.box.Got()), ended, now)
	}
}

// notInTheInbox is what a page says of a message that is held or gone.
var notInTheInbox = regexp.MustCompile(`(?i)\b(not|no longer|isn't) in the inbox\b`)

// TestTryAgainFromAnOldPageGoesByWhatIsSoNow: what the step says now, and where the message is.
func TestTryAgainFromAnOldPageGoesByWhatIsSoNow(t *testing.T) { // ACT-AC13, E8, E10, E11
	t.Parallel()
	for name, tc := range map[string]struct {
		change func(f *followed, id string, step store.Step) error
		told   string         // which address gets it, or nobody
		says   *regexp.Regexp // the line, or else the page
		away   bool           // the message is not there to be opened
	}{
		"another address": {func(f *followed, _ string, step store.Step) error {
			step.Target = f.URL + "/zz-new"
			return f.s.SaveStep(step)
		}, "/zz-new", nil, false},
		"switched off": {func(f *followed, _ string, step store.Step) error {
			step.On = false
			return f.s.SaveStep(step)
		}, "", stepIsOff, false},
		"removed": {func(f *followed, _ string, step store.Step) error { return f.s.RemoveStep(step.ID) }, "", stepIsGone, false},
		"marked as spam": {func(f *followed, id string, _ store.Step) error {
			_, err := f.s.HoldByHand(id, "admin", store.NoLimit())
			return err
		}, "", notInTheInbox, true},
		"deleted": {func(f *followed, id string, _ store.Step) error { return f.s.DeleteSubmission(id) }, "", notInTheInbox, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f, id := threeFailed(t)
			for _, path := range []string{"/zz-slack", "/zz-new"} {
				f.answers(path, nil)
			}
			old := f.opens(id)
			old.lineOf(t, "ACT-AC13", 1, 3)
			steps, err := f.s.Steps("f1")
			if err == nil {
				err = tc.change(f, id, steps[0])
			}
			if err != nil {
				t.Fatal(err)
			}
			page := f.v.lands(f.pressesOn("ACT-AC13", old, 1, 3))
			if tc.away {
				if !tc.says.MatchString(page.words) {
					t.Errorf("ACT-AC13 of a message that was %s the page (%d, %s) says %q, want that it is not in the inbox", name, page.status, page.path, mainOf(page).words)
				}
				if page.status >= http.StatusInternalServerError {
					t.Errorf("ACT-AC13 of a message that was %s it is answered %d", name, page.status)
				}
			} else {
				f.ends(id, 1)
				one := f.opens(id).lineOf(t, "ACT-AC13", 1, 3)
				if one.done != (tc.told != "") || one.again != nil || tc.says != nil && !tc.says.MatchString(one.words) {
					t.Errorf("E8 of a step that was given %s the line reads %q (done: %v, a button: %v)", name, one.words, one.done, one.again != nil)
				}
			}
			want := map[string]int{"/zz-slack": 1, "/zz-hook": 1}
			if tc.told != "" {
				want[tc.told] = 1
			}
			for _, path := range []string{"/zz-slack", "/zz-new", "/zz-hook"} {
				if n := f.times(path); n != want[path] {
					t.Errorf("E8 %s: %s was told %d times in all, want %d", name, path, n, want[path])
				}
			}
			if waits := value(t, f.s.DB(), "SELECT count(*) FROM runs WHERE state = 'waits'"); waits != "0" {
				t.Errorf("E10 %s: %s steps wait, want none: \"Not spam\" would do them", name, waits)
			}
		})
	}
}

// TestAnAddressThatIsNotOfThisStepDoesNothing: the run of another message, the message under
// another form, one that nobody ever had, and the address opened instead of pressed.
func TestAnAddressThatIsNotOfThisStepDoesNothing(t *testing.T) { // ACT-AC13, ORG-E1
	t.Parallel()
	f, id := threeFailed(t)
	other := f.writes(url.Values{"message": {"Another one"}})
	aForm(t, f.s, "f2", "Contact")
	accepted(t, f.s, "f2", "of-f2", time.Hour, map[string]string{"message": "Hello"})
	f.answers("/zz-slack", nil)
	run := f.run(id, 1)
	before, told := value(t, f.s.DB(), "SELECT group_concat(id || state || tries) FROM runs"), f.times("/zz-slack")
	if to := f.opens(id).lineOf(t, "ACT-AC13", 1, 3).again; to == nil || !strings.HasPrefix(to.action, againAt("", "f1", id, run)) {
		t.Fatalf("ACT-AC13 \"Try again\" is sent to %+v, want %s, so this asks for no address of it", to, againAt("", "f1", id, run))
	}
	for what, path := range map[string]string{
		"the run of another message":  againAt("", "f1", other, run),
		"the message of another form": againAt("", "f2", id, run),
		"the run under another one's": againAt("", "f2", "of-f2", run),
		"a run that never was":        againAt("", "f1", id, "00000000-0000-4000-a000-000000000000"),
		"a form that never was":       againAt("", "never", id, run),
	} {
		if a := f.v.lands(f.v.post(path, nil)); a.status != http.StatusNotFound {
			t.Errorf("ORG-E1 %s is answered %d, want 404", what, a.status)
		}
	}
	if a := f.v.get(againAt("", "f1", id, run)); a.status != http.StatusNotFound && a.status != http.StatusMethodNotAllowed {
		t.Errorf("ACT-AC13 the address of the button, opened, is answered %d to %q", a.status, a.to)
	}
	if a := newVisitor(t, f.r).post(againAt("", "f1", id, run), nil); !strings.HasPrefix(a.to, "/admin/login") {
		t.Errorf("ACT-AC13 pressed by somebody who is not signed in it is answered %d to %q, want the sign-in", a.status, a.to)
	}
	if now := value(t, f.s.DB(), "SELECT group_concat(id || state || tries) FROM runs"); now != before || f.times("/zz-slack") != told {
		t.Errorf("ACT-AC13 the runs were %s and are %s, and %d went out; want nothing changed or sent", before, now, f.times("/zz-slack")-told)
	}
}

// TestTryAgainThatCanNotBeNotedSaysSo: nobody reads that it is being tried when it is not.
func TestTryAgainThatCanNotBeNotedSaysSo(t *testing.T) { // ACT-AC13, GRD-AC49
	t.Parallel()
	f, id := threeFailed(t)
	old := f.opens(id)
	old.lineOf(t, "ACT-AC13", 1, 3)
	f.sql("CREATE TRIGGER zz BEFORE UPDATE ON runs BEGIN SELECT RAISE(ABORT, 'zz-broken'); END")
	a := f.pressesOn("ACT-AC13", old, 1, 3)
	wrong, page := a.wentWrong(), f.v.lands(a)
	if wrong == "" || strings.Contains(page.words, "zz-broken") {
		t.Errorf("ACT-AC13 a press that could not be noted is answered %d to %q, then %q; want that it was not done, in our own words", a.status, a.to, mainOf(page).words)
	}
	f.sql("DROP TRIGGER zz")
	if got := f.stands(id, 1); got != "failed refused 1" || f.opens(id).lineOf(t, "ACT-AC13", 1, 3).again == nil {
		t.Errorf("ACT-AC13 the step is %s, want it as it was, with its button", got)
	}
}
