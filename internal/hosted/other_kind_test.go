package hosted_test

import (
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/pay"
)

// A product at Stripe that was a plan and is an extra by now, or the other way round (the end of phase 3, M6).
// What was sold stays as it was, whoever has it keeps it, and whoever runs the service is told what to mend.
// What is expected comes from planning/specs/payments.md (PAY-R1, PAY-R2, PAY-AC3), the design's E13, and what
// the coordinator decided for the end of phase 3.

// otherKinds are the settings that make another kind of a product, each right for what it is then.
var otherKinds = []struct {
	name, short, called string
	becomes, was        string
}{
	{"an extra that is a plan", "mail", "Email", "formward=plan|place=4|forms=14|users=13|submissions=180|held_days=20|emails=430|agents=yes",
		"formward=extra|place=1|forms=|users=|submissions=|held_days=|emails=430|agents="},
	{"a plan that is an extra", "small", "Small", "formward=extra|place=2|forms=|users=|submissions=|held_days=|emails=40|agents=",
		"formward=plan|place=2|forms=13|users=12|submissions=170|held_days=19|emails=40|agents=yes"},
}

func TestAProductOfAnotherKindIsNotTakenOver(t *testing.T) { // PAY-R1, PAY-R2, PAY-AC3, design E13, phase 3 M6
	t.Parallel()
	for _, one := range otherKinds {
		t.Run(one.name, func(t *testing.T) {
			t.Parallel()
			s, r := opensAt(t, 2, march)
			customer, _ := s.buys(0, "small", "mail")
			s.hears(r)
			r.catchesUp()
			s.is("PAY-AC7 it has", s.gets(0), hadAll)
			s.sets(one.short, one.becomes)
			s.hears(r)
			for range 3 {
				r.catchesUp()
			}
			s.is("PAY-R2 on sale are", s.sold(), asSetUp)
			s.names("the email about it", s.hasWritten("of another kind", 1), "Something to mend in Stripe", one.called, "formward")

			// Whoever has it keeps it, and whoever pays for it now has it.
			s.buys(1, "small", "mail")
			s.hears(r)
			r.catchesUp()
			s.must(s.lookedAt(r, 0))
			s.must(s.lookedAt(r, 1))
			for n := range 2 {
				s.is("PAY-R1 while it is so it has", s.gets(n), hadAll)
				if is := s.standing(n); is.State != pay.Active || len(is.Prices) != 2 {
					t.Errorf("PAY-R1 while it is so it stands as %v with %d prices, want active with 2", is.State, len(is.Prices))
				}
			}
			s.sleeps(r)
			r.stops()
			r = s.opens()
			s.sleeps(r)
			s.hasWritten("nights later and after another start", 1)
			s.is("PAY-R2 nights later on sale are", s.sold(), asSetUp)
			s.is("PAY-R14 there are", s.money(customer), "1 taken, 0 back")

			s.sets(one.short, one.was)
			s.sets("big", "forms=32")
			s.hears(r)
			r.catchesUp()
			s.is("PAY-AC3 with it mended on sale are", s.sold(), strings.Replace(asSetUp, "Big 31", "Big 32", 1))
			s.is("PAY-AC3 with it mended it has", s.gets(0), hadAll)
			s.hasWritten("with it mended", 1)
		})
	}
}

// TestAProductThatIsNewIsOfEitherKind: nobody was told that it is another, so that is no mistake. Nor is one
// that a product was before anybody took it over.
func TestAProductThatIsNewIsOfEitherKind(t *testing.T) { // PAY-R1, PAY-AC1, phase 3 M6
	t.Parallel()
	s, r := opensAt(t, 1, march)
	s.sells("seats", "Seats", 500, "formward=plan place=9") // half of it, so nothing is taken over
	s.hears(r)
	r.catchesUp()
	s.is("PAY-R2 with half of a plan on sale are", s.sold(), asSetUp)
	s.sets("seats", "formward=extra|place=2|users=3")
	s.hears(r)
	r.catchesUp()
	s.is("PAY-AC1 on sale are", s.sold(), asSetUp+", Seats 0 for 500")
	s.hasWritten("of a product that was made in two steps", 0)
}
