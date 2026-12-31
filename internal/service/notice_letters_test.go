package service_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/service"
)

// spellings are those of one mailbox, however its domain is written: the internet reads each as the
// first (UTS 46). A new version of Go that reads one otherwise is seen here.
var spellings = map[string][]string{
	"with ü": {"sales@bücher.example", "sales@xn--bcher-kva.example", "sales+jobs@bücher.example", "sales@bu\u0308cher.example", "sales@\uff42ücher.example",
		"sales@bücher\u3002example", "sales@bü\u00adcher.example"},
	"at Gmail": {"jane.doe@gmail.com", "janedoe@\uff47mail.com", "jane.doe@gmail\uff0ecom", "janedoe+a@\U0001d420mail.com", "janedoe@g\u00admail.com", "janedoe@\u24d6mail.com",
		"janedoe@g\ufe0fmail.com", "janedoe@g\u200bmail.com", "janedoe@\uff47ooglemail.com"},
	"in Russian":  {"sales@почта.example", "sales@xn--80a1acny.example", "sales+jobs@xn--80a1acny.example"},
	"in Japanese": {"sales@データ.example", "sales@\uff83\uff9e\uff70\uff80.example", "sales@\u30c6\u3099ータ.example"},
}

// TestARealDomainIsAnAddress, in whatever letters people have one.
func TestARealDomainIsAnAddress(t *testing.T) { // LCH-R19, ORG-R20
	t.Parallel()
	for _, real := range []string{"gmail.com", "bücher.example", "xn--bcher-kva.example", "straße.example", "łódź.example", "paral·lel.example", "nərgiz.example", "ɔɛ.example",
		"việt.example", "почта.example", "ελλάδα.example", "データ.example", "ス・ト.example", "मेल.example", "한국.example", "بريد.example", "نامه\u200cای.example", "צה״ל.example", "i❤.example"} {
		if _, ok := service.Written("jane@" + real); !ok {
			t.Errorf("LCH-R19 jane@%s is no address, want one", real)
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

// TestADomainThatCanNotBeLookedUpIsNoAddress: an older mail server may still read it as another.
func TestADomainThatCanNotBeLookedUpIsNoAddress(t *testing.T) { // LCH-R19
	t.Parallel()
	for _, none := range []string{"g\u200dmail.com", "g\u200cmail.com", "g\u202email.com", "g\U000e0001mail.com", "\uff47mail.com%41"} {
		if key, ok := service.Written("jane@" + none); ok {
			t.Errorf("LCH-R19 jane@%+q is the address %+q, want none", none, key)
		}
	}
}
