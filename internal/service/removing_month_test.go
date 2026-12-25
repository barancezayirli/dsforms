package service_test

import (
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
)

// TestANoteOfAPaymentForNobodyGoesAfterAMonth: until then the same news of Stripe can come again,
// and would be told a second time. What is not ended, or not told of, stays however old it is, and
// so does what an organization that is there paid twice.
func TestANoteOfAPaymentForNobodyGoesAfterAMonth(t *testing.T) { // PAY-AC37, PAY-AC32, design E23
	t.Parallel()
	const month = 30 * 24 * time.Hour // as long as news of Stripe is known
	w := newWorld(t)
	there := w.organization("Acme", w.account("ada"))
	began := w.now
	back := pay.Money{Amount: 110, Currency: "usd"}
	note := func(subscription, organization string, ended, told bool) {
		t.Helper()
		w.must(w.NoteSecond(service.Second{Subscription: subscription, Customer: "cus_of_" + subscription, Organization: organization}))
		if ended {
			w.must(w.SecondPaidBack(subscription, back))
		}
		if told {
			w.must(w.SecondTold(subscription))
		}
	}
	note("sub_done", "", true, true)
	note("sub_untold", "", true, false)
	note("sub_goes_on", "", false, true)
	note("sub_new", "", false, false)
	note("sub_of_one_there", there, true, true)
	left := func(when string, want ...string) {
		t.Helper()
		w.must(w.RoundDone(w.now))
		for _, one := range []string{"sub_done", "sub_untold", "sub_goes_on", "sub_new", "sub_of_one_there", "sub_later"} {
			has, wanted := len(dbfail.Left(t, w.DB(), one)) > 0, false
			for _, is := range want {
				wanted = wanted || is == one
			}
			if has != wanted {
				t.Errorf("PAY-AC37 %s %s is noted: %v, want %v", when, one, has, wanted)
			}
		}
	}
	all := []string{"sub_done", "sub_untold", "sub_goes_on", "sub_new", "sub_of_one_there"}
	left("the same night", all...)
	w.now = began.Add(month - time.Minute)
	note("sub_later", "", true, true)
	left("a minute before the month is over", append(all, "sub_later")...)
	w.now = began.Add(month + time.Minute)
	left("once the month is over", "sub_untold", "sub_goes_on", "sub_new", "sub_of_one_there", "sub_later")

	// Told and ended later than that, they go with the next night.
	w.must(w.SecondTold("sub_untold"))
	w.must(w.SecondPaidBack("sub_goes_on", back))
	left("with two more done", "sub_new", "sub_of_one_there", "sub_later")
	w.now = began.Add(2 * month)
	left("after another month", "sub_new", "sub_of_one_there")
}
