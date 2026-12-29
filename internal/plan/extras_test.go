package plan_test

import (
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/plan"
)

// An extra adds to a plan, and an exception holds in the place of both (T19 of phase 3). What is
// expected comes from planning/specs/payments.md and planning/designs/phase-3-payments.md, §2
// and E14. Every number is made up.

// TestEmailsAreOneNumber: a plan says how many go out in a month, for messages and to waitlists
// alike, and has no switch for either.
func TestEmailsAreOneNumber(t *testing.T) { // PAY-R17, design §2
	t.Parallel()
	var numbers, switches []string
	for _, f := range settings() {
		if isNumber(f) {
			numbers = append(numbers, f.Name)
		} else {
			switches = append(switches, f.Name)
		}
	}
	slices.Sort(numbers)
	slices.Sort(switches)
	if want := []string{"Emails", "Forms", "HeldDays", "Messages", "Users"}; !slices.Equal(numbers, want) {
		t.Errorf("PAY-R17 the numbers of a plan are %v, want %v", numbers, want)
	}
	if want := []string{"Agents", "Freebie", "OwnName", "Twenty"}; !slices.Equal(switches, want) {
		t.Errorf("PAY-R17 what a plan has or has not is %v, want %v", switches, want)
	}
}

// TestAnExtraAddsToThePlan: whatever it adds, on top of what the plan has, and nothing else of
// the plan is different.
func TestAnExtraAddsToThePlan(t *testing.T) { // PAY-AC17, PAY-R17
	t.Parallel()
	now := at(t, "2027-03-10T12:00:00Z")
	hundred := plan.Extra{Emails: 100}
	for name, tt := range map[string]struct {
		emails int // of the plan
		extras []plan.Extra
		want   func(*plan.Plan)
	}{
		"a plan with no emails and an extra of 100": {0, []plan.Extra{hundred}, func(p *plan.Plan) { p.Emails = 100 }},
		"a plan with 50 and the same extra":         {50, []plan.Extra{hundred}, func(p *plan.Plan) { p.Emails = 150 }},
		"no extra":                                  {50, nil, func(p *plan.Plan) {}},
		"an extra that adds nothing":                {50, []plan.Extra{{}}, func(p *plan.Plan) {}},
		"two that add emails":                       {50, []plan.Extra{hundred, {Emails: 7}}, func(p *plan.Plan) { p.Emails = 157 }},
		"each number it can add": {50, []plan.Extra{{Forms: 10, Users: 20, Messages: 30, Emails: 40}, {Forms: 1, Users: 2, Messages: 3, Emails: 4}},
			func(p *plan.Plan) { p.Forms, p.Users, p.Messages, p.Emails = 13, 26, 39, 94 }},
		"more than any number": {math.MaxInt - 1, []plan.Extra{{Forms: math.MaxInt, Users: math.MaxInt, Messages: math.MaxInt, Emails: 2}, {Emails: math.MaxInt}},
			func(p *plan.Plan) {
				p.Forms, p.Users, p.Messages, p.Emails = math.MaxInt, math.MaxInt, math.MaxInt, math.MaxInt
			}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			has := small // 2 forms, 4 users, 6 messages
			has.Emails = tt.emails
			want := has
			tt.want(&want)
			before := slices.Clone(tt.extras)
			if got := plan.Effective(has, tt.extras, plan.Exception{}, now).Plan; got != want {
				t.Errorf("PAY-AC17 it has %+v, want %+v", got, want)
			}
			if !slices.Equal(tt.extras, before) {
				t.Errorf("the extras it was given are %+v now, and were %+v", tt.extras, before)
			}
		})
	}
}

// TestAnExceptionHoldsInThePlaceOfPlanAndExtras, for each number that it names, through its last
// day. Then their sum holds again.
func TestAnExceptionHoldsInThePlaceOfPlanAndExtras(t *testing.T) {
	inEachZone(t, anExceptionHoldsInThePlaceOfPlanAndExtras)
} // PAY-AC17, design E14

func anExceptionHoldsInThePlaceOfPlanAndExtras(t *testing.T) {
	extras := []plan.Extra{{Forms: 10, Emails: 100}}
	has := small
	has.Emails = 50
	sum := has
	sum.Forms, sum.Emails = 12, 150
	for name, tt := range map[string]struct {
		change plan.Change
		want   func(*plan.Plan)
	}{
		"fewer emails":    {plan.Change{Emails: set(30)}, func(p *plan.Plan) { p.Emails = 30 }},
		"more emails":     {plan.Change{Emails: set(900)}, func(p *plan.Plan) { p.Emails = 900 }},
		"no emails":       {plan.Change{Emails: set(0)}, func(p *plan.Plan) { p.Emails = 0 }},
		"something else":  {plan.Change{Users: set(9)}, func(p *plan.Plan) { p.Users = 9 }},
		"forms, and more": {plan.Change{Forms: set(1), Agents: set(false)}, func(p *plan.Plan) { p.Forms, p.Agents = 1, false }},
	} {
		with := sum
		tt.want(&with)
		e := plan.Exception{Change: tt.change, LastDay: at(t, "2027-01-31T00:00:00Z")}
		for now, want := range map[string]plan.Plan{"2027-01-31T23:59:59Z": with, "2027-02-01T00:00:00Z": sum} {
			if got := plan.Effective(has, extras, e, at(t, now)).Plan; got != want {
				t.Errorf("PAY-AC17 %s, at %s: %+v, want %+v", name, now, got, want)
			}
		}
	}
}

// TestAnExtraThatTakesAwayIsRefused by the name of its number: it may only add.
func TestAnExtraThatTakesAwayIsRefused(t *testing.T) { // PAY-R17
	t.Parallel()
	numbers := reflect.VisibleFields(reflect.TypeFor[plan.Extra]())
	if len(numbers) != 4 {
		t.Fatalf("an extra has the numbers %v, want forms, users, messages and emails", numbers)
	}
	for _, f := range numbers {
		for n, refused := range map[int]bool{math.MinInt: true, -1: true, 0: false, 1: false, math.MaxInt: false} {
			x := plan.Extra{Forms: 1, Users: 1, Messages: 1, Emails: 1}
			reflect.ValueOf(&x).Elem().FieldByName(f.Name).SetInt(int64(n))
			err := x.Check()
			if (err != nil) != refused {
				t.Errorf("an extra with %d for %s: %v, want it refused: %v", n, f.Name, err, refused)
			}
			if err != nil && !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(f.Name)) {
				t.Errorf("the refusal of %d for %s names it not: %q", n, f.Name, err)
			}
		}
	}
}
