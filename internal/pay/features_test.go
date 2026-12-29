package pay_test

import (
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/plan"
)

// What a plan in Stripe has or has not (T43 of phase 4). What is expected comes from
// planning/specs/after-a-submit.md, R23, the design's §3 and E72, and the epic's T43. The products of
// newShop are from before the three settings of phase 4: they say nothing of them.

// since4 are the settings that a product from before phase 4 has not.
var since4 = []string{"twenty", "freebie", "own_name"}

// featuresOf is what a plan that was read has, by reading its fields: own_name is OwnName.
func featuresOf(t *testing.T, p pay.Plan) (has []string) {
	t.Helper()
	fields := reflect.ValueOf(p)
	for _, f := range plan.AllFeatures {
		name := strings.ReplaceAll(string(f), "_", "")
		one := fields.FieldByNameFunc(func(field string) bool { return strings.EqualFold(field, name) })
		if !one.IsValid() || one.Kind() != reflect.Bool {
			t.Fatalf("ACT-R23 a plan from Stripe can't say whether it has %q: pay.Plan has no such field", f)
		}
		if one.Bool() {
			has = append(has, string(f))
		}
	}
	return has
}

// TestEachFeatureIsReadFromItsOwnSetting, whichever others the plan has, and blanks around a value
// are no mistake. A feature that is added later and that the list from Stripe doesn't know fails here.
func TestEachFeatureIsReadFromItsOwnSetting(t *testing.T) { // ACT-R23, PAY-AC1
	t.Parallel()
	for which := range 1 << len(plan.AllFeatures) { // each bit is a feature that the plan has
		s := newShop()
		var want []string
		for i, f := range plan.AllFeatures {
			s["small"].Settings[string(f)] = " no\t"
			if which&(1<<i) != 0 {
				s["small"].Settings[string(f)] = " yes "
				want = append(want, string(f))
			}
		}
		c, mistakes := pay.ReadCatalogue(s.list())
		if len(mistakes) > 0 {
			t.Fatalf("ACT-R23 a plan that has %q and says no to the others is refused: %v", want, mistakes)
		}
		for n, wants := range [][]string{nil, want, {"agents"}} { // start, small and big
			if got := featuresOf(t, c.Plans[n]); !slices.Equal(got, wants) {
				t.Errorf("ACT-R23 with %q in Small the plan %s has %q, want %q", want, c.Plans[n].Name, got, wants)
			}
		}
	}
}

// TestAProductFromBeforeHasNoneOfTheThree, which is no mistake: all else of the list is taken over as
// it was, and what isn't set is named, so that somebody sets it.
func TestAProductFromBeforeHasNoneOfTheThree(t *testing.T) { // ACT-R23, design §3, E72
	t.Parallel()
	named := func(what string, s shop, want ...string) {
		t.Helper()
		if _, mistakes := pay.ReadCatalogue(s.list()); len(mistakes) > 0 {
			t.Errorf("ACT-R23 %s the list is refused: %v", what, mistakes)
		}
		var got []string
		for _, one := range pay.NotSet(s.list()) {
			if one.Name != s[one.Product].Name || one.Value != "" || one.Why == "" {
				t.Errorf("ACT-R23 %s what isn't set is told as %+v, want the plan's name, the setting and what it means", what, one)
			}
			if said := one.String(); !strings.Contains(said, one.Name) || !strings.Contains(said, one.Setting) {
				t.Errorf("ACT-R23 %s it says %q, without the plan or the setting", what, said)
			}
			got = append(got, one.Product+" "+one.Setting)
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("ACT-R23 %s the settings that aren't set are %q, want %q", what, got, want)
		}
	}
	s := newShop()
	for _, p := range s.read(t).Plans {
		if got := featuresOf(t, p); slices.ContainsFunc(got, func(one string) bool { return slices.Contains(since4, one) }) {
			t.Errorf("ACT-R23 the plan %s says nothing of the three, and has %q", p.Name, got)
		}
	}
	var all []string
	for _, id := range []string{"start", "small", "big"} {
		for _, one := range since4 {
			all = append(all, id+" "+one)
		}
	}
	named("with products from before", s, all...)

	// One that says no has said it, and so has one that says yes.
	for n, one := range since4 {
		for _, id := range []string{"start", "small", "big"} {
			s[id].Settings[one] = []string{"no", "yes"}[n%2]
		}
	}
	named("with each of them set", s)
	delete(s["big"].Settings, "freebie")
	named("with one left out", s, "big freebie")
	// What is sold no more is told of too, as somebody can still have it, and says so.
	why := func() string {
		if all := pay.NotSet(s.list()); len(all) == 1 {
			return all[0].Why
		}
		return ""
	}
	onSale := why()
	s["big"].OnSale, s["big"].Prices = false, nil
	named("with that one no longer sold", s, "big freebie")
	if got := why(); got == onSale || !regexp.MustCompile(`(?i)\bnot sold any more\b.*\bstill\b.*\bno\b`).MatchString(got) {
		t.Errorf("ACT-R23 of a plan that is no longer sold it says %q, want that it is not sold any more and that whoever still has it gets no; on sale it says %q", got, onSale)
	}
	s["big"].Settings["freebie"] = "no"
	named("with that one no longer sold, and set", s)
	delete(s["big"].Settings, "freebie")
	// An extra has none of them.
	s["mail"].OnSale, s["mail"].Prices = false, nil
	named("with an extra no longer sold", s, "big freebie")
	*s["big"] = product("big", "Big (made up)", 3300, "formward=extra place=3 emails=410")
	named("with that one an extra", s)
	if got := pay.NotSet(nil); len(got) > 0 {
		t.Errorf("ACT-R23 of no product at all these aren't set: %v", got)
	}
}

// TestWhereOneOfTheThreeIsWrongNothingIsTaken: neither the other settings of that plan nor the other
// plans, as with agents.
func TestWhereOneOfTheThreeIsWrongNothingIsTaken(t *testing.T) { // ACT-R23, PAY-AC3
	t.Parallel()
	s := newShop()
	for n, setting := range since4 {
		s["big"].Settings[setting] = fmt.Sprint("zz-", n)
	}
	s["mail"].Settings["twenty"] = "yes"
	mistakes := refused(t, "ACT-R23 with four wrong settings", s.list())
	var got []string
	for _, one := range mistakes {
		got = append(got, one.Name+" "+one.Setting+" "+one.Value)
	}
	slices.Sort(got)
	if want := []string{"Big (made up) freebie zz-1", "Big (made up) own_name zz-2", "Big (made up) twenty zz-0", "Email (made up) twenty yes"}; !slices.Equal(got, want) {
		t.Errorf("ACT-R23 the mistakes are %q, want %q", got, want)
	}
}

// TestAFeatureThatIsLeftOutIsNeverPassedOver, also one that is added later: it is a mistake, or it is
// named as not set.
func TestAFeatureThatIsLeftOutIsNeverPassedOver(t *testing.T) { // ACT-R23, design §3
	t.Parallel()
	for _, f := range plan.AllFeatures {
		s := newShop()
		for _, one := range plan.AllFeatures {
			s["small"].Settings[string(one)] = "yes"
		}
		delete(s["small"].Settings, string(f))
		_, mistakes := pay.ReadCatalogue(s.list())
		if !slices.ContainsFunc(append(mistakes, pay.NotSet(s.list())...), func(one pay.Mistake) bool { return one.Product == "small" && one.Setting == string(f) }) {
			t.Errorf("ACT-R23 a plan leaves out %q, and nobody is told", f)
		}
	}
}
