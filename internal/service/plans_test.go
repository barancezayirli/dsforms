package service_test

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/astcheck"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

func exception(t testing.TB, c plan.Change, lastDay time.Time) plan.Exception {
	t.Helper()
	e, err := plan.NewException(c, lastDay)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func planForms(n int) plan.Change { return plan.Change{Forms: &n} }

func (w *world) except(id string, c plan.Change, lastDay time.Time, why string) {
	w.t.Helper()
	w.must(w.SetException(service.Exception{Organization: id, Exception: exception(w.t, c, lastDay), Why: why}))
}

func (w *world) inForce(id string) plan.Plan {
	w.t.Helper()
	p, err := w.InForce(id)
	w.must(err)
	return p.Plan
}

// planned is a plan with these numbers, and with each feature or none.
func planned(name string, forms, users, messages, days, emails int, has bool) plan.Plan {
	return plan.Plan{Name: name, Forms: forms, Users: users, Messages: messages, HeldDays: days, Emails: emails,
		Agents: has, Twenty: has, Freebie: has, OwnName: has}
}

// but is a plan with something of it otherwise.
func but(p plan.Plan, change func(p *plan.Plan)) plan.Plan {
	change(&p)
	return p
}

// from3 is a plan as phase 3 and those before it knew it: with none of the features since then.
func from3(p *plan.Plan) { p.Twenty, p.Freebie, p.OwnName = false, false, false }

// TestAPlanHoldsFromTheNextQuestionOn, changed by a command beside the running service. What
// isn't said stays.
func TestAPlanHoldsFromTheNextQuestionOn(t *testing.T) { // ORG-AC16, ORG-R10
	t.Parallel()
	w := bare(t)
	command := w.opened()
	w.plan(small, settings(3, 4, 5, 14, 6, true))
	w.plan(big, settings(30, 40, 50, 15, 0, false))
	id := w.organization("Boxworks", w.account("ada"))
	want := planned("The small one", 3, 4, 5, 14, 6, true)
	same(t, "ORG-AC16 at first", w.inForce(id), want)

	// Each setting by itself, zero and off among them: 0 means none.
	for what, step := range map[string]struct {
		c    service.PlanChange
		into func(*plan.Plan)
	}{
		"forms":       {service.PlanChange{Change: plan.Change{Forms: ptr(0)}}, func(p *plan.Plan) { p.Forms = 0 }},
		"users":       {service.PlanChange{Change: plan.Change{Users: ptr(9)}}, func(p *plan.Plan) { p.Users = 9 }},
		"messages":    {service.PlanChange{Change: plan.Change{Messages: ptr(1 << 40)}}, func(p *plan.Plan) { p.Messages = 1 << 40 }},
		"held days":   {service.PlanChange{Change: plan.Change{HeldDays: ptr(7)}}, func(p *plan.Plan) { p.HeldDays = 7 }},
		"emails":      {service.PlanChange{Change: plan.Change{Emails: ptr(1 << 40)}}, func(p *plan.Plan) { p.Emails = 1 << 40 }},
		"agents":      {service.PlanChange{Change: plan.Change{Agents: ptr(false)}}, func(p *plan.Plan) { p.Agents = false }},
		"twenty":      {service.PlanChange{Change: plan.Change{Twenty: ptr(false)}}, func(p *plan.Plan) { p.Twenty = false }},
		"freebie":     {service.PlanChange{Change: plan.Change{Freebie: ptr(false)}}, func(p *plan.Plan) { p.Freebie = false }},
		"own name":    {service.PlanChange{Change: plan.Change{OwnName: ptr(false)}}, func(p *plan.Plan) { p.OwnName = false }},
		"its name":    {service.PlanChange{Name: ptr("Starter")}, func(p *plan.Plan) { p.Name = "Starter" }},
		"two of them": {service.PlanChange{Change: plan.Change{Forms: ptr(8), Users: ptr(6)}}, func(p *plan.Plan) { p.Forms, p.Users = 8, 6 }},
	} {
		got, err := command.SetPlan(small, step.c)
		w.must(err)
		step.into(&want)
		same(t, "ORG-AC16 the answer after "+what, got.Plan, want)
		same(t, "ORG-R10 the next question after "+what, w.inForce(id), want)
	}
	plans, err := w.Plans()
	w.must(err)
	same(t, "ORG-AC16 every plan", plans, []service.Plan{
		{ID: big, Plan: planned("The big one", 30, 40, 50, 15, 0, false)},
		{ID: small, Plan: want, First: true},
	})
}

func TestAPlanThatIsRefusedChangesNothing(t *testing.T) { // ORG-AC16
	t.Parallel()
	w := newWorld(t)
	all := settings(1, 2, 3, 4, 5, true)
	without := func(leave func(*plan.Change)) plan.Change { c := all; leave(&c); return c }
	name := ptr("New")
	for what, tc := range map[string]struct {
		id   string
		c    service.PlanChange
		says string
	}{
		"below zero":         {small, service.PlanChange{Change: plan.Change{Forms: ptr(7), Users: ptr(-1)}}, "users"},
		"too many days":      {small, service.PlanChange{Change: plan.Change{Forms: ptr(7), HeldDays: ptr(3651)}}, "held days"},
		"no name in it":      {small, service.PlanChange{Name: ptr(" \t"), Change: plan.Change{Forms: ptr(7)}}, "name"},
		"new, no name":       {"new", service.PlanChange{Change: all}, "name"},
		"new, no forms":      {"new", service.PlanChange{Name: name, Change: without(func(c *plan.Change) { c.Forms = nil })}, "forms"},
		"new, no users":      {"new", service.PlanChange{Name: name, Change: without(func(c *plan.Change) { c.Users = nil })}, "users"},
		"new, no messages":   {"new", service.PlanChange{Name: name, Change: without(func(c *plan.Change) { c.Messages = nil })}, "messages"},
		"new, no held days":  {"new", service.PlanChange{Name: name, Change: without(func(c *plan.Change) { c.HeldDays = nil })}, "held days"},
		"new, no emails":     {"new", service.PlanChange{Name: name, Change: without(func(c *plan.Change) { c.Emails = nil })}, "emails"},
		"new, no agents":     {"new", service.PlanChange{Name: name, Change: without(func(c *plan.Change) { c.Agents = nil }), First: true}, "agents"},
		"new, no twenty":     {"new", service.PlanChange{Name: name, Change: without(func(c *plan.Change) { c.Twenty = nil })}, "twenty"},
		"new, no freebie":    {"new", service.PlanChange{Name: name, Change: without(func(c *plan.Change) { c.Freebie = nil })}, "freebie"},
		"new, no own name":   {"new", service.PlanChange{Name: name, Change: without(func(c *plan.Change) { c.OwnName = nil })}, "own name"},
		"new, below zero":    {"new", service.PlanChange{Name: name, Change: without(func(c *plan.Change) { c.Messages = ptr(-1) })}, "messages"},
		"an id with a blank": {"a b", service.PlanChange{Name: name, Change: all}, "a b"},
		"no id":              {"", service.PlanChange{Name: name, Change: all}, ""},
	} {
		if _, err := w.SetPlan(tc.id, tc.c); err == nil || !strings.Contains(err.Error(), tc.says) {
			t.Errorf("ORG-AC16 %s: %v, want an error with %q", what, err, tc.says)
		}
	}
	plans, err := w.Plans()
	w.must(err)
	same(t, "ORG-AC16 the plans", plans, []service.Plan{
		{ID: big, Plan: planned("The big one", 30, 40, 50, 14, 60, true)},
		{ID: small, Plan: planned("The small one", 3, 4, 5, 14, 6, true), First: true},
	})
}

// TestAnotherPlanBecomesTheFirst: new organizations get it, the others keep theirs (ORG-D10).
func TestAnotherPlanBecomesTheFirst(t *testing.T) { // ORG-AC16
	t.Parallel()
	w := newWorld(t)
	before := w.organization("Before", w.account("ada"))
	p, err := w.SetPlan(big, service.PlanChange{First: true})
	w.must(err)
	same(t, "ORG-AC16 the answer", p.First, true)
	after := w.organization("After", w.account("omar"))
	for id, want := range map[string]string{before: small, after: big} {
		o, err := w.Organization(id)
		w.must(err)
		same(t, "ORG-D10 the plan of "+o.Name, o.Plan, want)
	}
	plans, err := w.Plans()
	w.must(err)
	for _, p := range plans {
		same(t, "ORG-AC16 "+p.ID+" is the first one", p.First, p.ID == big)
	}
	w.plan("new", settings(1, 1, 1, 1, 1, true))
	first, err := w.FirstPlan()
	w.must(err)
	same(t, "ORG-AC16 after a third was made the first one", first.ID, big)
}

func TestAnExceptionIsForOneOrganizationUntilItsLastDay(t *testing.T) { // ORG-AC17, ORG-R10
	t.Parallel()
	w := newWorld(t)
	one, other := w.organization("One", w.account("ada")), w.organization("Other", w.account("omar"))
	forms := func(want int, when string) {
		t.Helper()
		same(t, "ORG-AC17 forms "+when, w.inForce(one).Forms, want)
		same(t, "ORG-AC17 forms of the other "+when, w.inForce(other).Forms, 3)
	}
	last := time.Date(2027, time.March, 31, 0, 0, 0, 0, time.UTC)
	forms(3, "without one")
	w.except(one, plan.Change{Forms: ptr(9), Agents: ptr(false)}, last, "their campaign")
	forms(9, "with one")
	same(t, "ORG-AC17 all of it", w.inForce(one), but(planned("The small one", 9, 4, 5, 14, 6, true), func(p *plan.Plan) { p.Agents = false }))
	_, err := w.SetPlan(small, service.PlanChange{Change: plan.Change{Users: ptr(6)}})
	w.must(err)
	same(t, "ORG-AC17 the rest is the plan's", w.inForce(one).Users, 6)

	w.now = time.Date(2027, time.March, 31, 23, 59, 59, 0, time.UTC)
	forms(9, "in the last second of its last day")
	w.now = time.Date(2027, time.April, 1, 0, 0, 0, 0, time.UTC)
	forms(3, "the day after")
	all, err := w.Exceptions()
	w.must(err)
	if len(all) != 1 || all[0].Organization != one || all[0].Why != "their campaign" || all[0].Forms == nil || *all[0].Forms != 9 ||
		all[0].Agents == nil || *all[0].Agents || all[0].Users != nil || all[0].LastDay.UTC().Format(time.DateOnly) != "2027-03-31" {
		t.Errorf("ORG-AC17 what is kept of it is %+v", all)
	}

	w.now = noon
	w.except(one, plan.Change{Users: ptr(8)}, last, "more people")
	forms(3, "with another in its place")
	same(t, "ORG-AC17 people with the other", w.inForce(one).Users, 8)
	w.must(w.PutOnPlan(one, big))
	same(t, "ORG-AC17 it stays with another plan", w.inForce(one), planned("The big one", 30, 8, 50, 14, 60, true))
	w.must(w.EndException(one))
	same(t, "ORG-AC17 when it was taken away", w.inForce(one).Users, 40)
	is(t, "ORG-AC17 taking away none", w.EndException(one), service.ErrNotFound)
}

// TestWhatWasAgreedIsOfOneOrganization: its own plan, and the last day of its own exception,
// also where every other one has another exception.
func TestWhatWasAgreedIsOfOneOrganization(t *testing.T) { // ORG-AC17, ORG-AC9
	t.Parallel()
	w := newWorld(t)
	type agreed struct {
		forms int
		last  string
	}
	want := map[string]agreed{}
	for i, a := range []agreed{{3, "2027-05-31"}, {30, "2027-04-30"}, {30, "2027-06-30"}, {3, "0001-01-01"}} {
		id := w.organization(fmt.Sprint("Number ", i), w.account(fmt.Sprint("owner", i)))
		w.must(w.PutOnPlan(id, map[int]string{3: small, 30: big}[a.forms]))
		if last, err := time.Parse(time.DateOnly, a.last); err != nil {
			t.Fatal(err)
		} else if !last.IsZero() {
			w.except(id, planForms(40+i), last, "a friend")
		}
		want[id] = a
	}
	for id, a := range want {
		p, last, err := w.Agreed(id)
		w.must(err)
		same(t, "ORG-AC17 what was agreed", agreed{p.Forms, last.Format(time.DateOnly)}, a)
	}
}

func TestAnExceptionThatIsRefused(t *testing.T) { // ORG-AC16, ORG-AC17
	t.Parallel()
	w := newWorld(t)
	id := w.organization("One", w.account("ada"))
	good := exception(t, planForms(9), noon)
	is(t, "ORG-AC16 for no organization", w.SetException(service.Exception{Organization: "nothing", Exception: good, Why: "x"}), service.ErrNotFound)
	for what, e := range map[string]service.Exception{
		"without a reason":   {Organization: id, Exception: good, Why: " "},
		"without a last day": {Organization: id, Exception: plan.Exception{Change: planForms(9)}, Why: "x"},
		"below zero":         {Organization: id, Exception: plan.Exception{Change: planForms(-1), LastDay: noon}, Why: "x"},
		"with nothing in it": {Organization: id, Exception: plan.Exception{LastDay: noon}, Why: "x"},
	} {
		if err := w.SetException(e); err == nil {
			t.Errorf("ORG-AC17 one %s is given", what)
		}
	}
	all, err := w.Exceptions()
	w.must(err)
	same(t, "ORG-AC17 those given", len(all), 0)
	same(t, "ORG-AC17 its forms", w.inForce(id).Forms, 3)
}

// TestWhatIsBrokenInTheDataIsAnError and never a limit that nobody set. The database may
// refuse to be broken like this, which is as good.
func TestWhatIsBrokenInTheDataIsAnError(t *testing.T) { // ORG-AC17, ORG-AC16
	t.Parallel()
	for what, tc := range map[string]struct{ table, from, to string }{
		"a number of an exception below zero": {"exceptions", "4711", "-1"},
		"a last day that is none":             {"exceptions", "2027-03-31", "soon"},
		"a last day left out":                 {"exceptions", "2027-03-31", ""},
		"too many days of an exception":       {"exceptions", "3333", "99999"},
		"a number of a plan below zero":       {"plans", "1234", "-1"},
		"a number of a plan that is none":     {"plans", "1234", "many"},
		"emails of a plan below zero":         {"plans", "5678", "-1"},
		"emails of an exception below zero":   {"exceptions", "2222", "-1"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w := bare(t)
			w.plan(small, settings(3, 1234, 5, 14, 5678, true))
			one, other := w.organization("One", w.account("ada")), w.organization("Other", w.account("omar"))
			w.except(one, plan.Change{Forms: ptr(4711), HeldDays: ptr(3333), Emails: ptr(2222)}, time.Date(2027, time.March, 31, 0, 0, 0, 0, time.UTC), "x")
			column := columnWith(t, w.DB(), tc.table, tc.from, one)
			if _, err := w.DB().Exec("UPDATE "+tc.table+" SET "+column+" = replace("+column+", ?, ?)", tc.from, tc.to); err != nil {
				return // the database refuses it
			}
			if p, err := w.InForce(one); err == nil {
				t.Errorf("ORG-AC17 it answers %+v", p)
			} else if p != (plan.InForce{}) {
				t.Errorf("ORG-AC17 beside the error it answers %+v", p)
			}
			if tc.table == "exceptions" {
				same(t, "ORG-AC17 the forms of the one beside it", w.inForce(other).Forms, 3)
			}
		})
	}
}

func TestWhatAnOrganizationUses(t *testing.T) { // ORG-AC16, ORG-AC17, ORG-D15
	t.Parallel()
	w := newWorld(t)
	ada, omar := w.account("ada"), w.account("omar")
	id, other := w.organization("One", ada), w.organization("Other", omar)
	uses := func(what string, want plan.Usage) {
		t.Helper()
		got, err := w.Usage(id)
		w.must(err)
		same(t, "ORG-AC17 "+what, got, want)
	}
	uses("a new one", plan.Usage{Users: 1})
	w.must(w.AddAddress(id, service.AForm, "f1"))
	w.must(w.AddAddress(id, service.AForm, "f2"))
	w.must(w.AddAddress(id, service.AWaitlist, "w1"))
	w.must(w.AddAddress(other, service.AForm, "f3"))
	uses("two forms, and a waitlist", plan.Usage{Forms: 2, Users: 1})
	w.must(w.AddressLost(id, "f1", support.SurelyLost))
	uses("one form deleted", plan.Usage{Forms: 1, Users: 1})
	w.joins(id, ada, omar, service.Member)
	w.invites(id, ada, "mia@x.example", service.Member)
	uses("a member and an invite", plan.Usage{Forms: 1, Users: 3})
	w.must(w.CopyTally(id, "2027-03", service.Tally{Accepted: 7, Held: 2}))
	w.must(w.CopyTally(id, "2027-02", service.Tally{Accepted: 90, Held: 91}))
	w.must(w.CopyTally(other, "2027-03", service.Tally{Accepted: 80, Held: 81}))
	uses("this month's messages", plan.Usage{Forms: 1, Users: 3, Messages: 7, Held: 2})
	w.now = noon.Add(7 * 24 * time.Hour)
	uses("the invite is too old", plan.Usage{Forms: 1, Users: 2, Messages: 7, Held: 2})
	w.now = time.Date(2027, time.April, 1, 0, 0, 0, 0, time.UTC)
	uses("a new month", plan.Usage{Forms: 1, Users: 2})
	_, err := w.Usage("nothing")
	is(t, "ORG-AC17 of none", err, service.ErrNotFound)
}

// TestACopyNeverMakesACountSmaller, in whatever order the copies of a month come: a late one
// says what was true before.
func TestACopyNeverMakesACountSmaller(t *testing.T) { // ORG-R12, E4
	t.Parallel()
	seed := rand.Uint64()
	random := rand.New(rand.NewPCG(seed, 0))
	w := newWorld(t)
	ids := []string{w.organization("One", w.account("ada")), w.organization("Other", w.account("omar"))}
	months := []string{"2027-02", "2027-03", "2028-03"}
	want := map[string]service.Tally{}
	for range 150 {
		id, month := ids[random.IntN(2)], months[random.IntN(3)]
		copied := service.Tally{Accepted: random.IntN(20), Held: random.IntN(20)}
		w.must(w.CopyTally(id, month, copied))
		is := want[id+month]
		want[id+month] = service.Tally{Accepted: max(is.Accepted, copied.Accepted), Held: max(is.Held, copied.Held)}
		for _, id := range ids {
			for _, month := range months {
				got := w.tally(id, month)
				if got != want[id+month] {
					t.Fatalf("seed %d: E4 after a copy of %+v it is %+v, want %+v", seed, copied, got, want[id+month])
				}
			}
		}
	}
	for what, bad := range map[string]struct {
		id, month string
		t         service.Tally
	}{
		"for no organization": {"nothing", "2027-03", service.Tally{Accepted: 1}},
		"below zero":          {ids[0], "2029-01", service.Tally{Accepted: -1}},
		"held, below zero":    {ids[0], "2029-01", service.Tally{Held: -1}},
		"for a day":           {ids[0], "2029-01-05", service.Tally{Accepted: 1}},
		"for no month":        {ids[0], "", service.Tally{Accepted: 1}},
	} {
		if err := w.CopyTally(bad.id, bad.month, bad.t); err == nil {
			t.Errorf("E4 a copy %s is taken", what)
		}
	}
}

// TestHowManyAreOverAPlan: more in use than is in force for each of them, their exception
// included. As much as the plan has is not over it.
func TestHowManyAreOverAPlan(t *testing.T) { // ORG-AC16, E10
	t.Parallel()
	w := newWorld(t)
	var ids []string
	for _, name := range []string{"forms", "people", "messages", "excepted", "nothing", "elsewhere"} {
		ids = append(ids, w.organization(name, w.account(name)))
	}
	forms, people, messages, excepted, elsewhere := ids[0], ids[1], ids[2], ids[3], ids[5]
	for _, one := range []string{forms, excepted, elsewhere} {
		w.must(w.AddAddress(one, service.AForm, one+"-1"))
		w.must(w.AddAddress(one, service.AForm, one+"-2"))
	}
	w.must(w.AddAddress(messages, service.AForm, "gone"))
	w.must(w.AddressLost(messages, "gone", support.SurelyLost))
	inviter, err := w.Members(people)
	w.must(err)
	_, _, err = w.CreateInvite(service.Invite{Organization: people, Email: "x@x.example", Role: service.Member, By: inviter[0].UserID, Until: noon.Add(time.Hour)})
	w.must(err)
	w.must(w.CopyTally(messages, "2027-03", service.Tally{Accepted: 2}))
	w.must(w.CopyTally(forms, "2027-02", service.Tally{Accepted: 1000}))
	w.except(excepted, planForms(2), noon, "x")
	w.must(w.PutOnPlan(elsewhere, big))
	over := func(what string, c plan.Change, want int) {
		t.Helper()
		_, err := w.SetPlan(small, service.PlanChange{Change: c})
		w.must(err)
		got, err := w.Over(small)
		w.must(err)
		same(t, "E10 "+what, got, want)
	}
	over("all fit", plan.Change{Forms: ptr(2), Users: ptr(2), Messages: ptr(2)}, 0)
	over("one form", plan.Change{Forms: ptr(1)}, 1)
	over("one person too", plan.Change{Users: ptr(1)}, 2)
	over("one message too", plan.Change{Messages: ptr(1)}, 3)
	over("nothing at all", plan.Change{Forms: ptr(0), Users: ptr(0), Messages: ptr(0)}, 5)
	w.must(w.CopyTally(messages, "2027-03", service.Tally{Held: 1000}))
	over("spam is not over a limit", plan.Change{Forms: ptr(9), Users: ptr(9), Messages: ptr(2)}, 0)

	w.now = noon.Add(24 * time.Hour)
	over("the exception and the invite are over", plan.Change{Forms: ptr(1), Users: ptr(1), Messages: ptr(1)}, 3)
	_, err = w.Over("bigg")
	is(t, "E10 of a plan that is none", err, service.ErrNotFound)
	same(t, "E10 nothing of theirs is deleted", func() string { at, _ := w.OrganizationAt(forms + "-2"); return at }(), forms)
}

func TestAnAddressLeadsToItsOrganizationForGood(t *testing.T) { // ORG-AC29
	t.Parallel()
	w := newWorld(t)
	one, other := w.organization("One", w.account("ada")), w.organization("Other", w.account("omar"))
	w.must(w.AddAddress(one, service.AForm, "f1"))
	w.must(w.AddAddress(other, service.AWaitlist, "w1"))
	leads := func(id, want string) {
		t.Helper()
		got, err := w.OrganizationAt(id)
		if err != nil || got != want {
			t.Errorf("ORG-AC29 %s leads to %q, %v; want %q", id, got, err, want)
		}
	}
	leads("f1", one)
	leads("w1", other)
	for _, of := range []service.AddressOf{service.AForm, service.AWaitlist} {
		is(t, "ORG-R6 another organization takes the id of a form as a "+string(of), w.AddAddress(other, of, "f1"), service.ErrAddressTaken)
	}
	is(t, "ORG-R6 another organization deletes it", w.AddressLost(other, "f1", support.SurelyLost), service.ErrNotFound)
	leads("f1", one)
	w.must(w.AddressLost(one, "f1", support.SurelyLost))
	leads("f1", one)
	is(t, "ORG-R6 another one takes it after it was deleted", w.AddAddress(other, service.AForm, "f1"), service.ErrAddressTaken)
	for _, never := range []string{"", "F1", "f1 ", "nothing"} {
		_, err := w.OrganizationAt(never)
		is(t, "ORG-AC29 the form "+never, err, service.ErrNotFound)
	}
	for what, err := range map[string]error{
		"for no organization": w.AddAddress("nothing", service.AForm, "f9"),
		"of nothing known":    w.AddAddress(one, "page", "f9"),
		"without an id":       w.AddAddress(one, service.AForm, ""),
	} {
		if err == nil {
			t.Errorf("ORG-AC29 an address %s is taken", what)
		}
	}
}

// TestTheAddressesOfAnOrganization are the forms and waitlists that are not gone, with when
// each was added, so that one that was never made can be told from one that is being made.
func TestTheAddressesOfAnOrganization(t *testing.T) { // ORG-R6
	t.Parallel()
	w := newWorld(t)
	id, other := w.organization("Boxworks", w.account("ada")), w.organization("Other", w.account("omar"))
	has := func(what, organization string, want ...service.Address) {
		t.Helper()
		got, err := w.Addresses(organization)
		w.must(err)
		for i := range got {
			got[i].Since = got[i].Since.UTC()
		}
		same(t, "ORG-R6 the addresses "+what, got, want)
	}
	has("at first", id)
	later := noon.Add(time.Minute)
	w.must(w.AddAddress(id, service.AWaitlist, "z1"))
	w.now = later
	w.must(w.AddAddress(id, service.AForm, "f2"))
	w.must(w.AddAddress(id, service.AForm, "f1"))
	w.must(w.AddAddress(other, service.AForm, "f3"))
	has("after three", id, service.Address{ID: "z1", Of: service.AWaitlist, Since: noon},
		service.Address{ID: "f1", Of: service.AForm, Since: later}, service.Address{ID: "f2", Of: service.AForm, Since: later})
	w.must(w.AddressLost(id, "z1", support.SurelyLost))
	has("without one that is gone", id, service.Address{ID: "f1", Of: service.AForm, Since: later}, service.Address{ID: "f2", Of: service.AForm, Since: later})
	has("of the other", other, service.Address{ID: "f3", Of: service.AForm, Since: later})
}

// TestAnOrganizationHasNoMoreFormsThanItsPlan: what holds is read in the write that adds the
// address, so that no page and no tool has to ask first.
func TestAnOrganizationHasNoMoreFormsThanItsPlan(t *testing.T) { // ORG-AC18, ORG-R10, ORG-D15, E10
	t.Parallel()
	w := newWorld(t)
	id := w.organization("Boxworks", w.account("ada"))
	n := 0
	adds := func(when string, used, of int) {
		t.Helper()
		n++
		form := fmt.Sprint("f", n)
		err := w.AddAddress(id, service.AForm, form)
		uses, err2 := w.Usage(id)
		w.must(err2)
		if of == 0 { // there is room
			if err != nil || uses.Forms != used+1 {
				t.Errorf("ORG-AC18 %s a form is refused with %v, and there are %d", when, err, uses.Forms)
			}
			return
		}
		var full *plan.FullError
		if !errors.As(err, &full) || full.Room != (plan.Room{Limit: plan.Forms, Used: used, Of: of}) || uses.Forms != used {
			t.Errorf("ORG-AC18 %s a form gets %v, and there are %d; want that %d of %d are used", when, err, uses.Forms, used, of)
		}
		if at, err := w.OrganizationAt(form); err == nil {
			t.Errorf("ORG-AC18 %s the refused one leads to %q", when, at)
		}
	}
	forms := func(n int) {
		t.Helper()
		_, err := w.SetPlan(small, service.PlanChange{Change: planForms(n)})
		w.must(err)
	}
	const room = 0
	forms(2)
	adds("with none of two", 0, room)
	adds("with one of two", 1, room)
	adds("with two of two", 2, 2)
	w.must(w.AddAddress(id, service.AWaitlist, "w1"))
	forms(1)
	adds("with a smaller plan", 2, 1)
	w.except(id, planForms(3), noon, "x")
	adds("with an exception", 2, room)
	adds("with the exception used", 3, 3)
	w.must(w.EndException(id))
	w.must(w.AddressLost(id, "w1", support.SurelyLost))
	adds("after a waitlist was deleted", 3, 1)
	forms(3)
	w.must(w.AddressLost(id, "f1", support.SurelyLost))
	adds("after a form was deleted", 2, room)
	is(t, "ORG-R6 an id that is there, with the plan full", w.AddAddress(id, service.AWaitlist, "f2"), service.ErrAddressTaken)
}

// TestWhatIsGoneIsNotReadToCountWhatIsThere: an address that is gone stays for good, so an
// organization has ever more of them, and making a form must not take longer for it. Every
// question about those that are there is asked of an index that has no other.
func TestWhatIsGoneIsNotReadToCountWhatIsThere(t *testing.T) { // ORG-AC18, ORG-R12
	t.Parallel()
	w := newWorld(t)
	dbfail.ManyConnections(w.DB(), "it asks for each index while it reads the steps of a plan")
	_, files := astcheck.Package(t, ".")
	asked := 0
	for path, f := range files {
		for _, query := range astcheck.Strings(f) {
			if !regexp.MustCompile(`(?s)^\s*SELECT\b.*\bFROM addresses\b.*\bgone = 0`).MatchString(query) {
				continue
			}
			asked++
			rows, err := w.DB().Query("EXPLAIN QUERY PLAN "+query, make([]any, strings.Count(query, "?"))...)
			w.must(err)
			reads := 0
			for rows.Next() {
				var id, parent, unused int
				var step string
				w.must(rows.Scan(&id, &parent, &unused, &step))
				if !strings.Contains(step, " addresses") {
					continue
				}
				reads++
				var index string
				if m := regexp.MustCompile(`INDEX (\w+)`).FindStringSubmatch(step); m != nil {
					if err := w.DB().QueryRow("SELECT coalesce(max(sql), '') FROM sqlite_master WHERE type = 'index' AND name = ?", m[1]).Scan(&index); err != nil {
						t.Fatal(err)
					}
				}
				if !strings.HasPrefix(step, "SEARCH") || !regexp.MustCompile(`(?i)\bWHERE\s+gone\s*=\s*0\b`).MatchString(index) {
					t.Errorf("ORG-AC18 in %s this reads the addresses that are gone too (%s, %q): %s", path, step, index, query)
				}
			}
			w.must(rows.Err())
			rows.Close()
			if reads == 0 {
				t.Errorf("the plan of this names no addresses, so this tests nothing: %s", query)
			}
		}
	}
	if asked < 2 {
		t.Errorf("%d questions about the addresses that are there were found, want the count of forms and the list", asked)
	}
}
