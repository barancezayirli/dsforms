package main

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/store"
)

// "Empty quarantine" (T11's A2) deletes what was held when the page was drawn.

var wholeMain = regexp.MustCompile(`<main\b`)

func emptied(t *testing.T, v *visitor, page answer) answer {
	t.Helper()
	return must(t, said(t, v, press(t, v, page, wholeMain, "Empty quarantine")), 200)
}

// emptyForm is where the button of a page sends to, and what it sends.
func emptyForm(page answer) (action string, fields url.Values) {
	for _, el := range page.elements {
		if el.name == "form" && strings.HasPrefix(el.attr("action"), "/admin/quarantine/empty") {
			return el.attr("action"), fieldsOf(page, el.form)
		}
	}
	return "/admin/quarantine/empty", url.Values{}
}

// theHeld are the messages in the quarantine, in no order.
func theHeld(t *testing.T, s *store.Store) []string {
	t.Helper()
	held, err := s.HeldSubmissions(access.AllForms(), 1000, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, sub := range held {
		out = append(out, sub.ID)
	}
	slices.Sort(out)
	return out
}

func TestEmptyingDeletesWhatWasHeldWhenThePageWasDrawn(t *testing.T) { // GRD-AC23, spam.quarantine.8, T11's A2
	t.Parallel()
	nothing := func(*testing.T, *store.Store) {}
	arrive := func(names ...string) func(*testing.T, *store.Store) {
		return func(t *testing.T, s *store.Store) {
			for _, id := range names {
				held(t, s, "f1", id, 0, map[string]string{"name": "Later"})
			}
		}
	}
	sql := func(query string) func(*testing.T, *store.Store) {
		return func(t *testing.T, s *store.Store) {
			if _, err := s.DB().Exec(query); err != nil {
				t.Fatal(err)
			}
		}
	}
	// One that was held in the same second as the newest of the page.
	inTheSameSecond := func(id string) func(*testing.T, *store.Store) {
		return sql(`UPDATE submissions SET is_held = 1, held_at = '', created_at = (SELECT created_at FROM submissions WHERE id = 'f1-1') WHERE id = 'old';
			UPDATE submissions SET id = '` + id + `' WHERE id = 'old'`)
	}
	for _, tt := range []struct {
		name, path string
		since      func(*testing.T, *store.Store)
		stays      []string
		says       string
	}{
		{"nothing changed", "/admin/quarantine", nothing, nil, "128 submissions deleted."},
		{"from the last page", "/admin/quarantine?page=6", nothing, nil, "128 submissions deleted."},
		{"with one of the second page open", "/admin/quarantine?sel=f1-60&from=2&size=50", nothing, nil, "128 submissions deleted."},
		{"one arrived", "/admin/quarantine", arrive("n1"), []string{"n1"}, "128 submissions deleted. 1 that arrived meanwhile is still held."},
		{"two arrived", "/admin/quarantine?page=2", arrive("n1", "n2"), []string{"n1", "n2"}, "128 submissions deleted. 2 that arrived meanwhile are still held."},
		{"an old one was marked as spam", "/admin/quarantine", func(t *testing.T, s *store.Store) {
			if _, err := s.HoldByHand("old", "agent", store.NoLimit()); err != nil {
				t.Fatal(err)
			}
		}, []string{"old"}, "128 submissions deleted. 1 that arrived meanwhile is still held."},
		{"another person deleted three", "/admin/quarantine", sql("DELETE FROM submissions WHERE id IN ('f1-1', 'f1-2', 'f1-90')"), nil, "125 submissions deleted."},
		{"three were deleted and one arrived", "/admin/quarantine", func(t *testing.T, s *store.Store) {
			sql("DELETE FROM submissions WHERE id IN ('f1-1', 'f1-2', 'f1-90')")(t, s)
			arrive("n1")(t, s)
		}, []string{"n1"}, "125 submissions deleted. 1 that arrived meanwhile is still held."},
		{"one arrived in the same second, above the newest", "/admin/quarantine", inTheSameSecond("a"), []string{"a"}, "128 submissions deleted. 1 that arrived meanwhile is still held."},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			r, s := testRouter(t)
			aForm(t, s, "f1", "Contact")
			manyHeld(t, s, "f1", 128)
			accepted(t, s, "f1", "old", 90*24*time.Hour, map[string]string{"name": "In the inbox"})
			v := admin(t, r)
			page := must(t, v.get(tt.path), 200)
			tt.since(t, s)
			a := emptied(t, v, page)
			if got := theHeld(t, s); !slices.Equal(got, append([]string{}, tt.stays...)) {
				t.Errorf("GRD-AC23 after it %d are held, %.60q; want %q", len(got), fmt.Sprint(got), tt.stays)
			}
			if says := notices(a); !strings.HasPrefix(says, tt.says) || tt.stays == nil && strings.Contains(says, "held") {
				t.Errorf("GRD-AC23 it says %q, want %q", says, tt.says)
			}
			if !slices.Contains(tt.stays, "old") && !slices.Contains(tt.stays, "a") && whereIs(t, s, "old") != "inbox, unread" {
				t.Errorf("GRD-AC23 the message in the inbox is %s", whereIs(t, s, "old"))
			}
		})
	}

	t.Run("more would go than the page said", func(t *testing.T) {
		t.Parallel()
		r, s := testRouter(t)
		aForm(t, s, "f1", "Contact")
		manyHeld(t, s, "f1", 128)
		accepted(t, s, "f1", "old", time.Hour, map[string]string{"name": "In the inbox"})
		v := admin(t, r)
		page := must(t, v.get("/admin/quarantine"), 200)
		inTheSameSecond("z")(t, s) // below the newest
		a := emptied(t, v, page)
		if got := len(theHeld(t, s)); got != 129 {
			t.Errorf("GRD-AC23 after it %d are held, want all 129", got)
		}
		if says := notices(a); !strings.Contains(a.body, "notice-error") || !regexp.MustCompile(`\b129\b.*\bheld\b`).MatchString(says) || countDeleted.MatchString(says) {
			t.Errorf("GRD-AC23 it says %q, want that nothing was deleted, and that 129 are held now", says)
		}
		// Asked again, with what the page says now.
		a = emptied(t, v, a)
		if got := len(theHeld(t, s)); got != 0 || !strings.Contains(notices(a), "129 submissions deleted.") {
			t.Errorf("GRD-AC23 asked again it says %q, and %d are held", notices(a), got)
		}
	})
}

func TestEmptyingTwiceOrInTwoWindowsDeletesOnlyWhatWasShown(t *testing.T) { // GRD-AC23, T11's A2
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	manyHeld(t, s, "f1", 5)
	v := admin(t, r)
	page := must(t, v.get("/admin/quarantine"), 200)
	emptied(t, v, page)
	held(t, s, "f1", "later", 0, map[string]string{"name": "Later"})
	says := notices(emptied(t, v, page))
	if got := theHeld(t, s); !slices.Equal(got, []string{"later"}) || countDeleted.MatchString(says) && !strings.HasPrefix(says, "0 ") {
		t.Errorf("GRD-AC23 pressed a second time it says %q, and %q are held; want the later one still there, and nothing deleted", says, got)
	}
}

func TestEmptyingNeedsToKnowWhatWasShown(t *testing.T) { // GRD-AC23, T11's A2
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	manyHeld(t, s, "f1", 128)
	v := admin(t, r)
	page := must(t, v.get("/admin/quarantine"), 200)
	action, whole := emptyForm(page)
	if len(whole) == 0 {
		t.Error("GRD-AC23 the form that empties the quarantine does not say what was shown")
	}
	without := func(name, value string, instead bool) url.Values {
		out := url.Values{}
		for k, v := range whole {
			if k != name {
				out[k] = v
			}
		}
		if instead {
			out.Set(name, value)
		}
		return out
	}
	sent := map[string]url.Values{"without all of it": {}}
	for name := range whole {
		sent["without "+name] = without(name, "", false)
		sent["with nothing for "+name] = without(name, "", true)
		if whole.Get(name) == "128" {
			for _, n := range []string{"127", "0", "-1", "x", "99999999999999999999"} {
				sent["with "+n+" for "+name] = without(name, n, true)
			}
		}
	}
	for how, form := range sent {
		a := v.post(action, form)
		if got := len(theHeld(t, s)); got != 128 {
			t.Fatalf("GRD-AC23 %s, %d are held after it, want all 128", how, got)
		}
		if a.to == "" {
			inTheLook(t, "GRD-AC23 "+how, a, 400, "Something went wrong")
			continue
		}
		if after := must(t, said(t, v, a), 200); !strings.Contains(after.body, "notice-error") {
			t.Errorf("GRD-AC23 %s it says %q, and not that nothing was deleted", how, notices(after))
		}
	}
	emptied(t, v, page)
	if got := len(theHeld(t, s)); got != 0 {
		t.Errorf("GRD-AC23 with all of it %d are still held", got)
	}
}

func TestEmptyingWhileMessagesKeepComing(t *testing.T) { // GRD-AC23, T11's A2
	t.Parallel()
	r, s := testRouter(t)
	aForm(t, s, "f1", "Contact")
	manyHeld(t, s, "f1", 300)
	v := admin(t, r)
	page := must(t, v.get("/admin/quarantine"), 200)
	const come = 60
	half, all := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(all)
		for i := range come {
			if i == come/2 {
				close(half)
			}
			if _, err := s.TakeHeldSubmission(written(t, "f1", fmt.Sprintf("new-%02d", i), 0, map[string]string{"name": "Later"}), 8, 6, markup, store.NoLimit()); err != nil {
				t.Errorf("a message that came meanwhile was not taken: %v", err)
			}
		}
	}()
	<-half
	a := emptied(t, v, page)
	<-all
	got := theHeld(t, s)
	if len(got) != come || got[0] != "new-00" || got[come-1] != fmt.Sprintf("new-%02d", come-1) {
		t.Errorf("GRD-AC23 after it %d are held, %.80q; want the %d that came since the page was drawn", len(got), fmt.Sprint(got), come)
	}
	if says := notices(a); !regexp.MustCompile(`^300 submissions deleted\. \d+ that arrived meanwhile are still held\.`).MatchString(says) {
		t.Errorf("GRD-AC23 it says %q, want that 300 were deleted and that those who came are still held", says)
	}
}
