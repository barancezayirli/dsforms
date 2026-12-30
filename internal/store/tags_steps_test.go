package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/access"
)

// A step that is only for a tag, or that waits until a person turns it on, is none of the form's
// own settings, and nothing makes it one for every message (T47; TAG-R3, TAG-R6, design E7 and E9).

// waitsFor gives a form steps that an agent set up and nobody turned on, as has does.
func (b *box) waitsFor(tag, form string, list ...string) (ids []string) {
	b.t.Helper()
	for _, one := range list {
		kind, target, _ := strings.Cut(one, " ")
		// Whoever sets it up may well say that it is on.
		made, err := b.AddStep(Step{FormID: form, Kind: StepKind(kind), On: true, Target: target, OnlyTag: tag, Waits: true, AddedBy: anAgent, AddedAt: b.now})
		b.must(err)
		ids = append(ids, made.ID)
	}
	return ids
}

const anAgent = "Form builder, an agent of ada"

// listedNow is listed with whom each step is for: "email a@x.example, email b@x.example for sales
// lead, waiting slack https://…".
func (b *box) listedNow(form string) string {
	b.t.Helper()
	all, err := b.Steps(form)
	b.must(err)
	var out []string
	for i, one := range all {
		is := string(one.Kind) + " " + one.Target
		if one.OnlyTag != "" {
			is += " for " + one.OnlyTag
		}
		switch {
		case one.Waits && one.On:
			is = "waiting and on " + is
		case one.Waits:
			is = "waiting " + is
		case !one.On:
			is = "-" + is
		}
		if one.Place != i+1 {
			is += fmt.Sprint(" at ", one.Place)
		}
		out = append(out, is)
	}
	return strings.Join(out, ", ")
}

// stepIDs is the ids of the steps of a form, from top to bottom.
func (b *box) stepIDs(form string) (ids []string) {
	b.t.Helper()
	all, err := b.Steps(form)
	b.must(err)
	for _, one := range all {
		ids = append(ids, one.ID)
	}
	return ids
}

// ownSettings is where a form sends every message and its visitors, as each place that reads it has
// it, and as the version before does.
func (b *box) ownSettings(form string) (all map[string][]string) {
	b.t.Helper()
	of := func(f Form) []string { return []string{f.EmailTo, f.WebhookURL, f.Redirect} }
	all = map[string][]string{}
	find := func(name string, forms []Form) {
		at := slices.IndexFunc(forms, func(f Form) bool { return f.ID == form })
		if at < 0 {
			b.t.Fatalf("%s has no form %s", name, form)
		}
		all[name] = of(forms[at])
	}
	one, err := b.GetForm(form)
	b.must(err)
	all["GetForm"] = of(one)
	forms, err := b.Forms(access.AllForms())
	b.must(err)
	find("Forms", forms)
	summaries, err := b.ListForms(access.AllForms())
	b.must(err)
	forms = nil
	for _, one := range summaries {
		forms = append(forms, one.Form)
	}
	find("ListForms", forms)
	whole, err := ReadWhole(context.Background(), b.Store)
	b.must(err)
	forms, err = whole.Forms()
	b.must(errors.Join(err, whole.Close()))
	find("the file with everything", forms)
	var was Form
	b.must(b.DB().QueryRow("SELECT email_to, webhook_url, redirect FROM forms WHERE id = ?", form).Scan(&was.EmailTo, &was.WebhookURL, &was.Redirect))
	all["the version before"] = of(was)
	return all
}

// notOfAll are the two kinds of steps that do not run for every message.
var notOfAll = map[string]func(b *box, form string, list ...string) []string{
	"for a tag":          func(b *box, form string, list ...string) []string { return b.hasFor(forLead, form, list...) },
	"waiting":            func(b *box, form string, list ...string) []string { return b.waitsFor("", form, list...) },
	"waiting, for a tag": func(b *box, form string, list ...string) []string { return b.waitsFor(forLead, form, list...) },
}

func TestAFormsOwnAddressIsNoneOfAStepForATagOrOneThatWaits(t *testing.T) { // TAG-R3, E7
	t.Parallel()
	for name, gives := range notOfAll {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := inMemoryBox(t)
			is := func(when, email, url string) {
				t.Helper()
				for place, got := range b.ownSettings("f1") {
					if want := []string{email, url, ""}; !slices.Equal(got, want) {
						t.Errorf("TAG-R3 %s, %s has the settings %q, want %q", when, place, got, want)
					}
				}
			}
			b.must(b.SaveBasics("f1", "Quotes", ""))
			gives(b, "f1", "email zz@lead.example", "slack https://hooks.example/zz")
			is("with such a step alone", "", "")
			others := b.listedNow("f1")
			ids := b.stepIDs("f1")

			basics := func(when, steps, email string) {
				t.Helper()
				b.want("TAG-R3 "+when+", the steps", b.listedNow("f1"), steps)
				is(when, email, "")
				if left := b.stepIDs("f1"); !slices.Equal(left[max(0, len(left)-2):], ids) {
					t.Errorf("TAG-R3 %s the others are %q, want the same %q", when, left, ids)
				}
			}
			b.must(b.SaveBasics("f1", "Renamed", ""))
			basics("Basics saved without an address", others, "")
			b.must(b.SaveBasicsSeen("f1", "Renamed", "", ""))
			basics("Basics saved as it was shown", others, "")
			b.must(b.SaveBasicsSeen("f1", "Renamed", "ada@example.com", ""))
			basics("with an address", "email ada@example.com, "+others, "ada@example.com")
			b.must(b.SaveBasics("f1", "Renamed", "bea@example.com"))
			basics("with another", "email bea@example.com, "+others, "bea@example.com")
			b.must(b.SaveBasics("f1", "Renamed", ""))
			basics("without it again", others, "")

			b.has("f1", "email own@example.com", "webhook https://crm.example/in")
			is("with one of each for every message below them", "own@example.com", "https://crm.example/in")
		})
	}
}

// TestWhoWritesToAnAddress: a step for a tag that is on does, and one that waits does not. Where
// somebody's emails are to end, no step to them stays, whichever messages it is for.
func TestWhoWritesToAnAddress(t *testing.T) { // TAG-R3, TAG-R6, E7
	t.Parallel()
	b := inMemoryBox(t)
	b.hasFor(forLead, "f1", "email gone@example.com", "email stays@example.com")
	b.waitsFor("", "f2", "email gone@example.com", chatTo)
	writes, err := b.FormsTellingAny([]string{"Gone@example.com"})
	b.must(err)
	if len(writes) != 1 || writes[0].ID != "f1" {
		t.Errorf("TAG-R3 the forms that write to them are %+v, want the one with a step for a tag", writes)
	}
	stopped, err := b.StopTelling("gone@example.com")
	b.must(err)
	if len(stopped) != 1 || stopped[0].ID != "f1" {
		t.Errorf("TAG-R3 the forms that write to them no more are %+v", stopped)
	}
	b.want("TAG-R3 the steps of the first", b.listedNow("f1"), "email stays@example.com for sales lead")
	b.want("TAG-R6 the steps of the second", b.listedNow("f2"), "waiting slack https://hooks.example/a")
}

// TestAStepStaysForItsTagWhateverIsSaved: none of the ways in which a step is changed makes it one
// for every message. The tag is kept by its key, and the page a visitor lands on has none.
func TestAStepStaysForItsTagWhateverIsSaved(t *testing.T) { // TAG-R3, E7, E9
	t.Parallel()
	b, path := inFile(t)
	ids := b.hasFor("  Sales   LEAD ", "f1", "email a@example.com", "twenty")
	b.has("f1", chatTo)
	b.want("TAG-R3 as they were made", b.listedNow("f1"), "email a@example.com for sales lead, twenty  for sales lead, slack https://hooks.example/a")
	for _, tc := range []struct {
		what   string
		change func() error
		steps  string
	}{
		{"another address", func() error { return b.RetargetStep(ids[0], "b@example.com") },
			"email b@example.com for sales lead, twenty  for sales lead, slack https://hooks.example/a"},
		{"switched off", func() error { return b.SwitchOffStep(ids[0]) },
			"-email b@example.com for sales lead, twenty  for sales lead, slack https://hooks.example/a"},
		{"moved while it is off", func() error { return b.ShiftStep(ids[0], 1) },
			"twenty  for sales lead, -email b@example.com for sales lead, slack https://hooks.example/a"},
		{"switched on", func() error { return b.SwitchOnStep(ids[0]) },
			"twenty  for sales lead, email b@example.com for sales lead, slack https://hooks.example/a"},
		{"put on top", func() error { return b.MoveStep(ids[0], 1) },
			"email b@example.com for sales lead, twenty  for sales lead, slack https://hooks.example/a"},
		{"what goes where", func() error { return b.RemapStep(ids[1], MapTo([]Mapped{{From: "email", To: ToEmail}})) },
			"email b@example.com for sales lead, twenty  for sales lead, slack https://hooks.example/a"},
		{"saved whole, by whom says no tag", func() error { return b.SaveStep(Step{ID: ids[0], Kind: StepEmail, On: true, Target: "c@example.com"}) },
			"email c@example.com for sales lead, twenty  for sales lead, slack https://hooks.example/a"},
		{"saved whole and off", func() error { return b.SaveStep(Step{ID: ids[0], Kind: StepEmail, Target: "c@example.com"}) },
			"-email c@example.com for sales lead, twenty  for sales lead, slack https://hooks.example/a"},
		{"another removed", func() error { return b.RemoveStep(ids[1]) },
			"-email c@example.com for sales lead, slack https://hooks.example/a"},
	} {
		b.must(tc.change())
		b.want("TAG-R3 "+tc.what, b.listedNow("f1"), tc.steps)
		b.later()
		id := "after " + tc.what
		b.must(second(b.TakeSubmission(b.typed(id, "f1"), NoLimit())))
		b.want("TAG-R3 "+tc.what+", a new message", b.ran(id), "slack waits 0")
		theVersionBefore{t, path}.takes(id+" there", b.later())
		b.want("TAG-R13 "+tc.what+", one that the version before takes", b.ran(id+" there"), "slack waits 0")
	}
	b.must(b.SwitchOnStep(ids[0]))
	b.comes("m1", 99)
	b.tags("m1", forLead)
	b.want("TAG-AC5 after all of it", b.ran("m1"), "email waits 0, slack waits 0")

	before := b.listedNow("f1")
	for what, one := range map[string]Step{
		"a page for a tag alone":     {FormID: "f1", Kind: StepPage, On: true, Target: "/thanks", OnlyTag: forLead},
		"a step for what is no tag":  {FormID: "f1", Kind: StepSlack, On: true, Target: "https://hooks.example/a", OnlyTag: "sales\nlead"},
		"one for a tag of 41":        {FormID: "f1", Kind: StepSlack, On: true, Target: "https://hooks.example/a", OnlyTag: strings.Repeat("a", 41)},
		"one for blanks and no more": {FormID: "f1", Kind: StepSlack, On: true, Target: "https://hooks.example/a", OnlyTag: "  "},
	} {
		if made, err := b.AddStep(one); err == nil {
			t.Errorf("TAG-R3 %s is made: %+v", what, made)
		}
	}
	b.want("TAG-R3 the steps after those that were refused", b.listedNow("f1"), before)
}

// TestAStepThatWaitsDoesNothingUntilAPersonTurnsItOn: whatever else is done to it. What came
// meanwhile is not sent afterwards.
func TestAStepThatWaitsDoesNothingUntilAPersonTurnsItOn(t *testing.T) { // TAG-R6, E9
	t.Parallel()
	b, path := inFile(t)
	ids := b.waitsFor("", "f1", mailTo)
	ids = append(ids, b.waitsFor(forLead, "f1", hookTo)...)
	all, err := b.Steps("f1")
	b.must(err)
	for _, one := range all {
		if !one.Waits || one.On || one.AddedBy != anAgent || !one.AddedAt.Equal(b.now) {
			t.Errorf("TAG-R6 the step is %+v, want one that waits, by the agent at %v", one, b.now)
		}
	}
	quiet := func(when string) {
		t.Helper()
		id := "m " + when
		b.later()
		b.must(second(b.TakeSubmission(b.typed(id, "f1"), NoLimit())))
		b.tags(id, forLead)
		b.want("TAG-R6 "+when+" the runs of a new message with the tag", b.ran(id), "")
		theVersionBefore{t, path}.takes(id+" there", b.later())
		b.want("TAG-R13 "+when+" one that the version before takes", b.ran(id+" there"), "")
		if now := b.listedNow("f1"); strings.Count(now, "waiting ") != 2 || strings.Contains(now, "and on") {
			t.Errorf("TAG-R6 %s the steps are %s, want both waiting", when, now)
		}
	}
	quiet("at first")
	for _, id := range ids {
		for what, change := range map[string]func() error{
			"switched on":     func() error { return b.SwitchOnStep(id) },
			"switched off":    func() error { return b.SwitchOffStep(id) },
			"another address": func() error { return b.RetargetStep(id, "https://zz.example/other") },
			"saved as on": func() error {
				return b.SaveStep(Step{ID: id, Kind: StepWebhook, On: true, Target: "https://zz.example/saved"})
			},
			"moved":      func() error { return b.ShiftStep(id, 1) },
			"put on top": func() error { return b.MoveStep(id, 1) },
		} {
			if err := change(); err != nil && !errors.Is(err, ErrStepWaits) {
				t.Errorf("TAG-R6 %s: %v", what, err)
			}
			quiet(what + " " + id)
		}
	}
	if err := b.SwitchOnStep(ids[0]); !errors.Is(err, ErrStepWaits) {
		t.Errorf("TAG-R6 whoever switches it on is told %v, want that it waits", err)
	}

	shown := func(id string) Step {
		t.Helper()
		all, err := b.Steps("f1")
		b.must(err)
		return all[slices.IndexFunc(all, func(o Step) bool { return o.ID == id })]
	}
	for _, id := range ids {
		if turned, err := b.TurnOn(shown(id)); err != nil || !turned {
			t.Fatalf("TAG-R6 a person turns it on: %v, %v", turned, err)
		}
		if now := shown(id); !now.On || now.Waits || now.AddedBy != anAgent {
			t.Errorf("TAG-R6 turned on it is %+v, want it on, and still by the agent", now)
		}
	}
	b.want("TAG-R6 of what came meanwhile is to be done", b.due(), "")
	b.later()
	b.must(second(b.TakeSubmission(b.typed("new", "f1"), NoLimit())))
	b.want("TAG-R6 a message after it", len(strings.Split(b.ran("new"), ", ")), 1)
	b.tags("new", forLead)
	b.want("TAG-R6 with its tag", len(strings.Split(b.ran("new"), ", ")), 2)
	theVersionBefore{t, path}.takes("there", b.later())
	b.want("TAG-R13 one that the version before takes", len(strings.Split(b.ran("there"), ", ")), 1)
}

// TestOnlyWhatWasShownIsTurnedOn: it can be changed between the page and the press, or be turned
// on or removed by somebody else.
func TestOnlyWhatWasShownIsTurnedOn(t *testing.T) { // TAG-R6, E9
	t.Parallel()
	for what, change := range map[string]func(b *box, id string) error{
		"another address": func(b *box, id string) error { return b.RetargetStep(id, "https://zz.example/other") },
		"another kind": func(b *box, id string) error {
			_, err := b.DB().Exec("UPDATE steps SET kind = 'slack' WHERE id = ?", id)
			return err
		},
		"for every message": func(b *box, id string) error {
			_, err := b.DB().Exec("UPDATE steps SET only_tag = '' WHERE id = ?", id)
			return err
		},
		"more fields": func(b *box, id string) error {
			return b.RemapStep(id, MapTo([]Mapped{{From: "phone", To: ToNote}}))
		},
	} {
		b := inMemoryBox(t)
		id := b.waitsFor(forLead, "f1", hookTo)[0]
		all, err := b.Steps("f1")
		b.must(err)
		b.must(change(b, id))
		if turned, err := b.TurnOn(all[0]); turned || !errors.Is(err, ErrStepChanged) {
			t.Errorf("TAG-R6 %s since it was shown: %v, %v; want that it was changed", what, turned, err)
		}
		if now, err := b.Steps("f1"); err != nil || !now[0].Waits || now[0].On {
			t.Errorf("TAG-R6 %s since it was shown: it is %+v, %v; want it waiting", what, now, err)
		}
	}
	b := inMemoryBox(t)
	id := b.waitsFor("", "f1", hookTo)[0]
	all, err := b.Steps("f1")
	b.must(err)
	b.must(second(b.TurnOn(all[0])))
	b.must(b.SwitchOffStep(id))
	if turned, err := b.TurnOn(all[0]); turned || err != nil {
		t.Errorf("TAG-R6 the second press, after it was switched off: %v, %v; want nothing done", turned, err)
	}
	b.want("TAG-R6 it stays as its owner left it", b.listedNow("f1"), "-webhook https://crm.example/in")
	b.must(b.RemoveStep(id))
	if turned, err := b.TurnOn(all[0]); turned || !errors.Is(err, ErrNotFound) {
		t.Errorf("TAG-R6 one that is gone: %v, %v; want that there is none", turned, err)
	}
}
