package hosted_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/service"
)

// What was noted for the 1st is taken back at Stripe to note something else, or to sell
// something bigger. Where Stripe then doesn't sell it, the note has to be there again, also
// when the program is killed between any two of the steps: here at each request that changes
// something there, before it is sent or before its answer is read.
func TestKilledAtEachStepOfARefusalTheNoteComesBack(t *testing.T) { // PAY-AC13, PAY-AC14, PAY-AC32, design E30, Q7
	t.Parallel()
	for name, one := range map[string]struct {
		has, noted, choice, is string
		april                  int // what the 1st takes
	}{
		"an end, and a smaller plan is refused":           {"big", "nothing", "a smaller plan", "big; then nothing", 0},
		"a stop of an extra, and a smaller plan is":       {"big mail", "big", "a smaller plan", "big mail; then big", 3300},
		"an end, and a bigger plan is refused":            {"small", "nothing", "a bigger plan", "small; then nothing", 0},
		"nothing is noted, and a smaller plan is refused": {"big", "", "a smaller plan", "big", 3300},
	} {
		for _, answerLost := range []bool{false, true} {
			// Past the last step nothing is killed: the loop ends there.
			for step := 1; step <= 12; step++ {
				t.Run(fmt.Sprintf("%s, at step %d, its answer lost %v", name, step, answerLost), func(t *testing.T) {
					t.Parallel()
					whoPays(t, one.has, func(t *testing.T, b *buyer) {
						b.startHasRoom()
						if one.noted != "" {
							b.hasNoted(one.noted)
						}
						wrongTax["it has no tax code"](b.shop, choices[one.choice].wrong)
						b.r.stops()
						way := b.goesBetween()
						b.r = b.starts(setup{till: b.client, polls: day, clock: time.Now})
						b.r.catchesUp()
						path := choices[one.choice].path(b)
						form := b.form(ada, path)
						way.dies(step, answerLost, func(request string) bool { return !strings.HasPrefix(request, "GET ") })
						_ = b.presses1(path, form) // whatever it says as it is killed
						b.lastsUntilDone()
						b.r.stops()
						way.from(nil)
						b.startsAgainAt(b.now().Add(2 * time.Minute))
						b.lastsUntilDone()
						b.hearsAll()
						b.goes(2 * time.Minute)
						b.r.catchesUp()
						b.theNight()
						b.is("Q7 after the kill Stripe has", b.stripeHas(), one.is)
						// What waits now is only the refusal, for the first owner who comes: read once.
						if b.changing().Kind == service.ChangeDenied {
							b.reads("Q7 after the kill", b.opens(ada, thePlan), notDone)
							b.reads("Q7 it was said", b.opens(ada, thePlan), "not: "+notDone)
						}
						b.is("Q7 after the kill there waits", b.changing().Kind, "")
						// A schedule may be left there. Whether it notes something is what the 1st takes.
						paid := b.paid()
						b.itIs(aprilThe(1, 12, 0))
						b.lastsUntilDone()
						b.is("PAY-R8 on April 1 is taken", fmt.Sprint(b.paid()-paid), fmt.Sprint(one.april))
					})
				})
			}
		}
	}
}

// dies is a program that is killed at such a request, before it is sent or before its answer is read. Nothing that it
// sends after that arrives.
func (b *between) dies(at int, answerLost bool, counts func(request string) bool) {
	n, dead := 0, false
	b.mu.Lock()
	defer b.mu.Unlock()
	b.meets = func(is int) (cut, lost bool) {
		b.mu.Lock()
		defer b.mu.Unlock()
		if dead {
			return true, false
		}
		if !counts(b.came[is-1]) {
			return false, false
		}
		if n++; n != at {
			return false, false
		}
		dead = true
		return !answerLost, answerLost
	}
}
