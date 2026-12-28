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
	for name, one := range map[string]struct{ has, noted, choice, is string }{
		"an end, and a smaller plan is refused":           {"big", "nothing", "a smaller plan", "big; then nothing"},
		"a stop of an extra, and a smaller plan is":       {"big mail", "big", "a smaller plan", "big mail; then big"},
		"an end, and a bigger plan is refused":            {"small", "nothing", "a bigger plan", "small; then nothing"},
		"nothing is noted, and a smaller plan is refused": {"big", "", "a smaller plan", "big"},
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
						changing, dead := 0, false
						way.mu.Lock()
						way.meets = func(n int) (cut, lost bool) {
							way.mu.Lock()
							defer way.mu.Unlock()
							if dead {
								return true, false
							}
							if strings.HasPrefix(way.came[n-1], "GET ") {
								return false, false
							}
							if changing++; changing != step {
								return false, false
							}
							dead = true
							return !answerLost, answerLost
						}
						way.mu.Unlock()
						b.presses1(path, form)
						b.lastsUntilDone()
						b.r.stops()
						way.mu.Lock()
						way.meets = nil
						way.mu.Unlock()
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
						// A refused schedule is left only where it holds an end, or notes nothing: such a
						// one lets go by itself at the turn.
						held, _ := b.stripe.Does("GET", "subscriptions/"+b.standing(0).Subscription)["schedule"].(string)
						if held != "" && !strings.Contains(one.is, "; then ") {
							k := b.stripe.Does("GET", "subscription_schedules/"+held)
							phases, _ := k["phases"].([]any)
							first := fmt.Sprint(priceAt(phases, 0))
							if k["end_behavior"] != "release" || first != fmt.Sprint(priceAt(phases, len(phases)-1)) {
								t.Errorf("Q7 a schedule that notes something stays at Stripe: %v", k)
							}
						}
					})
				})
			}
		}
	}
}

// priceAt is what a phase of a schedule has.
func priceAt(phases []any, n int) (prices []any) {
	phase, _ := phases[n].(map[string]any)
	items, _ := phase["items"].([]any)
	for _, one := range items {
		item, _ := one.(map[string]any)
		prices = append(prices, item["price"])
	}
	return prices
}
