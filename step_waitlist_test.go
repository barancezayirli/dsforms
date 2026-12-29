package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// A step that puts the person of a message on a waitlist (T37 of phase 4; after-a-submit.md R11,
// AC21 and AC22, design E1, E4, E5, E10, E11, E24, E38). What time does to it is in
// step_waitlist_time_test.go, what comes in between in step_waitlist_between_test.go, the hosted
// service in hosted_step_waitlist_test.go, and its page in step_waitlist_page_test.go.

// The words of a line, as the task has them. Only "Number 41 on the list" and "Already on the
// list" are of one that is done.
const (
	alreadyOn     = "Already on the list"
	theyLeft      = "Left the list"
	noAddressThen = "No email address"
	unconfirmed   = "without a confirmation"
)

func numberOn(n int) string { return fmt.Sprintf("Number %d on the list", n) }

// toList is a step that puts people on a waitlist.
func toList(list string) store.Step {
	return store.Step{Kind: store.StepWaitlist, On: true, Target: list}
}

// putsOnList is an install whose form f1 puts people on the waitlist w1, which confirms, and on which
// p1@example.com and so on are already.
type putsOnList struct {
	*followed
	asked int // how many messages came, each from a computer of its own
}

func newListed(t *testing.T, people int, steps ...store.Step) *putsOnList {
	t.Helper()
	if steps == nil {
		steps = []store.Step{toList("w1")}
	}
	f := &putsOnList{followed: newFollowed(t)}
	f.hasList("w1", "Workshop places", people, true)
	for _, one := range steps {
		f.has(one)
	}
	return f
}

// hasList gives the install one more waitlist.
func (f *putsOnList) hasList(id, name string, people int, confirms bool) {
	f.t.Helper()
	aWaitlist(f.t, f.s, id, name, people)
	if confirms {
		f.sql("UPDATE waitlists SET confirm_subject = 'You are in', confirm_body = 'Hi {{name}}, you are number {{position}}.' WHERE id = '" + id + "'")
	}
}

// asks sends a message by somebody, and gives its id once each step was tried.
func (f *putsOnList) asks(name, email string) (id string) {
	f.t.Helper()
	return f.sends(url.Values{"name": {name}, "email": {email}, "message": {"Is there a place left?"}})
}

// sends is asks with these fields.
func (f *putsOnList) sends(fields url.Values) (id string) {
	f.t.Helper()
	const inbox = "SELECT count(*) FROM submissions WHERE is_held = 0"
	before := value(f.t, f.s.DB(), inbox)
	f.asked++
	must(f.t, writes(f.t, f.r, f.asked, "/f/f1", chrome, fields.Encode()), http.StatusFound)
	if value(f.t, f.s.DB(), inbox) == before {
		f.t.Fatal("the message is not in the inbox")
	}
	id = value(f.t, f.s.DB(), "SELECT id FROM submissions ORDER BY rowid DESC LIMIT 1")
	f.tries(id)
	return id
}

// peopleOf is who is on a waitlist, in its order: "41 ada@example.com Ada", with "left" behind who left.
func peopleOf(t *testing.T, s *store.Store, list string) (all []string) {
	t.Helper()
	entries, err := s.ListEntries(list)
	if err != nil {
		t.Fatal(err)
	}
	slices.SortFunc(entries, func(a, b store.WaitlistEntry) int { return a.Position - b.Position })
	for _, one := range entries {
		line := fmt.Sprintf("%d %s %s", one.Position, one.Email, one.Data["name"])
		if !one.LeftAt.IsZero() {
			line += " left"
		}
		all = append(all, strings.TrimSpace(line))
	}
	return all
}

// hasOn fails unless these are on a waitlist, behind the people it began with.
func (f *putsOnList) hasOn(item, list string, began int, want ...string) {
	f.t.Helper()
	all := peopleOf(f.t, f.s, list)
	if len(all) < began {
		f.t.Fatalf("%s on %s there are only %q", item, list, all)
	}
	if !slices.Equal(all[began:], want) {
		f.t.Errorf("%s on %s there are %q behind the first %d, want %q", item, list, all[began:], began, want)
	}
}

// letters are the emails that went out, as "ada@example.com: Hi Ada, you are number 41."
func (f *putsOnList) letters() (all []string) {
	f.t.Helper()
	for _, one := range f.box.Got() {
		l := one.Open(f.t)
		l.WayOut(f.t, site)
		all = append(all, one.To[0]+": "+regexp.MustCompile(`(?m)^Hi .*$`).FindString(l.Text))
	}
	return all
}

// wrote fails unless these emails went out, and no other.
func (f *putsOnList) wrote(item string, want ...string) {
	f.t.Helper()
	if got := f.letters(); !slices.Equal(got, want) {
		f.t.Errorf("%s the emails are %q, want %q", item, got, want)
	}
}

// theLine fails unless the nth step of a message ended so ("done", "left_out" or "failed"), and its
// line says it: with the words, with the sign of one that is done, and with "Try again" where it failed.
func (f *putsOnList) theLine(item, message string, n, of int, state, words string) {
	f.t.Helper()
	if got := f.stands(message, n); !strings.HasPrefix(got, state+" ") {
		f.t.Errorf("%s the step is %q, want it %s", item, got, state)
	}
	one := f.opens(message).lineOf(f.t, item, n, of)
	if !strings.Contains(one.words, words) || one.done != (state == "done") || (one.again != nil) != (state == "failed") {
		f.t.Errorf("%s the line reads %q (done: %v, \"Try again\": %v), want %q of one that is %s", item, one.words, one.done, one.again != nil, words, state)
	}
}

// TestAMessagePutsItsPersonOnTheWaitlist, at the end, with the name and the address, however it was
// let in. They get the confirmation of that list with their number, and the message says it too.
func TestAMessagePutsItsPersonOnTheWaitlist(t *testing.T) { // ACT-AC21, ACT-R11, E1, E24
	t.Parallel()
	for way, comes := range map[string]func(f *putsOnList) string{
		"on arrival": func(f *putsOnList) string { return f.asks("Ada Lovelace", "ada@example.com") },
		"after \"Not spam\"": func(f *putsOnList) string {
			held(f.t, f.s, "f1", "m1", time.Minute, map[string]string{"name": "Ada Lovelace", "email": "ada@example.com", "message": "look"})
			f.hasOn("E1 while it is held,", "w1", 40)
			f.v.lands(f.v.post("/admin/quarantine/m1/restore", nil))
			f.ends("m1", 1)
			return "m1"
		},
	} {
		t.Run(way, func(t *testing.T) {
			t.Parallel()
			f := newListed(t, 40)
			id := comes(f)
			f.hasOn("ACT-AC21", "w1", 40, "41 ada@example.com Ada Lovelace")
			f.wrote("ACT-AC21", "ada@example.com: Hi Ada Lovelace, you are number 41.")
			f.theLine("ACT-AC21", id, 1, 1, "done", numberOn(41))
			if says := f.opens(id).lines[0].words; strings.Contains(says, unconfirmed) || strings.Contains(says, alreadyOn) {
				t.Errorf("ACT-AC21 the line reads %q, and there was a confirmation", says)
			}
			page := must(t, f.v.get("/admin/waitlists/w1?page=2"), http.StatusOK)
			if !strings.Contains(page.words, "ada@example.com") || !strings.Contains(page.words, "Ada Lovelace") {
				t.Errorf("ACT-AC21 the page of the list has not both the name and the address: %.600q", mainOf(page).words)
			}
		})
	}
}

// TestALineSaysWhereThePersonIs: on the waitlist, whether this step put them there or they were on it.
func TestALineSaysWhereThePersonIs(t *testing.T) { // ACT-AC21, ACT-AC22, ACT-R6 (lead, 2026-12-28)
	t.Parallel()
	f := newListed(t, 2)
	f.hasList("quiet", "Autumn", 0, false)
	f.has(toList("quiet"))
	id := f.asks("Ada", "ada@example.com")
	again := f.asks("Ada", "ada@example.com")
	for _, one := range []struct {
		message string
		n       int
		words   string
	}{{id, 1, numberOn(3)}, {id, 2, numberOn(1)}, {again, 1, alreadyOn}, {again, 2, alreadyOn}} {
		if line := f.opens(one.message).lineOf(t, "ACT-R6", one.n, 2); !line.done || !strings.HasPrefix(line.words, "On the waitlist") || !strings.Contains(line.words, one.words) {
			t.Errorf("ACT-R6 the line reads %q (done: %v), want \"On the waitlist\" and %q", line.words, line.done, one.words)
		}
	}
}

// TestAStepDoesWhatItSaysNow, also where it was given another list between two tries: the person is on
// both, with the confirmation of the one that the step has now.
func TestAStepDoesWhatItSaysNow(t *testing.T) { // ACT-AC21, E8 (lead, 2026-12-28)
	t.Parallel()
	f := newListed(t, 0)
	f.hasList("w2", "Autumn", 1, true)
	f.mailSays("451 zz-later")
	id := f.asks("Ada", "ada@example.com")
	f.sql("UPDATE runs SET state = 'failed', why = 'tries', tries = 5, not_before = ''", "UPDATE steps SET target = 'w2'")
	f.mailSays("")
	_ = f.v.lands(f.v.post(againAt("", "f1", id, f.run(id, 1)), nil))
	f.ends(id, 1)
	f.hasOn("E8", "w1", 0, "1 ada@example.com Ada")
	f.hasOn("E8", "w2", 1, "2 ada@example.com Ada")
	f.wrote("E8", "ada@example.com: Hi Ada, you are number 2.")
	f.theLine("E8", id, 1, 1, "done", numberOn(2))
}

// TestAListWithoutAConfirmationSendsNone, and nobody is told of one that is missing.
func TestAListWithoutAConfirmationSendsNone(t *testing.T) { // ACT-AC21, default
	t.Parallel()
	f := newListed(t, 0, toList("quiet"))
	f.hasList("quiet", "Spring open day", 2, false)
	id := f.asks("Ada", "ada@example.com")
	f.hasOn("ACT-AC21", "quiet", 2, "3 ada@example.com Ada")
	f.wrote("ACT-AC21 of a list that confirms nothing")
	f.theLine("ACT-AC21", id, 1, 1, "done", numberOn(3))
	if says := f.opens(id).lines[0].words; regexp.MustCompile(`(?i)confirm|e-?mail`).MatchString(says) {
		t.Errorf("ACT-AC21 the list has no confirmation, and the line reads %q", says)
	}
}

// TestAnInstallWithoutAMailServerStillHasItsPeople: as with a sign-up, nothing is sent, now or later.
func TestAnInstallWithoutAMailServerStillHasItsPeople(t *testing.T) { // ACT-R11, default
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Quote request")
	if err := s.CreateWaitlist(store.Waitlist{ID: "w1", Name: "Workshop places", ConfirmSubject: "You are in", ConfirmBody: "Thank you."}); err != nil {
		t.Fatal(err)
	}
	ofSteps(t, s, "f1", "waitlist w1")
	must(t, writes(t, r, 1, "/f/f1", chrome, "name=Ada&email=ada@example.com&message=A+place%3F"), http.StatusFound)
	id := value(t, s.DB(), "SELECT id FROM submissions")
	support.Comes(t, "the step to end", func() (any, bool) {
		is := value(t, s.DB(), "SELECT state FROM runs")
		return is, is != "waits"
	})
	if got := peopleOf(t, s, "w1"); !slices.Equal(got, []string{"1 ada@example.com Ada"}) {
		t.Errorf("ACT-R11 on the list there are %q, want Ada", got)
	}
	one := happenedOn(mainOf(must(t, admin(t, r).get("/admin/forms/f1/submissions/"+id), http.StatusOK))).lineOf(t, "ACT-R11", 1, 1)
	if !one.done || !strings.Contains(one.words, numberOn(1)) || !strings.Contains(one.words, unconfirmed) {
		t.Errorf("ACT-R11 the line reads %q (done: %v), want the number, and that it was without a confirmation", one.words, one.done)
	}
	if n := value(t, s.DB(), owedNow); n != "0" {
		t.Errorf("ACT-R11 %s confirmations are owed, and there is nobody who sends them", n)
	}
}

// everythingOf is all that a waitlist knows of its people, as it is stored.
func everythingOf(t *testing.T, s *store.Store, list string) string {
	t.Helper()
	return value(t, s.DB(), `SELECT coalesce(group_concat(json_array(at, id, email, data, ip, created_at, left_at, waits_until, confirm_owed), char(10)), '')
		FROM (SELECT rowid AS at, * FROM waitlist_entries WHERE waitlist_id = ? ORDER BY rowid)`, list)
}

// TestWhoIsOnTheWaitlistStaysAsTheyAre: the number, the name and what the list knows of them. No
// second confirmation goes out, in whatever capitals they write, and however often.
func TestWhoIsOnTheWaitlistStaysAsTheyAre(t *testing.T) { // ACT-AC22, E24
	t.Parallel()
	f := newListed(t, 5)
	f.sql(`UPDATE waitlist_entries SET data = '{"name":"Ada","city":"Leeds"}', ip = '2001:db8::7' WHERE id = 'w1-3'`)
	before := everythingOf(t, f.s, "w1")
	for _, email := range []string{"p3@example.com", "P3@Example.COM", "p3@example.com"} {
		id := f.asks("Somebody Else", email)
		f.theLine("ACT-AC22 "+email, id, 1, 1, "done", alreadyOn)
		if now := everythingOf(t, f.s, "w1"); now != before {
			t.Fatalf("ACT-AC22 after a message of %s the list is\n%s\nwas\n%s", email, now, before)
		}
	}
	f.wrote("ACT-AC22 to who was on it")
}

// TestWhoLeftTheWaitlistIsNotPutBack by a message, in whatever capitals it has their address, also
// once the owner removed them. They get no email, and trying it again changes nothing.
func TestWhoLeftTheWaitlistIsNotPutBack(t *testing.T) { // ACT-AC22, E24, E38
	t.Parallel()
	for how, removed := range map[string]bool{"left": false, "left, then removed by the owner": true} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			f := newListed(t, 3)
			leavesByMail(t, "E38", f.r, leaveLink(t, f.s, "w1", "p2@example.com"))
			if removed {
				f.v.lands(f.v.post("/admin/waitlists/w1/entries/w1-2/delete", nil))
				f.hasOn("ACT-AC22 after the owner removed them,", "w1", 1, "2 p3@example.com")
			}
			before := everythingOf(t, f.s, "w1")
			stays := func(when string) {
				t.Helper()
				if now := everythingOf(t, f.s, "w1"); now != before {
					t.Fatalf("ACT-AC22 %s the list is\n%s\nwas\n%s", when, now, before)
				}
				isOut(t, "E38 "+when, f.s, "w1", "p2@example.com", true)
				f.wrote("E38 " + when + ", to who left")
			}
			for _, email := range []string{"p2@example.com", "P2@EXAMPLE.com"} {
				id := f.asks("Ben", email)
				f.theLine("ACT-AC22 "+email, id, 1, 1, "left_out", theyLeft)
				stays("after a message of " + email)

				// A button of a page that is open since before, or a second program at the same data.
				if a := f.v.lands(f.v.post(againAt("", "f1", id, f.run(id, 1)), nil)); !strings.Contains(a.words, "Nothing was sent") {
					t.Errorf("ACT-AC22 \"Try again\" where there is none is answered %.300q", mainOf(a).words)
				}
				f.ends(id, 1)
				stays("after \"Try again\" where there is none")
				f.sql("UPDATE runs SET state = 'failed', why = 'tries', tries = 5 WHERE submission_id = '" + id + "'")
				f.v.lands(f.presses("ACT-AC22", id, 1, 1))
				f.ends(id, 1)
				f.theLine("ACT-AC22 after \"Try again\"", id, 1, 1, "left_out", theyLeft)
				stays("after \"Try again\"")
			}
		})
	}
}

// TestWhoTheOwnerRemovedJoinsAnew: they did not leave by themselves.
func TestWhoTheOwnerRemovedJoinsAnew(t *testing.T) { // ACT-AC22, default
	t.Parallel()
	f := newListed(t, 3)
	f.v.lands(f.v.post("/admin/waitlists/w1/entries/w1-1/delete", nil))
	id := f.asks("Ada", "p1@example.com")
	f.hasOn("ACT-AC22", "w1", 0, "1 p2@example.com", "2 p3@example.com", "3 p1@example.com Ada")
	f.wrote("ACT-AC22", "p1@example.com: Hi Ada, you are number 3.")
	f.theLine("ACT-AC22", id, 1, 1, "done", numberOn(3))
}

// TestAnAddressIsTakenAsTheWaitlistItselfTakesIt: who could sign up there with it is on the list by
// a message too, with the same address, and nobody else is.
func TestAnAddressIsTakenAsTheWaitlistItselfTakesIt(t *testing.T) { // ACT-R11, E24
	t.Parallel()
	f := newListed(t, 0)
	f.hasList("itself", "Workshop places", 0, false)
	taken, refused, n := 0, 0, 0
	for what, email := range map[string]string{
		"an address":                    "plain@example.com",
		"blanks beside it":              "  blanks@example.com \t",
		"the dot of a whole name":       "dot@example.com.",
		"with a name":                   "Ada <named@example.com>",
		"no text":                       "",
		"blanks":                        " \t ",
		"no address":                    "call me",
		"no server":                     "ada@",
		"two":                           "one@example.com, two@example.com",
		"a character nobody sees":       "unse\u200ben@example.com",
		"one that turns the direction":  "turn\u202eed@example.com",
		"quotes that hold another":      `"other@example.com"@example.com`,
		"a line break before a header":  "ada@example.com\r\nBcc: other@example.com",
		"one with markup":               "<b>ada</b>@example.com",
		"a name in quotes, two signs @": `"a@b" <inner@example.com>`,
	} {
		n++
		a := writes(t, f.r, n, "/w/itself", asJSON, url.Values{"email": {email}}.Encode())
		want := []string{}
		if a.status == http.StatusOK {
			want = append(want, value(t, f.s.DB(), "SELECT email FROM waitlist_entries WHERE waitlist_id = 'itself' ORDER BY rowid DESC LIMIT 1"))
			taken++
		} else {
			refused++
		}
		id := fmt.Sprint("m", n)
		held(t, f.s, "f1", id, time.Minute, map[string]string{"name": "Ada", "email": email, "message": "A place?"})
		f.v.lands(f.v.post("/admin/quarantine/"+id+"/restore", nil))
		f.ends(id, 1)
		got := []string{}
		if email := value(t, f.s.DB(), "SELECT coalesce(max(email), '') FROM waitlist_entries WHERE waitlist_id = 'w1'"); email != "" {
			got = append(got, email)
		}
		if !slices.Equal(got, want) {
			t.Errorf("ACT-R11 %s: a message puts %q on the list, and signing up there %q", what, got, want)
		}
		if a.status == http.StatusOK {
			f.theLine("ACT-R11 "+what, id, 1, 1, "done", numberOn(1))
		} else {
			f.theLine("ACT-R11 "+what, id, 1, 1, "left_out", noAddressThen)
		}
		f.sql("DELETE FROM waitlist_entries WHERE waitlist_id = 'w1'")
	}
	if taken < 3 || refused < 5 {
		t.Errorf("the list itself takes %d and refuses %d, so this shows little", taken, refused)
	}
	id := f.sends(url.Values{"name": {"Ada"}, "message": {"write to ada@example.com"}})
	f.theLine("ACT-R11 without the field", id, 1, 1, "left_out", noAddressThen)
	f.hasOn("ACT-R11 without the field", "w1", 0)
	if got := len(f.box.Got()); got != taken {
		t.Errorf("ACT-R11 %d confirmations went out, want one for each of the %d who were taken", got, taken)
	}
}

// TestAStepWhoseWaitlistIsGoneTakesNoOther. It fails at once: no try would change it.
func TestAStepWhoseWaitlistIsGoneTakesNoOther(t *testing.T) { // ACT-R11, default
	t.Parallel()
	f := newListed(t, 2)
	f.hasList("other", "Spring open day", 2, true)
	f.v.lands(f.v.post("/admin/waitlists/w1/delete", nil))
	if got := flow(t, f.s, "f1"); got != "waitlist w1" {
		t.Errorf("ACT-R11 once the list is deleted the steps are %q, want them as they were", got)
	}
	id := f.asks("Ada", "ada@example.com")
	if got := f.stands(id, 1); !strings.HasPrefix(got, "failed ") || !strings.HasSuffix(got, " 1") {
		t.Errorf("ACT-R11 a step whose list is gone is %q, want that it failed at the first try", got)
	}
	f.theLine("ACT-R11", id, 1, 1, "failed", "")
	if says := f.opens(id).lines[0].words; !stepIsGone.MatchString(says) || strings.Contains(says, "Spring") || strings.Contains(says, "No longer a step") {
		t.Errorf("ACT-R11 the line reads %q, want that the waitlist is gone", says)
	}
	f.hasOn("ACT-R11", "other", 2)
	f.wrote("ACT-R11 of a list that is gone")
}

// TestTwoStepsPutThePersonOnTwoWaitlists, with a confirmation of each. A second step for the same
// list finds them there.
func TestTwoStepsPutThePersonOnTwoWaitlists(t *testing.T) { // ACT-R11, D10, default
	t.Parallel()
	f := newListed(t, 4, toList("w1"), toList("w2"), toList("w1"))
	f.hasList("w2", "Spring open day", 7, true)
	id := f.asks("Ada", "ada@example.com")
	f.hasOn("ACT-R11", "w1", 4, "5 ada@example.com Ada")
	f.hasOn("ACT-R11", "w2", 7, "8 ada@example.com Ada")
	f.wrote("ACT-R11", "ada@example.com: Hi Ada, you are number 5.", "ada@example.com: Hi Ada, you are number 8.")
	f.theLine("ACT-R11", id, 1, 3, "done", numberOn(5))
	f.theLine("ACT-R11", id, 2, 3, "done", numberOn(8))
	f.theLine("D10", id, 3, 3, "done", alreadyOn)
}

// TestWhoJoinedStaysWhateverBecomesOfTheMessage: it is marked as spam and given back, twice, and
// then deleted. Nothing is done a second time.
func TestWhoJoinedStaysWhateverBecomesOfTheMessage(t *testing.T) { // ACT-R11, E10, E11, default
	t.Parallel()
	f := newListed(t, 1)
	id := f.asks("Ada", "ada@example.com")
	before, stood := everythingOf(t, f.s, "w1"), f.stands(id, 1)
	stays := func(when string) {
		t.Helper()
		if now := everythingOf(t, f.s, "w1"); now != before {
			t.Errorf("%s the list is\n%s\nwas\n%s", when, now, before)
		}
		f.wrote(when, "ada@example.com: Hi Ada, you are number 2.")
	}
	for range 2 {
		f.isSpam(id)
		stays("E10 while the message is spam")
		f.v.lands(f.v.post("/admin/quarantine/"+id+"/restore", nil))
		// A message that comes after it, whose step has ended: whatever was begun before has too.
		f.sql("UPDATE steps SET is_on = 0")
		f.has(f.to(store.StepWebhook, "/zz-after"))
		f.ends(f.asks("Ben", "ben@example.com"), 1)
		f.sql("DELETE FROM steps WHERE kind = 'webhook'", "UPDATE steps SET is_on = 1")
		if now := f.stands(id, 1); now != stood {
			t.Errorf("E10 after \"Not spam\" the step is %q, was %q", now, stood)
		}
		stays("E10 after \"Not spam\"")
	}
	f.v.lands(f.v.post("/admin/submissions/"+id+"/delete", nil))
	if n := value(t, f.s.DB(), "SELECT count(*) FROM submissions WHERE id = ?", id); n != "0" {
		t.Fatal("the message is still there")
	}
	stays("E11 once the message is deleted")
}

// TestTheVisitorIsToldNothingOfTheWaitlist: a page or a script is answered the same whether they are
// new to it, on it, or left it, and whether there is such a step at all. The list's own page is for
// who signs up on it.
func TestTheVisitorIsToldNothingOfTheWaitlist(t *testing.T) { // ACT-AC21, ACT-R11, default
	t.Parallel()
	f := newListed(t, 3)
	f.sql("UPDATE waitlists SET redirect = 'https://list.example/zz-joined'")
	aForm(t, f.s, "plain", "Quote request")
	leavesByMail(t, "E38", f.r, leaveLink(t, f.s, "w1", "p2@example.com"))
	for _, landing := range []string{"", "https://shop.example/thanks"} {
		f.sql("UPDATE forms SET redirect = '" + landing + "'")
		for _, accept := range []string{chrome, asJSON} {
			said := map[string]string{}
			n := 0
			for who, at := range map[string][2]string{"without such a step": {"plain", "new@example.com"}, "new": {"f1", fmt.Sprintf("new-%d-%d@example.com", len(landing), len(accept))},
				"on it": {"f1", "p1@example.com"}, "left": {"f1", "p2@example.com"}, "without an address": {"f1", ""}} {
				n++
				a := writes(t, f.r, 100*n+len(landing)+len(accept), "/f/"+at[0], accept, url.Values{"name": {"Ada"}, "email": {at[1]}, "message": {"A place?"}}.Encode())
				head, err := json.Marshal([]any{a.status, a.to, a.header.Get("Content-Type"), a.body})
				if err != nil {
					t.Fatal(err)
				}
				said[who] = strings.ReplaceAll(string(head), "/f/"+at[0], "/f/")
				if regexp.MustCompile(`(?i)position|waitlist|zz-joined|on the list|already`).MatchString(said[who]) {
					t.Errorf("ACT-AC21 a visitor who is %s is answered %s", who, said[who])
				}
			}
			for who, is := range said {
				if want := said["without such a step"]; is != want {
					t.Errorf("ACT-R11 a visitor who is %s is answered\n%s\nand without such a step\n%s", who, is, want)
				}
			}
		}
	}
}
