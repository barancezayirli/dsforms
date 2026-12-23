package main

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/store"
)

// What is done with the rows that are ticked (T11), in the quarantine and, where
// the bar is the same, in an inbox.

func TestPickedHeldMessagesAreDeletedOrGivenBackTogether(t *testing.T) { // GRD-AC23, GRD-D8, GRD-R20
	t.Parallel()
	for button, becomes := range map[string]string{"Delete": "gone", "Not spam": "inbox, unread"} {
		t.Run(button, func(t *testing.T) {
			t.Parallel()
			mails := make(mailbox, 20)
			r, s := testRouterWith(t, func(d *serverDeps) { d.mailer = mails })
			if err := s.CreateForm(store.Form{ID: "f1", Name: "Contact", EmailTo: "me@example.com"}); err != nil {
				t.Fatal(err)
			}
			manyHeld(t, s, "f1", 60)
			accepted(t, s, "f1", "in the inbox", time.Hour, map[string]string{"name": "Ada"})
			v := admin(t, r)
			page := must(t, v.get("/admin/quarantine?page=2"), 200)
			if bar, ok := block(page, "the bar", pickedBar); !ok || !slices.Equal(slices.Sorted(slices.Values(buttonsOf(bar))), []string{"Delete", "Not spam"}) {
				t.Fatalf("GRD-D8 the bar for picked rows has %q, want Delete and Not spam", buttonsOf(bar))
			}
			// Another person has deleted one of the three since.
			if _, err := s.DB().Exec("DELETE FROM submissions WHERE id = 'f1-41'"); err != nil {
				t.Fatal(err)
			}
			a := must(t, said(t, v, press(t, v, page, pickedBar, button, "f1-30", "f1-40", "f1-41")), 200)
			for id, want := range map[string]string{"f1-30": becomes, "f1-40": becomes, "f1-31": "held", "f1-1": "held", "in the inbox": "inbox, unread"} {
				if got := whereIs(t, s, id); got != want {
					t.Errorf("GRD-AC23 %q: %s is %s, want %s", button, id, got, want)
				}
			}
			if !regexp.MustCompile(`\b2 submissions\b`).MatchString(notices(a)) {
				t.Errorf("GRD-AC23 %q: it says %q, want what became of 2 submissions", button, notices(a))
			}
			if order, _ := heldRows(a); !strings.HasPrefix(a.path, "/admin/quarantine") || len(order) != 25 || order[0] != "f1-26" {
				t.Errorf("GRD-R20 %q leads to %s, with %d rows, %.60q; want the second page", button, a.path, len(order), fmt.Sprint(order))
			}
			if button == "Not spam" {
				if !onItsWay.MatchString(notices(a)) {
					t.Errorf("GRD-D18 it says %q, and not that the notifications are on their way", notices(a))
				}
				got := mails.until(t, "f1-30")
				if got["f1-40"] == 0 {
					mails.until(t, "f1-40")
				}
			}

			// Nothing picked, and only what is gone or was never held: nothing is done, and nothing is said to be.
			before := ids(t, s, "f1")
			for _, picked := range [][]string{nil, {"f1-41"}, {"in the inbox"}} {
				sent := press(t, v, pageWith(page, picked), pickedBar, button, picked...)
				if sent.status == 404 {
					inTheLook(t, "GRD-AC23", sent, 404, "Page not found")
					continue
				}
				a := must(t, said(t, v, sent), 200)
				if m := regexp.MustCompile(`(?i)\d+ submissions?\b|on (?:its|their) way`).FindString(notices(a)); m != "" {
					t.Errorf("GRD-AC23 %q with %v picked says %q", button, picked, notices(a))
				}
			}
			if now := ids(t, s, "f1"); !slices.Equal(now, before) || whereIs(t, s, "in the inbox") != "inbox, unread" {
				t.Errorf("GRD-AC23 %q with nothing to do: %d messages are left of %d", button, len(now), len(before))
			}
		})
	}
}

// pageWith is a page of the quarantine as a stranger could change it: with a
// tick box for each of these messages too.
func pageWith(a answer, ids []string) answer {
	_, rows := heldRows(a)
	for _, row := range rows {
		for _, el := range row.elements {
			if el.name != "input" || el.attr("type") != "checkbox" {
				continue
			}
			for _, id := range ids {
				box := element{name: "input"}
				for _, at := range el.attrs {
					if at.name == "value" {
						at.value = id
					}
					box.attrs = append(box.attrs, at)
				}
				a.elements = append(slices.Clone(a.elements), box)
			}
			return a
		}
	}
	return a
}

func TestWithNothingTickedNothingIsDoneAndThePageSaysSo(t *testing.T) { // GRD-AC20, GRD-AC23, T11's A1
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	aForm(t, s, "f2", "Quote request")
	manyHeld(t, s, "f1", 60)
	many(t, s, "f2", 60)
	v := admin(t, r)
	for list, buttons := range map[string][]string{"/admin/quarantine": {"Not spam", "Delete"}, "/admin/forms/f2": {"Delete"}} {
		for _, button := range buttons {
			page := must(t, v.get(list+"?page=2"), 200)
			a := must(t, said(t, v, press(t, v, page, pickedBar, button)), 200)
			where := fmt.Sprintf("%q on %s", button, list)
			if says := notices(a); says == "" || regexp.MustCompile(`(?i)\b\d+ submissions?\b|no longer|on (?:its|their) way`).MatchString(says) {
				t.Errorf("GRD-AC23 %s with nothing ticked says %q, want that nothing was ticked", where, says)
			}
			if u, err := url.Parse(a.path); err != nil || u.Path != list || u.Query().Get("page") != "2" {
				t.Errorf("GRD-R20 %s with nothing ticked leads to %s, want the same page of the list", where, a.path)
			}
		}
	}
	if held, inbox := len(ids(t, s, "f1")), len(ids(t, s, "f2")); held != 60 || inbox != 60 {
		t.Errorf("GRD-AC23 with nothing ticked %d are left in the quarantine and %d in the inbox, want 60 of each", held, inbox)
	}
	if _, gone := s.GetHeldSubmission("f1-1"); gone != nil {
		t.Errorf("GRD-AC23 with nothing ticked the first is no longer held: %v", gone)
	}
}

func TestWhatCouldNotBeDoneWithTickedMessagesIsSaid(t *testing.T) { // GRD-AC23, T11's A5
	t.Parallel()
	picked := []string{"a", "b", "c"}
	for button, becomes := range map[string]string{"Not spam": "inbox, unread", "Delete": "gone"} {
		t.Run(button, func(t *testing.T) {
			t.Parallel()
			r, s := testRouter(t)
			aForm(t, s, "f1", "Contact")
			put := func() {
				t.Helper()
				if _, err := s.DB().Exec("DELETE FROM submissions"); err != nil {
					t.Fatal(err)
				}
				for i, id := range picked {
					held(t, s, "f1", id, time.Duration(i+1)*time.Hour, map[string]string{"name": "Ada"})
				}
			}
			put()
			v := admin(t, r)
			page := must(t, v.get("/admin/quarantine"), 200)
			q := watchQueries(t, s)
			partly := 0
			q.eachRefused(v, func() answer {
				return press(t, v, page, pickedBar, button, picked...)
			}, func(where string, a answer) {
				defer put()
				where = fmt.Sprintf("GRD-AC23 %q: %s", button, where)
				done := 0
				for _, id := range picked {
					switch is := whereIs(t, s, id); is {
					case becomes:
						done++
					case "held":
					default:
						t.Errorf("%s: %s is %s", where, id, is)
					}
				}
				if a.to == "" {
					inTheLook(t, where, a, 500, "Something went wrong")
					if done > 0 {
						t.Errorf("%s: %d of 3 were done, and it does not say so", where, done)
					}
					return
				}
				after := must(t, said(t, v, a), 200)
				says := notices(after)
				if done > 0 && done < 3 {
					partly++
				}
				if count := regexp.MustCompile(fmt.Sprintf(`\b%d submissions?\b`, done)); done > 0 && !count.MatchString(says) {
					t.Errorf("%s: %d were done, and it says %q", where, done, says)
				}
				if done < 3 && (!strings.Contains(after.body, "notice-error") || !regexp.MustCompile(`(?i)could not|couldn't|failed|still held`).MatchString(says)) {
					t.Errorf("%s: %d of 3 were done, and it says %q, and not that the rest were not", where, done, says)
				}
				if done == 0 && (countDeleted.MatchString(says) || strings.Contains(says, "unread")) {
					t.Errorf("%s: nothing was done, and it says %q", where, says)
				}
			})
			if button == "Not spam" && partly < 2 {
				t.Errorf("GRD-AC23 only %d times some were given back and some not", partly)
			}
			for _, id := range picked {
				if got := whereIs(t, s, id); got != becomes {
					t.Errorf("GRD-AC23 %q with no query refused: %s is %s, want %s", button, id, got, becomes)
				}
			}
		})
	}
}

// More than 500 are deleted in several parts, each on its own.
func TestADeleteThatFailsHalfWaySaysHowManyWent(t *testing.T) { // GRD-AC23, T11's A5
	t.Parallel()
	const all = 1100
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	manyHeld(t, s, "f1", all)
	form := url.Values{"do": {"delete"}}
	for i := range all {
		form.Add("ids", fmt.Sprintf("f1-%d", i+1))
	}
	v := admin(t, r)
	q := watchQueries(t, s)
	session := v.cookie("formward_session")
	for n := 1; n < 20; n++ {
		v.hold("formward_session", session)
		var a answer
		q.During(func(at int) bool { return at >= n }, func() { a = v.post("/admin/quarantine/picked", form) })
		v.hold("formward_session", session)
		left := len(ids(t, s, "f1"))
		if left == all {
			continue
		}
		after := must(t, said(t, v, a), 200)
		says := notices(after)
		if went := all - left; left == 0 || !strings.Contains(after.body, "notice-error") || !regexp.MustCompile(fmt.Sprintf(`\b%d submissions? (?:was |were )?deleted\b`, went)).MatchString(says) || !strings.Contains(says, "still held") {
			t.Errorf("GRD-AC23 %d of %d were deleted, and it says %q; want that, and that the rest are still held", went, all, says)
		}
		return
	}
	t.Fatal("no delete failed half way")
}
