package main

import (
	"context"
	"database/sql"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/barancezayirli/formward/internal/dbfail"
	"github.com/barancezayirli/formward/internal/ownprocess"
	"github.com/barancezayirli/formward/internal/plan"
	"github.com/barancezayirli/formward/internal/roles"
	"github.com/barancezayirli/formward/internal/service"
	"github.com/barancezayirli/formward/internal/store"
	"github.com/barancezayirli/formward/internal/stripepay/stripetest"
	"github.com/barancezayirli/formward/testdata/upgrade/support"
)

// An owner deletes an organization for good (T29 of phase 3, PAY-R21, PAY-AC36, PAY-AC37;
// planning/design/batch-2: org.delete). What goes of the main database is tested in
// internal/service/removing_test.go, its files in internal/orgs, and what is done behind, Stripe
// and a stop at each step in internal/hosted/removing_test.go.

const (
	removePage  = "/admin/organization/delete"
	removedPage = "/organization/deleted"
	removeIt    = "Delete organization" // on the tab "Data"
	removeAll   = "Delete everything"   // the button of the question
	notItsName  = "This is not the name of the organization."
	payFirst    = "Cancel the plan first"
)

// asksToRemove is the question that the card on the tab "Data" leads to.
func (v *visitor) asksToRemove() answer {
	v.t.Helper()
	return plainly(must(v.t, v.get(v.data().link(v.t, removeIt)), http.StatusOK))
}

// typesName is what the button of the question sends with a name typed, and where to.
func (v *visitor) typesName(page answer, name string) (path string, form url.Values) {
	v.t.Helper()
	path, form = v.fills(page, removeAll, nil)
	if !form.Has("name") {
		v.t.Fatalf("PAY-AC36 the question has no field for the name, but %v", form)
	}
	form.Set("name", name)
	return path, form
}

// removesIt deletes an organization with its name typed, and gives the page after it.
func (v *visitor) removesIt(name string) answer {
	v.t.Helper()
	return plainly(v.lands(v.post(v.typesName(v.asksToRemove(), name))))
}

// isLeft fails unless an organization is there, or is not.
func (h *hosted) isLeft(t *testing.T, when, id string, want bool) {
	t.Helper()
	if _, err := h.main.Organization(id); (err == nil) != want {
		t.Errorf("PAY-AC37 %s the organization is there: %v, want %v", when, err == nil, want)
	}
}

// ---- the question ----

// TestTheQuestionSaysWhatIsDeleted: with what is held and what waits for a bigger plan, and in
// words that fit one of each and none.
func TestTheQuestionSaysWhatIsDeleted(t *testing.T) { // PAY-AC36, PAY-D13, org.delete.confirm
	t.Parallel()
	h := theService(t, withContact)
	h.allows(plan.Change{Messages: number(1)})
	thanked(t, "a message over the limit", writes(t, h, 0, "/f/zz-acme-f", chrome, "message=zz-waits"))
	h.settled()
	h.addsForm(h.acme, store.Form{ID: "form-two", Name: "Second"})
	ada := h.as(h.ada, h.acme)
	ada.data().saysAll(t, "PAY-AC36 the card", "Delete the organization", "Its forms, messages, waitlists and members go with it.")
	page := ada.asksToRemove()
	mainOf(page).saysAll(t, "PAY-AC36", "Delete "+acmeName+"?", "This can't be undone. It deletes:",
		"2 forms and 7 messages", "1 waitlist and 2 people on it", "Access for 2 members and their agents", "Type "+acmeName+" to go on")
	if words := mainOf(page).reads(); !strings.Contains(words, "backups") {
		t.Errorf("PAY-D13 it says nothing of our own backups: %.600s", words)
	}
	if to := page.link(t, "Cancel"); to != ada.root+dataPage {
		t.Errorf("PAY-AC36 \"Cancel\" leads to %q, want %q", to, ada.root+dataPage)
	}
	if f := page.fieldNamed("name"); f == nil || f.attr("value") != "" || f.attr("autocomplete") != "off" {
		t.Errorf("PAY-AC36 the field for the name is %+v, want an empty one that no browser fills", f)
	}

	h.joins(h.jon, h.box, h.ben)
	of := h.organizationOf(h.jon, "Größe & <b>Söhne</b>")
	jon := h.as(h.jon, of)
	empty := jon.asksToRemove()
	mainOf(empty).saysAll(t, "PAY-AC36 an empty one", "Delete Größe & <b>Söhne</b>?", "Type Größe & <b>Söhne</b> to go on")
	mainOf(empty).saysNone(t, "PAY-AC36 an empty one", "0 ", "messages", "waitlist", "1 members")
	h.addsForm(of, store.Form{ID: "form-one", Name: "First"})
	h.addsWaitlist(of, store.Waitlist{ID: "list-one", Name: "One"})
	thanked(t, "one message", writes(t, h, 1, "/f/form-one", chrome, "message=zz-one"))
	thanked(t, "one sign-up", writes(t, h, 2, "/w/list-one", chrome, "email=zz-one@example.org"))
	h.settled()
	one := mainOf(jon.asksToRemove())
	one.saysAll(t, "PAY-AC36 one of each", "1 form and 1 message", "1 waitlist and 1 person on it")
	one.saysNone(t, "PAY-AC36 one of each", "1 forms", "1 messages", "1 people", "1 members")
}

// TestSeveralWaitlistsHavePeopleOnThem, and a single one has them on it: on the page of its owner, and on that of whoever
// runs the service.
func TestSeveralWaitlistsHavePeopleOnThem(t *testing.T) { // PAY-AC36, LCH-R12, service.delete.org
	t.Parallel()
	h := theService(t, withOwner)
	ada, ben := h.as(h.ada, h.acme), h.as(h.ben, h.box)
	q := h.asker().asksFor(anOrganization, h.acme, theyAsked)
	both := func(when, want, not string) {
		t.Helper()
		for whose, page := range map[string]answer{"her own page": ada.asksToRemove(), "the page of the service's owner": ben.opensIt(q)} {
			mainOf(page).saysAll(t, "PAY-AC36 "+when+", "+whose, want)
			mainOf(page).saysNone(t, "PAY-AC36 "+when+", "+whose, not)
		}
	}
	both("one list", "1 waitlist and 2 people on it", "on them")
	h.addsWaitlist(h.acme, store.Waitlist{ID: "list-two", Name: "Second"})
	both("two lists", "2 waitlists and 2 people on them", "on it")
	h.in(h.acme, func(s *store.Store) {
		if _, err := s.DB().Exec("DELETE FROM waitlist_entries WHERE rowid <> (SELECT min(rowid) FROM waitlist_entries)"); err != nil {
			t.Fatal(err)
		}
	})
	both("two lists with one person", "2 waitlists and 1 person on them", "on it")
}

// TestTheQuestionNamesTheAgentsOfOnePerson: a token or an app of this organization, and no line where there is none.
func TestTheQuestionNamesTheAgentsOfOnePerson(t *testing.T) { // PAY-AC36, ORG-R16, org.delete.confirm, Q4
	t.Parallel()
	const named = "Access for 1 member and their agents"
	for has, one := range map[string]struct {
		gets  func(h *hosted, of string)
		lines int
	}{
		"nothing":            {func(*hosted, string) {}, 0},
		"a token":            {func(h *hosted, of string) { h.token(h.jon, of) }, 1},
		"a connected app":    {func(h *hosted, of string) { h.connects(h.jon, of, 1) }, 1},
		"two of each":        {func(h *hosted, of string) { h.token(h.jon, of); h.token(h.jon, of); h.connects(h.jon, of, 2) }, 1},
		"a plan without any": {func(h *hosted, of string) { h.token(h.jon, of); h.agentsIn(false) }, 1},
		"a token that ended": {func(h *hosted, of string) {
			h.token(h.jon, of)
			tokens, _, err := h.main.TokensFor(of, h.jon.ID)
			if err != nil || len(tokens) != 1 {
				h.t.Fatal(tokens, err)
			}
			if err := h.main.EndToken(of, tokens[0].ID, h.jon.ID); err != nil {
				h.t.Fatal(err)
			}
		}, 0},
		"some in another organization": {func(h *hosted, _ string) {
			h.joins(h.jon, h.box, h.ben)
			h.token(h.jon, h.box)
			h.connects(h.jon, h.box, 1)
			h.token(h.ada, h.acme)
		}, 0},
	} {
		t.Run(has, func(t *testing.T) {
			t.Parallel()
			h := theService(t, withApps)
			of := h.organizationOf(h.jon, "Of Jon")
			one.gets(h, of)
			page := mainOf(h.as(h.jon, of).asksToRemove())
			if n := strings.Count(page.words, named); n != one.lines {
				t.Errorf("Q4 with %s it says %q %d times, want %d: %.500s", has, named, n, one.lines, page.words)
			}
			if one.lines == 0 {
				page.saysNone(t, "Q4 with "+has, "Access for", "agents")
			}
		})
	}
}

// TestAWrongNameDeletesNothing, and the page says so: whatever else the form names, and whatever
// is typed, it is this organization or none.
func TestAWrongNameDeletesNothing(t *testing.T) { // PAY-AC36, ORG-AC9
	t.Parallel()
	h := theService(t, withContact)
	ada := h.as(h.ada, h.acme)
	page := ada.asksToRemove()
	h.settled()
	kept, files := dbfail.Keep(t, h.main.DB()), h.holds(h.acme)
	for _, typed := range []string{"", " ", strings.ToLower(acmeName), "Acme", h.nameOf(h.box), h.acme, removeAll, `"><script>zz</script>`, strings.Repeat("x", 9000), "\xff"} {
		a := plainly(ada.lands(ada.post(ada.typesName(page, typed))))
		must(t, a, http.StatusOK).saysAll(t, fmt.Sprintf("PAY-AC36 with %.20q typed", typed), notItsName, "Delete "+acmeName+"?")
		if strings.Contains(a.body, "<script>zz") {
			t.Error("PAY-AC36 what was typed is part of the page")
		}
	}
	for what, form := range map[string]url.Values{
		"no field": {}, "nothing at all": nil, "its id and no name": {"id": {h.acme}, "organization": {h.acme}},
		"the name of another, by its id": {"id": {h.box}, "organization": {h.box}, "name": {h.nameOf(h.box)}},
	} {
		plainly(ada.lands(ada.post(ada.root+removePage, form))).saysAll(t, "PAY-AC36 with "+what, notItsName)
	}
	// The first of two counts, or neither does.
	plainly(ada.lands(ada.post(ada.root+removePage, url.Values{"name": {h.nameOf(h.box), acmeName}}))).saysAll(t, "PAY-AC36 with two names", notItsName)
	// An address that names it is no button.
	ada.get(ada.root + removePage + "?name=" + url.QueryEscape(acmeName))
	h.settled()
	if is := kept.Changed(); is != "" {
		t.Errorf("PAY-AC36 it changed\n%s", is)
	}
	if now := h.holds(h.acme); now != files {
		t.Errorf("PAY-AC36 it holds %s, and before it %s", now, files)
	}

	path, form := ada.typesName(page, "  "+strings.ReplaceAll(acmeName, " ", "   ")+" ")
	form["id"], form["organization"] = []string{h.box}, []string{h.box}
	ada.lands(ada.post(path, form)).saysAll(t, "PAY-AC36", " is deleted")
	h.settled()
	h.isLeft(t, "after its own form", h.acme, false)
	h.isLeft(t, "after the form of another", h.box, true)
}

// TestOnlyAnOwnerIsAsked: an admin and a member are told that it is for owners, and everybody
// else is answered as for an organization that never was.
func TestOnlyAnOwnerIsAsked(t *testing.T) { // PAY-AC36, ORG-R6, ORG-AC9
	t.Parallel()
	h := theService(t, withContact)
	form := func() url.Values { return url.Values{"name": {acmeName}} }
	strangers := map[string]*visitor{"an owner of another": h.as(h.ben, h.acme), "somebody of none": h.as(h.jon, h.acme), "nobody": h.browser()}
	h.settled()
	kept := dbfail.Keep(t, h.main.DB())
	for who, v := range strangers {
		for _, path := range []string{removePage, dataPage} {
			if is := sameAnswer(asIfAt(v.get(rootOf(h.acme)+path), h.acme), asIfAt(v.get(rootOf(neverWas)+path), neverWas)); is != "" {
				t.Errorf("ORG-R6 to %s %s is there: %s", who, path, is)
			}
		}
		if is := sameAnswer(asIfAt(v.post(rootOf(h.acme)+removePage, form()), h.acme), asIfAt(v.post(rootOf(neverWas)+removePage, form()), neverWas)); is != "" {
			t.Errorf("ORG-R6 the button of %s tells one that is there: %s", who, is)
		}
	}
	h.settled()
	if is := kept.Changed(); is != "" {
		t.Errorf("PAY-AC36 strangers changed\n%s", is)
	}
	for role, called := range map[roles.Role]string{roles.Member: "a member", roles.Admin: "an admin"} {
		h.becomes(h.mia, h.acme, role)
		mia := h.as(h.mia, h.acme)
		if a := mia.get(mia.root + removePage); a.status != http.StatusForbidden || !notThisPage.MatchString(a.words) {
			t.Errorf("PAY-AC36 the question answers %s %d: %.300q", called, a.status, mainOf(a).words)
		}
		plainly(mia.lands(mia.post(mia.root+removePage, form()))).saysAll(t, "PAY-AC36", "You are "+called+" of "+acmeName+" now, and only owners ")
		page := plainly(mia.at("/organization"))
		if strings.Contains(page.body, removePage) {
			t.Errorf("PAY-AC36 the settings lead %s to the question", called)
		}
		if says := strings.Contains(page.reads(), "Only the owner can export everything or delete the organization. The owner is "+h.ada.Username+"."); says != (role == roles.Admin) {
			t.Errorf("PAY-AC36 the settings say to %s who can delete it: %v", called, says)
		}
	}
	h.settled()
	h.isLeft(t, "after a member and an admin", h.acme, true)
}

// ---- what is paid ----

// TestAPaidPlanIsCancelledFirst: the page leads to the payment, a form that is sent without it is
// refused alike, and once the plan is cancelled the organization can be deleted, for good.
func TestAPaidPlanIsCancelledFirst(t *testing.T) { // PAY-AC36, PAY-AC37, PAY-R21, org.delete.paid
	t.Parallel()
	shop, _ := aStripe(t)
	_, price := shop.Sells("Bigger", 1300, map[string]string{"formward": "plan", "place": "3", "forms": "23", "users": "22", "submissions": "270", "held_days": "29", "emails": "0", "agents": "yes"})
	h := theService(t, func(d *hostedDeps) {
		withContact(d)
		d.paidAt(t, shop)
	})
	hears := h.hearsFrom(shop)
	hears()
	_, paid := shop.Bought(h.acme, stripetest.Good, price)
	hears()
	is := func() string {
		s, _ := shop.Does("GET", "subscriptions/"+paid)["status"].(string)
		return s
	}

	ada := h.as(h.ada, h.acme)
	refused := func(what string, page answer) {
		t.Helper()
		page.saysAll(t, "PAY-AC36 "+what, payFirst, acmeName+" has a paid plan until ", "Cancel it, then you can delete the organization at any time.")
		page.saysNone(t, "PAY-AC36 "+what, "This can't be undone.", notItsName)
		if page.buttonOf(removeAll) != nil {
			t.Errorf("PAY-AC36 %s it can be deleted", what)
		}
		if to := page.link(t, "Open payment"); to != ada.root+"/admin/plan" {
			t.Errorf("PAY-AC36 %s \"Open payment\" leads to %q", what, to)
		}
		if to := page.link(t, "Close"); to != ada.root+dataPage {
			t.Errorf("PAY-AC36 %s \"Close\" leads to %q", what, to)
		}
	}
	refused("the question", ada.asksToRemove())
	for _, typed := range []string{acmeName, "Wrong"} {
		refused("with "+typed+" typed", plainly(ada.lands(ada.post(ada.root+removePage, url.Values{"name": {typed}}))))
	}
	h.settled()
	h.isLeft(t, "with a plan that goes on", h.acme, true)
	if is() != "active" {
		t.Errorf("PAY-AC36 refused, its subscription is %s", is())
	}

	shop.Does("POST", "subscriptions/"+paid, "cancel_at_period_end", "true")
	hears()
	ada.removesIt(acmeName).saysAll(t, "PAY-AC37 once it is cancelled", acmeName+" is deleted")
	h.settled()
	h.isLeft(t, "once it is cancelled", h.acme, false)
	if is() != "canceled" {
		t.Errorf("PAY-AC37 its subscription is %s, want it ended", is())
	}
}

// TestWithoutStripeNobodyReadsOfPaying: nor is anything refused for it, whatever a plan is called.
func TestWithoutStripeNobodyReadsOfPaying(t *testing.T) { // PAY-AC5, PAY-R4, PAY-AC36
	t.Parallel()
	h := theService(t, withContact)
	h.isSoldWith(t, "Small (made up)")
	ada := h.as(h.ada, h.acme)
	page := mainOf(ada.asksToRemove())
	page.saysAll(t, "PAY-AC36", "Delete "+acmeName+"?")
	page.saysNone(t, "PAY-AC5", "plan", "pay", "Pay", "Stripe", "subscription", "charge")
	done := ada.removesIt(acmeName)
	done.saysAll(t, "PAY-AC36", acmeName+" is deleted")
	done.saysNone(t, "PAY-AC5", "plan", "pay", "Stripe", "subscription", "charge")
}

// ---- once it is deleted ----

// TestTheEndLeadsToWhatIsLeft: to the organization that was used last, or to naming a new one,
// which can be a free one at once. It says so after a reload too.
func TestTheEndLeadsToWhatIsLeft(t *testing.T) { // PAY-AC36, ORG-AC35, org.delete.done
	t.Parallel()
	h := theService(t, withContact)
	h.joinsAs(h.ada, h.box, h.ben, service.Member)
	ada := h.as(h.ada, h.acme)
	done := ada.removesIt(acmeName)
	see := func(what string, a answer) {
		t.Helper()
		must(t, a, http.StatusOK).saysAll(t, "PAY-AC36 "+what, acmeName+" is deleted", "Its forms no longer accept messages. Your own account is still here.")
	}
	see("the end", done)
	if at, _, _ := strings.Cut(done.path, "?"); at != removedPage {
		t.Errorf("PAY-AC36 the end is at %q, want %q, which is in no organization", done.path, removedPage)
	}
	see("opened again", plainly(ada.get(done.path)))
	h.settled()
	see("opened again later", plainly(ada.get(done.path)))
	next := must(t, ada.lands(ada.get(done.link(t, "Go to "+h.nameOf(h.box)))), http.StatusOK)
	if !isIn(rootOf(h.box), next.path) {
		t.Errorf("PAY-AC36 it leads to %q, want the other organization", next.path)
	}
	if strings.Contains(plainly(next).reads(), acmeName) {
		t.Errorf("PAY-AC37 the other organization's page names the one that is gone: %.400s", next.reads())
	}

	// The address alone says nothing of any organization, to nobody.
	for who, v := range map[string]*visitor{"another member": h.as(h.mia, h.box), "nobody": h.browser()} {
		plainly(v.lands(v.get(removedPage))).saysNone(t, "ORG-R6 "+who, acmeName, " is deleted")
	}

	of := h.organizationOf(h.jon, "Only one")
	jon := h.as(h.jon, of)
	done = jon.removesIt("Only one")
	done.saysAll(t, "PAY-AC36 with no other", "Only one is deleted", "Your own account is still here.")
	home := plainly(jon.lands(jon.get(done.link(t, "Go on"))))
	home.saysAll(t, "PAY-AC36 with no other", nameIt)
	if a := jon.post("/admin/organizations/new", url.Values{"name": {"Another"}}); a.status != http.StatusSeeOther && a.status != http.StatusFound {
		t.Errorf("ORG-AC35 the next free one is answered %d: %.300s", a.status, a.reads())
	}
	h.settled()
	areNow(t, "ORG-AC35 the organizations of whoever deleted theirs", h.organizationsOf(h.jon), []string{"Another"})
}

// TestADeletedOneIsAsOneThatNeverWas, to whoever was in it, to visitors, agents, apps and whoever
// was invited: at the moment the button answers, and once all is done.
func TestADeletedOneIsAsOneThatNeverWas(t *testing.T) { // PAY-AC37, ORG-R6, ORG-AC9
	t.Parallel()
	for when, waits := range map[string]bool{"at once": false, "once all is done": true} {
		t.Run(when, func(t *testing.T) {
			t.Parallel()
			onAHeldClock(t, func(t *testing.T) {
				h := theService(t, withApps)
				here, there := h.givesAll(h.mia, h.acme), h.givesAll(h.mia, h.box)
				of, never := h.token(h.ada, h.acme), h.browser()
				link, noLink := h.linkInto(h.acme, h.jon.Username), "/invite/"+strings.Repeat("a", 43)
				ada, routes := h.as(h.ada, h.acme), h.everyRoute()
				ada.removesIt(acmeName).saysAll(t, "PAY-AC37", acmeName+" is deleted")
				if waits {
					h.settled()
				}

				for _, name := range routes {
					method, route, _ := strings.Cut(name, " ")
					if method == "*" || !strings.HasPrefix(route, "/admin") || strings.HasPrefix(route, "/admin/login") || strings.HasPrefix(route, "/admin/logout") {
						continue
					}
					path := inBraces.ReplaceAllString(route, "zz-acme-f")
					for _, v := range []*visitor{ada, here.v} {
						at := func(id string) answer {
							v := v.twin()
							if method == http.MethodGet {
								return asIfAt(v.get(rootOf(id)+path), id)
							}
							return asIfAt(v.post(rootOf(id)+path, url.Values{"name": {acmeName}}), id)
						}
						if is := sameAnswer(at(h.acme), at(neverWas)); is != "" {
							t.Errorf("PAY-AC37 %s tells it from one that never was: %s", name, is)
						}
					}
				}
				for n, at := range []string{"/f/zz-acme-f", "/w/zz-acme-w"} {
					root := at[:3]
					for _, accept := range []string{chrome, "application/json"} {
						if is := sameAnswer(asIfAt(writes(t, h, n, at, accept, "email=zz-lost@example.org"), at[3:]), h.neverWasThere(root, accept)); is != "" {
							t.Errorf("PAY-AC37 %s is told from one that never was: %s", at, is)
						}
					}
				}
				for what, token := range map[string]string{"an owner's token": of, "a member's token": here.token, "an app": here.given.Access} {
					h.ended(t, what, token)
				}
				if got := here.app.renews(here.given.Refresh); got.status != http.StatusBadRequest || got.Error != "invalid_grant" {
					t.Errorf("PAY-AC37 an app renews its access: %d %q", got.status, got.said)
				}
				if got := here.half.fetches(here.code); got.status != http.StatusBadRequest || got.Error != "invalid_grant" {
					t.Errorf("PAY-AC37 the code on its way gives access: %d %q", got.status, got.said)
				}
				if got := here.v.answers(here.page, "Allow", nil); codeOf(t, got) != "" {
					t.Error("PAY-AC37 the question that was open lets an app in")
				}
				if is := sameAnswer(asIfAt(never.opens(link), strings.TrimPrefix(link, "/invite/")), asIfAt(h.browser().opens(noLink), strings.TrimPrefix(noLink, "/invite/"))); is != "" {
					t.Errorf("PAY-AC37 its invite is told from one that never was: %s", is)
				}
				home := plainly(here.v.lands(here.v.get("/admin")))
				if !isIn(rootOf(h.box), home.path) || strings.Contains(home.reads(), acmeName) {
					t.Errorf("PAY-AC37 a member is led to %q: %.400s", home.path, home.reads())
				}

				// And what they have in the other goes on.
				h.sees(t, "of hers in the other", there.token, h.box)
				h.sees(t, "of her app in the other", there.given.Access, h.box)
				thanked(t, "a visitor of the other", writes(t, h, 50, "/f/zz-box-f", chrome, "message=zz-after"))
			})
		})
	}
}

// TestAPaymentThatWasBegunLeadsNowhere once its organization is deleted: whoever comes back from
// Stripe, or opens a page of paying again, is answered as at one that never was, and Stripe is
// asked nothing. So also where the deletion was cut off, as Stripe didn't answer.
func TestAPaymentThatWasBegunLeadsNowhere(t *testing.T) { // PAY-AC37, PAY-AC11, ORG-R6
	t.Parallel()
	for when, away := range map[string]bool{"all is done": false, "it was cut off": true} {
		t.Run(when, func(t *testing.T) {
			t.Parallel()
			shop, small := aStripe(t)
			h := theService(t, func(d *hostedDeps) {
				withContact(d)
				d.paidAt(t, shop)
			})
			h.behind.LookAtStripe(t.Context())
			h.settled()
			customer, _ := shop.Does("POST", "customers", "email", h.ada.Username, "metadata[organization]", h.acme)["id"].(string)
			if err := h.main.KeepCustomer(h.acme, customer); err != nil {
				t.Fatal(err)
			}
			ada, mia := h.as(h.ada, h.acme), h.as(h.mia, h.acme)
			var paying []string // with those that are added later
			for _, name := range h.everyRoute() {
				method, route, _ := strings.Cut(name, " ")
				if method != "*" && strings.HasPrefix(route, "/admin/plan") {
					paying = append(paying, method+" "+inBraces.ReplaceAllString(route, small))
				}
			}
			if len(paying) == 0 {
				t.Fatal("PAY-AC37 there is no page of the plan, so this tests nothing")
			}
			for _, back := range []string{"/admin/plan?paid=1", "/admin/plan/choose?left=1"} { // where Stripe leads back to
				paying = append(paying, "GET "+back)
			}

			mended := func() {}
			if away {
				mended = shop.Breaks("* *", stripetest.Away)
			}
			ada.removesIt(acmeName).saysAll(t, "PAY-AC37", acmeName+" is deleted")
			h.settled()
			left, err := h.main.BeingDeleted()
			if err != nil || (len(left) == 1) != away {
				t.Fatalf("PAY-AC37 there is still to do %v, %v; want that it was cut off: %v", left, err, away)
			}
			mended()

			asked := len(shop.Asked())
			for who, v := range map[string]*visitor{"who deleted it": ada, "who was a member": mia, "nobody": h.browser()} {
				for _, name := range paying {
					method, path, _ := strings.Cut(name, " ")
					at := func(id string) answer {
						v := v.twin()
						if method == http.MethodGet {
							return asIfAt(v.get(rootOf(id)+path), id)
						}
						return asIfAt(v.post(rootOf(id)+path, url.Values{}), id)
					}
					was := at(h.acme)
					if is := sameAnswer(was, at(neverWas)); is != "" {
						t.Errorf("PAY-AC37 %s, %s is told it from one that never was: %s", name, who, is)
					}
					if was.status == http.StatusOK || strings.Contains(was.body+was.to, acmeName) {
						t.Errorf("PAY-AC37 %s, %s is answered %d: %.300s", name, who, was.status, was.reads())
					}
				}
			}
			h.settled()
			if n := len(shop.Asked()) - asked; n != 0 {
				t.Errorf("PAY-AC37 Stripe was asked %d times for it", n)
			}
		})
	}
}

// TestTheOthersKeepTheirs, byte for byte: their rows, their database and what they prepared.
func TestTheOthersKeepTheirs(t *testing.T) { // PAY-AC37, ORG-AC9
	t.Parallel()
	h, _ := exports(t, nil)
	h.hasItsFile(h.ada, h.acme)
	h.hasItsFile(h.ben, h.box)
	ada := h.as(h.ada, h.acme)
	page := ada.asksToRemove()
	h.settled()
	h.closesAll()
	words := []string{h.acme, acmeName, h.ada.ID}
	rows := dbfail.RowsWithout(t, h.main.DB(), words...)
	read := func(path string) string {
		t.Helper()
		content, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(content)
	}
	database, prepared := read(h.file(h.box)), h.onTheDisk()
	if len(prepared) != 2 {
		t.Fatalf("there are %d files prepared, want one of each", len(prepared))
	}
	ada.lands(ada.post(ada.typesName(page, acmeName))).saysAll(t, "PAY-AC37", " is deleted")
	h.settled()
	h.closesAll()
	dbfail.SameRows(t, "PAY-AC37 the rows of the others", dbfail.RowsWithout(t, h.main.DB(), words...), rows)
	if read(h.file(h.box)) != database {
		t.Error("PAY-AC37 the database of the other one changed")
	}
	left := h.onTheDisk()
	if len(left) != 1 {
		t.Errorf("PAY-AC37 %d of the prepared files are left, want that of the other one", len(left))
	}
	for name, content := range left {
		if prepared[name] != content {
			t.Errorf("PAY-AC37 the prepared file %s changed", name)
		}
	}
	if err := filepath.WalkDir(h.dir, func(path string, _ fs.DirEntry, err error) error {
		if strings.Contains(filepath.Base(path), h.acme) {
			t.Errorf("PAY-AC37 %s is left", filepath.Base(path))
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if those := dbfail.Left(t, h.main.DB(), h.acme, acmeName); len(those) > 0 {
		t.Errorf("PAY-AC37 the main database holds it in %q", those)
	}
}

// TestTheLogSaysNothingOfWhatIsDeleted: neither its name nor who was in it.
func TestTheLogSaysNothingOfWhatIsDeleted(t *testing.T) { // PAY-AC37
	t.Parallel()
	if !ownprocess.Is(t) { // it reads the log
		return
	}
	h := theService(t, withContact)
	ada := h.as(h.ada, h.acme)
	page := ada.asksToRemove()
	said := ownprocess.Logged(func() {
		ada.lands(ada.post(ada.typesName(page, "Not "+acmeName))).saysAll(t, "PAY-AC36", notItsName)
		ada.lands(ada.post(ada.typesName(page, acmeName))).saysAll(t, "PAY-AC37", " is deleted")
		h.settled()
	})
	for _, word := range []string{acmeName, "people.example", "zz-acme"} {
		if strings.Contains(said, word) {
			t.Errorf("PAY-AC37 the log has %q in it:\n%s", word, said)
		}
	}
}

// ---- at the same moment ----

// TestAVisitorAsItIsDeleted is thanked where the message was kept, as whoever keeps a hand on
// the file sees, and else is answered as at a form that never was.
func TestAVisitorAsItIsDeleted(t *testing.T) { // PAY-AC37, ORG-AC19, design E19
	t.Parallel()
	h := theService(t, nil)
	h.allows(plan.Change{Messages: number(1_000_000)})
	ada := h.as(h.ada, h.acme)
	page := ada.asksToRemove()
	aside := filepath.Join(t.TempDir(), "aside.db")
	if err := os.Link(h.file(h.acme), aside); err != nil {
		t.Fatal(err)
	}
	never := h.neverWasThere("/f/", chrome)
	var all sync.WaitGroup
	var mu sync.Mutex
	var thankedFor []string
	const lanes = 4
	begun, gone := make(chan bool, lanes), make(chan bool, lanes)
	for lane := range lanes {
		all.Go(func() {
			defer func() { gone <- true }()
			for n := 0; ; n++ {
				word := fmt.Sprintf("qv-%d-%d.", lane, n)
				a := writes(t, h, 1000*(lane+1)+n, "/f/zz-acme-f", chrome, "message="+word)
				if a.status == http.StatusFound {
					thanked(t, "a visitor", a)
					mu.Lock()
					thankedFor = append(thankedFor, word)
					mu.Unlock()
					if n == 2 {
						begun <- true
					}
					continue
				}
				if is := sameAnswer(asIfAt(a, "zz-acme-f"), never); is != "" {
					t.Errorf("PAY-AC37 a visitor at that moment is told more than at a form that never was: %s", is)
				}
				return // from then on it is gone for everybody
			}
		})
	}
	for range lanes {
		support.Within(t, support.Hangs, begun, "a visitor of each lane to be thanked")
	}
	ada.lands(ada.post(ada.typesName(page, acmeName))).saysAll(t, "PAY-AC37", " is deleted")
	for range lanes {
		support.Within(t, support.Hangs, gone, "the form to be gone for a visitor")
	}
	all.Wait()
	h.settled()

	db, err := sql.Open("sqlite", aside)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, word := range thankedFor {
		n := 0
		if err := db.QueryRow("SELECT count(*) FROM submissions WHERE instr(data, ?) > 0", word).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 1 {
			t.Errorf("PAY-AC37 whoever wrote %q was thanked, and it was kept %d times", word, n)
		}
	}
}

// TestTheLastButtonIsPressedTwice: in two tabs at once, by two owners at once, and once more after
// it. Each is told that it is deleted, or is led on as whoever is not in it, and to no trouble.
func TestTheLastButtonIsPressedTwice(t *testing.T) { // PAY-AC36, ORG-AC11
	t.Parallel()
	for how, other := range map[string]func(h *hosted, ada *visitor) *visitor{
		"two tabs": func(_ *hosted, ada *visitor) *visitor { return ada.twin() },
		"two owners": func(h *hosted, _ *visitor) *visitor {
			h.becomes(h.mia, h.acme, roles.Owner)
			return h.as(h.mia, h.acme)
		},
	} {
		t.Run(how, func(t *testing.T) {
			t.Parallel()
			for range 5 { // or the presses may miss each other
				h := theService(t, withContact)
				ada := h.as(h.ada, h.acme)
				second := other(h, ada)
				page, late := ada.asksToRemove(), ada.twin()
				got := make(chan answer, 2)
				for _, v := range []*visitor{ada, second} {
					go func() { got <- plainly(v.lands(v.post(v.typesName(page, acmeName)))) }()
				}
				told := 0
				see := func(a answer) {
					t.Helper()
					if strings.Contains(a.reads(), acmeName+" is deleted") {
						told++
					} else if a.status != http.StatusOK || strings.Contains(a.reads(), notItsName) {
						t.Errorf("PAY-AC36 one is answered %d at %s: %.300q", a.status, a.path, a.reads())
					}
				}
				for range 2 {
					see(support.Within(t, support.Hangs, got, "the answer to a press"))
				}
				if told == 0 {
					t.Error("PAY-AC36 nobody is told that it is deleted")
				}
				h.settled()
				see(plainly(late.lands(late.post(late.typesName(page, acmeName)))))
				h.isLeft(t, "pressed twice", h.acme, false)
				h.isLeft(t, "pressed twice, the other", h.box, true)
			}
		})
	}
}

// TestWhenAQuestionOfTheDeletionFails, whichever: it is gone and they are told so, or all of it
// is there and they are told no such thing.
func TestWhenAQuestionOfTheDeletionFails(t *testing.T) { // PAY-AC37, design E18
	t.Parallel()
	const parts = 4
	for part := range parts {
		t.Run(fmt.Sprint("part ", part), func(t *testing.T) {
			t.Parallel()
			deletedWithEachRefused(t, part, parts)
		})
	}
}

func deletedWithEachRefused(t *testing.T, part, parts int) {
	t.Helper()
	h := theService(t, withContact)
	ada := h.as(h.ada, h.acme)
	path, form := ada.typesName(ada.asksToRemove(), acmeName)
	h.settled()
	h.closesAll()
	whole, err := os.ReadFile(h.file(h.acme))
	if err != nil {
		t.Fatal(err)
	}
	kept, q := dbfail.Keep(t, h.main.DB()), dbfail.Watch(t, h.main.DB())
	done, refused := 0, 0
	q.EachOf(t, part, parts, func() {
		a := ada.post(path, maps.Clone(form))
		h.settled()
		q.Unwatched(func() {
			_, err := h.main.Organization(h.acme)
			gone, says := err != nil, strings.Contains(plainly(ada.lands(a)).reads(), acmeName+" is deleted")
			if gone != says {
				t.Errorf("PAY-AC37 it is gone: %v, and whoever pressed is told so: %v (%d to %q)", gone, says, a.status, a.to)
			}
			if gone {
				done++
				return
			}
			refused++
			if n := h.has(h.acme, "submissions", "About zz-acme"); n != 3 {
				t.Errorf("PAY-AC37 it is there, with %d of 3 messages", n)
			}
			h.closesAll()
		})
	}, func(string) {
		q.Unwatched(func() {
			// What was left to do is done or never will be: a file that is there again is no leftover.
			h.settled()
			kept.Back()
			if err := os.WriteFile(h.file(h.acme), whole, 0o600); err != nil {
				t.Fatal(err)
			}
		})
	})
	if refused == 0 {
		t.Errorf("PAY-AC37 with each query refused once it was deleted %d times and refused never, so this tests little", done)
	}
}

// TestACopyIsMadeAsOneIsDeleted: the backup is whole, without the one that is gone or with all of
// it, and a service that starts on it has no half of it.
func TestACopyIsMadeAsOneIsDeleted(t *testing.T) { // PAY-AC37, PAY-D13, ORG-AC31
	t.Parallel()
	h := theService(t, withContact)
	p, backups := h.beside()
	ada := h.as(h.ada, h.acme)
	path, form := ada.typesName(ada.asksToRemove(), acmeName)
	pressed := make(chan answer, 1)
	go func() { pressed <- ada.post(path, form) }()
	given := h.copies(p, backups)
	support.Within(t, support.Hangs, pressed, "the button to answer")
	h.settled()
	h.isLeft(t, "after a backup", h.acme, false)

	folder := given
	if err := filepath.WalkDir(given, func(path string, _ fs.DirEntry, err error) error {
		if filepath.Base(path) == "service.db" {
			folder = filepath.Dir(path)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	after := h.onAFolderLike(folder, withContact)
	after.behind.Round(context.Background())
	after.settled()
	switch _, err := after.main.Organization(h.acme); {
	case err == nil:
		if n := after.has(h.acme, "submissions", "About zz-acme"); n != 3 {
			t.Errorf("PAY-AC37 the backup has it with %d of 3 messages", n)
		}
	default:
		if those := dbfail.Left(t, after.main.DB(), h.acme, acmeName); len(those) > 0 {
			t.Errorf("PAY-AC37 the backup is without it, and has it in %q", those)
		}
		if _, err := os.Stat(after.file(h.acme)); err == nil {
			t.Error("PAY-AC37 the backup is without it, and has its file")
		}
	}
	thanked(t, "a visitor of the other, on the backup", writes(t, after, 0, "/f/zz-box-f", chrome, "message=zz-on-the-backup"))
}

// ---- beside it ----

// TestTheOnlyOwnerIsLedToDeletingIt: whoever can't delete their account, as they are an only
// owner, is led to the question from there, and then can.
func TestTheOnlyOwnerIsLedToDeletingIt(t *testing.T) { // PAY-AC38, PAY-AC36, PAY-R22, PAY-R21
	t.Parallel()
	h := theService(t, withContact)
	ada := h.as(h.ada, h.acme)
	account := func() answer {
		return plainly(must(t, ada.lands(ada.get("/admin/account/delete")), http.StatusOK))
	}
	page := account()
	page.saysAll(t, "PAY-AC38", acmeName+" needs an owner first")
	question := plainly(must(t, ada.get(page.link(t, removeIt)), http.StatusOK))
	question.saysAll(t, "PAY-AC36", "Delete "+acmeName+"?")
	ada.lands(ada.post(ada.typesName(question, acmeName))).saysAll(t, "PAY-AC36", " is deleted")
	page = account()
	page.saysNone(t, "PAY-AC38 with nothing to own any more", "needs an owner first", acmeName)
	mine := page.buttonOf("Delete my account")
	if mine == nil {
		t.Fatalf("PAY-AC38 the account can't be deleted now: %.400s", page.reads())
	}
	ada.lands(ada.press(page, "Delete my account", typing{"Your password": theirPassphrase})).saysAll(t, "PAY-AC38", "Your account is deleted")
}

// TestAnInstallDeletesNoOrganization: it has no such page, and no word of it.
func TestAnInstallDeletesNoOrganization(t *testing.T) { // PAY-AC42, ORG-AC29
	t.Parallel()
	r, s, _ := public(t, nil)
	v := admin(t, r)
	for _, path := range []string{removePage, removedPage, rootOf(neverWas) + removePage} {
		for what, ask := range map[string]func(path string) answer{
			"get":  v.get,
			"post": func(path string) answer { return v.post(path, url.Values{"name": {"Forms"}}) },
		} {
			if a := ask(path); a.status != http.StatusNotFound {
				t.Errorf("PAY-AC42 %s %s of an install answers %d, want 404", what, path, a.status)
			}
		}
	}
	for _, path := range []string{"/admin", "/admin/account", "/admin/backups"} {
		a := must(t, v.get(path), http.StatusOK)
		a.saysNone(t, "PAY-AC42", removeIt, "Delete the organization", removeAll)
	}
	n := 0
	if err := s.DB().QueryRow("SELECT count(*) FROM forms").Scan(&n); err != nil || n == 0 {
		t.Errorf("PAY-AC42 the install has %d forms, %v", n, err)
	}
}
