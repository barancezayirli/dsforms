package hosted_test

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

// Many ways through the turn of a month (T67 of phase 6): what an owner, whoever works at Stripe and whoever runs the
// service do on March 31, on April 1 and the day after, with a night between that works or doesn't.
// What is to be told comes from the reckoning here, which knows a plan and two months, and nothing of the program.

// wayOver is organization 0 on such a way, and beside it what is to be told of it.
type wayOver struct {
	*aShape
	big    bool            // has Big, else Small
	paid   map[string]bool // Big, by month
	undone map[string]bool // what was paid for Big is gone, by month
	wish   string          // for the next 1st: "small", "end"
	ended  bool
	closed bool // suspended
	due    int  // differences that are to be told
	month  string
	away   bool // Stripe answers nothing about a subscription
	did    []string
}

var overTheTurnBy = map[string]struct {
	can  func(w *wayOver) bool
	does func(w *wayOver)
}{
	// What is bought again in the month in which it was undone may be right by the night, and may be told before it.
	"bought": {func(w *wayOver) bool { return !w.big && !w.ended && !w.closed && !w.undone[w.month] }, func(w *wayOver) {
		w.changesTo(w.subscription, "big")
		w.heard()
		w.big, w.paid[w.month], w.wish = true, true, ""
	}},
	"undone": {func(w *wayOver) bool { return !w.ended && !w.closed && w.wish == "" && !w.undone[w.month] }, func(w *wayOver) {
		if w.big {
			w.isMovedByHand(w.subscription, "small")
			w.unheard()
		} else {
			w.undoes()
			w.paid[w.month] = true
		}
		w.big, w.undone[w.month] = false, true
		if w.paid[w.month] { // a month in which it was suspended is free
			w.due++
		}
	}},
	"wishes Small": {func(w *wayOver) bool { return w.big && !w.ended && !w.closed && w.wish == "" }, func(w *wayOver) {
		w.later("small")
		w.wish = "small"
	}},
	"ends with the month": {func(w *wayOver) bool { return !w.ended && !w.closed && w.wish == "" }, func(w *wayOver) {
		w.ends()
		w.wish = "end"
	}},
	"ended by hand": {func(w *wayOver) bool { return !w.ended && !w.closed }, func(w *wayOver) {
		w.endsByHand()
		w.ended = true
	}},
	"suspended": {func(w *wayOver) bool { return !w.ended && !w.closed }, func(w *wayOver) {
		w.suspends(0)
		w.r.turn()
		w.closed = true
	}},
	"restored": {func(w *wayOver) bool { return w.closed }, func(w *wayOver) {
		w.restores(0)
		w.r.turn()
		w.closed = false
	}},
}

// answersNoneWhileAway has the program ask Stripe on a way that is cut while it is away.
func (w *wayOver) answersNoneWhileAway() {
	w.r.stops()
	way := &between{to: w.stripe.Transport()}
	way.from(func(n int) (cut, lost bool) {
		return w.away && strings.HasPrefix(way.requests()[n-1], "GET /v1/subscriptions/"), false
	})
	w.r = w.starts(setup{till: w.clientBy(way)})
}

// turns is the 1st at Stripe.
func (w *wayOver) turns() {
	w.month = "April"
	switch w.wish {
	case "small":
		w.big = false
	case "end":
		w.ended = true
	}
	w.wish = ""
	w.paid[w.month] = w.big && !w.closed // else it is free
}

// takes is up to two of the steps, half an hour after each other.
func (w *wayOver) takes(picks *rand.Rand, when string) {
	names := []string{"bought", "undone", "wishes Small", "ends with the month", "ended by hand", "suspended", "restored"}
	for range picks.IntN(3) {
		can := slices.DeleteFunc(slices.Clone(names), func(name string) bool { return !overTheTurnBy[name].can(w) })
		if len(can) == 0 {
			return
		}
		name := can[picks.IntN(len(can))]
		w.did = append(w.did, when+": "+name)
		overTheTurnBy[name].does(w)
		w.at(w.now().Add(day / 48))
	}
}

// night is the next one, which works, or in which Stripe or the mail server doesn't.
func (w *wayOver) night(how string) {
	switch how {
	case "Stripe fails":
		w.away = true
		w.sleeps(w.r)
		w.away = false
	case "the email fails":
		w.refusesTheNight()
	default:
		w.sleeps(w.r)
	}
	w.did = append(w.did, "night: "+how)
}

// goesAWay goes the way of a number, and holds what was told beside the reckoning.
func goesAWay(t *testing.T, seed, number uint64) {
	picks := rand.New(rand.NewPCG(seed, number))
	s, r, all := manyPay(t, 1)
	s.goesOnTo(r, marchThe(31, 6, 0)) // later in the day a purchase is less than Stripe charges at once
	w := &wayOver{aShape: &aShape{shop: s, r: r, customer: s.standing(0).Customer, subscription: all[0]},
		month: "March", paid: map[string]bool{}, undone: map[string]bool{}}
	w.answersNoneWhileAway()
	hows := []string{"works", "Stripe fails", "the email fails"}
	first, second := hows[picks.IntN(3)], "works"
	if first == "works" {
		second = hows[picks.IntN(3)]
	}
	w.takes(picks, "March 31")
	w.night(first)
	s.at(aprilThe(1, 12, 0))
	w.turns()
	if picks.IntN(2) == 0 {
		w.did = append(w.did, "the 1st is heard of")
		w.heard()
	} else {
		w.did = append(w.did, "the 1st is not heard of")
		w.unheard()
	}
	w.takes(picks, "April 1")
	w.night(second)
	s.at(aprilThe(2, 12, 0))
	w.takes(picks, "April 2")
	for range 8 {
		s.sleeps(w.r)
	}
	t.Log(number, strings.Join(w.did, ", "))
	told, want := s.named(0), w.due
	if len(told) > 0 {
		told = strings.Split(strings.Join(told, "; "), "; ")
	}
	least, most := min(want, 1), want // the same of two months may be one line
	if w.closed {                     // of a suspended one it is told only what was told before
		least = 0
	}
	if len(told) < least || len(told) > most || slices.ContainsFunc(told, func(line string) bool { return line != ofSmall }) {
		t.Errorf("LCH-R15 way %d, %s: whoever runs the service was told %q, want %q from %d to %d times", number, strings.Join(w.did, ", "), told, ofSmall, least, most)
	}
}

const waysSeed = 67

// TestManyWaysThroughTheTurnOfAMonth: what was paid and isn't there is told, once, and nothing else is.
func TestManyWaysThroughTheTurnOfAMonth(t *testing.T) { // LCH-R15, LCH-AC14, design E19
	t.Parallel()
	for number := range uint64(100) {
		t.Run(fmt.Sprint(number), func(t *testing.T) { t.Parallel(); goesAWay(t, waysSeed, number) })
	}
}

// manyMoreWays are the numbers after those, in six parts: with a watch for races each takes minutes.
func manyMoreWays(t *testing.T, part uint64) {
	t.Parallel()
	for number := 100 + (part-1)*150; number < 100+part*150; number++ {
		t.Run(fmt.Sprint(number), func(t *testing.T) { t.Parallel(); goesAWay(t, waysSeed, number) })
	}
}

func TestSlow_ManyMoreWaysThroughTheTurnOfAMonth_1(t *testing.T) { manyMoreWays(t, 1) } // LCH-R15, LCH-AC14, design E19
func TestSlow_ManyMoreWaysThroughTheTurnOfAMonth_2(t *testing.T) { manyMoreWays(t, 2) }
func TestSlow_ManyMoreWaysThroughTheTurnOfAMonth_3(t *testing.T) { manyMoreWays(t, 3) }
func TestSlow_ManyMoreWaysThroughTheTurnOfAMonth_4(t *testing.T) { manyMoreWays(t, 4) }
func TestSlow_ManyMoreWaysThroughTheTurnOfAMonth_5(t *testing.T) { manyMoreWays(t, 5) }
func TestSlow_ManyMoreWaysThroughTheTurnOfAMonth_6(t *testing.T) { manyMoreWays(t, 6) }
