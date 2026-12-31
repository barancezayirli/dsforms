package service_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// TestASearchTakesAnyCapitalsOfAnyAlphabet, and no other letter for a letter (LCH-R10).
func TestASearchTakesAnyCapitalsOfAnyAlphabet(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	of := map[string]string{}
	for name, account := range map[string]string{"Müller": "ada", "Καφές Φως": "omar", "Ёлка": "ivy"} {
		of[name] = w.organization(name, w.account(account))
	}
	for find, name := range map[string]string{"MÜLLER": "Müller", "müller": "Müller", "ΦΩΣ": "Καφές Φως", "φωσ": "Καφές Φως", "ёЛКА": "Ёлка", "ADA@": "Müller"} {
		found, total, _, err := w.FindOrganizations(find, "")
		w.must(err)
		var ids []string
		for _, one := range found {
			ids = append(ids, one.ID)
		}
		if total != 1 || !slices.Equal(ids, []string{of[name]}) {
			t.Errorf("LCH-R10 %q finds %q, %d in all, want %q", find, ids, total, name)
		}
	}
	if found, _, _, err := w.FindOrganizations("MULLER", ""); err != nil || len(found) != 0 {
		t.Errorf("LCH-R10 %q finds %v, %v: U without its dots is another letter", "MULLER", found, err)
	}
}

// isShut suspends one.
func (w *world) isShut(id string) {
	w.t.Helper()
	_, err := w.Suspend(id, "It sent spam.", service.By{})
	w.must(err)
}

// ---- by a form ----

// TestAFormLeadsToItsOrganization, by the whole of its id and by nothing else, and one that is gone says so (LCH-R10).
func TestAFormLeadsToItsOrganization(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	one, two := w.organization("One", w.account("ada")), w.organization("Two", w.account("omar"))
	leaving := w.organization("Leaving", w.account("ivy"))
	for id, of := range map[string]string{"contact-1": one, "contact-11": two, "Contact-1x": two, "deleted-1": one, "leaves-1": leaving} {
		w.must(w.AddAddress(of, service.AForm, id))
	}
	w.must(w.AddAddress(one, service.AWaitlist, "launch-1"))
	w.must(w.AddressLost(one, "deleted-1", support.SurelyLost))
	_, err := w.DB().Exec("UPDATE organizations SET leaving_at = ? WHERE id = ?", "2027-01-01 00:00:00", leaving)
	w.must(err)
	for id, want := range map[string]string{"contact-1": one, "contact-11": two, "Contact-1x": two} {
		if is, err := w.FindByForm(id); err != nil || is.ID != want || is.Name == "" || is.People != 1 {
			t.Errorf("LCH-R10 the form %q leads to %+v (%v), want %s", id, is, err, want)
		}
	}
	for _, id := range []string{"contact", "contact-", "contact-111", "CONTACT-1", "contact-1 ", "contact-1%", "contact_1", "", "%", "launch-1", one, "contact-1\x00", "leaves-1"} {
		if is, err := w.FindByForm(id); !errors.Is(err, service.ErrNotFound) || errors.Is(err, service.ErrFormGone) || is.ID != "" {
			t.Errorf("LCH-R10 %q, which is no form of anybody's, leads to %+v, %v", id, is, err)
		}
	}
	if is, err := w.FindByForm("deleted-1"); !errors.Is(err, service.ErrFormGone) || is.ID != "" {
		t.Errorf("LCH-R10 a form that is deleted leads to %+v, %v; want that it is gone", is, err)
	}
	w.isShut(one)
	if is, err := w.FindByForm("contact-1"); err != nil || !is.Suspended {
		t.Errorf("LCH-R10 the form of one that is suspended leads to %+v (%v)", is, err)
	}
}

// ---- who has their plan how ----

// TestHowAPlanIsHad: free, paid for or given, with what is paid beside it and whether a payment is missing, by what is so
// at the moment. No sum and nothing of Stripe's is in it.
func TestHowAPlanIsHad(t *testing.T) { // LCH-R10
	t.Parallel()
	turn := time.Date(2027, 4, 1, 0, 0, 0, 0, time.UTC)
	settles := func(change func(s *pay.Standing), products ...string) func(w *world, id string) {
		return func(w *world, id string) {
			s := w.paid(products...)
			if change != nil {
				change(&s)
			}
			w.standsAs(id, s)
		}
	}
	late := func(s *pay.Standing) { s.State, s.Failed, s.Invoice = pay.Late, noon.Add(-time.Hour), "in_1" }
	ends := func(s *pay.Standing) { s.NextAt, s.Next = turn, nil }
	then := func(all ...func(w *world, id string)) func(w *world, id string) {
		return func(w *world, id string) {
			for _, do := range all {
				do(w, id)
				w.now = w.now.Add(time.Minute)
			}
		}
	}
	gives := func(plan string) func(w *world, id string) {
		return func(w *world, id string) { w.must(w.PutOnPlan(id, w.called(plan).ID)) }
	}
	for what, tc := range map[string]struct {
		does func(w *world, id string)
		want string
	}{
		"nothing done":                            {func(*world, string) {}, "Start (made up): free"},
		"one paid":                                {settles(nil, "small"), "Small (made up): paid"},
		"one paid with something beside it":       {settles(nil, "small", "mail"), "Small (made up): paid, extras"},
		"one whose payment is missing":            {settles(late, "small"), "Small (made up): paid, missing"},
		"one that the bank took back":             {settles(func(s *pay.Standing) { s.Failed, s.Disputed = noon.Add(-time.Hour), true }, "small"), "Small (made up): paid, missing"},
		"one that was missing and is paid":        {then(settles(late, "small"), settles(nil, "small")), "Small (made up): paid"},
		"given":                                   {gives("Big (made up)"), "Big (made up): given"},
		"given, with something paid beside it":    {then(gives("Big (made up)"), settles(nil, "mail")), "Big (made up): given, extras"},
		"free, with something paid beside it":     {settles(nil, "mail"), "Start (made up): free, extras"},
		"given, and another one paid since":       {then(gives("Big (made up)"), settles(nil, "small")), "Small (made up): paid"},
		"cancelled, until its last day":           {settles(ends, "small"), "Small (made up): paid"},
		"cancelled, and over by the clock alone":  {then(settles(ends, "small"), func(w *world, _ string) { w.now = turn }), "Start (made up): free"},
		"a smaller one from the 1st, on that day": {then(settles(func(s *pay.Standing) { s.NextAt, s.Next = turn, prices("small") }, "big"), func(w *world, _ string) { w.now = turn }), "Small (made up): paid"},
		"ended": {then(settles(nil, "small"), settles(func(s *pay.Standing) { s.State, s.Prices = pay.Ended, nil })), "Start (made up): free"},
		"a free one that new ones don't get anymore": {func(w *world, _ string) {
			w.takesOver(func(c *pay.Catalogue) {
				c.Plans[0].First = false
				c.Plans = append(c.Plans, pay.Plan{Offer: sold("prod_free", 0, 9), Name: "Free (made up)", First: true, Forms: 1})
			})
		}, "Start (made up): free"},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w, id := soldWorld(t)
			tc.does(w, id)
			says := func(o service.FoundOrganization) string {
				all := o.Plan + ": " + o.PlanIs
				if o.PaysExtras {
					all += ", extras"
				}
				if o.PaymentMissing {
					all += ", missing"
				}
				return all
			}
			found, _, _, err := w.FindOrganizations("One", "")
			w.must(err)
			looked, err := w.Look(id)
			w.must(err)
			if len(found) != 1 {
				t.Fatalf("LCH-R10 there are %d", len(found))
			}
			same(t, "LCH-R10 "+what+", it is found with", says(found[0]), tc.want)
			same(t, "LCH-R10 "+what+", looked at it has", says(looked.FoundOrganization), tc.want)
			if looked.Limits.Name != looked.Plan {
				t.Errorf("LCH-R10 %s, it is said to be on %q, with the limits of %q", what, looked.Plan, looked.Limits.Name)
			}
		})
	}
}

// ---- who is over a limit ----

// over are those that FindOver names, by name, each with what it is over.
func (w *world) over(find string) (all []string) {
	w.t.Helper()
	page, total, next, err := w.FindOver(find, "")
	w.must(err)
	if total != len(page) || next != "" {
		w.t.Errorf("LCH-R10 there are %d on the one page of %d, and more from %q", len(page), total, next)
	}
	for _, o := range page {
		says := o.Name + ":"
		for _, r := range o.Over {
			says += fmt.Sprintf(" %s %d of %d", r.Limit, r.Used, r.Of)
		}
		all = append(all, says)
	}
	return all
}

// TestWhoIsOverALimitIsFoundAtOnce: who uses more than is in force for it now, of forms, people, messages or emails. One
// that is just full is not over, and held messages count toward no limit.
func TestWhoIsOverALimitIsFoundAtOnce(t *testing.T) { // LCH-R10, LCH-AC10
	t.Parallel()
	w := newWorld(t)
	w.plan(small, settings(9, 9, 100, 14, 6, true)) // smaller once all of it is there: nobody can make more than they may
	month := func(accepted, held int) func(id string) {
		return func(id string) { w.came(id, accepted, held) }
	}
	forms := func(n int) func(id string) {
		return func(id string) {
			for i := range n {
				w.must(w.AddAddress(id, service.AForm, fmt.Sprintf("%s-%d", id, i)))
			}
		}
	}
	emails := func(n int) func(id string) {
		return func(id string) {
			_, err := w.DB().Exec("INSERT INTO emails_used (organization_id, month, emails) VALUES (?, ?, ?)", id, "2027-03", n)
			w.must(err)
		}
	}
	all := func(does ...func(id string)) func(id string) {
		return func(id string) {
			for _, do := range does {
				do(id)
			}
		}
	}
	people := func(n int) func(id string) {
		return func(id string) {
			for i := range n {
				_, err := w.DB().Exec("INSERT INTO invites (id, organization_id, email, role, link_hash, invited_by, sent_at, until) SELECT ?, ?, ?, 'member', ?, user_id, '2027-03-13 00:00:00', ? FROM members WHERE organization_id = ? LIMIT 1",
					fmt.Sprintf("%s-i%d", id, i), id, fmt.Sprintf("i%d@x.example", i), fmt.Sprintf("%s-h%d", id, i), "2027-03-20 00:00:00", id)
				w.must(err)
			}
		}
	}
	excepts := func(c plan.Change, last time.Time) func(id string) {
		return func(id string) { w.except(id, c, last, "x") }
	}
	for name, does := range map[string]func(id string){
		"a Messages": month(101, 0), "b Full": all(month(100, 0), forms(2), emails(6)), "c Only spam": month(3, 5000), "d Nearly, with spam": month(99, 20),
		"E forms": forms(3), "f People": people(2), "g Emails": emails(7), "h All of it": all(month(250, 1), forms(4), people(3), emails(8)),
		"i Allowed more": all(month(101, 0), excepts(plan.Change{Messages: ptr(101)}, noon)), "j Allowed less": all(month(5, 0), excepts(plan.Change{Messages: ptr(4)}, noon)),
		"k Allowed more until yesterday": all(month(101, 0), excepts(plan.Change{Messages: ptr(101)}, noon.AddDate(0, 0, -1))),
		"l On another plan":              all(func(id string) { w.must(w.PutOnPlan(id, big)) }, forms(3)), "m Nothing": func(string) {}, "n Allowed none": excepts(plan.Change{Messages: ptr(0)}, noon),
		"o Being deleted": all(month(101, 0), func(id string) {
			_, err := w.DB().Exec("UPDATE organizations SET leaving_at = ? WHERE id = ?", "2027-01-01 00:00:00", id)
			w.must(err)
		}),
		"p Suspended": all(month(101, 0), w.isShut),
		"q Last month": func(id string) {
			w.must(w.CopyTally(id, "2027-02", service.Tally{Accepted: 5000}))
		},
	} {
		does(w.organization(name, w.account(strings.NewReplacer(" ", "", ",", "").Replace(name))))
	}
	w.plan(small, settings(2, 2, 100, 14, 6, true))
	same(t, "LCH-R10 over a limit are", w.over(""), []string{"a Messages: messages 101 of 100", "E forms: forms 3 of 2", "f People: users 3 of 2", "g Emails: emails 7 of 6",
		"h All of it: forms 4 of 2 users 4 of 2 messages 250 of 100 emails 8 of 6", "j Allowed less: messages 5 of 4", "k Allowed more until yesterday: messages 101 of 100", "p Suspended: messages 101 of 100"})
	same(t, "LCH-R10 of those that something is searched for in, over a limit are", w.over("ALLOWED"), []string{"j Allowed less: messages 5 of 4", "k Allowed more until yesterday: messages 101 of 100"})
	if is := w.over("nobody"); is != nil {
		t.Errorf("LCH-R10 nobody is found, and over a limit are %q", is)
	}
	// Who is found otherwise has it said beside the name too, and nothing where it is over none.
	found, _, _, err := w.FindOrganizations("messages", "")
	w.must(err)
	full, _, _, err := w.FindOrganizations("full", "")
	w.must(err)
	if len(found) != 1 || len(found[0].Over) != 1 || found[0].Over[0].Limit != plan.Messages || found[0].Over[0].Used != 101 || found[0].Over[0].Of != 100 || len(full) != 1 || len(full[0].Over) != 0 {
		t.Errorf("LCH-R10 found by its name one is over %+v, and one that is full over %+v", found, full)
	}
	// The next month begins with nothing, and the invites are over.
	w.now = time.Date(2027, 4, 1, 0, 0, 0, 0, time.UTC)
	same(t, "LCH-R10 E12 on the first of the next month over a limit are", w.over(""), []string{"E forms: forms 3 of 2", "h All of it: forms 4 of 2"})
}

// TestWhoIsOverALimitComesInPagesOfFifty, in the order of the names, none twice and none left out.
func TestWhoIsOverALimitComesInPagesOfFifty(t *testing.T) { // LCH-R10
	t.Parallel()
	w := newWorld(t)
	w.plan(small, settings(2, 2, 100, 14, 6, true))
	var want []string
	for n := range 121 {
		id := w.organization(fmt.Sprintf("Shop %03d", n), w.account(fmt.Sprintf("u%03d", n)))
		if n%2 == 0 {
			w.came(id, 101, 0)
			want = append(want, id)
		}
	}
	after, seen := "", []string{}
	for n := 0; n == 0 || after != ""; n++ {
		page, total, next, err := w.FindOver("Shop", after)
		w.must(err)
		if total != 61 || len(page) != min(service.Found, 61-len(seen)) || len(page) == 0 {
			t.Fatalf("LCH-R10 page %d has %d of %d, want %d of 61", n+1, len(page), total, min(service.Found, 61-len(seen)))
		}
		for _, one := range page {
			seen = append(seen, one.ID)
		}
		after = next
	}
	same(t, "LCH-R10 those over a limit, page after page, are", seen, want)
	if _, _, _, err := w.FindOver("", "never"); !errors.Is(err, service.ErrNoPage) {
		t.Errorf("LCH-R10 after one that is not there it is %v", err)
	}
}

// TestOneBrokenPlanLeavesTheOthersFound: whatever is broken of what one organization may, the others are found with all that is
// told of them, on every page, and it stands among them as one that nobody can judge.
func TestOneBrokenPlanLeavesTheOthersFound(t *testing.T) { // LCH-R10, LCH-AC10, design E12
	t.Parallel()
	breaks := func(query string) func(w *world, id string) {
		return func(w *world, id string) {
			_, err := w.DB().Exec(query, id)
			w.must(err)
		}
	}
	for what, does := range map[string]func(w *world, id string){
		"the last day of its other limits": func(w *world, id string) {
			w.except(id, planForms(9), noon, "x")
			breaks("UPDATE exceptions SET last_day = 'soon' WHERE organization_id = ?")(w, id)
		},
		"a number of its other limits": func(w *world, id string) {
			w.except(id, planForms(9), noon, "x")
			breaks("UPDATE exceptions SET forms = -1 WHERE organization_id = ?")(w, id)
		},
		"a number of its plan": func(w *world, id string) {
			w.must(w.PutOnPlan(id, big))
			breaks("UPDATE plans SET held_days = -1 WHERE id = (SELECT plan FROM organizations WHERE id = ?)")(w, id)
		},
		"what it pays beside its plan": func(w *world, id string) {
			w.must(support.HasExtra(w.DB(), id, "more", plan.Extra{Emails: 5}, time.Time{}))
			breaks("UPDATE extras SET emails = -5 WHERE ? <> ''")(w, id)
		},
	} {
		t.Run(what, func(t *testing.T) {
			t.Parallel()
			w := newWorld(t)
			w.plan(small, settings(9, 9, 100, 14, 6, true))
			var want, over []string
			for n := range 60 { // more than a page, and the broken one is the last of the first
				id := w.organization(fmt.Sprintf("Shop %02d", n), w.account(fmt.Sprintf("u%02d", n)))
				is := service.PlanFree
				if n%2 == 0 || n == 49 {
					w.came(id, 101, 0)
				}
				if n == 49 {
					does(w, id)
					is = service.PlanUnreadable
				}
				want = append(want, id+" "+is)
				if n%2 == 0 || n == 49 {
					over = append(over, id+" "+is)
				}
			}
			for list, tc := range map[string]struct {
				find func(find, after string) ([]service.FoundOrganization, int, string, error)
				want []string
			}{"all": {w.FindOrganizations, want}, "those over a limit": {w.FindOver, over}} {
				var got []string
				for after, n := "", 0; n == 0 || after != ""; n++ {
					page, total, next, err := tc.find("", after)
					w.must(err)
					if total != len(tc.want) {
						t.Errorf("LCH-R10 of %s there are %d, want %d", list, total, len(tc.want))
					}
					for _, o := range page {
						got = append(got, o.ID+" "+o.PlanIs)
						if o.Name == "" || o.PlanIs == service.PlanUnreadable && len(o.Over) > 0 || o.PlanIs != service.PlanUnreadable && list != "all" && len(o.Over) != 1 {
							t.Errorf("LCH-R10 of %s one is %+v", list, o)
						}
					}
					after = next
				}
				if !slices.Equal(got, tc.want) {
					t.Errorf("LCH-R10 of %s, page after page, there are\n%q\nwant\n%q", list, got, tc.want)
				}
			}
			broken, _, _ := strings.Cut(want[49], " ")
			if is, err := w.Look(broken); err == nil || errors.Is(err, service.ErrNotFound) || is.ID != "" {
				t.Errorf("LCH-R10 looked at, the one that can't be read is %+v, %v", is, err)
			}
		})
	}
}
