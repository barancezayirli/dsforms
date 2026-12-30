package main

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	ofservice "github.com/barancezayirli/formward/internal/hosted"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/setup"
	"github.com/barancezayirli/formward/internal/store"
)

// The rules for setting up a form, on the service (T48 of phase 5; TAG-R13, TAG-R5, E14): those of
// setup_rules_test.go, an address inside our network, and what is not in the plan.

// aSetupOf is setsUp for the owner of Acme, whose plan has room for everything. Its rules have the
// guard and the plan that its pages have.
func aSetupOf(t *testing.T) (*hosted, *setsUp) {
	t.Helper()
	var judge func(string, bool) error
	h, _, _ := goesOut(t, 100, func(d *hostedDeps) { judge = judgeBy(d.guard) })
	h.allows(plan.Change{Forms: number(1000)})
	h.in(h.acme, func(s *store.Store) {
		if _, err := s.DB().Exec("DELETE FROM steps"); err != nil {
			t.Fatal(err)
		}
	})
	return h, &setsUp{t, h.as(h.ada, h.acme), func(do func(*store.Store)) { h.in(h.acme, do) },
		setup.Rules{Hosted: true, Judge: judge, Plan: ofservice.AgentPages{Main: h.main, ID: h.acme}}}
}

// TestTheServiceRefusesOnItsPagesWhatTheRulesRefuse: each refusal of an install, in the same words.
func TestTheServiceRefusesOnItsPagesWhatTheRulesRefuse(t *testing.T) { // TAG-R13
	t.Parallel()
	_, w := aSetupOf(t)
	w.refusals()
}

// TestOnTheServiceAPageRefusesNothingThatTheRulesTake, whatever is typed, nor takes what they refuse.
func TestOnTheServiceAPageRefusesNothingThatTheRulesTake(t *testing.T) { // TAG-R13, TAG-R5 (a rule that a page alone has)
	t.Parallel()
	_, w := aSetupOf(t)
	w.everythingTyped()
}

// TestAnAddressInsideIsRefusedInBothWays, of each kind of step that has one, of the page where a
// visitor lands and of the link of a freebie: on the service alone.
func TestAnAddressInsideIsRefusedInBothWays(t *testing.T) { // TAG-R5, ACT-AC49, E14
	t.Parallel()
	_, service := aSetupOf(t)
	for where, w := range map[string]*setsUp{"the service": service, "an install": aSetup(t)} {
		says := func(field string) []string {
			if where == "an install" {
				return nil
			}
			return []string{field + ": " + isInside}
		}
		for what, inside := range insideAddresses {
			at := where + ", " + what + ", "
			for _, kind := range []store.StepKind{store.StepSlack, store.StepDiscord, store.StepWebhook, store.StepPage} {
				theRulesSay(t, at+string(kind), w.step(at+string(kind), kind, inside), says("target")...)
			}
			theRulesSay(t, at+"the link of a freebie", w.link(at+"the link of a freebie", inside, ""), says("link")...)
			theRulesSay(t, at+"the chat of a new form", w.newForm(at+"the chat of a new form", store.Form{Name: "A", WebhookURL: inside}), says("webhook_url")...)
			theRulesSay(t, at+"the page of a new form", w.newForm(at+"the page of a new form", store.Form{Name: "A", Redirect: inside}), says("redirect")...)
		}
	}
	// What is on our own site or outside is taken there too, and so is a name that nothing is found for.
	for _, good := range []string{"/thanks", "https://93.184.215.14/x", "https://nobody-has-this.example/x"} {
		theRulesSay(t, "a page at "+good, service.step("a page at "+good, store.StepPage, good))
	}
}

// TestFormsThatAreUsedUpAreRefusedInBothWays, in the words of the box, to the owner and to an admin,
// and nothing is made.
func TestFormsThatAreUsedUpAreRefusedInBothWays(t *testing.T) { // TAG-R5, ORG-AC18, E14
	t.Parallel()
	h := theService(t, withContact) // with one form each
	h.allows(plan.Change{Forms: number(1)})
	room := plan.Room{Limit: plan.Forms, Used: 1, Of: 1}
	h.becomes(h.mia, h.acme, roles.Admin)
	for _, one := range []struct {
		who, whose, title string
		v                 *visitor
	}{
		{"the owner", "", "You use 1 of 1 form", h.as(h.ada, h.acme)},
		{"an admin", "Acme zz-acme", "Acme zz-acme uses 1 of 1 form", h.as(h.mia, h.acme)},
	} {
		a := plainly(one.v.post(one.v.root+"/admin/forms/new", url.Values{"name": {"One more"}}))
		if a.status != http.StatusOK || a.to != "" {
			t.Errorf("TAG-R5 one more form, to %s: %d, to %q", one.who, a.status, a.to)
		}
		notice(t, a, one.title).saysAll(t, "TAG-R5 "+one.who, "The forms you have keep working.")
		if got, want := setup.FormsUsedUp(room, one.whose), (setup.Refusal{Title: one.title, Text: "The forms you have keep working."}); got != want {
			t.Errorf("TAG-R5 to %s the rules say %+v, want %+v", one.who, got, want)
		}
	}
	if here, there := h.both(h.acme, "forms", service.AForm); here != 1 {
		t.Errorf("TAG-R5 there are %d forms and %d addresses after what was refused, want one", here, there)
	}
}

// TestWhatIsNotInThePlanIsSaidInBothWays, once it is in it nothing is said, and where the plan can't
// be read neither yes nor no.
func TestWhatIsNotInThePlanIsSaidInBothWays(t *testing.T) { // TAG-R5, ACT-R23, E14
	t.Parallel()
	h, w := aSetupOf(t)
	features := []struct {
		feature           plan.Feature
		path, title, text string
	}{
		{plan.Twenty, "/twenty", noTwenty, "With Twenty in your plan you can send the people who write to you to Twenty."},
		{plan.Freebie, "/forms/f1/freebie", noFreebieInPlan, "With a freebie in your plan you can give something to whoever signs up."},
	}
	for _, has := range []bool{true, false} {
		h.plansTwenty(has)
		h.hasFreebies(has)
		for _, one := range features {
			a := plainly(must(t, w.v.at(one.path), http.StatusOK))
			why, lacks, err := w.rules.Lacks(one.feature)
			if err != nil || lacks == has {
				t.Errorf("TAG-R5 %s is in the plan: %v, and the rules say that it lacks it: %v, %v", one.feature, has, lacks, err)
			}
			if has {
				a.saysNone(t, "TAG-R5 "+one.path, "in your plan")
				continue
			}
			notice(t, a, one.title).saysAll(t, "TAG-R5 "+one.path, one.text)
			if want := (setup.Refusal{Title: one.title, Text: one.text}); why != want {
				t.Errorf("TAG-R5 of %s the rules say %+v, want %+v", one.feature, why, want)
			}
		}
	}
	h.in(h.acme, func(*store.Store) {}) // its data is open before the plans are gone
	if _, err := h.main.DB().Exec("ALTER TABLE plans RENAME TO zz_plans"); err != nil {
		t.Fatal(err)
	}
	for _, one := range features {
		if a := plainly(w.v.at(one.path)); strings.Contains(a.words, one.title) {
			t.Errorf("TAG-R5 the plan can't be read, and %s says %q", one.path, one.title)
		}
		if why, lacks, err := w.rules.Lacks(one.feature); err == nil || lacks || why != (setup.Refusal{}) || strings.Contains(err.Error(), "todo") {
			t.Errorf("TAG-R5 the plan can't be read, and of %s the rules say %+v, that it lacks it %v, %v", one.feature, why, lacks, err)
		}
	}
	forms, _ := h.both(h.acme, "forms", service.AForm)
	a := w.v.post(w.v.root+"/admin/forms/new", url.Values{"name": {"One more"}})
	if now, _ := h.both(h.acme, "forms", service.AForm); now != forms || a.to != "" || a.status < 500 {
		t.Errorf("TAG-R5 the plan can't be read, and a new form is answered %d, to %q; there are %d forms, were %d", a.status, a.to, now, forms)
	}
}

// TestAnInstallIsAskedForNoPlan: every feature is there, and no page of them speaks of one.
func TestAnInstallIsAskedForNoPlan(t *testing.T) { // TAG-R5, ORG-AC29, E14
	t.Parallel()
	w := aSetup(t)
	for path, f := range map[string]plan.Feature{"/twenty": plan.Twenty, "/forms/f1/freebie": plan.Freebie} {
		must(t, w.v.at(path), http.StatusOK).saysNone(t, "TAG-R5 "+path, "your plan")
		if why, lacks, err := w.rules.Lacks(f); lacks || err != nil || why != (setup.Refusal{}) {
			t.Errorf("TAG-R5 an install lacks %s: %+v, %v, %v", f, why, lacks, err)
		}
	}
}
