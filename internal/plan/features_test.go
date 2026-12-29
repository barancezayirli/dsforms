package plan_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/plan"
)

// What a plan has or has not (T43 of phase 4): agents, Twenty, the freebie and leaving the name off.
// What is expected comes from planning/specs/after-a-submit.md, R23, and the epic's T43. What a plan
// of the service includes stands in no file of this repository: the plans here are made up.

// switches are the settings that are on or off, by the name of their field, read off the type.
func switches() (fields []string) {
	for _, f := range settings() {
		if !isNumber(f) {
			fields = append(fields, f.Name)
		}
	}
	return fields
}

// fieldOf is the field that a feature is kept in: own_name is OwnName.
func fieldOf(t *testing.T, f plan.Feature) string {
	t.Helper()
	at := slices.IndexFunc(switches(), func(name string) bool { return strings.EqualFold(name, strings.ReplaceAll(string(f), "_", "")) })
	if at < 0 {
		t.Fatalf("ACT-R23 the feature %q is no setting of a plan, which has %v", f, switches())
	}
	return switches()[at]
}

// TestEverySwitchOfAPlanCanBeAskedFor: one that is added later has to be a Feature too, since each
// place that names what a plan has is tested by plan.AllFeatures.
func TestEverySwitchOfAPlanCanBeAskedFor(t *testing.T) { // ACT-R23, design §3
	t.Parallel()
	var asked []string
	for _, f := range plan.AllFeatures {
		asked = append(asked, fieldOf(t, f))
	}
	slices.Sort(asked)
	if has := slices.Sorted(slices.Values(switches())); !slices.Equal(asked, has) {
		t.Errorf("ACT-R23 plan.AllFeatures asks for %v, and a plan says yes or no to %v", asked, has)
	}
}

// TestOneQuestionTellsWhatAPlanHas: each feature by itself, whichever others the plan has.
func TestOneQuestionTellsWhatAPlanHas(t *testing.T) { // ACT-R23
	t.Parallel()
	for which := range 1 << len(plan.AllFeatures) { // each bit is a feature that the plan has
		p := plan.Plan{Name: "Small", Forms: 2}
		for i, f := range plan.AllFeatures {
			reflect.ValueOf(&p).Elem().FieldByName(fieldOf(t, f)).SetBool(which&(1<<i) != 0)
		}
		for i, f := range plan.AllFeatures {
			if got, want := (plan.InForce{Plan: p}).Has(f), which&(1<<i) != 0; got != want {
				t.Errorf("ACT-R23 the plan %+v has %q: %v, want %v", p, f, got, want)
			}
		}
		for _, unknown := range []plan.Feature{"", "zz", "Twenty"} {
			if (plan.InForce{Plan: p}).Has(unknown) {
				t.Errorf("ACT-R23 the plan %+v has %q, which nobody knows", p, unknown)
			}
		}
	}
}

// TestAnExceptionGivesOrTakesAFeatureThroughItsLastDay in UTC, and then it is the plan's again. One
// that doesn't name a feature, as each from before the three, leaves it to the plan.
func TestAnExceptionGivesOrTakesAFeatureThroughItsLastDay(t *testing.T) {
	inEachZone(t, anExceptionGivesOrTakesAFeatureThroughItsLastDay)
} // ACT-R23, ORG-AC17

func anExceptionGivesOrTakesAFeatureThroughItsLastDay(t *testing.T) {
	for _, f := range plan.AllFeatures {
		for _, inPlan := range []bool{true, false} {
			p := small
			reflect.ValueOf(&p).Elem().FieldByName(fieldOf(t, f)).SetBool(inPlan)
			for what, one := range map[string]struct {
				change plan.Change
				has    bool
			}{
				"gives it":     {says(plan.Change{}, fieldOf(t, f), true), true},
				"takes it":     {says(plan.Change{}, fieldOf(t, f), false), false},
				"names others": {plan.Change{Forms: set(9)}, inPlan},
			} {
				e, err := plan.NewException(one.change, at(t, "2027-01-31T00:00:00Z"))
				if err != nil {
					t.Fatal(err)
				}
				for now, want := range map[string]bool{
					"2027-01-10T12:00:00Z":           one.has,
					"2027-01-31T23:59:59.999999999Z": one.has,
					"2027-02-01T01:00:00+02:00":      one.has,
					"2027-02-01T00:00:00Z":           inPlan,
					"2027-01-31T20:00:00-05:00":      inPlan,
				} {
					if got := plan.Effective(p, nil, e, at(t, now)).Has(f); got != want {
						t.Errorf("ACT-R23 the plan has %q: %v, an exception until January 31 %s, and at %s it is %v, want %v", f, inPlan, what, now, got, want)
					}
				}
			}
		}
	}
}

// TestAnInstallHasEveryFeature, without a plan to look at.
func TestAnInstallHasEveryFeature(t *testing.T) { // ACT-R23, ORG-AC29
	t.Parallel()
	for _, f := range plan.AllFeatures {
		if !(plan.NoLimits{}).Has(f) {
			t.Errorf("ACT-R23 an install has no %q", f)
		}
	}
}

// TestAnExtraAddsNoFeature: it adds numbers only.
func TestAnExtraAddsNoFeature(t *testing.T) { // ACT-R23, PAY-R17
	t.Parallel()
	every := plan.Extra{Forms: 1, Users: 1, Messages: 1, Emails: 1}
	for _, f := range plan.AllFeatures {
		if plan.Effective(plan.Plan{Name: "Small"}, []plan.Extra{every, every}, plan.Exception{}, time.Time{}).Has(f) {
			t.Errorf("ACT-R23 a plan without %q has it with an extra", f)
		}
	}
	if n := reflect.TypeFor[plan.Extra]().NumField(); n != 4 {
		t.Errorf("PAY-R17 an extra has %d settings, want the 4 numbers", n)
	}
}
