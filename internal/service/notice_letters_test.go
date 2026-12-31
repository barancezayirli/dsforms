package service_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/service"
)

// spellings are those of one mailbox whose domain is beyond ASCII.
var spellings = map[string][]string{
	"with ü":     {"sales@bücher.example", "sales@xn--bcher-kva.example", "sales+jobs@bücher.example"},
	"in Russian": {"sales@почта.example", "sales@xn--80a1acny.example", "sales+jobs@xn--80a1acny.example"},
}

// TestADomainInOtherLettersIsNoAddress: the internet reads each as a plain one, which may have said no.
func TestADomainInOtherLettersIsNoAddress(t *testing.T) { // LCH-R19
	t.Parallel()
	for _, plain := range []string{"jane@gmail.com", "jane@bücher.example", "jane@BÜCHER.example", "jane@xn--bcher-kva.example", "jane@straße.example", "jane@łódź.example",
		"jane@việt.example", "jane@почта.example", "jane@ελλάδα.example", "jane@例え.example", "jane@データ.example", "jane@मेल.example", "jane@한국.example", "jane@بريد.example"} {
		if _, ok := service.Written(plain); !ok {
			t.Errorf("LCH-R19 %s is no address, want one", plain)
		}
	}
	for _, odd := range []string{"\uff47mail.com", "\uff27mail.com", "gmail\uff0ecom", "gmail\u3002com", "gmail\uff61com", "\U0001d420mail.com", "\u24d6mail.com", "g\u00admail.com",
		"g\u200bmail.com", "gma\u2071l.com", "gmai\u02e1.com", "\u1d4dmail.com", "gma\u2170l.com", "bu\u0308cher.example", "\ufb01sch.example", "bo\u017f.example", "\U0001f1e6b.example", "x\u00b2.example"} {
		if key, ok := service.Written("jane@" + odd); ok {
			t.Errorf("LCH-R19 jane@%+q is the address %+q, want none", odd, key)
		}
	}
}

// TestANoHoldsHoweverADomainIsWritten: none is a way round it, whichever said it.
func TestANoHoldsHoweverADomainIsWritten(t *testing.T) { // LCH-R19, LCH-AC18
	t.Parallel()
	for what, every := range spellings {
		for _, said := range every {
			w, id, _ := ofLind(t, said)
			w.saysNo(w.endsAt(id, said))
			for n := range 3 {
				for _, one := range every {
					w.byItself(what+", after the no of "+said, id, one)
				}
				asked := every[len(every)-1-n]
				w.presses(fmt.Sprintf("link %d after the no of %s", n+1, said), id, asked, true)
				for _, one := range every {
					w.presses(fmt.Sprintf("right after link %d, to %+q", n+1, asked), id, one, false)
				}
				w.now = w.now.Add(day)
			}
			for _, one := range every {
				w.mayAsk("after three links", id, one, time.Time{}, true)
			}
		}
	}
}

// TestAnotherDomainIsAnotherPerson, however much alike the two are written: the no of one says nothing of the other, and
// the yes of one takes back nothing of the other's.
func TestAnotherDomainIsAnotherPerson(t *testing.T) { // LCH-R19, LCH-AC18, ACT-R22
	t.Parallel()
	for said, other := range map[string]string{"info@bücher.example": "info@müller.example", "info@strasse.example": "info@straße.example", "info@apple.example": "info@\u0430pple.example"} {
		w, id, _ := ofLind(t, said)
		w.saysNo(w.endsAt(id, said))
		w.itsThree("after its no", id, said)
		w.answered("of whom nothing was asked", id, other, false, false)
		w.mayAsk("of whom nothing was asked", id, other, time.Time{}, false)
		link, err := w.NewNoticeLink(id, other, w.now.Add(7*day), false, oneMore)
		w.must(err)
		w.must(link.Sent())
		w.must(third(w.SayYes(link.Secret)))
		w.answered("after its yes", id, other, false, true)
		w.answered("after a yes at another domain", id, said, true, false)
		w.mayAsk("after a yes at another domain", id, said, time.Time{}, true)
	}
}
