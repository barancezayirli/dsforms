package hosted_test

import (
	"context"
	"fmt"
	"go/ast"
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/astcheck"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
)

// Something is noted here to be ended or given back, and before it is done somebody at Stripe gives that
// subscription to another organization, or takes its organization away (T31). Whose it is by then is what
// counts. What is expected comes from PAY-R14, PAY-R16, PAY-AC3, PAY-AC32 and PAY-AC37, the design's E6,
// E18 and E23, what was found of T31 (R1 to R3), and of a suspension LCH-R14 and E8. The drivers are in second_refused_test.go,
// removing_test.go, failed_test.go and paid_back_test.go.

// choseAnEnd is an end that the owner of organization 0 chose and that Stripe hasn't answered for.
func (s *shop) choseAnEnd(subscription string) {
	s.t.Helper()
	s.by(func(m *service.Main) error {
		is, err := m.Standing(s.ids[0])
		if err != nil {
			return err
		}
		return m.KeepPaidChange(s.ids[0], service.PaidChange{Key: "zz-cancel", Kind: service.ChangeLess, After: []pay.Price{}, Held: is.Prices, Turn: is.PaidUntil, Subscription: subscription})
	})
}

// moving is a shop in which something of a subscription is noted to be done, and isn't done yet. mended is
// what has it done.
type moving struct {
	ready
	mended func()
	gone   bool // organization 0 was deleted
}

// aWay is a way in which something is ended or given back by a note of ours: which note it is, a type of
// package service, and which function of the program goes by it. One that no line names is found by the
// test below.
type aWay struct {
	note, by string
	makes    func(t *testing.T) moving
	// a change of it went back, which the other one's own look may put back too: only that it goes on counts
	undone bool
}

const (
	noEnd  = "DELETE *"
	noPost = "POST *"
)

// waysToEnd has a line for each of them. Whoever adds a way adds its line here.
var waysToEnd = map[string]aWay{
	"a second one is to be ended": {note: "Second", by: "endSecond", makes: func(t *testing.T) moving { return besideTheFirst(t, noEnd, false) }},
	"a second one has ended, and what was paid twice is to go back": {note: "Second", by: "owed",
		makes: func(t *testing.T) moving { return besideTheFirst(t, backTo, false) }},
	"a second one is to be ended, and the first is deleted": {note: "Second", by: "endSeconds",
		makes: func(t *testing.T) moving { return besideTheFirst(t, noEnd, true) }},
	"a second one has ended, its money is to go back, and the first is deleted": {note: "Second", by: "endSeconds",
		makes: func(t *testing.T) moving { return besideTheFirst(t, backTo, true) }},
	"one for nobody is to be ended":                         {note: "Second", by: "endForNobody", makes: func(t *testing.T) moving { return paidForNobody(t, noEnd) }},
	"one for nobody has ended, and its money is to go back": {note: "Second", by: "endForNobody", makes: func(t *testing.T) moving { return paidForNobody(t, backTo) }},
	"that of a deleted one is to be ended": {note: "Deleted", by: "endDeleted", makes: func(t *testing.T) moving {
		x := twoOf(t, stripetest.Good, "small", "mail")
		x.cancelsIt(x.subscription)
		x.heard(x.r)
		return x.isDeletedWithout(noEnd)
	}},
	"that of a deleted one, whose month went back, and what was paid since is to": {note: "Deleted", by: "endDeleted", makes: func(t *testing.T) moving {
		x := twoOf(t, stripetest.Good, "small")
		x.changesTo(x.subscription, "small", "mail")
		x.cancelsIt(x.subscription)
		x.heard(x.r)
		x.paysBack(x.customer, 1, 0)
		x.unheard()
		return x.isDeletedWithout(backTo)
	}},
	"that of a deleted one was being ended for want of a payment": {note: "Deleted", by: "endDeleted", makes: func(t *testing.T) moving {
		x := unpaid(t)
		x.cancelsIt(x.subscription)
		x.heard(x.r)
		x.goesOnTo(x.r, twoWeeks.Add(-time.Minute))
		mended := x.stripe.Breaks(noEnd, stripetest.Away)
		x.at(twoWeeks.Add(time.Minute))
		x.r.minute()
		x.isBeingEnded()
		x.must(x.r.deletes(0))
		x.r.settled()
		return moving{x, mended, true}
	}},
	"it is being ended for want of a payment": {note: "Missing", by: "whatIsMissing", makes: func(t *testing.T) moving {
		x := unpaid(t)
		x.goesOnTo(x.r, twoWeeks.Add(-time.Minute))
		mended := x.stripe.Breaks(noEnd, stripetest.Away)
		x.at(twoWeeks.Add(time.Minute))
		x.r.minute()
		x.isBeingEnded()
		return moving{x, mended, false}
	}},
	"it is to be ended for want of a payment in four days": {note: "Missing", by: "whatIsMissing", makes: func(t *testing.T) moving {
		x := unpaid(t)
		x.goesOnTo(x.r, twoWeeks.Add(-4*day))
		return moving{x, func() { x.goesOnTo(x.r, twoWeeks.Add(time.Hour)) }, false}
	}},
	"it was ended for want of a payment, and what was paid since is to go back": {note: "Missing", by: "whatIsMissing", makes: func(t *testing.T) moving {
		x := twoOf(t, stripetest.Disputed, "small", "mail")
		x.paysWith(x.customer, stripetest.Good)
		x.leapsTo(x.r, march.Add(14*day-2*time.Hour))
		mended := x.stripe.Breaks(backTo, stripetest.Away)
		x.at(march.Add(14*day + time.Minute))
		x.r.minute()
		return moving{x, mended, false}
	}},
	"its month went back, and what was paid since is to": {note: "Missing", by: "whatIsMissing", makes: func(t *testing.T) moving {
		x := twoOf(t, stripetest.Good, "small")
		x.changesTo(x.subscription, "small", "mail")
		x.heard(x.r)
		mended := x.stripe.Breaks(backTo, stripetest.Away)
		x.paysBack(x.customer, 1, 0)
		x.heard(x.r)
		return moving{x, mended, false}
	}},
	"a change of it went back, and an end was chosen for the month that has begun": {note: "PaidChange", by: "putBackTurned", undone: true, makes: func(t *testing.T) moving {
		x := twoOf(t, stripetest.Good, "small")
		x.leapsTo(x.r, march.Add(10*day))
		x.changesTo(x.subscription, "big")
		x.heard(x.r)
		posts := x.stripe.Breaks(noPost, stripetest.Away)
		x.paysBack(x.customer, 0, 0)
		x.heard(x.r)
		x.by(func(m *service.Main) error {
			c, err := m.PaidChange(x.ids[0])
			if err != nil || c.Kind != service.ChangeBack {
				t.Fatalf("noted is %+v (%v), want a change to put back, or this tests nothing", c, err)
			}
			c.Later = []pay.Price{}
			return m.KeepPaidChange(x.ids[0], c)
		})
		x.at(noonOfApril)
		x.unheard()
		return moving{x, posts, false}
	}},
	"a cheaper purchase came late, and is to be undone": {note: "PaidChange", by: "backToNewer", undone: true, makes: func(t *testing.T) moving { return cameLate(t, cheaperLate, noPost) }},
	"a dearer purchase came late, and is to go back":    {note: "PaidChange", by: "backToNewer", undone: true, makes: func(t *testing.T) moving { return cameLate(t, dearerLate, noPost) }},
	"an end that was chosen waits for Stripe": {note: "PaidChange", by: "finishOne", makes: func(t *testing.T) moving {
		x := twoOf(t, stripetest.Good, "small")
		posts := x.stripe.Breaks(noPost, stripetest.Away)
		x.choseAnEnd(x.subscription)
		if x.lookedAt(x.r, 0) == nil {
			t.Fatal("Stripe is away, and the end that was chosen went through, so this tests nothing")
		}
		return moving{x, posts, false}
	}},
	// What a suspension ends or gives back goes by the log, which names no subscription: it is whatever
	// Stripe says is the organization's at that moment.
	"it was bought while its organization is suspended, and is to be ended": {note: "LogLine", by: "forDeed",
		makes: func(t *testing.T) moving { return boughtSuspended(t, noEnd) }},
	"it was bought while its organization is suspended and has ended, and its money is to go back": {note: "LogLine", by: "forDeed",
		makes: func(t *testing.T) moving { return boughtSuspended(t, backTo) }},
	"what was paid for it while its organization is suspended is to go back": {note: "LogLine", by: "forDeed",
		makes: func(t *testing.T) moving { return paidSuspended(t) }},
	"what was paid for it in a suspension that is over is still to go back": {note: "LogLine", by: "forDeed", makes: func(t *testing.T) moving {
		x := paidSuspended(t)
		x.at(x.now().Add(time.Hour))
		x.restores(0)
		x.r.turn()
		return x
	}},
}

// boughtSuspended is Small that was bought for an organization that is suspended, while Stripe doesn't take
// such a request.
func boughtSuspended(t *testing.T, match string) moving {
	t.Helper()
	s, r := opensAt(t, 2, march)
	s.suspends(0)
	r.turn()
	s.at(march.Add(time.Hour))
	mended := s.stripe.Breaks(match, stripetest.Away)
	customer, subscription := s.buys(0, "small")
	x := ready{nil, s, r, customer, subscription}
	x.heard(r)
	return moving{x, mended, false}
}

// paidSuspended is an extra that was paid for while the organization is suspended, and Stripe doesn't take
// that it goes back.
func paidSuspended(t *testing.T) moving {
	t.Helper()
	x := twoOf(t, stripetest.Good, "small")
	x.suspends(0)
	x.r.turn()
	x.at(x.now().Add(time.Hour))
	mended := x.stripe.Breaks(backTo, stripetest.Away)
	x.changesTo(x.subscription, "small", "mail")
	x.heard(x.r)
	return moving{x, mended, false}
}

// twoOf is a service with two organizations, of which the first one pays for these.
func twoOf(t *testing.T, with stripetest.Card, products ...string) ready {
	t.Helper()
	s, r := opensAt(t, 2, march)
	customer, subscription := s.stripe.Bought(s.ids[0], with, s.priced(products...)...)
	x := ready{nil, s, r, customer, subscription}
	x.heard(r)
	x.at(march.Add(time.Hour))
	return x
}

func unpaid(t *testing.T) ready {
	t.Helper()
	s, r, customer, subscription := owing(t, 2, stripetest.Refused)
	return ready{nil, s, r, customer, subscription}
}

// isBeingEnded fails where it isn't noted that it is being ended for want of a payment.
func (x ready) isBeingEnded() {
	x.t.Helper()
	x.by(func(m *service.Main) error {
		is, err := m.Missing(x.ids[0])
		if !is.Ending || is.Subscription != x.subscription {
			x.t.Fatalf("missing is %+v, want that it is being ended, or this tests nothing", is)
		}
		return err
	})
}

// isDeletedWithout deletes organization 0 while Stripe doesn't take such a request.
func (x ready) isDeletedWithout(match string) moving {
	x.t.Helper()
	mended := x.stripe.Breaks(match, stripetest.Away)
	x.at(x.now().Add(time.Minute))
	x.must(x.r.deletes(0))
	x.r.settled()
	return moving{x, mended, true}
}

// besideTheFirst is Big that was bought beside Small as another customer, while Stripe doesn't take such a
// request.
func besideTheFirst(t *testing.T, match string, deleted bool) moving {
	t.Helper()
	x := twoOf(t, stripetest.Good, "small")
	first := x.subscription
	mended := x.stripe.Breaks(match, stripetest.Away)
	x.customer, x.subscription = x.buys(0, "big")
	x.heard(x.r)
	x.isNoted("")
	if deleted {
		x.cancelsUnheard(first)
		x.at(x.now().Add(time.Minute))
		x.must(x.r.deletes(0))
		x.r.settled()
	}
	return moving{x, mended, deleted}
}

// cancelsUnheard is an end that Stripe has, and whose answer is lost.
func (x ready) cancelsUnheard(subscription string) {
	x.t.Helper()
	x.shop.cancels(subscription)
	x.choseAnEnd(subscription)
}

// paidForNobody is Big for an organization that is deleted by then, while Stripe doesn't take such a
// request.
func paidForNobody(t *testing.T, match string) moving {
	t.Helper()
	s, r := opensAt(t, 2, march)
	s.must(r.deletes(0))
	r.settled()
	s.at(march.Add(time.Hour))
	mended := s.stripe.Breaks(match, stripetest.Away)
	customer, subscription := s.buys(0, "big")
	x := ready{nil, s, r, customer, subscription}
	x.heard(r)
	x.isNoted("")
	return moving{x, mended, true}
}

// isNoted fails unless the subscription is noted to be ended. With a word, it fails where it is.
func (x ready) isNoted(not string) {
	x.t.Helper()
	x.by(func(m *service.Main) error {
		all, err := m.Seconds()
		if is := slices.ContainsFunc(all, func(n service.Second) bool { return n.Subscription == x.subscription }); is != (not == "") {
			x.t.Errorf("T31 %s noted to be ended is it: %v", not, is)
		}
		return err
	})
}

// stands is all of a subscription at Stripe that a note of ours could change.
func (x ready) stands() (is string, kept int) {
	x.t.Helper()
	of := x.stripe.Does("GET", "subscriptions/"+x.subscription)
	return fmt.Sprintf("%v, %s, ends %v, %d open", of["status"], x.itemsThere(x.subscription), of["cancel_at_period_end"], len(x.invoices(x.customer, "open"))), x.kept(x.customer)
}

// isMoved is givesAway, and the service hears of it.
func (x ready) isMoved() {
	x.t.Helper()
	x.givesAway()
	x.hears(x.r)
	x.r.catchesUp()
}

// givesAway is somebody at Stripe who gives the subscription to organization 1. It goes on from there, and
// what is open is paid.
func (x ready) givesAway() {
	x.t.Helper()
	form := []string{"metadata[organization]", x.ids[1]}
	if x.status(x.subscription) != "canceled" {
		form = append(form, "cancel_at_period_end", "false")
	}
	if got := x.stripe.Does("POST", "subscriptions/"+x.subscription, form...); got["error"] != nil {
		x.t.Fatalf("Stripe refuses to give it to another one: %v", got["error"])
	}
	for _, page := range x.invoices(x.customer, "open") {
		x.must(x.stripe.Pays(page, stripetest.Good))
	}
}

var saysItEnded = regexp.MustCompile(`(was|is|has) ended|not all given back`)

// TestWhatIsOfAnotherOrganizationByNowIsLeftAlone, whichever note of ours would end it or give it back:
// nothing of it changes, the other one has what it is for, and the note is gone. Without the move the same
// is ended or given back, or the line tests nothing.
func TestWhatIsOfAnotherOrganizationByNowIsLeftAlone(t *testing.T) { // PAY-R14, PAY-AC32, PAY-AC37, design E6, E18, E23, T31 R2
	t.Parallel()
	for name, way := range waysToEnd {
		for _, moved := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, moved %v", name, moved), func(t *testing.T) {
				t.Parallel()
				x := way.makes(t)
				was, kept := x.stands()
				if moved {
					x.isMoved()
					was, kept = x.stands()
				}
				told := len(x.written())
				x.mended()
				for range 3 {
					x.sleeps(x.r)
					x.r.minute()
				}
				x.r.stops()
				x.r = x.opens()
				x.sleeps(x.r)
				x.r.minute()
				is, keeps := x.stands()
				if !moved {
					if is == was && keeps == kept {
						t.Errorf("nobody else has it, and it is as before: %s, with %d kept. So this line tests nothing", is, keeps)
					}
					return
				}
				if way.undone {
					x.is("T31 R2 it is", x.status(x.subscription), "active")
				} else {
					x.is("T31 R2 it is", is, was)
					if keeps != kept {
						t.Errorf("T31 R2 of what the other one paid %d is kept, want %d", keeps, kept)
					}
				}
				if strings.HasPrefix(is, "active") {
					x.is("T31 R2 the other one has", x.gets(1), has(strings.Fields(x.itemsThere(x.subscription))))
					x.pausedIs("LCH-R14 with the other one", false, x.subscription) // as a suspension may have left it
				}
				for _, one := range x.written()[told:] {
					if saysItEnded.MatchString(one) {
						t.Errorf("T31 R2 nothing was done about it, and whoever runs the service reads:\n%s", one)
					}
				}
				x.isNoted("nights later")
				if x.gone {
					x.nothingButNews("nights later", 0)
					return
				}
				x.by(func(m *service.Main) error {
					missing, err := m.Missing(x.ids[0])
					if err != nil {
						return err
					}
					change, err := m.PaidChange(x.ids[0])
					if missing.Subscription == x.subscription || change.Key != "" && change.Subscription == x.subscription {
						t.Errorf("T31 R2 it is still noted that %+v is missing, or to change %+v", missing, change)
					}
					return err
				})
			})
		}
	}
}

// ---- a way that has no line ----

// endsOrGivesBack are the requests to Stripe with which something ends or money goes back.
var endsOrGivesBack = []string{"EndNow", "PayBack", "PayBackPart", "CancelAtEnd"}

// comesFrom are the functions that may begin a way with a line, and end nothing by themselves: a look, its
// notes, a deletion, the start, the round and the list of what is sold.
var comesFrom = []string{"askAll", "ask", "finish", "second", "endAtStripe", "EndForNobody", "readSold"}

// waysWithoutALine are the functions of a program through which something is ended or given back and that
// no line names. One that stands below functions that are named, and below nothing else, is none.
func waysWithoutALine(files []*ast.File, named []string) (out []string) {
	calls, calledBy := map[string][]string{}, map[string][]string{}
	for _, f := range files {
		for _, d := range f.Decls {
			fn, is := d.(*ast.FuncDecl)
			if !is || fn.Body == nil {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				call, is := n.(*ast.SelectorExpr)
				if !is {
					return true
				}
				// b.endDeleted, o.Behind.endDeleted, or b.o.Till.EndNow, and no method of anything else.
				of := ""
				switch x := call.X.(type) {
				case *ast.Ident:
					of = x.Name
				case *ast.SelectorExpr:
					of = x.Sel.Name
				}
				if from, to := fn.Name.Name, call.Sel.Name; of == "Till" && slices.Contains(endsOrGivesBack, to) || of == "b" || of == "Behind" {
					calls[from], calledBy[to] = append(calls[from], to), append(calledBy[to], from)
				}
				return true
			})
		}
	}
	// upwards from what ends something, and from each way that is named, until a function that is known
	seen := map[string]bool{}
	for next := slices.Concat(endsOrGivesBack, named); len(next) > 0; next = next[1:] {
		for _, from := range calledBy[next[0]] {
			begins := slices.Contains(comesFrom, from)
			if seen[from] || slices.Contains(named, from) || begins && slices.Contains(named, next[0]) {
				continue
			}
			if seen[from] = true; begins || len(calledBy[from]) == 0 {
				out = append(out, from)
				continue
			}
			next = append(next, from)
		}
	}
	slices.Sort(out)
	return out
}

// TestEveryWayToEndSomethingHasItsLine in waysToEnd. The program is read, and then the same with a way
// that has none.
func TestEveryWayToEndSomethingHasItsLine(t *testing.T) { // PAY-R14, T31 R2
	t.Parallel()
	_, program := astcheck.Package(t, ".")
	var named, notes []string
	for _, way := range waysToEnd {
		named, notes = append(named, way.by), append(notes, way.note)
	}
	for what, tc := range map[string]struct {
		more string
		want []string
	}{
		"the program":                   {"", nil},
		"one that asks Stripe itself":   {`func (b *Background) zzNew() { _ = b.o.Till.EndNow(nil, "", "") }`, []string{"zzNew"}},
		"one that goes by a known way":  {`func (b *Background) zzNew() { _ = b.giveBackLate(nil, "", service.Missing{}) }`, []string{"zzNew"}},
		"one that a page begins":        {`func (o *Organization) zzNew() { _ = o.Behind.endSubscription(nil, "", "", "") }`, []string{"zzNew"}},
		"one with a function between":   {"func (b *Background) zzNew() { b.zzOne() }\nfunc (b *Background) zzOne() { _ = b.endSubscription(nil, \"\", \"\", \"\") }", []string{"zzNew"}},
		"one that a look begins":        {"func (b *Background) ask() { b.zzNew() }\nfunc (b *Background) zzNew() { _ = b.endUnpaid(nil, \"\") }", []string{"ask"}},
		"a look that does it by itself": {`func (b *Background) second() { _ = b.o.Till.PayBack(nil, "", "") }`, []string{"second"}},
		"one that a known way goes by":  {"func (b *Background) endDeleted() { b.zzOne() }\nfunc (b *Background) zzOne() { _ = b.endSubscription(nil, \"\", \"\", \"\") }", nil},
	} {
		files := slices.Collect(maps.Values(program))
		if tc.more != "" {
			files = append(files, astcheck.File(t, "package hosted\n"+tc.more))
		}
		if got := waysWithoutALine(files, named); !slices.Equal(got, tc.want) {
			t.Errorf("T31 R2 %s: without a line in waysToEnd are %q, want %q. Add what it ends and what a move to another organization does to it", what, got, tc.want)
		}
	}
	// and each kind of note that names a subscription
	_, kinds := astcheck.Package(t, "../service")
	found := 0
	for _, f := range kinds {
		for name, is := range astcheck.Structs(f) {
			if has, _ := astcheck.FieldNames(is); slices.Contains(has, "Subscription") {
				if found++; !slices.Contains(notes, name) {
					t.Errorf("T31 R2 service.%s names a subscription, and no line of waysToEnd goes by it", name)
				}
			}
		}
	}
	if found < 4 {
		t.Errorf("only %d kinds of notes were found, so this no longer looks for them", found)
	}
}

// ---- it names nobody by now ----

// TestASecondSubscriptionThatNamesNobodyByNowIsToldOf: it was noted beside the one that stands, and then
// somebody at Stripe took its organization away. Whose it is nobody knows, so it isn't ended, and whoever
// runs the service is told once.
func TestASecondSubscriptionThatNamesNobodyByNowIsToldOf(t *testing.T) { // PAY-R14, PAY-R16, PAY-AC3, design E6, E23, T31 R3
	t.Parallel()
	for _, another := range []bool{true, false} { // it was bought as another customer
		for _, news := range []bool{true, false} { // or the night finds it
			t.Run(fmt.Sprintf("as another customer %v, by news %v", another, news), func(t *testing.T) {
				t.Parallel()
				x := twoOf(t, stripetest.Good, "small")
				payer, first := x.customer, x.subscription
				ends := x.stripe.Breaks(noEnd, stripetest.Away)
				if another {
					x.customer, x.subscription = x.buys(0, "big")
				} else {
					x.subscription = x.buysAgain(0, payer, "big")
				}
				x.heard(x.r)
				x.isNoted("")
				x.stripe.Does("POST", "subscriptions/"+x.subscription, "metadata[organization]", "")
				if !news {
					x.unheard()
				}
				ends()
				was, _ := x.stands()
				if news {
					x.heard(x.r)
				}
				for _, when := range []string{"nights later", "after another start"} {
					for range 8 { // each is asked about once a week
						x.sleeps(x.r)
					}
					is, _ := x.stands()
					x.is("T31 R3 "+when+" the one that names nobody is", is, was)
					if back := x.back(x.customer); strings.Trim(back, "0 ") != "" {
						t.Errorf("T31 R3 %s of what was paid for it went back %s", when, back)
					}
					x.is("T31 R3 "+when+" the first one is", x.status(first), "active")
					x.is("T31 R3 "+when+" the organization has", x.gets(0), onSmall)
					if said := x.hasWritten("T31 R3 "+when, 1); !strings.Contains(said, "names no organization") || saysItEnded.MatchString(said) {
						t.Errorf("T31 R3 %s whoever runs the service doesn't read that it names no organization, or that it was ended:\n%s", when, said)
					}
					x.r.stops()
					x.r = x.opens()
				}
			})
		}
	}
}

// ---- it is told of once ----

// TestWhatStripeRefusesIsToldOfOnceThoughTheOrganizationIsDeleted: the plan ended, and its bill can't be
// closed, or what was paid since can't be given back. The deletion meets the same again.
func TestWhatStripeRefusesIsToldOfOnceThoughTheOrganizationIsDeleted(t *testing.T) { // PAY-R16, PAY-AC3, PAY-AC37, design E18, E28, T31 R1
	t.Parallel()
	for name, tc := range map[string]struct {
		refuses string
		makes   func(t *testing.T) ready
	}{
		"the bill": {toClose, func(t *testing.T) ready {
			x := unpaid(t)
			x.goesOnTo(x.r, twoWeeks.Add(-time.Minute))
			x.at(twoWeeks.Add(time.Minute))
			return x
		}},
		"the money": {backTo, func(t *testing.T) ready {
			x := twoOf(t, stripetest.Disputed, "small", "mail")
			x.paysWith(x.customer, stripetest.Good)
			x.leapsTo(x.r, march.Add(14*day-2*time.Hour))
			x.at(march.Add(14*day + time.Minute))
			return x
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			x := tc.makes(t)
			x.stripe.Breaks(tc.refuses, stripetest.Refuses)
			x.r.minute()
			x.sleeps(x.r)
			x.is("T31 R1 the plan has ended, and at Stripe it is", x.status(x.subscription), "canceled")
			said := x.hasWritten("T31 R1 before it is deleted", 1)
			x.must(x.r.Delete(context.Background(), x.ids[0], called(0), x.ada))
			x.r.settled()
			for _, when := range []string{"nights later", "after another start"} {
				for range 3 {
					x.sleeps(x.r)
				}
				if again := x.hasWritten("T31 R1 deleted, "+when, 1); again != said {
					t.Errorf("T31 R1 %s whoever runs the service reads something else of the same:\n%s", when, again)
				}
				x.r.stops()
				x.r = x.opens()
			}
			x.nothingButNews("T31 R1 deleted", 0)
		})
	}
}
