package main

import (
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/store"
)

// What an organization is told of its plan is so, however it came to be: with the month full,
// with a plan that could not be read for a moment, given back by hand, and asked again (T10 of
// phase 2), in the one box of every limit (T12). What the box says of a day, a month and a
// name is tested in internal/handler, and its look in e2e.

// waitFor is the title of the box that says that so many wait.
func waitFor(n int, what string) string {
	if n == 1 {
		return "1 " + what + " waits"
	}
	return fmt.Sprintf("%d %ss are waiting", n, what)
}

const (
	hiddenTitle = "Text and sender are hidden"
	hiddenWhy   = "It was kept this way to stay within your plan." // what an agent is told
	hiddenGoes  = `"Not spam" moves it to the inbox if a place is left this month. If not, it waits.`
	notHeld     = "That submission is no longer held."
)

// movesBack is what the panel promises of "Not spam".
var movesBack = regexp.MustCompile(`(?i)\bRestoring moves this submission back into\b`)

var markOf = regexp.MustCompile(`href="#(ph-[a-z0-9-]+)"`)

// notice is the one notice of a page with these words in it. Its mark has to be among the
// pictures the page carries: one that is not is drawn as nothing, and nobody is told.
func notice(t *testing.T, a answer, words string) answer {
	t.Helper()
	for _, at := range noticeAt.FindAllStringIndex(a.body, -1) {
		if one, _ := block(piece(a, "", a.body[at[0]:]), "the notice", noticeAt); strings.Contains(plainly(one).words, words) {
			if mark := markOf.FindStringSubmatch(one.body); mark == nil || !strings.Contains(a.body, `id="`+mark[1]+`"`) {
				t.Errorf("%s has no picture for the mark %q of the notice %q", a.path, mark, words)
			}
			return one
		}
	}
	t.Errorf("%s has no notice that says %q, but %q", a.path, words, notices(a))
	return answer{}
}

// messagesWait begins a box about messages that wait, none of which is deleted soon.
var messagesWait = regexp.MustCompile(`^\s*[\d,]+ messages?(?: and [\d,]+ sign-ups?)? (?:are waiting|waits)\b(?: [^f]|$)`)

// ofWaiting fails when a notice that something waits has the tick of something done: a box
// about messages has an inbox, and any other a clock (plan.usage.over, limit.waiting).
func ofWaiting(t *testing.T, one answer) {
	t.Helper()
	want := "#ph-clock"
	if messagesWait.MatchString(one.words) {
		want = "#ph-tray"
	}
	if strings.Contains(one.body, "#ph-check") || !strings.Contains(one.body, want) {
		t.Errorf("limit.waiting %q has not %s but another mark: %.300q", one.words, want, one.body)
	}
}

// keptUntil is the day on which the first of those that wait in Acme goes.
func (h *hosted) keptUntil() (day string) {
	h.t.Helper()
	h.in(h.acme, func(s *store.Store) {
		first, err := time.Parse(time.DateOnly, value(h.t, s.DB(), "SELECT coalesce(date(min(waits_until)), '') FROM submissions WHERE is_held = 2"))
		if err != nil {
			h.t.Fatalf("nothing waits: %v", err)
		}
		day = first.Format("January 2")
	})
	return day
}

// unread does something while the main database answers who asks for what, and nothing after:
// the plan is what can't be read.
func (h *hosted) unread(do func()) {
	h.t.Helper()
	h.sendsNoMore(h.acme) // or it takes the one question that is answered
	if asked := dbfail.Watch(h.t, h.main.DB()).During(func(at int) bool { return at > 1 }, func() { do(); h.settled() }); asked < 2 {
		h.t.Errorf("the main database was asked %d times, so nobody asked what the plan allows", asked)
	}
}

// TestHowManyWaitIsSaidWithoutAReasonThatMayNotBeSo: the page of a form and of a waitlist say
// the same whichever way one came to wait.
func TestHowManyWaitIsSaidWithoutAReasonThatMayNotBeSo(t *testing.T) { // ORG-AC19, ORG-R13, ORG-R14, E4
	t.Parallel()
	for way, comes := range map[string]func(t *testing.T, h *hosted, ada *visitor){
		"with the month full": func(t *testing.T, h *hosted, _ *visitor) {
			h.allows(plan.Change{Messages: number(0)})
			thanked(t, "a message", writes(t, h, 0, "/f/zz-acme-f", chrome, "message=zz-one"))
			thanked(t, "a sign-up", writes(t, h, 1, "/w/zz-acme-w", chrome, "email=zz-one@example.org"))
		},
		"with room, and a plan that could not be read": func(t *testing.T, h *hosted, _ *visitor) {
			h.allows(plan.Change{Messages: number(1000)})
			h.unread(func() { writes(t, h, 0, "/f/zz-acme-f", chrome, "message=zz-one") })
			h.unread(func() { writes(t, h, 1, "/w/zz-acme-w", chrome, "email=zz-one@example.org") })
		},
		"given back": func(t *testing.T, h *hosted, ada *visitor) {
			h.allows(plan.Change{Messages: number(0)})
			ada.lands(must(t, ada.post(ada.root+"/admin/quarantine/zz-acme-h1/restore", nil), http.StatusSeeOther)) // what is said of it is said once
			thanked(t, "a sign-up", writes(t, h, 1, "/w/zz-acme-w", chrome, "email=zz-one@example.org"))
		},
	} {
		t.Run(way, func(t *testing.T) {
			t.Parallel()
			h := theService(t, nil)
			ada := h.as(h.ada, h.acme)
			lists := []struct{ at, what string }{{"/admin/forms/zz-acme-f", "message"}, {"/admin/waitlists/zz-acme-w", "sign-up"}}
			for _, one := range lists {
				if words := withoutUnread(must(t, ada.get(ada.root+one.at), http.StatusOK)); aboutLimits.MatchString(words) {
					t.Fatalf("ORG-AC19 nothing waits, and %s speaks of %q", one.at, aboutLimits.FindString(words))
				}
			}
			comes(t, h, ada)
			for _, one := range lists {
				a := must(t, ada.get(ada.root+one.at), http.StatusOK)
				line := notice(t, a, waitFor(1, one.what))
				ofWaiting(t, line)
				if way == "with room, and a plan that could not be read" {
					line.saysNone(t, "ORG-R13 the month has room", " used its ")
				}
				if left := aboutLimits.FindString(strings.Replace(withoutUnread(a), line.words, "", 1)); left != "" {
					t.Errorf("ORG-AC19 beside that %s speaks of %q", one.at, left)
				}
			}
		})
	}
}

// TestTheWaitlistSaysHowManyWait to each role, also where nobody is on it, and nothing else of
// them; one for which none do says nothing.
func TestTheWaitlistSaysHowManyWait(t *testing.T) { // ORG-D3, ORG-R13, E7, limit.waiting.waitlist
	t.Parallel()
	h := theService(t, nil)
	h.addsWaitlist(h.acme, store.Waitlist{ID: "zz-other", Name: "Another"})
	h.addsWaitlist(h.acme, store.Waitlist{ID: "zz-fresh", Name: "A fresh one"})
	h.puts() // one for the waitlist that has two people
	h.stores(func(s *store.Store, a store.Allowance) error {
		for n := range 7 {
			if _, err := s.TakeEntry(store.WaitlistEntry{ID: fmt.Sprint("qq-w-", n), WaitlistID: "zz-fresh", Email: fmt.Sprintf("qq-%d@waits.example", n)}, a); err != nil {
				return err
			}
		}
		return nil
	})
	mia := h.as(h.mia, h.acme)
	for _, role := range []roles.Role{roles.Owner, roles.Admin, roles.Member} {
		h.becomes(h.mia, h.acme, role)
		for list, n := range map[string]int{"zz-acme-w": 1, "zz-fresh": 7} {
			a := must(t, mia.get(mia.root+"/admin/waitlists/"+list), http.StatusOK)
			ofWaiting(t, notice(t, a, waitFor(n, "sign-up")))
			if found := keptBack.FindString(a.body); found != "" {
				t.Errorf("ORG-D3 the page of %s shows %s %q", list, role, found)
			}
		}
		if words := mainOf(must(t, mia.get(mia.root+"/admin/waitlists/zz-other"), http.StatusOK)).words; aboutLimits.MatchString(words) {
			t.Errorf("ORG-D3 none wait for the other waitlist, and its page speaks of %q", aboutLimits.FindString(words))
		}
	}
	h.settled()
	h.in(h.acme, func(s *store.Store) {
		var a answer
		looked := 0
		dbfail.Watch(t, s.DB()).Each(t, func() { a = mia.get(mia.root + "/admin/waitlists/zz-fresh") }, func(refused string) {
			looked++
			if a.status == http.StatusOK && !strings.Contains(a.words, waitFor(7, "sign-up")) && !strings.Contains(a.words, notAll) {
				t.Errorf("ORG-D3 %s the page of the waitlist says nothing of those that wait, nor that something is missing: %q", refused, mainOf(a).words)
			}
		})
		if looked < 3 {
			t.Errorf("%d queries were refused, so this tests little", looked)
		}
	})
}

// TestTheOpenMessagePromisesWhatNotSpamDoes: what the panel says before the button is pressed
// is what happens when it is, with room, with the month full, and with a plan that can't be
// read when it is opened.
func TestTheOpenMessagePromisesWhatNotSpamDoes(t *testing.T) { // ORG-AC21, ORG-R14, E8, E15
	t.Parallel()
	for when, room := range map[string]int{"with room": 100, "with the month full": 0} {
		for _, id := range []string{"zz-lead-1", "zz-by-hand", "dim-1"} { // each with data of its own: a sweep is long
			t.Run(when+", "+id, func(t *testing.T) {
				t.Parallel()
				h, _, _ := goesOut(t, room)
				h.holdsFor(1)
				h.hides()
				h.in(h.acme, func(s *store.Store) { // was let in, and held by hand: it is counted already
					if _, err := s.TakeSubmission(store.Submission{ID: "zz-by-hand", FormID: "f1", RawData: `{"message":"zz-by-hand."}`}, store.Allow(time.Now(), 1000, 0, 14)); err != nil {
						t.Fatal(err)
					}
					if _, err := s.HoldByHand("zz-by-hand", "ada", store.Allow(time.Now(), 1000, 0, 14)); err != nil {
						t.Fatal(err)
					}
					// It is held alone: each more in the list beside it asks more, which is refused in turn.
					if _, err := s.DB().Exec("DELETE FROM submissions WHERE is_held = 1 AND id <> ?", id); err != nil {
						t.Fatal(err)
					}
				})
				ada := h.as(h.ada, h.acme)
				h.settled()
				session := ada.cookie("formward_session")
				q := dbfail.Watch(t, h.main.DB())
				at := ada.root + "/admin/quarantine?sel=" + id
				hidden := id == "dim-1"
				goesIn := room > 0 || id == "zz-by-hand"
				check := func(where string, a answer) {
					t.Helper()
					promises := movesBack.MatchString(a.words)
					if promises && (hidden || !goesIn) {
						t.Errorf("ORG-AC21 %s, %s of %s promises that it goes back to its form as unread: %q", when, where, id, a.words)
					}
					if hidden && (!strings.Contains(a.words, hiddenTitle) || !strings.Contains(a.words, hiddenGoes)) {
						t.Errorf("E8 %s, %s of a hidden one says %q", when, where, a.words)
					}
				}
				panel := must(t, opened(ada, at), http.StatusOK)
				check("the panel", panel)
				check("the page", mainOf(must(t, ada.get(at), http.StatusOK)))
				if room > 0 && !hidden && !movesBack.MatchString(panel.words) {
					t.Errorf("GRD-D18 with room the panel of %s does not say what \"Not spam\" does: %q", id, panel.words)
				}
				if !goesIn { // a plan that can't be read must not make it promise more
					var a answer
					looked := 0
					q.Each(t, func() {
						ada.hold("formward_session", session)
						a = opened(ada, at)
						h.settled()
					}, func(refused string) {
						if a.status == http.StatusOK {
							looked++
							check("the panel "+refused, a)
						}
					})
					if looked == 0 {
						t.Error("the panel is never shown when the plan alone can't be read, so this tests nothing")
					}
				}
				ada.hold("formward_session", session)
				must(t, ada.post(ada.root+"/admin/quarantine/"+id+"/restore", nil), http.StatusSeeOther)
				if is, want := h.at(id), map[bool]string{true: "in", false: "waits"}[goesIn]; is != want {
					t.Errorf("ORG-AC21 %s, given back %s is: %s, want: %s", when, id, is, want)
				}
			})
		}
	}
}

// TestNotSpamSaysHowManyWaitAndUntilWhen, for each number that finds a place and that does not.
func TestNotSpamSaysHowManyWaitAndUntilWhen(t *testing.T) { // ORG-AC21, ORG-AC23, ORG-R14, limit.release.one, limit.release.many
	t.Parallel()
	for _, tc := range []struct {
		picked, places int
		says           string // UNTIL is the day
	}{
		{1, 0, `^(?:This message waits|1 message waits) for room\b.* kept until UNTIL\b`},
		{3, 0, `^3 messages wait for room\b.* kept until UNTIL\b`},
		{2, 1, `^1 message moved to the inbox, 1 waits for room\b.* kept until UNTIL\b`},
		{5, 2, `^2 messages moved to the inbox, 3 wait for room\b.* kept until UNTIL\b`},
	} {
		t.Run(fmt.Sprintf("%d with %d places", tc.picked, tc.places), func(t *testing.T) {
			t.Parallel()
			h, _, _ := goesOut(t, tc.places)
			leads := h.holdsFor(tc.picked)
			ada := h.as(h.ada, h.acme)
			look := func(how string, a answer) {
				t.Helper()
				page := ada.lands(must(t, a, http.StatusSeeOther))
				if words := notices(page); !regexp.MustCompile(strings.ReplaceAll(tc.says, "UNTIL", h.keptUntil())).MatchString(words) {
					t.Errorf("ORG-AC21 %s: the page says %q, and the first is kept until %s; want %s", how, words, h.keptUntil(), tc.says)
				}
				box := notice(t, page, "wait")
				ofWaiting(t, box)
				box.asksUs(t, "limit.release", true)
				if tc.places == 0 { // as drawn: where some went in, the box names no organization
					box.saysAll(t, "limit.release", "Acme zz-acme")
				}
				if n := strings.Count(notices(page), "|"); n > 0 {
					t.Errorf("ORG-AC21 %s: beside that box there are %d more", how, n)
				}
			}
			if tc.picked == 1 {
				look("pressed", ada.post(ada.root+"/admin/quarantine/"+leads[0]+"/restore", nil))
				h.in(h.acme, func(s *store.Store) {
					if _, err := s.DB().Exec("UPDATE submissions SET is_held = 1, waits_until = '', held_at = created_at WHERE id = 'zz-lead-1'"); err != nil {
						t.Fatal(err)
					}
				})
			}
			look("picked", ada.post(ada.root+"/admin/quarantine/picked", url.Values{"do": {"restore"}, "ids": leads}))
		})
	}
}

// TestAskedAgainItSaysOnlyThatItIsNotHeld: of one that waits, that was deleted and that never
// was the same is said, and nothing of where it is; an install goes on saying what it knows.
func TestAskedAgainItSaysOnlyThatItIsNotHeld(t *testing.T) { // ORG-AC19, ORG-AC21, ORG-R18, E7
	t.Parallel()
	h, _, _ := goesOut(t, 1)
	leads := h.holdsFor(3)
	ada := h.as(h.ada, h.acme)
	press := func(id string) string {
		t.Helper()
		return notices(ada.lands(must(t, ada.post(ada.root+"/admin/quarantine/"+id+"/restore", nil), http.StatusSeeOther)))
	}
	press(leads[0])
	press(leads[1])
	must(t, ada.post(ada.root+"/admin/quarantine/delete", url.Values{"ids": {leads[2]}}), http.StatusSeeOther)
	for id, want := range map[string]string{leads[0]: "in", leads[1]: "waits", leads[2]: "gone", "zz-never": "gone"} {
		if is := h.at(id); is != want {
			t.Fatalf("%s is: %s, want: %s", id, is, want)
		}
		if words := press(id); words != notHeld && (want != "in" || !strings.Contains(words, "it is in the inbox")) {
			t.Errorf("ORG-AC21 \"Not spam\" on one that is: %s, says %q; want %q", want, words, notHeld)
		}
		for _, do := range []string{"restore", "delete"} {
			if words := notices(ada.lands(ada.post(ada.root+"/admin/quarantine/picked", url.Values{"do": {do}, "ids": {id}}))); words != notHeld {
				t.Errorf("ORG-AC21 %s, ticked, on one that is: %s, says %q; want %q", do, want, words, notHeld)
			}
		}
		if is := h.at(id); is != want {
			t.Errorf("ORG-AC21 asked again %s is: %s, want: %s", id, is, want)
		}
		panel := must(t, opened(ada, ada.root+"/admin/quarantine?sel="+id), http.StatusOK)
		if want != "in" && (!strings.Contains(panel.words, "no longer held") || strings.Contains(panel.words, "given back to its form")) {
			t.Errorf("ORG-AC21 opened again one that is: %s, says %q; want only that it is no longer held", want, panel.words)
		}
	}
}

// deleteQuestion is what a page asks before what it is about is deleted.
func deleteQuestion(t *testing.T, a answer) string {
	t.Helper()
	i := slices.IndexFunc(a.elements, func(e element) bool { return e.name == "form" && strings.HasSuffix(e.attr("action"), "/delete") })
	if i < 0 {
		t.Fatalf("%s has no button that deletes: %.300q", a.path, a.words)
	}
	return a.elements[i].attr("data-confirm")
}

// TestTheQuestionBeforeADeleteNamesWhatWaits: it goes with the form or the waitlist, and nobody
// sees it anywhere else.
func TestTheQuestionBeforeADeleteNamesWhatWaits(t *testing.T) { // ORG-AC19, ORG-R13, ORG-R18
	t.Parallel()
	h := theService(t, nil)
	ada := h.as(h.ada, h.acme)
	asks := func(of string) string {
		t.Helper()
		return deleteQuestion(t, must(t, ada.get(ada.root+"/admin/"+of+"/edit"), http.StatusOK))
	}
	before := asks("waitlists/zz-acme-w")
	for form, read := range map[string]int{"zz-one": 1, "zz-three": 3, "zz-none": 0, "zz-calm": 3} {
		h.addsForm(h.acme, store.Form{ID: form, Name: form})
		wait := map[string]int{"zz-one": 1, "zz-three": 7, "zz-none": 2}[form]
		h.in(h.acme, func(s *store.Store) {
			for n := range read + wait {
				if _, err := s.TakeSubmission(store.Submission{ID: fmt.Sprint(form, n), FormID: form, RawData: "{}"}, store.Allow(time.Now(), map[bool]int{true: 1000}[n < read], 0, 14)); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
	for form, want := range map[string]string{
		"zz-one":   `^Its 1 submission, and 1 that waits, go with it\b`,
		"zz-three": `^Its 3 submissions, and 7 that wait, go with it\b`,
		"zz-none":  `\b2\b.*\bwait\b.*\bgo with it\b`,
		"zz-calm":  `^Its 3 submissions go with it, and the address stops working\. This cannot be undone\.$`,
	} {
		if asked := asks("forms/" + form); !regexp.MustCompile(want).MatchString(asked) || !strings.Contains(asked, "This cannot be undone.") {
			t.Errorf("ORG-R13 before %s is deleted it is asked %q, want %s", form, asked, want)
		}
	}
	h.puts()
	if asked := asks("waitlists/zz-acme-w"); asked == before || !regexp.MustCompile(`\b2 signups\b.*\b1\b.*\bwaits?\b`).MatchString(asked) {
		t.Errorf("ORG-R13 before a waitlist for which one waits is deleted it is asked %q", asked)
	}

	// A number stands there only with those that wait, or the page says that something is missing.
	h.settled()
	h.in(h.acme, func(s *store.Store) {
		var a answer
		dbfail.Watch(t, s.DB()).Each(t, func() { a = ada.get(ada.root + "/admin/forms/zz-three/edit") }, func(refused string) {
			if a.status != http.StatusOK {
				return
			}
			if asked := deleteQuestion(t, a); !strings.Contains(asked, "7 that wait") && !strings.Contains(a.words, notAll) {
				t.Errorf("ORG-R13 %s it is asked %q, and nothing says that something is missing", refused, asked)
			}
		})
	})
}
