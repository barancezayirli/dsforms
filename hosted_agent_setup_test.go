package main

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/setup"
	"github.com/barancezayirli/formward/internal/store"
)

// The tools that set up a form, for what the service alone has (T54 of phase 5; tags-and-agents.md R5 and R6, AC8;
// design E8, E10, E14 and E15): people and their roles, a plan, other organizations, and what lies inside its
// network. The driver is in agent_setup_driver_test.go.

// refusesAll fails unless a refused call left everything of Acme as it was.
func (b *builds) refusesAll(item string, said toolSaid, sentence string, kept *dbfail.Kept) {
	b.t.Helper()
	b.says(item, said, sentence)
	b.settled()
	if changed := kept.Changed(); changed != "" {
		b.t.Errorf("%s %s is refused, and changed\n%s", item, said.what, changed)
		kept.Back()
	}
}

// TestTheAddressOfSomebodyInTheOrganizationIsKnown: of the person of the agent and of a colleague, for as long as they
// are in it. That of anybody else waits, also of a customer of ours, and none is told that they were named.
func TestTheAddressOfSomebodyInTheOrganizationIsKnown(t *testing.T) { // TAG-R6, E8, E10
	t.Parallel()
	b := buildsOnTheService(t)
	h := b.service
	b.form("f1")
	adds := func(to string) toolSaid { _, said := b.adds("f1", "email", to, ""); return said }
	b.isOn("E8 the address of its person,", adds(h.ada.Username))
	b.isOn("E8 the address of a colleague,", adds(strings.ToUpper(h.mia.Username)))
	for _, to := range []string{h.ben.Username, h.jon.Username, "sales@zz-new.example"} {
		said := adds(to)
		b.waits("E8", said, b.open("f1", "/after/"+said.at("action_id")+"/turn-on"))
	}
	b.writes("f1", aVisitor)
	var went []string
	for _, one := range b.went() {
		if strings.HasPrefix(one, "mail ") {
			went = append(went, one)
		}
	}
	if slices.Sort(went); !slices.Equal(went, []string{"mail " + h.ada.Username, "mail " + h.mia.Username}) {
		t.Errorf("E10 emails went to %q, want one to each of the two in the organization and no question to anybody else", went)
	}
	if err := h.main.RemoveMember(h.acme, h.mia.ID, h.ada.ID); err != nil {
		t.Fatal(err)
	}
	b.form("f2")
	id, said := b.adds("f2", "email", h.mia.Username, "")
	b.waits("E8 the address of somebody who left,", said, b.open("f2", "/after/"+id+"/turn-on"))
}

// TestAPlaceOfAnotherOrganizationIsNew: that it is on there is known to nobody here.
func TestAPlaceOfAnotherOrganizationIsNew(t *testing.T) { // TAG-R6, E8, ORG-AC9
	t.Parallel()
	b := buildsOnTheService(t)
	b.service.addsForm(b.service.box, store.Form{ID: "theirs", Name: "Theirs"})
	b.service.in(b.service.box, func(s *store.Store) { ofSteps(t, s, "theirs", "webhook "+orders, "page "+gift) })
	b.form("f1")
	for kind, to := range map[string]string{"webhook": orders, "page": gift} {
		id, said := b.adds("f1", kind, to, "")
		b.waits("E8 "+kind, said, b.open("f1", "/after/"+id+"/turn-on"))
	}
}

// TestFormsAreUsedUpInTheWordsOfThePage, to an owner and to an admin, and of two that ask in the same moment for
// the last one it is one.
func TestFormsAreUsedUpInTheWordsOfThePage(t *testing.T) { // TAG-R5, E14, ORG-AC18
	t.Parallel()
	b := buildsOnTheService(t)
	h := b.service
	here, _ := h.both(h.acme, "forms", service.AForm)
	h.allows(plan.Change{Forms: number(here + 1)})
	tokens := []string{b.agent, b.token("Other agent"), b.token("Third agent"), b.token("Fourth agent")}
	said := make([]toolSaid, len(tokens))
	var all sync.WaitGroup
	for i, token := range tokens {
		all.Go(func() { said[i] = b.with(t.Context(), token, "create_form", aQuote(fmt.Sprint("Orders ", i))) })
	}
	all.Wait()
	made, full := 0, setup.FormsUsedUp(plan.Room{Limit: plan.Forms, Used: here + 1, Of: here + 1}, "")
	for _, one := range said {
		if one.refused == "" {
			made++
			continue
		}
		b.says("E14", one, full.Title)
		b.says("E14", one, full.Text)
	}
	if now, addresses := h.both(h.acme, "forms", service.AForm); made != 1 || now != here+1 || addresses != here+1 {
		t.Errorf("E14 of four at once for the last form %d are told that they have it, and there are %d forms with %d addresses; want one, %d and %d", made, now, addresses, here+1, here+1)
	}
	h.becomes(h.mia, h.acme, roles.Admin)
	her := h.token(h.mia, h.acme)
	theirs := setup.FormsUsedUp(plan.Room{Limit: plan.Forms, Used: here + 1, Of: here + 1}, "Acme zz-acme")
	kept := h.acmeKept()
	b.refusesAll("E14 to an admin", b.with(t.Context(), her, "create_form", aQuote("One more")), theirs.Title, kept)
	// The one that is there is given back all the same, and what there is can be set up.
	for i, one := range said {
		if one.refused == "" {
			if again := b.with(t.Context(), tokens[i], "create_form", aQuote(fmt.Sprint("Orders ", i))); again.at("form_id") != one.at("form_id") {
				t.Errorf("E15 with the forms used up its own form comes back as %.300s, want %s", again.all, one.at("form_id"))
			}
		}
	}
	b.does("change_form", map[string]any{"form_id": "known", "title": "Ask us"})
}

// TestWhatIsNotInThePlanIsRefusedInTheWordsOfThePage, from the call on after which the plan changed.
func TestWhatIsNotInThePlanIsRefusedInTheWordsOfThePage(t *testing.T) { // TAG-R5, E14, ACT-R23
	t.Parallel()
	b := buildsOnTheService(t)
	h := b.service
	form := b.does("create_form", aQuote("Quote request")).at("form_id")
	twenty := map[string]any{"form_id": form, "kind": "twenty", "fields": []map[string]any{{"field": "name", "place": store.ToName}}}
	freebie := map[string]any{"form_id": form, "link": gift, "subject": "Yours", "text": "Here it is."}
	h.plansTwenty(false)
	h.hasFreebies(false)
	kept := h.acmeKept()
	for _, one := range []struct {
		tool string
		args map[string]any
		not  plan.Feature
	}{{"add_action", twenty, plan.Twenty}, {"set_freebie", freebie, plan.Freebie}} {
		why := setup.Words(one.not)
		b.refusesAll("E14", b.asks(one.tool, one.args), why.Title, kept)
		b.refusesAll("E14", b.asks(one.tool, one.args), why.Text, kept)
	}
	h.plansTwenty(true)
	h.hasFreebies(true)
	b.isOn("E14 back in the plan,", b.does("add_action", twenty))
	b.waits("E14 back in the plan,", b.does("set_freebie", freebie), b.open(form, "/freebie"))
}

// TestAnAgentCanNotNameAnAddressInside the network of the service, in the words of the page. An install may.
func TestAnAgentCanNotNameAnAddressInside(t *testing.T) { // TAG-R5, ACT-AC49, E14
	t.Parallel()
	b, home := buildsOnTheService(t), buildsAtHome(t)
	b.tw.Net.Name("leads-inside.example", "10.0.0.5")
	b.form("f1")
	home.form("f1")
	inside := []string{"https://leads-inside.example/zz"}
	for _, one := range insideAddresses {
		inside = append(inside, one)
	}
	kept := b.service.acmeKept()
	for _, to := range inside {
		for _, kind := range []string{"webhook", "slack", "discord", "page"} {
			b.refusesAll("ACT-AC49", b.asks("add_action", map[string]any{"form_id": "f1", "kind": kind, "to": to}), isInside, kept)
		}
		b.refusesAll("ACT-AC49", b.asks("set_freebie", map[string]any{"form_id": "f1", "link": to, "subject": "Yours", "text": "Here it is."}), isInside, kept)
	}
	id, said := home.adds("f1", "webhook", "http://127.0.0.1:8080/zz", "")
	home.waits("TAG-R5 at an install", said, home.open("f1", "/after/"+id+"/turn-on"))
	if n := len(b.tw.Net.Reached()); n != 0 {
		t.Errorf("ACT-AC49 the tools began %d connections by themselves", n)
	}
}

// TestAnAgentWhosePersonMayNoLongerSetUpFormsIsRefused at the next call, whatever its token may.
func TestAnAgentWhosePersonMayNoLongerSetUpFormsIsRefused(t *testing.T) { // TAG-R5, ORG-R9, ORG-AC12
	t.Parallel()
	b := buildsOnTheService(t)
	h := b.service
	b.form("f1")
	h.becomes(h.mia, h.acme, roles.Admin)
	her := h.token(h.mia, h.acme)
	step := b.with(t.Context(), her, "add_action", map[string]any{"form_id": "f1", "kind": "webhook", "to": orders})
	b.waits("TAG-R6 of an admin,", step, b.open("f1", "/after/"+step.at("action_id")+"/turn-on"))
	h.becomes(h.mia, h.acme, roles.Member)
	kept := h.acmeKept()
	calls := setsAll("f1")
	calls["get_form"], calls["try_block_rule"] = map[string]any{"form_id": "f1"}, map[string]any{"type": "keyword", "value": "tea"}
	calls["take back"] = map[string]any{"form_id": "f1", "take_back": step.at("action_id")}
	for tool, args := range calls {
		if tool == "take back" {
			tool = "change_form"
		}
		b.refusesAll("ORG-R9", b.with(t.Context(), her, tool, args), "Only owners and admins can.", kept)
	}
	for _, one := range b.offered(her) {
		if slices.Contains(setsForms, one.Name) {
			t.Errorf("ORG-AC12 the agent of a member is offered %s", one.Name)
		}
	}
	// What it set up is still there, with the name of the person whose agent did.
	page := plainly(must(t, b.v.get(strings.TrimPrefix(step.at("open"), site)), http.StatusOK))
	page.saysAll(t, "TAG-R6", "Added by Assistant, an agent of "+h.mia.Username, orders)
}

// TestAFormIsGivenBackForTenMinutes: later the same name is another form.
func TestAFormIsGivenBackForTenMinutes(t *testing.T) { // TAG-R5, E15
	t.Parallel()
	b := buildsOnTheService(t)
	first := b.does("create_form", aQuote("Quote request")).at("form_id")
	b.service.clock.Add(int64(9*time.Minute + 50*time.Second))
	if again := b.does("create_form", aQuote("Quote request")).at("form_id"); again != first {
		t.Errorf("E15 within ten minutes it is given %q, want %q", again, first)
	}
	b.service.clock.Add(int64(20 * time.Second))
	later := b.does("create_form", aQuote("Quote request")).at("form_id")
	if later == first || b.value("SELECT count(*) FROM forms WHERE name = 'Quote request'") != "2" {
		t.Errorf("E15 after ten minutes it is given %q, want another than %q", later, first)
	}
	// One that a person deleted meanwhile is not given back.
	b.in(func(s *store.Store) {
		if err := s.DeleteForm(later); err != nil {
			t.Fatal(err)
		}
	})
	if anew := b.does("create_form", aQuote("Quote request")).at("form_id"); anew == later || anew == "" {
		t.Errorf("E15 a form that was deleted is given back: %q", anew)
	}
}

// TestAFormOfAnAgentHasItsAddressOrIsNotThere: whichever query of the main database fails, no form is there that no
// visitor can reach, and the agent is not told of one that is not.
func TestAFormOfAnAgentHasItsAddressOrIsNotThere(t *testing.T) { // TAG-R5, ORG-R6, E15
	t.Parallel()
	b := buildsOnTheService(t)
	h := b.service
	n := 0
	var said toolSaid
	b.does("get_form", map[string]any{"form_id": "known"})
	b.settled()
	q := dbfail.Watch(t, h.main.DB())
	refused := 0
	q.Each(t, func() {
		n++
		said = b.withAnyAnswer("create_form", aQuote(fmt.Sprint("Orders ", n)))
		b.settled()
	}, func(when string) {
		here, addresses, there := 0, 0, ""
		q.Unwatched(func() {
			here, addresses = h.both(h.acme, "forms", service.AForm)
			there = b.value("SELECT count(*) FROM forms WHERE name = ?", fmt.Sprint("Orders ", n))
		})
		if said.refused != "" {
			refused++
		}
		if (said.refused == "") != (there == "1") || here > addresses {
			t.Errorf("ORG-R6 %s the agent is told %.300s, and there are %s forms of the name, %d in all with %d addresses", when, said.all, there, here, addresses)
		}
	})
	if refused < 2 {
		t.Errorf("ORG-R6 only %d calls were stopped, so this tests little", refused)
	}
}

// TestAnAppIsTheSameAgentOnceItsTokenIsRenewed, which happens within the hour: what it made is given back to it, and
// what waits it may take back.
func TestAnAppIsTheSameAgentOnceItsTokenIsRenewed(t *testing.T) { // TAG-R7, E15, ORG-AC15
	t.Parallel()
	b := buildsOnTheService(t)
	h := b.service
	app, given := h.connected(h.ada, h.acme, "read", "setup")
	form := b.with(t.Context(), given.Access, "create_form", aQuote("Quote request")).at("form_id")
	step := b.with(t.Context(), given.Access, "add_action", map[string]any{"form_id": form, "kind": "webhook", "to": orders}).at("action_id")
	if form == "" || step == "" {
		t.Fatalf("the app makes the form %q and the action %q", form, step)
	}
	renewed := app.renews(given.Refresh).Access
	if again := b.with(t.Context(), renewed, "create_form", aQuote("Quote request")); again.at("form_id") != form {
		t.Errorf("E15 with its new token the app is given %.300s, want %s", again.all, form)
	}
	// Another app of the same name is another agent.
	_, other := h.connected(h.ada, h.acme, "read", "setup")
	takesBack := map[string]any{"form_id": form, "take_back": step}
	if said := b.with(t.Context(), other.Access, "change_form", takesBack); said.refused == "" || len(b.steps(form)) != 1 {
		t.Errorf("TAG-R7 another app takes it back: %.300s", said.all)
	}
	if said := b.with(t.Context(), renewed, "change_form", takesBack); said.refused != "" || len(b.steps(form)) != 0 {
		t.Errorf("TAG-R7 with its new token the app takes back what it added, and is told %.300s", said.all)
	}
}
