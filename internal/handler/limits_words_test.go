package handler

import (
	"strings"
	"testing"
)

// The words of a limit for an agent, and those of the pages of paying (T23 and T22 of phase 3).
// How each page draws them is tested with the pages (internal/hosted/buyer_*_test.go).

// TestWhatAnAgentIsToldAfterALimit: an owner's where to look, anybody else's who can change the
// plan, and nothing where no plan that is sold has more. Never an address, and a name that
// somebody typed stays within itself: what in it would turn the words round is dropped.
func TestWhatAnAgentIsToldAfterALimit(t *testing.T) { // PAY-AC40, PAY-R23, ORG-AC26
	t.Parallel()
	const ada, mia, turned = "ada@people.example", "mia@people.example", "\u202eevil@people.example"
	set := func(one string) string { return "\u2068" + one + "\u2069" }
	of := func(at string, changes bool, owners ...string) Asking {
		return Asking{Changes: changes, More: More{Organization: "Boxworks", Contact: "hello@forms.example", Owners: owners, Plans: Plans{At: at}}}
	}
	const owner = "See plans on the plan page of this organization, in the app, shows a plan with more."
	for what, tt := range map[string]struct {
		asks  Asking
		helps bool
		want  string
	}{
		"an owner":                         {of(itsPlans, true, ada), true, owner},
		"an owner, and nothing has more":   {of(itsPlans, true, ada), false, ""},
		"an owner without Stripe":          {of("", true, ada), true, ""},
		"another":                          {of(itsPlans, false, ada), true, set(ada) + ", the owner, can change the plan."},
		"another of two owners":            {of(itsPlans, false, ada, mia), true, set(ada) + " and " + set(mia) + ", the owners, can change the plan."},
		"another, and nothing has more":    {of(itsPlans, false, ada), false, ""},
		"another without Stripe":           {of("", false, ada), true, ""},
		"another, and no owner is known":   {of(itsPlans, false), true, ""},
		"an owner's name that turns words": {of(itsPlans, false, turned), true, set("evil@people.example") + ", the owner, can change the plan."},
	} {
		got := tt.asks.ForAgent(tt.helps)
		if got != tt.want {
			t.Errorf("PAY-AC40 %s: an agent is told %q, want %q", what, got, tt.want)
		}
		for _, no := range []string{itsPlans, "/admin", "mailto:", "hello@forms.example"} {
			if strings.Contains(got, no) {
				t.Errorf("PAY-AC40 %s: an agent learns of %q: %q", what, no, got)
			}
		}
	}
}

// TestTheWayOutOfALimit is one button at the most: to the plans where one that is sold has more,
// else to us, and none for whoever can't change the plan.
func TestTheWayOutOfALimit(t *testing.T) { // PAY-AC40, PAY-AC5, PAY-R23
	t.Parallel()
	const mail = "mailto:hello@forms.example?subject=Box%20%26%20works"
	for what, tt := range map[string]struct {
		changes   bool
		at, to    string
		helps     bool
		words, is string
	}{
		"an owner":                             {true, itsPlans, "hello@forms.example", true, "See plans", itsPlans},
		"an owner, and nothing has more":       {true, itsPlans, "hello@forms.example", false, "Ask us for more", mail},
		"an owner without Stripe":              {true, "", "hello@forms.example", true, "Ask us for more", mail},
		"an owner, with no address of ours":    {true, itsPlans, "", true, "See plans", itsPlans},
		"an owner, with neither":               {true, "", "", true, "", ""},
		"another":                              {false, itsPlans, "hello@forms.example", true, "", ""},
		"another, and nothing that would help": {false, itsPlans, "hello@forms.example", false, "", ""},
	} {
		words, to := Asking{Changes: tt.changes, More: More{Organization: "Box & works", Contact: tt.to, Plans: Plans{At: tt.at}}}.Way(tt.helps)
		if words != tt.words || to != tt.is {
			t.Errorf("PAY-AC40 %s: the button is %q, to %q; want %q, to %q", what, words, to, tt.words, tt.is)
		}
	}
}

// TestTheWordsOfPaying: counted things in their right number, and nothing where there is nothing
// to say.
func TestTheWordsOfPaying(t *testing.T) { // PAY-AC7, PAY-AC16, plan.choose.done
	t.Parallel()
	for messages, want := range map[int]string{-1: "", 0: "", 1: "Your 1 waiting message is in the inbox.",
		2: "Your 2 waiting messages are in the inbox.", 1234: "Your 1,234 waiting messages are in the inbox."} {
		if got := CameIn(messages); got != want {
			t.Errorf("PAY-AC7 with %d messages that came in it says %q, want %q", messages, got, want)
		}
	}
	for has, want := range map[[4]int]string{
		{}:                "",
		{0, 0, 0, 5000}:   "5,000 emails",
		{1, 1, 1, 1}:      "1 form, 1 user, 1 submission and 1 email",
		{2, 0, 1000, 0}:   "2 forms and 1,000 submissions",
		{5, 5, 5000, 0}:   "5 forms, 5 users and 5,000 submissions", // D2
		{0, 12, 0, 43210}: "12 users and 43,210 emails",
	} {
		if got := Gives(has[0], has[1], has[2], has[3]); got != want {
			t.Errorf("PAY-AC16 an extra with %v adds %q, want %q", has, got, want)
		}
	}
}
