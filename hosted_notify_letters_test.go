package main

import (
	"regexp"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/postbox"
)

// An address that differs from another by one letter is another mailbox (T17 of phase 2,
// ORG-R20). Only A to Z have a small letter there, as for the accounts. In a domain the
// internet's own table (UTS 46) reads U+212A, the sign for kelvin, as k, so that is the same
// mailbox; U+0130 it reads as an i with a dot of its own, which is another domain.

// spells is the service with a mail server that takes every letter in an address.
func spells(t *testing.T) *writesTo {
	t.Helper()
	box := postbox.Open(t, &postbox.Box{UTF8: true})
	return &writesTo{hosted: theService(t, func(d *hostedDeps) { d.sendsTo(box); withContact(d) }), t: t, mails: box}
}

var toAYes = regexp.MustCompile(`/notify/[\w-]+`)

// rawLink is the link in the only email to an address. The email has letters in its head that
// linkIn takes from nobody.
func (w *writesTo) rawLink(address string) string {
	w.t.Helper()
	all := w.letters(address)
	if len(all) != 1 {
		w.t.Fatalf("ORG-AC36 %d emails came to %s, want one", len(all), address)
	}
	return toAYes.FindString(strings.NewReplacer("=\r\n", "", "=\n", "").Replace(all[0].Raw))
}

// TestNobodySaysYesForWhoeverIsWrittenAlike: neither the yes of an address nor a member's place
// is taken for that of another, whichever of the two is written first.
func TestNobodySaysYesForWhoeverIsWrittenAlike(t *testing.T) { // ORG-AC36, ORG-R20
	t.Parallel()
	const honest = "mike@think.example"
	alike := map[string]string{
		"the sign for kelvin before the @": "mi\u212ae@think.example",
		"a Turkish I before the @":         "m\u0130ke@think.example",
		"a Turkish I in the domain":        "mike@th\u0130nk.example",
	}
	for what, twin := range alike {
		for how, known := range map[string]string{"said yes": "", "a member": "member", "a member's before": "former", "written so itself": "twin"} {
			t.Run(what+", "+how, func(t *testing.T) {
				t.Parallel()
				w := spells(t)
				ada := w.as(w.ada, w.acme)
				of, other := honest, twin
				if known == "twin" {
					of, other = twin, honest
				}
				isMembers := known == "member" || known == "former"
				if isMembers {
					who, _, _ := w.outsider(of, "")
					w.joins(who, w.acme, w.ada)
					if known == "former" {
						w.moves(who, "other@people.example")
					}
				}
				theirs, form := w.form(w.acme, "theirs"), w.form(w.acme, "alike")
				w.saves(ada, theirs, of)
				if !isMembers {
					w.saysYes(w.rawLink(of))
				}
				w.message(theirs, "zz-theirs.")
				if n := w.told("zz-theirs."); n != 1 {
					t.Fatalf("ORG-R20 %q has %d emails of a message, want one, or this tests nothing", of, n)
				}

				w.saves(ada, form, other)
				asSaid(t, "ORG-AC36", "the settings with "+other, w.settings(ada, form).reads(), "gets no emails yet.")
				w.message(form, "zz-alike.")
				if n := w.told("zz-alike."); n != 0 {
					t.Errorf("ORG-R20 %q is known here, and %q gets %d emails of a message without a yes", of, other, n)
				}
			})
		}
	}
}

// TestADomainIsOneInAnyLetters: with the sign for kelvin, or in the capitals of any alphabet, it
// is the same mailbox, so nothing is asked twice.
func TestADomainIsOneInAnyLetters(t *testing.T) { // ORG-AC36, ORG-R20
	t.Parallel()
	w := spells(t)
	ada := w.as(w.ada, w.acme)
	for _, email := range []string{"jo@thin\u212a.example", "jo@b\u00fccher.example"} {
		who, _, _ := w.outsider(email, "")
		w.joins(who, w.acme, w.ada)
	}
	w.saves(ada, w.form(w.acme, "first"), "mike@think.example")
	w.saysYes(w.link("mike@think.example", 1))
	for form, typed := range map[string]string{"said": "MIKE@thin\u212a.example", "kelvin": "JO@thin\u212a.example", "plain": "jo@THINK.example",
		"umlaut": "Jo@B\u00dcCHER.EXAMPLE"} {
		after := w.saves(ada, w.form(w.acme, form), typed)
		notSaid(t, "ORG-R20", "saving "+typed, notices(after)+" "+w.settings(ada, form).reads(), "We sent a link", "gets no emails yet")
		w.message(form, "zz-"+form+".")
		if n := w.told("zz-" + form + "."); n != 1 {
			t.Errorf("ORG-R20 the form that writes to %q has %d emails of a message, want one", typed, n)
		}
	}
}
