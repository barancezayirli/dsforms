package hosted

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/access"
	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/handler"
	"github.com/barancezayirli/formward/internal/pay"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// What an agent and the page of a further organization say of the plans that are sold (T23 of
// phase 3), and what they say where that can't be read. The pages in a browser are tested with
// the whole program, in hosted_see_plans_test.go.

// sellsBigger puts two plans on sale. Start is the first one, with 4 messages a month, and Bigger
// has more of that alone.
func (o *team) sellsBigger(bigger bool) {
	o.t.Helper()
	of := func(id string, cents int64, place int) pay.Offer {
		return pay.Offer{Product: id, Price: "price_" + id, Sum: pay.Money{Amount: cents, Currency: "usd"}, Place: place, OnSale: true}
	}
	c := pay.Catalogue{Plans: []pay.Plan{{Offer: of("prod_start", 0, 1), Name: "Start", First: true, Forms: 9, Users: 9, Submissions: 4, HeldDays: 14, Emails: 5}}}
	if bigger {
		c.Plans = append(c.Plans, pay.Plan{Offer: of("prod_bigger", 900, 2), Name: "Bigger", Forms: 9, Users: 9, Submissions: 40, HeldDays: 14, Emails: 5})
	}
	o.must(o.main.TakeCatalogue(c))
}

// free is an organization on the first plan that is sold, made by somebody new.
func (o *team) free(email, name string) (who access.User, id string) {
	o.t.Helper()
	who, err := anAccount(o.main.Main, email)
	o.must(err)
	made, err := o.main.CreateOrganization(name, who.ID)
	o.must(err)
	return who, made.ID
}

// TestWhatAnAgentIsToldOfThePlans after why a text is kept back: where to look, or who can. It is
// left out where no plan has more messages, without Stripe, and where the plans can't be read.
// Never does it hold an address.
func TestWhatAnAgentIsToldOfThePlans(t *testing.T) { // PAY-AC40, PAY-R23, PAY-AC5, ORG-AC21, E15
	t.Parallel()
	const (
		owners = "See plans on the plan page of this organization, in the app, shows a plan with more."
		others = "\u2068omar@people.example\u2069, the owner, can change the plan."
	)
	o := newTeam(t)
	o.sellsBigger(true)
	_, id := o.free("omar@people.example", "Boxworks")
	says := func(what string, sells bool, owner, other string) {
		t.Helper()
		a := AgentPages{Main: o.main.Main, ID: id, Contact: "hello@forms.example", Sells: sells}
		for changes, want := range map[bool]string{true: owner, false: other} {
			got := a.HiddenMore(changes)
			if got != want {
				t.Errorf("PAY-AC40 %s an agent of whoever may change the plan (%v) is told %q, want %q", what, changes, got, want)
			}
			for _, no := range []string{"/admin", "http", "mailto:", "hello@", id} {
				if strings.Contains(got, no) {
					t.Errorf("PAY-AC40 %s an agent learns of %q: %q", what, no, got)
				}
			}
		}
	}
	says("with a bigger one on sale", true, owners, others)
	says("without Stripe", false, "", "")
	if n := dbfail.Watch(t, o.main.DB()).During(nil, func() { says("without Stripe", false, "", "") }); n != 0 {
		t.Errorf("PAY-AC5 without Stripe the main database is asked %d questions, want none", n)
	}
	o.sellsBigger(false)
	says("with nothing bigger on sale", true, "", "")
	o.sellsBigger(true)

	q := dbfail.Watch(t, o.main.DB())
	var got string
	q.EachAloneOf(t, 0, 1, func() { got = AgentPages{Main: o.main.Main, ID: id, Sells: true}.HiddenMore(true) }, func(refused string) {
		if got != "" {
			t.Errorf("E15 %s an agent is told %q, want nothing", refused, got)
		}
	})
	o.must(o.main.Close())
	says("with a database that is closed", true, "", "")
}

// TestTheWayToThePlansOfTheFreeOne, for whoever may not make a second: to the plans of the one
// that is theirs, by its name. Where that leads to nothing, or can't be read, they are told where
// to ask.
func TestTheWayToThePlansOfTheFreeOne(t *testing.T) { // PAY-AC40, ORG-D18, ORG-AC35, E15
	t.Parallel()
	o := newTeam(t)
	o.sellsBigger(true)
	omar, id := o.free("omar@people.example", "Boxworks")
	reads := func(who access.User) string {
		box := o.a.noSecondOne(who.ID)
		var words strings.Builder
		fmt.Fprint(&words, box["Text"])
		if box["Words"] != nil {
			for _, piece := range box["Words"].([]handler.Piece) {
				words.WriteString(piece.Text)
			}
		}
		return fmt.Sprintf("%s | %v | %v", words.String(), box["LinkText"], box["Link"])
	}
	is := func(what string, who access.User, want string) {
		t.Helper()
		if got := reads(who); got != want {
			t.Errorf("PAY-AC40 %s it reads %q, want %q", what, got, want)
		}
	}
	const asksUs = freeOne + " | Ask us for more | mailto:hello@forms.example"
	to := "You have a free organization already: Boxworks. | See plans | /o/" + id + "/admin/plan/choose"
	is("without Stripe", omar, asksUs)
	o.a.Sells = true
	is("with one of his own", omar, to)
	is("for somebody without one", o.mia, asksUs)
	o.sellsBigger(false)
	is("with nothing else on sale", omar, asksUs)
	o.sellsBigger(true)

	q := dbfail.Watch(t, o.main.DB())
	var got string
	q.EachAloneOf(t, 0, 1, func() { got = reads(omar) }, func(refused string) {
		if got != asksUs {
			t.Errorf("E15 %s it reads %q, want %q", refused, got, asksUs)
		}
	})
	o.must(joins(o.main.Main, id, omar, o.mia))
	o.must(o.main.SetRole(id, o.mia.ID, service.Owner, omar.ID))
	o.must(o.main.SetRole(id, omar.ID, service.Admin, o.mia.ID))
	is("once he owns it no more", omar, asksUs)
	is("for the owner who didn't make it", o.mia, asksUs)
}

// TestOfWhichFeatureAPlanHelps: of each that a plan on sale has and theirs has not. One that is agreed
// on beside the plan is there, and one that was taken away is not given back by a plan.
func TestOfWhichFeatureAPlanHelps(t *testing.T) { // ACT-R23, PAY-AC40, AC48
	t.Parallel()
	of := func(p handler.Plans) string {
		return support.Features(func(f plan.Feature) bool {
			name := strings.ReplaceAll(string(f), "_", "")
			one := reflect.ValueOf(p).FieldByNameFunc(func(field string) bool { return strings.EqualFold(field, name) })
			if !one.IsValid() {
				t.Fatalf("ACT-R23 handler.Plans can't say whether a plan on sale has %q", f)
			}
			return one.Bool()
		})
	}
	o := newTeam(t)
	o.sellsBigger(true)
	_, id := o.free("omar@people.example", "Boxworks")
	helps := func(when, want string) {
		t.Helper()
		more, err := AgentPages{Main: o.main.Main, ID: id, Sells: true}.More()
		o.must(err)
		if got := of(more.Plans); got != want {
			t.Errorf("ACT-R23 %s the plans have more of %q, want %q", when, got, want)
		}
	}
	set := func(product, column string, on bool) { // beside Stripe: which setting becomes which column is tested in internal/service
		t.Helper()
		_, err := o.main.DB().Exec("UPDATE plans SET "+column+" = ? WHERE product = ?", on, product)
		o.must(err)
	}
	agrees := func(f plan.Feature, on bool) {
		t.Helper()
		e, err := plan.NewException(support.Switch(plan.Change{}, f, on), time.Date(2090, time.March, 31, 0, 0, 0, 0, time.UTC))
		o.must(err)
		o.must(o.main.SetException(service.Exception{Organization: id, Why: "a friend", Exception: e}))
	}
	helps("where no plan has any", "")
	for _, f := range plan.AllFeatures {
		set("prod_bigger", string(f), true)
		helps("where the bigger one has "+string(f), string(f))
		agrees(f, true)
		helps("where "+string(f)+" was agreed on", "")
		agrees(f, false)
		helps("where "+string(f)+" was taken away for a while", "")
		o.must(o.main.EndException(id))
		set("prod_start", string(f), true)
		helps("where both have "+string(f), "")
		set("prod_bigger", string(f), false)
		helps("where only their own has "+string(f), "")
		set("prod_start", string(f), false)
	}
	for _, f := range plan.AllFeatures {
		set("prod_bigger", string(f), true)
	}
	helps("where the bigger one has all", "agents twenty freebie own_name")
	o.sellsBigger(false)
	helps("where the bigger one is sold no more", "")
}

// TestOfWhatAPlanHelps: of forms and people one has to have room for one more than are there now,
// since they stay; of messages and emails more than hold now is enough.
func TestOfWhatAPlanHelps(t *testing.T) { // PAY-AC40, PAY-R23, ORG-D15
	t.Parallel()
	o := newTeam(t)
	o.sellsBigger(true)
	_, id := o.free("omar@people.example", "Boxworks")
	helps := func() string {
		more, err := AgentPages{Main: o.main.Main, ID: id, Sells: true}.More()
		o.must(err)
		p := more.Plans
		if p.At != "/o/"+id+"/admin/plan/choose" {
			t.Errorf("PAY-AC40 the plans are at %q", p.At)
		}
		return fmt.Sprintf("forms %v, users %v, messages %v, emails %v, agents %v", p.Forms, p.Users, p.Messages, p.Emails, p.Agents)
	}
	if got, want := helps(), "forms true, users true, messages true, emails false, agents false"; got != want {
		t.Errorf("PAY-AC40 with nothing used: %s; want %s", got, want)
	}
	// A plan before had more: nine forms are there, as many as each plan has.
	for n := range 9 {
		o.must(o.main.AddAddress(id, service.AForm, fmt.Sprint("form-", n)))
	}
	if got, want := helps(), "forms false, users true, messages true, emails false, agents false"; got != want {
		t.Errorf("PAY-AC40 with as many forms as each plan has: %s; want %s", got, want)
	}
	many := 100
	agreed, err := plan.NewException(plan.Change{Messages: &many}, time.Date(2090, time.March, 31, 0, 0, 0, 0, time.UTC))
	o.must(err)
	o.must(o.main.SetException(service.Exception{Organization: id, Why: "a friend", Exception: agreed}))
	if got, want := helps(), "forms false, users true, messages false, emails false, agents false"; got != want {
		t.Errorf("PAY-AC40 with more messages agreed on than each plan has: %s; want %s", got, want)
	}
}
