package main

import (
	"context"
	"maps"
	"net/url"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/fields"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
)

// The fields that a form accepts (T38 of phase 4) where the messages of a month are counted.

// TestOnlyAnAcceptedMessageTakesAPlaceOfTheMonth: one that is refused for a field takes none, and
// one that waits for room is answered as one that is let in. What waits goes out later as it came,
// whatever was chosen in between.
func TestOnlyAnAcceptedMessageTakesAPlaceOfTheMonth(t *testing.T) { // ACT-AC25, ACT-R12, ORG-AC19
	t.Parallel()
	h, box, said := goesOut(t, 1)
	h.in(h.acme, func(s *store.Store) {
		choose(t, s, "f1", "website", needed("topic", fields.Text), aField("size", fields.Number))
	})
	n := 0
	posts := func(accept, typed string) answer {
		n++
		return writes(t, h, n, "/f/f1", accept, typed)
	}
	refused := func(when string) {
		t.Helper()
		for _, accept := range []string{chrome, asJSON} {
			for _, trap := range []string{"", "&website=x"} {
				saysTheFields(t, "ACT-AC25 "+when+trap, accept, posts(accept, "size=zz-large"+trap),
					aWrong{"topic", "Topic", isMissing}, aWrong{"size", "Size", isNoNumber})
			}
		}
		if at := h.fate(h.acme, "large"); at != (fate{}) {
			t.Errorf("ACT-AC25 %s, refused ones are kept: %+v", when, at)
		}
	}
	refused("with a place left")
	h.counts("after the refused ones", h.acme, service.Tally{})
	first := posts(chrome, "topic=first.&more=zz-dropped")
	thanked(t, "the one that has the place", first)
	refused("with the month full")
	second := posts(chrome, "topic=second.&size=400&more=zz-dropped")
	if differs := sameAnswer(second, first); differs != "" {
		t.Errorf("ACT-AC25 one that waits is answered in another way than one that is let in: %s", differs)
	}
	if in, wait := h.fate(h.acme, "first."), h.fate(h.acme, "second."); in != (fate{In: 1}) || wait != (fate{Wait: 1}) {
		t.Errorf("ACT-AC25 the first is %+v and the second %+v, want one in the inbox and one that waits", in, wait)
	}
	h.counts("after both", h.acme, service.Tally{Accepted: 1})

	// What it waits as is not judged again: nothing of it is chosen now, and a field is needed that it lacks.
	h.in(h.acme, func(s *store.Store) { choose(t, s, "f1", "size", needed("other", fields.Email)) })
	h.allows(plan.Change{Messages: number(100)})
	h.behind.Round(context.Background())
	sentOf(t, h, func(word string) int { return emailed(box, word) }, said, []string{"first", "second"})
	h.in(h.acme, func(s *store.Store) {
		if got, all := lastOf(t, s, "/f/f1"); all != 2 || !maps.Equal(got.fields, map[string]string{"topic": "second.", "size": "400"}) {
			t.Errorf("ACT-R12 of %d messages the one that waited is %q, want it as it came", all, got.fields)
		}
	})
	if all := said(); strings.Contains(all, "zz-") || emailed(box, "zz-dropped") > 0 {
		t.Errorf("ACT-AC24 what is not chosen went out: %q", all)
	}
}

// TestTheFieldsOfAnotherOrganizationStayAsTheyAre: each of the new addresses with the form of
// another, asked by an owner, and with the own form, asked by whoever may only read.
func TestTheFieldsOfAnotherOrganizationStayAsTheyAre(t *testing.T) { // ACT-AC23, ACT-AC52, ORG-AC12
	t.Parallel()
	h := withForms(t)
	h.addsForm(h.box, store.Form{ID: "theirs", Name: "Theirs"})
	h.addsForm(h.acme, store.Form{ID: "ours", Name: "Ours"})
	h.settled()
	before := h.holds(h.box) + h.holds(h.acme)
	owner, member := h.as(h.ada, h.acme), h.as(h.mia, h.acme)
	for _, one := range theSections {
		if a := owner.get(owner.root + "/admin/forms/theirs" + one.path); a.status != 404 || strings.Contains(a.body, "Theirs") {
			t.Errorf("ACT-AC52 %s of another organization's form: %d, want 404", one.path, a.status)
		}
		if is := isRefusal(member, "GET", member.get(member.root+"/admin/forms/ours"+one.path)); is != "" {
			t.Errorf("ACT-AC52 %s, asked by a member, is no refusal: %s", one.path, is)
		}
		if one.saves == nil {
			continue
		}
		for what, sent := range map[string]url.Values{"what can be saved": one.saves, "nothing": {}} {
			if a := owner.post(owner.root+"/admin/forms/theirs"+one.path, sent); a.status != 404 {
				t.Errorf("ACT-AC52 %s of another organization's form is sent %s: %d, want 404", one.path, what, a.status)
			}
			if is := isRefusal(member, "POST", member.post(member.root+"/admin/forms/ours"+one.path, sent)); is != "" {
				t.Errorf("ACT-AC52 %s is sent %s by a member, and is no refusal: %s", one.path, what, is)
			}
		}
	}
	h.settled()
	if after := h.holds(h.box) + h.holds(h.acme); after != before {
		t.Errorf("ACT-AC52 what was refused changed something:\n%s\nbefore:\n%s", after, before)
	}
}
