package service_test

import (
	"fmt"
	"testing"
	"time"
)

// A domain beyond ASCII has many spellings that nothing here maps onto one (sender.CountedBox).
const (
	inBooks   = "sales@bücher.example"
	inLetters = "sales@xn--bcher-kva.example" // the same domain, as the internet asks for it
	inWide    = "sales@ｂücher.example"        // and in a wide letter
	inMills   = "sales@müller.example"        // another's
)

// TestANoHoldsHoweverADomainIsWritten: no spelling is a way round it, in either direction.
func TestANoHoldsHoweverADomainIsWritten(t *testing.T) { // LCH-R19, LCH-AC18
	t.Parallel()
	for _, said := range []string{inBooks, inLetters} {
		w, id, _ := ofLind(t, said)
		w.saysNo(w.endsAt(id, said))
		every := []string{inLetters, inWide, inBooks}
		for n, asked := range every {
			for _, one := range every {
				w.byItself("after the no of "+said, id, one)
			}
			w.presses(fmt.Sprintf("link %d after the no of %s", n+1, said), id, asked, true)
			for _, one := range every {
				w.presses(fmt.Sprintf("right after link %d", n+1), id, one, false)
			}
			w.now = w.now.Add(day)
		}
		for _, one := range every {
			w.mayAsk("after three links", id, one, time.Time{}, true)
			w.presses("after three links", id, one, false)
		}
	}
}

// TestAYesAtAnotherDomainEndsNoNo: what is held together for a no may be two people, and one can't take back
// the other's.
func TestAYesAtAnotherDomainEndsNoNo(t *testing.T) { // LCH-R19, ACT-R22
	t.Parallel()
	w, id, _ := ofLind(t, inBooks)
	w.saysNo(w.endsAt(id, inBooks))
	link := w.presses("another's", id, inMills, true)
	w.must(third(w.SayYes(link.Secret)))
	w.answered("after the yes", id, inMills, false, true)
	w.answered("after a yes at another domain", id, inBooks, true, false)
	w.byItself("after a yes at another domain", id, inBooks)
	w.presses("after a yes at another domain", id, inBooks, false)
}
