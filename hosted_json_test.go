package main

import (
	"net/http"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
)

// A post in JSON where the messages of a month are counted (T49 of phase 5). That it is answered
// as by an install is in TestAVisitorIsAnsweredAsOnAnInstall.

// TestJSONInAFullMonthWaitsAndNobodyIsTold: it takes a place as a form does, waits for one as a
// form does, and is told what a form is told that asks for JSON.
func TestJSONInAFullMonthWaitsAndNobodyIsTold(t *testing.T) { // TAG-R10, E18, ORG-AC19
	t.Parallel()
	h := theService(t, nil)
	h.addsForm(h.acme, store.Form{ID: "f1", Name: "Contact"})
	h.addsWaitlist(h.acme, store.Waitlist{ID: "w1", Name: "Launch"})
	h.allows(plan.Change{Messages: number(1)})
	n := 0
	sends := func(path, body string) answer {
		t.Helper()
		n++
		return scripts(t, h, n, path, body)
	}
	refused := func(when string) {
		t.Helper()
		saysInJSON(t, "TAG-R10 nested, "+when, sends("/f/f1", `{"message":"zz-refused","more":{"a":1}}`), http.StatusBadRequest, "more")
		saysInJSON(t, "TAG-R10 broken off, "+when, sends("/f/f1", `{"message":"zz-refused"`), http.StatusBadRequest, "")
	}
	refused("with a place left")
	h.counts("after the refused ones", h.acme, service.Tally{})
	first := sends("/f/f1", `{"message":"zz-first"}`)
	takenAsAny(t, "TAG-R10 the one that has the place", first)
	if t.Failed() {
		return // nothing of a month is counted
	}
	refused("with the month full")
	for what, a := range map[string]answer{
		"one that waits":                   sends("/f/f1", `{"message":"zz-second","size":1.50}`),
		"a form that waits":                writes(t, h, 100, "/f/f1", asJSON, "message=zz-third"),
		"one that is held":                 sends("/f/f1", `{"message":"casino zz-acme zz-spam"}`),
		"a robot's":                        sends("/f/f1", `{"message":"zz-robot","_honeypot":"x"}`),
		"one with a page to go to that is": sends("/f/f1", `{"message":"zz-fourth","_redirect":"/thanks"}`),
	} {
		if is := sameAnswer(a, first); is != "" {
			t.Errorf("TAG-R10 %s is answered in another way than one that is let in: %s", what, is)
		}
	}
	for word, want := range map[string]fate{"zz-refused": {}, "zz-first": {In: 1}, "zz-second": {Wait: 1}, "zz-third": {Wait: 1}, "zz-spam": {Held: 1}, "zz-robot": {}, "zz-fourth": {Wait: 1}} {
		if got := h.fate(h.acme, word); got != want {
			t.Errorf("TAG-R10 %s is %+v, want %+v", word, got, want)
		}
	}
	if a := sends("/w/w1", `{"email":"zz-p1@example.org","name":"Jo"}`); a.status != http.StatusOK || strings.TrimSpace(a.body) != `{"already_joined":false,"position":1,"success":true}` {
		t.Errorf("TAG-R10 a sign-up that waits is told %d %q", a.status, a.body)
	}
	if on, wait := h.joined(h.acme, "zz-p1"); on != 0 || wait != 1 {
		t.Errorf("TAG-R10 the sign-up is on the list %d times and waits %d times, want 0 and 1", on, wait)
	}
	h.counts("after all of it", h.acme, service.Tally{Accepted: 1, Held: 1})

	// What waited is kept whole, for when there is room.
	h.in(h.acme, func(s *store.Store) {
		var data string
		if err := s.DB().QueryRow("SELECT data FROM submissions WHERE instr(data, 'zz-second') > 0").Scan(&data); err != nil {
			t.Fatal(err)
		}
		if data != `{"message":"zz-second","size":"1.50"}` {
			t.Errorf("TAG-R10 the one that waits is kept as %s", data)
		}
	})
}
