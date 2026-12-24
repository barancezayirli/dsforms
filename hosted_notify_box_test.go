package main

import (
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/plan"
)

// TestNoEmailIsPromisedToAnAddressWithoutItsYes: what waits now is never sent to it. To one
// of the organization the box promises it as before.
func TestNoEmailIsPromisedToAnAddressWithoutItsYes(t *testing.T) { // ORG-AC36, ORG-R16
	t.Parallel()
	const promise = "and the emails you missed are sent."
	for what, c := range map[string]struct {
		to   string
		want bool
	}{"a stranger": {stranger, false}, "a member": {"mia@people.example", true}} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w := newWritesTo(t)
			ada := w.as(w.ada, w.acme)
			form := w.form(w.acme, "zz-mails")
			w.saves(ada, form, c.to)
			w.waitsSince(1, form, "", 3)
			page := ada.at("/forms/zz-mails")
			box := notice(t, page, waitFor(3, "message"))
			if says := strings.Contains(box.words, promise); says != c.want {
				t.Errorf("ORG-R16 the box over waiting messages promises the emails: %v, want %v: %q", says, c.want, box.words)
			}
			w.letsIn(3)
			if says := strings.Contains(ada.at("/forms/zz-mails").reads(), missed); says != c.want {
				t.Errorf("ORG-R16 the page says that the missed emails go out: %v, want %v", says, c.want)
			}
		})
	}
}

// TestNoLineNamesWhoALinkWasFor: not the one that says why it was not sent.
func TestNoLineNamesWhoALinkWasFor(t *testing.T) { // ORG-AC34
	if !ownprocess.Is(t) {
		return
	}
	said := ownprocess.LogOf(t)
	w := newWritesTo(t)
	w.mails.Close()
	w.deaf = true
	ada := w.as(w.ada, w.acme)
	form := w.form(w.acme, "quotes")
	w.saves(ada, form, stranger)
	if !strings.Contains(said.String(), "was not sent") {
		t.Fatalf("nothing says that no link went: %.500q", said)
	}
	name, _, _ := strings.Cut(stranger, "@")
	if strings.Contains(said.String(), name) {
		t.Errorf("ORG-AC34 the log names who a link was for: %.800q", said)
	}
}

// TestALinkThatWasKeptAndNeverSent, as when the program stops between the two: the button
// sends one that works.
func TestALinkThatWasKeptAndNeverSent(t *testing.T) { // ORG-AC36
	t.Parallel()
	w := newWritesTo(t)
	ada := w.as(w.ada, w.acme)
	form := w.form(w.acme, "quotes")
	w.allows(plan.Change{Notices: new(bool)})
	w.saves(ada, form, stranger)
	yes := true
	w.allows(plan.Change{Notices: &yes})
	if _, err := w.main.NewNoticeLink(w.acme, stranger, w.now().Add(time.Hour), false, func() (func(), bool) { return func() {}, true }); err != nil {
		t.Fatal(err)
	}
	w.asksAgain(ada, form, sendAgain)
	w.saysYes(w.link(stranger, 1))
	w.message(form, "zz-after.")
	if w.told("zz-after.") != 1 {
		t.Errorf("ORG-AC36 after the button the address has %d emails of a message, want one", w.told("zz-after."))
	}
}
