package main

import (
	"context"
	"testing"
)

// TestAKillBetweenTheFileAndItsNoteMakesItAnew: the file has its name and is not noted as ready
// yet. After the next start it is made once more and is the only one, also where the night comes
// while it is made.
func TestAKillBetweenTheFileAndItsNoteMakesItAnew(t *testing.T) { // PAY-AC33, E20
	t.Parallel()
	s := inSteps()
	h, box := exports(t, s)
	h.as(h.ada, h.acme).makesFile(s)
	mailTo(t, box, h.ada.Username, 1)
	h.settled()
	if _, err := h.main.DB().Exec("UPDATE exports SET state = 'making', until = ''"); err != nil {
		t.Fatal(err)
	}
	s = inSteps()
	h.startsAgain(withExports(s, box))
	h.behind.Start()
	s.half(t)
	h.behind.Round(context.Background())
	if left := h.onTheDisk(); len(left) != 1 {
		t.Errorf("PAY-AC33 while it is made anew there are %q, want the part of the new one", left)
	}
	s.end <- nil
	ada := h.as(h.ada, h.acme)
	if got := ada.loads(ada.comesTo("the file to be there", isThere)).body; got != wholeFile(1) {
		t.Errorf("PAY-AC33 the file made anew is %q", got)
	}
	h.settled()
	if left := h.onTheDisk(); len(left) != 1 {
		t.Errorf("PAY-AC33 there are %q, want one file", left)
	}
}
