package hosted

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"github.com/barancezayirli/formward/internal/service"
)

// TestAnInviteThatTheDatabaseRefusesIsNotCounted: whoever reads that something went wrong tries
// again, and nothing went to the address. Neither what may go to it nor what one organization and
// one person may send in a day is used up, by either button.
func TestAnInviteThatTheDatabaseRefusesIsNotCounted(t *testing.T) { // ORG-AC11, ORG-D17, E15
	t.Parallel()
	const invite, ivy = "/members/invite", "ivy@people.example"
	typed := func(email string) url.Values { return url.Values{"email": {email}, "role": {"member"}} }
	for what, tt := range map[string]struct {
		sent    int // to the address before
		again   bool
		to      func(n int) string
		refused int // times
		then    int // invites that may still go out
	}{
		"to one address, typed":      {to: func(int) string { return ivy }, refused: atOnceToOne + 1, then: atOnceToOne},
		"to one address, sent again": {sent: 1, again: true, to: func(int) string { return ivy }, refused: atOnceToOne + 1, then: atOnceToOne - 1},
		"to many in a day":           {to: func(n int) string { return fmt.Sprintf("a%d@people.example", n) }, refused: aDay + 1, then: 1},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			o := newTeam(t)
			_, err := o.main.SetPlan("first", service.PlanChange{Change: small(9, 99, 9)}) // places for all of them
			o.must(err)
			for range tt.sent {
				o.then(o.at(invite), typed(ivy), http.StatusSeeOther)
			}
			presses := func(n, status int) {
				t.Helper()
				if tt.again {
					o.then(o.at("/members/invites/"+o.waiting(ivy)+"/again"), nothing, status)
				} else {
					o.then(o.at(invite), typed(tt.to(n)), status)
				}
			}
			for _, how := range []string{"INSERT", "UPDATE", "DELETE"} {
				_, err := o.main.DB().Exec("CREATE TRIGGER refuses_" + how + " BEFORE " + how + " ON invites BEGIN SELECT RAISE(ABORT, 'refused'); END")
				o.must(err)
			}
			for n := range tt.refused {
				presses(n, http.StatusInternalServerError)
			}
			if n := len(o.letters.links); n != tt.sent {
				t.Fatalf("E15 %d emails went out, want %d: the database refuses every invite", n, tt.sent)
			}
			for _, how := range []string{"INSERT", "UPDATE", "DELETE"} {
				_, err := o.main.DB().Exec("DROP TRIGGER refuses_" + how)
				o.must(err)
			}
			for n := range tt.then {
				presses(n, http.StatusSeeOther)
			}
			if got := len(o.letters.links) - tt.sent; got != tt.then {
				t.Errorf("ORG-AC11 after %d that the database refused %d invites went out, want %d", tt.refused, got, tt.then)
			}
		})
	}
}
