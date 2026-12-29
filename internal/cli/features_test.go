package cli

import (
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/dirstate"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What a plan has or has not, by command (T43 of phase 4). What is expected comes from
// planning/specs/after-a-submit.md, R23, the design's §3 and E72, and the epic's T43. The products
// that sells sets up are from before the three settings of phase 4. Every plan is made up.

// typed is how a feature is called in a command, as held-days is: with - for _.
func typed(f plan.Feature) string { return strings.ReplaceAll(string(f), "_", "-") }

// under is what the line of a list that has a word in it says under a heading. Every column before
// it is one word.
func under(t *testing.T, list, word, heading string) string {
	t.Helper()
	at := -1
	for line := range strings.Lines(list) {
		fields := strings.Fields(line)
		if at < 0 {
			at = slices.Index(fields, heading)
		} else if slices.Contains(fields, word) && len(fields) > at {
			return fields[at]
		}
	}
	t.Errorf("ACT-R23 the list has no %q under a heading %q:\n%s", word, heading, list)
	return ""
}

// TestTheCommandsSayTheSameOfEachFeature: what is set in Stripe, by "plan check" before it is taken
// over and by "plan list" after, whichever others are on.
func TestTheCommandsSayTheSameOfEachFeature(t *testing.T) { // ACT-R23, PAY-AC3
	h := newHosted(t)
	s, id := sells(t)
	client, err := askStripe(stripetest.Key, stripetest.Secret)
	h.must(err)
	for which := range 1 << len(plan.AllFeatures) { // each bit is a feature that the plan has
		says := func(n int) string { return yes(which&(1<<n) != 0) }
		var form []string
		for n, f := range plan.AllFeatures {
			form = append(form, "metadata["+string(f)+"]", says(n))
		}
		s.Does("POST", "products/"+id["small"], form...)
		check := works(t, "plan", "check")
		products, err := client.Catalogue(t.Context())
		h.must(err)
		list, mistakes := pay.ReadCatalogue(products)
		if len(mistakes) > 0 {
			t.Fatal(mistakes)
		}
		h.must(h.TakeCatalogue(list))
		listed := works(t, "plan", "list")
		for n, f := range plan.AllFeatures {
			for what, list := range map[string]string{"plan check": check, "plan list": listed} {
				if got := under(t, list, "Small", strings.ToUpper(typed(f))); got != says(n) {
					t.Errorf("ACT-R23 with %q in Stripe %s says %q of %s, want %q", form, what, got, f, says(n))
				}
			}
		}
	}
}

// TestPlanCheckNamesWhatIsNotSet of a product from before, as what it is read as and as no mistake.
func TestPlanCheckNamesWhatIsNotSet(t *testing.T) { // ACT-R23, design §3, E72
	h := newHosted(t)
	works(t, "plan", "list")
	s, id := sells(t)
	before, files, asked := h.all(), dirstate.Of(t, h.dir), len(s.Asked())
	lines := func(what, said, name, setting string, want int) {
		t.Helper()
		got := 0
		for line := range strings.Lines(said) {
			if strings.Contains(line, name) && slices.Contains(strings.FieldsFunc(line, func(r rune) bool { return r != '_' && (r < 'a' || r > 'z') }), setting) {
				got++
			}
		}
		if got != want {
			t.Errorf("ACT-R23 %s %d lines name %s and its setting %s, want %d:\n%s", what, got, name, setting, want, said)
		}
	}
	said := works(t, "plan", "check") // which ends well, and says nothing of an error
	for _, setting := range []string{"twenty", "freebie", "own_name"} {
		for name, want := range map[string]int{"Start": 1, "Small": 1, "Big": 1, "Email": 0} {
			lines("of products from before", said, name, setting, want)
		}
		if got := under(t, said, "Small", strings.ToUpper(strings.ReplaceAll(setting, "_", "-"))); got != "no" {
			t.Errorf("ACT-R23 of a product that doesn't say %s the check says %q, want no", setting, got)
		}
	}
	lines("of products from before", said, "Small", "agents", 0) // which is set
	noSecret(t, "plan check", said)
	if h.all() != before || dirstate.Of(t, h.dir) != files {
		t.Error("PAY-AC3 a check changed something")
	}
	asksOnly(t, s, asked)

	for _, short := range []string{"start", "small", "big"} {
		s.Does("POST", "products/"+id[short], "metadata[twenty]", "no", "metadata[freebie]", "yes", "metadata[own_name]", "no")
	}
	said = works(t, "plan", "check")
	for _, setting := range []string{"twenty", "freebie", "own_name"} {
		lines("once each is set", said, "Small", setting, 0)
	}

	// One that is sold no more is named too, as somebody can still have it: Stripe empties a setting with "".
	s.Does("POST", "products/"+id["big"], "metadata[freebie]", "", "active", "false")
	said = works(t, "plan", "check")
	lines("once one is sold no more", said, "Big", "freebie", 1)
	lines("once one is sold no more", said, "Big", "twenty", 0)
	if !strings.Contains(said, "not sold any more") {
		t.Errorf("ACT-R23 nothing says of the plan that it is not sold any more:\n%s", said)
	}

	// One that is set wrongly is a mistake as any other, and an extra has none of them.
	s.Does("POST", "products/"+id["small"], "metadata[freebie]", "Yes")
	s.Does("POST", "products/"+id["mail"], "metadata[twenty]", "yes")
	out, errOut, code := run("plan", "check")
	if code != 1 || out != "" || !strings.Contains(errOut, `"Yes"`) {
		t.Errorf("ACT-R23 with a wrong setting the check ends with %d and %q, and %q", code, out, errOut)
	}
	lines("with a wrong one", errOut, "Small", "freebie", 1)
	lines("with one of an extra", errOut, "Email", "twenty", 1)
}

// TestEachFeatureIsSetByCommand, for a plan and for one organization alone. The others stay as they
// are. One that is added later and that the commands don't know fails here.
func TestEachFeatureIsSetByCommand(t *testing.T) { // ACT-R23, ORG-AC16, ORG-AC17
	h := newHosted(t)
	works(t, smallPlan...)
	id, other := h.organization("Boxworks", "ada@x.example"), h.organization("Greenfield", "omar@x.example")
	has := func(id string) string {
		t.Helper()
		may, err := h.InForce(id)
		h.must(err)
		return support.Features(may.Has)
	}
	for _, f := range plan.AllFeatures {
		for _, on := range []bool{true, false, true} {
			works(t, "plan", "set", "small", typed(f)+"="+yes(on))
			if got := slices.Contains(strings.Fields(has(id)), string(f)); got != on {
				t.Errorf("ACT-R23 after %s=%s the running service says %v", typed(f), yes(on), got)
			}
		}
	}
	const every = "agents twenty freebie own_name"
	if got := has(id); got != every {
		t.Errorf("ACT-R23 with each set to yes there is %q", got)
	}
	works(t, "plan", "set", "small", "forms=8", "name=Little")
	if got := has(id); got != every {
		t.Errorf("ACT-R23 after a change that names none there is %q, want %q", got, every)
	}
	for _, f := range plan.AllFeatures {
		works(t, "org", "exception", id, typed(f)+"=no", "until=2999-03-31", "why=x")
		want := support.Features(func(one plan.Feature) bool { return one != f })
		if mine, theirs := has(id), has(other); mine != want || theirs != every {
			t.Errorf("ACT-R23 with an exception for %s the one has %q and the other %q, want %q and %q", f, mine, theirs, want, every)
		}
		if list := works(t, "org", "list"); !strings.Contains(strings.Join(row(t, list, id), " "), typed(f)+"=no") {
			t.Errorf("ACT-R23 the list of organizations doesn't say %s=no:\n%s", typed(f), list)
		}
	}
	for _, args := range [][]string{{"plan", "set"}, {"org", "exception"}} {
		_, errOut, _ := run(args...)
		for _, f := range plan.AllFeatures {
			if !strings.Contains(errOut, " "+typed(f)) {
				t.Errorf("ACT-R23 the usage of %q doesn't name %s:\n%s", args, typed(f), errOut)
			}
		}
	}
}
