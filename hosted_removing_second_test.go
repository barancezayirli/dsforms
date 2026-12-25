package main

import (
	"net/url"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// TestWhoeverPressesSecondReadsThatItIsDeleted, as the first one does: a double click, whose second
// answer is the one that a browser shows, and another owner who had the question open. The page
// leads each of them on to where they have something.
func TestWhoeverPressesSecondReadsThatItIsDeleted(t *testing.T) { // PAY-AC36, ORG-AC11, org.delete.done
	t.Parallel()
	for how, other := range map[string]func(h *hosted, ada *visitor) *visitor{
		"a double click": func(_ *hosted, ada *visitor) *visitor { return ada.twin() },
		"another owner": func(h *hosted, _ *visitor) *visitor {
			h.becomes(h.mia, h.acme, roles.Owner)
			return h.as(h.mia, h.acme)
		},
	} {
		for when, atOnce := range map[string]bool{"at the same moment": true, "a moment later": false} {
			t.Run(how+", "+when, func(t *testing.T) {
				t.Parallel()
				rounds := 1
				if atOnce {
					rounds = 5 // or the presses may miss each other
				}
				for range rounds {
					h := theService(t, withContact)
					ada := h.as(h.ada, h.acme)
					second := other(h, ada)
					page, its := ada.asksToRemove(), second.asksToRemove()
					presses := func(v *visitor, page answer) answer {
						return plainly(v.lands(v.post(v.typesName(page, acmeName))))
					}
					var first, last answer
					if atOnce {
						got := make(chan answer, 1)
						go func() { got <- presses(ada, page) }()
						last = presses(second, its)
						first = support.Within(t, support.Hangs, got, "the answer to a press")
					} else {
						first = presses(ada, page)
						h.settled()
						last = presses(second, its)
					}
					h.settled()
					for who, a := range map[string]answer{"the first": first, "the second": last} {
						a.saysAll(t, "PAY-AC36 "+how+" "+when+", to "+who, acmeName+" is deleted", "Its forms no longer accept messages. Your own account is still here.")
					}
					h.isLeft(t, "pressed twice", h.acme, false)
					h.isLeft(t, "pressed twice, the other", h.box, true)
				}
			})
		}
	}
}

// TestAnAddressOfADeletedOrganizationTellsNothing, whoever opens it, also those who were in it: it
// is answered as one that never was. So is a stranger who presses the button.
func TestAnAddressOfADeletedOrganizationTellsNothing(t *testing.T) { // PAY-AC37, ORG-R6, ORG-AC9
	t.Parallel()
	h := theService(t, withContact)
	h.becomes(h.mia, h.acme, roles.Owner)
	ada, mia := h.as(h.ada, h.acme), h.as(h.mia, h.acme)
	ada.removesIt(acmeName).saysAll(t, "PAY-AC36", acmeName+" is deleted")
	h.settled()
	for who, v := range map[string]*visitor{"who deleted it": ada.twin(), "another owner": mia, "an owner of another": h.as(h.ben, h.acme), "nobody": h.browser()} {
		for _, path := range []string{"/admin", removePage, dataPage} {
			a := v.get(rootOf(h.acme) + path)
			if is := sameAnswer(asIfAt(a, h.acme), asIfAt(v.get(rootOf(neverWas)+path), neverWas)); is != "" {
				t.Errorf("ORG-R6 to %s %s of a deleted one is not as of one that never was: %s", who, path, is)
			}
			if strings.Contains(a.body, " is deleted") {
				t.Errorf("PAY-AC36 to %s %s says that something is deleted", who, path)
			}
		}
	}
	ben, form := h.as(h.ben, h.acme), url.Values{"name": {acmeName}}
	if is := sameAnswer(asIfAt(ben.post(rootOf(h.acme)+removePage, form), h.acme), asIfAt(ben.post(rootOf(neverWas)+removePage, form), neverWas)); is != "" {
		t.Errorf("ORG-R6 the button tells a stranger that there was one: %s", is)
	}
}
