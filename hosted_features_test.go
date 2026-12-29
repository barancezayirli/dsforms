package main

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What a plan has or has not, in the whole program with a Stripe that is made up (T43 of phase 4):
// each page says the same of it, a plan that has less says so before anybody agrees, and what a plan
// loses costs nobody a message. What is expected comes from planning/specs/after-a-submit.md, R23, the
// design's E12, and the epic's T43. The driver is in hosted_counter_test.go and hosted_changing_test.go.
// What the pages of Twenty, of the freebie and of the name say comes with them (T36, T41 and T44).

// featureWord finds a feature on a page. How the three are called there nobody drew.
var featureWord = map[plan.Feature]*regexp.Regexp{
	plan.Agents:  regexp.MustCompile(`(?i)\bagents\b`),
	plan.Twenty:  regexp.MustCompile(`\bTwenty\b`),
	plan.Freebie: regexp.MustCompile(`(?i)\bfreebie\b`),
	plan.OwnName: regexp.MustCompile(`(?i)\bname\b`),
}

// wordOf is featureWord, for one that is added later too: then it fails, and says what to do.
func wordOf(t *testing.T, f plan.Feature) *regexp.Regexp {
	t.Helper()
	if featureWord[f] == nil {
		t.Fatalf("ACT-R23 nothing says how the pages of a plan call %q: add it to featureWord, and to those pages", f)
	}
	return featureWord[f]
}

// sets is a product's features in Stripe from now on, as "metadata[agents]", "yes" and so on.
func (c *counter) sets(short string, has func(plan.Feature) bool) {
	c.t.Helper()
	var form []string
	for _, f := range plan.AllFeatures {
		form = append(form, "metadata["+string(f)+"]", map[bool]string{true: "yes", false: "no"}[has(f)])
	}
	c.inStripe("POST", "products/"+c.product[short], form...)
	c.takesOver()
}

// ofItsList is what the list in a piece of a page says that a plan has.
func (a answer) ofItsList(t *testing.T, where string) string {
	t.Helper()
	return support.Features(func(f plan.Feature) bool {
		says := ""
		for _, row := range a.listRows() {
			if wordOf(t, f).MatchString(row.says) && strings.Contains(row.says, "included") {
				says = row.says
			}
		}
		if says == "" {
			t.Errorf("ACT-R23 %s says nothing of %s: %.700s", where, f, mainOfOr(a).words)
		}
		return says != "" && !strings.Contains(says, "not included")
	})
}

const (
	none  = ""
	every = "agents twenty freebie own_name"
)

func withEach(plan.Feature) bool { return true }
func withNone(plan.Feature) bool { return false }

// hasNow is what an organization has, by the one question.
func (c *counter) hasNow(id string) string {
	c.t.Helper()
	may, err := c.main.InForce(id)
	c.must(err)
	return support.Features(may.Has)
}

// TestEachPageSaysTheSameOfWhatAPlanHas: that of the plan, the cards to choose from, and the page
// before a change, whichever others the plan has.
func TestEachPageSaysTheSameOfWhatAPlanHas(t *testing.T) { // ACT-R23, PAY-AC1, PAY-AC6
	t.Parallel()
	const less = "formward=plan place=2 forms=31 users=21 submissions=7100 held_days=29 emails=410 agents=no"
	c := aPayer(t, midMarch(), "big")
	c.alsoSells("less", "Less", 500, less)
	ada := c.owner()
	for which := range 1 << len(plan.AllFeatures) { // each bit is a feature that the plan has
		has := func(f plan.Feature) bool { return which&(1<<slices.Index(plan.AllFeatures, f)) != 0 }
		want := support.Features(has)
		c.sets("big", has)
		c.is("ACT-R23 the one question says", c.hasNow(c.acme), want)
		c.is("ACT-R23 the page of the plan says", mainOf(plainly(ada.at("/plan"))).ofItsList(t, "the page of the plan"), want)
		cards := plainly(ada.at(thePlans))
		c.is("ACT-R23 its card says", cards.cardOf(t, "Big").ofItsList(t, "the card of Big"), want)
		c.is("ACT-R23 the card of a product from before says", cards.cardOf(t, "Less").ofItsList(t, "the card of Less"), none)

		page := c.opensPay(ada, "less")
		var stops []string
		for _, row := range page.listRows() {
			stops = append(stops, row.says)
		}
		said := strings.Join(stops, "\n")
		c.is("ACT-R23 with "+want+" what stops with less names", support.Features(func(f plan.Feature) bool { return wordOf(t, f).MatchString(said) }), want)
		if len(stops) != len(strings.Fields(want)) {
			t.Errorf("ACT-R23 with %q what stops with less is %q, want a row for each", want, stops)
		}
		if !page.canBeChosen() {
			t.Errorf("ACT-R23 with %q a plan with which only that stops can't be chosen", want)
		}
	}
	// What a plan has more is nothing that stops, nor what both have.
	c.sets("less", withEach)
	for _, has := range []func(plan.Feature) bool{withNone, withEach} {
		c.sets("big", has)
		if rows := c.opensPay(ada, "less").listRows(); len(rows) > 0 {
			t.Errorf("ACT-R23 where nothing of a plan's features stops these are named: %+v", rows)
		}
	}
}

// TestWhatStopsHoldsUntilTheDayTheSmallerPlanBegins, and not longer. Whoever keeps the plan after all
// keeps each of them.
func TestWhatStopsHoldsUntilTheDayTheSmallerPlanBegins(t *testing.T) { // ACT-R23, PAY-AC14, design E22 of phase 3
	t.Parallel()
	c := aPayer(t, midMarch(), "big")
	c.alsoSells("less", "Less", 500, "formward=plan place=2 forms=31 users=21 submissions=7100 held_days=29 emails=410 agents=no")
	c.sets("big", withEach)
	ada := c.owner()
	c.opensPay(ada, "less") // and left again
	c.is("ACT-R23 after only a look it has", c.hasNow(c.acme), every)
	c.goesDown(ada, "less")
	c.is("ACT-R23 once it is chosen it has", c.hasNow(c.acme), every)
	c.keeps(ada)
	c.itIs(at(2027, 4, 2, 0, 0))
	c.takesOver()
	c.is("ACT-R23 kept after all, in the new month it has", c.hasNow(c.acme), every)

	c.goesDown(ada, "less")
	c.itIs(at(2027, 4, 30, 23, 59))
	c.takesOver()
	c.is("ACT-R23 in the last minute of the month it has", c.hasNow(c.acme), every)
	c.is("ACT-R23 and its page says", mainOf(plainly(c.owner().at("/plan"))).ofItsList(t, "the page of the plan"), every)
	c.itIs(at(2027, 5, 1, 0, 0))
	c.is("ACT-R23 as the new month begins it has", c.hasNow(c.acme), none)
	c.itIs(at(2027, 5, 1, 13, 0))
	c.takesOver()
	c.is("ACT-R23 in the new month it has", c.hasNow(c.acme), none)
	c.is("ACT-R23 and its page says", mainOf(plainly(c.owner().at("/plan"))).ofItsList(t, "the page of the plan"), none)
}

// TestWhatAPlanLosesCostsNobodyAMessage: from the next one on it has them no more, and that one is in
// the inbox like those before. Nothing that is there changes, and what is back holds at once.
func TestWhatAPlanLosesCostsNobodyAMessage(t *testing.T) { // ACT-R23, design E12, ORG-R10
	t.Parallel()
	c := aCounter(t, aMarchDay)
	c.addsForm(c.acme, store.Form{ID: "f1", Name: "Contact"})
	n := 0
	sends := func(when, word string) {
		t.Helper()
		n++
		thanked(t, "ACT-R23 "+when, writes(t, c, n, "/f/f1", chrome, "message="+word))
		if got := c.fate(c.acme, word); got != (fate{In: 1}) {
			t.Errorf("ACT-R23 %s a message is %+v, want it in the inbox", when, got)
		}
	}
	forms := func() (all string) {
		c.in(c.acme, func(s *store.Store) {
			list, err := s.Forms(access.AllForms())
			c.must(err)
			all = fmt.Sprintf("%+v", list)
		})
		return all
	}
	c.sets("start", withEach)
	c.is("ACT-R23 at first it has", c.hasNow(c.acme), every)
	sends("with each of them", "zz-first")
	before := forms()
	c.sets("start", withNone)
	c.is("ACT-R23 once the plan has none it has", c.hasNow(c.acme), none)
	c.is("ACT-R23 and so has the other of the plan", c.hasNow(c.box), none)
	c.is("ACT-R23 its forms are", forms(), before)
	if got := c.fate(c.acme, "zz-first"); got != (fate{In: 1}) {
		t.Errorf("ACT-R23 the message from before is %+v", got)
	}
	sends("without any of them", "zz-second")
	mainOf(plainly(c.owner().at("/plan"))).saysNone(t, "ACT-R23", "waits", "waiting", "deleted")
	c.sets("start", withEach)
	c.is("ACT-R23 once they are back it has", c.hasNow(c.acme), every)
	sends("with them again", "zz-third")
}

// TestAWrongSettingInStripeChangesNothing for whoever has the plan: the list as it was goes on, and
// so it does where a product from before says nothing of the three.
func TestAWrongSettingInStripeChangesNothing(t *testing.T) { // ACT-R23, PAY-R2, PAY-AC3
	t.Parallel()
	c := aCounter(t, aMarchDay)
	c.is("ACT-R23 a product from before gives", c.hasNow(c.acme), none)
	c.is("ACT-R23 and all else of it", c.has(c.acme), onStart)
	c.sets("start", withEach)
	for _, wrong := range []string{"Yes", "true", "1"} {
		c.inStripe("POST", "products/"+c.product["start"], "metadata[twenty]", wrong, "metadata[freebie]", "no", "metadata[emails]", "9")
		c.takesOver()
		c.is("ACT-R23 with twenty="+wrong+" it has", c.hasNow(c.acme), every)
		c.is("PAY-R2 with twenty="+wrong+" it has", c.has(c.acme), onStart)
	}
	c.inStripe("POST", "products/"+c.product["start"], "metadata[twenty]", " no ")
	c.takesOver()
	c.is("ACT-R23 once it is mended it has", c.hasNow(c.acme), "agents own_name")
	c.is("PAY-R2 once it is mended it has", c.has(c.acme), "Start with 9 emails")

	c.except(c.acme, support.Switch(plan.Change{}, plan.Twenty, true))
	c.is("ACT-R23 with an exception it has", c.hasNow(c.acme), "agents twenty own_name")
	c.is("ACT-R23 and the other of the plan", c.hasNow(c.box), "agents own_name")
}
