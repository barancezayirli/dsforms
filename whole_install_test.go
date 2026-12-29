package main

import (
	"net/http"
	"slices"
	"strings"
	"testing"
)

// The whole of phase 4 on an install (T46; ACT-AC50): each part is tested alone, here they work together.

// TestAMessageGoesAllTheWay: from the ready-made form on another site through each kind of step to the freebie,
// which is as large as one may be.
func TestAMessageGoesAllTheWay(t *testing.T) { // ACT-AC50, R23
	t.Parallel()
	file := someBytes(tenMegabytes)
	o, c := wholeWay(t, true, file)
	const who, asks = "elif@example.com", "the price list, please" // as typedBy has it
	v, page := fillsInThere(t, c.r, 1, "f1", typedBy("Elif Demir", who))
	id := value(t, c.s.DB(), "SELECT id FROM submissions")
	c.tries(id)

	o.has("ACT-AC50", who, theWholeWay...)
	for way, texts := range o.reached(who) {
		if told := way != "waitlist" && way != "freebie"; told && !strings.Contains(texts[0], asks) {
			t.Errorf("ACT-AC50 what came by %q has nothing of the message: %q", way, texts[0])
		}
	}
	c.hasPeople("ACT-AC50", "Elif Demir <"+who+">")
	if got := peopleOf(t, c.s, "w1"); !slices.Equal(got, []string{"1 " + who + " Elif Demir"}) {
		t.Errorf("ACT-AC50 on the waitlist there are %q", got)
	}
	saysTheWay(t, "ACT-AC50", c.opens(id), nil)

	if page = must(t, v.get(page.path), http.StatusOK); !strings.Contains(page.words, hereItIs) || !strings.Contains(page.words, alsoSent+who) {
		t.Errorf("ACT-AC50 the visitor lands on %s, which says %q", page.path, page.words)
	}
	isDownload(t, "ACT-AC50", v.get(page.path+"/file"), "Price list 2027.pdf", file)
	givesTheFile(t, c.r, "ACT-AC50", gotBy(t, o.box, "ACT-AC50", who, 2)[1], "Price list 2027.pdf", file)
}
