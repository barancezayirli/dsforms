package handler

import (
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// The part not-in-plan (T43 of phase 4): what a page says where the plan of the organization has not
// what the page is about. What is expected comes from planning/specs/after-a-submit.md, R23, the
// design's E12 and E13, the epic's T43 and the drawing settings.branding.plan. Its words with plans on
// sale, for whoever may change the plan and whoever may not, are held with every other box in
// limits_plans_test.go. Which features a plan on sale has is tested in internal/hosted.

// itSays is what the title of each box has to name. Only that of the name is drawn, and it is whole.
var itSays = map[plan.Feature]string{
	plan.Twenty:  `Twenty\b.*`,
	plan.Freebie: `(?i:.*\bfreebie)\b.*`,
	plan.OwnName: `Taking the name off`,
}

// withFeatures is aPlan that has some features.
type withFeatures struct {
	aPlan
	has []plan.Feature
}

func (p *withFeatures) InForce() (plan.InForce, error) {
	may, err := p.aPlan.InForce()
	var c plan.Change
	for _, f := range p.has {
		c = support.Switch(c, f, true)
	}
	may.Plan = c.Over(may.Plan)
	return may, err
}

// TestWhatIsNotInThePlanIsSaid: an owner has the one button, an admin is told whom to ask, and a
// member reads nothing of plans, only that it is not in it.
func TestWhatIsNotInThePlanIsSaid(t *testing.T) { // ACT-R23, ORG-R16, settings.branding.plan
	t.Parallel()
	for _, f := range notAgents() {
		if itSays[f] == "" {
			t.Errorf("ACT-R23 nothing says in this test what the part has to say of %q", f)
			continue
		}
		title := regexp.MustCompile(`^` + itSays[f] + ` (?:is|are) not in your plan `)
		others := slices.DeleteFunc(slices.Clone(plan.AllFeatures), func(one plan.Feature) bool { return one == f })
		for role, asks := range map[roles.Role]string{roles.Owner: "", roles.Admin: "Ask ben@example.com, the owner, for more."} {
			p := &withFeatures{has: others}
			box, in, err := (&Base{Hosted: true, Plan: p}).NotInPlan(ofA(role, nil), f)
			if in || err != nil || box == nil {
				t.Errorf("ACT-R23 without %s an %s gets the box %v, that it is in the plan %v, and %v", f, role, box, in, err)
				continue
			}
			words := asksRightly(t, "ACT-R23 without "+string(f)+" an "+string(role), box, role == roles.Owner, "Boxworks", asks)
			if !title.MatchString(words) {
				t.Errorf("ACT-R23 without %s an %s reads %q, want it to begin as %s", f, role, words, title)
			}
			if icon, _ := box["Icon"].(string); icon == "" || f == plan.OwnName && icon != "paint-brush" {
				t.Errorf("ACT-R23 the box of %s has the picture %q", f, icon)
			}
		}
		for who, r := range map[string]*http.Request{"a member": ofA(roles.Member, nil), "somebody without a role": ofA("", nil)} {
			p := &withFeatures{has: others}
			box, in, err := (&Base{Hosted: true, Plan: p}).NotInPlan(r, f)
			if box != nil || in || err != nil {
				t.Errorf("ACT-R23 without %s %s gets the box %v, that it is in the plan %v, and %v; want no box, no and no error", f, who, box, in, err)
			}
			if slices.Contains(p.asked, "more") {
				t.Errorf("ACT-R23 for %s it is asked who owns the organization", who)
			}
		}
	}
}

// TestNoButtonLeadsNowhere: with no plan on sale that has it the button writes to us, and where there
// is no address to write to there is none.
func TestNoButtonLeadsNowhere(t *testing.T) { // ACT-R23, PAY-AC40
	t.Parallel()
	for _, f := range notAgents() {
		a := owner("Boxworks")
		a.Plans = morePlans(string(f), false) // each has everything else
		reads := func() (page, words string) {
			t.Helper()
			box, _, err := (&Base{Hosted: true, Plan: &sellsMore{aPlan{}, a.More}}).NotInPlan(ofAnOwner(nil), f)
			if err != nil {
				t.Fatal(err)
			}
			return drawnBox(t, box)
		}
		if page, words := reads(); !strings.HasSuffix(words, " Ask us for more") || strings.Contains(page, itsPlans) {
			t.Errorf("ACT-R23 with no plan on sale that has %s an owner reads %q, want whom to write to: %s", f, words, page)
		}
		a.Contact = ""
		if page, words := reads(); strings.Contains(page, "<a ") || !strings.Contains(words, "not in your plan") {
			t.Errorf("ACT-R23 with nobody to write to either an owner reads %q: %s", words, page)
		}
	}
}

// TestWhatIsInThePlanHasNoBox, and nobody is looked up for it. An install has all of it.
func TestWhatIsInThePlanHasNoBox(t *testing.T) { // ACT-R23
	t.Parallel()
	for _, f := range notAgents() {
		for _, role := range []roles.Role{roles.Owner, roles.Admin, roles.Member} {
			p := &withFeatures{has: []plan.Feature{f}}
			for what, b := range map[string]*Base{"a plan that has it": {Hosted: true, Plan: p}, "an install": {}} {
				if box, in, err := b.NotInPlan(ofA(role, nil), f); box != nil || !in || err != nil {
					t.Errorf("ACT-R23 with %s a %s gets of %s the box %v, that it is in the plan %v, and %v", what, role, f, box, in, err)
				}
			}
			if !slices.Equal(p.asked, []string{"in force"}) {
				t.Errorf("ACT-R23 of a plan that has %s these are asked: %q", f, p.asked)
			}
		}
	}
}

// TestAPlanThatCanNotBeReadIsNeitherYesNorNo: there is an error and no box, whoever looks. Where only
// whom to ask can't be read, the box stands without it.
func TestAPlanThatCanNotBeReadIsNeitherYesNorNo(t *testing.T) { // ACT-R23, design E13
	t.Parallel()
	for _, f := range notAgents() {
		for _, role := range []roles.Role{roles.Owner, roles.Admin, roles.Member} {
			for _, has := range [][]plan.Feature{nil, plan.AllFeatures} { // what stands beside the error is no answer
				p := &withFeatures{aPlan: aPlan{broken: "in force"}, has: has}
				if box, in, err := (&Base{Hosted: true, Plan: p}).NotInPlan(ofA(role, nil), f); box != nil || in || !errors.Is(err, errPlanUnread) {
					t.Errorf("design E13 where the plan can't be read a %s gets of %s the box %v, that it is in the plan %v, and %v; want the error alone", role, f, box, in, err)
				}
			}
			box, in, err := (&Base{Hosted: true, Plan: &withFeatures{aPlan: aPlan{broken: "more"}}}).NotInPlan(ofA(role, nil), f)
			if role == roles.Member {
				if box != nil || in || err != nil {
					t.Errorf("ACT-R23 a member gets of %s the box %v, that it is in the plan %v, and %v", f, box, in, err)
				}
				continue
			}
			if in || !errors.Is(err, errPlanUnread) || box == nil {
				t.Errorf("design E13 where whom to ask can't be read an %s gets of %s the box %v, that it is in the plan %v, and %v; want the box and the error", role, f, box, in, err)
				continue
			}
			if page, words := drawnBox(t, box); !strings.Contains(words, "not in your plan") || strings.Contains(page, "<a ") || strings.Contains(words, "Ask") {
				t.Errorf("design E13 where whom to ask can't be read an %s reads %q", role, words)
			}
		}
	}
}
