package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/screen"
	"github.com/barancezayirli/formward/internal/store"
)

// One filled-in ready-made form is one message (T39 of phase 4, design E50): two quick clicks, or a
// second try after an answer that was lost, send the same key again.

// filledInOnce is what a browser sends for a ready-made form that is opened and filled in once.
func filledInOnce(t *testing.T, v *visitor, id, message string) url.Values {
	t.Helper()
	_, form := readyForm(t, v, id)
	form.Set("name", "Ada")
	form.Set("email", "ada@example.com")
	form.Set("message", message)
	return form
}

// kinds of a message are where it can end, none of which its visitor is told.
func keptAs(t *testing.T, s *store.Store, word string) string {
	t.Helper()
	return value(t, s.DB(), "SELECT count(*) FILTER (WHERE is_held = 0) || ' in, ' || count(*) FILTER (WHERE is_held = 1) || ' held' FROM submissions WHERE instr(data, ?) > 0", word)
}

// takenAsAny fails unless a script is told that its message was taken. What more the answer to a filled-in form says,
// as which page follows, is up to it.
func takenAsAny(t *testing.T, what string, a answer) {
	t.Helper()
	var says struct{ Success bool }
	if err := json.Unmarshal([]byte(a.body), &says); err != nil || a.status != http.StatusOK || !says.Success {
		t.Errorf("%s: it is answered %d %q, want that it was taken", what, a.status, a.body)
	}
}

// nextTold is the next message that the chat was told of.
func nextTold(t *testing.T, told noted) store.Submission {
	t.Helper()
	select {
	case one := <-told:
		return one
	case <-time.After(20 * time.Second):
		t.Fatal("ACT-AC30 the chat was not told of a message that came in")
		return store.Submission{}
	}
}

// TestOneFilledInFormIsOneMessage: tried again, and again, with a script or without, it is there
// once, tells of itself once, and is answered as the first time.
func TestOneFilledInFormIsOneMessage(t *testing.T) { // ACT-AC30, ACT-AC28, E50
	t.Parallel()
	told := make(noted, 100)
	r, s, _ := public(t, func(d *serverDeps) { d.webhook = told })
	if err := s.SaveAfterSubmit("f1", "", "https://chat.example/x", "generic"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddFilterRule(screen.KindBlock, screen.TypeKeyword, "casino", ""); err != nil {
		t.Fatal(err)
	}
	v := newVisitor(t, r)
	var answers []string
	for _, tc := range []struct {
		message, trap, want string
		tells               int
	}{
		{"zz-plain", "", "1 in, 0 held", 1},
		{"zz-spam casino", "", "0 in, 1 held", 0},
		{"zz-robot", "filled in", "0 in, 0 held", 0},
	} {
		form := filledInOnce(t, v, "f1", tc.message)
		form.Set(usualTrap, tc.trap)
		for i, accept := range []string{asJSON, asJSON, chrome, asJSON} { // the third of one computer would be held
			a := v.sends("/f/f1", accept, urlencoded, form.Encode())
			if accept == chrome {
				thanked(t, fmt.Sprintf("ACT-AC30 %s, try %d", tc.message, i+1), a)
			} else {
				takenAsAny(t, fmt.Sprintf("ACT-AC28 %s, try %d", tc.message, i+1), a)
				answers = append(answers, a.body)
			}
			publicHeaders(t, "ACT-AC28 "+tc.message, a)
		}
		word, _, _ := strings.Cut(tc.message, " ")
		if got := keptAs(t, s, word); got != tc.want {
			t.Errorf("ACT-AC30 %s, sent four times, is there as %s, want %s", tc.message, got, tc.want)
		}
		if tc.tells == 1 {
			if one := nextTold(t, told); one.Data["message"] != tc.message {
				t.Errorf("ACT-AC30 the chat was told of %v, want %q", one.Data, tc.message)
			}
		}
	}
	if one := slices.Compact(slices.Clone(answers)); len(one) != 1 {
		t.Errorf("ACT-AC28 one let in, one held and a robot, each tried again, are told apart: %q", one)
	}
	// One more, from another computer than those that have sent much, whose telling comes after that of whatever came before it.
	writes(t, r, 1, "/f/f1", chrome, filledInOnce(t, newVisitor(t, r), "f1", "zz-last").Encode())
	if one := nextTold(t, told); one.Data["message"] != "zz-last" {
		t.Errorf("ACT-AC30 the chat was told once more of %q", one.Data["message"])
	}
	if kept, _ := lastOf(t, s, "/f/f1"); !maps.Equal(kept.fields, map[string]string{"name": "Ada", "email": "ada@example.com", "message": "zz-last"}) {
		t.Errorf("ACT-AC30 the message is kept as %q, want what was typed, and no key", kept.fields)
	}
}

// TestTwoQuickClicksAreOneMessage: both are under way at once.
func TestTwoQuickClicksAreOneMessage(t *testing.T) { // ACT-AC30, E50
	t.Parallel()
	r, s, _ := public(t, nil)
	for round := range 10 {
		word := fmt.Sprintf("zz-click-%d-", round)
		form := filledInOnce(t, newVisitor(t, r), "f1", word)
		var both sync.WaitGroup
		answers := make([]answer, 4)
		for i := range answers {
			both.Go(func() { answers[i] = writes(t, r, 10*round+i, "/f/f1", asJSON, form.Encode()) })
		}
		both.Wait()
		for i, a := range answers {
			takenAsAny(t, fmt.Sprintf("ACT-AC30 click %d", i+1), a)
		}
		if got := keptAs(t, s, word); got != "1 in, 0 held" {
			t.Fatalf("ACT-AC30 four clicks at once are %s, want one message", got)
		}
	}
}

// TestNothingTypedIsTakenForASecondTry: only the same words of the same filled-in form are. Whoever
// changes them, or fills in another form, sends another message; and so does every form of before,
// which has no key.
func TestNothingTypedIsTakenForASecondTry(t *testing.T) { // ACT-AC30 (default), E50
	t.Parallel()
	r, s, _ := public(t, nil)
	aForm(t, s, "f2", "Other")
	n := 0
	sends := func(what, id string, form url.Values) {
		t.Helper()
		n++
		thanked(t, "ACT-AC30 "+what, writes(t, r, n, "/f/"+id, chrome, form.Encode()))
	}
	v := newVisitor(t, r)
	form := filledInOnce(t, v, "f1", "zz-first")
	a, _ := readyForm(t, v, "f1")
	key, _ := keyOf(t, a)
	sends("the first", "f1", form)
	changed := maps.Clone(form)
	changed.Set("message", "zz-changed after an answer that was lost")
	sends("other words with the same key", "f1", changed)
	sends("the same again", "f1", changed)
	sends("the key of one form at another", "f2", form)
	sends("a second person who types the same", "f1", filledInOnce(t, v, "f1", "zz-first"))
	for word, want := range map[string]string{"zz-first": "3 in, 0 held", "zz-changed": "1 in, 0 held"} {
		if got := keptAs(t, s, word); got != want {
			t.Errorf("ACT-AC30 %s is there as %s, want %s", word, got, want)
		}
	}
	// What a program may send in its place.
	for what, sent := range map[string][]string{
		"no key": nil, "an empty key": {""}, "blanks": {"  "}, "a very long one": {strings.Repeat("k", 5000)}, "HTML": {`"><b>'); --`}, "two": {"one-key-of-two", "the-other-of-two"},
		"what is no text": {"\xff\x00"},
	} {
		word := "zz-odd " + what + "."
		odd := url.Values{"message": {word}}
		if sent != nil {
			odd[key] = sent
		}
		sends(what, "f1", odd)
		if got := keptAs(t, s, word); got != "1 in, 0 held" {
			t.Errorf("ACT-AC30 a message with %s is there as %s, want it in", what, got)
		}
		if kept, _ := lastOf(t, s, "/f/f1"); !maps.Equal(kept.fields, map[string]string{"message": word}) {
			t.Errorf("ACT-AC30 with %s it is kept as %q", what, kept.fields)
		}
		if what == "no key" || what == "an empty key" || what == "blanks" { // two of those are two
			sends(what+", again", "f1", odd)
			if got := keptAs(t, s, word); got != "2 in, 0 held" {
				t.Errorf("ACT-AC30 two messages with %s are there as %s, want both", what, got)
			}
		}
	}
}

// TestATryThatFailedWithUsIsNotTheFirst: what could not be stored is stored by the next try.
func TestATryThatFailedWithUsIsNotTheFirst(t *testing.T) { // ACT-AC30, E50
	t.Parallel()
	r, s, _ := public(t, nil)
	v := newVisitor(t, r)
	form := filledInOnce(t, v, "f1", "zz-again")
	again := refuses(t, s.DB(), "INSERT ON submissions")
	for i, accept := range []string{asJSON, chrome} { // each from another computer: one that sends much is held
		if a := writes(t, r, i, "/f/f1", accept, form.Encode()); a.status != http.StatusInternalServerError {
			t.Errorf("ACT-AC30 what can't be stored is answered %d, want 500", a.status)
		}
	}
	again()
	thanked(t, "ACT-AC30 the next try", writes(t, r, 2, "/f/f1", chrome, form.Encode()))
	if got := keptAs(t, s, "zz-again"); got != "1 in, 0 held" {
		t.Errorf("ACT-AC30 it is there as %s, want one message", got)
	}
	// And one that was refused for a field is no first try either.
	form = filledInOnce(t, v, "f1", "zz-corrected")
	form.Set("email", "ada")
	if a := writes(t, r, 3, "/f/f1", asJSON, form.Encode()); a.status != http.StatusBadRequest {
		t.Errorf("ACT-AC29 an address that is none is answered %d, want 400", a.status)
	}
	form.Set("email", "ada@example.com")
	thanked(t, "ACT-AC30 the corrected one", writes(t, r, 2, "/f/f1", chrome, form.Encode()))
	if got := keptAs(t, s, "zz-corrected"); got != "1 in, 0 held" {
		t.Errorf("ACT-AC30 the corrected one is there as %s, want one message", got)
	}
}
