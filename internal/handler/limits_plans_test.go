package handler

import (
	"html"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/store"
)

// The one box of a limit where plans are sold (T23 of phase 3): an owner is led to the plans, and
// anybody else is told who can change the plan, as plan.usage.admin has it. Where no plan has more
// of what is used up, the box is the one of a service without Stripe, which limits_box_test.go
// has. What More has in it is tested in the whole program (hosted_see_plans_test.go).

const itsPlans = "/o/one/admin/plan/choose"

// someAgents is the plan of an organization that has no agents.
type someAgents struct{ more More }

func (a someAgents) Agents() (bool, More, error) { return false, a.more, nil }

// sellsMore is aPlan with a More of its own.
type sellsMore struct {
	aPlan
	more More
}

func (p *sellsMore) More() (More, error) { return p.more, nil }

// boxesOfLimits is each box that there is, as somebody meets it: by the limit it is about, so
// that Plans can have more of that one alone, or of every other.
func boxesOfLimits(t *testing.T, a Asking) map[string]map[string]any {
	t.Helper()
	now := aDay(t, "2026-12-22")
	full := func(limit plan.Limit) plan.Room {
		return plan.InForce{Plan: plan.Plan{Forms: 1, Users: 1, Messages: 1, Emails: 1}}.Room(limit, plan.Usage{Forms: 1, Users: 1, Messages: 1, Emails: 1})
	}
	agents, err := agentsBox(someAgents{a.More}, a.Changes)
	if err != nil {
		t.Fatal(err)
	}
	r := ofA(roles.Admin, nil)
	if a.Changes {
		r = ofAnOwner(nil)
	}
	mail := func(p aPlan, ask func(b *Base) (map[string]any, bool)) map[string]any {
		p.now = now
		box, degraded := ask(&Base{Hosted: true, Plan: &sellsMore{p, a.More}})
		if degraded {
			t.Fatal("the plan of the test can't be read")
		}
		return box
	}
	all := map[string]map[string]any{
		"forms":                a.Reached(full(plan.Forms)),
		"users":                a.Reached(full(plan.Users)),
		"messages":             a.Reached(full(plan.Messages)),
		"messages, what waits": a.Waits(WaitingNow{Now: now, Days: []store.WaitingDay{{FormID: "f", Came: now, Until: now.AddDate(0, 1, 0), Count: 2}}}),
		"messages, not spam":   a.Released(Released{Waiting: 1, Until: now.AddDate(0, 1, 0), Of: 1, Used: 1, Known: true}),
		"messages, hidden":     a.Hidden(now, 1, 14),
		"emails, none":         mail(aPlan{noEmails: true}, func(b *Base) (map[string]any, bool) { return b.noEmail(r, "It is kept.") }),
		"emails, used up": mail(aPlan{usedEmails: 10}, func(b *Base) (map[string]any, bool) {
			return b.usedUp(r, func(again string) string { return "It goes on on " + again + "." })
		}),
		"agents": agents,
	}
	for _, f := range notAgents() {
		box, in, err := (&Base{Hosted: true, Plan: &sellsMore{aPlan{now: now}, a.More}}).NotInPlan(r, f)
		if in || err != nil || box == nil {
			t.Fatalf("ACT-R23 of a plan without %s there is the box %v, that it is in it %v, and %v", f, box, in, err)
		}
		all[string(f)] = box
	}
	return all
}

// notAgents are the features that the part not-in-plan is for. Agents have a box of their own, from
// before it, which a member sees too.
func notAgents() []plan.Feature {
	return slices.DeleteFunc(slices.Clone(plan.AllFeatures), func(f plan.Feature) bool { return f == plan.Agents })
}

// morePlans have more of one thing, or of all but that one.
func morePlans(of string, alone bool) Plans {
	has := func(what string) bool { return (what == of) == alone }
	p := Plans{At: itsPlans, Forms: has("forms"), Users: has("users"), Messages: has("messages"), Emails: has("emails")}
	for _, f := range plan.AllFeatures {
		name := strings.ReplaceAll(string(f), "_", "")
		field := reflect.ValueOf(&p).Elem().FieldByNameFunc(func(one string) bool { return strings.EqualFold(one, name) })
		if !field.IsValid() {
			panic("ACT-R23 handler.Plans can't say whether a plan on sale has " + string(f))
		}
		field.SetBool(has(string(f)))
	}
	return p
}

// TestEachLimitLeadsAnOwnerToThePlans that have more of it, and to us where they have more of
// everything else.
func TestEachLimitLeadsAnOwnerToThePlans(t *testing.T) { // PAY-AC40, PAY-R23, ACT-R23, limit.reached.shapes, limit.waiting
	t.Parallel()
	looked := 0
	for name := range boxesOfLimits(t, owner("Boxworks")) {
		of, _, _ := strings.Cut(name, ",")
		for _, helps := range []bool{true, false} {
			a := owner("Boxworks")
			before := boxesOfLimits(t, a)[name]
			a.Plans = morePlans(of, helps)
			page, words := drawnBox(t, boxesOfLimits(t, a)[name])
			looked++
			if was, wordsBefore := drawnBox(t, before); !helps {
				if page != was {
					t.Errorf("PAY-AC40 %s: no plan has more of it, and an owner reads %q, want as without Stripe %q", name, words, wordsBefore)
				}
				continue
			} else if want := strings.TrimSuffix(wordsBefore, "Ask us for more") + "See plans"; words != want {
				t.Errorf("PAY-AC40 %s: an owner reads\n%s\nwant\n%s", name, words, want)
			}
			links := itsLink.FindAllStringSubmatch(page, -1)
			if len(links) != 1 || links[0][1] != "btn btn-primary" || html.UnescapeString(links[0][2]) != itsPlans || strings.TrimSpace(links[0][3]) != "See plans" {
				t.Errorf("PAY-AC40 %s: the box has the links %q, want the one button to the plans", name, links)
			}
		}
	}
	if want := 2 * (9 + len(notAgents())); looked != want {
		t.Errorf("%d boxes were looked at, want %d", looked, want)
	}
}

// TestMoreEmailsAreAdded to the plan that somebody has: the box of a plan without emails leads there,
// that of a month whose emails are used where no plan has more of them, and no other box does (T25 of
// phase 3).
func TestMoreEmailsAreAdded(t *testing.T) { // PAY-AC21, PAY-AC40, PAY-R19, form.notify.extra
	t.Parallel()
	const itsExtra = "/o/one/admin/plan/extras/mail"
	ofEmails := 0
	for name := range boxesOfLimits(t, owner("Boxworks")) {
		of, _, _ := strings.Cut(name, ",")
		for _, plansToo := range []bool{true, false} {
			drawn := func(a Asking, add string) (page, words string) {
				a.Plans = Plans{At: itsPlans, Emails: plansToo, AddEmail: add}
				return drawnBox(t, boxesOfLimits(t, a)[name])
			}
			a, b := owner("Boxworks"), notOwner("ada@example.com")
			page, words := drawn(a, itsExtra)
			others, theyRead := drawn(b, itsExtra)
			if of != "emails" {
				if was, _ := drawn(a, ""); page != was {
					t.Errorf("PAY-AC21 %s: with emails to add an owner reads %q", name, words)
				}
				if was, _ := drawn(b, ""); others != was {
					t.Errorf("PAY-AC21 %s: with emails to add a colleague reads %q", name, theyRead)
				}
				continue
			}
			ofEmails++
			to, says, not := itsExtra, "Add email", "See plans"
			if plansToo && name == "emails, used up" {
				to, says, not = itsPlans, "See plans", "Add email"
			}
			links := itsLink.FindAllStringSubmatch(page, -1)
			if len(links) != 1 || links[0][1] != "btn btn-primary" || html.UnescapeString(links[0][2]) != to || strings.TrimSpace(links[0][3]) != says {
				t.Errorf("PAY-AC21 %s, a plan has more: %v: the box has the links %q, want the one button %q", name, plansToo, links, says)
			}
			if strings.Contains(words, not) || strings.Contains(words, "Ask us") || strings.Contains(words, "bigger plan") {
				t.Errorf("PAY-AC21 %s: an owner reads %q", name, words)
			}
			if strings.Contains(others, "<a ") || strings.Contains(others, itsExtra) || !strings.HasSuffix(theyRead, " ada@example.com, the owner, can change the plan.") {
				t.Errorf("PAY-AC21 %s: a colleague reads %q, want who can change the plan and no way there: %s", name, theyRead, others)
			}
		}
	}
	if ofEmails != 4 {
		t.Errorf("%d boxes about emails were looked at, want 4", ofEmails)
	}
}

// TestWhoeverCanNotChangeThePlanReadsWhoCan: each box names the owners, and leads nowhere.
func TestWhoeverCanNotChangeThePlanReadsWhoCan(t *testing.T) { // PAY-AC40, PAY-R23, ACT-R23, limit.reached.member, plan.usage.admin
	t.Parallel()
	for name := range boxesOfLimits(t, notOwner("ada@example.com")) {
		of, _, _ := strings.Cut(name, ",")
		for _, helps := range []bool{true, false} {
			a := notOwner("ada@example.com")
			was, wordsBefore := drawnBox(t, boxesOfLimits(t, a)[name])
			a.Plans = morePlans(of, helps)
			page, words := drawnBox(t, boxesOfLimits(t, a)[name])
			if strings.Contains(page, "<a ") || strings.Contains(page, itsPlans) || strings.Contains(words, "See plans") {
				t.Errorf("PAY-AC40 %s: the box leads somebody on who can't change the plan: %s", name, page)
			}
			if !helps {
				if page != was {
					t.Errorf("PAY-AC40 %s: no plan has more of it, and a colleague reads %q, want as without Stripe %q", name, words, wordsBefore)
				}
				continue
			}
			if want := strings.TrimSuffix(wordsBefore, "Ask ada@example.com, the owner, for more.") + "ada@example.com, the owner, can change the plan."; words != want {
				t.Errorf("PAY-AC40 %s: a colleague reads\n%s\nwant\n%s", name, words, want)
			}
		}
	}
	for want, owners := range map[string][]string{
		"": nil,
		" a@x.example, the owner, can change the plan.":                                       {"a@x.example"},
		" a@x.example and b@x.example, the owners, can change the plan.":                      {"a@x.example", "b@x.example"},
		" a@x.example, b@x.example and c@x.example, the owners, can change the plan.":         {"a@x.example", "b@x.example", "c@x.example"},
		" a@x.example, b@x.example, c@x.example and 2 more, the owners, can change the plan.": {"a@x.example", "b@x.example", "c@x.example", "d@x.example", "e@x.example"},
	} {
		a := notOwner(owners...)
		a.Plans = morePlans("users", true)
		if _, words := drawnBox(t, boxesOfLimits(t, a)["users"]); words != "Boxworks uses 1 of 1 user No place is free for another one. The people you have keep their place."+want {
			t.Errorf("PAY-AC40 with the owners %q a colleague reads %q, want it to end with %q", owners, words, want)
		}
	}
}

// TestThePlansNeedNoAddressOfOurs: with nobody to write to an owner is led there all the same,
// and an address of the plans without a plan that has more leads nobody anywhere.
func TestThePlansNeedNoAddressOfOurs(t *testing.T) { // PAY-AC40, PAY-R23
	t.Parallel()
	a := owner("Boxworks")
	a.Contact, a.Plans = "", morePlans("forms", true)
	page, words := drawnBox(t, boxesOfLimits(t, a)["forms"])
	if !strings.HasSuffix(words, " See plans") || !strings.Contains(page, `href="`+itsPlans+`"`) {
		t.Errorf("PAY-AC40 without an address to write to an owner reads %q", words)
	}
	a.Plans = Plans{At: itsPlans}
	if page, words := drawnBox(t, boxesOfLimits(t, a)["forms"]); strings.Contains(page, "<a ") {
		t.Errorf("PAY-AC40 with no bigger plan and nobody to write to the box leads on: %q", words)
	}
	a.Plans = Plans{Forms: true} // it can't be told where
	a.Contact = "hello@forms.example"
	if _, words := drawnBox(t, boxesOfLimits(t, a)["forms"]); !strings.HasSuffix(words, " Ask us for more") {
		t.Errorf("PAY-AC40 with no address of the plans an owner reads %q", words)
	}
}

// TestAHostileNameLeadsToThePlansAllTheSame: the name is no part of the address any more.
func TestAHostileNameLeadsToThePlansAllTheSame(t *testing.T) { // PAY-AC40
	t.Parallel()
	for i, name := range []string{`<b>Söhne</b> & "Co"`, "a?subject=x&body=y", "\u202egnp.exe", strings.Repeat("ab ", 40), ""} {
		a := owner(name)
		a.Plans = morePlans("messages", true)
		for _, box := range []string{"messages, what waits", "messages, hidden", "messages, not spam"} {
			page, _ := drawnBox(t, boxesOfLimits(t, a)[box])
			if links := itsLink.FindAllStringSubmatch(page, -1); len(links) != 1 || html.UnescapeString(links[0][2]) != itsPlans || strings.Contains(page, "<b>S") {
				t.Errorf("PAY-AC40 %s of an organization with the name %d: the links are %q", box, i, links)
			}
		}
	}
}
